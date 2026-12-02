// Copyright 2025 The Sigstore Authors.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package main provides the entry point for the model validation operator
package main

import (
	"context"
	"crypto/tls"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sigstore/model-validation-operator/internal/constants"
	"github.com/sigstore/model-validation-operator/internal/controller"
	"github.com/sigstore/model-validation-operator/internal/metrics"
	"github.com/sigstore/model-validation-operator/internal/servicemonitor"
	"github.com/sigstore/model-validation-operator/internal/tracker"
	"github.com/sigstore/model-validation-operator/internal/utils"
	"github.com/sigstore/model-validation-operator/internal/webhooks"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	// Import all Kubernetes client auth plugins (e.g. Azure, GCP, OIDC, etc.)
	// to ensure that exec-entrypoint and run can make use of them.
	_ "k8s.io/client-go/plugin/pkg/client/auth"

	monitoringv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/certwatcher"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	"sigs.k8s.io/controller-runtime/pkg/metrics/filters"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"

	mlv1alpha1 "github.com/sigstore/model-validation-operator/api/v1alpha1"
	// +kubebuilder:scaffold:imports
)

const (
	// Default configuration values for the status tracker
	defaultDebounceDuration    = 500 * time.Millisecond
	defaultRetryBaseDelay      = 100 * time.Millisecond
	defaultRetryMaxDelay       = 16 * time.Second
	defaultRateLimitQPS        = 10.0
	defaultRateLimitBurst      = 100
	defaultStatusUpdateTimeout = 30 * time.Second
)

var (
	scheme   = runtime.NewScheme()
	setupLog = ctrl.Log.WithName("setup")
)

func init() {
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))

	utilruntime.Must(mlv1alpha1.AddToScheme(scheme))
	utilruntime.Must(monitoringv1.AddToScheme(scheme))
	// +kubebuilder:scaffold:scheme
}

// nolint:gocyclo
func main() {
	var metricsAddr string
	var metricsCertPath, metricsCertName, metricsCertKey string
	var webhookCertPath, webhookCertName, webhookCertKey string
	var enableLeaderElection bool
	var probeAddr string
	var secureMetrics bool
	var enableHTTP2 bool
	var disableWebhook bool
	var forceLegacySidecar bool
	var enableServiceMonitor bool
	var tlsOpts []func(*tls.Config)

	// Status tracker configuration
	var debounceDuration time.Duration
	var retryBaseDelay time.Duration
	var retryMaxDelay time.Duration
	var rateLimitQPS float64
	var rateLimitBurst int
	var statusUpdateTimeout time.Duration
	flag.StringVar(&metricsAddr, "metrics-bind-address", "0", "The address the metrics endpoint binds to. "+
		"Use :8443 for HTTPS or :8080 for HTTP, or leave as 0 to disable the metrics service.")
	flag.StringVar(&probeAddr, "health-probe-bind-address", ":8081", "The address the probe endpoint binds to.")
	flag.BoolVar(&enableLeaderElection, "leader-elect", false,
		"Enable leader election for controller manager. "+
			"Enabling this will ensure there is only one active controller manager.")
	flag.BoolVar(&secureMetrics, "metrics-secure", true,
		"If set, the metrics endpoint is served securely via HTTPS. Use --metrics-secure=false to use HTTP instead.")
	flag.StringVar(&webhookCertPath, "webhook-cert-path", "", "The directory that contains the webhook certificate.")
	flag.StringVar(&webhookCertName, "webhook-cert-name", "tls.crt", "The name of the webhook certificate file.")
	flag.StringVar(&webhookCertKey, "webhook-cert-key", "tls.key", "The name of the webhook key file.")
	flag.StringVar(&metricsCertPath, "metrics-cert-path", "",
		"The directory that contains the metrics server certificate.")
	flag.StringVar(&metricsCertName, "metrics-cert-name", "tls.crt", "The name of the metrics server certificate file.")
	flag.StringVar(&metricsCertKey, "metrics-cert-key", "tls.key", "The name of the metrics server key file.")
	flag.BoolVar(&enableHTTP2, "enable-http2", false,
		"If set, HTTP/2 will be enabled for the metrics and webhook servers")
	flag.BoolVar(&disableWebhook, "disable-webhook", false,
		"Disable the webhook server for development environments without certificates.")
	utils.BoolFlagOrEnv(&forceLegacySidecar, "force-legacy-sidecar",
		"FORCE_LEGACY_SIDECAR", false,
		"Force legacy sidecar mode for continuous validation, even on clusters that support native sidecars.")
	utils.StringFlagOrEnv(&constants.ModelValidationAgentImage,
		"validation-agent-image",
		"VALIDATION_AGENT_IMAGE",
		constants.ModelValidationAgentImage,
		"Validation agent image to be used.")
	utils.BoolFlagOrEnv(&enableServiceMonitor, "enable-service-monitor",
		"ENABLE_SERVICE_MONITOR", false,
		"Automatically create a Prometheus ServiceMonitor for the operator metrics endpoint.")

	// Status tracker configuration flags
	flag.DurationVar(&debounceDuration, "debounce-duration", defaultDebounceDuration,
		"Time to wait for more changes before updating status")
	flag.DurationVar(&retryBaseDelay, "retry-base-delay", defaultRetryBaseDelay,
		"Base delay for exponential backoff retries")
	flag.DurationVar(&retryMaxDelay, "retry-max-delay", defaultRetryMaxDelay,
		"Maximum delay for exponential backoff retries")
	flag.Float64Var(&rateLimitQPS, "rate-limit-qps", defaultRateLimitQPS,
		"Overall rate limit for status updates (queries per second)")
	flag.IntVar(&rateLimitBurst, "rate-limit-burst", defaultRateLimitBurst,
		"Burst capacity for overall rate limit")
	flag.DurationVar(&statusUpdateTimeout, "status-update-timeout", defaultStatusUpdateTimeout,
		"Timeout for status update operations")
	opts := zap.Options{
		Development: true,
	}
	opts.BindFlags(flag.CommandLine)
	flag.Parse()

	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&opts)))

	// Reject mutable or malformed agent image references early: the value is
	// injected directly into user pods, so a bad override must fail startup
	// rather than propagate to workload specs. This must run after
	// ctrl.SetLogger — before it, setupLog routes to a no-op sink and the
	// fatal error would never reach the container's log stream.
	if err := utils.ValidateImageRef(constants.ModelValidationAgentImage); err != nil {
		setupLog.Error(err, "invalid validation agent image reference")
		os.Exit(1)
	}

	otelShutdown, err := metrics.SetupOTelMetrics()
	if err != nil {
		setupLog.Error(err, "unable to set up OTel metrics")
		os.Exit(1)
	}
	defer func() {
		if err := otelShutdown(context.Background()); err != nil {
			setupLog.Error(err, "error shutting down OTel metrics")
		}
	}()

	// if the enable-http2 flag is false (the default), http/2 should be disabled
	// due to its vulnerabilities. More specifically, disabling http/2 will
	// prevent from being vulnerable to the HTTP/2 Stream Cancellation and
	// Rapid Reset CVEs. For more information see:
	// - https://github.com/advisories/GHSA-qppj-fm5r-hxr3
	// - https://github.com/advisories/GHSA-4374-p667-p6c8
	disableHTTP2 := func(c *tls.Config) {
		setupLog.Info("disabling http/2")
		c.NextProtos = []string{"http/1.1"}
	}

	if !enableHTTP2 {
		tlsOpts = append(tlsOpts, disableHTTP2)
	}

	// Create watchers for metrics and webhooks certificates
	var metricsCertWatcher, webhookCertWatcher *certwatcher.CertWatcher

	var webhookServer webhook.Server
	if !disableWebhook {
		// Initial webhook TLS options
		webhookTLSOpts := tlsOpts

		if len(webhookCertPath) > 0 {
			setupLog.Info("Initializing webhook certificate watcher using provided certificates",
				"webhook-cert-path", webhookCertPath, "webhook-cert-name", webhookCertName, "webhook-cert-key", webhookCertKey)

			var err error
			webhookCertWatcher, err = certwatcher.New(
				filepath.Join(webhookCertPath, webhookCertName),
				filepath.Join(webhookCertPath, webhookCertKey),
			)
			if err != nil {
				setupLog.Error(err, "Failed to initialize webhook certificate watcher")
				os.Exit(1)
			}

			webhookTLSOpts = append(webhookTLSOpts, func(config *tls.Config) {
				config.GetCertificate = webhookCertWatcher.GetCertificate
			})
		}

		webhookServer = webhook.NewServer(webhook.Options{
			TLSOpts: webhookTLSOpts,
		})
	} else {
		setupLog.Info("Webhooks are disabled")
	}

	// Metrics endpoint is enabled in 'config/default/kustomization.yaml'. The Metrics options configure the server.
	// More info:
	// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.20.4/pkg/metrics/server
	// - https://book.kubebuilder.io/reference/metrics.html
	metricsServerOptions := metricsserver.Options{
		BindAddress:   metricsAddr,
		SecureServing: secureMetrics,
		TLSOpts:       tlsOpts,
	}

	if secureMetrics {
		// FilterProvider is used to protect the metrics endpoint with authn/authz.
		// These configurations ensure that only authorized users and service accounts
		// can access the metrics endpoint. The RBAC are configured in 'config/rbac/kustomization.yaml'. More info:
		// https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.20.4/pkg/metrics/filters#WithAuthenticationAndAuthorization
		metricsServerOptions.FilterProvider = filters.WithAuthenticationAndAuthorization
	}

	// If the certificate is not specified, controller-runtime will automatically
	// generate self-signed certificates for the metrics server. While convenient for development and testing,
	// this setup is not recommended for production.
	//
	// TODO(user): If you enable certManager, uncomment the following lines:
	// - [METRICS-WITH-CERTS] at config/default/kustomization.yaml to generate and use certificates
	// managed by cert-manager for the metrics server.
	// - [PROMETHEUS-WITH-CERTS] at config/prometheus/kustomization.yaml for TLS certification.
	if len(metricsCertPath) > 0 {
		setupLog.Info("Initializing metrics certificate watcher using provided certificates",
			"metrics-cert-path", metricsCertPath, "metrics-cert-name", metricsCertName, "metrics-cert-key", metricsCertKey)

		var err error
		metricsCertWatcher, err = certwatcher.New(
			filepath.Join(metricsCertPath, metricsCertName),
			filepath.Join(metricsCertPath, metricsCertKey),
		)
		if err != nil {
			setupLog.Error(err, "Failed to initialize metrics certificate watcher")
			os.Exit(1)
		}

		metricsServerOptions.TLSOpts = append(metricsServerOptions.TLSOpts, func(config *tls.Config) {
			config.GetCertificate = metricsCertWatcher.GetCertificate
		})
	}

	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme:                 scheme,
		Metrics:                metricsServerOptions,
		WebhookServer:          webhookServer,
		HealthProbeBindAddress: probeAddr,
		LeaderElection:         enableLeaderElection,
		LeaderElectionID:       "2b2639c9.sigstore.dev",
		// LeaderElectionReleaseOnCancel defines if the leader should step down voluntarily
		// when the Manager ends. This requires the binary to immediately end when the
		// Manager is stopped, otherwise, this setting is unsafe. Setting this significantly
		// speeds up voluntary leader transitions as the new leader don't have to wait
		// LeaseDuration time first.
		//
		// In the default scaffold provided, the program ends immediately after
		// the manager stops, so would be fine to enable this option. However,
		// if you are doing or is intended to do any operation such as perform cleanups
		// after the manager stops then its usage might be unsafe.
		// LeaderElectionReleaseOnCancel: true,
	})
	if err != nil {
		setupLog.Error(err, "unable to start manager")
		os.Exit(1)
	}

	// +kubebuilder:scaffold:builder

	if metricsCertWatcher != nil {
		setupLog.Info("Adding metrics certificate watcher to manager")
		if err := mgr.Add(metricsCertWatcher); err != nil {
			setupLog.Error(err, "unable to add metrics certificate watcher to manager")
			os.Exit(1)
		}
	}

	if webhookCertWatcher != nil {
		setupLog.Info("Adding webhook certificate watcher to manager")
		if err := mgr.Add(webhookCertWatcher); err != nil {
			setupLog.Error(err, "unable to add webhook certificate watcher to manager")
			os.Exit(1)
		}
	}

	if enableServiceMonitor {
		smCreator := servicemonitor.NewCreator(mgr.GetClient(), mgr.GetConfig(), servicemonitor.Options{
			Namespace: os.Getenv("POD_NAMESPACE"),
			PortName:  "https",
			Path:      "/metrics",
			Secure:    secureMetrics,
		})
		if err := mgr.Add(smCreator); err != nil {
			setupLog.Error(err, "unable to add ServiceMonitor creator")
			os.Exit(1)
		}
	}

	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up health check")
		os.Exit(1)
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up ready check")
		os.Exit(1)
	}

	if !disableWebhook {
		nativeSidecarSupport, err := webhooks.NativeSidecarSupport(mgr.GetConfig())
		if err != nil {
			setupLog.Error(err, "failed to detect native sidecar support, assuming not supported")
			nativeSidecarSupport = false
		}
		if forceLegacySidecar {
			setupLog.Info("Forcing legacy sidecar mode (--force-legacy-sidecar is set)")
			nativeSidecarSupport = false
		}
		setupLog.Info("Kubernetes sidecar support", "nativeSidecars", nativeSidecarSupport)

		decoder := admission.NewDecoder(mgr.GetScheme())
		interceptor := webhooks.NewPodInterceptor(mgr.GetClient(), decoder, nativeSidecarSupport)
		mgr.GetWebhookServer().Register("/mutate-v1-pod", &admission.Webhook{
			Handler: interceptor,
		})
	}

	statusTracker := tracker.NewStatusTracker(mgr.GetClient(), tracker.StatusTrackerConfig{
		DebounceDuration:    debounceDuration,
		RetryBaseDelay:      retryBaseDelay,
		RetryMaxDelay:       retryMaxDelay,
		RateLimitQPS:        rateLimitQPS,
		RateLimitBurst:      rateLimitBurst,
		StatusUpdateTimeout: statusUpdateTimeout,
	})
	defer statusTracker.Stop()

	podReconciler := &controller.PodReconciler{
		Client:  mgr.GetClient(),
		Scheme:  mgr.GetScheme(),
		Tracker: statusTracker,
	}
	if err := podReconciler.SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create pod controller")
		os.Exit(1)
	}

	mvReconciler := &controller.ModelValidationReconciler{
		Client:  mgr.GetClient(),
		Scheme:  mgr.GetScheme(),
		Tracker: statusTracker,
	}
	if err := mvReconciler.SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create ModelValidation controller")
		os.Exit(1)
	}

	tcReconciler := &controller.TelemetryConfigReconciler{
		Client: mgr.GetClient(),
		Scheme: mgr.GetScheme(),
	}
	if err := tcReconciler.SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create TelemetryConfig controller")
		os.Exit(1)
	}

	operatorNamespace := getOperatorNamespace()
	if operatorNamespace == "" {
		setupLog.Info("operator namespace not found, skipping NetworkPolicy install (set POD_NAMESPACE for local runs)")
	} else {
		directClient, err := client.New(mgr.GetConfig(), client.Options{Scheme: mgr.GetScheme()})
		if err != nil {
			setupLog.Error(err, "unable to create client for NetworkPolicy install")
			os.Exit(1)
		}
		if err := controller.InstallNetworkPolicy(context.TODO(), directClient, operatorNamespace); err != nil {
			setupLog.Error(err, "unable to install NetworkPolicy")
			os.Exit(1)
		}
	}

	setupLog.Info("starting manager")
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		setupLog.Error(err, "problem running manager")
		os.Exit(1)
	}
}

const namespaceFile = "/var/run/secrets/kubernetes.io/serviceaccount/namespace"

func getOperatorNamespace() string {
	if ns := os.Getenv("POD_NAMESPACE"); ns != "" {
		return ns
	}
	data, err := os.ReadFile(namespaceFile)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}
