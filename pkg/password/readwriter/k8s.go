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
	"encoding/base64"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

var (
	k8sSecretGVR = schema.GroupVersionResource{
		Group:    "",
		Version:  "v1",
		Resource: "secrets",
	}
)

type K8sSecret struct {
	secretNamespace string
	secretName      string
	k8sClient       dynamic.Interface
}

// readSecret returns the Secret, which the Helm chart creates. antrea-ui is not allowed to create
// Secrets, so a missing Secret is an error rather than a password to initialize.
func (rw *K8sSecret) readSecret(ctx context.Context) (*unstructured.Unstructured, error) {
	secret, err := rw.k8sClient.Resource(k8sSecretGVR).Namespace(rw.secretNamespace).Get(ctx, rw.secretName, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, fmt.Errorf("K8s secret '%s/%s' not found: install or upgrade the Antrea UI Helm chart, which creates it",
			rw.secretNamespace, rw.secretName)
	}
	if err != nil {
		return nil, fmt.Errorf("error when retrieving K8s secret '%s/%s': %w", rw.secretNamespace, rw.secretName, err)
	}
	return secret, nil
}

// Read returns false when the Secret holds no password yet: the Helm chart creates it empty.
func (rw *K8sSecret) Read(ctx context.Context) (bool, []byte, []byte, error) {
	secret, err := rw.readSecret(ctx)
	if err != nil {
		return false, nil, nil, err
	}

	readData := func() (bool, []byte, []byte, error) {
		data, _, err := unstructured.NestedMap(secret.Object, "data")
		if err != nil {
			// should not be possible
			return false, nil, nil, err
		}
		hashI, hasHash := data["hash"]
		saltI, hasSalt := data["salt"]
		if !hasHash && !hasSalt {
			return false, nil, nil, nil
		}
		if !hasHash {
			return false, nil, nil, fmt.Errorf("hash is missing from data")
		}
		if !hasSalt {
			return false, nil, nil, fmt.Errorf("salt is missing from data")
		}
		// unfortunately, using the dynamic client means that we get this data as strings,
		// and that we have to decode the base64 data ourselves.
		hashS := hashI.(string)
		saltS := saltI.(string)
		hash, err := base64.StdEncoding.DecodeString(hashS)
		if err != nil {
			return false, nil, nil, fmt.Errorf("error when base64-decoding hash: %w", err)
		}
		salt, err := base64.StdEncoding.DecodeString(saltS)
		if err != nil {
			return false, nil, nil, fmt.Errorf("error when base64-decoding salt: %w", err)
		}
		return true, hash, salt, nil
	}

	ok, hash, salt, err := readData()
	if err != nil {
		return false, nil, nil, fmt.Errorf("error when reading data from K8s secret '%s/%s': %w", rw.secretNamespace, rw.secretName, err)
	}

	return ok, hash, salt, nil
}

func (rw *K8sSecret) Write(ctx context.Context, hash []byte, salt []byte) error {
	secret, err := rw.readSecret(ctx)
	if err != nil {
		return err
	}
	// using hash and salt directly seems to work with the regular client, but not with the
	// fake client (used for unit tests)
	secret.Object["data"] = map[string]any{
		"hash": base64.StdEncoding.EncodeToString(hash),
		"salt": base64.StdEncoding.EncodeToString(salt),
	}
	if _, err := rw.k8sClient.Resource(k8sSecretGVR).Namespace(rw.secretNamespace).Update(ctx, secret, metav1.UpdateOptions{}); err != nil {
		// we do not handle update conflicts, as we should be the only writer
		return fmt.Errorf("error when updating K8s secret '%s/%s': %w", rw.secretNamespace, rw.secretName, err)
	}
	return nil
}

func NewK8sSecret(secretNamespace string, secretName string, k8sClient dynamic.Interface) *K8sSecret {
	return &K8sSecret{
		secretNamespace: secretNamespace,
		secretName:      secretName,
		k8sClient:       k8sClient,
	}
}
