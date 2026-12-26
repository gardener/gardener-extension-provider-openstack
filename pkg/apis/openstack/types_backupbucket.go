// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package openstack

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// BackupBucketConfig represents the configuration for a backup bucket.
type BackupBucketConfig struct {
	metav1.TypeMeta

	// ObjectStorageServiceType is the type under which the Swift-compatible object storage API is registered in the
	// Keystone service catalog. If unset, the default type "object-store" is used.
	ObjectStorageServiceType *string
}
