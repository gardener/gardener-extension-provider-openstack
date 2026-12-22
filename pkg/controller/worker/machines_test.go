// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package worker_test

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	extensionscontroller "github.com/gardener/gardener/extensions/pkg/controller"
	"github.com/gardener/gardener/extensions/pkg/controller/worker"
	genericworkeractuator "github.com/gardener/gardener/extensions/pkg/controller/worker/genericactuator"
	gardencorev1beta1 "github.com/gardener/gardener/pkg/apis/core/v1beta1"
	v1beta1constants "github.com/gardener/gardener/pkg/apis/core/v1beta1/constants"
	extensionsv1alpha1 "github.com/gardener/gardener/pkg/apis/extensions/v1alpha1"
	"github.com/gardener/gardener/pkg/client/kubernetes"
	mockkubernetes "github.com/gardener/gardener/pkg/client/kubernetes/mock"
	"github.com/gardener/gardener/pkg/utils"
	machinev1alpha1 "github.com/gardener/machine-controller-manager/pkg/apis/machine/v1alpha1"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"go.uber.org/mock/gomock"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	fakeclient "sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/gardener/gardener-extension-provider-openstack/charts"
	api "github.com/gardener/gardener-extension-provider-openstack/pkg/apis/openstack"
	apiv1alpha1 "github.com/gardener/gardener-extension-provider-openstack/pkg/apis/openstack/v1alpha1"
	. "github.com/gardener/gardener-extension-provider-openstack/pkg/controller/worker"
	"github.com/gardener/gardener-extension-provider-openstack/pkg/openstack"
)

var _ = Describe("Machines", func() {
	var (
		ctx = context.Background()

		ctrl         *gomock.Controller
		c            client.Client
		chartApplier *mockkubernetes.MockChartApplier

		workerDelegate genericworkeractuator.WorkerDelegate
		scheme         *runtime.Scheme
	)

	BeforeEach(func() {
		ctrl = gomock.NewController(GinkgoT())

		chartApplier = mockkubernetes.NewMockChartApplier(ctrl)

		scheme = runtime.NewScheme()
		_ = api.AddToScheme(scheme)
		_ = apiv1alpha1.AddToScheme(scheme)
	})

	AfterEach(func() {
		ctrl.Finish()
	})

	Context("workerDelegate", func() {

		BeforeEach(func() {
			workerDelegate, _ = NewWorkerDelegate(nil, scheme, nil, nil, nil, nil)
		})

		Describe("#TestLabelNormalization", func() {
			It("should return the correct list of labels", func() {
				input := map[string]string{
					"a/b/c":     "value",
					"test/node": "value",
					"node-role": "value",
				}

				output := NormalizeLabelsForMachineClass(input)
				expected := map[string]string{
					"a-b-c":     "value",
					"test-node": "value",
					"node-role": "value",
				}
				Expect(output).To(Equal(expected))
			})
		})

		DescribeTableSubtree("#GenerateMachineDeployments, #DeployMachineClasses", func(isCapabilitiesCloudProfile bool, usesGlobalImageNames bool) {

			var (
				namespace        string
				technicalID      string
				cloudProfileName string

				openstackAuthURL string
				region           string

				machineImageName    string
				machineImageVersion string
				machineImage        string
				machineImageID      string

				archAMD string
				archARM string

				keyName                     string
				machineType, machineTypeArm string
				userData                    []byte
				userDataSecretName          string
				userDataSecretDataKey       string
				nodeAgentSecretName         string
				networkID                   string
				podCIDR                     string
				subnetID                    string
				securityGroupName           string

				namePool1           string
				minPool1            int32
				maxPool1            int32
				maxSurgePool1       intstr.IntOrString
				maxUnavailablePool1 intstr.IntOrString

				namePool2           string
				minPool2            int32
				maxPool2            int32
				priorityPool2       *int32
				maxSurgePool2       intstr.IntOrString
				maxUnavailablePool2 intstr.IntOrString

				namePool3 string

				zone1 string
				zone2 string

				nodeCapacity           corev1.ResourceList
				nodeTemplatePool1Zone1 machinev1alpha1.NodeTemplate
				nodeTemplatePool2Zone1 machinev1alpha1.NodeTemplate
				nodeTemplatePool3Zone1 machinev1alpha1.NodeTemplate
				nodeTemplatePool1Zone2 machinev1alpha1.NodeTemplate
				nodeTemplatePool2Zone2 machinev1alpha1.NodeTemplate
				nodeTemplatePool3Zone2 machinev1alpha1.NodeTemplate

				machineConfiguration *machinev1alpha1.MachineConfiguration

				workerPoolHash1 string
				workerPoolHash2 string
				workerPoolHash3 string

				shootVersionMajorMinor string
				shootVersion           string
				clusterWithoutImages   *extensionscontroller.Cluster
				cluster                *extensionscontroller.Cluster
				w                      *extensionsv1alpha1.Worker

				emptyClusterAutoscalerAnnotations map[string]string
				capabilitiesAmd, capabilitiesArm  gardencorev1beta1.Capabilities
				capabilityDefinitions             []gardencorev1beta1.CapabilityDefinition
			)

			BeforeEach(func() {
				if isCapabilitiesCloudProfile {
					capabilityDefinitions = []gardencorev1beta1.CapabilityDefinition{
						{Name: "some-capability", Values: []string{"a", "b", "c"}},
						{Name: v1beta1constants.ArchitectureName, Values: []string{v1beta1constants.ArchitectureAMD64, v1beta1constants.ArchitectureARM64}},
					}
					capabilitiesAmd = gardencorev1beta1.Capabilities{
						v1beta1constants.ArchitectureName: []string{v1beta1constants.ArchitectureAMD64},
					}
					capabilitiesArm = gardencorev1beta1.Capabilities{
						v1beta1constants.ArchitectureName: []string{"arm64"},
					}

				}
				if usesGlobalImageNames {
					machineImageID = ""
				} else {
					machineImageID = "my-image-ID"
				}

				namespace = "control-plane-namespace"
				technicalID = "shoot--foobar--openstack"
				cloudProfileName = "openstack"

				region = "eu-de-1"

				openstackAuthURL = "auth-url"

				machineImageName = "my-os"
				machineImageVersion = "123.4.5-foo+bar123"
				machineImage = "my-image-in-glance"

				archAMD = "amd64"
				archARM = "arm64"

				keyName = "key-name"
				machineType = "large"
				machineTypeArm = "large-arm"
				userData = []byte("some-user-data")
				userDataSecretName = "userdata-secret-name"
				userDataSecretDataKey = "userdata-secret-key"
				nodeAgentSecretName = "node-agent-secret-name"
				networkID = "network-id"
				podCIDR = "1.2.3.4/5"
				subnetID = "subnetID"
				securityGroupName = "nodes-sec-group"

				namePool1 = "pool-1"
				minPool1 = 5
				maxPool1 = 10
				maxSurgePool1 = intstr.FromInt32(3)
				maxUnavailablePool1 = intstr.FromInt32(2)

				namePool2 = "pool-2"
				minPool2 = 30
				maxPool2 = 45
				priorityPool2 = ptr.To[int32](100)
				maxSurgePool2 = intstr.FromInt32(10)
				maxUnavailablePool2 = intstr.FromInt32(15)

				namePool3 = "pool-3"

				zone1 = region + "a"
				zone2 = region + "b"

				emptyClusterAutoscalerAnnotations = map[string]string{
					"autoscaler.gardener.cloud/max-node-provision-time":              "",
					"autoscaler.gardener.cloud/scale-down-gpu-utilization-threshold": "",
					"autoscaler.gardener.cloud/scale-down-unneeded-time":             "",
					"autoscaler.gardener.cloud/scale-down-unready-time":              "",
					"autoscaler.gardener.cloud/scale-down-utilization-threshold":     "",
				}

				nodeCapacity = corev1.ResourceList{
					"cpu":    resource.MustParse("8"),
					"gpu":    resource.MustParse("1"),
					"memory": resource.MustParse("128Gi"),
				}
				nodeTemplatePool1Zone1 = machinev1alpha1.NodeTemplate{
					Capacity:     nodeCapacity,
					InstanceType: machineType,
					Region:       region,
					Zone:         zone1,
					Architecture: &archAMD,
				}
				nodeTemplatePool1Zone2 = machinev1alpha1.NodeTemplate{
					Capacity:     nodeCapacity,
					InstanceType: machineType,
					Region:       region,
					Zone:         zone2,
					Architecture: &archAMD,
				}

				nodeTemplatePool2Zone1 = machinev1alpha1.NodeTemplate{
					Capacity:     nodeCapacity,
					InstanceType: machineType,
					Region:       region,
					Zone:         zone1,
					Architecture: &archAMD,
				}
				nodeTemplatePool2Zone2 = machinev1alpha1.NodeTemplate{
					Capacity:     nodeCapacity,
					InstanceType: machineType,
					Region:       region,
					Zone:         zone2,
					Architecture: &archAMD,
				}

				nodeTemplatePool3Zone1 = machinev1alpha1.NodeTemplate{
					Capacity:     nodeCapacity,
					InstanceType: machineTypeArm,
					Region:       region,
					Zone:         zone1,
					Architecture: &archARM,
				}
				nodeTemplatePool3Zone2 = machinev1alpha1.NodeTemplate{
					Capacity:     nodeCapacity,
					InstanceType: machineTypeArm,
					Region:       region,
					Zone:         zone2,
					Architecture: &archARM,
				}

				machineConfiguration = &machinev1alpha1.MachineConfiguration{}

				shootVersionMajorMinor = "1.33"
				shootVersion = shootVersionMajorMinor + ".0"

				cloudProfileConfig := &api.CloudProfileConfig{
					TypeMeta: metav1.TypeMeta{
						APIVersion: api.SchemeGroupVersion.String(),
						Kind:       "CloudProfileConfig",
					},
					KeyStoneURL: openstackAuthURL,
				}
				cloudProfileConfigJSON, _ := json.Marshal(cloudProfileConfig)

				clusterWithoutImages = &extensionscontroller.Cluster{
					CloudProfile: &gardencorev1beta1.CloudProfile{
						ObjectMeta: metav1.ObjectMeta{
							Name: cloudProfileName,
						},
						Spec: gardencorev1beta1.CloudProfileSpec{
							ProviderConfig: &runtime.RawExtension{
								Raw: cloudProfileConfigJSON,
							},
						},
					},
					Shoot: &gardencorev1beta1.Shoot{
						Spec: gardencorev1beta1.ShootSpec{
							Networking: &gardencorev1beta1.Networking{
								Pods: &podCIDR,
							},
							Kubernetes: gardencorev1beta1.Kubernetes{
								Version: shootVersion,
							},
						},
						Status: gardencorev1beta1.ShootStatus{
							TechnicalID: technicalID,
						},
					},
				}

				machineImages := []apiv1alpha1.MachineImages{
					{
						Name: machineImageName,
						Versions: []apiv1alpha1.MachineImageVersion{
							{
								Version: machineImageVersion,
								CapabilityFlavors: []apiv1alpha1.MachineImageFlavor{
									{
										Capabilities: capabilitiesArm,
										Image:        machineImage,
										Regions: []apiv1alpha1.RegionIDMapping{
											{
												Name: region,
												ID:   machineImageID,
											},
										},
									},
									{
										Capabilities: capabilitiesAmd,
										Image:        machineImage,
										Regions: []apiv1alpha1.RegionIDMapping{
											{
												Name: region,
												ID:   machineImageID,
											},
										},
									},
								},
							},
						},
					},
				}

				if !isCapabilitiesCloudProfile {
					machineImages = []apiv1alpha1.MachineImages{
						{
							Name: machineImageName,
							Versions: []apiv1alpha1.MachineImageVersion{
								{
									Version: machineImageVersion,
									Image:   machineImage,
									Regions: []apiv1alpha1.RegionIDMapping{
										{
											Name:         region,
											ID:           machineImageID,
											Architecture: ptr.To(archARM),
										},
										{
											Name:         region,
											ID:           machineImageID,
											Architecture: ptr.To(archAMD),
										},
									},
								},
							},
						},
					}
				}

				cloudProfileConfig2 := &apiv1alpha1.CloudProfileConfig{
					TypeMeta: metav1.TypeMeta{
						APIVersion: apiv1alpha1.SchemeGroupVersion.String(),
						Kind:       "CloudProfileConfig",
					},
					KeyStoneURL:   openstackAuthURL,
					MachineImages: machineImages,
				}

				cloudProfileConfigJSON, _ = json.Marshal(cloudProfileConfig2)
				cluster = &extensionscontroller.Cluster{
					CloudProfile: &gardencorev1beta1.CloudProfile{
						ObjectMeta: metav1.ObjectMeta{
							Name: cloudProfileName,
						},
						Spec: gardencorev1beta1.CloudProfileSpec{
							MachineCapabilities: capabilityDefinitions,
							MachineTypes: []gardencorev1beta1.MachineType{
								{
									Name:         machineType,
									Capabilities: capabilitiesAmd,
								},
								{
									Name:         machineTypeArm,
									Architecture: ptr.To(archARM),
									Capabilities: capabilitiesArm,
								},
							},
							ProviderConfig: &runtime.RawExtension{
								Raw: cloudProfileConfigJSON,
							},
						},
					},
					Shoot: clusterWithoutImages.Shoot,
				}

				w = &extensionsv1alpha1.Worker{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "worker",
						Namespace: namespace,
					},
					Spec: extensionsv1alpha1.WorkerSpec{
						SecretRef: corev1.SecretReference{
							Name:      "secret",
							Namespace: namespace,
						},
						Region: region,
						InfrastructureProviderStatus: &runtime.RawExtension{
							Raw: encode(&api.InfrastructureStatus{
								SecurityGroups: []api.SecurityGroup{
									{
										Purpose: api.PurposeNodes,
										Name:    securityGroupName,
									},
								},
								Node: api.NodeStatus{
									KeyName: keyName,
								},
								Networks: api.NetworkStatus{
									ID: networkID,
									Subnets: []api.Subnet{
										{
											Purpose: api.PurposeNodes,
											ID:      subnetID,
										},
									},
								},
							}),
						},
						Pools: []extensionsv1alpha1.WorkerPool{
							{
								Name:           namePool1,
								Minimum:        minPool1,
								Maximum:        maxPool1,
								MaxSurge:       maxSurgePool1,
								MaxUnavailable: maxUnavailablePool1,
								MachineType:    machineType,
								Architecture:   &archAMD,
								MachineImage: extensionsv1alpha1.MachineImage{
									Name:    machineImageName,
									Version: machineImageVersion,
								},
								NodeTemplate: &extensionsv1alpha1.NodeTemplate{
									Capacity: nodeCapacity,
								},
								UserDataSecretRef: corev1.SecretKeySelector{
									LocalObjectReference: corev1.LocalObjectReference{Name: userDataSecretName},
									Key:                  userDataSecretDataKey,
								},
								Zones: []string{
									zone1,
									zone2,
								},
								NodeAgentSecretName: &nodeAgentSecretName,
							},
							{
								Name:           namePool2,
								Minimum:        minPool2,
								Maximum:        maxPool2,
								Priority:       priorityPool2,
								MaxSurge:       maxSurgePool2,
								Architecture:   &archAMD,
								MaxUnavailable: maxUnavailablePool2,
								MachineType:    machineType,
								MachineImage: extensionsv1alpha1.MachineImage{
									Name:    machineImageName,
									Version: machineImageVersion,
								},
								NodeTemplate: &extensionsv1alpha1.NodeTemplate{
									Capacity: nodeCapacity,
								},
								UserDataSecretRef: corev1.SecretKeySelector{
									LocalObjectReference: corev1.LocalObjectReference{Name: userDataSecretName},
									Key:                  userDataSecretDataKey,
								},
								Zones: []string{
									zone1,
									zone2,
								},
								UpdateStrategy:      ptr.To(gardencorev1beta1.AutoInPlaceUpdate),
								KubernetesVersion:   ptr.To(shootVersion),
								NodeAgentSecretName: &nodeAgentSecretName,
							},
							{
								Name:           namePool3,
								Minimum:        minPool2,
								Maximum:        maxPool2,
								Priority:       priorityPool2,
								MaxSurge:       maxSurgePool2,
								Architecture:   &archARM,
								MaxUnavailable: maxUnavailablePool2,
								MachineType:    machineTypeArm,
								MachineImage: extensionsv1alpha1.MachineImage{
									Name:    machineImageName,
									Version: machineImageVersion,
								},
								NodeTemplate: &extensionsv1alpha1.NodeTemplate{
									Capacity: nodeCapacity,
								},
								UserDataSecretRef: corev1.SecretKeySelector{
									LocalObjectReference: corev1.LocalObjectReference{Name: userDataSecretName},
									Key:                  userDataSecretDataKey,
								},
								Zones: []string{
									zone1,
									zone2,
								},
								UpdateStrategy:      ptr.To(gardencorev1beta1.ManualInPlaceUpdate),
								KubernetesVersion:   ptr.To(shootVersion),
								NodeAgentSecretName: &nodeAgentSecretName,
							},
						},
					},
				}

				workerPoolHash1, _ = worker.WorkerPoolHash(w.Spec.Pools[0], cluster, nil, nil)
				workerPoolHash2, _ = worker.WorkerPoolHash(w.Spec.Pools[1], cluster, nil, nil)
				workerPoolHash3, _ = worker.WorkerPoolHash(w.Spec.Pools[2], cluster, nil, nil)

				fakeScheme := runtime.NewScheme()
				Expect(corev1.AddToScheme(fakeScheme)).To(Succeed())
				Expect(extensionsv1alpha1.AddToScheme(fakeScheme)).To(Succeed())
				c = fakeclient.NewClientBuilder().
					WithScheme(fakeScheme).
					WithObjects(
						w,
						&corev1.Secret{
							ObjectMeta: metav1.ObjectMeta{
								Name:      userDataSecretName,
								Namespace: namespace,
							},
							Data: map[string][]byte{userDataSecretDataKey: userData},
						},
					).
					WithStatusSubresource(&extensionsv1alpha1.Worker{}).
					Build()

				workerDelegate, _ = NewWorkerDelegate(c, scheme, chartApplier, w, clusterWithoutImages, nil)
			})

			Describe("machine images", func() {
				var (
					defaultMachineClass map[string]interface{}
					machineDeployments  worker.MachineDeployments
					machineClasses      map[string]interface{}
					workerWithRegion    *extensionsv1alpha1.Worker
					clusterWithRegion   *extensionscontroller.Cluster
				)
				BeforeEach(func() {

					workerWithRegion = w.DeepCopy()
					zone1 = region + "a"
					zone2 = region + "b"
					workerWithRegion.Spec.Region = region
					workerWithRegion.Spec.Pools[0].Zones = []string{zone1, zone2}
					workerWithRegion.Spec.Pools[1].Zones = []string{zone1, zone2}
					workerWithRegion.Spec.Pools[2].Zones = []string{zone1, zone2}

					clusterWithRegion = &extensionscontroller.Cluster{
						CloudProfile: cluster.CloudProfile,
						Shoot:        cluster.Shoot.DeepCopy(),
						Seed:         cluster.Seed,
					}
					clusterWithRegion.Shoot.Spec.Region = region

					defaultMachineClass = map[string]interface{}{
						"region":          region,
						"keyName":         keyName,
						"networkID":       networkID,
						"podNetworkCIDRs": []string{podCIDR},
						"securityGroups":  []string{securityGroupName},
						"subnetIDs":       []string{subnetID},
						"tags": map[string]string{
							fmt.Sprintf("kubernetes.io-cluster-%s", technicalID): "1",
							"kubernetes.io-role-node":                            "1",
						},
						"secret": map[string]interface{}{
							"cloudConfig": string(userData),
						},
						"operatingSystem": map[string]interface{}{
							"operatingSystemName":    machineImageName,
							"operatingSystemVersion": strings.ReplaceAll(machineImageVersion, "+", "_"),
						},
					}

					if usesGlobalImageNames {
						defaultMachineClass["imageName"] = machineImage
					} else {
						defaultMachineClass["imageID"] = machineImageID
					}

					newNodeTemplatePool1Zone1 := &nodeTemplatePool1Zone1
					newNodeTemplatePool1Zone2 := &nodeTemplatePool1Zone2
					newNodeTemplatePool2Zone1 := &nodeTemplatePool2Zone1
					newNodeTemplatePool2Zone2 := &nodeTemplatePool2Zone2
					newNodeTemplatePool3Zone1 := &nodeTemplatePool3Zone1
					newNodeTemplatePool3Zone2 := &nodeTemplatePool3Zone2

					var (
						machineClassPool1Zone1 = addKeyValueToMap(defaultMachineClass, "availabilityZone", zone1)
						machineClassPool1Zone2 = addKeyValueToMap(defaultMachineClass, "availabilityZone", zone2)
						machineClassPool2Zone1 = addKeyValueToMap(defaultMachineClass, "availabilityZone", zone1)
						machineClassPool2Zone2 = addKeyValueToMap(defaultMachineClass, "availabilityZone", zone2)
						machineClassPool3Zone1 = addKeyValueToMap(defaultMachineClass, "availabilityZone", zone1)
						machineClassPool3Zone2 = addKeyValueToMap(defaultMachineClass, "availabilityZone", zone2)

						machineClassNamePool1Zone1 = fmt.Sprintf("%s-%s-z1", technicalID, namePool1)
						machineClassNamePool1Zone2 = fmt.Sprintf("%s-%s-z2", technicalID, namePool1)
						machineClassNamePool2Zone1 = fmt.Sprintf("%s-%s-z1", technicalID, namePool2)
						machineClassNamePool2Zone2 = fmt.Sprintf("%s-%s-z2", technicalID, namePool2)
						machineClassNamePool3Zone1 = fmt.Sprintf("%s-%s-z1", technicalID, namePool3)
						machineClassNamePool3Zone2 = fmt.Sprintf("%s-%s-z2", technicalID, namePool3)

						machineClassWithHashPool1Zone1 = fmt.Sprintf("%s-%s", machineClassNamePool1Zone1, workerPoolHash1)
						machineClassWithHashPool1Zone2 = fmt.Sprintf("%s-%s", machineClassNamePool1Zone2, workerPoolHash1)
						machineClassWithHashPool2Zone1 = fmt.Sprintf("%s-%s", machineClassNamePool2Zone1, workerPoolHash2)
						machineClassWithHashPool2Zone2 = fmt.Sprintf("%s-%s", machineClassNamePool2Zone2, workerPoolHash2)
						machineClassWithHashPool3Zone1 = fmt.Sprintf("%s-%s", machineClassNamePool3Zone1, workerPoolHash3)
						machineClassWithHashPool3Zone2 = fmt.Sprintf("%s-%s", machineClassNamePool3Zone2, workerPoolHash3)
					)
					machineClassPool1Zone1 = addKeyValueToMap(machineClassPool1Zone1, "machineType", machineType)
					machineClassPool1Zone2 = addKeyValueToMap(machineClassPool1Zone2, "machineType", machineType)
					machineClassPool2Zone1 = addKeyValueToMap(machineClassPool2Zone1, "machineType", machineType)
					machineClassPool2Zone2 = addKeyValueToMap(machineClassPool2Zone2, "machineType", machineType)
					machineClassPool3Zone1 = addKeyValueToMap(machineClassPool3Zone1, "machineType", machineTypeArm)
					machineClassPool3Zone2 = addKeyValueToMap(machineClassPool3Zone2, "machineType", machineTypeArm)

					addNameAndSecretToMachineClass(machineClassPool1Zone1, machineClassWithHashPool1Zone1, w.Spec.SecretRef)
					addNameAndSecretToMachineClass(machineClassPool1Zone2, machineClassWithHashPool1Zone2, w.Spec.SecretRef)
					addNameAndSecretToMachineClass(machineClassPool2Zone1, machineClassWithHashPool2Zone1, w.Spec.SecretRef)
					addNameAndSecretToMachineClass(machineClassPool2Zone2, machineClassWithHashPool2Zone2, w.Spec.SecretRef)
					addNameAndSecretToMachineClass(machineClassPool3Zone1, machineClassWithHashPool3Zone1, w.Spec.SecretRef)
					addNameAndSecretToMachineClass(machineClassPool3Zone2, machineClassWithHashPool3Zone2, w.Spec.SecretRef)

					addNodeTemplateToMachineClass(machineClassPool1Zone1, *newNodeTemplatePool1Zone1)
					addNodeTemplateToMachineClass(machineClassPool1Zone2, *newNodeTemplatePool1Zone2)
					addNodeTemplateToMachineClass(machineClassPool2Zone1, *newNodeTemplatePool2Zone1)
					addNodeTemplateToMachineClass(machineClassPool2Zone2, *newNodeTemplatePool2Zone2)
					addNodeTemplateToMachineClass(machineClassPool3Zone1, *newNodeTemplatePool3Zone1)
					addNodeTemplateToMachineClass(machineClassPool3Zone2, *newNodeTemplatePool3Zone2)

					machineClasses = map[string]interface{}{"machineClasses": []map[string]interface{}{
						machineClassPool1Zone1,
						machineClassPool1Zone2,
						machineClassPool2Zone1,
						machineClassPool2Zone2,
						machineClassPool3Zone1,
						machineClassPool3Zone2,
					}}

					labelsZone1 := map[string]string{openstack.CSIDiskDriverTopologyKey: zone1, openstack.CSIManilaDriverTopologyKey: zone1}
					labelsZone2 := map[string]string{openstack.CSIDiskDriverTopologyKey: zone2, openstack.CSIManilaDriverTopologyKey: zone2}
					machineDeployments = worker.MachineDeployments{
						{
							Name:       machineClassNamePool1Zone1,
							ClassName:  machineClassWithHashPool1Zone1,
							SecretName: machineClassWithHashPool1Zone1,
							Minimum:    worker.DistributeOverZones(0, minPool1, 2),
							Maximum:    worker.DistributeOverZones(0, maxPool1, 2),
							PoolName:   namePool1,
							Strategy: machinev1alpha1.MachineDeploymentStrategy{
								Type: machinev1alpha1.RollingUpdateMachineDeploymentStrategyType,
								RollingUpdate: &machinev1alpha1.RollingUpdateMachineDeployment{
									UpdateConfiguration: machinev1alpha1.UpdateConfiguration{
										MaxUnavailable: ptr.To(worker.DistributePositiveIntOrPercent(0, maxUnavailablePool1, 2, minPool1)),
										MaxSurge:       ptr.To(worker.DistributePositiveIntOrPercent(0, maxSurgePool1, 2, maxPool1)),
									},
								},
							},
							Labels:                       labelsZone1,
							MachineConfiguration:         machineConfiguration,
							ClusterAutoscalerAnnotations: emptyClusterAutoscalerAnnotations,
						},
						{
							Name:       machineClassNamePool1Zone2,
							ClassName:  machineClassWithHashPool1Zone2,
							SecretName: machineClassWithHashPool1Zone2,
							Minimum:    worker.DistributeOverZones(1, minPool1, 2),
							Maximum:    worker.DistributeOverZones(1, maxPool1, 2),
							PoolName:   namePool1,
							Strategy: machinev1alpha1.MachineDeploymentStrategy{
								Type: machinev1alpha1.RollingUpdateMachineDeploymentStrategyType,
								RollingUpdate: &machinev1alpha1.RollingUpdateMachineDeployment{
									UpdateConfiguration: machinev1alpha1.UpdateConfiguration{
										MaxUnavailable: ptr.To(worker.DistributePositiveIntOrPercent(1, maxUnavailablePool1, 2, minPool1)),
										MaxSurge:       ptr.To(worker.DistributePositiveIntOrPercent(1, maxSurgePool1, 2, maxPool1)),
									},
								},
							},
							Labels:                       labelsZone2,
							MachineConfiguration:         machineConfiguration,
							ClusterAutoscalerAnnotations: emptyClusterAutoscalerAnnotations,
						},
						{
							Name:       machineClassNamePool2Zone1,
							ClassName:  machineClassWithHashPool2Zone1,
							SecretName: machineClassWithHashPool2Zone1,
							Minimum:    worker.DistributeOverZones(0, minPool2, 2),
							Maximum:    worker.DistributeOverZones(0, maxPool2, 2),
							Priority:   priorityPool2,
							PoolName:   namePool2,
							Strategy: machinev1alpha1.MachineDeploymentStrategy{
								Type: machinev1alpha1.InPlaceUpdateMachineDeploymentStrategyType,
								InPlaceUpdate: &machinev1alpha1.InPlaceUpdateMachineDeployment{
									OrchestrationType: machinev1alpha1.OrchestrationTypeAuto,
									UpdateConfiguration: machinev1alpha1.UpdateConfiguration{
										MaxUnavailable: ptr.To(worker.DistributePositiveIntOrPercent(0, maxUnavailablePool2, 2, minPool2)),
										MaxSurge:       ptr.To(worker.DistributePositiveIntOrPercent(0, maxSurgePool2, 2, maxPool2)),
									},
								},
							},
							Labels:                       labelsZone1,
							MachineConfiguration:         machineConfiguration,
							ClusterAutoscalerAnnotations: emptyClusterAutoscalerAnnotations,
						},
						{
							Name:       machineClassNamePool2Zone2,
							ClassName:  machineClassWithHashPool2Zone2,
							SecretName: machineClassWithHashPool2Zone2,
							Minimum:    worker.DistributeOverZones(1, minPool2, 2),
							Maximum:    worker.DistributeOverZones(1, maxPool2, 2),
							Priority:   priorityPool2,
							PoolName:   namePool2,
							Strategy: machinev1alpha1.MachineDeploymentStrategy{
								Type: machinev1alpha1.InPlaceUpdateMachineDeploymentStrategyType,
								InPlaceUpdate: &machinev1alpha1.InPlaceUpdateMachineDeployment{
									OrchestrationType: machinev1alpha1.OrchestrationTypeAuto,
									UpdateConfiguration: machinev1alpha1.UpdateConfiguration{
										MaxUnavailable: ptr.To(worker.DistributePositiveIntOrPercent(1, maxUnavailablePool2, 2, minPool2)),
										MaxSurge:       ptr.To(worker.DistributePositiveIntOrPercent(1, maxSurgePool2, 2, maxPool2)),
									},
								},
							},
							Labels:                       labelsZone2,
							MachineConfiguration:         machineConfiguration,
							ClusterAutoscalerAnnotations: emptyClusterAutoscalerAnnotations,
						},
						{
							Name:       machineClassNamePool3Zone1,
							ClassName:  machineClassWithHashPool3Zone1,
							SecretName: machineClassWithHashPool3Zone1,
							Minimum:    worker.DistributeOverZones(0, minPool2, 2),
							Maximum:    worker.DistributeOverZones(0, maxPool2, 2),
							Priority:   priorityPool2,
							PoolName:   namePool3,
							Strategy: machinev1alpha1.MachineDeploymentStrategy{
								Type: machinev1alpha1.InPlaceUpdateMachineDeploymentStrategyType,
								InPlaceUpdate: &machinev1alpha1.InPlaceUpdateMachineDeployment{
									OrchestrationType: machinev1alpha1.OrchestrationTypeManual,
									UpdateConfiguration: machinev1alpha1.UpdateConfiguration{
										MaxUnavailable: ptr.To(worker.DistributePositiveIntOrPercent(0, maxUnavailablePool2, 2, minPool2)),
										MaxSurge:       ptr.To(worker.DistributePositiveIntOrPercent(0, maxSurgePool2, 2, maxPool2)),
									},
								},
							},
							Labels:                       labelsZone1,
							MachineConfiguration:         machineConfiguration,
							ClusterAutoscalerAnnotations: emptyClusterAutoscalerAnnotations,
						},
						{
							Name:       machineClassNamePool3Zone2,
							ClassName:  machineClassWithHashPool3Zone2,
							SecretName: machineClassWithHashPool3Zone2,
							Minimum:    worker.DistributeOverZones(1, minPool2, 2),
							Maximum:    worker.DistributeOverZones(1, maxPool2, 2),
							Priority:   priorityPool2,
							PoolName:   namePool3,
							Strategy: machinev1alpha1.MachineDeploymentStrategy{
								Type: machinev1alpha1.InPlaceUpdateMachineDeploymentStrategyType,
								InPlaceUpdate: &machinev1alpha1.InPlaceUpdateMachineDeployment{
									OrchestrationType: machinev1alpha1.OrchestrationTypeManual,
									UpdateConfiguration: machinev1alpha1.UpdateConfiguration{
										MaxUnavailable: ptr.To(worker.DistributePositiveIntOrPercent(1, maxUnavailablePool2, 2, minPool2)),
										MaxSurge:       ptr.To(worker.DistributePositiveIntOrPercent(1, maxSurgePool2, 2, maxPool2)),
									},
								},
							},
							Labels:                       labelsZone2,
							MachineConfiguration:         machineConfiguration,
							ClusterAutoscalerAnnotations: emptyClusterAutoscalerAnnotations,
						},
					}

					workerPoolHash1, _ = worker.WorkerPoolHash(w.Spec.Pools[0], cluster, nil, nil)
					workerPoolHash2, _ = worker.WorkerPoolHash(w.Spec.Pools[1], cluster, nil, nil)
					workerPoolHash3, _ = worker.WorkerPoolHash(w.Spec.Pools[2], cluster, nil, nil)

				})

				It("should return the expected machine deployments for profile image types", func() {
					workerDelegate, _ := NewWorkerDelegate(c, scheme, chartApplier, w, cluster, nil)

					// Test workerDelegate.DeployMachineClasses()

					chartApplier.
						EXPECT().
						ApplyFromEmbeddedFS(
							ctx,
							charts.InternalChart,
							filepath.Join("internal", "machineclass"),
							namespace,
							"machineclass",
							kubernetes.Values(machineClasses),
						).
						Return(nil)

					err := workerDelegate.DeployMachineClasses(ctx)
					Expect(err).NotTo(HaveOccurred())

					// Test workerDelegate.UpdateMachineDeployments()
					// When using global image names (machineImageID==""), Image field is set;
					// Test WorkerDelegate.UpdateMachineDeployments()
					err = workerDelegate.UpdateMachineImagesStatus(ctx)
					Expect(err).NotTo(HaveOccurred())

					// Test workerDelegate.GenerateMachineDeployments()

					result, err := workerDelegate.GenerateMachineDeployments(ctx)
					Expect(err).NotTo(HaveOccurred())
					Expect(result).To(Equal(machineDeployments))
				})

				It("should return the expected machine deployments for profile image types with id", func() {
					// setup(region, "", machineImageID, archARM)
					workerDelegate, _ := NewWorkerDelegate(c, scheme, chartApplier, workerWithRegion, clusterWithRegion, nil)
					clusterWithRegion.Shoot.Spec.Hibernation = &gardencorev1beta1.Hibernation{Enabled: ptr.To(true)}

					// Test workerDelegate.DeployMachineClasses()

					chartApplier.
						EXPECT().
						ApplyFromEmbeddedFS(
							ctx,
							charts.InternalChart,
							filepath.Join("internal", "machineclass"),
							namespace,
							"machineclass",
							kubernetes.Values(machineClasses),
						).
						Return(nil)

					err := workerDelegate.DeployMachineClasses(ctx)
					Expect(err).NotTo(HaveOccurred())
					// When using global image names (machineImageID==""), Image field is set;
					// Test workerDelegate.GetMachineImages()
					ctx := ctx
					err = workerDelegate.UpdateMachineImagesStatus(ctx)
					Expect(err).NotTo(HaveOccurred())

					// Test workerDelegate.GenerateMachineDeployments()

					result, err := workerDelegate.GenerateMachineDeployments(ctx)
					Expect(err).NotTo(HaveOccurred())
					Expect(result).To(Equal(machineDeployments))
				})

				Context("Server Groups", func() {
					It("should create the expected machine classes with server group configurations", func() {
						var (
							serverGroupName1 = "servergroup1"
							serverGroupName2 = "servergroup2"
							serverGroupName3 = "servergroup3"
							serverGroupID1   = "id1"
							serverGroupID2   = "id2"
							serverGroupID3   = "id3"
						)

						// setup(region, "", machineImageID)

						workerWithServerGroup := w.DeepCopy()
						workerWithServerGroup.Spec.Pools[0].ProviderConfig = &runtime.RawExtension{
							Object: &apiv1alpha1.WorkerConfig{
								TypeMeta: metav1.TypeMeta{
									Kind:       "WorkerConfig",
									APIVersion: apiv1alpha1.SchemeGroupVersion.String(),
								},
								ServerGroup: &apiv1alpha1.ServerGroup{
									Policy: "policy",
								},
							},
						}
						workerWithServerGroup.Spec.Pools[1].ProviderConfig = &runtime.RawExtension{
							Object: &apiv1alpha1.WorkerConfig{
								TypeMeta: metav1.TypeMeta{
									Kind:       "WorkerConfig",
									APIVersion: apiv1alpha1.SchemeGroupVersion.String(),
								},
								ServerGroup: &apiv1alpha1.ServerGroup{
									Policy: "policy",
								},
							},
						}
						workerWithServerGroup.Spec.Pools[2].ProviderConfig = &runtime.RawExtension{
							Object: &apiv1alpha1.WorkerConfig{
								TypeMeta: metav1.TypeMeta{
									Kind:       "WorkerConfig",
									APIVersion: apiv1alpha1.SchemeGroupVersion.String(),
								},
								ServerGroup: &apiv1alpha1.ServerGroup{
									Policy: "policy",
								},
							},
						}
						workerWithServerGroup.Status.ProviderStatus = &runtime.RawExtension{
							Object: &apiv1alpha1.WorkerStatus{
								TypeMeta: metav1.TypeMeta{
									Kind:       "WorkerStatus",
									APIVersion: apiv1alpha1.SchemeGroupVersion.String(),
								},
								ServerGroupDependencies: []apiv1alpha1.ServerGroupDependency{
									{
										PoolName: namePool1,
										Name:     serverGroupName1,
										ID:       serverGroupID1,
									},
									{
										PoolName: namePool2,
										Name:     serverGroupName2,
										ID:       serverGroupID2,
									},
									{
										PoolName: namePool3,
										Name:     serverGroupName3,
										ID:       serverGroupID3,
									},
								},
							},
						}

						workerDelegate, _ := NewWorkerDelegate(c, scheme, chartApplier, workerWithServerGroup, cluster, nil)

						// Test workerDelegate.DeployMachineClasses()
						workerPoolHash1, _ := worker.WorkerPoolHash(w.Spec.Pools[0], cluster, []string{serverGroupID1}, nil)
						workerPoolHash2, _ := worker.WorkerPoolHash(w.Spec.Pools[1], cluster, nil, nil)
						workerPoolHash3, _ := worker.WorkerPoolHash(w.Spec.Pools[2], cluster, nil, nil)
						machineClassPool1Zone1 := useDefaultMachineClassWith(defaultMachineClass, map[string]interface{}{
							"availabilityZone": zone1,
							"serverGroupID":    serverGroupID1,
						})
						machineClassPool1Zone2 := useDefaultMachineClassWith(defaultMachineClass, map[string]interface{}{
							"availabilityZone": zone2,
							"serverGroupID":    serverGroupID1,
						})
						machineClassPool2Zone1 := useDefaultMachineClassWith(defaultMachineClass, map[string]interface{}{
							"availabilityZone": zone1,
							"serverGroupID":    serverGroupID2,
						})
						machineClassPool2Zone2 := useDefaultMachineClassWith(defaultMachineClass, map[string]interface{}{
							"availabilityZone": zone2,
							"serverGroupID":    serverGroupID2,
						})
						machineClassPool3Zone1 := useDefaultMachineClassWith(defaultMachineClass, map[string]interface{}{
							"availabilityZone": zone1,
							"serverGroupID":    serverGroupID3,
						})
						machineClassPool3Zone2 := useDefaultMachineClassWith(defaultMachineClass, map[string]interface{}{
							"availabilityZone": zone2,
							"serverGroupID":    serverGroupID3,
						})
						machineClassNamePool1Zone1 := fmt.Sprintf("%s-%s-z1", technicalID, namePool1)
						machineClassNamePool1Zone2 := fmt.Sprintf("%s-%s-z2", technicalID, namePool1)
						machineClassNamePool2Zone1 := fmt.Sprintf("%s-%s-z1", technicalID, namePool2)
						machineClassNamePool2Zone2 := fmt.Sprintf("%s-%s-z2", technicalID, namePool2)
						machineClassNamePool3Zone1 := fmt.Sprintf("%s-%s-z1", technicalID, namePool3)
						machineClassNamePool3Zone2 := fmt.Sprintf("%s-%s-z2", technicalID, namePool3)
						machineClassWithHashPool1Zone1 := fmt.Sprintf("%s-%s", machineClassNamePool1Zone1, workerPoolHash1)
						machineClassWithHashPool1Zone2 := fmt.Sprintf("%s-%s", machineClassNamePool1Zone2, workerPoolHash1)
						machineClassWithHashPool2Zone1 := fmt.Sprintf("%s-%s", machineClassNamePool2Zone1, workerPoolHash2)
						machineClassWithHashPool2Zone2 := fmt.Sprintf("%s-%s", machineClassNamePool2Zone2, workerPoolHash2)
						machineClassWithHashPool3Zone1 := fmt.Sprintf("%s-%s", machineClassNamePool3Zone1, workerPoolHash3)
						machineClassWithHashPool3Zone2 := fmt.Sprintf("%s-%s", machineClassNamePool3Zone2, workerPoolHash3)
						machineClassPool1Zone1 = addKeyValueToMap(machineClassPool1Zone1, "machineType", machineType)
						machineClassPool1Zone2 = addKeyValueToMap(machineClassPool1Zone2, "machineType", machineType)
						machineClassPool2Zone1 = addKeyValueToMap(machineClassPool2Zone1, "machineType", machineType)
						machineClassPool2Zone2 = addKeyValueToMap(machineClassPool2Zone2, "machineType", machineType)
						machineClassPool3Zone1 = addKeyValueToMap(machineClassPool3Zone1, "machineType", machineTypeArm)
						machineClassPool3Zone2 = addKeyValueToMap(machineClassPool3Zone2, "machineType", machineTypeArm)
						addNameAndSecretToMachineClass(machineClassPool1Zone1, machineClassWithHashPool1Zone1, w.Spec.SecretRef)
						addNameAndSecretToMachineClass(machineClassPool1Zone2, machineClassWithHashPool1Zone2, w.Spec.SecretRef)
						addNameAndSecretToMachineClass(machineClassPool2Zone1, machineClassWithHashPool2Zone1, w.Spec.SecretRef)
						addNameAndSecretToMachineClass(machineClassPool2Zone2, machineClassWithHashPool2Zone2, w.Spec.SecretRef)
						addNameAndSecretToMachineClass(machineClassPool3Zone1, machineClassWithHashPool3Zone1, w.Spec.SecretRef)
						addNameAndSecretToMachineClass(machineClassPool3Zone2, machineClassWithHashPool3Zone2, w.Spec.SecretRef)
						addNodeTemplateToMachineClass(machineClassPool1Zone1, nodeTemplatePool1Zone1)
						addNodeTemplateToMachineClass(machineClassPool1Zone2, nodeTemplatePool1Zone2)
						addNodeTemplateToMachineClass(machineClassPool2Zone1, nodeTemplatePool2Zone1)
						addNodeTemplateToMachineClass(machineClassPool2Zone2, nodeTemplatePool2Zone2)
						addNodeTemplateToMachineClass(machineClassPool3Zone1, nodeTemplatePool3Zone1)
						addNodeTemplateToMachineClass(machineClassPool3Zone2, nodeTemplatePool3Zone2)
						machineClasses := map[string]interface{}{"machineClasses": []map[string]interface{}{
							machineClassPool1Zone1,
							machineClassPool1Zone2,
							machineClassPool2Zone1,
							machineClassPool2Zone2,
							machineClassPool3Zone1,
							machineClassPool3Zone2,
						}}

						chartApplier.
							EXPECT().
							ApplyFromEmbeddedFS(
								ctx,
								charts.InternalChart,
								filepath.Join("internal", "machineclass"),
								namespace,
								"machineclass",
								kubernetes.Values(machineClasses),
							).
							Return(nil)

						err := workerDelegate.DeployMachineClasses(ctx)
						if err != nil {
							fmt.Printf("Error deploying machine classes: %v\n", err)
						}
						Expect(err).NotTo(HaveOccurred())
					})

					It("should fail if the server group dependencies do not exist", func() {
						// (region, machineImage, "")
						// TODO: check if we need to skip this test when image names are used instead
						if !usesGlobalImageNames {
							Skip("skipping test if image IDs are used")
						}

						workerWithServerGroup := w.DeepCopy()
						workerWithServerGroup.Spec.Pools[0].ProviderConfig = &runtime.RawExtension{
							Object: &apiv1alpha1.WorkerConfig{
								TypeMeta: metav1.TypeMeta{
									Kind:       "WorkerConfig",
									APIVersion: apiv1alpha1.SchemeGroupVersion.String(),
								},
								ServerGroup: &apiv1alpha1.ServerGroup{
									Policy: "policy",
								},
							},
						}

						workerDelegate, _ := NewWorkerDelegate(c, scheme, chartApplier, workerWithServerGroup, cluster, nil)
						err := workerDelegate.DeployMachineClasses(ctx)
						Expect(err).To(HaveOccurred())
						Expect(err.Error()).To(Equal(`server group is required for pool "pool-1", but no server group dependency found`))
					})
				})

				Context("Machine Labels", func() {
					It("should consider rolling machine labels for the worker pool hash", func() {
						// setup(region, machineImage, "")

						applyLabelsAndPolicy := func(labels []apiv1alpha1.MachineLabel, policy *string) string {
							w.Spec.Pools[0].Labels = utils.MergeStringMaps(w.Spec.Pools[0].Labels, map[string]string{"k1": "v1"})
							workerConfig := &apiv1alpha1.WorkerConfig{
								TypeMeta: metav1.TypeMeta{
									Kind:       "WorkerConfig",
									APIVersion: apiv1alpha1.SchemeGroupVersion.String(),
								},
								MachineLabels: labels,
							}
							if policy != nil {
								workerConfig.ServerGroup = &apiv1alpha1.ServerGroup{Policy: *policy}
								w.Status.ProviderStatus = &runtime.RawExtension{
									Object: &apiv1alpha1.WorkerStatus{
										TypeMeta: metav1.TypeMeta{
											Kind:       "WorkerStatus",
											APIVersion: apiv1alpha1.SchemeGroupVersion.String(),
										},
										ServerGroupDependencies: []apiv1alpha1.ServerGroupDependency{
											{
												PoolName: namePool1,
												Name:     "servergroup1",
												ID:       *policy,
											},
										},
									},
								}
							}
							w.Spec.Pools[0].ProviderConfig = &runtime.RawExtension{
								Raw: encode(workerConfig),
							}
							workerDelegate, _ := NewWorkerDelegate(c, scheme, chartApplier, w, cluster, nil)

							result, err := workerDelegate.GenerateMachineDeployments(ctx)
							Expect(err).NotTo(HaveOccurred())
							Expect(result[0].Labels).To(HaveKeyWithValue("k1", "v1"))
							return result[0].ClassName
						}

						className0 := applyLabelsAndPolicy(nil, nil)
						className1 := applyLabelsAndPolicy([]apiv1alpha1.MachineLabel{
							{Name: "foo", Value: "bar"},
						}, nil)
						className1b := applyLabelsAndPolicy([]apiv1alpha1.MachineLabel{
							{Name: "foo", Value: "bar2"},
						}, nil)
						className2 := applyLabelsAndPolicy([]apiv1alpha1.MachineLabel{
							{Name: "foo", Value: "bar"},
							{Name: "vmspec/a", Value: "blabla", TriggerRollingOnUpdate: true},
							{Name: "vmspec/c", Value: "rabarber1", TriggerRollingOnUpdate: true},
						}, nil)
						className2b := applyLabelsAndPolicy([]apiv1alpha1.MachineLabel{
							{Name: "vmspec/c", Value: "rabarber1", TriggerRollingOnUpdate: true},
							{Name: "vmspec/b", Value: "abc"},
							{Name: "vmspec/a", Value: "blabla", TriggerRollingOnUpdate: true},
						}, nil)
						className3 := applyLabelsAndPolicy([]apiv1alpha1.MachineLabel{
							{Name: "foo", Value: "bar"},
							{Name: "vmspec/a", Value: "blabla", TriggerRollingOnUpdate: true},
							{Name: "vmspec/c", Value: "rabarber2", TriggerRollingOnUpdate: true},
						}, nil)
						className4 := applyLabelsAndPolicy([]apiv1alpha1.MachineLabel{
							{Name: "foo", Value: "bar"},
							{Name: "vmspec/a", Value: "blabla", TriggerRollingOnUpdate: true},
							{Name: "vmspec/c", Value: "rabarber2", TriggerRollingOnUpdate: false},
						}, nil)

						Expect(className0).To(Equal(className1))
						Expect(className1).To(Equal(className1b))
						Expect(className0).NotTo(Equal(className2))
						Expect(className2).To(Equal(className2b))
						Expect(className0).NotTo(Equal(className3))
						Expect(className2).NotTo(Equal(className3))
						Expect(className3).NotTo(Equal(className4))

						By("with server group policy")
						policy1 := ptr.To("soft-anti-affinity")
						policy2 := ptr.To("foo")
						classNamePolicy01 := applyLabelsAndPolicy(nil, policy1)
						classNamePolicy02 := applyLabelsAndPolicy(nil, policy2)
						classNamePolicy11 := applyLabelsAndPolicy([]apiv1alpha1.MachineLabel{
							{Name: "foo", Value: "bar"},
						}, policy1)
						classNamePolicy21 := applyLabelsAndPolicy([]apiv1alpha1.MachineLabel{
							{Name: "foo", Value: "bar"},
							{Name: "vmspec/a", Value: "blabla", TriggerRollingOnUpdate: true},
							{Name: "vmspec/c", Value: "rabarber1", TriggerRollingOnUpdate: true},
						}, policy1)
						classNamePolicy22 := applyLabelsAndPolicy([]apiv1alpha1.MachineLabel{
							{Name: "foo", Value: "bar"},
							{Name: "vmspec/a", Value: "blabla", TriggerRollingOnUpdate: true},
							{Name: "vmspec/c", Value: "rabarber1", TriggerRollingOnUpdate: true},
						}, policy2)
						classNamePolicy22b := applyLabelsAndPolicy([]apiv1alpha1.MachineLabel{
							{Name: "vmspec/a", Value: "blabla", TriggerRollingOnUpdate: true},
							{Name: "vmspec/c", Value: "rabarber1", TriggerRollingOnUpdate: true},
						}, policy2)

						Expect(className0).NotTo(Equal(classNamePolicy01))
						Expect(className0).NotTo(Equal(classNamePolicy02))
						Expect(classNamePolicy01).NotTo(Equal(classNamePolicy02))
						Expect(classNamePolicy01).To(Equal(classNamePolicy11))
						Expect(classNamePolicy11).NotTo(Equal(classNamePolicy21))
						Expect(classNamePolicy21).NotTo(Equal(classNamePolicy22))
						Expect(classNamePolicy22).To(Equal(classNamePolicy22b))
					})

					It("should not render reserved server tag keys from pool labels or machine labels", func() {
						foreignClusterTag := "kubernetes.io-cluster-shoot--other--victim"

						w.Spec.Pools[0].Labels = utils.MergeStringMaps(w.Spec.Pools[0].Labels, map[string]string{
							"k1":                                "v1",
							"kubernetes.io/cluster-shoot--a--b": "pool-label",
							"kubernetes.io/role-master":         "pool-label",
							"node-role.kubernetes.io/worker":    "allowed",
						})
						w.Spec.Pools[0].ProviderConfig = &runtime.RawExtension{
							Raw: encode(&apiv1alpha1.WorkerConfig{
								TypeMeta: metav1.TypeMeta{
									Kind:       "WorkerConfig",
									APIVersion: apiv1alpha1.SchemeGroupVersion.String(),
								},
								MachineLabels: []apiv1alpha1.MachineLabel{
									{Name: "foo", Value: "bar"},
									{Name: foreignClusterTag, Value: "tenant-controlled", TriggerRollingOnUpdate: true},
									{Name: "x-" + foreignClusterTag, Value: "tenant-controlled"},
									{Name: "kubernetes.io-role-node", Value: "tenant-controlled"},
								},
							}),
						}

						var capturedMachineClasses []map[string]interface{}
						chartApplier.
							EXPECT().
							ApplyFromEmbeddedFS(
								ctx,
								charts.InternalChart,
								filepath.Join("internal", "machineclass"),
								namespace,
								"machineclass",
								gomock.AssignableToTypeOf(kubernetes.Values(nil)),
							).
							DoAndReturn(func(_ context.Context, _ embed.FS, _, _, _ string, opts ...kubernetes.ApplyOption) error {
								applyOpts := &kubernetes.ApplyOptions{}
								for _, o := range opts {
									o.MutateApplyOptions(applyOpts)
								}
								if values, ok := applyOpts.Values.(map[string]interface{}); ok {
									if classes, ok := values["machineClasses"].([]map[string]interface{}); ok {
										capturedMachineClasses = classes
									}
								}
								return nil
							})

						workerDelegate, _ := NewWorkerDelegate(c, scheme, chartApplier, w, cluster, nil)
						Expect(workerDelegate.DeployMachineClasses(ctx)).To(Succeed())

						Expect(capturedMachineClasses).NotTo(BeEmpty())
						checkedClasses := 0
						for _, class := range capturedMachineClasses {
							if class["name"] == nil || !strings.Contains(class["name"].(string), namePool1) {
								continue
							}
							checkedClasses++
							tags, ok := class["tags"].(map[string]string)
							Expect(ok).To(BeTrue())

							var clusterKeys, roleKeys []string
							for key := range tags {
								if strings.Contains(key, "kubernetes.io-cluster-") {
									clusterKeys = append(clusterKeys, key)
								}
								if strings.Contains(key, "kubernetes.io-role-") {
									roleKeys = append(roleKeys, key)
								}
							}
							Expect(clusterKeys).To(ConsistOf(fmt.Sprintf("kubernetes.io-cluster-%s", technicalID)))
							Expect(roleKeys).To(ConsistOf("kubernetes.io-role-node"))
							Expect(tags).To(HaveKeyWithValue(fmt.Sprintf("kubernetes.io-cluster-%s", technicalID), "1"))
							Expect(tags).To(HaveKeyWithValue("kubernetes.io-role-node", "1"))
							Expect(tags).To(HaveKeyWithValue("k1", "v1"))
							Expect(tags).To(HaveKeyWithValue("foo", "bar"))
							Expect(tags).To(HaveKeyWithValue("node-role.kubernetes.io-worker", "allowed"))
						}
						Expect(checkedClasses).To(BeNumerically(">", 0))
					})
				})
			})

			Context("Additional Security Groups", func() {
				It("should include additional security groups in the machine class and handle rolling updates", func() {
					applySGs := func(sgs []string) string {
						workerConfig := &apiv1alpha1.WorkerConfig{
							TypeMeta: metav1.TypeMeta{
								Kind:       "WorkerConfig",
								APIVersion: apiv1alpha1.SchemeGroupVersion.String(),
							},
							AdditionalSecurityGroups: sgs,
						}
						w.Spec.Pools[0].ProviderConfig = &runtime.RawExtension{
							Raw: encode(workerConfig),
						}
						workerDelegate, _ := NewWorkerDelegate(c, scheme, chartApplier, w, cluster, nil)
						result, err := workerDelegate.GenerateMachineDeployments(ctx)
						Expect(err).NotTo(HaveOccurred())
						return result[0].ClassName
					}

					classNameNone := applySGs(nil)
					classNameWithSGs := applySGs([]string{"sg-a", "sg-b"})
					classNameReordered := applySGs([]string{"sg-b", "sg-a"})
					classNameDifferent := applySGs([]string{"sg-a", "sg-c"})

					// adding security groups must trigger a roll
					Expect(classNameNone).NotTo(Equal(classNameWithSGs))
					// reordering must not trigger a roll
					Expect(classNameWithSGs).To(Equal(classNameReordered))
					// different names must trigger a roll
					Expect(classNameWithSGs).NotTo(Equal(classNameDifferent))
				})
			})

			It("should fail because the version is invalid", func() {
				w.Spec.Pools[2].KubernetesVersion = ptr.To("invalid")
				workerDelegate, _ = NewWorkerDelegate(c, scheme, chartApplier, w, cluster, nil)

				result, err := workerDelegate.GenerateMachineDeployments(ctx)
				Expect(err).To(HaveOccurred())
				Expect(result).To(BeNil())
			})

			It("should fail because the infrastructure status cannot be decoded", func() {
				w.Spec.InfrastructureProviderStatus = &runtime.RawExtension{}

				workerDelegate, _ = NewWorkerDelegate(c, scheme, chartApplier, w, cluster, nil)

				result, err := workerDelegate.GenerateMachineDeployments(ctx)
				Expect(err).To(HaveOccurred())
				Expect(result).To(BeNil())
			})

			It("should fail because the security group cannot be found", func() {
				w.Spec.InfrastructureProviderStatus = &runtime.RawExtension{
					Raw: encode(&api.InfrastructureStatus{}),
				}

				workerDelegate, _ = NewWorkerDelegate(c, scheme, chartApplier, w, cluster, nil)

				result, err := workerDelegate.GenerateMachineDeployments(ctx)
				Expect(err).To(HaveOccurred())
				Expect(result).To(BeNil())
			})

			It("should fail because the machine image for this cloud profile cannot be found", func() {
				clusterWithoutImages.CloudProfile.Name = "another-cloud-profile"

				workerDelegate, _ = NewWorkerDelegate(c, scheme, chartApplier, w, clusterWithoutImages, nil)

				result, err := workerDelegate.GenerateMachineDeployments(ctx)
				Expect(err).To(HaveOccurred())
				Expect(result).To(BeNil())
			})

			It("should set expected machineControllerManager settings on machine deployment", func() {
				testDrainTimeout := metav1.Duration{Duration: 10 * time.Minute}
				testHealthTimeout := metav1.Duration{Duration: 20 * time.Minute}
				testCreationTimeout := metav1.Duration{Duration: 30 * time.Minute}
				testMaxEvictRetries := int32(30)
				testNodeConditions := []string{"ReadonlyFilesystem", "KernelDeadlock", "DiskPressure"}
				w.Spec.Pools[0].MachineControllerManagerSettings = &gardencorev1beta1.MachineControllerManagerSettings{
					MachineDrainTimeout:    &testDrainTimeout,
					MachineCreationTimeout: &testCreationTimeout,
					MachineHealthTimeout:   &testHealthTimeout,
					MaxEvictRetries:        &testMaxEvictRetries,
					NodeConditions:         testNodeConditions,
				}

				workerDelegate, _ = NewWorkerDelegate(c, scheme, chartApplier, w, cluster, nil)

				result, err := workerDelegate.GenerateMachineDeployments(ctx)
				resultSettings := result[0].MachineConfiguration
				resultNodeConditions := strings.Join(testNodeConditions, ",")

				Expect(err).NotTo(HaveOccurred())
				Expect(resultSettings.MachineDrainTimeout).To(Equal(&testDrainTimeout))
				Expect(resultSettings.MachineCreationTimeout).To(Equal(&testCreationTimeout))
				Expect(resultSettings.MachineHealthTimeout).To(Equal(&testHealthTimeout))
				Expect(resultSettings.MaxEvictRetries).To(Equal(&testMaxEvictRetries))
				Expect(resultSettings.NodeConditions).To(Equal(&resultNodeConditions))
			})

			It("should set expected cluster-autoscaler annotations on the machine deployment", func() {
				w.Spec.Pools[0].ClusterAutoscaler = &extensionsv1alpha1.ClusterAutoscalerOptions{
					MaxNodeProvisionTime:             ptr.To(metav1.Duration{Duration: time.Minute}),
					ScaleDownGpuUtilizationThreshold: ptr.To("0.4"),
					ScaleDownUnneededTime:            ptr.To(metav1.Duration{Duration: 2 * time.Minute}),
					ScaleDownUnreadyTime:             ptr.To(metav1.Duration{Duration: 3 * time.Minute}),
					ScaleDownUtilizationThreshold:    ptr.To("0.5"),
				}
				w.Spec.Pools[1].ClusterAutoscaler = nil
				workerDelegate, _ = NewWorkerDelegate(c, scheme, chartApplier, w, cluster, nil)

				result, err := workerDelegate.GenerateMachineDeployments(ctx)
				Expect(err).NotTo(HaveOccurred())
				Expect(result).NotTo(BeNil())

				Expect(result[0].ClusterAutoscalerAnnotations).NotTo(BeNil())
				Expect(result[1].ClusterAutoscalerAnnotations).NotTo(BeNil())
				for k, v := range result[2].ClusterAutoscalerAnnotations {
					Expect(v).To(BeEmpty(), "entry for key %v is not empty", k)
				}
				for k, v := range result[3].ClusterAutoscalerAnnotations {
					Expect(v).To(BeEmpty(), "entry for key %v is not empty", k)
				}

				Expect(result[0].ClusterAutoscalerAnnotations[extensionsv1alpha1.MaxNodeProvisionTimeAnnotation]).To(Equal("1m0s"))
				Expect(result[0].ClusterAutoscalerAnnotations[extensionsv1alpha1.ScaleDownGpuUtilizationThresholdAnnotation]).To(Equal("0.4"))
				Expect(result[0].ClusterAutoscalerAnnotations[extensionsv1alpha1.ScaleDownUnneededTimeAnnotation]).To(Equal("2m0s"))
				Expect(result[0].ClusterAutoscalerAnnotations[extensionsv1alpha1.ScaleDownUnreadyTimeAnnotation]).To(Equal("3m0s"))
				Expect(result[0].ClusterAutoscalerAnnotations[extensionsv1alpha1.ScaleDownUtilizationThresholdAnnotation]).To(Equal("0.5"))

				Expect(result[1].ClusterAutoscalerAnnotations[extensionsv1alpha1.MaxNodeProvisionTimeAnnotation]).To(Equal("1m0s"))
				Expect(result[1].ClusterAutoscalerAnnotations[extensionsv1alpha1.ScaleDownGpuUtilizationThresholdAnnotation]).To(Equal("0.4"))
				Expect(result[1].ClusterAutoscalerAnnotations[extensionsv1alpha1.ScaleDownUnneededTimeAnnotation]).To(Equal("2m0s"))
				Expect(result[1].ClusterAutoscalerAnnotations[extensionsv1alpha1.ScaleDownUnreadyTimeAnnotation]).To(Equal("3m0s"))
				Expect(result[1].ClusterAutoscalerAnnotations[extensionsv1alpha1.ScaleDownUtilizationThresholdAnnotation]).To(Equal("0.5"))
			})

			It("should distribute autoPreserveFailedMachineMax across zones", func() {
				w.Spec.Pools[0].MachineControllerManagerSettings = &gardencorev1beta1.MachineControllerManagerSettings{
					AutoPreserveFailedMachineMax: new(int32(4)),
				}
				workerDelegate, _ = NewWorkerDelegate(c, scheme, chartApplier, w, cluster, nil)

				result, err := workerDelegate.GenerateMachineDeployments(ctx)
				Expect(err).NotTo(HaveOccurred())
				Expect(result).NotTo(BeNil())
				Expect(result[0].AutoPreserveFailedMachineMax).To(Equal(int32(2)))
				Expect(result[1].AutoPreserveFailedMachineMax).To(Equal(int32(2)))
			})

			It("should set autoPreserveFailedMachineMax to 0 per zone when machineControllerManagerSettings is nil", func() {
				w.Spec.Pools[0].MachineControllerManagerSettings = nil
				workerDelegate, _ = NewWorkerDelegate(c, scheme, chartApplier, w, cluster, nil)

				result, err := workerDelegate.GenerateMachineDeployments(ctx)
				Expect(err).NotTo(HaveOccurred())
				Expect(result).NotTo(BeNil())
				Expect(result[0].AutoPreserveFailedMachineMax).To(Equal(int32(0)))
				Expect(result[1].AutoPreserveFailedMachineMax).To(Equal(int32(0)))
			})

			It("should set autoPreserveFailedMachineMax to 0 per zone when autoPreserveFailedMachineMax is nil", func() {
				w.Spec.Pools[0].MachineControllerManagerSettings = &gardencorev1beta1.MachineControllerManagerSettings{
					AutoPreserveFailedMachineMax: nil,
				}
				workerDelegate, _ = NewWorkerDelegate(c, scheme, chartApplier, w, cluster, nil)

				result, err := workerDelegate.GenerateMachineDeployments(ctx)
				Expect(err).NotTo(HaveOccurred())
				Expect(result).NotTo(BeNil())
				Expect(result[0].AutoPreserveFailedMachineMax).To(Equal(int32(0)))
				Expect(result[1].AutoPreserveFailedMachineMax).To(Equal(int32(0)))
			})

			It("should use storage type and size from cloud profile machine type as default when no pool volume is specified", func() {
				premiumStorageSize := resource.MustParse("64Gi")
				clusterWithPremiumMachineType := &extensionscontroller.Cluster{
					CloudProfile: cluster.CloudProfile.DeepCopy(),
					Shoot:        cluster.Shoot,
					Seed:         cluster.Seed,
				}
				clusterWithPremiumMachineType.CloudProfile.Spec.MachineTypes = []gardencorev1beta1.MachineType{
					{
						Name:         machineType,
						Capabilities: capabilitiesAmd,
						Storage: &gardencorev1beta1.MachineTypeStorage{
							Class:       "standard",
							StorageSize: &premiumStorageSize,
							Type:        "premium",
						},
					},
					{
						Name:         machineTypeArm,
						Architecture: ptr.To(archARM),
						Capabilities: capabilitiesArm,
					},
				}

				workerDelegate, _ = NewWorkerDelegate(c, scheme, chartApplier, w, clusterWithPremiumMachineType, nil)

				var capturedMachineClasses []map[string]interface{}
				chartApplier.
					EXPECT().
					ApplyFromEmbeddedFS(
						ctx,
						charts.InternalChart,
						filepath.Join("internal", "machineclass"),
						namespace,
						"machineclass",
						gomock.AssignableToTypeOf(kubernetes.Values(nil)),
					).
					DoAndReturn(func(_ context.Context, _ embed.FS, _, _, _ string, opts ...kubernetes.ApplyOption) error {
						applyOpts := &kubernetes.ApplyOptions{}
						for _, o := range opts {
							o.MutateApplyOptions(applyOpts)
						}
						if values, ok := applyOpts.Values.(map[string]interface{}); ok {
							if classes, ok := values["machineClasses"].([]map[string]interface{}); ok {
								capturedMachineClasses = classes
							}
						}
						return nil
					})

				err := workerDelegate.DeployMachineClasses(ctx)
				Expect(err).NotTo(HaveOccurred())

				Expect(capturedMachineClasses).NotTo(BeEmpty())
				for _, class := range capturedMachineClasses {
					if class["machineType"] == machineType {
						Expect(class).To(HaveKeyWithValue("rootDiskType", "premium"), "expected rootDiskType to be set from cloud profile storage type")
						Expect(class).To(HaveKeyWithValue("rootDiskSize", 64), "expected rootDiskSize to be set from cloud profile storage size")
					}
				}
			})

			DescribeTable("rootDiskAvailabilityZone from cloud profile config", func(rootDiskType *string, rootDiskAZ *string, expectedAZ *string) {
				var providerConfig map[string]interface{}
				Expect(json.Unmarshal(cluster.CloudProfile.Spec.ProviderConfig.Raw, &providerConfig)).To(Succeed())
				if rootDiskAZ != nil {
					providerConfig["rootDiskAvailabilityZone"] = *rootDiskAZ
				}
				providerConfigJSON, err := json.Marshal(providerConfig)
				Expect(err).NotTo(HaveOccurred())

				clusterWithAZ := &extensionscontroller.Cluster{
					CloudProfile: cluster.CloudProfile.DeepCopy(),
					Shoot:        cluster.Shoot,
					Seed:         cluster.Seed,
				}
				clusterWithAZ.CloudProfile.Spec.ProviderConfig = &runtime.RawExtension{Raw: providerConfigJSON}

				w.Spec.Pools[0].Volume = &extensionsv1alpha1.Volume{Size: "20Gi", Type: rootDiskType}
				workerDelegate, _ = NewWorkerDelegate(c, scheme, chartApplier, w, clusterWithAZ, nil)

				var capturedMachineClasses []map[string]interface{}
				chartApplier.
					EXPECT().
					ApplyFromEmbeddedFS(
						ctx,
						charts.InternalChart,
						filepath.Join("internal", "machineclass"),
						namespace,
						"machineclass",
						gomock.AssignableToTypeOf(kubernetes.Values(nil)),
					).
					DoAndReturn(func(_ context.Context, _ embed.FS, _, _, _ string, opts ...kubernetes.ApplyOption) error {
						applyOpts := &kubernetes.ApplyOptions{}
						for _, o := range opts {
							o.MutateApplyOptions(applyOpts)
						}
						if values, ok := applyOpts.Values.(map[string]interface{}); ok {
							if classes, ok := values["machineClasses"].([]map[string]interface{}); ok {
								capturedMachineClasses = classes
							}
						}
						return nil
					})

				Expect(workerDelegate.DeployMachineClasses(ctx)).To(Succeed())

				Expect(capturedMachineClasses).NotTo(BeEmpty())
				for _, class := range capturedMachineClasses {
					if !strings.Contains(class["name"].(string), "-"+w.Spec.Pools[0].Name+"-") {
						continue
					}
					if expectedAZ == nil {
						Expect(class).NotTo(HaveKey("rootDiskAvailabilityZone"))
					} else {
						Expect(class).To(HaveKeyWithValue("rootDiskAvailabilityZone", *expectedAZ))
					}
				}
			},
				Entry("sets the zone if a root disk type is used", ptr.To("premium"), ptr.To("nova"), ptr.To("nova")),
				Entry("sets an empty zone to let Cinder choose its default zone", ptr.To("premium"), ptr.To(""), ptr.To("")),
				Entry("does not set the zone if not configured", ptr.To("premium"), nil, nil),
				Entry("does not set the zone if no root disk type is used", nil, ptr.To("nova"), nil),
			)
		},
			Entry("with capabilities and using imageIDs", true, false),
			Entry("with capabilities and using ImageNames", true, true),
			Entry("without capabilities and using imageIDs", false, false),
			Entry("without capabilities and using ImageNames", false, true),
		)

		DescribeTable("EnsureUniformMachineImages", func(capabilityDefinitions []gardencorev1beta1.CapabilityDefinition, expectedImages []api.MachineImage) {
			machineImages := []api.MachineImage{
				// images with capability sets
				{
					Name:    "some-image",
					Version: "1.2.1",
					ID:      "id-for-arm64",
					Capabilities: gardencorev1beta1.Capabilities{
						v1beta1constants.ArchitectureName: []string{"arm64"},
					},
				},
				{
					Name:    "some-image",
					Version: "1.2.2",
					ID:      "id-for-amd64",
					Capabilities: gardencorev1beta1.Capabilities{
						v1beta1constants.ArchitectureName: []string{"amd64"},
					},
				},
				// legacy image entry without capability sets
				{
					Name:         "some-image",
					Version:      "1.2.3",
					ID:           "id-for-amd64",
					Architecture: ptr.To("amd64"),
				},
				{
					Name:         "some-image",
					Version:      "1.2.2",
					ID:           "id-for-amd64",
					Architecture: ptr.To("amd64"),
				},
				{
					Name:         "some-image",
					Version:      "1.2.1",
					ID:           "id-for-amd64",
					Architecture: ptr.To("amd64"),
				},
			}
			actualImages := EnsureUniformMachineImages(machineImages, capabilityDefinitions)
			Expect(actualImages).To(ContainElements(expectedImages))

		},
			Entry("should return images with Architecture", nil, []api.MachineImage{
				// images with capability sets
				{
					Name:         "some-image",
					Version:      "1.2.1",
					ID:           "id-for-arm64",
					Architecture: ptr.To("arm64"),
				},
				{
					Name:         "some-image",
					Version:      "1.2.2",
					ID:           "id-for-amd64",
					Architecture: ptr.To("amd64"),
				},
				// legacy image entry without capability sets
				{
					Name:         "some-image",
					Version:      "1.2.3",
					ID:           "id-for-amd64",
					Architecture: ptr.To("amd64"),
				},
				{
					Name:         "some-image",
					Version:      "1.2.1",
					ID:           "id-for-amd64",
					Architecture: ptr.To("amd64"),
				},
			}),
			Entry("should return images with Capabilities", []gardencorev1beta1.CapabilityDefinition{{
				Name:   v1beta1constants.ArchitectureName,
				Values: []string{"amd64", "arm64"},
			}}, []api.MachineImage{
				// images with capability sets
				{
					Name:    "some-image",
					Version: "1.2.1",
					ID:      "id-for-arm64",
					Capabilities: gardencorev1beta1.Capabilities{
						v1beta1constants.ArchitectureName: []string{"arm64"},
					},
				},
				{
					Name:    "some-image",
					Version: "1.2.2",
					ID:      "id-for-amd64",
					Capabilities: gardencorev1beta1.Capabilities{
						v1beta1constants.ArchitectureName: []string{"amd64"},
					},
				},
				// legacy image entry without capability sets
				{
					Name:    "some-image",
					Version: "1.2.3",
					ID:      "id-for-amd64",
					Capabilities: gardencorev1beta1.Capabilities{
						v1beta1constants.ArchitectureName: []string{"amd64"},
					}},
				{
					Name:    "some-image",
					Version: "1.2.1",
					ID:      "id-for-amd64",
					Capabilities: gardencorev1beta1.Capabilities{
						v1beta1constants.ArchitectureName: []string{"amd64"},
					},
				},
			}),
		)
	})
})

func encode(obj runtime.Object) []byte {
	data, _ := json.Marshal(obj)
	return data
}

// nolint:unparam
func addKeyValueToMap(def map[string]interface{}, key string, value interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(def)+1)

	for k, v := range def {
		out[k] = v
	}

	out[key] = value
	return out
}

func useDefaultMachineClassWith(def map[string]interface{}, add map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(add))

	for k, v := range def {
		out[k] = v
	}

	for k, v := range add {
		out[k] = v
	}

	return out
}

func addNodeTemplateToMachineClass(class map[string]interface{}, nodeTemplate machinev1alpha1.NodeTemplate) {
	class["nodeTemplate"] = nodeTemplate
}

func addNameAndSecretToMachineClass(class map[string]interface{}, name string, credentialsSecretRef corev1.SecretReference) {
	class["name"] = name
	class["labels"] = map[string]string{
		v1beta1constants.GardenerPurpose: v1beta1constants.GardenPurposeMachineClass,
	}
	class["credentialsSecretRef"] = map[string]interface{}{
		"name":      credentialsSecretRef.Name,
		"namespace": credentialsSecretRef.Namespace,
	}
}
