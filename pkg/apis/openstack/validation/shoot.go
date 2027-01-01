// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"fmt"
	"maps"
	"math"
	"slices"

	corehelper "github.com/gardener/gardener/pkg/api/core/helper"
	"github.com/gardener/gardener/pkg/apis/core"
	validationutils "github.com/gardener/gardener/pkg/utils/validation"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apivalidation "k8s.io/apimachinery/pkg/api/validation"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/apimachinery/pkg/util/validation/field"

	api "github.com/gardener/gardener-extension-provider-openstack/pkg/apis/openstack"
	"github.com/gardener/gardener-extension-provider-openstack/pkg/apis/openstack/helper"
	"github.com/gardener/gardener-extension-provider-openstack/pkg/openstack"
)

// ValidateNetworking validates the network settings of a Shoot.
func ValidateNetworking(networking *core.Networking, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if networking.Nodes == nil {
		allErrs = append(allErrs, field.Required(fldPath.Child("nodes"), "a nodes CIDR must be provided for Openstack shoots"))
	}

	if core.IsIPv6SingleStack(networking.IPFamilies) {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("ipFamilies"), networking.IPFamilies, "IPv6 single-stack networking is not supported"))
	}

	return allErrs
}

// ValidateWorkers validates the workers of a Shoot.
func ValidateWorkers(workers []core.Worker, cloudProfileCfg *api.CloudProfileConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	for i, worker := range workers {
		workerFldPath := fldPath.Index(i)

		if len(worker.Zones) == 0 {
			allErrs = append(allErrs, field.Required(workerFldPath.Child("zones"), "at least one zone must be configured"))
			continue
		}

		if len(worker.Zones) > math.MaxInt32 {
			allErrs = append(allErrs, field.Invalid(workerFldPath.Child("zones"), len(worker.Zones), "too many zones"))
			continue
		}

		if worker.Volume != nil && worker.Volume.Type != nil && worker.Volume.VolumeSize == "" {
			allErrs = append(allErrs, field.Forbidden(workerFldPath.Child("volume", "type"), "specifying volume type without a custom volume size is not allowed"))
		}

		if worker.ProviderConfig != nil {
			workerConfig, err := helper.WorkerConfigFromRawExtension(worker.ProviderConfig)
			if err != nil {
				allErrs = append(allErrs, field.Invalid(workerFldPath.Child("providerConfig"), string(worker.ProviderConfig.Raw), fmt.Sprint("providerConfig could not be decoded", err)))
				continue
			}

			allErrs = append(allErrs, ValidateWorkerConfig(&worker, workerConfig, cloudProfileCfg, workerFldPath.Child("providerConfig"))...)
		}
	}

	return allErrs
}

// ValidateWorkersUpdate validates updates on Workers.
func ValidateWorkersUpdate(oldWorkers, newWorkers []core.Worker, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	for i, newWorker := range newWorkers {
		for _, oldWorker := range oldWorkers {
			if newWorker.Name == oldWorker.Name {
				if validationutils.ShouldEnforceImmutability(newWorker.Zones, oldWorker.Zones) {
					allErrs = append(allErrs, apivalidation.ValidateImmutableField(newWorker.Zones, oldWorker.Zones, fldPath.Index(i).Child("zones"))...)
				}

				if corehelper.IsUpdateStrategyInPlace(newWorker.UpdateStrategy) {
					if !apiequality.Semantic.DeepEqual(newWorker.ProviderConfig, oldWorker.ProviderConfig) {
						allErrs = append(allErrs, field.Invalid(fldPath.Index(i).Child("providerConfig"), newWorker.ProviderConfig, "providerConfig is immutable when update strategy is in-place"))
					}

					if !apiequality.Semantic.DeepEqual(newWorker.DataVolumes, oldWorker.DataVolumes) {
						allErrs = append(allErrs, field.Invalid(fldPath.Index(i).Child("dataVolumes"), newWorker.DataVolumes, "dataVolumes is immutable when update strategy is in-place"))
					}
				}

				break
			}
		}
	}
	return allErrs
}

// ValidateWorkersReservedTagKeys forbids worker pool labels and machine labels whose keys would be rendered into the
// cluster ownership or node role server tags (see openstack.IsReservedServerTagKey).
// To not block updates of existing shoots, keys which were already present in the same worker pool of the old shoot
// are tolerated; they are dropped when rendering the machine classes anyway. Pass nil oldWorkers on creation.
func ValidateWorkersReservedTagKeys(oldWorkers, newWorkers []core.Worker, fldPath *field.Path) field.ErrorList {
	const reservedTagKeyMessage = `keys containing "` + openstack.ServerTagClusterPrefix + `" or "` + openstack.ServerTagRolePrefix + `" are reserved for server tags managed by the provider extension`

	allErrs := field.ErrorList{}

	for i, newWorker := range newWorkers {
		var (
			workerFldPath = fldPath.Index(i)
			existingKeys  = sets.New[string]()
		)

		for _, oldWorker := range oldWorkers {
			if oldWorker.Name == newWorker.Name {
				existingKeys = reservedTagKeys(oldWorker)
				break
			}
		}

		for _, key := range slices.Sorted(maps.Keys(newWorker.Labels)) {
			if openstack.IsReservedServerTagKey(key) && !existingKeys.Has(openstack.NormalizeServerTagKey(key)) {
				allErrs = append(allErrs,
					field.Forbidden(workerFldPath.Child("labels").Key(key), reservedTagKeyMessage))
			}
		}

		workerConfig := decodeWorkerConfigOrNil(newWorker)
		if workerConfig == nil {
			// decoding errors are reported by ValidateWorkers
			continue
		}
		for j, ml := range workerConfig.MachineLabels {
			if openstack.IsReservedServerTagKey(ml.Name) && !existingKeys.Has(openstack.NormalizeServerTagKey(ml.Name)) {
				allErrs = append(allErrs,
					field.Forbidden(workerFldPath.Child("providerConfig", "machineLabels").
						Index(j).Child("name"), reservedTagKeyMessage))
			}
		}
	}

	return allErrs
}

// reservedTagKeys returns the normalized reserved keys of the worker pool labels and machine labels of the given worker.
func reservedTagKeys(worker core.Worker) sets.Set[string] {
	keys := sets.New[string]()
	for key := range worker.Labels {
		if openstack.IsReservedServerTagKey(key) {
			keys.Insert(openstack.NormalizeServerTagKey(key))
		}
	}
	if workerConfig := decodeWorkerConfigOrNil(worker); workerConfig != nil {
		for _, ml := range workerConfig.MachineLabels {
			if openstack.IsReservedServerTagKey(ml.Name) {
				keys.Insert(openstack.NormalizeServerTagKey(ml.Name))
			}
		}
	}
	return keys
}

func decodeWorkerConfigOrNil(worker core.Worker) *api.WorkerConfig {
	if worker.ProviderConfig == nil {
		return nil
	}
	workerConfig, err := helper.WorkerConfigFromRawExtension(worker.ProviderConfig)
	if err != nil {
		return nil
	}
	return workerConfig
}
