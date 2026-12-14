//go:build integration

/*
Copyright 2025.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package e2e

import (
	"fmt"
	"time"

	_ "embed"

	. "github.com/onsi/ginkgo/v2" //nolint:revive
	. "github.com/onsi/gomega"    //nolint:revive
	corev1 "k8s.io/api/core/v1"

	"github.com/sigstore/model-validation-operator/internal/constants"
	utils "github.com/sigstore/model-validation-operator/test/utils"
)

const watchFilterModelName = "watch-filter-test-model"
const watchFilterUnlabeledPodName = "watch-filter-unlabeled-pod"
const watchFilterLabeledPodName = "watch-filter-labeled-pod"

// podReconcileCount returns the current pod-controller reconcile count from
// the operator's metrics endpoint.
func podReconcileCount() int {
	return utils.ExtractMetricValue(utils.GetMetricsOutput(operatorNamespace, curlMetricsPodName),
		"reconcile_count_total",
		map[string]string{"controller": "pod", "result": "success"})
}

var _ = Describe("Pod Watch Event Filtering", Ordered, func() {
	Context("ModelValidation label predicate", func() {
		It("should not reconcile unlabeled pods and still reconcile labeled pods", func() {
			By("deploying a ModelValidation CR with signed model")
			err := utils.KubectlApply(modelValidationTemplate, utils.CRTemplateData{
				ModelName: watchFilterModelName,
				Namespace: webhookTestNamespace,
			})
			Expect(err).NotTo(HaveOccurred(), "Failed to apply signed ModelValidation CR")

			By("capturing the pod reconcile count baseline")
			baseline := podReconcileCount()

			By("deploying a pod without the ModelValidation label")
			unlabeledPod := fmt.Sprintf(`apiVersion: v1
kind: Pod
metadata:
  name: %s
  namespace: %s
spec:
  restartPolicy: Never
  containers:
  - name: test-container
    image: busybox:latest
    command: ["sh", "-c", "sleep 60"]
`, watchFilterUnlabeledPodName, webhookTestNamespace)
			err = utils.KubectlApply([]byte(unlabeledPod), nil)
			Expect(err).NotTo(HaveOccurred(), "Failed to apply unlabeled pod")

			By("waiting for the unlabeled pod to reach Running so its status churn is covered")
			Eventually(func(g Gomega) {
				var pod corev1.Pod
				err := utils.KubectlGetJSON("pod", watchFilterUnlabeledPodName, webhookTestNamespace, &pod)
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(pod.Status.Phase).To(Equal(corev1.PodRunning))
			}, 2*time.Minute, 5*time.Second).Should(Succeed())

			By("verifying the unlabeled pod did not trigger any pod reconciles")
			Consistently(podReconcileCount, 10*time.Second, 2*time.Second).Should(Equal(baseline))

			By("verifying the unlabeled pod was not injected or tracked")
			var pod corev1.Pod
			err = utils.KubectlGetJSON("pod", watchFilterUnlabeledPodName, webhookTestNamespace, &pod)
			Expect(err).NotTo(HaveOccurred())
			Expect(pod.Spec.InitContainers).To(BeEmpty())

			By("deploying a pod with the model validation label and signed model volume")
			err = utils.KubectlApply(podTemplate, utils.DefaultPodData(
				watchFilterLabeledPodName, webhookTestNamespace, watchFilterModelName, "watchfilter"))
			Expect(err).NotTo(HaveOccurred(), "Failed to apply labeled pod")

			By("verifying the labeled pod triggers reconciliation and injection")
			Eventually(func(g Gomega) {
				var labeledPod corev1.Pod
				err := utils.KubectlGetJSON("pod", watchFilterLabeledPodName, webhookTestNamespace, &labeledPod)
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(labeledPod.Spec.InitContainers).To(HaveLen(1))
				g.Expect(labeledPod.Spec.InitContainers[0].Name).To(Equal(constants.ModelValidationInitContainerName))
			}, 2*time.Minute, 5*time.Second).Should(Succeed())
			Expect(podReconcileCount()).To(BeNumerically(">", baseline))

			By("cleaning up test resources")
			_ = utils.KubectlDelete([]byte(unlabeledPod), &utils.KubectlDeleteOptions{
				Timeout:        "30s",
				IgnoreNotFound: true,
			})
			_ = utils.KubectlDelete(podTemplate, &utils.KubectlDeleteOptions{
				Timeout:        "30s",
				IgnoreNotFound: true,
				TemplateData: utils.DefaultPodData(
					watchFilterLabeledPodName, webhookTestNamespace, watchFilterModelName, "watchfilter"),
			})
			_ = utils.KubectlDelete(modelValidationTemplate, &utils.KubectlDeleteOptions{
				Timeout:        "30s",
				IgnoreNotFound: true,
				TemplateData: utils.CRTemplateData{
					ModelName: watchFilterModelName,
					Namespace: webhookTestNamespace,
				},
			})
		})
	})
})
