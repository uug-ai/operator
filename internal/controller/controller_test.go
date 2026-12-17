package controller_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap/zapcore"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/yaml"

	hubv1alpha1 "github.com/uug-ai/operator/api/v1alpha1"
	"github.com/uug-ai/operator/internal/controller"
	"github.com/uug-ai/operator/internal/hub"
	"github.com/uug-ai/operator/internal/hub/hubtest"
)

// resync is short so tests see Hub edits put back.
const resync = 2 * time.Second

var (
	k8s        client.Client
	testConfig *rest.Config
	namespaces atomic.Int32
)

// TestMain runs the reconcilers against a real API server (envtest). Set
// KUBEBUILDER_ASSETS, as `make test` does, to run these tests.
func TestMain(m *testing.M) {
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		if os.Getenv("OPERATOR_REQUIRE_ENVTEST") != "" {
			fmt.Println("KUBEBUILDER_ASSETS is not set, and OPERATOR_REQUIRE_ENVTEST says these tests must run")
			os.Exit(1)
		}
		fmt.Println("skipping the controller tests: KUBEBUILDER_ASSETS is not set (run `make test`)")
		os.Exit(0)
	}
	ctrl.SetLogger(zap.New(zap.UseDevMode(true), zap.WriteTo(os.Stderr), zap.Level(zapLevel())))

	env := &envtest.Environment{
		CRDDirectoryPaths:     []string{filepath.Join("..", "..", "config", "crd", "bases")},
		ErrorIfCRDPathMissing: true,
	}
	// Machines with only an IPv6 address would otherwise advertise it, which
	// clashes with the IPv4 service range. A loopback address needs the
	// endpoint reconciler off; the tests do not use the kubernetes Service.
	env.ControlPlane.GetAPIServer().Configure().
		Set("advertise-address", "127.0.0.1").
		Set("endpoint-reconciler-type", "none")
	cfg, err := env.Start()
	if err != nil {
		fmt.Println("starting envtest:", err)
		os.Exit(1)
	}
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = hubv1alpha1.AddToScheme(scheme)

	mgr, err := ctrl.NewManager(cfg, ctrl.Options{Scheme: scheme, Metrics: metricsserver.Options{BindAddress: "0"}})
	if err != nil {
		fmt.Println("creating the manager:", err)
		os.Exit(1)
	}
	opts := controller.Options{Resync: resync, CredentialsRetry: time.Second, UserAgent: "operator-test"}
	if err := controller.SetupSites(mgr, opts); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	if err := controller.SetupGroups(mgr, opts); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		if err := mgr.Start(ctx); err != nil {
			fmt.Println("manager:", err)
		}
	}()
	testConfig = cfg
	k8s, err = client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}

	code := m.Run()
	cancel()
	_ = env.Stop()
	os.Exit(code)
}

// zapLevel logs errors only, unless OPERATOR_TEST_LOGS is set.
func zapLevel() zapcore.Level {
	if os.Getenv("OPERATOR_TEST_LOGS") != "" {
		return zapcore.DebugLevel
	}
	return zapcore.ErrorLevel
}

// setup gives a test its own namespace, fake Hub and Hub Secret.
func setup(t *testing.T) (string, *hubtest.Server) {
	t.Helper()
	server := hubtest.New()
	t.Cleanup(server.Close)
	ns := fmt.Sprintf("test-%d", namespaces.Add(1))
	create(t, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}})
	create(t, hubSecret(ns, "hub", server.URL))
	return ns, server
}

func hubSecret(ns, name, url string) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name},
		StringData: map[string]string{controller.SecretKeyURL: url, controller.SecretKeyToken: hubtest.Token},
	}
}

func create(t *testing.T, obj client.Object) {
	t.Helper()
	if err := k8s.Create(context.Background(), obj); err != nil {
		t.Fatalf("creating %T %s: %v", obj, obj.GetName(), err)
	}
}

func site(ns, name, hubName string) *hubv1alpha1.Site {
	return &hubv1alpha1.Site{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name},
		Spec: hubv1alpha1.SiteSpec{HubObjectSpec: hubv1alpha1.HubObjectSpec{
			HubRef: hubv1alpha1.HubReference{SecretName: "hub"},
			Name:   hubName,
		}},
	}
}

func group(ns, name, hubName string) *hubv1alpha1.Group {
	return &hubv1alpha1.Group{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name},
		Spec: hubv1alpha1.GroupSpec{HubObjectSpec: hubv1alpha1.HubObjectSpec{
			HubRef: hubv1alpha1.HubReference{SecretName: "hub"},
			Name:   hubName,
		}},
	}
}

// eventually retries check until it passes or the time is up.
func eventually(t *testing.T, what string, check func() error) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		err := check()
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: %v", what, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// ready waits for the Ready condition to have a status and reason, and
// returns the resource as it then is.
func ready[T client.Object](t *testing.T, obj T, status metav1.ConditionStatus, reason string) T {
	t.Helper()
	eventually(t, fmt.Sprintf("Ready=%s/%s", status, reason), func() error {
		if err := k8s.Get(context.Background(), client.ObjectKeyFromObject(obj), obj); err != nil {
			return err
		}
		hubObj := any(obj).(hubv1alpha1.HubObject)
		condition := meta.FindStatusCondition(hubObj.HubStatus().Conditions, controller.ConditionReady)
		if condition == nil {
			return fmt.Errorf("no Ready condition yet")
		}
		if condition.Status != status || condition.Reason != reason || condition.ObservedGeneration != obj.GetGeneration() {
			return fmt.Errorf("Ready=%s/%s (generation %d of %d): %s", condition.Status, condition.Reason, condition.ObservedGeneration, obj.GetGeneration(), condition.Message)
		}
		return nil
	})
	return obj
}

func edit[T client.Object](t *testing.T, obj T, change func(T)) {
	t.Helper()
	eventually(t, "updating "+obj.GetName(), func() error {
		if err := k8s.Get(context.Background(), client.ObjectKeyFromObject(obj), obj); err != nil {
			return err
		}
		change(obj)
		return k8s.Update(context.Background(), obj)
	})
}

func gone(t *testing.T, obj client.Object) {
	t.Helper()
	eventually(t, obj.GetName()+" is released", func() error {
		err := k8s.Get(context.Background(), client.ObjectKeyFromObject(obj), obj)
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		return fmt.Errorf("still there, finalizers %v", obj.GetFinalizers())
	})
}

func countWrites(server *hubtest.Server, prefix string) int {
	n := 0
	for _, write := range server.Writes() {
		if strings.HasPrefix(write, prefix) {
			n++
		}
	}
	return n
}

func TestSiteIsCreatedUpdatedAndDeleted(t *testing.T) {
	ns, server := setup(t)
	s := site(ns, "gent", "Gent")
	s.Spec.Initials = "GE"
	s.Spec.Color = "#1f6feb"
	s.Spec.Address = &hubv1alpha1.Address{City: "Gent", Country: "Belgium", CountryShort: "BE", Latitude: "51.0543", Longitude: "3.7174"}
	create(t, s)

	s = ready(t, s, metav1.ConditionTrue, controller.ReasonProvisioned)
	stored, ok := server.Site(s.Status.ID)
	if !ok {
		t.Fatalf("status id %q is not a Hub site", s.Status.ID)
	}
	if stored.Username != "Gent" || stored.Initials != "GE" || stored.Color != "#1f6feb" ||
		stored.Address.City != "Gent" || stored.Address.Geometry.Location.Lat != 51.0543 || stored.Address.Geometry.Location.Lng != 3.7174 {
		t.Errorf("Hub site = %+v", stored)
	}
	if len(s.GetFinalizers()) != 1 || s.GetFinalizers()[0] != controller.Finalizer {
		t.Errorf("finalizers = %v", s.GetFinalizers())
	}

	// A rename and a new description are patched onto the same site.
	edit(t, s, func(s *hubv1alpha1.Site) { s.Spec.Name = "Ghent"; s.Spec.Description = "Head office" })
	ready(t, s, metav1.ConditionTrue, controller.ReasonProvisioned)
	eventually(t, "Hub site renamed", func() error {
		stored, _ := server.Site(s.Status.ID)
		if stored.Username != "Ghent" || stored.Name != "Ghent" || stored.Description != "Head office" {
			return fmt.Errorf("Hub site = %+v", stored)
		}
		return nil
	})
	if server.SiteCount() != 1 || countWrites(server, "POST") != 1 {
		t.Errorf("%d sites, writes %v", server.SiteCount(), server.Writes())
	}

	if err := k8s.Delete(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	gone(t, s)
	if server.SiteCount() != 0 {
		t.Errorf("the Hub site was not deleted")
	}
	if n := countWrites(server, "DELETE"); n != 1 {
		t.Errorf("%d DELETE calls, want 1: %v", n, server.Writes())
	}
}

func TestSiteTakesOverAnExistingSiteByName(t *testing.T) {
	ns, server := setup(t)
	id := server.AddSite(hubtest.Site{Name: "Antwerpen", Devices: []string{"camera-1"}})

	s := site(ns, "antwerpen", "Antwerpen")
	s.Spec.Description = "Harbour"
	create(t, s)
	s = ready(t, s, metav1.ConditionTrue, controller.ReasonProvisioned)
	if s.Status.ID != id {
		t.Fatalf("status id %q, want the existing site %q", s.Status.ID, id)
	}
	stored, _ := server.Site(id)
	if stored.Description != "Harbour" || len(stored.Devices) != 1 {
		t.Errorf("Hub site = %+v: the description is set and the devices kept", stored)
	}
	if countWrites(server, "POST") != 0 {
		t.Errorf("writes %v", server.Writes())
	}
}

func TestSiteHubEditsArePutBack(t *testing.T) {
	ns, server := setup(t)
	s := site(ns, "brugge", "Brugge")
	s.Spec.Description = "Shop"
	create(t, s)
	s = ready(t, s, metav1.ConditionTrue, controller.ReasonProvisioned)

	server.EditSite(s.Status.ID, func(site *hubtest.Site) { site.Description = "edited in the UI" })
	eventually(t, "description put back", func() error {
		stored, _ := server.Site(s.Status.ID)
		if stored.Description != "Shop" {
			return fmt.Errorf("description %q", stored.Description)
		}
		return nil
	})

	// Deleted in Hub: created again, and the status follows the new id.
	oldID := s.Status.ID
	server.DeleteSiteNow(oldID)
	eventually(t, "site created again", func() error {
		if err := k8s.Get(context.Background(), client.ObjectKeyFromObject(s), s); err != nil {
			return err
		}
		if s.Status.ID == oldID || s.Status.ID == "" {
			return fmt.Errorf("status id %q", s.Status.ID)
		}
		if _, ok := server.Site(s.Status.ID); !ok {
			return fmt.Errorf("site %s not in Hub", s.Status.ID)
		}
		return nil
	})
}

// A site deleted in Hub before its resource is released without an error,
// and its finalizer does not try twice.
func TestSiteDeletedInHubFirstIsReleased(t *testing.T) {
	ns, server := setup(t)
	s := site(ns, "aalst", "Aalst")
	create(t, s)
	s = ready(t, s, metav1.ConditionTrue, controller.ReasonProvisioned)
	server.DeleteSiteNow(s.Status.ID)
	if err := k8s.Delete(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	gone(t, s)
	if n := countWrites(server, "DELETE"); n != 1 {
		t.Errorf("%d DELETE calls, want 1: %v", n, server.Writes())
	}
}

// The resource changes while the Hub delete runs (Argo CD does this): the
// finalizer is still removed in that pass, with one DELETE (found on staging
// with v0.1.0, which hit a conflict and deleted twice).
func TestSiteChangedDuringDeleteIsReleasedOnce(t *testing.T) {
	ns, server := setup(t)
	s := site(ns, "ronse", "Ronse")
	create(t, s)
	s = ready(t, s, metav1.ConditionTrue, controller.ReasonProvisioned)
	server.DelayDeletes(time.Second)
	if err := k8s.Delete(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	edit(t, s, func(s *hubv1alpha1.Site) {
		if s.Annotations == nil {
			s.Annotations = map[string]string{}
		}
		s.Annotations["example.com/touched"] = "during-delete"
	})
	gone(t, s)
	if n := countWrites(server, "DELETE"); n != 1 {
		t.Errorf("%d DELETE calls, want 1: %v", n, server.Writes())
	}
}

// Two resources for the same Hub site: the second is refused, and deleting
// it leaves the site to the first.
func TestSecondResourceForTheSameSiteIsRefused(t *testing.T) {
	ns, server := setup(t)
	first := site(ns, "kortrijk", "Kortrijk")
	create(t, first)
	first = ready(t, first, metav1.ConditionTrue, controller.ReasonProvisioned)

	second := site(ns, "kortrijk-again", "Kortrijk")
	second.Spec.Description = "competing"
	create(t, second)
	second = ready(t, second, metav1.ConditionFalse, controller.ReasonAlreadyManaged)
	if second.Status.ID != "" {
		t.Errorf("the refused resource recorded id %q", second.Status.ID)
	}
	if stored, _ := server.Site(first.Status.ID); stored.Description == "competing" {
		t.Error("the refused resource changed the Hub site")
	}
	if err := k8s.Delete(context.Background(), second); err != nil {
		t.Fatal(err)
	}
	gone(t, second)
	if _, ok := server.Site(first.Status.ID); !ok {
		t.Error("deleting the refused resource deleted the Hub site")
	}
}

func TestSiteRetainKeepsTheHubSite(t *testing.T) {
	ns, server := setup(t)
	s := site(ns, "leuven", "Leuven")
	s.Spec.DeletionPolicy = hubv1alpha1.DeletionPolicyRetain
	create(t, s)
	s = ready(t, s, metav1.ConditionTrue, controller.ReasonProvisioned)
	if err := k8s.Delete(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	gone(t, s)
	if _, ok := server.Site(s.Status.ID); !ok {
		t.Error("the Hub site was deleted")
	}
}

func TestSiteWaitsForItsSecret(t *testing.T) {
	ns, server := setup(t)
	s := site(ns, "mechelen", "Mechelen")
	s.Spec.HubRef.SecretName = "later"
	create(t, s)
	ready(t, s, metav1.ConditionFalse, controller.ReasonCredentials)

	create(t, hubSecret(ns, "later", server.URL))
	ready(t, s, metav1.ConditionTrue, controller.ReasonProvisioned)
}

func TestSiteRenameOntoAnotherSiteIsRefused(t *testing.T) {
	ns, server := setup(t)
	otherID := server.AddSite(hubtest.Site{Name: "Hasselt"})
	s := site(ns, "genk", "Genk")
	create(t, s)
	s = ready(t, s, metav1.ConditionTrue, controller.ReasonProvisioned)

	edit(t, s, func(s *hubv1alpha1.Site) { s.Spec.Name = "Hasselt" })
	ready(t, s, metav1.ConditionFalse, controller.ReasonNameTaken)
	mine, _ := server.Site(s.Status.ID)
	other, _ := server.Site(otherID)
	if mine.Username != "Genk" || other.Username != "Hasselt" || server.SiteCount() != 2 {
		t.Errorf("Hub changed: %+v, %+v", mine, other)
	}
}

func TestSiteReportsHubRefusals(t *testing.T) {
	ns, server := setup(t)
	server.Fail = 403
	s := site(ns, "namen", "Namen")
	create(t, s)
	ready(t, s, metav1.ConditionFalse, controller.ReasonHubRefused)
}

func TestGroupKeepsWhatTheOperatorDoesNotManage(t *testing.T) {
	ns, server := setup(t)
	id := server.AddGroup(hub.Group{Name: "Doors", GroupType: "custom", Devices: []string{"d1", "d2"}, Sites: []string{"s1"}})

	g := group(ns, "doors", "Doors")
	g.Spec.Description = "All entrances"
	g.Spec.Initials = "DO"
	create(t, g)
	g = ready(t, g, metav1.ConditionTrue, controller.ReasonProvisioned)
	if g.Status.ID != id {
		t.Fatalf("status id %q, want %q", g.Status.ID, id)
	}
	stored, _ := server.Group(id)
	if stored.Description != "All entrances" || stored.Initials != "DO" || stored.GroupType != "custom" ||
		len(stored.Devices) != 2 || len(stored.Sites) != 1 {
		t.Errorf("Hub group = %+v", stored)
	}

	if err := k8s.Delete(context.Background(), g); err != nil {
		t.Fatal(err)
	}
	gone(t, g)
	if server.GroupCount() != 0 {
		t.Error("the Hub group was not deleted")
	}
}

func TestGroupIsCreated(t *testing.T) {
	ns, server := setup(t)
	g := group(ns, "parking", "Parking")
	create(t, g)
	g = ready(t, g, metav1.ConditionTrue, controller.ReasonProvisioned)
	stored, ok := server.Group(g.Status.ID)
	if !ok || stored.Name != "Parking" || stored.Devices == nil || stored.Sites == nil {
		t.Errorf("Hub group = %+v (found %v)", stored, ok)
	}
}

func TestInvalidSpecsAreRejected(t *testing.T) {
	ns, _ := setup(t)
	bad := site(ns, "bad-policy", "Bad")
	bad.Spec.DeletionPolicy = "Orphan"
	if err := k8s.Create(context.Background(), bad); err == nil {
		t.Error("an unknown deletionPolicy was accepted")
	}
	bad = site(ns, "bad-latitude", "Bad")
	bad.Spec.Address = &hubv1alpha1.Address{Latitude: "north"}
	if err := k8s.Create(context.Background(), bad); err == nil {
		t.Error("a latitude that is not a number was accepted")
	}
	bad = site(ns, "no-name", "")
	if err := k8s.Create(context.Background(), bad); err == nil {
		t.Error("an empty name was accepted")
	}
	for _, coordinates := range [][2]string{{"90.1", "0"}, {"-91", "0"}, {"0", "180.5"}, {"0", "-999"}} {
		bad = site(ns, "out-of-range", "Bad")
		bad.Spec.Address = &hubv1alpha1.Address{Latitude: coordinates[0], Longitude: coordinates[1]}
		if err := k8s.Create(context.Background(), bad); err == nil {
			t.Errorf("coordinates %v were accepted", coordinates)
			_ = k8s.Delete(context.Background(), bad)
		}
	}
	good := site(ns, "edges", "Edges")
	good.Spec.Address = &hubv1alpha1.Address{Latitude: "-90", Longitude: "180.0"}
	if err := k8s.Create(context.Background(), good, client.DryRunAll); err != nil {
		t.Errorf("coordinates on the edges were refused: %v", err)
	}

	// The Hub object belongs to the Secret's Hub and project.
	fixed := site(ns, "fixed-ref", "Fixed")
	create(t, fixed)
	fixed.Spec.HubRef.SecretName = "another"
	if err := k8s.Update(context.Background(), fixed); err == nil {
		t.Error("hubRef.secretName could be changed")
	}
}

// readManifests reads every document of a YAML file.
func readManifests(t *testing.T, path ...string) []*unstructured.Unstructured {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(append([]string{"..", ".."}, path...)...))
	if err != nil {
		t.Fatal(err)
	}
	var objects []*unstructured.Unstructured
	for _, doc := range strings.Split(string(data), "\n---\n") {
		obj := &unstructured.Unstructured{}
		if err := yaml.Unmarshal([]byte(doc), &obj.Object); err != nil {
			t.Fatalf("%v: %v", path, err)
		}
		if len(obj.Object) > 0 {
			objects = append(objects, obj)
		}
	}
	return objects
}

// The samples in config/samples must pass the CRD schemas as they are.
func TestSamplesAreValid(t *testing.T) {
	create(t, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "hub-objects"}})
	for _, file := range []string{"site.yaml", "group.yaml", "hub-credentials.yaml", "hub-credentials-access.yaml"} {
		for _, obj := range readManifests(t, "config", "samples", file) {
			if err := k8s.Create(context.Background(), obj, client.DryRunAll); err != nil {
				t.Errorf("%s: %v", file, err)
			}
		}
	}
}

// The generated ClusterRole and the sample Role give the operator what it
// needs and no more: its own resources everywhere, and only the one Secret.
func TestOperatorPermissions(t *testing.T) {
	ctx := context.Background()
	for _, ns := range []string{"operator-system", "rbac-objects", "rbac-elsewhere"} {
		create(t, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}})
	}
	for _, obj := range readManifests(t, "config", "rbac", "role.yaml") {
		create(t, obj)
	}
	for _, obj := range readManifests(t, "config", "rbac", "role_binding.yaml") {
		create(t, obj)
	}
	for _, obj := range readManifests(t, "config", "samples", "hub-credentials-access.yaml") {
		obj.SetNamespace("rbac-objects")
		create(t, obj)
	}
	create(t, hubSecret("rbac-objects", "hub", "https://hub.example"))
	create(t, hubSecret("rbac-objects", "other", "https://hub.example"))
	// Same name, in a namespace that granted nothing.
	create(t, hubSecret("rbac-elsewhere", "hub", "https://hub.example"))

	cfg := rest.CopyConfig(testConfig)
	cfg.Impersonate = rest.ImpersonationConfig{UserName: "system:serviceaccount:operator-system:operator"}
	operator, err := client.New(cfg, client.Options{Scheme: k8s.Scheme()})
	if err != nil {
		t.Fatal(err)
	}
	// Wait until every grant is in effect, so the refusals below are not
	// read before an overly broad grant has propagated.
	var secret corev1.Secret
	eventually(t, "the operator's grants are in effect", func() error {
		if err := operator.List(ctx, &hubv1alpha1.SiteList{}); err != nil {
			return err
		}
		if err := operator.List(ctx, &hubv1alpha1.GroupList{}); err != nil {
			return err
		}
		return operator.Get(ctx, client.ObjectKey{Namespace: "rbac-objects", Name: "hub"}, &secret)
	})
	for _, key := range []client.ObjectKey{
		{Namespace: "rbac-objects", Name: "other"},
		{Namespace: "rbac-elsewhere", Name: "hub"},
	} {
		if err := operator.Get(ctx, key, &secret); !apierrors.IsForbidden(err) {
			t.Errorf("reading Secret %s: %v, want forbidden", key, err)
		}
	}
	if err := operator.List(ctx, &corev1.SecretList{}); !apierrors.IsForbidden(err) {
		t.Errorf("listing Secrets: %v, want forbidden", err)
	}
	if err := operator.List(ctx, &corev1.SecretList{}, client.InNamespace("rbac-objects"),
		client.MatchingFields{"metadata.name": "hub"}); !apierrors.IsForbidden(err) {
		t.Errorf("listing the granted Secret by name: %v, want forbidden", err)
	}
}
