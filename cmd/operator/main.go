// Command operator runs the Kubernetes operator that provisions Hub objects
// (sites and groups) through the hub-api.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	hubv1alpha1 "github.com/uug-ai/operator/api/v1alpha1"
	"github.com/uug-ai/operator/internal/controller"
)

// version is set at build time.
var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(version)
		return
	}

	var (
		metricsAddr      string
		probeAddr        string
		leaderElect      bool
		resync           time.Duration
		credentialsRetry time.Duration
	)
	flag.StringVar(&metricsAddr, "metrics-bind-address", ":8080", "Address the Prometheus metrics endpoint listens on; 0 turns it off.")
	flag.StringVar(&probeAddr, "health-probe-bind-address", ":8081", "Address the health and readiness probes listen on.")
	flag.BoolVar(&leaderElect, "leader-elect", false, "Elect a leader, so only one replica reconciles at a time.")
	flag.DurationVar(&resync, "resync-period", 10*time.Minute, "How often each resource is compared with Hub when nothing changes.")
	flag.DurationVar(&credentialsRetry, "credentials-retry", time.Minute, "How soon a resource whose Hub Secret is missing is tried again.")
	zapOpts := zap.Options{}
	zapOpts.BindFlags(flag.CommandLine)
	flag.Parse()
	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&zapOpts)))
	setupLog := ctrl.Log.WithName("setup")

	scheme := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(hubv1alpha1.AddToScheme(scheme))

	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme:                 scheme,
		Metrics:                metricsserver.Options{BindAddress: metricsAddr},
		HealthProbeBindAddress: probeAddr,
		LeaderElection:         leaderElect,
		LeaderElectionID:       "operator.hub.uug.ai",
	})
	if err != nil {
		setupLog.Error(err, "creating the manager")
		os.Exit(1)
	}

	opts := controller.Options{
		Resync:           resync,
		CredentialsRetry: credentialsRetry,
		UserAgent:        "uug-ai-operator/" + version,
	}
	if err := controller.SetupSites(mgr, opts); err != nil {
		setupLog.Error(err, "setting up the site controller")
		os.Exit(1)
	}
	if err := controller.SetupGroups(mgr, opts); err != nil {
		setupLog.Error(err, "setting up the group controller")
		os.Exit(1)
	}
	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		setupLog.Error(err, "adding the health check")
		os.Exit(1)
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		setupLog.Error(err, "adding the readiness check")
		os.Exit(1)
	}

	setupLog.Info("starting", "version", version)
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		setupLog.Error(err, "running the manager")
		os.Exit(1)
	}
}
