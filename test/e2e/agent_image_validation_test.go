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
	"os/exec"
	"slices"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2" //nolint:revive
	. "github.com/onsi/gomega"    //nolint:revive

	utils "github.com/sigstore/model-validation-operator/test/utils"
)

// managerDeploymentName is the kustomize-prefixed name of the manager Deployment.
const managerDeploymentName = "model-validation-controller-manager"

// managerPodNames returns the names of the current manager pods.
func managerPodNames() []string {
	cmd := exec.Command("kubectl", "get", "pods",
		"-l", "control-plane=controller-manager",
		"-n", operatorNamespace,
		"-o", "jsonpath={.items[*].metadata.name}")
	out, err := utils.Run(cmd)
	if err != nil {
		return nil
	}
	return strings.Fields(out)
}

// managerPodLogs returns the recent logs of a specific manager pod.
func managerPodLogs(pod string) string {
	cmd := exec.Command("kubectl", "logs", pod,
		"-n", operatorNamespace, "--tail=20")
	out, err := utils.Run(cmd)
	if err != nil {
		return ""
	}
	return out
}

var _ = Describe("Validation Agent Image Validation", Ordered, Serial, func() {
	It("should refuse to start with a mutable agent image override", func() {
		By("recording the manager pods that exist before the change")
		before := managerPodNames()
		Expect(before).NotTo(BeEmpty(), "Expected a running manager pod")

		By("setting an invalid (mutable latest) agent image override")
		setEnv := exec.Command("kubectl", "set", "env",
			"deployment", managerDeploymentName,
			"-n", operatorNamespace,
			"VALIDATION_AGENT_IMAGE=ghcr.io/sigstore/model-validation-agent:latest")
		_, err := utils.Run(setEnv)
		Expect(err).NotTo(HaveOccurred(), "Failed to set invalid agent image env")

		// Restore the operator even if assertions fail below, so the rest of
		// the suite is not left with a crash-looping manager.
		DeferCleanup(func() {
			By("removing the agent image override")
			unsetEnv := exec.Command("kubectl", "set", "env",
				"deployment", managerDeploymentName,
				"-n", operatorNamespace,
				"VALIDATION_AGENT_IMAGE-")
			_, _ = utils.Run(unsetEnv)

			By("waiting for the operator to become available again")
			Eventually(func() error {
				cmd := exec.Command("kubectl", "rollout", "status",
					"deployment", managerDeploymentName,
					"-n", operatorNamespace, "--timeout=30s")
				_, err := utils.Run(cmd)
				return err
			}, 2*time.Minute, 5*time.Second).Should(Succeed())
		})

		By("waiting for a new manager pod to be rolled out")
		var newPod string
		Eventually(func(g Gomega) string {
			for _, name := range managerPodNames() {
				if !slices.Contains(before, name) {
					newPod = name
					return name
				}
			}
			return ""
		}, 2*time.Minute, 2*time.Second).ShouldNot(BeEmpty())

		By("waiting for the new manager pod to exit with a validation error")
		Eventually(func() string {
			return managerPodLogs(newPod)
		}, 2*time.Minute, 5*time.Second).Should(ContainSubstring("invalid validation agent image reference"))
	})

	It("should start normally with a pinned agent image override", func() {
		By("setting a valid (version tag) agent image override")
		setEnv := exec.Command("kubectl", "set", "env",
			"deployment", managerDeploymentName,
			"-n", operatorNamespace,
			"VALIDATION_AGENT_IMAGE=ghcr.io/sigstore/model-validation-agent:v1.0.0")
		_, err := utils.Run(setEnv)
		Expect(err).NotTo(HaveOccurred(), "Failed to set valid agent image env")

		DeferCleanup(func() {
			By("removing the agent image override")
			unsetEnv := exec.Command("kubectl", "set", "env",
				"deployment", managerDeploymentName,
				"-n", operatorNamespace,
				"VALIDATION_AGENT_IMAGE-")
			_, _ = utils.Run(unsetEnv)

			By("waiting for the operator to become available again")
			Eventually(func() error {
				cmd := exec.Command("kubectl", "rollout", "status",
					"deployment", managerDeploymentName,
					"-n", operatorNamespace, "--timeout=30s")
				_, err := utils.Run(cmd)
				return err
			}, 2*time.Minute, 5*time.Second).Should(Succeed())
		})

		By("waiting for the rollout to complete with the valid override")
		Eventually(func() error {
			cmd := exec.Command("kubectl", "rollout", "status",
				"deployment", managerDeploymentName,
				"-n", operatorNamespace, "--timeout=30s")
			_, err := utils.Run(cmd)
			return err
		}, 2*time.Minute, 5*time.Second).Should(Succeed(),
			"Operator should start and become ready with a pinned agent image override")
	})
})
