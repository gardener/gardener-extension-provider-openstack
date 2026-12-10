// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	. "github.com/onsi/gomega/gstruct"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"k8s.io/utils/ptr"

	"github.com/gardener/gardener-extension-provider-openstack/pkg/apis/openstack"
)

var _ = Describe("BackupBucket", func() {
	Describe("ValidateBackupBucketCredentialsRef", func() {
		var fldPath *field.Path

		BeforeEach(func() {
			fldPath = field.NewPath("spec", "credentialsRef")
		})

		It("should forbid nil credentialsRef", func() {
			errs := ValidateBackupBucketCredentialsRef(nil, fldPath)
			Expect(errs).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
				"Type":   Equal(field.ErrorTypeRequired),
				"Field":  Equal("spec.credentialsRef"),
				"Detail": Equal("must be set"),
			}))))
		})

		It("should forbid v1.ConfigMap credentials", func() {
			credsRef := &corev1.ObjectReference{
				APIVersion: "v1",
				Kind:       "ConfigMap",
				Name:       "my-creds",
				Namespace:  "my-namespace",
			}
			errs := ValidateBackupBucketCredentialsRef(credsRef, fldPath)
			Expect(errs).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
				"Type":   Equal(field.ErrorTypeNotSupported),
				"Field":  Equal("spec.credentialsRef"),
				"Detail": Equal("supported values: \"/v1, Kind=Secret\""),
			}))))
		})

		It("should forbid security.gardener.cloud/v1alpha1.WorkloadIdentity credentials", func() {
			credsRef := &corev1.ObjectReference{
				APIVersion: "security.gardener.cloud/v1alpha1",
				Kind:       "WorkloadIdentity",
				Name:       "my-creds",
				Namespace:  "my-namespace",
			}
			errs := ValidateBackupBucketCredentialsRef(credsRef, fldPath)
			Expect(errs).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
				"Type":   Equal(field.ErrorTypeNotSupported),
				"Field":  Equal("spec.credentialsRef"),
				"Detail": Equal("supported values: \"/v1, Kind=Secret\""),
			}))))
		})

		It("should allow v1.Secret credentials", func() {
			credsRef := &corev1.ObjectReference{
				APIVersion: "v1",
				Kind:       "Secret",
				Name:       "my-creds",
				Namespace:  "my-namespace",
			}
			errs := ValidateBackupBucketCredentialsRef(credsRef, fldPath)
			Expect(errs).To(BeEmpty())
		})
	})

	Describe("ValidateBackupBucketConfig", func() {
		var fldPath *field.Path

		BeforeEach(func() {
			fldPath = field.NewPath("spec", "providerConfig")
		})

		It("should allow a nil config", func() {
			Expect(ValidateBackupBucketConfig(nil, fldPath)).To(BeEmpty())
		})

		It("should allow an unset service type", func() {
			Expect(ValidateBackupBucketConfig(&openstack.BackupBucketConfig{}, fldPath)).To(BeEmpty())
		})

		DescribeTable("should allow valid service types",
			func(serviceType string) {
				config := &openstack.BackupBucketConfig{ObjectStorageServiceType: ptr.To(serviceType)}
				Expect(ValidateBackupBucketConfig(config, fldPath)).To(BeEmpty())
			},
			Entry("default type", "object-store"),
			Entry("ceph type", "object-store-ceph"),
			Entry("single character", "a"),
			Entry("with dots and underscores", "object_store.v2"),
			Entry("ending with a dot", "object-store."),
		)

		It("should forbid an empty service type", func() {
			config := &openstack.BackupBucketConfig{ObjectStorageServiceType: ptr.To("")}
			Expect(ValidateBackupBucketConfig(config, fldPath)).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
				"Type":  Equal(field.ErrorTypeRequired),
				"Field": Equal("spec.providerConfig.objectStorageServiceType"),
			}))))
		})

		It("should forbid a too long service type", func() {
			config := &openstack.BackupBucketConfig{ObjectStorageServiceType: ptr.To(strings.Repeat("a", 64))}
			Expect(ValidateBackupBucketConfig(config, fldPath)).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
				"Type":  Equal(field.ErrorTypeTooLong),
				"Field": Equal("spec.providerConfig.objectStorageServiceType"),
			}))))
		})

		DescribeTable("should forbid invalid service types",
			func(serviceType string) {
				config := &openstack.BackupBucketConfig{ObjectStorageServiceType: ptr.To(serviceType)}
				Expect(ValidateBackupBucketConfig(config, fldPath)).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeInvalid),
					"Field": Equal("spec.providerConfig.objectStorageServiceType"),
				}))))
			},
			Entry("with whitespace", "object store"),
			Entry("with a newline", "object-store\nfoo"),
			Entry("with a slash", "object/store"),
		)
	})
})
