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
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"time"

	. "github.com/onsi/ginkgo/v2" //nolint:revive
	. "github.com/onsi/gomega"    //nolint:revive
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/sigstore/model-validation-operator/api/v1alpha1"
	"github.com/sigstore/model-validation-operator/internal/constants"
	"github.com/sigstore/model-validation-operator/internal/testutil"
	utils "github.com/sigstore/model-validation-operator/test/utils"
)

const (
	negativeCleanupTimeout = "60s"
	managerDeploymentName  = "model-validation-controller-manager"
	managerPodSelector     = "control-plane=controller-manager"
)

// modelValidationYAML returns a ModelValidation manifest in the webhook test
// namespace with the given indented spec body.
func modelValidationYAML(name, spec string) []byte {
	return []byte(fmt.Sprintf(`apiVersion: ml.sigstore.dev/v1alpha1
kind: ModelValidation
metadata:
  name: %s
  namespace: %s
spec:
%s`, name, webhookTestNamespace, spec))
}

// labeledTestPod returns a Pod that the webhook intercepts for modelName.
func labeledTestPod(name, modelName string, annotations map[string]string) *corev1.Pod {
	pod := testutil.CreateTestPod(testutil.TestPodOptions{
		Name:        name,
		Namespace:   webhookTestNamespace,
		Labels:      map[string]string{constants.ModelValidationLabel: modelName},
		Annotations: annotations,
	})
	pod.TypeMeta = metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"}
	return pod
}

// admitPodDryRun sends pod through server-side dry-run creation, so admission
// webhooks run but nothing is persisted, and returns the admitted Pod.
func admitPodDryRun(pod *corev1.Pod) (*corev1.Pod, error) {
	body, err := json.Marshal(pod)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command("kubectl", "create", "--dry-run=server", "-o", "json", "-f", "-")
	cmd.Stdin = bytes.NewReader(body)
	output, err := utils.Run(cmd)
	if err != nil {
		return nil, err
	}
	admitted := &corev1.Pod{}
	return admitted, json.Unmarshal([]byte(output), admitted)
}

// applyModelValidation creates the default public-key ModelValidation and
// registers its deletion.
func applyModelValidation(modelName string) {
	GinkgoHelper()
	crData := utils.CRTemplateData{ModelName: modelName, Namespace: webhookTestNamespace}
	DeferCleanup(utils.KubectlDelete, modelValidationTemplate, &utils.KubectlDeleteOptions{
		TemplateData: crData, IgnoreNotFound: true, Timeout: negativeCleanupTimeout,
	})
	Expect(utils.KubectlApply(modelValidationTemplate, crData)).To(Succeed())
}

var _ = Describe("Negative admission scenarios", func() {
	DescribeTable("rejects malformed ModelValidation resources with a clear error",
		func(name, spec, wantError string) {
			err := utils.KubectlApply(modelValidationYAML(name, spec), nil)
			Expect(err).To(MatchError(ContainSubstring(wantError)))
			Expect(utils.KubectlResourceExists("modelvalidation", name, webhookTestNamespace)).To(BeFalse())
		},
		Entry("invalid YAML", "malformed-yaml", "  model: [\n", "error converting YAML to JSON"),
		Entry("missing required model path", "missing-model-path", `  config:
    publicKeyConfig:
      keyPath: /keys/test_public_key.pub
  model:
    signaturePath: /data/model.sig
`, "spec.model.path: Required value"),
		Entry("no validation method", "no-validation-method", `  config: {}
  model:
    path: /data
    signaturePath: /data/model.sig
`, "exactly one validation method must be specified"),
	)

	It("denies a labeled pod that references a missing ModelValidation", func() {
		_, err := admitPodDryRun(labeledTestPod("missing-cr-pod", "does-not-exist", nil))
		Expect(err).To(MatchError(And(
			ContainSubstring(`admission webhook "pods.validation.ml.sigstore.dev" denied the request`),
			ContainSubstring(`"does-not-exist" not found`),
		)))
	})

	It("ignores invalid annotation values, logs them and keeps the ModelValidation settings", func() {
		const modelName = "invalid-annotations-model"
		applyModelValidation(modelName)

		baseline, err := admitPodDryRun(labeledTestPod("annotations-baseline-pod", modelName, nil))
		Expect(err).NotTo(HaveOccurred())
		var baselineAgent corev1.Container
		Expect(baseline.Spec.InitContainers).To(ContainElement(
			HaveField("Name", constants.ModelValidationInitContainerName), &baselineAgent))

		start := time.Now().UTC().Format(time.RFC3339)
		admitted, err := admitPodDryRun(labeledTestPod("invalid-annotations-pod", modelName, map[string]string{
			constants.IgnoreGitPathsAnnotationKey:      "maybe",
			constants.IgnoreUnsignedFilesAnnotationKey: "yes please",
			constants.AllowSymlinksAnnotationKey:       "sometimes",
		}))
		Expect(err).NotTo(HaveOccurred())

		By("verifying no annotation changed the injected validation arguments")
		Expect(admitted.Spec.InitContainers).To(ContainElement(And(
			HaveField("Name", constants.ModelValidationInitContainerName),
			HaveField("Args", Equal(baselineAgent.Args)),
		)))

		By("verifying the operator logs each unparseable boolean annotation")
		Eventually(func(g Gomega) {
			logs, err := utils.Run(exec.Command("kubectl", "logs", "-l", managerPodSelector,
				"-n", operatorNamespace, "--tail=-1", "--since-time="+start))
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(logs).To(And(
				ContainSubstring("Failed to parse ignore-git-paths annotation"),
				ContainSubstring("Failed to parse ignore-unsigned-files annotation"),
				ContainSubstring("Failed to parse allow-symlinks annotation"),
			))
		}, 30*time.Second, 2*time.Second).Should(Succeed())
	})

	It("rejects a stale ModelValidation update and preserves the newer write", func() {
		const modelName = "stale-update-model"
		const annotation = "e2e.sigstore.dev/update"
		applyModelValidation(modelName)

		var stale v1alpha1.ModelValidation
		Expect(utils.KubectlGetJSON("modelvalidation", modelName, webhookTestNamespace, &stale)).To(Succeed())
		Expect(stale.ResourceVersion).NotTo(BeEmpty())

		By("updating the live resource while keeping the first client's resource version")
		_, err := utils.Run(exec.Command("kubectl", "annotate", "modelvalidation", modelName,
			"-n", webhookTestNamespace, annotation+"=current"))
		Expect(err).NotTo(HaveOccurred())

		if stale.Annotations == nil {
			stale.Annotations = make(map[string]string)
		}
		stale.Annotations[annotation] = "stale"
		body, err := json.Marshal(stale)
		Expect(err).NotTo(HaveOccurred())
		replace := exec.Command("kubectl", "replace", "-f", "-")
		replace.Stdin = bytes.NewReader(body)
		_, err = utils.Run(replace)
		Expect(err).To(MatchError(And(ContainSubstring("(Conflict)"),
			ContainSubstring("the object has been modified"))))

		var latest v1alpha1.ModelValidation
		Expect(utils.KubectlGetJSON("modelvalidation", modelName, webhookTestNamespace, &latest)).To(Succeed())
		Expect(latest.Annotations).To(HaveKeyWithValue(annotation, "current"))
	})

	It("rejects labeled pods while no webhook replica is running", Serial, func() {
		const modelName = "webhook-down-model"
		applyModelValidation(modelName)
		pod := labeledTestPod("webhook-down-pod", modelName, nil)

		replicaText, err := utils.KubectlGet("deployment", managerDeploymentName, operatorNamespace,
			"jsonpath={.spec.replicas}")
		Expect(err).NotTo(HaveOccurred())
		replicas, err := strconv.Atoi(replicaText)
		Expect(err).NotTo(HaveOccurred())
		Expect(replicas).To(BeNumerically(">", 0))

		admitted, err := admitPodDryRun(pod)
		Expect(err).NotTo(HaveOccurred())
		Expect(utils.HasValidationContainer(admitted)).To(BeTrue())

		DeferCleanup(func() {
			By("restoring the manager and waiting until admission injects again")
			_, err := utils.Run(exec.Command("kubectl", "scale", "deployment", managerDeploymentName,
				"-n", operatorNamespace, fmt.Sprintf("--replicas=%d", replicas)))
			Expect(err).NotTo(HaveOccurred())
			_, err = utils.Run(exec.Command("kubectl", "rollout", "status", "deployment/"+managerDeploymentName,
				"-n", operatorNamespace, "--timeout=120s"))
			Expect(err).NotTo(HaveOccurred())
			Eventually(func(g Gomega) {
				admitted, err := admitPodDryRun(pod)
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(utils.HasValidationContainer(admitted)).To(BeTrue())
			}, 90*time.Second, 2*time.Second).Should(Succeed())

			// Keep failure diagnostics in later specs pointed at a live manager.
			controllerPodName, err = utils.Run(exec.Command("kubectl", "get", "pods", "-l", managerPodSelector,
				"-n", operatorNamespace, "-o", "jsonpath={.items[0].metadata.name}"))
			Expect(err).NotTo(HaveOccurred())
		})

		By("stopping every manager replica")
		_, err = utils.Run(exec.Command("kubectl", "scale", "deployment", managerDeploymentName,
			"-n", operatorNamespace, "--replicas=0"))
		Expect(err).NotTo(HaveOccurred())
		// A terminating manager can still answer admission requests.
		_, err = utils.Run(exec.Command("kubectl", "wait", "pod", "-l", managerPodSelector,
			"-n", operatorNamespace, "--for=delete", "--timeout=120s"))
		Expect(err).NotTo(HaveOccurred())

		By("verifying failurePolicy=Fail rejects the pod instead of admitting it unvalidated")
		_, err = admitPodDryRun(pod)
		Expect(err).To(MatchError(ContainSubstring(`failed calling webhook "pods.validation.ml.sigstore.dev"`)))
	})
})
