// Package controller provisions Site and Group resources in Hub.
package controller

import (
	"context"
	"errors"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	hubv1alpha1 "github.com/uug-ai/operator/api/v1alpha1"
	"github.com/uug-ai/operator/internal/hub"
)

// Finalizer holds a resource until its Hub object is deleted.
const Finalizer = "hub.uug.ai/finalizer"

// ConditionReady is True once the Hub object matches the spec.
const ConditionReady = "Ready"

// Reasons of the Ready condition.
const (
	ReasonProvisioned    = "Provisioned"
	ReasonCredentials    = "CredentialsUnavailable"
	ReasonHubUnavailable = "HubUnavailable"
	ReasonHubRefused     = "HubRefused"
	ReasonNameTaken      = "NameTaken"
	ReasonAlreadyManaged = "AlreadyManaged"
	ReasonDeleting       = "Deleting"
)

// Secret keys of a HubReference.
const (
	SecretKeyURL   = "url"
	SecretKeyToken = "token"
)

// Options configure the reconcilers.
type Options struct {
	// Resync is how often a resource is compared with Hub when nothing
	// changes, so edits made in the Hub UI are put back.
	Resync time.Duration
	// CredentialsRetry is how soon a resource whose Secret is missing or
	// incomplete is tried again.
	CredentialsRetry time.Duration
	// UserAgent is sent to the hub-api.
	UserAgent string
}

// hubReconciler provisions one kind of Hub object.
type hubReconciler struct {
	client.Client
	// apiReader reads straight from the API server: Secrets, so the operator
	// neither caches nor watches them, and the latest version of a resource
	// when its finalizer changes.
	apiReader client.Reader
	opts      Options
	backend   backend
	kind      string
	newObject func() hubObject
	newList   func() client.ObjectList
}

type hubObject interface {
	client.Object
	hubv1alpha1.HubObject
}

// Reconcile brings the Hub object of one resource in line with its spec.
func (r *hubReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := logf.FromContext(ctx)
	obj := r.newObject()
	if err := r.Get(ctx, req.NamespacedName, obj); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	before := obj.HubStatus().DeepCopy()

	if !obj.GetDeletionTimestamp().IsZero() {
		return r.finalize(ctx, obj, before)
	}

	if err := r.changeFinalizer(ctx, obj, controllerutil.AddFinalizer); err != nil {
		return ctrl.Result{}, err
	}

	hc, err := r.hubClient(ctx, obj)
	if err != nil {
		r.setReady(obj, metav1.ConditionFalse, ReasonCredentials, err.Error())
		log.Info("hub credentials unavailable", "error", err.Error())
		return ctrl.Result{RequeueAfter: r.opts.CredentialsRetry}, r.saveStatus(ctx, obj, before)
	}

	id, reason, err := r.provision(ctx, hc, obj)
	if err != nil {
		r.setReady(obj, metav1.ConditionFalse, reason, err.Error())
		if statusErr := r.saveStatus(ctx, obj, before); statusErr != nil {
			return ctrl.Result{}, errors.Join(err, statusErr)
		}
		if reason == ReasonNameTaken {
			// Waits for someone to rename or remove the other object.
			return ctrl.Result{RequeueAfter: r.opts.Resync}, nil
		}
		return ctrl.Result{}, err
	}

	status := obj.HubStatus()
	status.ID = id
	status.ObservedGeneration = obj.GetGeneration()
	r.setReady(obj, metav1.ConditionTrue, ReasonProvisioned, fmt.Sprintf("%s %q is provisioned in Hub", r.kind, obj.HubSpec().Name))
	return ctrl.Result{RequeueAfter: r.opts.Resync}, r.saveStatus(ctx, obj, before)
}

// provision creates, takes over or updates the Hub object and returns its id.
func (r *hubReconciler) provision(ctx context.Context, hc *hub.Client, obj hubObject) (string, string, error) {
	spec, status := obj.HubSpec(), obj.HubStatus()
	objects, err := r.backend.list(ctx, hc)
	if err != nil {
		return "", reasonFor(err), err
	}

	current, found := byID(objects, status.ID)
	if !found {
		// Never provisioned, provisioned before the status was written, or
		// deleted in Hub: an object with the spec's name is taken over.
		current, found = byName(objects, spec.Name, "")
	}
	if !found {
		if err := r.backend.create(ctx, hc, spec); err != nil {
			return "", reasonFor(err), err
		}
		objects, err = r.backend.list(ctx, hc)
		if err != nil {
			return "", reasonFor(err), err
		}
		created, ok := byName(objects, spec.Name, "")
		if !ok {
			return "", ReasonHubRefused, fmt.Errorf("created %s %q, but Hub does not list it", r.kind, spec.Name)
		}
		logf.FromContext(ctx).Info("created in Hub", "kind", r.kind, "name", spec.Name, "id", created.ID)
		return created.ID, "", nil
	}

	if owner, claimed, err := r.claimedByAnother(ctx, obj, current.ID); err != nil {
		return "", ReasonHubUnavailable, err
	} else if claimed {
		return "", ReasonAlreadyManaged, fmt.Errorf("the %s %q in Hub (id %s) is already managed by %s", r.kind, current.Name, current.ID, owner)
	}
	if other, taken := byName(objects, spec.Name, current.ID); taken {
		return current.ID, ReasonNameTaken, fmt.Errorf("another %s in Hub (id %s) is already named %q", r.kind, other.ID, spec.Name)
	}
	if r.backend.upToDate(current, spec) {
		return current.ID, "", nil
	}
	if err := r.backend.update(ctx, hc, current, spec); err != nil {
		return current.ID, reasonFor(err), err
	}
	logf.FromContext(ctx).Info("updated in Hub", "kind", r.kind, "name", spec.Name, "id", current.ID)
	return current.ID, "", nil
}

// claimedByAnother says whether another resource of this kind already
// manages the Hub object with this id. When two do, the older one keeps it.
// A refused resource never records the id, so deleting it leaves the Hub
// object alone.
func (r *hubReconciler) claimedByAnother(ctx context.Context, obj hubObject, id string) (string, bool, error) {
	list := r.newList()
	if err := r.List(ctx, list); err != nil {
		return "", false, err
	}
	items, err := meta.ExtractList(list)
	if err != nil {
		return "", false, err
	}
	for _, item := range items {
		other, ok := item.(hubObject)
		if !ok || other.GetUID() == obj.GetUID() || other.HubStatus().ID != id {
			continue
		}
		mine := obj.HubStatus().ID == id
		otherCreated, myCreated := other.GetCreationTimestamp(), obj.GetCreationTimestamp()
		if !mine || otherCreated.Before(&myCreated) {
			return other.GetNamespace() + "/" + other.GetName(), true, nil
		}
	}
	return "", false, nil
}

// finalize deletes the Hub object, unless the policy retains it, and then
// releases the resource.
func (r *hubReconciler) finalize(ctx context.Context, obj hubObject, before *hubv1alpha1.HubObjectStatus) (ctrl.Result, error) {
	if !controllerutil.ContainsFinalizer(obj, Finalizer) {
		return ctrl.Result{}, nil
	}
	spec, status := obj.HubSpec(), obj.HubStatus()
	if spec.DeletionPolicy != hubv1alpha1.DeletionPolicyRetain && status.ID != "" {
		hc, err := r.hubClient(ctx, obj)
		if err != nil {
			r.setReady(obj, metav1.ConditionFalse, ReasonCredentials,
				fmt.Sprintf("cannot delete the %s in Hub: %v (set deletionPolicy: Retain to release the resource without deleting it)", r.kind, err))
			return ctrl.Result{RequeueAfter: r.opts.CredentialsRetry}, r.saveStatus(ctx, obj, before)
		}
		alreadyGone, err := r.remove(ctx, hc, status.ID)
		if err != nil {
			r.setReady(obj, metav1.ConditionFalse, ReasonDeleting, err.Error())
			return ctrl.Result{}, errors.Join(err, r.saveStatus(ctx, obj, before))
		}
		if alreadyGone {
			logf.FromContext(ctx).Info("already gone in Hub", "kind", r.kind, "name", spec.Name, "id", status.ID)
		} else {
			logf.FromContext(ctx).Info("deleted in Hub", "kind", r.kind, "name", spec.Name, "id", status.ID)
		}
	}
	return ctrl.Result{}, r.changeFinalizer(ctx, obj, controllerutil.RemoveFinalizer)
}

// changeFinalizer adds or removes the finalizer on the latest version of the
// resource, read from the API server, so that a change made meanwhile (by
// Argo CD, or a status write) does not fail it with a conflict.
func (r *hubReconciler) changeFinalizer(ctx context.Context, obj hubObject, change func(client.Object, string) bool) error {
	if !change(obj, Finalizer) {
		return nil
	}
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		latest := r.newObject()
		if err := r.apiReader.Get(ctx, client.ObjectKeyFromObject(obj), latest); err != nil {
			// Already released: nothing left to change.
			return client.IgnoreNotFound(err)
		}
		if change(latest, Finalizer) {
			if err := r.Update(ctx, latest); err != nil {
				return client.IgnoreNotFound(err)
			}
		}
		obj.SetFinalizers(latest.GetFinalizers())
		obj.SetResourceVersion(latest.GetResourceVersion())
		return nil
	})
}

// remove deletes a Hub object. One that is already gone counts as deleted,
// and is reported as such.
func (r *hubReconciler) remove(ctx context.Context, hc *hub.Client, id string) (alreadyGone bool, err error) {
	err = r.backend.remove(ctx, hc, id)
	if err == nil {
		return false, nil
	}
	var refused *hub.Error
	if !errors.As(err, &refused) {
		return false, err
	}
	// The hub-api answers a missing object with a 400 or 404: check the list.
	objects, listErr := r.backend.list(ctx, hc)
	if listErr != nil {
		return false, errors.Join(err, listErr)
	}
	if _, found := byID(objects, id); found {
		return false, err
	}
	return true, nil
}

// hubClient builds a client from the resource's Secret.
func (r *hubReconciler) hubClient(ctx context.Context, obj hubObject) (*hub.Client, error) {
	name := obj.HubSpec().HubRef.SecretName
	var secret corev1.Secret
	if err := r.apiReader.Get(ctx, types.NamespacedName{Namespace: obj.GetNamespace(), Name: name}, &secret); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, fmt.Errorf("secret %q not found", name)
		}
		if apierrors.IsForbidden(err) {
			return nil, fmt.Errorf("the operator may not read secret %q: grant it get on that Secret with a Role and RoleBinding in this namespace (see config/samples/hub-credentials-access.yaml)", name)
		}
		return nil, fmt.Errorf("reading secret %q: %w", name, err)
	}
	baseURL, token := string(secret.Data[SecretKeyURL]), string(secret.Data[SecretKeyToken])
	if baseURL == "" || token == "" {
		return nil, fmt.Errorf("secret %q needs the keys %q and %q", name, SecretKeyURL, SecretKeyToken)
	}
	hc, err := hub.New(baseURL, token, r.opts.UserAgent)
	if err != nil {
		return nil, fmt.Errorf("secret %q: %w", name, err)
	}
	return hc, nil
}

func (r *hubReconciler) setReady(obj hubObject, status metav1.ConditionStatus, reason, message string) {
	meta.SetStatusCondition(&obj.HubStatus().Conditions, metav1.Condition{
		Type:               ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: obj.GetGeneration(),
	})
}

// saveStatus writes the status when it changed.
func (r *hubReconciler) saveStatus(ctx context.Context, obj hubObject, before *hubv1alpha1.HubObjectStatus) error {
	if equality.Semantic.DeepEqual(before, obj.HubStatus()) {
		return nil
	}
	return r.Status().Update(ctx, obj)
}

// reasonFor tells a refusal from an unreachable Hub.
func reasonFor(err error) string {
	var refused *hub.Error
	if errors.As(err, &refused) && refused.StatusCode < 500 {
		return ReasonHubRefused
	}
	return ReasonHubUnavailable
}

func byID(objects []remoteObject, id string) (remoteObject, bool) {
	if id == "" {
		return remoteObject{}, false
	}
	for _, object := range objects {
		if object.ID == id {
			return object, true
		}
	}
	return remoteObject{}, false
}

// byName finds the object with a name, other than the one with exceptID.
func byName(objects []remoteObject, name, exceptID string) (remoteObject, bool) {
	for _, object := range objects {
		if object.Name == name && object.ID != exceptID {
			return object, true
		}
	}
	return remoteObject{}, false
}
