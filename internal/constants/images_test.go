// Copyright 2025 The Sigstore Authors.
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

package constants

import (
	"os"
	"testing"
)

func TestModelValidationAgentImageFromEnv(t *testing.T) {
	t.Run("uses environment override", func(t *testing.T) {
		const override = "registry.example.test/model-validation-agent:mirror"
		t.Setenv(modelValidationAgentImageEnv, override)

		if got := modelValidationAgentImageFromEnv("default-image"); got != override {
			t.Fatalf("modelValidationAgentImageFromEnv() = %q, want %q", got, override)
		}
	})

	t.Run("falls back when environment is unset", func(t *testing.T) {
		const fallback = "ghcr.io/sigstore/model-validation-agent:v0.1.0"
		t.Setenv(modelValidationAgentImageEnv, "")

		if got := modelValidationAgentImageFromEnv(fallback); got != fallback {
			t.Fatalf("modelValidationAgentImageFromEnv() = %q, want %q", got, fallback)
		}
	})
}

func TestModelValidationAgentImageStartupOverride(t *testing.T) {
	want := os.Getenv(modelValidationAgentImageEnv)
	if want == "" {
		t.Skipf("set %s to verify startup override", modelValidationAgentImageEnv)
	}

	if ModelValidationAgentImage != want {
		t.Fatalf("ModelValidationAgentImage = %q, want env override %q", ModelValidationAgentImage, want)
	}
}
