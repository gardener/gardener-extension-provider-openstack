// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// BackupBucketConfig represents the configuration for a backup bucket.
type BackupBucketConfig struct {
	metav1.TypeMeta `json:",inline"`

	// ObjectStorageServiceType is the type under which the Swift-compatible object storage API is registered in the
	// Keystone service catalog (e.g. when it is provided by Ceph RADOS Gateway). If unset, the default type
	// "object-store" is used.
	// +optional
	ObjectStorageServiceType *string `json:"objectStorageServiceType,omitempty"`
}
