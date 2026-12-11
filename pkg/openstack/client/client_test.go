// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package client_test

import (
	"github.com/gophercloud/gophercloud/v2"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/runtime"

	openstackclient "github.com/gardener/gardener-extension-provider-openstack/pkg/openstack/client"
)

var _ = Describe("Client", func() {
	Describe("IgnoreNotFoundError", func() {
		It("ignore 404 not found Error should return nil", func() {
			err := gophercloud.ErrUnexpectedResponseCode{
				URL:      "http://example.com",
				Method:   "GET",
				Expected: []int{200},
				Actual:   404,
				Body:     nil,
			}
			Expect(openstackclient.IgnoreNotFoundError(err)).To(Succeed())
		})
	})

	Describe("WithServiceType", func() {
		It("should set the service type on the endpoint options", func() {
			eo := openstackclient.WithServiceType("object-store-ceph")(gophercloud.EndpointOpts{Region: "region-1"})
			Expect(eo.Type).To(Equal("object-store-ceph"))
			Expect(eo.Region).To(Equal("region-1"))
		})
	})

	Describe("StorageOptionsFromProviderConfig", func() {
		apply := func(opts []openstackclient.Option) gophercloud.EndpointOpts {
			eo := gophercloud.EndpointOpts{}
			for _, opt := range opts {
				eo = opt(eo)
			}
			return eo
		}

		It("should return no options without provider config", func() {
			opts, err := openstackclient.StorageOptionsFromProviderConfig(nil)
			Expect(err).NotTo(HaveOccurred())
			Expect(apply(opts).Type).To(BeEmpty())
		})

		It("should return no service type option if the config does not set it", func() {
			opts, err := openstackclient.StorageOptionsFromProviderConfig(&runtime.RawExtension{
				Raw: []byte(`{"apiVersion":"openstack.provider.extensions.gardener.cloud/v1alpha1","kind":"BackupBucketConfig"}`),
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(apply(opts).Type).To(BeEmpty())
		})

		It("should return the service type option if the config sets it", func() {
			opts, err := openstackclient.StorageOptionsFromProviderConfig(&runtime.RawExtension{
				Raw: []byte(`{"apiVersion":"openstack.provider.extensions.gardener.cloud/v1alpha1","kind":"BackupBucketConfig","objectStorageServiceType":"object-store-ceph"}`),
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(apply(opts).Type).To(Equal("object-store-ceph"))
		})

		It("should fail for an undecodable provider config", func() {
			_, err := openstackclient.StorageOptionsFromProviderConfig(&runtime.RawExtension{Raw: []byte(`{"kind":"Nope"}`)})
			Expect(err).To(HaveOccurred())
		})
	})
})
