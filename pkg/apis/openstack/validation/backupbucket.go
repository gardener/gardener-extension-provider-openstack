// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"regexp"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/apimachinery/pkg/util/validation/field"

	"github.com/gardener/gardener-extension-provider-openstack/pkg/apis/openstack"
)

var (
	secretGVK = corev1.SchemeGroupVersion.WithKind("Secret")

	allowedGVKs = sets.New(secretGVK)
	validGVKs   = []string{secretGVK.String()}

	// serviceTypeRegex matches Keystone service types such as "object-store" or "object-store-ceph".
	serviceTypeRegex = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)
)

// maxServiceTypeLength is the maximum length of the object storage service type.
const maxServiceTypeLength = 63

// ValidateBackupBucketCredentialsRef validates credentialsRef is set to supported kind of credentials.
func ValidateBackupBucketCredentialsRef(credentialsRef *corev1.ObjectReference, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if credentialsRef == nil {
		return append(allErrs, field.Required(fldPath, "must be set"))
	}

	if !allowedGVKs.Has(credentialsRef.GroupVersionKind()) {
		allErrs = append(allErrs, field.NotSupported(fldPath, credentialsRef.String(), validGVKs))
	}

	return allErrs
}

// ValidateBackupBucketConfig validates the provider specific configuration of a backup bucket.
func ValidateBackupBucketConfig(config *openstack.BackupBucketConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if config == nil || config.ObjectStorageServiceType == nil {
		return allErrs
	}

	serviceTypePath := fldPath.Child("objectStorageServiceType")
	serviceType := *config.ObjectStorageServiceType

	switch {
	case len(serviceType) == 0:
		allErrs = append(allErrs, field.Required(serviceTypePath, "must not be empty if set"))
	case len(serviceType) > maxServiceTypeLength:
		allErrs = append(allErrs, field.TooLong(serviceTypePath, serviceType, maxServiceTypeLength))
	case !serviceTypeRegex.MatchString(serviceType):
		allErrs = append(allErrs, field.Invalid(serviceTypePath, serviceType, "must consist of alphanumeric characters, '-', '_' or '.'"))
	}

	return allErrs
}
