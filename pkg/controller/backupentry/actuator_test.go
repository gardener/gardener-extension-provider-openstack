// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package backupentry

import (
	"context"

	extensionsv1alpha1 "github.com/gardener/gardener/pkg/apis/extensions/v1alpha1"
	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/runtime"
)

var _ = Describe("Actuator", func() {
	Describe("#GetETCDSecretData", func() {
		var (
			ctx context.Context
			a   *actuator
			be  *extensionsv1alpha1.BackupEntry
		)

		BeforeEach(func() {
			ctx = context.TODO()
			a = &actuator{}
			be = &extensionsv1alpha1.BackupEntry{
				Spec: extensionsv1alpha1.BackupEntrySpec{Region: "region-1"},
			}
		})

		It("should only add the region if no provider config is set", func() {
			data, err := a.GetETCDSecretData(ctx, logr.Discard(), be, map[string][]byte{"foo": []byte("bar")})
			Expect(err).NotTo(HaveOccurred())
			Expect(data).To(Equal(map[string][]byte{
				"foo":    []byte("bar"),
				"region": []byte("region-1"),
			}))
		})

		It("should only add the region if the config does not set a service type", func() {
			be.Spec.ProviderConfig = &runtime.RawExtension{
				Raw: []byte(`{"apiVersion":"openstack.provider.extensions.gardener.cloud/v1alpha1","kind":"BackupBucketConfig"}`),
			}

			data, err := a.GetETCDSecretData(ctx, logr.Discard(), be, map[string][]byte{})
			Expect(err).NotTo(HaveOccurred())
			Expect(data).To(Equal(map[string][]byte{"region": []byte("region-1")}))
		})

		It("should add the configured object storage service type", func() {
			be.Spec.ProviderConfig = &runtime.RawExtension{
				Raw: []byte(`{"apiVersion":"openstack.provider.extensions.gardener.cloud/v1alpha1","kind":"BackupBucketConfig","objectStorageServiceType":"object-store-ceph"}`),
			}

			data, err := a.GetETCDSecretData(ctx, logr.Discard(), be, map[string][]byte{})
			Expect(err).NotTo(HaveOccurred())
			Expect(data).To(Equal(map[string][]byte{
				"region":                   []byte("region-1"),
				"objectStorageServiceType": []byte("object-store-ceph"),
			}))
		})

		It("should fail if the provider config cannot be decoded", func() {
			be.Spec.ProviderConfig = &runtime.RawExtension{Raw: []byte(`{"kind":"Nope"}`)}

			_, err := a.GetETCDSecretData(ctx, logr.Discard(), be, map[string][]byte{})
			Expect(err).To(HaveOccurred())
		})
	})
})
