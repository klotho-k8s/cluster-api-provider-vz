/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

// Command manager runs the Cluster API infrastructure provider for Apple's
// Virtualization.framework (vz).
//
// The controller is an ordinary Linux pod. It never links Virtualization.framework
// (which is macOS/cgo only): it drives VMs by calling capvz-daemon on the Mac host
// over an authenticated, TLS gRPC API. The daemon manages one launchd-supervised
// capvz-runner process per VM. See the README.
package main

import (
	"flag"
	"os"
	"time"

	"github.com/spf13/pflag"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/klog/v2"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
	"sigs.k8s.io/cluster-api/util/flags"
	"sigs.k8s.io/cluster-api/util/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/healthz"

	// Import all Kubernetes client auth plugins to make exec-entrypoint and run
	// able to use them.
	_ "k8s.io/client-go/plugin/pkg/client/auth"

	infrav1 "github.com/klotho-k8s/cluster-api-provider-vz/api/v1alpha1"
	"github.com/klotho-k8s/cluster-api-provider-vz/internal/controller"
)

var (
	scheme   = runtime.NewScheme()
	setupLog = ctrl.Log.WithName("setup")

	enableLeaderElection bool
	probeAddr            string
	managerOptions       = flags.ManagerOptions{}
)

func init() {
	_ = clientgoscheme.AddToScheme(scheme)
	_ = clusterv1.AddToScheme(scheme)
	_ = infrav1.AddToScheme(scheme)
}

func main() {
	ctrl.SetLogger(klog.Background())
	klog.InitFlags(nil)

	fs := pflag.CommandLine
	fs.StringVar(&probeAddr, "health-probe-bind-address", ":8081", "The address the probe endpoint binds to.")
	fs.BoolVar(&enableLeaderElection, "leader-elect", false,
		"Enable leader election for controller manager. Ensures there is only one active controller manager.")
	var daemonEndpoint, daemonCA string
	var daemonInsecure bool
	fs.StringVar(&daemonEndpoint, "vz-daemon-endpoint", os.Getenv("VZ_DAEMON_ENDPOINT"), "gRPC endpoint of the capvz-daemon on the Mac host (host:port); required")
	fs.StringVar(&daemonCA, "vz-daemon-ca", "", "CA certificate file to trust for the daemon TLS connection (system roots if empty)")
	fs.BoolVar(&daemonInsecure, "vz-daemon-insecure", false, "disable TLS to the daemon (development only)")
	flags.AddManagerOptions(fs, &managerOptions)
	fs.AddGoFlagSet(flag.CommandLine)
	pflag.Parse()

	_, metricsOptions, err := flags.GetManagerOptions(managerOptions)
	if err != nil {
		setupLog.Error(err, "unable to start manager: invalid flags")
		os.Exit(1)
	}

	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme:                 scheme,
		Metrics:                *metricsOptions,
		HealthProbeBindAddress: probeAddr,
		LeaderElection:         enableLeaderElection,
		LeaderElectionID:       "controller-leader-elect-capi-vz",
		LeaseDuration:          durationPtr(15 * time.Second),
		RenewDeadline:          durationPtr(10 * time.Second),
		RetryPeriod:            durationPtr(2 * time.Second),
	})
	if err != nil {
		setupLog.Error(err, "unable to start manager")
		os.Exit(1)
	}

	record.InitFromRecorder(mgr.GetEventRecorderFor("vz-controller"))

	ctx := ctrl.SetupSignalHandler()

	vzClient, err := newVZClient(daemonEndpoint, daemonCA, os.Getenv("VZ_DAEMON_TOKEN"), daemonInsecure)
	if err != nil {
		setupLog.Error(err, "unable to build the vz client")
		os.Exit(1)
	}

	if err := (&controller.VZClusterReconciler{
		Client:   mgr.GetClient(),
		Scheme:   mgr.GetScheme(),
		Recorder: mgr.GetEventRecorderFor("vzcluster-controller"),
	}).SetupWithManager(ctx, mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "VZCluster")
		os.Exit(1)
	}
	if err := (&controller.VZMachineReconciler{
		Client:   mgr.GetClient(),
		Scheme:   mgr.GetScheme(),
		Recorder: mgr.GetEventRecorderFor("vzmachine-controller"),
		VZClient: vzClient,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "VZMachine")
		os.Exit(1)
	}

	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up health check")
		os.Exit(1)
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up ready check")
		os.Exit(1)
	}

	setupLog.Info("starting manager")
	if err := mgr.Start(ctx); err != nil {
		setupLog.Error(err, "problem running manager")
		os.Exit(1)
	}
}

func durationPtr(d time.Duration) *time.Duration { return &d }
