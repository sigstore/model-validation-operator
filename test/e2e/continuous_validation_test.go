//go:build integration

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
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2" //nolint:revive
	. "github.com/onsi/gomega"    //nolint:revive
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/sigstore/model-validation-operator/internal/constants"
	utils "github.com/sigstore/model-validation-operator/test/utils"
)

const continuousValidationTestBatch = "continuous-validation"

var _ = Describe("ContinuousValidation lifecycle", func() {
	It("should inject a native sidecar that passes its probes, re-validates at the configured interval "+
		"and terminates cleanly", func() {
		podData := utils.DefaultPodData("continuous-validation-pod", webhookTestNamespace,
			"continuous-validation-model", continuousValidationTestBatch)
		crData := utils.CRTemplateData{ModelName: podData.ModelName, Namespace: podData.Namespace}
		// Delete the pod before its ModelValidation so the webhook can still
		// admit the pod update that removes the tracking finalizer.
		DeferCleanup(func() {
			Expect(utils.KubectlDelete(podTemplate, &utils.KubectlDeleteOptions{
				TemplateData: podData, IgnoreNotFound: true, Timeout: "90s",
			})).To(Succeed())
			Expect(utils.KubectlDelete(modelValidationContinuousTemplate, &utils.KubectlDeleteOptions{
				TemplateData: crData, IgnoreNotFound: true, Timeout: "60s",
			})).To(Succeed())
		})
		Expect(utils.KubectlApply(modelValidationContinuousTemplate, crData)).To(Succeed())
		Expect(utils.KubectlApply(podTemplate, podData)).To(Succeed())

		By("verifying the native sidecar contract")
		var uid types.UID
		Eventually(func(g Gomega) {
			var pod corev1.Pod
			g.Expect(utils.KubectlGetJSON("pod", podData.PodName, webhookTestNamespace, &pod)).To(Succeed())
			g.Expect(pod.Annotations).To(HaveKeyWithValue(constants.ContinuousValidationAnnotationKey, "true"))
			g.Expect(pod.Spec.InitContainers).To(HaveLen(1))
			sidecar := pod.Spec.InitContainers[0]
			g.Expect(sidecar.Name).To(Equal(constants.ModelValidationInitContainerName))
			g.Expect(sidecar.RestartPolicy).To(HaveValue(Equal(corev1.ContainerRestartPolicyAlways)))
			g.Expect(sidecar.Args).To(ContainElement("--interval=1m"))
			g.Expect(sidecar.ReadinessProbe).NotTo(BeNil())
			g.Expect(sidecar.LivenessProbe).NotTo(BeNil())
			uid = pod.UID
		}, 30*time.Second, time.Second).Should(Succeed())

		By("waiting for the sidecar and pod to become Ready after the initial validation")
		expectContinuousReadiness(podData.PodName, uid)

		By("waiting for a successful periodic re-validation after the one-minute interval")
		Eventually(func(g Gomega) {
			logs, err := utils.Run(exec.Command("kubectl", "logs", podData.PodName, "-n", webhookTestNamespace,
				"-c", constants.ModelValidationInitContainerName, "--timestamps"))
			g.Expect(err).NotTo(HaveOccurred())
			loopStarted, ok := continuousLogTimestamp(logs, "Starting continuous validation loop", time.Time{})
			g.Expect(ok).To(BeTrue(), "continuous validation loop did not start")
			periodic, ok := continuousLogTimestamp(logs, "Running periodic validation", loopStarted)
			g.Expect(ok).To(BeTrue(), "periodic validation has not run yet")
			_, ok = continuousLogTimestamp(logs, "Validation successful", periodic)
			g.Expect(ok).To(BeTrue(), "periodic validation has not succeeded yet")
			g.Expect(periodic.Sub(loopStarted)).To(BeNumerically("~", time.Minute, 10*time.Second),
				"periodic validation should follow the configured interval")
		}, 2*time.Minute, 5*time.Second).Should(Succeed())

		By("verifying the sidecar stayed Ready without restarts and its liveness endpoint responds")
		expectContinuousReadiness(podData.PodName, uid)
		// Containers share the pod network namespace, so the workload can reach the agent.
		output, err := utils.Run(exec.Command("kubectl", "exec", podData.PodName, "-n", webhookTestNamespace,
			"-c", "test-container", "--", "wget", "-q", "-T", "5", "-O", "-", "http://127.0.0.1:8080/healthz"))
		Expect(err).NotTo(HaveOccurred())
		Expect(strings.TrimSpace(output)).To(Equal("ok"))

		By("deleting the pod and verifying the sidecar and tracking finalizer do not block termination")
		Expect(utils.KubectlDelete(podTemplate, &utils.KubectlDeleteOptions{
			TemplateData: podData, Timeout: "90s",
		})).To(Succeed())
	})
})

// expectContinuousReadiness waits until the validation sidecar and the pod
// report Ready, while the same pod keeps running the same sidecar container
// without restarts.
func expectContinuousReadiness(podName string, uid types.UID) {
	GinkgoHelper()
	Eventually(func(g Gomega) {
		var pod corev1.Pod
		g.Expect(utils.KubectlGetJSON("pod", podName, webhookTestNamespace, &pod)).To(Succeed())
		g.Expect(pod.UID).To(Equal(uid), "pod must not be replaced")
		g.Expect(pod.Status.Phase).To(Equal(corev1.PodRunning))
		var sidecar *corev1.ContainerStatus
		for i := range pod.Status.InitContainerStatuses {
			if pod.Status.InitContainerStatuses[i].Name == constants.ModelValidationInitContainerName {
				sidecar = &pod.Status.InitContainerStatuses[i]
			}
		}
		g.Expect(sidecar).NotTo(BeNil(), "validation sidecar status not reported")
		g.Expect(sidecar.State.Running).NotTo(BeNil(), "validation sidecar must keep running")
		g.Expect(sidecar.RestartCount).To(BeZero(), "validation sidecar must not restart")
		g.Expect(sidecar.Ready).To(BeTrue(), "validation sidecar must be Ready")
		g.Expect(pod.Status.Conditions).To(ContainElement(SatisfyAll(
			HaveField("Type", corev1.PodReady),
			HaveField("Status", corev1.ConditionTrue),
		)))
	}, 3*time.Minute, 3*time.Second).Should(Succeed())
}

// continuousLogTimestamp returns the timestamp of the first `kubectl logs
// --timestamps` line at or after `after` that contains msg.
func continuousLogTimestamp(logs, msg string, after time.Time) (time.Time, bool) {
	for _, line := range utils.GetNonEmptyLines(logs) {
		stamp, text, found := strings.Cut(line, " ")
		if !found || !strings.Contains(text, msg) {
			continue
		}
		ts, err := time.Parse(time.RFC3339Nano, stamp)
		if err == nil && !ts.Before(after) {
			return ts, true
		}
	}
	return time.Time{}, false
}
