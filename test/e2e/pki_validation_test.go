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

package e2e

import (
	"os/exec"
	"time"

	. "github.com/onsi/ginkgo/v2" //nolint:revive
	. "github.com/onsi/gomega"    //nolint:revive
	corev1 "k8s.io/api/core/v1"

	"github.com/sigstore/model-validation-operator/internal/constants"
	utils "github.com/sigstore/model-validation-operator/test/utils"
)

const pkiCleanupTimeout = "60s"

// pkiPodData creates a test pod configuration that also mounts the PKI fixtures
func pkiPodData(podName, modelName string) utils.PodTemplateData {
	data := utils.DefaultPodData(podName, webhookTestNamespace, modelName, "pki-validation")
	data.VolumeMounts = append(data.VolumeMounts,
		utils.VolumeMount{Name: "fixture-data", MountPath: "/fixtures", ReadOnly: true})
	data.Volumes = append(data.Volumes,
		utils.Volume{Name: "fixture-data", HostPath: &utils.HostPathVolume{Path: "/tmp/e2e-fixture-data"}})
	return data
}

// deployPKIValidation creates a PKI ModelValidation trusting caPath and a matching
// pod, registers their cleanup and verifies the agent was injected with the CA.
func deployPKIValidation(modelName, podName, caPath string) {
	GinkgoHelper()
	crData := utils.CRTemplateData{ModelName: modelName, Namespace: webhookTestNamespace, KeyPath: caPath}
	podData := pkiPodData(podName, modelName)
	// Delete the pod before its ModelValidation so the webhook can still resolve it.
	DeferCleanup(func() {
		Expect(utils.KubectlDelete(podTemplate, &utils.KubectlDeleteOptions{
			TemplateData: podData, IgnoreNotFound: true, Timeout: pkiCleanupTimeout,
		})).To(Succeed())
		Expect(utils.KubectlDelete(modelValidationPKITemplate, &utils.KubectlDeleteOptions{
			TemplateData: crData, IgnoreNotFound: true, Timeout: pkiCleanupTimeout,
		})).To(Succeed())
	})

	By("deploying a ModelValidation CR with PKI configuration")
	Expect(utils.KubectlApply(modelValidationPKITemplate, crData)).To(Succeed())

	By("deploying a pod that mounts the PKI fixtures")
	Expect(utils.KubectlApply(podTemplate, podData)).To(Succeed())

	By("verifying the init container was injected with the PKI configuration")
	Eventually(func(g Gomega) {
		var pod corev1.Pod
		g.Expect(utils.KubectlGetJSON("pod", podName, webhookTestNamespace, &pod)).To(Succeed())
		g.Expect(pod.Spec.InitContainers).To(ContainElement(And(
			HaveField("Name", constants.ModelValidationInitContainerName),
			HaveField("Args", ContainElements("certificate", "--certificate_chain", caPath)),
		)))
	}, 30*time.Second, 2*time.Second).Should(Succeed())
}

var _ = Describe("ModelValidation PKI Scenarios", func() {
	It("should validate a model signed by a certificate chaining to the trusted root CA", func() {
		podName := "pki-trusted-pod"
		deployPKIValidation("pki-trusted-model", podName, "/fixtures/pki/root-ca.pem")

		By("verifying the init container succeeds and pod reaches Running state")
		Eventually(func(g Gomega) {
			var pod corev1.Pod
			g.Expect(utils.KubectlGetJSON("pod", podName, webhookTestNamespace, &pod)).To(Succeed())
			g.Expect(pod.Status.Phase).To(Equal(corev1.PodRunning))
			g.Expect(pod.Status.InitContainerStatuses).ToNot(BeEmpty())
			initStatus := pod.Status.InitContainerStatuses[0]
			g.Expect(initStatus.State.Terminated).NotTo(BeNil())
			g.Expect(initStatus.State.Terminated.ExitCode).To(Equal(int32(0)))
		}, 90*time.Second, 5*time.Second).Should(Succeed())

		By("verifying the init container logs show successful validation")
		Eventually(func(g Gomega) {
			output, err := utils.Run(exec.Command("kubectl", "logs", podName, "-n", webhookTestNamespace,
				"-c", constants.ModelValidationInitContainerName))
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(output).To(ContainSubstring("Verification succeeded"))
		}, 30*time.Second, 5*time.Second).Should(Succeed())
	})

	It("should reject the model when only an unrelated CA is trusted", func() {
		podName := "pki-untrusted-pod"
		deployPKIValidation("pki-untrusted-model", podName, "/fixtures/pki/untrusted-ca.pem")

		By("verifying the init container fails and pod does not start")
		Eventually(func(g Gomega) {
			var pod corev1.Pod
			g.Expect(utils.KubectlGetJSON("pod", podName, webhookTestNamespace, &pod)).To(Succeed())
			g.Expect(pod.Status.Phase).To(Equal(corev1.PodFailed))
			g.Expect(pod.Status.InitContainerStatuses).ToNot(BeEmpty())
			initStatus := pod.Status.InitContainerStatuses[0]
			g.Expect(initStatus.State.Terminated).NotTo(BeNil())
			g.Expect(initStatus.State.Terminated.ExitCode).NotTo(BeZero())
		}, 90*time.Second, 5*time.Second).Should(Succeed())

		By("verifying the init container logs show the CA was not trusted")
		Eventually(func(g Gomega) {
			output, err := utils.Run(exec.Command("kubectl", "logs", podName, "-n", webhookTestNamespace,
				"-c", constants.ModelValidationInitContainerName))
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(output).To(ContainSubstring("unknown authority"))
		}, 30*time.Second, 5*time.Second).Should(Succeed())
	})
})
