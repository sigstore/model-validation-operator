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
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/sigstore/model-validation-operator/internal/constants"
	"github.com/sigstore/model-validation-operator/internal/testutil"
	admissionv1 "k8s.io/api/admission/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

func TestInjectedPodUpdateAdmission(t *testing.T) {
	const namespace = "cleanup-test"
	const modelName = "cleanup-model"

	for _, test := range []struct {
		name        string
		operation   admissionv1.Operation
		container   string
		terminating bool
		withCR      bool
		allowed     bool
	}{
		{name: "remove finalizer from terminating pod after CR deletion", operation: admissionv1.Update,
			container: constants.ModelValidationInitContainerName, terminating: true, allowed: true},
		{name: "update running pod after CR deletion", operation: admissionv1.Update,
			container: constants.ModelValidationInitContainerName, allowed: true},
		{name: "update legacy sidecar pod after CR deletion", operation: admissionv1.Update,
			container: constants.ModelValidationSidecarContainerName, allowed: true},
		{name: "update injected pod with existing CR", operation: admissionv1.Update,
			container: constants.ModelValidationInitContainerName, withCR: true, allowed: true},
		{name: "update uninjected pod still requires CR", operation: admissionv1.Update},
		{name: "create still requires CR", operation: admissionv1.Create},
		{name: "create with validation container name still requires CR", operation: admissionv1.Create,
			container: constants.ModelValidationInitContainerName},
	} {
		t.Run(test.name, func(t *testing.T) {
			objects := []client.Object{&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: namespace}}}
			if test.withCR {
				objects = append(objects, testutil.CreateTestModelValidation(testutil.TestModelValidationOptions{
					Name: modelName, Namespace: namespace,
				}))
			}
			c := testutil.SetupFakeClientWithObjects(objects...)
			handler := NewPodInterceptor(c, admission.NewDecoder(c.Scheme()), true)

			opts := testutil.TestPodOptions{
				Name:       "cleanup-pod",
				Namespace:  namespace,
				Labels:     map[string]string{constants.ModelValidationLabel: modelName},
				Finalizers: []string{constants.ModelValidationFinalizer},
			}
			if test.terminating {
				opts.DeletionTimestamp = &metav1.Time{Time: time.Unix(1_700_000_000, 0)}
			}
			oldPod := testutil.CreateTestPod(opts)
			switch test.container {
			case constants.ModelValidationInitContainerName:
				oldPod.Spec.InitContainers = []corev1.Container{{Name: test.container, Image: "validation-agent"}}
			case constants.ModelValidationSidecarContainerName:
				oldPod.Spec.Containers = append(oldPod.Spec.Containers,
					corev1.Container{Name: test.container, Image: "validation-agent"})
			}
			pod := oldPod.DeepCopy()
			pod.Finalizers = nil

			req := admissionv1.AdmissionRequest{
				UID: "admission-request", Namespace: namespace, Operation: test.operation,
				Object: runtime.RawExtension{Raw: mustMarshal(t, pod)},
			}
			if test.operation == admissionv1.Update {
				req.OldObject = runtime.RawExtension{Raw: mustMarshal(t, oldPod)}
			}
			response := handler.Handle(context.Background(), admission.Request{AdmissionRequest: req})

			if response.Allowed != test.allowed {
				t.Fatalf("allowed = %t, want %t; result: %+v", response.Allowed, test.allowed, response.Result)
			}
			if len(response.Patches) != 0 {
				t.Fatalf("unexpected mutation: %+v", response.Patches)
			}
			if !test.allowed && (response.Result == nil || response.Result.Code != http.StatusBadRequest) {
				t.Fatalf("expected bad request for missing CR, got %+v", response.Result)
			}
			wantResult := "error"
			if test.allowed {
				wantResult = "skipped"
			}
			if got := webhookResult(response); got != wantResult {
				t.Fatalf("webhook metric result = %q, want %q", got, wantResult)
			}
		})
	}
}

func mustMarshal(t *testing.T, obj any) []byte {
	t.Helper()
	data, err := json.Marshal(obj)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
