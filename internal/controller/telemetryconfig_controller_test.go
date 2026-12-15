package controller

import (
	"context"

	. "github.com/onsi/ginkgo/v2" //nolint:revive
	. "github.com/onsi/gomega"    //nolint:revive

	"github.com/sigstore/model-validation-operator/api/v1alpha1"
	"github.com/sigstore/model-validation-operator/internal/testutil"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

var _ = Describe("TelemetryConfigReconciler", func() {
	It("should reconcile a cluster-scoped TelemetryConfig and update status", func() {
		ctx := context.Background()

		tc := &v1alpha1.TelemetryConfig{
			ObjectMeta: metav1.ObjectMeta{Name: "tc-cluster"},
			Spec: v1alpha1.TelemetryConfigSpec{
				Tracing: v1alpha1.TracingConfig{
					Enabled:  true,
					Endpoint: "http://otel:4317",
				},
			},
		}
		ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "default"}}
		mv := testutil.CreateTestModelValidation(testutil.TestModelValidationOptions{
			Name:      "test-mv",
			Namespace: "default",
		})

		fakeClient := testutil.SetupFakeClientWithObjects(tc, ns, mv)
		reconciler := &TelemetryConfigReconciler{
			Client: fakeClient,
			Scheme: runtime.NewScheme(),
		}

		// Cluster-scoped: the request carries no namespace.
		req := reconcile.Request{NamespacedName: types.NamespacedName{Name: "tc-cluster"}}
		_, err := reconciler.Reconcile(ctx, req)
		Expect(err).NotTo(HaveOccurred())

		updated := &v1alpha1.TelemetryConfig{}
		Expect(fakeClient.Get(ctx, types.NamespacedName{Name: "tc-cluster"}, updated)).To(Succeed())
		Expect(updated.Status.MatchedNamespaceCount).To(BeNumerically(">=", 1))
		Expect(updated.Status.MatchedModelValidationCount).To(BeEquivalentTo(1))
		ready := meta.FindStatusCondition(updated.Status.Conditions, "Ready")
		Expect(ready).NotTo(BeNil())
		Expect(ready.Status).To(Equal(metav1.ConditionTrue))
	})
})
