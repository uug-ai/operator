package controller

import (
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	hubv1alpha1 "github.com/uug-ai/operator/api/v1alpha1"
)

// +kubebuilder:rbac:groups=hub.uug.ai,resources=sites;groups,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=hub.uug.ai,resources=sites/status;groups/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=hub.uug.ai,resources=sites/finalizers;groups/finalizers,verbs=update
//
// The ClusterRole has no access to Secrets. Each namespace that holds Hub
// objects grants the operator `get` on its credential Secret only, with a Role
// and RoleBinding (config/samples/hub-credentials-access.yaml).

// SetupSites registers the Site reconciler with the manager.
func SetupSites(mgr ctrl.Manager, opts Options) error {
	r := &hubReconciler{
		Client:    mgr.GetClient(),
		apiReader: mgr.GetAPIReader(),
		opts:      opts,
		backend:   siteBackend{},
		kind:      "site",
		newObject: func() hubObject { return &hubv1alpha1.Site{} },
		newList:   func() client.ObjectList { return &hubv1alpha1.SiteList{} },
	}
	return ctrl.NewControllerManagedBy(mgr).
		Named("site").
		// Status writes do not trigger a new reconcile; the resync does.
		For(&hubv1alpha1.Site{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Complete(r)
}

// SetupGroups registers the Group reconciler with the manager.
func SetupGroups(mgr ctrl.Manager, opts Options) error {
	r := &hubReconciler{
		Client:    mgr.GetClient(),
		apiReader: mgr.GetAPIReader(),
		opts:      opts,
		backend:   groupBackend{},
		kind:      "group",
		newObject: func() hubObject { return &hubv1alpha1.Group{} },
		newList:   func() client.ObjectList { return &hubv1alpha1.GroupList{} },
	}
	return ctrl.NewControllerManagedBy(mgr).
		Named("group").
		For(&hubv1alpha1.Group{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Complete(r)
}
