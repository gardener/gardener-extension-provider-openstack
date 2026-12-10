// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package validator_test

import (
	"context"

	extensionswebhook "github.com/gardener/gardener/extensions/pkg/webhook"
	gardencore "github.com/gardener/gardener/pkg/apis/core"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/gardener/gardener-extension-provider-openstack/pkg/admission/validator"
)

var _ = Describe("Seed Validator", func() {
	Describe("#Validate", func() {
		var (
			ctx           context.Context
			seedValidator extensionswebhook.Validator
		)

		BeforeEach(func() {
			ctx = context.TODO()

			seedValidator = validator.NewSeedValidator()
		})

		It("should return err when obj is not a gardencore.Seed", func() {
			Expect(seedValidator.Validate(ctx, &corev1.Secret{}, nil)).To(MatchError("wrong object type *v1.Secret for object"))
		})

		It("should succeed to create seed when backup is unset", func() {
			seed := &gardencore.Seed{
				Spec: gardencore.SeedSpec{
					Backup: nil,
				},
			}

			Expect(seedValidator.Validate(ctx, seed, nil)).To(Succeed())
		})

		Context("backup provider config", func() {
			var (
				credentialsRef            *corev1.ObjectReference
				newSeedWithBackupProvider func(backupProvider, providerConfig string) *gardencore.Seed
			)

			BeforeEach(func() {
				credentialsRef = &corev1.ObjectReference{
					APIVersion: "v1",
					Kind:       "Secret",
					Name:       "backup-credentials",
					Namespace:  "garden",
				}
			})

			newSeed := func(providerConfig string) *gardencore.Seed {
				return newSeedWithBackupProvider("openstack", providerConfig)
			}

			newSeedWithBackupProvider = func(backupProvider, providerConfig string) *gardencore.Seed {
				seed := &gardencore.Seed{
					Spec: gardencore.SeedSpec{
						Backup: &gardencore.Backup{Provider: backupProvider, CredentialsRef: credentialsRef},
					},
				}
				if providerConfig != "" {
					seed.Spec.Backup.ProviderConfig = &runtime.RawExtension{Raw: []byte(providerConfig)}
				}
				return seed
			}

			It("should succeed when no provider config is set", func() {
				Expect(seedValidator.Validate(ctx, newSeed(""), nil)).To(Succeed())
			})

			It("should succeed when a valid service type is set", func() {
				seed := newSeed(`{"apiVersion": "openstack.provider.extensions.gardener.cloud/v1alpha1", "kind": "BackupBucketConfig", "objectStorageServiceType": "object-store-ceph"}`)
				Expect(seedValidator.Validate(ctx, seed, nil)).To(Succeed())
			})

			It("should fail when an invalid service type is set", func() {
				seed := newSeed(`{"apiVersion": "openstack.provider.extensions.gardener.cloud/v1alpha1", "kind": "BackupBucketConfig", "objectStorageServiceType": ""}`)
				Expect(seedValidator.Validate(ctx, seed, nil)).To(MatchError(ContainSubstring("spec.backup.providerConfig.objectStorageServiceType")))
			})

			It("should not interpret the provider config of another backup provider", func() {
				seed := newSeedWithBackupProvider("aws", `{"apiVersion": "aws.provider.extensions.gardener.cloud/v1alpha1", "kind": "BackupBucketConfig", "immutability": {"retentionType": "bucket", "retentionPeriod": "96h"}}`)
				Expect(seedValidator.Validate(ctx, seed, nil)).To(Succeed())
			})

			It("should still validate the credentials reference of another backup provider", func() {
				seed := newSeedWithBackupProvider("aws", "")
				seed.Spec.Backup.CredentialsRef = &corev1.ObjectReference{APIVersion: "v1", Kind: "ConfigMap", Name: "cm", Namespace: "garden"}
				Expect(seedValidator.Validate(ctx, seed, nil)).To(MatchError(ContainSubstring("spec.backup.credentialsRef")))
			})

			It("should fail when the provider config cannot be decoded", func() {
				seed := newSeed(`{"apiVersion": "openstack.provider.extensions.gardener.cloud/v1alpha1", "kind": "BackupBucketConfig", "unknown": true}`)
				Expect(seedValidator.Validate(ctx, seed, nil)).To(MatchError(ContainSubstring("spec.backup.providerConfig")))
			})
		})
	})
})
