// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package validation_test

import (
	"time"

	"github.com/gardener/gardener/pkg/apis/core"
	"github.com/gardener/gardener/pkg/apis/core/v1beta1"
	v1beta1constants "github.com/gardener/gardener/pkg/apis/core/v1beta1/constants"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	. "github.com/onsi/gomega/gstruct"
	"github.com/onsi/gomega/types"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"k8s.io/utils/ptr"

	api "github.com/gardener/gardener-extension-provider-openstack/pkg/apis/openstack"
	. "github.com/gardener/gardener-extension-provider-openstack/pkg/apis/openstack/validation"
)

var _ = Describe("CloudProfileConfig validation", func() {
	DescribeTableSubtree("#ValidateCloudProfileConfig", func(isCapabilitiesCloudProfile bool) {
		var (
			capabilityDefinitions []v1beta1.CapabilityDefinition
			cloudProfileConfig    *api.CloudProfileConfig
			machineImages         []core.MachineImage
			machineImageName      string
			machineImageVersion   string
			fldPath               *field.Path
		)

		BeforeEach(func() {
			regions := []api.RegionIDMapping{{
				Name: "eu01",
				ID:   "9afa968b-ed9e-4ba0-a394-f74cbb0313w2",
			}}
			var capabilityFlavors []api.MachineImageFlavor

			if isCapabilitiesCloudProfile {
				capabilityDefinitions = []v1beta1.CapabilityDefinition{{
					Name:   v1beta1constants.ArchitectureName,
					Values: []string{"amd64"},
				}}
				capabilityFlavors = []api.MachineImageFlavor{{
					Regions: regions,
					Capabilities: v1beta1.Capabilities{
						v1beta1constants.ArchitectureName: []string{"amd64"},
					}}}
				regions = nil
			} else {
				regions[0].Architecture = ptr.To("amd64")
			}
			machineImageName = "ubuntu"
			machineImageVersion = "1.2.3"
			cloudProfileConfig = &api.CloudProfileConfig{
				Constraints: api.Constraints{
					FloatingPools: []api.FloatingPool{
						{Name: "MY-POOL"},
					},
					LoadBalancerProviders: []api.LoadBalancerProvider{
						{Name: "haproxy"},
					},
				},
				DNSServers: []string{
					"1.2.3.4",
					"5.6.7.8",
				},
				KeyStoneURL: "http://url-to-keystone/v3",
				MachineImages: []api.MachineImages{
					{
						Name: machineImageName,
						Versions: []api.MachineImageVersion{
							{
								Version:           machineImageVersion,
								Image:             "ubuntu-1.2.3",
								Regions:           regions,
								CapabilityFlavors: capabilityFlavors,
							},
						},
					},
				},
			}
			machineImages = []core.MachineImage{
				{
					Name: machineImageName,
					Versions: []core.MachineImageVersion{
						{
							ExpirableVersion: core.ExpirableVersion{Version: machineImageVersion},
							Architectures:    []string{v1beta1constants.ArchitectureAMD64},
						},
					},
				},
			}
			fldPath = field.NewPath("root")
		})

		Context("floating pools constraints", func() {
			It("should enforce that at least one pool has been defined", func() {
				cloudProfileConfig.Constraints.FloatingPools = []api.FloatingPool{}

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeRequired),
					"Field": Equal("root.constraints.floatingPools"),
				}))))
			})

			It("should forbid unsupported pools", func() {
				cloudProfileConfig.Constraints.FloatingPools = []api.FloatingPool{
					{
						Name:   "",
						Region: ptr.To(""),
						Domain: ptr.To(""),
					},
				}

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeRequired),
					"Field": Equal("root.constraints.floatingPools[0].name"),
				})), PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeRequired),
					"Field": Equal("root.constraints.floatingPools[0].region"),
				})), PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeRequired),
					"Field": Equal("root.constraints.floatingPools[0].domain"),
				}))))
			})

			It("should forbid duplicates regions and domains in pools", func() {
				cloudProfileConfig.Constraints.FloatingPools = []api.FloatingPool{
					{
						Name:   "foo",
						Region: ptr.To("rfoo"),
					},
					{
						Name:   "foo",
						Region: ptr.To("rfoo"),
					},
					{
						Name:   "foo",
						Domain: ptr.To("dfoo"),
					},
					{
						Name:   "foo",
						Domain: ptr.To("dfoo"),
					},
					{
						Name:   "foo",
						Domain: ptr.To("dfoo"),
						Region: ptr.To("rfoo"),
					},
					{
						Name:   "foo",
						Domain: ptr.To("dfoo"),
						Region: ptr.To("rfoo"),
					},
				}

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(ConsistOf(
					PointTo(MatchFields(IgnoreExtras, Fields{
						"Type":     Equal(field.ErrorTypeDuplicate),
						"Field":    Equal("root.constraints.floatingPools[1].name"),
						"BadValue": Equal("foo"),
					})),
					PointTo(MatchFields(IgnoreExtras, Fields{
						"Type":     Equal(field.ErrorTypeDuplicate),
						"Field":    Equal("root.constraints.floatingPools[3].name"),
						"BadValue": Equal("foo"),
					})),
					PointTo(MatchFields(IgnoreExtras, Fields{
						"Type":     Equal(field.ErrorTypeDuplicate),
						"Field":    Equal("root.constraints.floatingPools[5].name"),
						"BadValue": Equal("foo"),
					}))))
			})
		})

		Context("load balancer provider constraints", func() {
			It("should enforce that at least one provider has been defined", func() {
				cloudProfileConfig.Constraints.LoadBalancerProviders = []api.LoadBalancerProvider{}

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeRequired),
					"Field": Equal("root.constraints.loadBalancerProviders"),
				}))))
			})

			It("should forbid unsupported providers", func() {
				cloudProfileConfig.Constraints.LoadBalancerProviders = []api.LoadBalancerProvider{
					{
						Name:   "",
						Region: ptr.To(""),
					},
				}

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeRequired),
					"Field": Equal("root.constraints.loadBalancerProviders[0].name"),
				})), PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeRequired),
					"Field": Equal("root.constraints.loadBalancerProviders[0].region"),
				}))))
			})

			It("should forbid exact duplicate name/region in providers", func() {
				cloudProfileConfig.Constraints.LoadBalancerProviders = []api.LoadBalancerProvider{
					{
						Name:   "foo",
						Region: ptr.To("foo"),
					},
					{
						Name:   "foo",
						Region: ptr.To("foo"),
					},
				}

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeDuplicate),
					"Field": Equal("root.constraints.loadBalancerProviders[1]"),
				}))))
			})

			It("should allow multiple providers in the same region", func() {
				cloudProfileConfig.Constraints.LoadBalancerProviders = []api.LoadBalancerProvider{
					{
						Name:   "foo",
						Region: ptr.To("foo"),
					},
					{
						Name:   "bar",
						Region: ptr.To("foo"),
					},
				}

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(BeEmpty())
			})

			It("should allow multiple default providers", func() {
				cloudProfileConfig.Constraints.LoadBalancerProviders = []api.LoadBalancerProvider{
					{
						Name: "foo",
					},
					{
						Name: "bar",
					},
				}

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(BeEmpty())
			})
		})

		It("should allow a mixture of default and regional providers", func() {
			cloudProfileConfig.Constraints.LoadBalancerProviders = []api.LoadBalancerProvider{
				{
					Name: "foo",
				},
				{
					Name: "bar",
				},
				{
					Name:   "foo",
					Region: ptr.To("foo"),
				},
				{
					Name:   "baz",
					Region: ptr.To("bar"),
				},
			}

			errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

			Expect(errorList).To(BeEmpty())
		})

		Context("keystone url validation", func() {
			It("should forbid keystone urls with unsupported format", func() {
				cloudProfileConfig.KeyStoneURL = ""
				cloudProfileConfig.KeyStoneURLs = nil

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeRequired),
					"Field": Equal("root.keyStoneURL"),
				}))))
			})

			It("should forbid keystone urls with missing keys", func() {
				cloudProfileConfig.KeyStoneURL = ""
				cloudProfileConfig.KeyStoneURLs = []api.KeyStoneURL{{}}

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeRequired),
					"Field": Equal("root.keyStoneURLs[0].region"),
				})), PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeRequired),
					"Field": Equal("root.keyStoneURLs[0].url"),
				}))))
			})

			It("should forbid duplicate regions for keystone urls", func() {
				cloudProfileConfig.KeyStoneURL = ""
				cloudProfileConfig.KeyStoneURLs = []api.KeyStoneURL{
					{
						Region: "foo",
						URL:    "bar",
					},
					{
						Region: "foo",
						URL:    "bar",
					},
				}

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeDuplicate),
					"Field": Equal("root.keyStoneURLs[1].region"),
				}))))
			})
		})

		It("should forbid invalid keystone CA Certs", func() {
			cloudProfileConfig.KeyStoneCACert = ptr.To("foo")

			errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)
			Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
				"Type":   Equal(field.ErrorTypeInvalid),
				"Field":  Equal("root.caCert"),
				"Detail": Equal("caCert is not a valid PEM-encoded certificate"),
			}))))
		})

		Context("dns server validation", func() {
			It("should forbid not invalid dns server ips", func() {
				cloudProfileConfig.DNSServers = []string{"not-a-valid-ip"}

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeInvalid),
					"Field": Equal("root.dnsServers[0]"),
				}))))
			})
		})

		Context("dhcp domain validation", func() {
			It("should forbid not specifying a value when the key is present", func() {
				cloudProfileConfig.DHCPDomain = ptr.To("")

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeRequired),
					"Field": Equal("root.dhcpDomain"),
				}))))
			})
		})

		Context("machine image validation", func() {
			It("should pass validation", func() {
				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)
				Expect(errorList).To(BeEmpty())
			})

			It("should pass validation even without regions in the machineImage version", func() {
				cloudProfileConfig.MachineImages[0].Versions[0].Regions = nil
				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)
				Expect(errorList).To(BeEmpty())
			})

			It("should enforce that at least one machine image has been defined", func() {
				cloudProfileConfig.MachineImages = []api.MachineImages{}

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeRequired),
					"Field": Equal("root.machineImages"),
				})), PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeRequired),
					"Field": Equal("spec.machineImages[0]"),
				}))))
			})

			It("should forbid unsupported machine image configuration", func() {
				cloudProfileConfig.MachineImages = []api.MachineImages{{}}

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeRequired),
					"Field": Equal("root.machineImages[0].name"),
				})), PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeRequired),
					"Field": Equal("root.machineImages[0].versions"),
				})), PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeRequired),
					"Field": Equal("spec.machineImages[0]"),
				}))))
			})

			It("should forbid unsupported machine image version configuration", func() {
				cloudProfileConfig.MachineImages = []api.MachineImages{
					{
						Name:     "abc",
						Versions: []api.MachineImageVersion{{}},
					},
				}

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeRequired),
					"Field": Equal("root.machineImages[0].versions[0].version"),
				})), PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeRequired),
					"Field": Equal("spec.machineImages[0]"),
				}))))
			})

			It("should forbid missing architecture or capabilitySet mapping", func() {
				var fieldMatcher types.GomegaMatcher
				if isCapabilitiesCloudProfile {
					machineImages[0].Versions[0].CapabilityFlavors = []core.MachineImageFlavor{
						{Capabilities: core.Capabilities{v1beta1constants.ArchitectureName: []string{"arm64"}}},
					}
					fieldMatcher = Equal("spec.machineImages[0].versions[0].capabilityFlavors[0]")
				} else {
					machineImages[0].Versions[0].Architectures = []string{"arm64"}
					fieldMatcher = Equal("spec.machineImages[0].versions[0]")
				}
				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)
				Expect(errorList).To(ConsistOf(
					PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": fieldMatcher})),
				))
			})
			It("should automatically use amd64 (or default to capabilityDefinitions)", func() {
				if !isCapabilitiesCloudProfile {
					cloudProfileConfig.MachineImages[0].Versions[0].Regions[0].Architecture = nil
				}
				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)
				Expect(errorList).To(BeEmpty())
			})

			Context("region mapping validation", func() {
				It("should forbid empty region name", func() {
					var fieldMatcher string
					var regions = []api.RegionIDMapping{{
						ID: "abc_foo",
					}}

					if isCapabilitiesCloudProfile {
						fieldMatcher = "root.machineImages[0].versions[0].capabilityFlavors[0].regions[0].name"
						cloudProfileConfig.MachineImages[0].Versions[0].CapabilityFlavors[0].Regions = regions
					} else {
						fieldMatcher = "root.machineImages[0].versions[0].regions[0].name"
						cloudProfileConfig.MachineImages[0].Versions[0].Regions = regions
					}

					errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

					Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
						"Type":  Equal(field.ErrorTypeRequired),
						"Field": Equal(fieldMatcher),
					}))))
				})

				It("should forbid empty image ID", func() {
					var fieldMatcher string

					var regions = []api.RegionIDMapping{{
						Name: "eu01",
					}}
					if isCapabilitiesCloudProfile {
						fieldMatcher = "root.machineImages[0].versions[0].capabilityFlavors[0].regions[0].id"
						cloudProfileConfig.MachineImages[0].Versions[0].CapabilityFlavors[0].Regions = regions
					} else {
						fieldMatcher = "root.machineImages[0].versions[0].regions[0].id"
						cloudProfileConfig.MachineImages[0].Versions[0].Regions = regions
					}

					errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

					Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
						"Type":  Equal(field.ErrorTypeRequired),
						"Field": Equal(fieldMatcher),
					}))))
				})

				It("should forbid unknown architectures", func() {

					var notSupportedField, requiredField types.GomegaMatcher
					if isCapabilitiesCloudProfile {
						cloudProfileConfig.MachineImages[0].Versions[0].CapabilityFlavors[0].Capabilities = v1beta1.Capabilities{
							v1beta1constants.ArchitectureName: []string{"foo"},
						}
						notSupportedField = Equal("root.machineImages[0].versions[0].capabilityFlavors[0].capabilities.architecture[0]")
						requiredField = Equal("spec.machineImages[0].versions[0].capabilityFlavors[0]")
					} else {
						cloudProfileConfig.MachineImages[0].Versions[0].Regions[0].Architecture = ptr.To("foo")
						notSupportedField = Equal("root.machineImages[0].versions[0].regions[0].architecture")
						requiredField = Equal("spec.machineImages[0].versions[0]")

					}
					errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

					Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
						"Type":  Equal(field.ErrorTypeNotSupported),
						"Field": notSupportedField,
					})), PointTo(MatchFields(IgnoreExtras, Fields{
						"Type":  Equal(field.ErrorTypeRequired),
						"Field": requiredField,
					}))))

				})
			})

			Context("mixed format validation (capabilities CloudProfile)", func() {
				BeforeEach(func() {
					if !isCapabilitiesCloudProfile {
						Skip("mixed format tests only apply to capabilities CloudProfiles")
					}
				})

				It("should allow old-format regions in a capabilities CloudProfile", func() {
					// Use old format (regions with architecture) instead of capabilityFlavors
					cloudProfileConfig.MachineImages[0].Versions[0].CapabilityFlavors = nil
					cloudProfileConfig.MachineImages[0].Versions[0].Regions = []api.RegionIDMapping{{
						Name:         "eu01",
						ID:           "ubuntu-amd64-id",
						Architecture: ptr.To("amd64"),
					}}

					errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)
					Expect(errorList).To(BeEmpty())
				})

				It("should forbid both regions AND capabilityFlavors on the same version", func() {
					cloudProfileConfig.MachineImages[0].Versions[0].Regions = []api.RegionIDMapping{{
						Name:         "eu01",
						ID:           "ubuntu-amd64-id",
						Architecture: ptr.To("amd64"),
					}}
					// capabilityFlavors is already set from BeforeEach

					errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)
					Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
						"Type":  Equal(field.ErrorTypeForbidden),
						"Field": Equal("root.machineImages[0].versions[0]"),
					}))))
				})

				It("should allow mixed format across versions within the same image", func() {
					capabilityDefinitions = []v1beta1.CapabilityDefinition{{
						Name:   v1beta1constants.ArchitectureName,
						Values: []string{"amd64", "arm64"},
					}}
					// Version 1.2.3: old format (regions with architecture)
					cloudProfileConfig.MachineImages[0].Versions[0].CapabilityFlavors = nil
					cloudProfileConfig.MachineImages[0].Versions[0].Regions = []api.RegionIDMapping{
						{Name: "eu01", ID: "ubuntu-1.2.3-amd64", Architecture: ptr.To("amd64")},
						{Name: "eu01", ID: "ubuntu-1.2.3-arm64", Architecture: ptr.To("arm64")},
					}
					// Version 2.0.0: new format (capabilityFlavors)
					cloudProfileConfig.MachineImages[0].Versions = append(cloudProfileConfig.MachineImages[0].Versions, api.MachineImageVersion{
						Version: "2.0.0",
						CapabilityFlavors: []api.MachineImageFlavor{
							{
								Regions:      []api.RegionIDMapping{{Name: "eu01", ID: "ubuntu-2.0.0-amd64"}},
								Capabilities: v1beta1.Capabilities{v1beta1constants.ArchitectureName: []string{"amd64"}},
							},
							{
								Regions:      []api.RegionIDMapping{{Name: "eu01", ID: "ubuntu-2.0.0-arm64"}},
								Capabilities: v1beta1.Capabilities{v1beta1constants.ArchitectureName: []string{"arm64"}},
							},
						},
					})

					// Spec version for 1.2.3: uses CapabilityFlavors with separate per-arch entries
					machineImages[0].Versions[0].CapabilityFlavors = []core.MachineImageFlavor{
						{Capabilities: core.Capabilities{v1beta1constants.ArchitectureName: []string{"amd64"}}},
						{Capabilities: core.Capabilities{v1beta1constants.ArchitectureName: []string{"arm64"}}},
					}
					// Spec version for 2.0.0: also uses CapabilityFlavors
					machineImages[0].Versions = append(machineImages[0].Versions, core.MachineImageVersion{
						ExpirableVersion: core.ExpirableVersion{Version: "2.0.0"},
						CapabilityFlavors: []core.MachineImageFlavor{
							{Capabilities: core.Capabilities{v1beta1constants.ArchitectureName: []string{"amd64"}}},
							{Capabilities: core.Capabilities{v1beta1constants.ArchitectureName: []string{"arm64"}}},
						},
					})

					errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)
					Expect(errorList).To(BeEmpty())
				})

				It("should fail when old-format regions are missing a required architecture", func() {
					capabilityDefinitions = []v1beta1.CapabilityDefinition{{
						Name:   v1beta1constants.ArchitectureName,
						Values: []string{"amd64", "arm64"},
					}}
					// Old format regions only provide amd64
					cloudProfileConfig.MachineImages[0].Versions[0].CapabilityFlavors = nil
					cloudProfileConfig.MachineImages[0].Versions[0].Regions = []api.RegionIDMapping{{
						Name:         "eu01",
						ID:           "ubuntu-amd64-id",
						Architecture: ptr.To("amd64"),
					}}
					// Spec requires both amd64 and arm64 via separate CapabilityFlavors
					machineImages[0].Versions[0].CapabilityFlavors = []core.MachineImageFlavor{
						{Capabilities: core.Capabilities{v1beta1constants.ArchitectureName: []string{"amd64"}}},
						{Capabilities: core.Capabilities{v1beta1constants.ArchitectureName: []string{"arm64"}}},
					}

					errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)
					Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
						"Type":   Equal(field.ErrorTypeRequired),
						"Field":  Equal("spec.machineImages[0].versions[0].capabilityFlavors[1]"),
						"Detail": ContainSubstring("arm64"),
					}))))
				})

				It("should default architecture to amd64 for old-format regions without explicit architecture", func() {
					cloudProfileConfig.MachineImages[0].Versions[0].CapabilityFlavors = nil
					cloudProfileConfig.MachineImages[0].Versions[0].Regions = []api.RegionIDMapping{{
						Name: "eu01",
						ID:   "ubuntu-amd64-id",
						// No Architecture set - should default to amd64
					}}

					errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)
					Expect(errorList).To(BeEmpty())
				})

				It("should forbid architecture field in capability flavor regions", func() {
					cloudProfileConfig.MachineImages[0].Versions[0].CapabilityFlavors[0].Regions = []api.RegionIDMapping{{
						Name:         "eu01",
						ID:           "ubuntu-amd64-id",
						Architecture: ptr.To("amd64"),
					}}

					errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)
					Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
						"Type":  Equal(field.ErrorTypeForbidden),
						"Field": Equal("root.machineImages[0].versions[0].capabilityFlavors[0].regions[0].architecture"),
					}))))
				})

				It("should forbid capabilityFlavors in a non-capabilities CloudProfile", func() {
					// This test verifies the inverse: capabilityFlavors are forbidden when no capabilityDefinitions
					errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, nil, fldPath)
					Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
						"Type":  Equal(field.ErrorTypeForbidden),
						"Field": Equal("root.machineImages[0].versions[0].capabilityFlavors"),
					}))))
				})
			})
		})

		Context("server group policy validation", func() {
			It("should forbid empty server group policy", func() {
				cloudProfileConfig.ServerGroupPolicies = []string{
					"affinity",
					"",
				}

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeRequired),
					"Field": Equal("root.serverGroupPolicies[1]"),
				}))))
			})
		})

		Context("csi attacher reconcile sync validation", func() {
			It("should fail if attacherReconcileSync is smaller than 1m", func() {
				cloudProfileConfig.AttacherReconcileSync = &metav1.Duration{Duration: 30 * time.Second}

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeInvalid),
					"Field": Equal("root.attacherReconcileSync"),
				}))))
			})

			It("should succeed with attacherReconcileSync of at least 1m", func() {
				cloudProfileConfig.AttacherReconcileSync = &metav1.Duration{Duration: time.Minute}

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(BeEmpty())
			})
		})

		Context("storage class validation", func() {
			It("should allow region specific storage class settings", func() {
				cloudProfileConfig.StorageClasses = []api.StorageClassDefinition{{
					Name:       "example-sc",
					Parameters: map[string]string{"type": "storage_premium_perf0"},
					Regions: []api.StorageClassRegion{
						{Name: "europe-west", Parameters: map[string]string{"type": "premium"}},
						{Name: "asia", Unavailable: ptr.To(true)},
					},
				}}

				Expect(ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)).To(BeEmpty())
			})

			It("should forbid empty region names", func() {
				cloudProfileConfig.StorageClasses = []api.StorageClassDefinition{{
					Name:    "example-sc",
					Regions: []api.StorageClassRegion{{Name: ""}},
				}}

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeRequired),
					"Field": Equal("root.storageClasses[0].regions[0].name"),
				}))))
			})

			It("should forbid duplicate regions for the same storage class", func() {
				cloudProfileConfig.StorageClasses = []api.StorageClassDefinition{{
					Name: "example-sc",
					Regions: []api.StorageClassRegion{
						{Name: "europe-west", Parameters: map[string]string{"type": "premium"}},
						{Name: "europe-west", Unavailable: ptr.To(true)},
					},
				}}

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeDuplicate),
					"Field": Equal("root.storageClasses[0].regions[1].name"),
				}))))
			})

			It("should allow the same region for different storage classes", func() {
				cloudProfileConfig.StorageClasses = []api.StorageClassDefinition{
					{
						Name:    "example-sc",
						Regions: []api.StorageClassRegion{{Name: "europe-west", Unavailable: ptr.To(true)}},
					},
					{
						Name:    "other-sc",
						Regions: []api.StorageClassRegion{{Name: "europe-west", Unavailable: ptr.To(true)}},
					},
				}

				Expect(ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)).To(BeEmpty())
			})

			It("should forbid parameters for a region in which the storage class is unavailable", func() {
				cloudProfileConfig.StorageClasses = []api.StorageClassDefinition{{
					Name: "example-sc",
					Regions: []api.StorageClassRegion{{
						Name:        "asia",
						Unavailable: ptr.To(true),
						Parameters:  map[string]string{"type": "premium"},
					}},
				}}

				errorList := ValidateCloudProfileConfig(cloudProfileConfig, machineImages, capabilityDefinitions, fldPath)

				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeForbidden),
					"Field": Equal("root.storageClasses[0].regions[0].parameters"),
				}))))
			})
		})
	},
		Entry("CloudProfile uses regions only", false),
		Entry("CloudProfile uses capabilities", true))
})

var _ = Describe("LoadBalancerClass validation", func() {
	var (
		loadBalancerClasses []api.LoadBalancerClass
		fieldPath           *field.Path
		testUUID            string
	)

	BeforeEach(func() {
		fieldPath = field.NewPath("loadBalancerClasses")

		testUUID = "123e4567-e89b-12d3-a456-426614174000"
		loadBalancerClasses = []api.LoadBalancerClass{{
			Name: "test1",
		}}
	})

	Context("LoadBalancerClass", func() {
		It("should pass as LoadBalancerClass is valid", func() {
			errorList := ValidateLoadBalancerClasses(loadBalancerClasses, fieldPath)
			Expect(errorList).To(BeEmpty())
		})

		It("should fail as LoadBalancerClass has an invalid purpose", func() {
			loadBalancerClasses[0].Purpose = ptr.To("invalid")

			errorList := ValidateLoadBalancerClasses(loadBalancerClasses, fieldPath)
			Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
				"Type":  Equal(field.ErrorTypeInvalid),
				"Field": Equal("loadBalancerClasses[0]"),
			}))))
		})

		It("should fail as LoadBalancerClass specifies floating subnet by id, name and tags in parallel", func() {
			loadBalancerClasses[0].FloatingSubnetID = ptr.To(testUUID)
			loadBalancerClasses[0].FloatingSubnetName = ptr.To("floating-subnet-name")
			loadBalancerClasses[0].FloatingSubnetTags = ptr.To("floating-subnet-tags")

			errorList := ValidateLoadBalancerClasses(loadBalancerClasses, fieldPath)
			Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
				"Type":  Equal(field.ErrorTypeForbidden),
				"Field": Equal("loadBalancerClasses[0]"),
			}))))
		})

		It("should fail as LoadBalancerClass specifies floating subnet by id and name", func() {
			loadBalancerClasses[0].FloatingSubnetID = ptr.To(testUUID)
			loadBalancerClasses[0].FloatingSubnetName = ptr.To("floating-subnet-name")

			errorList := ValidateLoadBalancerClasses(loadBalancerClasses, fieldPath)
			Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
				"Type":  Equal(field.ErrorTypeForbidden),
				"Field": Equal("loadBalancerClasses[0]"),
			}))))
		})

		It("should fail as LoadBalancerClass specifies floating subnet by id and tags", func() {
			loadBalancerClasses[0].FloatingSubnetID = ptr.To(testUUID)
			loadBalancerClasses[0].FloatingSubnetTags = ptr.To("floating-subnet-tags")

			errorList := ValidateLoadBalancerClasses(loadBalancerClasses, fieldPath)
			Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
				"Type":  Equal(field.ErrorTypeForbidden),
				"Field": Equal("loadBalancerClasses[0]"),
			}))))
		})

		It("should fail as LoadBalancerClass specifies floating subnet by name and tags", func() {
			loadBalancerClasses[0].FloatingSubnetName = ptr.To("floating-subnet-name")
			loadBalancerClasses[0].FloatingSubnetTags = ptr.To("floating-subnet-tags")

			errorList := ValidateLoadBalancerClasses(loadBalancerClasses, fieldPath)
			Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
				"Type":  Equal(field.ErrorTypeForbidden),
				"Field": Equal("loadBalancerClasses[0]"),
			}))))
		})

		It("should fail as LoadBalancerClass has an invalid subnetID (non-UUID value)", func() {
			loadBalancerClasses[0].SubnetID = ptr.To("not-a-valid-uuid")

			errorList := ValidateLoadBalancerClasses(loadBalancerClasses, fieldPath)
			Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
				"Type":  Equal(field.ErrorTypeInvalid),
				"Field": Equal("loadBalancerClasses[0].subnetID"),
			}))))
		})

		It("should pass as LoadBalancerClass has a valid subnetID UUID", func() {
			loadBalancerClasses[0].SubnetID = ptr.To(testUUID)

			errorList := ValidateLoadBalancerClasses(loadBalancerClasses, fieldPath)
			Expect(errorList).To(BeEmpty())
		})
	})

	Context("LoadBalancerClassList", func() {
		BeforeEach(func() {
			loadBalancerClasses = append(loadBalancerClasses, api.LoadBalancerClass{
				Name: "test2",
			})
		})

		It("should pass as no name clashes, no duplicate default or private LoadBalancerClasses", func() {
			errorList := ValidateLoadBalancerClasses(loadBalancerClasses, fieldPath)
			Expect(errorList).To(BeEmpty())
		})

		It("should fail as names of LoadBalancerClasses are not unique", func() {
			loadBalancerClasses[0].Name = "test"
			loadBalancerClasses[1].Name = "test"

			errorList := ValidateLoadBalancerClasses(loadBalancerClasses, fieldPath)
			Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
				"Type":  Equal(field.ErrorTypeDuplicate),
				"Field": Equal("loadBalancerClasses[1].name"),
			}))))
		})

		Context("Default LoadBalancerClasses", func() {
			It("should fail as there are multiple LoadBalancerClasses with purpose default", func() {
				loadBalancerClasses[0].Purpose = ptr.To("default")
				loadBalancerClasses[1].Purpose = ptr.To("default")

				errorList := ValidateLoadBalancerClasses(loadBalancerClasses, fieldPath)
				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeInvalid),
					"Field": Equal("loadBalancerClasses"),
				}))))
			})

			It("should fail as there are multiple default LoadBalancerClasses", func() {
				loadBalancerClasses[0].Purpose = ptr.To("default")
				loadBalancerClasses[1].Name = "default"

				errorList := ValidateLoadBalancerClasses(loadBalancerClasses, fieldPath)
				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeInvalid),
					"Field": Equal("loadBalancerClasses"),
				}))))
			})
		})

		Context("Private LoadBalancerClasses", func() {
			It("should fail as there are multiple LoadBalancerClasses with purpose private", func() {
				loadBalancerClasses[0].Purpose = ptr.To("private")
				loadBalancerClasses[1].Purpose = ptr.To("private")

				errorList := ValidateLoadBalancerClasses(loadBalancerClasses, fieldPath)
				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeInvalid),
					"Field": Equal("loadBalancerClasses"),
				}))))
			})

			It("should fail as there are multiple private LoadBalancerClasses", func() {
				loadBalancerClasses[0].Purpose = ptr.To("private")
				loadBalancerClasses[1].Name = "private"

				errorList := ValidateLoadBalancerClasses(loadBalancerClasses, fieldPath)
				Expect(errorList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
					"Type":  Equal(field.ErrorTypeInvalid),
					"Field": Equal("loadBalancerClasses"),
				}))))
			})
		})
	})
})
