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

package utils

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/sigstore/model-validation-operator/internal/constants"
)

// TestDefaultAgentImagePassesValidation is a canary: if the baked-in default
// agent image reference is ever changed to something mutable or malformed,
// this fails before the operator ships with an unusable default.
func TestDefaultAgentImagePassesValidation(t *testing.T) {
	assert.NoError(t, ValidateImageRef(constants.ModelValidationAgentImage))
}

// TestValidateImageRef verifies acceptance of pinned references (version tag
// or digest) and rejection of empty, malformed, and mutable references.
func TestValidateImageRef(t *testing.T) {
	tests := []struct {
		name      string
		ref       string
		wantError bool
	}{
		{"version tag", "ghcr.io/sigstore/model-validation-agent:v1.0.0", false},
		{"registry with port and tag", "kind-registry:5000/sigstore/agent:v0.0.1", false},
		{"digest pin", "ghcr.io/sigstore/model-validation-agent@sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", false},
		{"tag and digest", "ghcr.io/sigstore/agent:v1.0.0@sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", false},
		{"empty reference", "", true},
		{"whitespace only", "   ", true},
		{"implicit latest", "ghcr.io/sigstore/model-validation-agent", true},
		{"explicit latest", "ghcr.io/sigstore/model-validation-agent:latest", true},
		{"malformed digest", "ghcr.io/sigstore/agent@sha256:short", true},
		{"invalid characters", "ghcr.io/sigstore/agent:!!bad-tag!!", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateImageRef(tt.ref)
			if tt.wantError {
				assert.Error(t, err, "expected %q to be rejected", tt.ref)
			} else {
				assert.NoError(t, err, "expected %q to be accepted", tt.ref)
			}
		})
	}
}
