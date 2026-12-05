// Copyright 2023 Antrea Authors.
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

package readwriter

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	dynamicfake "k8s.io/client-go/dynamic/fake"
)

const (
	testNamespace = "kube-system"
	testName      = "my-secret"
)

func newSecret(data map[string]any) *unstructured.Unstructured {
	obj := map[string]any{
		"apiVersion": "v1",
		"kind":       "Secret",
		"metadata": map[string]any{
			"namespace": testNamespace,
			"name":      testName,
		},
	}
	if data != nil {
		obj["data"] = data
	}
	return &unstructured.Unstructured{Object: obj}
}

func TestReadWrite(t *testing.T) {
	var (
		testSalt  = []byte("salt")
		testHash1 = []byte("pswd1")
		testHash2 = []byte("pswd2")
	)
	ctx := context.Background()
	// The Helm chart creates the Secret without a data field.
	client := dynamicfake.NewSimpleDynamicClient(runtime.NewScheme(), newSecret(nil))
	rw := NewK8sSecret(testNamespace, testName, client)
	ok, _, _, err := rw.Read(ctx)
	require.NoError(t, err)
	assert.False(t, ok)
	// first write
	require.NoError(t, rw.Write(ctx, testHash1, testSalt))
	ok, hash, salt, err := rw.Read(ctx)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, testHash1, hash)
	assert.Equal(t, testSalt, salt)
	// update
	require.NoError(t, rw.Write(ctx, testHash2, testSalt))
	ok, hash, salt, err = rw.Read(ctx)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, testHash2, hash)
	assert.Equal(t, testSalt, salt)
}

func TestReadEmptyData(t *testing.T) {
	ctx := context.Background()
	client := dynamicfake.NewSimpleDynamicClient(runtime.NewScheme(), newSecret(map[string]any{}))
	rw := NewK8sSecret(testNamespace, testName, client)
	ok, _, _, err := rw.Read(ctx)
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestReadPartialData(t *testing.T) {
	ctx := context.Background()
	client := dynamicfake.NewSimpleDynamicClient(runtime.NewScheme(), newSecret(map[string]any{"hash": "aGFzaA=="}))
	rw := NewK8sSecret(testNamespace, testName, client)
	_, _, _, err := rw.Read(ctx)
	assert.ErrorContains(t, err, "salt is missing from data")
}

func TestMissingSecret(t *testing.T) {
	ctx := context.Background()
	client := dynamicfake.NewSimpleDynamicClient(runtime.NewScheme())
	rw := NewK8sSecret(testNamespace, testName, client)
	_, _, _, err := rw.Read(ctx)
	assert.ErrorContains(t, err, "not found")
	assert.ErrorContains(t, rw.Write(ctx, []byte("hash"), []byte("salt")), "not found")
	// Write never creates the Secret.
	_, err = client.Resource(k8sSecretGVR).Namespace(testNamespace).Get(ctx, testName, metav1.GetOptions{})
	assert.Error(t, err)
}
