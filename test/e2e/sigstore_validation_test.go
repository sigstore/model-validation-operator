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
	"encoding/json"
	"os/exec"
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
	sigstoreFixtureVolume  = "sigstore-fixture"
	sigstoreModelPath      = "/sigstore-model"
	sigstoreTrustDir       = "/sigstore-trust"
	sigstoreTrustPath      = sigstoreTrustDir + "/trusted_root.json"
	sigstoreIdentity       = "stefanb@us.ibm.com"
	sigstoreIssuer         = "https://sigstore.verify.ibm.com/oauth2"
	sigstoreCleanupTimeout = "60s"
)

func deploySigstoreModelValidation(modelName, modelPath string) {
	GinkgoHelper()
	resource := v1alpha1.ModelValidation{
		TypeMeta:   metav1.TypeMeta{APIVersion: "ml.sigstore.dev/v1alpha1", Kind: "ModelValidation"},
		ObjectMeta: metav1.ObjectMeta{Name: modelName, Namespace: webhookTestNamespace},
		Spec: v1alpha1.ModelValidationSpec{
			Config: v1alpha1.ValidationConfig{
				SigstoreConfig: &v1alpha1.SigstoreConfig{
					CertificateIdentity:   sigstoreIdentity,
					CertificateOidcIssuer: sigstoreIssuer,
				},
				ClientTrustConfig: &v1alpha1.ClientTrustConfig{TrustConfigPath: sigstoreTrustPath},
			},
			Model: v1alpha1.Model{
				Path:          modelPath,
				SignaturePath: modelPath + "/model.sig",
				IgnorePaths:   []string{modelPath + "/ignore-me"},
			},
			ImagePullPolicy: corev1.PullIfNotPresent,
		},
	}
	body, err := json.Marshal(resource)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(utils.KubectlDelete, body, &utils.KubectlDeleteOptions{
		IgnoreNotFound: true,
		Timeout:        sigstoreCleanupTimeout,
	})
	Expect(utils.KubectlApply(body, nil)).To(Succeed())
}

func newSigstorePod(podName, modelName string) *corev1.Pod {
	pod := testutil.CreateTestPod(testutil.TestPodOptions{
		Name: podName, Namespace: webhookTestNamespace,
		Labels: map[string]string{constants.ModelValidationLabel: modelName},
	})
	pod.TypeMeta = metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"}
	pod.UID = ""
	pod.Spec.RestartPolicy = corev1.RestartPolicyNever
	pod.Spec.Containers[0].Image = "busybox:latest"
	pod.Spec.Containers[0].Command = []string{"sleep", "3600"}
	pod.Spec.Containers[0].VolumeMounts = []corev1.VolumeMount{
		{Name: sigstoreFixtureVolume, MountPath: sigstoreTrustDir, SubPath: "trust", ReadOnly: true},
	}
	// The webhook passes directory mounts to the agent. Directory subPaths
	// expose regular files without ConfigMap's volume-root symlinks.
	pod.Spec.Volumes = []corev1.Volume{{
		Name: sigstoreFixtureVolume,
		VolumeSource: corev1.VolumeSource{ConfigMap: &corev1.ConfigMapVolumeSource{
			LocalObjectReference: corev1.LocalObjectReference{Name: podName + "-fixture"},
			Items: []corev1.KeyToPath{
				{Key: "ignore-me", Path: "model/ignore-me"},
				{Key: "model.sig", Path: "model/model.sig"},
				{Key: "signme-1", Path: "model/signme-1"},
				{Key: "signme-2", Path: "model/signme-2"},
				{Key: "trusted_root.json", Path: "trust/trusted_root.json"},
			},
		}},
	}}
	return pod
}

func applySigstorePod(pod *corev1.Pod) {
	GinkgoHelper()
	cleanup := &utils.KubectlDeleteOptions{IgnoreNotFound: true, Timeout: sigstoreCleanupTimeout}
	cmd := exec.Command("kubectl", "create", "configmap", pod.Name+"-fixture", "-n", pod.Namespace,
		"--dry-run=client", "-o", "yaml",
		"--from-file=testdata/sigstore/model", "--from-file=testdata/sigstore/trusted_root.json")
	fixture, err := utils.Run(cmd)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(utils.KubectlDelete, []byte(fixture), cleanup)
	Expect(utils.KubectlApply([]byte(fixture), nil)).To(Succeed())

	body, err := json.Marshal(pod)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(utils.KubectlDelete, body, cleanup)
	Expect(utils.KubectlApply(body, nil)).To(Succeed())
}

func expectSigstoreValidation(podName string, phase corev1.PodPhase, exitCode int32, message string) {
	GinkgoHelper()
	Eventually(func(g Gomega) {
		var pod corev1.Pod
		g.Expect(utils.KubectlGetJSON("pod", podName, webhookTestNamespace, &pod)).To(Succeed())
		g.Expect(pod.Status.Phase).To(Equal(phase))
		g.Expect(pod.Status.InitContainerStatuses).To(ContainElement(And(
			HaveField("Name", constants.ModelValidationInitContainerName),
			HaveField("State.Terminated", Not(BeNil())),
			HaveField("State.Terminated.ExitCode", Equal(exitCode)),
		)))
	}, 90*time.Second, 2*time.Second).Should(Succeed())

	cmd := exec.Command("kubectl", "logs", podName, "-n", webhookTestNamespace,
		"-c", constants.ModelValidationInitContainerName)
	output, err := utils.Run(cmd)
	Expect(err).NotTo(HaveOccurred())
	Expect(output).To(ContainSubstring(message))
}

var _ = Describe("Sigstore keyless validation", func() {
	It("verifies a keyless bundle with the expected certificate identity and OIDC issuer", func() {
		const modelName = "sigstore-keyless-model"
		const podName = "sigstore-keyless-pod"

		deploySigstoreModelValidation(modelName, sigstoreModelPath)
		workload := newSigstorePod(podName, modelName)
		workload.Spec.Containers[0].VolumeMounts = append(workload.Spec.Containers[0].VolumeMounts,
			corev1.VolumeMount{Name: sigstoreFixtureVolume, MountPath: sigstoreModelPath, SubPath: "model", ReadOnly: true})
		applySigstorePod(workload)

		By("verifying Sigstore-specific arguments were injected")
		var pod corev1.Pod
		Expect(utils.KubectlGetJSON("pod", podName, webhookTestNamespace, &pod)).To(Succeed())
		Expect(pod.Spec.InitContainers).To(ContainElement(And(
			HaveField("Name", constants.ModelValidationInitContainerName),
			HaveField("Args", ContainElements("sigstore", "--identity", sigstoreIdentity,
				"--identity_provider", sigstoreIssuer, "--trust_config", sigstoreTrustPath)),
		)))
		expectSigstoreValidation(podName, corev1.PodRunning, 0, "Verification succeeded")
	})

	It("rejects a keyless model after a signed file is modified", func() {
		const modelName = "sigstore-tampered-model"
		const podName = "sigstore-tampered-pod"
		const modelCopy = "/copied-model"
		const modelCopyVolume = "model-copy"

		deploySigstoreModelValidation(modelName, modelCopy)
		pod := newSigstorePod(podName, modelName)
		pod.Spec.Volumes = append(pod.Spec.Volumes, corev1.Volume{
			Name:         modelCopyVolume,
			VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}},
		})
		// Copy the fixture before tampering so the signed original is never changed.
		pod.Spec.InitContainers = []corev1.Container{{
			Name:  "tamper-sigstore-model",
			Image: "busybox:latest",
			Command: []string{"sh", "-ec", `
cp -R "$1/." "$2/"
chmod -R u+w "$2"
printf tampered > "$2/signme-1"
chmod -R a+rX "$2"
`, "tamper", sigstoreModelPath, modelCopy},
			VolumeMounts: []corev1.VolumeMount{
				{Name: sigstoreFixtureVolume, MountPath: sigstoreModelPath, SubPath: "model", ReadOnly: true},
				{Name: modelCopyVolume, MountPath: modelCopy},
			},
		}}
		pod.Spec.Containers[0].VolumeMounts = append(pod.Spec.Containers[0].VolumeMounts,
			corev1.VolumeMount{Name: modelCopyVolume, MountPath: modelCopy, ReadOnly: true})
		applySigstorePod(pod)
		expectSigstoreValidation(podName, corev1.PodFailed, 1, "hash mismatch for 'signme-1'")
	})
})
