// Package controller provides controllers for managing ModelValidation resources
package controller

import (
	"context"
	"time"

	"github.com/sigstore/model-validation-operator/internal/constants"
	"github.com/sigstore/model-validation-operator/internal/metrics"
	"github.com/sigstore/model-validation-operator/internal/tracker"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

// PodReconciler reconciles Pod objects to track injected pods
type PodReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Tracker tracker.StatusTracker
}

// +kubebuilder:rbac:groups="",resources=pods,verbs=get;list;watch;update
// +kubebuilder:rbac:groups="",resources=pods/finalizers,verbs=update
// +kubebuilder:rbac:groups=ml.sigstore.dev,resources=modelvalidations,verbs=get;list
// +kubebuilder:rbac:groups=ml.sigstore.dev,resources=modelvalidations/status,verbs=update

// Reconcile handles pod events to update ModelValidation status
func (r *PodReconciler) Reconcile(ctx context.Context, req ctrl.Request) (result ctrl.Result, err error) {
	start := time.Now()
	defer func() {
		metrics.RecordReconcile(ctx, "pod", reconcileResult(err), time.Since(start))
	}()

	logger := log.FromContext(ctx)

	pod := &corev1.Pod{}
	if err := r.Get(ctx, req.NamespacedName, pod); err != nil {
		if errors.IsNotFound(err) {
			logger.V(1).Info("Pod deleted, removing from tracking", "pod", req.NamespacedName)
			if err := r.Tracker.RemovePodByName(ctx, req.NamespacedName); err != nil {
				logger.Error(err, "Failed to remove deleted pod from tracking", "pod", req.NamespacedName)
				return reconcile.Result{}, err
			}
			return reconcile.Result{}, nil
		}
		return reconcile.Result{}, err
	}

	if !pod.DeletionTimestamp.IsZero() {
		logger.Info("Handling pod deletion", "pod", req.NamespacedName)

		if err := r.Tracker.RemovePodEvent(ctx, pod.UID); err != nil {
			logger.Error(err, "Failed to remove pod from tracking")
			return reconcile.Result{}, err
		}

		if controllerutil.ContainsFinalizer(pod, constants.ModelValidationFinalizer) {
			controllerutil.RemoveFinalizer(pod, constants.ModelValidationFinalizer)
			if err := r.Update(ctx, pod); err != nil {
				logger.Error(err, "Failed to remove finalizer from pod")
				return reconcile.Result{}, err
			}
		}

		logger.Info("Successfully handled pod deletion", "pod", req.NamespacedName)
		return reconcile.Result{}, nil
	}

	modelValidationName, ok := pod.Labels[constants.ModelValidationLabel]
	if !ok || modelValidationName == "" {
		if controllerutil.ContainsFinalizer(pod, constants.ModelValidationFinalizer) {
			controllerutil.RemoveFinalizer(pod, constants.ModelValidationFinalizer)
			if err := r.Update(ctx, pod); err != nil {
				logger.Error(err, "Failed to remove finalizer from unlabeled pod", "pod", req.NamespacedName)
				return reconcile.Result{}, err
			}
		}
		if err := r.Tracker.RemovePodByName(ctx, req.NamespacedName); err != nil {
			logger.Error(err, "Failed to remove pod without label from tracking", "pod", req.NamespacedName)
			return reconcile.Result{}, err
		}
		return reconcile.Result{}, nil
	}
	if err := r.Tracker.ProcessPodEvent(ctx, pod); err != nil {
		logger.Error(err, "Failed to process pod event")
		return reconcile.Result{}, err
	}

	return reconcile.Result{}, nil
}

// SetupWithManager sets up the controller with the Manager
func (r *PodReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&corev1.Pod{}).
		WithEventFilter(labeledPodPredicates()).
		Complete(r)
}

// labeledPodPredicates filters pod events to those carrying the ModelValidation
// label, so the reconciler is not triggered by unrelated pods in the cluster.
// Updates are also admitted when the label was removed, so the reconciler can
// clean up finalizers and tracker state on formerly labeled pods.
// Note: this reduces reconcile churn but not informer cache memory, which still
// holds all pods cluster-wide.
func labeledPodPredicates() predicate.Predicate {
	hasLabel := func(obj client.Object) bool {
		return obj.GetLabels()[constants.ModelValidationLabel] != ""
	}
	return predicate.Funcs{
		CreateFunc:  func(e event.CreateEvent) bool { return hasLabel(e.Object) },
		UpdateFunc:  func(e event.UpdateEvent) bool { return hasLabel(e.ObjectNew) || hasLabel(e.ObjectOld) },
		DeleteFunc:  func(e event.DeleteEvent) bool { return hasLabel(e.Object) },
		GenericFunc: func(e event.GenericEvent) bool { return hasLabel(e.Object) },
	}
}
