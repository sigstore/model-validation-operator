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

package utils_test //nolint:revive

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/yaml"

	"github.com/sigstore/model-validation-operator/internal/validation"
)

const (
	// The tests run in the package directory, the fixture and templates are relative to the project root.
	projectRoot = "../.."
)

func render(t *testing.T, templateFile string, data any, into any) {
	t.Helper()
	tmpl, err := os.ReadFile(filepath.Join(projectRoot, "test/e2e/testdata", templateFile))
	require.NoError(t, err)
	out, err := executeTemplate(tmpl, data)
	require.NoError(t, err)
	require.NoError(t, yaml.NewYAMLOrJSONDecoder(bytes.NewReader(out), len(out)).Decode(into), string(out))
}

func TestModelFixtureVerifiesWithItsKeyOnly(t *testing.T) {
	dir := filepath.Join(projectRoot, ModelFixtureDir)
	verify := func(key string) error {
		return validation.Validate(context.Background(), validation.Config{
			Method:        "key",
			ModelPath:     filepath.Join(dir, "model"),
			SignaturePath: filepath.Join(dir, "model", "model.sig"),
			PublicKeyPath: filepath.Join(dir, "keys", key),
		}, logr.Discard())
	}

	assert.NoError(t, verify("test_public_key.pub"))
	assert.ErrorContains(t, verify("test_invalid_public_key.pub"), "verification failed")
}

func TestFixturePodDataMountsConfigMapDirectories(t *testing.T) {
	var pod corev1.Pod
	render(t, "pod_template.yaml", FixturePodData("pod", "ns", "model", "batch"), &pod)

	require.Len(t, pod.Spec.Volumes, 1)
	require.NotNil(t, pod.Spec.Volumes[0].ConfigMap)
	assert.Equal(t, ModelFixtureConfigMapName, pod.Spec.Volumes[0].ConfigMap.Name)
	assert.Nil(t, pod.Spec.Volumes[0].HostPath)
	assert.Equal(t, []corev1.KeyToPath{
		{Key: "config.json", Path: "model/config.json"},
		{Key: "weights.bin", Path: "model/weights.bin"},
		{Key: "model.sig", Path: "model/model.sig"},
		{Key: "test_public_key.pub", Path: "keys/test_public_key.pub"},
		{Key: "test_invalid_public_key.pub", Path: "keys/test_invalid_public_key.pub"},
	}, pod.Spec.Volumes[0].ConfigMap.Items)

	mounts := map[string]string{}
	for _, m := range pod.Spec.Containers[0].VolumeMounts {
		assert.True(t, m.ReadOnly, m.MountPath)
		mounts[m.MountPath] = m.SubPath
	}
	assert.Equal(t, map[string]string{
		"/data": "model",
		"/keys": "keys",
	}, mounts)
}
