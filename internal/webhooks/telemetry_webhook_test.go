// Copyright 2026 The Sigstore Authors.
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

package webhooks

import (
	"context"
	"fmt"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2" //nolint:revive
	. "github.com/onsi/gomega"    //nolint:revive
	"github.com/sigstore/model-validation-operator/api/v1alpha1"
	"github.com/sigstore/model-validation-operator/internal/constants"
	"github.com/sigstore/model-validation-operator/internal/testutil"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
)

var _ = Describe("Telemetry injection", func() {
	Context("Cluster-scoped TelemetryConfig", func() {
		Name := "test"
		var Namespace string
		var telemetryConfigNames []string

		ctx := context.Background()

		var typeNamespaceName types.NamespacedName

		BeforeEach(func() {
			Namespace = fmt.Sprintf("test-ns-%d", time.Now().UnixNano())
			typeNamespaceName = testutil.CreateTestNamespacedName(Name, Namespace)
			telemetryConfigNames = nil

			By("Creating the Namespace to perform the tests")
			namespace := &corev1.Namespace{
				ObjectMeta: metav1.ObjectMeta{
					Name: Namespace,
				},
			}
			err := k8sClient.Create(ctx, namespace)
			Expect(err).To(Not(HaveOccurred()))

			By("Create ModelValidation resource")
			mv := testutil.CreateTestModelValidation(testutil.TestModelValidationOptions{
				Name:           Name,
				Namespace:      Namespace,
				ConfigType:     "sigstore",
				CertIdentity:   "test@example.com",
				CertOidcIssuer: "https://accounts.google.com",
				ModelPath:      "/path/to/model.onnx",
				SignaturePath:  "/path/to/model.onnx.sig",
			})
			err = k8sClient.Create(ctx, mv)
			Expect(err).To(Not(HaveOccurred()))

			statusTracker.AddModelValidation(ctx, mv)
		})

		AfterEach(func() {
			By("Deleting the TelemetryConfig resources")
			for _, name := range telemetryConfigNames {
				_ = k8sClient.Delete(ctx, &v1alpha1.TelemetryConfig{
					ObjectMeta: metav1.ObjectMeta{Name: name},
				})
				// TelemetryConfigs are cluster-scoped, so a leftover from a
				// failed test would keep matching pods in other tests'
				// namespaces. Wait until it is actually gone from the
				// webhook's cache: the webhook reads through the manager's
				// client, which can briefly lag behind the API server after
				// a delete.
				Eventually(ctx, func(ctx context.Context) bool {
					err := cachedClient.Get(ctx, types.NamespacedName{Name: name}, &v1alpha1.TelemetryConfig{})
					return apierrors.IsNotFound(err)
				}, 5*time.Second).Should(BeTrue())
			}

			By("Deleting the ModelValidation resource")
			_ = k8sClient.Delete(ctx, &v1alpha1.ModelValidation{
				ObjectMeta: metav1.ObjectMeta{
					Name:      Name,
					Namespace: Namespace,
				},
			})

			By("Deleting the Namespace to perform the tests")
			_ = k8sClient.Delete(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: Namespace}})
		})

		// createTelemetryConfig creates a cluster-scoped TelemetryConfig (no namespace)
		// and registers it for cleanup.
		createTelemetryConfig := func(
			name string, nsSelector *metav1.LabelSelector, endpoint string,
		) {
			tc := &v1alpha1.TelemetryConfig{
				ObjectMeta: metav1.ObjectMeta{Name: name},
				Spec: v1alpha1.TelemetryConfigSpec{
					NamespaceSelector: nsSelector,
					Tracing: v1alpha1.TracingConfig{
						Enabled:  true,
						Endpoint: endpoint,
						Insecure: ptr.To(true),
					},
				},
			}
			telemetryConfigNames = append(telemetryConfigNames, name)
			Expect(k8sClient.Create(ctx, tc)).To(Succeed())

			// The webhook reads through the manager's informer-backed
			// client, which can briefly lag behind the API server. Wait
			// until the config is visible to the webhook before creating
			// pods that depend on it.
			Eventually(ctx, func(ctx context.Context) error {
				return cachedClient.Get(ctx, types.NamespacedName{Name: name}, &v1alpha1.TelemetryConfig{})
			}, 5*time.Second).Should(Succeed())
		}

		// createLabeledPodAndGetInitContainer creates a labeled pod and returns the
		// injected validation init container.
		createLabeledPodAndGetInitContainer := func() corev1.Container {
			By("create labeled pod")
			instance := testutil.CreateTestPod(testutil.TestPodOptions{
				Name:      Name,
				Namespace: Namespace,
				Labels:    map[string]string{constants.ModelValidationLabel: Name},
			})
			Expect(k8sClient.Create(ctx, instance)).To(Succeed())

			found := &corev1.Pod{}
			Eventually(ctx, func(g Gomega, ctx context.Context) []corev1.Container {
				g.Expect(k8sClient.Get(ctx, typeNamespaceName, found)).To(Succeed())
				return found.Spec.InitContainers
			}, 5*time.Second).Should(HaveLen(1))

			initContainer := found.Spec.InitContainers[0]
			Expect(initContainer.Name).To(Equal(constants.ModelValidationInitContainerName))
			return initContainer
		}

		envValue := func(c corev1.Container, name string) (string, bool) {
			for _, e := range c.Env {
				if e.Name == name {
					return e.Value, true
				}
			}
			return "", false
		}

		It("Should inject OTEL env vars from a cluster-scoped TelemetryConfig", func() {
			createTelemetryConfig("tc-all", &metav1.LabelSelector{}, "http://otel-collector.monitoring:4317")

			c := createLabeledPodAndGetInitContainer()

			Expect(c.Env).To(ContainElements(
				corev1.EnvVar{Name: "OTEL_SERVICE_NAME", Value: "validation-agent"},
				corev1.EnvVar{Name: "OTEL_EXPORTER_OTLP_ENDPOINT", Value: "http://otel-collector.monitoring:4317"},
				corev1.EnvVar{Name: "OTEL_EXPORTER_OTLP_INSECURE", Value: "true"},
			))
		})

		It("Should not inject telemetry when namespaceSelector does not match", func() {
			createTelemetryConfig("tc-nomatch", &metav1.LabelSelector{
				MatchLabels: map[string]string{"telemetry": "definitely-not-set"},
			}, "http://otel-collector.monitoring:4317")

			c := createLabeledPodAndGetInitContainer()

			for _, e := range c.Env {
				Expect(strings.HasPrefix(e.Name, "OTEL_")).To(BeFalse(),
					fmt.Sprintf("unexpected telemetry env var %s", e.Name))
			}
		})

		It("Should prefer the most specific TelemetryConfig", func() {
			createTelemetryConfig("tc-broad", nil, "http://broad:4317")
			createTelemetryConfig("tc-specific", &metav1.LabelSelector{
				MatchExpressions: []metav1.LabelSelectorRequirement{{
					Key:      "kubernetes.io/metadata.name",
					Operator: metav1.LabelSelectorOpIn,
					Values:   []string{Namespace},
				}},
			}, "http://specific:4317")

			c := createLabeledPodAndGetInitContainer()

			endpoint, ok := envValue(c, "OTEL_EXPORTER_OTLP_ENDPOINT")
			Expect(ok).To(BeTrue())
			Expect(endpoint).To(Equal("http://specific:4317"))
		})

		It("Should break specificity ties by name", func() {
			createTelemetryConfig("tc-bbb", nil, "http://bbb:4317")
			createTelemetryConfig("tc-aaa", nil, "http://aaa:4317")

			c := createLabeledPodAndGetInitContainer()

			endpoint, ok := envValue(c, "OTEL_EXPORTER_OTLP_ENDPOINT")
			Expect(ok).To(BeTrue())
			Expect(endpoint).To(Equal("http://aaa:4317"))
		})
	})
})
