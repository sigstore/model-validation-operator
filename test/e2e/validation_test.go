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
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"text/template"
	"time"

	_ "embed"

	. "github.com/onsi/ginkgo/v2" //nolint:revive
	. "github.com/onsi/gomega"    //nolint:revive
	corev1 "k8s.io/api/core/v1"
	"k8s.io/utils/ptr"

	"github.com/sigstore/model-validation-operator/internal/constants"
	"github.com/sigstore/model-validation-operator/internal/testutil"
	utils "github.com/sigstore/model-validation-operator/test/utils"
)

const validationTestNamespace = "e2e-webhook-test-ns"
const validationTestModelName = "validation-test-model"

// defaultValidationPodData creates a standard validation test pod configuration
func defaultValidationPodData(podName, namespace, modelName string) utils.PodTemplateData {
	return utils.DefaultPodData(podName, namespace, modelName, "validation")
}

// runnableTestPod builds a labeled Pod with CreateTestPod, replacing its placeholder
// image with the runnable container and volume settings used by the E2E Pod fixture.
func runnableTestPod(data utils.PodTemplateData) *corev1.Pod {
	labels := map[string]string{constants.ModelValidationLabel: data.ModelName}
	if data.TestBatch != "" {
		labels["test-batch"] = data.TestBatch
	}
	pod := testutil.CreateTestPod(testutil.TestPodOptions{Name: data.PodName, Namespace: data.Namespace, Labels: labels})
	pod.APIVersion, pod.Kind = "v1", "Pod"
	pod.UID = ""
	pod.Spec.RestartPolicy = corev1.RestartPolicyNever

	container := &pod.Spec.Containers[0]
	container.Image = "busybox:latest"
	container.Command = []string{"sh", "-c", "sleep 3600"}
	container.SecurityContext = &corev1.SecurityContext{
		AllowPrivilegeEscalation: ptr.To(false),
		Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
		RunAsNonRoot:             ptr.To(true),
		RunAsUser:                ptr.To(int64(1000)),
		SeccompProfile:           &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
	}
	for _, m := range data.VolumeMounts {
		container.VolumeMounts = append(container.VolumeMounts,
			corev1.VolumeMount{Name: m.Name, MountPath: m.MountPath, ReadOnly: m.ReadOnly})
	}
	for _, v := range data.Volumes {
		volume := corev1.Volume{Name: v.Name}
		if v.HostPath != nil {
			volume.HostPath = &corev1.HostPathVolumeSource{
				Path: v.HostPath.Path,
				Type: ptr.To(corev1.HostPathType(v.HostPath.Type)),
			}
		}
		pod.Spec.Volumes = append(pod.Spec.Volumes, volume)
	}
	return pod
}

// boundedKubectl runs kubectl in the validation test namespace with bounded request and command timeouts.
func boundedKubectl(ctx context.Context, input string, args ...string) (string, error) {
	commandCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	args = append([]string{"--request-timeout=10s", "-n", validationTestNamespace}, args...)
	cmd := exec.CommandContext(commandCtx, "kubectl", args...)
	cmd.Stdin = strings.NewReader(input)
	return utils.Run(cmd)
}

func applyTemplate(ctx context.Context, source []byte, data any) {
	var manifest strings.Builder
	tmpl, err := template.New("manifest").Parse(string(source))
	Expect(err).NotTo(HaveOccurred())
	Expect(tmpl.Execute(&manifest, data)).To(Succeed())
	_, err = boundedKubectl(ctx, manifest.String(), "apply", "-f", "-")
	Expect(err).NotTo(HaveOccurred())
}

// createInjectedPodThenDeleteCR creates a ModelValidation and an injected Pod referencing it,
// then deletes the ModelValidation while the Pod is still active.
func createInjectedPodThenDeleteCR(ctx context.Context, modelName, podName string) {
	modelData := utils.CRTemplateData{ModelName: modelName, Namespace: validationTestNamespace}
	DeferCleanup(func(cleanupCtx SpecContext) {
		// Restore the CR so finalizer cleanup also works when the webhook still blocks updates.
		applyTemplate(cleanupCtx, modelValidationTemplate, modelData)
		_, err := boundedKubectl(cleanupCtx, "", "delete", "pod", podName, "--ignore-not-found=true", "--timeout=30s")
		Expect(err).NotTo(HaveOccurred())
		_, err = boundedKubectl(cleanupCtx, "", "delete", "modelvalidation", modelName,
			"--ignore-not-found=true", "--timeout=30s")
		Expect(err).NotTo(HaveOccurred())
	}, NodeTimeout(90*time.Second))

	By("creating a ModelValidation and a Pod referencing it")
	applyTemplate(ctx, modelValidationTemplate, modelData)
	podJSON, err := json.Marshal(runnableTestPod(defaultValidationPodData(podName, validationTestNamespace, modelName)))
	Expect(err).NotTo(HaveOccurred())
	_, err = boundedKubectl(ctx, string(podJSON), "apply", "-f", "-")
	Expect(err).NotTo(HaveOccurred())

	By("verifying the webhook injected validation and added its finalizer")
	Eventually(ctx, func(g Gomega) {
		output, err := boundedKubectl(ctx, "", "get", "pod", podName, "-o", "json")
		g.Expect(err).NotTo(HaveOccurred())
		var pod corev1.Pod
		g.Expect(json.Unmarshal([]byte(output), &pod)).To(Succeed())
		g.Expect(utils.HasValidationContainer(&pod)).To(BeTrue())
		g.Expect(pod.Finalizers).To(ContainElement(constants.ModelValidationFinalizer))
	}, 30*time.Second, time.Second).Should(Succeed())

	By("deleting the ModelValidation before its Pod")
	_, err = boundedKubectl(ctx, "", "delete", "modelvalidation", modelName, "--wait=true", "--timeout=30s")
	Expect(err).NotTo(HaveOccurred())
}

var _ = Describe("ModelValidation Success/Failure Scenarios", Ordered, func() {
	Context("Validation Success and Failure", func() {
		It("should remove a terminating pod after its ModelValidation is deleted", func(ctx SpecContext) {
			const podName = "cleanup-after-cr-deletion-pod"
			createInjectedPodThenDeleteCR(ctx, "cleanup-after-cr-deletion", podName)

			By("requesting Pod deletion while the referenced configuration is absent")
			_, err := boundedKubectl(ctx, "", "delete", "pod", podName, "--wait=false")
			Expect(err).NotTo(HaveOccurred())

			By("waiting for the controller to remove the finalizer and the Pod to disappear")
			Eventually(ctx, func(g Gomega) {
				output, err := boundedKubectl(ctx, "", "get", "pod", podName, "--ignore-not-found=true", "-o", "name")
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(strings.TrimSpace(output)).To(BeEmpty())
			}, time.Minute, time.Second).Should(Succeed())
		}, SpecTimeout(2*time.Minute))

		It("should allow updates to an active injected pod after its ModelValidation is deleted", func(ctx SpecContext) {
			const podName = "update-after-cr-deletion-pod"
			createInjectedPodThenDeleteCR(ctx, "update-after-cr-deletion", podName)

			By("updating the non-terminating Pod while the referenced configuration is absent")
			_, err := boundedKubectl(ctx, "", "label", "pod", podName, "e2e-update=after-cr-deletion")
			Expect(err).NotTo(HaveOccurred())

			By("verifying the update was persisted")
			output, err := boundedKubectl(ctx, "", "get", "pod", podName,
				"-o", "jsonpath={.metadata.labels.e2e-update}")
			Expect(err).NotTo(HaveOccurred())
			Expect(strings.TrimSpace(output)).To(Equal("after-cr-deletion"))
		}, SpecTimeout(2*time.Minute))

		It("should fail validation with invalid signature (current test model)", func() {
			podName := "failure-test-pod"

			By("deploying a ModelValidation CR for failure test")
			err := utils.KubectlApply(modelValidationTemplate, utils.CRTemplateData{
				ModelName: validationTestModelName,
				Namespace: validationTestNamespace,
				KeyPath:   "/keys/test_invalid_public_key.pub",
			})
			Expect(err).NotTo(HaveOccurred())

			By("deploying a pod that should fail validation due to invalid signature")
			err = utils.KubectlApply(podTemplate,
				defaultValidationPodData(podName, validationTestNamespace, validationTestModelName))
			Expect(err).NotTo(HaveOccurred())

			By("verifying the init container was injected")
			Eventually(func(g Gomega) {
				var pod corev1.Pod
				err := utils.KubectlGetJSON("pod", podName, validationTestNamespace, &pod)
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(pod.Spec.InitContainers).ToNot(BeEmpty())
				g.Expect(utils.HasValidationContainer(&pod)).To(BeTrue())
			}, 30*time.Second, 1*time.Second).Should(Succeed())

			By("verifying the init container fails due to invalid signature")
			Eventually(func(g Gomega) {
				var pod corev1.Pod
				err := utils.KubectlGetJSON("pod", podName, validationTestNamespace, &pod)
				g.Expect(err).NotTo(HaveOccurred())

				g.Expect(pod.Status.Phase).To(Equal(corev1.PodFailed))

				g.Expect(pod.Status.InitContainerStatuses).ToNot(BeEmpty())
				initStatus := pod.Status.InitContainerStatuses[0]
				g.Expect(initStatus.State.Terminated).NotTo(BeNil())
				g.Expect(initStatus.State.Terminated.ExitCode).To(Equal(int32(1))) // Should fail with exit code 1
			}, 60*time.Second, 5*time.Second).Should(Succeed())

			By("verifying the init container logs show validation failure")
			Eventually(func(g Gomega) {
				cmd := exec.Command("kubectl", "logs", podName, "-n", validationTestNamespace, "-c",
					constants.ModelValidationInitContainerName)
				output, err := utils.Run(cmd)
				g.Expect(err).NotTo(HaveOccurred())

				g.Expect(output).To(ContainSubstring("verification failed"))
			}, 30*time.Second, 5*time.Second).Should(Succeed())

			By("validation failure test completed successfully - webhook injection and " +
				"validation failure both working as expected")

			By("cleaning up failure test resources")
			podToDelete := fmt.Sprintf(
				"apiVersion: v1\nkind: Pod\nmetadata:\n  name: %s\n  namespace: %s",
				podName, validationTestNamespace)
			_ = utils.KubectlDelete([]byte(podToDelete), &utils.KubectlDeleteOptions{Timeout: "30s", IgnoreNotFound: true})
		})

		It("should successfully validate with public key signature", func() {
			modelName := "public-key-success-test"
			podName := "success-test-pod"

			By("deploying a ModelValidation CR with public key configuration")
			err := utils.KubectlApply(modelValidationTemplate, utils.CRTemplateData{
				ModelName: modelName,
				Namespace: validationTestNamespace,
			})
			Expect(err).NotTo(HaveOccurred())

			By("deploying a pod that should pass validation with public key signature")
			err = utils.KubectlApply(podTemplate, defaultValidationPodData(podName, validationTestNamespace, modelName))
			Expect(err).NotTo(HaveOccurred())

			By("verifying the init container was injected")
			Eventually(func(g Gomega) {
				var pod corev1.Pod
				err := utils.KubectlGetJSON("pod", podName, validationTestNamespace, &pod)
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(pod.Spec.InitContainers).ToNot(BeEmpty())

				g.Expect(utils.HasValidationContainer(&pod)).To(BeTrue())
			}, 30*time.Second, 2*time.Second).Should(Succeed())

			By("verifying the init container succeeds and pod reaches Running state")
			Eventually(func(g Gomega) {
				var pod corev1.Pod
				err := utils.KubectlGetJSON("pod", podName, validationTestNamespace, &pod)
				g.Expect(err).NotTo(HaveOccurred())

				g.Expect(pod.Status.Phase).To(Equal(corev1.PodRunning))

				g.Expect(pod.Status.InitContainerStatuses).ToNot(BeEmpty())
				initStatus := pod.Status.InitContainerStatuses[0]
				g.Expect(initStatus.State.Terminated).NotTo(BeNil())
				g.Expect(initStatus.State.Terminated.ExitCode).To(Equal(int32(0))) // Should succeed with exit code 0
			}, 60*time.Second, 5*time.Second).Should(Succeed())

			By("verifying the init container logs show successful validation")
			Eventually(func(g Gomega) {
				cmd := exec.Command("kubectl", "logs", podName, "-n", validationTestNamespace, "-c",
					constants.ModelValidationInitContainerName)
				output, err := utils.Run(cmd)
				g.Expect(err).NotTo(HaveOccurred())

				g.Expect(output).To(ContainSubstring("Verification succeeded"))
			}, 30*time.Second, 5*time.Second).Should(Succeed())

			By("cleaning up success test resources")
			podToDelete := fmt.Sprintf(
				"apiVersion: v1\nkind: Pod\nmetadata:\n  name: %s\n  namespace: %s",
				podName, validationTestNamespace)
			_ = utils.KubectlDelete([]byte(podToDelete), &utils.KubectlDeleteOptions{Timeout: "30s", IgnoreNotFound: true})
			crToDelete := fmt.Sprintf(
				"apiVersion: ml.sigstore.dev/v1alpha1\nkind: ModelValidation\nmetadata:\n  name: %s\n  namespace: %s",
				modelName, validationTestNamespace)
			_ = utils.KubectlDelete([]byte(crToDelete), &utils.KubectlDeleteOptions{Timeout: "30s", IgnoreNotFound: true})
		})
	})
})
