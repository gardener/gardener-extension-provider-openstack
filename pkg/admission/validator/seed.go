// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package validator

import (
	"context"
	"fmt"

	extensionswebhook "github.com/gardener/gardener/extensions/pkg/webhook"
	gardencore "github.com/gardener/gardener/pkg/apis/core"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/gardener/gardener-extension-provider-openstack/pkg/apis/openstack/helper"
	openstackvalidation "github.com/gardener/gardener-extension-provider-openstack/pkg/apis/openstack/validation"
	"github.com/gardener/gardener-extension-provider-openstack/pkg/openstack"
)

// seedValidator validates create and update operations on seed resources,
type seedValidator struct{}

// NewSeedValidator returns a new instance of seed validator.
func NewSeedValidator() extensionswebhook.Validator {
	return &seedValidator{}
}

// Validate validates the seed resource during create or update operations.
func (s *seedValidator) Validate(_ context.Context, newObj, _ client.Object) error {
	seed, ok := newObj.(*gardencore.Seed)
	if !ok {
		return fmt.Errorf("wrong object type %T for object", newObj)
	}

	return s.validateSeed(seed).ToAggregate()
}

// validateSeed validates the seed object.
func (b *seedValidator) validateSeed(seed *gardencore.Seed) field.ErrorList {
	allErrs := field.ErrorList{}
	if seed.Spec.Backup != nil {
		allErrs = append(allErrs, openstackvalidation.ValidateBackupBucketCredentialsRef(seed.Spec.Backup.CredentialsRef, field.NewPath("spec", "backup", "credentialsRef"))...)

		// The backup provider is independent of the infrastructure provider of the seed, so the provider config is only
		// interpreted as OpenStack backup bucket config if the backup is actually stored in OpenStack.
		if seed.Spec.Backup.Provider == openstack.Type && seed.Spec.Backup.ProviderConfig != nil {
			providerConfigPath := field.NewPath("spec", "backup", "providerConfig")
			config, err := helper.BackupBucketConfigFromRawExtension(seed.Spec.Backup.ProviderConfig)
			if err != nil {
				return append(allErrs, field.Invalid(providerConfigPath, string(seed.Spec.Backup.ProviderConfig.Raw), err.Error()))
			}
			allErrs = append(allErrs, openstackvalidation.ValidateBackupBucketConfig(config, providerConfigPath)...)
		}
	}
	return allErrs
}
