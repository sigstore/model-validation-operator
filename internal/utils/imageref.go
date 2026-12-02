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
	"fmt"
	"strings"

	"github.com/google/go-containerregistry/pkg/name"
)

// ValidateImageRef checks that ref is a well-formed container image reference
// carrying an explicit, non-mutable tag or a digest. References that resolve
// to the implicit or explicit "latest" tag are rejected, since "latest" can be
// repointed at any time and cannot be relied on for supply chain integrity.
func ValidateImageRef(ref string) error {
	if strings.TrimSpace(ref) == "" {
		return fmt.Errorf("image reference is empty")
	}
	parsed, err := name.ParseReference(ref)
	if err != nil {
		return fmt.Errorf("invalid image reference %q: %w", ref, err)
	}
	if parsed.Identifier() == "latest" {
		return fmt.Errorf("image reference %q resolves to the mutable \"latest\" tag; use a version tag or digest", ref)
	}
	return nil
}
