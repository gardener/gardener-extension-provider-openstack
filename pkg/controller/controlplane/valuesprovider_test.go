// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package controlplane

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	extensionscontroller "github.com/gardener/gardener/extensions/pkg/controller"
	"github.com/gardener/gardener/extensions/pkg/controller/controlplane/genericactuator"
	gardencorev1beta1 "github.com/gardener/gardener/pkg/apis/core/v1beta1"
	v1beta1constants "github.com/gardener/gardener/pkg/apis/core/v1beta1/constants"
	extensionsv1alpha1 "github.com/gardener/gardener/pkg/apis/extensions/v1alpha1"
	"github.com/gardener/gardener/pkg/utils"
	secretsmanager "github.com/gardener/gardener/pkg/utils/secrets/manager"
	fakesecretsmanager "github.com/gardener/gardener/pkg/utils/secrets/manager/fake"
	"github.com/gardener/gardener/pkg/utils/test"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	vpaautoscalingv1 "k8s.io/autoscaler/vertical-pod-autoscaler/pkg/apis/autoscaling.k8s.io/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	fakeclient "sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/gardener/gardener-extension-provider-openstack/pkg/apis/config"
	api "github.com/gardener/gardener-extension-provider-openstack/pkg/apis/openstack"
	openstackv1alpha1 "github.com/gardener/gardener-extension-provider-openstack/pkg/apis/openstack/v1alpha1"
	"github.com/gardener/gardener-extension-provider-openstack/pkg/openstack"
)

const (
	namespace                        = "test"
	authURL                          = "someurl"
	region                           = "europe"
	technicalID                      = "shoot--dev--test"
	genericTokenKubeconfigSecretName = "generic-token-kubeconfig-92e9ae14"
)

var (
	dhcpDomain     = ptr.To("dhcp-domain")
	requestTimeout = &metav1.Duration{
		Duration: func() time.Duration { d, _ := time.ParseDuration("5m"); return d }(),
	}
)

func defaultControlPlane() *extensionsv1alpha1.ControlPlane {
	return defaultControlPlaneWithManila(false)
}

func defaultControlPlaneWithManila(csiManila bool) *extensionsv1alpha1.ControlPlane {
	cpConfig := &api.ControlPlaneConfig{
		LoadBalancerProvider: "load-balancer-provider",
		CloudControllerManager: &api.CloudControllerManagerConfig{
			FeatureGates: map[string]bool{
				"SomeKubernetesFeature": true,
			},
		},
	}
	var status *api.ShareNetworkStatus
	if csiManila {
		cpConfig.Storage = &api.Storage{CSIManila: &api.CSIManila{Enabled: true}}
		status = &api.ShareNetworkStatus{
			ID:   "1111-2222-3333-4444",
			Name: "sharenetwork",
		}
	}
	cp := controlPlane("floating-network-id", cpConfig, status)
	return cp
}

func controlPlane(floatingPoolID string, cfg *api.ControlPlaneConfig, status *api.ShareNetworkStatus) *extensionsv1alpha1.ControlPlane {
	return &extensionsv1alpha1.ControlPlane{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "control-plane",
			Namespace: namespace,
		},
		Spec: extensionsv1alpha1.ControlPlaneSpec{
			SecretRef: corev1.SecretReference{
				Name:      v1beta1constants.SecretNameCloudProvider,
				Namespace: namespace,
			},
			DefaultSpec: extensionsv1alpha1.DefaultSpec{
				ProviderConfig: &runtime.RawExtension{
					Raw: encode(cfg),
				},
			},
			Region: region,
			InfrastructureProviderStatus: &runtime.RawExtension{
				Raw: encode(&api.InfrastructureStatus{
					Networks: api.NetworkStatus{
						Name: technicalID,
						FloatingPool: api.FloatingPoolStatus{
							ID: floatingPoolID,
						},
						Router: api.RouterStatus{
							ID: "routerID",
						},
						Subnets: []api.Subnet{
							{
								ID:      "subnet-acbd1234",
								Purpose: api.PurposeNodes,
								CIDR:    "10.200.0.0/19",
							},
						},
						ShareNetwork: status,
					},
				}),
			},
		},
	}
}

var _ = Describe("ValuesProvider", func() {
	var (
		ctx = context.TODO()

		scheme = runtime.NewScheme()
		_      = api.AddToScheme(scheme)

		fakeClient         client.Client
		fakeSecretsManager secretsmanager.Interface

		vp genericactuator.ValuesProvider
		c  client.Client

		cp = defaultControlPlane()

		cidr                             = "10.250.0.0/19"
		rescanBlockStorageOnResize       = true
		ignoreVolumeAZ                   = true
		nodeVoluemAttachLimit      int32 = 25
		technicalID                      = technicalID

		cloudProfileConfig = &api.CloudProfileConfig{
			KeyStoneURL:                authURL,
			DHCPDomain:                 dhcpDomain,
			RequestTimeout:             requestTimeout,
			RescanBlockStorageOnResize: ptr.To(rescanBlockStorageOnResize),
			IgnoreVolumeAZ:             ptr.To(ignoreVolumeAZ),
			NodeVolumeAttachLimit:      ptr.To[int32](nodeVoluemAttachLimit),
		}
		cloudProfileConfigJSON, _ = json.Marshal(cloudProfileConfig)

		cluster = &extensionscontroller.Cluster{
			ObjectMeta: metav1.ObjectMeta{
				Annotations: map[string]string{
					"generic-token-kubeconfig.secret.gardener.cloud/name": genericTokenKubeconfigSecretName,
				},
			},
			CloudProfile: &gardencorev1beta1.CloudProfile{
				Spec: gardencorev1beta1.CloudProfileSpec{
					ProviderConfig: &runtime.RawExtension{
						Raw: cloudProfileConfigJSON,
					},
				},
			},
			Seed: &gardencorev1beta1.Seed{},
			Shoot: &gardencorev1beta1.Shoot{
				Spec: gardencorev1beta1.ShootSpec{
					Networking: &gardencorev1beta1.Networking{
						Pods: &cidr,
					},
					Kubernetes: gardencorev1beta1.Kubernetes{
						Version: "1.33.0",
					},
					Provider: gardencorev1beta1.Provider{
						InfrastructureConfig: &runtime.RawExtension{
							Raw: encode(&openstackv1alpha1.InfrastructureConfig{
								TypeMeta: metav1.TypeMeta{
									APIVersion: openstackv1alpha1.SchemeGroupVersion.String(),
									Kind:       "InfrastructureConfig",
								},
								Networks: openstackv1alpha1.Networks{
									Workers: "10.200.0.0/19",
								},
							}),
						},
						Workers: []gardencorev1beta1.Worker{
							{
								Name:  "worker",
								Zones: []string{"zone2", "zone1"},
							},
						},
					},
				},
				Status: gardencorev1beta1.ShootStatus{
					TechnicalID: technicalID,
				},
			},
		}
		clusterNoOverlay = &extensionscontroller.Cluster{
			ObjectMeta: metav1.ObjectMeta{
				Annotations: map[string]string{
					"generic-token-kubeconfig.secret.gardener.cloud/name": genericTokenKubeconfigSecretName,
				},
			},
			CloudProfile: &gardencorev1beta1.CloudProfile{
				Spec: gardencorev1beta1.CloudProfileSpec{
					ProviderConfig: &runtime.RawExtension{
						Raw: cloudProfileConfigJSON,
					},
				},
			},
			Shoot: &gardencorev1beta1.Shoot{
				Spec: gardencorev1beta1.ShootSpec{
					Networking: &gardencorev1beta1.Networking{
						Type: ptr.To("calico"),
						ProviderConfig: &runtime.RawExtension{
							Raw: []byte(`{"overlay":{"enabled": false}}`),
						},
						Pods: &cidr,
					},
					Kubernetes: gardencorev1beta1.Kubernetes{
						Version: "1.33.0",
						VerticalPodAutoscaler: &gardencorev1beta1.VerticalPodAutoscaler{
							Enabled: true,
						},
					},
				},
				Status: gardencorev1beta1.ShootStatus{
					TechnicalID: technicalID,
				},
			},
		}

		domainName = "domain-name"
		tenantName = "tenant-name"
		cpSecret   = &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:      v1beta1constants.SecretNameCloudProvider,
				Namespace: namespace,
			},
			Type: corev1.SecretTypeOpaque,
			Data: map[string][]byte{
				"domainName": []byte(domainName),
				"tenantName": []byte(tenantName),
				"username":   []byte(`username`),
				"password":   []byte(`password`),
				"authURL":    []byte(authURL),
			},
		}

		cpConfig = &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:      openstack.CloudProviderConfigName,
				Namespace: namespace,
			},
			Type: corev1.SecretTypeOpaque,
			Data: map[string][]byte{
				openstack.CloudProviderConfigDataKey: []byte("some data"),
			},
		}

		cloudProviderDiskConfig = []byte("foo")
		cpCSIDiskConfig         = &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:      openstack.CloudProviderCSIDiskConfigName,
				Namespace: namespace,
			},
			Type: corev1.SecretTypeOpaque,
			Data: map[string][]byte{
				openstack.CloudProviderConfigDataKey: cloudProviderDiskConfig,
			},
		}

		checksums = map[string]string{
			v1beta1constants.SecretNameCloudProvider: "8bafb35ff1ac60275d62e1cbd495aceb511fb354f74a20f7d06ecb48b3a68432",
			openstack.CloudProviderConfigName:        "bf19236c3ff3be18cf28cb4f58532bda4fd944857dd163baa05d23f952550392",
			openstack.CloudProviderCSIDiskConfigName: "77627eb2343b9f2dc2fca3cce35f2f9eec55783aa5f7dac21c473019e5825de2",
		}

		enabledTrue  = map[string]interface{}{"enabled": true}
		enabledFalse = map[string]interface{}{"enabled": false}
	)

	BeforeEach(func() {
		clientScheme := runtime.NewScheme()
		Expect(api.AddToScheme(clientScheme)).To(Succeed())
		Expect(corev1.AddToScheme(clientScheme)).To(Succeed())
		Expect(appsv1.AddToScheme(clientScheme)).To(Succeed())
		Expect(policyv1.AddToScheme(clientScheme)).To(Succeed())
		Expect(vpaautoscalingv1.AddToScheme(clientScheme)).To(Succeed())

		c = fakeclient.NewClientBuilder().
			WithScheme(clientScheme).
			WithObjects(cpSecret.DeepCopy(), cpConfig.DeepCopy(), cpCSIDiskConfig.DeepCopy()).
			Build()

		fakeClient = fakeclient.NewClientBuilder().Build()
		fakeSecretsManager = fakesecretsmanager.New(fakeClient, namespace)

		mgr := test.FakeManager{Client: c, Scheme: scheme}
		vp = NewValuesProvider(mgr, nil)
	})

	Describe("#GetConfigChartValues", func() {
		configChartValues := map[string]interface{}{
			"domainName":                  "domain-name",
			"tenantName":                  "tenant-name",
			"username":                    "username",
			"password":                    "password",
			"region":                      region,
			"subnetID":                    "subnet-acbd1234",
			"lbProvider":                  "load-balancer-provider",
			"internalLoadBalancer":        false,
			"floatingNetworkID":           "floating-network-id",
			"insecure":                    false,
			"authUrl":                     authURL,
			"dhcpDomain":                  dhcpDomain,
			"requestTimeout":              requestTimeout,
			"ignoreVolumeAZ":              ignoreVolumeAZ,
			"applicationCredentialID":     "",
			"applicationCredentialSecret": "",
			"applicationCredentialName":   "",
			"internalNetworkName":         technicalID,
		}

		It("should return correct config chart values", func() {
			values, err := vp.GetConfigChartValues(ctx, cp, cluster)
			Expect(err).NotTo(HaveOccurred())
			Expect(values).To(Equal(configChartValues))
		})

		It("should return correct config chart values with load balancer classes", func() {
			var (
				floatingNetworkID  = "4711"
				fsid               = "0815"
				floatingSubnetID2  = "pub0815"
				floatingSubnetName = "*public*"
				floatingSubnetTags = "tag1,tag2"
				subnetID           = "priv"
				floatingSubnetID   = "default-floating-subnet-id"
				cp                 = controlPlane(
					floatingNetworkID,
					&api.ControlPlaneConfig{
						LoadBalancerProvider: "load-balancer-provider",
						LoadBalancerClasses: []api.LoadBalancerClass{
							{
								Name:              "test",
								FloatingNetworkID: &floatingNetworkID,
								FloatingSubnetID:  &fsid,
								SubnetID:          nil,
							},
							{
								Name:             "default",
								FloatingSubnetID: &floatingSubnetID,
								SubnetID:         nil,
							},
							{
								Name:             "public",
								FloatingSubnetID: &floatingSubnetID2,
								SubnetID:         nil,
							},
							{
								Name:               "fip-subnet-by-name",
								FloatingSubnetName: &floatingSubnetName,
							},
							{
								Name:               "fip-subnet-by-tags",
								FloatingSubnetTags: &floatingSubnetTags,
							},
							{
								Name:     "other",
								SubnetID: &subnetID,
							},
						},
						CloudControllerManager: &api.CloudControllerManagerConfig{
							FeatureGates: map[string]bool{
								"SomeKubernetesFeature": true,
							},
						},
					},
					nil,
				)

				expectedValues = utils.MergeMaps(configChartValues, map[string]interface{}{
					"floatingNetworkID": floatingNetworkID,
					"floatingSubnetID":  floatingSubnetID,
					"floatingClasses": []map[string]interface{}{
						{
							"name":              "test",
							"floatingNetworkID": floatingNetworkID,
							"floatingSubnetID":  fsid,
						},
						{
							"name":             "default",
							"floatingSubnetID": floatingSubnetID,
						},
						{
							"name":             "public",
							"floatingSubnetID": floatingSubnetID2,
						},
						{
							"name":               "fip-subnet-by-name",
							"floatingSubnetName": floatingSubnetName,
						},
						{
							"name":               "fip-subnet-by-tags",
							"floatingSubnetTags": floatingSubnetTags,
						},
						{
							"name":     "other",
							"subnetID": subnetID,
						},
					},
				})
			)

			values, err := vp.GetConfigChartValues(ctx, cp, cluster)
			Expect(err).NotTo(HaveOccurred())
			Expect(values).To(Equal(expectedValues))
		})

		It("should return correct config chart values with internal load balancer enabled", func() {
			cp := controlPlane(
				"floating-network-id",
				&api.ControlPlaneConfig{
					LoadBalancerProvider: "load-balancer-provider",
					CloudControllerManager: &api.CloudControllerManagerConfig{
						InternalLoadBalancer: true,
						FeatureGates: map[string]bool{
							"SomeKubernetesFeature": true,
						},
					},
				},
				nil,
			)

			expectedValues := utils.MergeMaps(configChartValues, map[string]interface{}{
				"internalLoadBalancer": true,
			})

			values, err := vp.GetConfigChartValues(ctx, cp, cluster)
			Expect(err).NotTo(HaveOccurred())
			Expect(values).To(Equal(expectedValues))
		})

		It("should return correct config chart values with load balancer classes with purpose", func() {
			var (
				floatingNetworkID = "fip1"
				cp                = controlPlane(
					floatingNetworkID,
					&api.ControlPlaneConfig{
						LoadBalancerProvider: "load-balancer-provider",
						LoadBalancerClasses: []api.LoadBalancerClass{
							{
								Name:             "default",
								FloatingSubnetID: ptr.To("fip-subnet-1"),
							},
							{
								Name:             "real-default",
								FloatingSubnetID: ptr.To("fip-subnet-2"),
								Purpose:          ptr.To("default"),
							},
						},
						CloudControllerManager: &api.CloudControllerManagerConfig{
							FeatureGates: map[string]bool{
								"SomeKubernetesFeature": true,
							},
						},
					},
					nil,
				)

				expectedValues = utils.MergeMaps(configChartValues, map[string]interface{}{
					"floatingNetworkID": floatingNetworkID,
					"floatingSubnetID":  "fip-subnet-2",
					"floatingClasses": []map[string]interface{}{
						{
							"name":             "default",
							"floatingSubnetID": "fip-subnet-1",
						},
						{
							"name":             "real-default",
							"floatingSubnetID": "fip-subnet-2",
						},
					},
				})
			)

			values, err := vp.GetConfigChartValues(ctx, cp, cluster)
			Expect(err).NotTo(HaveOccurred())
			Expect(values).To(Equal(expectedValues))
		})

		It("should return correct config chart values with application credentials", func() {
			secret2 := cpSecret.DeepCopy()
			secret2.Data = map[string][]byte{
				"domainName":                  []byte(domainName),
				"tenantName":                  []byte(tenantName),
				"applicationCredentialID":     []byte(`app-id`),
				"applicationCredentialSecret": []byte(`app-secret`),
				"authURL":                     []byte(authURL),
			}
			Expect(c.Update(ctx, secret2)).To(Succeed())

			expectedValues := utils.MergeMaps(configChartValues, map[string]interface{}{
				"username":                    "",
				"password":                    "",
				"applicationCredentialID":     "app-id",
				"applicationCredentialSecret": "app-secret",
				"insecure":                    false,
			})
			values, err := vp.GetConfigChartValues(ctx, cp, cluster)
			Expect(err).NotTo(HaveOccurred())
			Expect(values).To(Equal(expectedValues))
		})

		It("should configure cloud routes when not using overlay", func() {
			expectedValues := utils.MergeMaps(configChartValues, map[string]interface{}{
				"routerID": "routerID",
			})
			values, err := vp.GetConfigChartValues(ctx, cp, clusterNoOverlay)
			Expect(err).NotTo(HaveOccurred())
			Expect(values).To(Equal(expectedValues))
		})

		It("should return correct config chart values with KeyStone CA Cert", func() {
			secret2 := cpSecret.DeepCopy()
			caCert := "custom-cert"
			secret2.Data["caCert"] = []byte(caCert)
			Expect(c.Update(ctx, secret2)).To(Succeed())
			expectedValues := utils.MergeMaps(configChartValues, map[string]interface{}{
				"caCert": caCert,
			})
			values, err := vp.GetConfigChartValues(ctx, cp, cluster)
			Expect(err).NotTo(HaveOccurred())
			Expect(values).To(Equal(expectedValues))
		})
	})

	Describe("#GetControlPlaneChartValues", func() {
		ccmChartValues := utils.MergeMaps(enabledTrue, map[string]interface{}{
			"replicas":    1,
			"clusterName": namespace,
			"podNetwork":  cidr,
			"podAnnotations": map[string]interface{}{
				"checksum/secret-" + v1beta1constants.SecretNameCloudProvider: checksums[v1beta1constants.SecretNameCloudProvider],
				"checksum/secret-" + openstack.CloudProviderConfigName:        checksums[openstack.CloudProviderConfigName],
			},
			"podLabels": map[string]interface{}{
				"maintenance.gardener.cloud/restart": "true",
			},
			"featureGates": map[string]bool{
				"SomeKubernetesFeature": true,
			},
			"tlsCipherSuites": []string{
				"TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256",
				"TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384",
				"TLS_AES_128_GCM_SHA256",
				"TLS_AES_256_GCM_SHA384",
				"TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256",
				"TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384",
				"TLS_CHACHA20_POLY1305_SHA256",
				"TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305",
				"TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305",
			},
			"secrets": map[string]interface{}{
				"server": "cloud-controller-manager-server",
			},
		})

		BeforeEach(func() {
			By("creating secrets managed outside of this package for whose secretsmanager.Get() will be called")
			Expect(fakeClient.Create(context.TODO(), &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "ca-provider-openstack-controlplane", Namespace: namespace}})).To(Succeed())
			Expect(fakeClient.Create(context.TODO(), &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "cloud-controller-manager-server", Namespace: namespace}})).To(Succeed())
		})

		It("should return correct control plane chart values", func() {
			values, err := vp.GetControlPlaneChartValues(ctx, cp, cluster, fakeSecretsManager, checksums, false)
			Expect(err).NotTo(HaveOccurred())
			Expect(values).To(Equal(map[string]interface{}{
				"global": map[string]interface{}{
					"genericTokenKubeconfigSecretName": genericTokenKubeconfigSecretName,
				},
				openstack.CloudControllerManagerName: utils.MergeMaps(ccmChartValues, map[string]interface{}{
					"userAgentHeaders": []string{domainName, tenantName, technicalID},
				}),
				openstack.CSIControllerName: utils.MergeMaps(enabledTrue, map[string]interface{}{
					"replicas":   1,
					"maxEntries": 1000,
					"podAnnotations": map[string]interface{}{
						"checksum/secret-" + openstack.CloudProviderCSIDiskConfigName: checksums[openstack.CloudProviderCSIDiskConfigName],
					},
					"userAgentHeaders": []string{domainName, tenantName, technicalID},
					"csiSnapshotController": map[string]interface{}{
						"replicas": 1,
					},
				}),
				openstack.CSIManilaControllerName: enabledFalse,
			}))
		})

		It("should enable CCM profiling only if configured by the operator", func() {
			mgr := test.FakeManager{Client: c, Scheme: scheme}

			for _, tc := range []struct {
				profiling *config.CloudControllerManagerProfilingConfiguration
				expected  map[string]interface{}
			}{
				{profiling: nil},
				{profiling: &config.CloudControllerManagerProfilingConfiguration{}},
				{profiling: &config.CloudControllerManagerProfilingConfiguration{Enabled: ptr.To(false), EnableContentionProfiling: ptr.To(true)}},
				{
					profiling: &config.CloudControllerManagerProfilingConfiguration{Enabled: ptr.To(true)},
					expected:  map[string]interface{}{"enabled": true, "enableContention": false},
				},
				{
					profiling: &config.CloudControllerManagerProfilingConfiguration{Enabled: ptr.To(true), EnableContentionProfiling: ptr.To(true)},
					expected:  map[string]interface{}{"enabled": true, "enableContention": true},
				},
			} {
				values, err := NewValuesProvider(mgr, tc.profiling).GetControlPlaneChartValues(ctx, cp, cluster, fakeSecretsManager, checksums, false)
				Expect(err).NotTo(HaveOccurred())

				ccm := values[openstack.CloudControllerManagerName].(map[string]interface{})
				if tc.expected == nil {
					Expect(ccm).NotTo(HaveKey("profiling"))
				} else {
					Expect(ccm).To(HaveKeyWithValue("profiling", tc.expected))
				}
			}
		})

		It("should return correct control plane chart values if CSI Manila is enabled", func() {
			cpManila := defaultControlPlaneWithManila(true)
			values, err := vp.GetControlPlaneChartValues(ctx, cpManila, cluster, fakeSecretsManager, checksums, false)
			Expect(err).NotTo(HaveOccurred())
			Expect(values).To(Equal(map[string]interface{}{
				"global": map[string]interface{}{
					"genericTokenKubeconfigSecretName": genericTokenKubeconfigSecretName,
				},
				openstack.CloudControllerManagerName: utils.MergeMaps(ccmChartValues, map[string]interface{}{
					"userAgentHeaders": []string{domainName, tenantName, technicalID},
				}),
				openstack.CSIControllerName: utils.MergeMaps(enabledTrue, map[string]interface{}{
					"replicas": 1,
					"podAnnotations": map[string]interface{}{
						"checksum/secret-" + openstack.CloudProviderCSIDiskConfigName: checksums[openstack.CloudProviderCSIDiskConfigName],
					},
					"maxEntries":       1000,
					"userAgentHeaders": []string{domainName, tenantName, technicalID},
					"csiSnapshotController": map[string]interface{}{
						"replicas": 1,
					},
				}),
				openstack.CSIManilaControllerName: utils.MergeMaps(enabledTrue, map[string]interface{}{
					"replicas": 1,
					"podAnnotations": map[string]interface{}{
						"checksum/secret-" + openstack.CloudProviderCSIDiskConfigName: checksums[openstack.CloudProviderCSIDiskConfigName],
					},
					"userAgentHeaders": []string{domainName, tenantName, technicalID},
					"csimanila": map[string]interface{}{
						"clusterID": "test",
					},
					"openstack": map[string]interface{}{
						"projectName":                 "tenant-name",
						"userName":                    "username",
						"password":                    "password",
						"applicationCredentialID":     "",
						"applicationCredentialName":   "",
						"availabilityZones":           []string{"zone1", "zone2"},
						"authURL":                     authURL,
						"region":                      "europe",
						"applicationCredentialSecret": "",
						"shareClient":                 "10.200.0.0/19",
						"shareNetworkID":              "1111-2222-3333-4444",
						"domainName":                  "domain-name",
						"tlsInsecure":                 "",
						"caCert":                      "",
					},
				}),
			}))
		})

		It("should pass attacherReconcileSync to the csi-driver-controller chart if configured in the CloudProfileConfig", func() {
			cloudProfileConfigWithReconcile := cloudProfileConfig.DeepCopy()
			cloudProfileConfigWithReconcile.AttacherReconcileSync = &metav1.Duration{Duration: time.Hour}
			raw, err := json.Marshal(cloudProfileConfigWithReconcile)
			Expect(err).NotTo(HaveOccurred())

			clusterWithReconcile := *cluster
			clusterWithReconcile.CloudProfile = &gardencorev1beta1.CloudProfile{
				Spec: gardencorev1beta1.CloudProfileSpec{
					ProviderConfig: &runtime.RawExtension{Raw: raw},
				},
			}

			values, err := vp.GetControlPlaneChartValues(ctx, cp, &clusterWithReconcile, fakeSecretsManager, checksums, false)
			Expect(err).NotTo(HaveOccurred())
			Expect(values).To(HaveKeyWithValue(openstack.CSIControllerName, utils.MergeMaps(enabledTrue, map[string]interface{}{
				"replicas":              1,
				"maxEntries":            1000,
				"attacherReconcileSync": "1h0m0s",
				"podAnnotations": map[string]interface{}{
					"checksum/secret-" + openstack.CloudProviderCSIDiskConfigName: checksums[openstack.CloudProviderCSIDiskConfigName],
				},
				"userAgentHeaders": []string{domainName, tenantName, technicalID},
				"csiSnapshotController": map[string]interface{}{
					"replicas": 1,
				},
			})))
		})

		It("should not fail if the CloudProfile has no providerConfig", func() {
			clusterWithoutProfileConfig := *cluster
			cloudProfileWithoutConfig := *cluster.CloudProfile
			cloudProfileWithoutConfig.Spec.ProviderConfig = nil
			clusterWithoutProfileConfig.CloudProfile = &cloudProfileWithoutConfig

			values, err := vp.GetControlPlaneChartValues(ctx, cp, &clusterWithoutProfileConfig, fakeSecretsManager, checksums, false)
			Expect(err).NotTo(HaveOccurred())
			Expect(values).To(HaveKey(openstack.CSIControllerName))
		})

		DescribeTable("topologyAwareRoutingEnabled value",
			func(seedSettings *gardencorev1beta1.SeedSettings, shootControlPlane *gardencorev1beta1.ControlPlane) {
				cluster.Seed = &gardencorev1beta1.Seed{
					Spec: gardencorev1beta1.SeedSpec{
						Settings: seedSettings,
					},
				}
				cluster.Shoot.Spec.ControlPlane = shootControlPlane

				values, err := vp.GetControlPlaneChartValues(ctx, cp, cluster, fakeSecretsManager, checksums, false)
				Expect(err).NotTo(HaveOccurred())
				Expect(values).To(HaveKey(openstack.CSIControllerName))
			},

			Entry("seed setting is nil, shoot control plane is not HA",
				nil,
				&gardencorev1beta1.ControlPlane{HighAvailability: nil},
			),
			Entry("seed setting is disabled, shoot control plane is not HA",
				&gardencorev1beta1.SeedSettings{TopologyAwareRouting: &gardencorev1beta1.SeedSettingTopologyAwareRouting{Enabled: false}},
				&gardencorev1beta1.ControlPlane{HighAvailability: nil},
			),
			Entry("seed setting is enabled, shoot control plane is not HA",
				&gardencorev1beta1.SeedSettings{TopologyAwareRouting: &gardencorev1beta1.SeedSettingTopologyAwareRouting{Enabled: true}},
				&gardencorev1beta1.ControlPlane{HighAvailability: nil},
			),
			Entry("seed setting is nil, shoot control plane is HA with failure tolerance type 'zone'",
				nil,
				&gardencorev1beta1.ControlPlane{HighAvailability: &gardencorev1beta1.HighAvailability{FailureTolerance: gardencorev1beta1.FailureTolerance{Type: gardencorev1beta1.FailureToleranceTypeZone}}},
			),
			Entry("seed setting is disabled, shoot control plane is HA with failure tolerance type 'zone'",
				&gardencorev1beta1.SeedSettings{TopologyAwareRouting: &gardencorev1beta1.SeedSettingTopologyAwareRouting{Enabled: false}},
				&gardencorev1beta1.ControlPlane{HighAvailability: &gardencorev1beta1.HighAvailability{FailureTolerance: gardencorev1beta1.FailureTolerance{Type: gardencorev1beta1.FailureToleranceTypeZone}}},
			),
			Entry("seed setting is enabled, shoot control plane is HA with failure tolerance type 'zone'",
				&gardencorev1beta1.SeedSettings{TopologyAwareRouting: &gardencorev1beta1.SeedSettingTopologyAwareRouting{Enabled: true}},
				&gardencorev1beta1.ControlPlane{HighAvailability: &gardencorev1beta1.HighAvailability{FailureTolerance: gardencorev1beta1.FailureTolerance{Type: gardencorev1beta1.FailureToleranceTypeZone}}},
			),
		)
	})

	Describe("#GetControlPlaneShootChartValues", func() {
		BeforeEach(func() {
			By("creating secrets managed outside of this package for whose secretsmanager.Get() will be called")
			Expect(fakeClient.Create(context.TODO(), &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "ca-provider-openstack-controlplane", Namespace: namespace}})).To(Succeed())
			Expect(fakeClient.Create(context.TODO(), &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "cloud-controller-manager-server", Namespace: namespace}})).To(Succeed())
		})

		Context("shoot control plane chart values", func() {
			It("should return correct shoot control plane chart when ca is secret found", func() {
				values, err := vp.GetControlPlaneShootChartValues(ctx, cp, cluster, fakeSecretsManager, map[string]string{})
				Expect(err).NotTo(HaveOccurred())
				Expect(values).To(Equal(map[string]interface{}{
					openstack.CloudControllerManagerName: enabledTrue,
					openstack.CSINodeName: utils.MergeMaps(enabledTrue, map[string]interface{}{
						"rescanBlockStorageOnResize": rescanBlockStorageOnResize,
						"nodeVolumeAttachLimit":      ptr.To[int32](nodeVoluemAttachLimit),
						"userAgentHeaders":           []string{domainName, tenantName, technicalID},
					}),
					openstack.CSIDriverManila:          enabledFalse,
					"calico-mutating-admission-policy": enabledFalse,
				}))
			})

			It("should return correct shoot control plane chart if CSI Manila is enabled", func() {
				cpManila := defaultControlPlaneWithManila(true)
				values, err := vp.GetControlPlaneShootChartValues(ctx, cpManila, cluster, fakeSecretsManager, map[string]string{})
				Expect(err).NotTo(HaveOccurred())
				Expect(values).To(Equal(map[string]interface{}{
					openstack.CloudControllerManagerName: enabledTrue,
					openstack.CSINodeName: utils.MergeMaps(enabledTrue, map[string]interface{}{
						"rescanBlockStorageOnResize": rescanBlockStorageOnResize,
						"nodeVolumeAttachLimit":      ptr.To[int32](nodeVoluemAttachLimit),
						"userAgentHeaders":           []string{domainName, tenantName, technicalID},
					}),
					openstack.CSIDriverManila: utils.MergeMaps(enabledTrue, map[string]interface{}{
						"csimanila": map[string]interface{}{
							"clusterID": "test",
						},
						"openstack": map[string]interface{}{
							"projectName":                 "tenant-name",
							"userName":                    "username",
							"password":                    "password",
							"applicationCredentialID":     "",
							"applicationCredentialName":   "",
							"availabilityZones":           []string{"zone1", "zone2"},
							"authURL":                     authURL,
							"region":                      "europe",
							"applicationCredentialSecret": "",
							"shareClient":                 "10.200.0.0/19",
							"shareNetworkID":              "1111-2222-3333-4444",
							"domainName":                  "domain-name",
							"tlsInsecure":                 "",
							"caCert":                      "",
						},
					}),
					"calico-mutating-admission-policy": enabledFalse,
				}))
			})
			It("should fall back to Workers CIDR from infra config when nodes subnet CIDR is empty in infra status", func() {
				// Simulate a shoot whose infrastructure status was written before the CIDR field
				// was populated in the subnet status (pre-subnet-pool feature).
				cpManila := defaultControlPlaneWithManila(true)
				// Override the subnet to have an empty CIDR.
				cpManila.Spec.InfrastructureProviderStatus = &runtime.RawExtension{
					Raw: encode(&api.InfrastructureStatus{
						Networks: api.NetworkStatus{
							Name: technicalID,
							FloatingPool: api.FloatingPoolStatus{
								ID: "floating-network-id",
							},
							Router: api.RouterStatus{
								ID: "routerID",
							},
							Subnets: []api.Subnet{
								{
									ID:      "subnet-acbd1234",
									Purpose: api.PurposeNodes,
									CIDR:    "", // empty: pre-dates the field being written
								},
							},
							ShareNetwork: &api.ShareNetworkStatus{
								ID:   "1111-2222-3333-4444",
								Name: "sharenetwork",
							},
						},
					}),
				}

				values, err := vp.GetControlPlaneShootChartValues(ctx, cpManila, cluster, fakeSecretsManager, map[string]string{})
				Expect(err).NotTo(HaveOccurred())
				Expect(values).To(HaveKey(openstack.CSIDriverManila))
				// Falls back to Workers CIDR from infra config ("10.200.0.0/19").
				Expect(values[openstack.CSIDriverManila]).To(HaveKeyWithValue("openstack", HaveKeyWithValue("shareClient", "10.200.0.0/19")))
			})

			It("should return correct shoot control plane chart if CSI Manila is enabled and subnet pool is used", func() {
				// Build a ControlPlane with Manila enabled and an infra status where the nodes subnet
				// has a CIDR allocated from a subnet pool (no static Workers CIDR in the infra config).
				cpConfig := &api.ControlPlaneConfig{
					LoadBalancerProvider: "load-balancer-provider",
					CloudControllerManager: &api.CloudControllerManagerConfig{
						FeatureGates: map[string]bool{
							"SomeKubernetesFeature": true,
						},
					},
					Storage: &api.Storage{CSIManila: &api.CSIManila{Enabled: true}},
				}
				cpManilaSubnetPool := &extensionsv1alpha1.ControlPlane{
					ObjectMeta: metav1.ObjectMeta{Name: "control-plane", Namespace: namespace},
					Spec: extensionsv1alpha1.ControlPlaneSpec{
						SecretRef: corev1.SecretReference{
							Name:      v1beta1constants.SecretNameCloudProvider,
							Namespace: namespace,
						},
						DefaultSpec: extensionsv1alpha1.DefaultSpec{
							ProviderConfig: &runtime.RawExtension{Raw: encode(cpConfig)},
						},
						Region: region,
						InfrastructureProviderStatus: &runtime.RawExtension{
							Raw: encode(&api.InfrastructureStatus{
								Networks: api.NetworkStatus{
									Name: technicalID,
									FloatingPool: api.FloatingPoolStatus{
										ID: "floating-network-id",
									},
									Router: api.RouterStatus{
										ID: "routerID",
									},
									Subnets: []api.Subnet{
										{
											ID:      "subnet-pool-allocated",
											Purpose: api.PurposeNodes,
											CIDR:    "10.180.10.0/24",
										},
									},
									ShareNetwork: &api.ShareNetworkStatus{
										ID:   "1111-2222-3333-4444",
										Name: "sharenetwork",
									},
								},
							}),
						},
					},
				}
				clusterSubnetPool := &extensionscontroller.Cluster{
					ObjectMeta:   cluster.ObjectMeta,
					CloudProfile: cluster.CloudProfile,
					Seed:         cluster.Seed,
					Shoot: &gardencorev1beta1.Shoot{
						Spec: gardencorev1beta1.ShootSpec{
							Networking: cluster.Shoot.Spec.Networking,
							Kubernetes: cluster.Shoot.Spec.Kubernetes,
							Provider: gardencorev1beta1.Provider{
								InfrastructureConfig: &runtime.RawExtension{
									Raw: encode(&openstackv1alpha1.InfrastructureConfig{
										TypeMeta: metav1.TypeMeta{
											APIVersion: openstackv1alpha1.SchemeGroupVersion.String(),
											Kind:       "InfrastructureConfig",
										},
										Networks: openstackv1alpha1.Networks{
											SubnetPool: &openstackv1alpha1.SubnetPool{
												ID: "my-subnet-pool-id",
											},
										},
									}),
								},
								Workers: cluster.Shoot.Spec.Provider.Workers,
							},
						},
						Status: cluster.Shoot.Status,
					},
				}

				values, err := vp.GetControlPlaneShootChartValues(ctx, cpManilaSubnetPool, clusterSubnetPool, fakeSecretsManager, map[string]string{})
				Expect(err).NotTo(HaveOccurred())
				Expect(values).To(HaveKey(openstack.CSIDriverManila))
				Expect(values[openstack.CSIDriverManila]).To(HaveKeyWithValue("openstack", HaveKeyWithValue("shareClient", "10.180.10.0/24")))
			})
		})
	})

	Describe("#GetStorageClassesChartValues", func() {
		clusterWithStorageClasses := func(storageClasses []api.StorageClassDefinition) *extensionscontroller.Cluster {
			config := *cloudProfileConfig
			config.StorageClasses = storageClasses
			configJSON, err := json.Marshal(&config)
			Expect(err).NotTo(HaveOccurred())

			clusterWithSc := *cluster
			clusterWithSc.CloudProfile = &gardencorev1beta1.CloudProfile{
				Spec: gardencorev1beta1.CloudProfileSpec{
					ProviderConfig: &runtime.RawExtension{
						Raw: configJSON,
					},
				},
			}
			return &clusterWithSc
		}

		It("should return correct storage class chart values", func() {
			values, err := vp.GetStorageClassesChartValues(ctx, cp, cluster)
			Expect(err).NotTo(HaveOccurred())
			Expect(values["storageclasses"]).To(HaveLen(2))
			Expect(values["storageclasses"].([]map[string]interface{})[0]["provisioner"]).To(Equal(openstack.CSIStorageProvisioner))
			Expect(values["storageclasses"].([]map[string]interface{})[1]["provisioner"]).To(Equal(openstack.CSIStorageProvisioner))
		})

		It("should apply the region specific parameters of the shoot's region", func() {
			clusterWithSc := clusterWithStorageClasses([]api.StorageClassDefinition{
				{
					Name:       "example-sc",
					Parameters: map[string]string{"type": "storage_premium_perf0", "availability": "nova"},
					Regions: []api.StorageClassRegion{
						{Name: region, Parameters: map[string]string{"type": "premium"}},
						{Name: "other-region", Parameters: map[string]string{"type": "not-used"}},
					},
				},
			})

			values, err := vp.GetStorageClassesChartValues(ctx, cp, clusterWithSc)
			Expect(err).NotTo(HaveOccurred())
			Expect(values["storageclasses"]).To(HaveLen(1))
			Expect(values["storageclasses"].([]map[string]interface{})[0]).To(HaveKeyWithValue("parameters", map[string]string{
				"type":         "premium",
				"availability": "nova",
			}))
		})

		It("should not create storage classes which are unavailable in the shoot's region", func() {
			clusterWithSc := clusterWithStorageClasses([]api.StorageClassDefinition{
				{
					Name:       "unavailable-sc",
					Parameters: map[string]string{"type": "storage_premium_perf0"},
					Regions:    []api.StorageClassRegion{{Name: region, Unavailable: ptr.To(true)}},
				},
				{
					Name:       "available-sc",
					Parameters: map[string]string{"type": "storage_standard"},
					Regions:    []api.StorageClassRegion{{Name: "other-region", Unavailable: ptr.To(true)}},
				},
			})

			values, err := vp.GetStorageClassesChartValues(ctx, cp, clusterWithSc)
			Expect(err).NotTo(HaveOccurred())
			Expect(values["storageclasses"]).To(HaveLen(1))
			Expect(values["storageclasses"].([]map[string]interface{})[0]).To(HaveKeyWithValue("name", "available-sc"))
		})

		It("should return no storage classes if all of them are unavailable in the shoot's region", func() {
			clusterWithSc := clusterWithStorageClasses([]api.StorageClassDefinition{
				{
					Name:    "unavailable-sc",
					Regions: []api.StorageClassRegion{{Name: region, Unavailable: ptr.To(true)}},
				},
			})

			values, err := vp.GetStorageClassesChartValues(ctx, cp, clusterWithSc)
			Expect(err).NotTo(HaveOccurred())
			Expect(values["storageclasses"]).To(BeEmpty())
		})
	})

	Describe("#isMutatingAdmissionPolicyEnabled", func() {
		var (
			testCluster *extensionscontroller.Cluster
			testVP      *valuesProvider
		)

		BeforeEach(func() {
			testVP = &valuesProvider{}
			calico := "calico"
			testCluster = &extensionscontroller.Cluster{
				Shoot: &gardencorev1beta1.Shoot{
					Spec: gardencorev1beta1.ShootSpec{
						Networking: &gardencorev1beta1.Networking{
							Type: &calico,
						},
						Kubernetes: gardencorev1beta1.Kubernetes{
							Version: "1.33.0",
						},
					},
				},
			}
		})

		It("should return false if KubeAPIServer is nil", func() {
			Expect(testVP.isMutatingAdmissionPolicyEnabled(testCluster)).To(BeFalse())
		})

		It("should return false if feature gates are nil", func() {
			testCluster.Shoot.Spec.Kubernetes.KubeAPIServer = &gardencorev1beta1.KubeAPIServerConfig{}
			Expect(testVP.isMutatingAdmissionPolicyEnabled(testCluster)).To(BeFalse())
		})

		It("should return false if MutatingAdmissionPolicy feature gate is not set", func() {
			testCluster.Shoot.Spec.Kubernetes.KubeAPIServer = &gardencorev1beta1.KubeAPIServerConfig{
				KubernetesConfig: gardencorev1beta1.KubernetesConfig{
					FeatureGates: map[string]bool{"SomeOtherGate": true},
				},
			}
			Expect(testVP.isMutatingAdmissionPolicyEnabled(testCluster)).To(BeFalse())
		})

		It("should return false if MutatingAdmissionPolicy feature gate is disabled", func() {
			testCluster.Shoot.Spec.Kubernetes.KubeAPIServer = &gardencorev1beta1.KubeAPIServerConfig{
				KubernetesConfig: gardencorev1beta1.KubernetesConfig{
					FeatureGates: map[string]bool{"MutatingAdmissionPolicy": false},
				},
			}
			Expect(testVP.isMutatingAdmissionPolicyEnabled(testCluster)).To(BeFalse())
		})

		It("should return false if RuntimeConfig is nil", func() {
			testCluster.Shoot.Spec.Kubernetes.KubeAPIServer = &gardencorev1beta1.KubeAPIServerConfig{
				KubernetesConfig: gardencorev1beta1.KubernetesConfig{
					FeatureGates: map[string]bool{"MutatingAdmissionPolicy": true},
				},
			}
			Expect(testVP.isMutatingAdmissionPolicyEnabled(testCluster)).To(BeFalse())
		})

		It("should return false if neither v1alpha1 nor v1beta1 is enabled in RuntimeConfig", func() {
			testCluster.Shoot.Spec.Kubernetes.KubeAPIServer = &gardencorev1beta1.KubeAPIServerConfig{
				KubernetesConfig: gardencorev1beta1.KubernetesConfig{
					FeatureGates: map[string]bool{"MutatingAdmissionPolicy": true},
				},
				RuntimeConfig: map[string]bool{"some.other/v1": true},
			}
			Expect(testVP.isMutatingAdmissionPolicyEnabled(testCluster)).To(BeFalse())
		})

		It("should return true if feature gate is enabled and v1alpha1 is in RuntimeConfig", func() {
			testCluster.Shoot.Spec.Kubernetes.KubeAPIServer = &gardencorev1beta1.KubeAPIServerConfig{
				KubernetesConfig: gardencorev1beta1.KubernetesConfig{
					FeatureGates: map[string]bool{"MutatingAdmissionPolicy": true},
				},
				RuntimeConfig: map[string]bool{"admissionregistration.k8s.io/v1alpha1": true},
			}
			Expect(testVP.isMutatingAdmissionPolicyEnabled(testCluster)).To(BeTrue())
		})

		It("should return false for K8s < 1.34 if feature gate is enabled and only v1beta1 is in RuntimeConfig", func() {
			testCluster.Shoot.Spec.Kubernetes.KubeAPIServer = &gardencorev1beta1.KubeAPIServerConfig{
				KubernetesConfig: gardencorev1beta1.KubernetesConfig{
					FeatureGates: map[string]bool{"MutatingAdmissionPolicy": true},
				},
				RuntimeConfig: map[string]bool{"admissionregistration.k8s.io/v1beta1": true},
			}
			Expect(testVP.isMutatingAdmissionPolicyEnabled(testCluster)).To(BeFalse())
		})

		It("should return true for K8s < 1.34 if feature gate is enabled and both v1alpha1 and v1beta1 are in RuntimeConfig", func() {
			testCluster.Shoot.Spec.Kubernetes.KubeAPIServer = &gardencorev1beta1.KubeAPIServerConfig{
				KubernetesConfig: gardencorev1beta1.KubernetesConfig{
					FeatureGates: map[string]bool{"MutatingAdmissionPolicy": true},
				},
				RuntimeConfig: map[string]bool{
					"admissionregistration.k8s.io/v1alpha1": true,
					"admissionregistration.k8s.io/v1beta1":  true,
				},
			}
			Expect(testVP.isMutatingAdmissionPolicyEnabled(testCluster)).To(BeTrue())
		})

		It("should return false for K8s >= 1.34 and < 1.36 without any feature gate or RuntimeConfig (beta, disabled by default)", func() {
			testCluster.Shoot.Spec.Kubernetes.Version = "1.34.0"
			Expect(testVP.isMutatingAdmissionPolicyEnabled(testCluster)).To(BeFalse())
		})

		It("should return false for K8s 1.35 without KubeAPIServer config (beta, disabled by default)", func() {
			testCluster.Shoot.Spec.Kubernetes.Version = "1.35.0"
			Expect(testVP.isMutatingAdmissionPolicyEnabled(testCluster)).To(BeFalse())
		})

		It("should return false for K8s >= 1.34 and < 1.36 if feature gate is not set", func() {
			testCluster.Shoot.Spec.Kubernetes.Version = "1.34.0"
			testCluster.Shoot.Spec.Kubernetes.KubeAPIServer = &gardencorev1beta1.KubeAPIServerConfig{
				KubernetesConfig: gardencorev1beta1.KubernetesConfig{
					FeatureGates: map[string]bool{"SomeOtherGate": true},
				},
			}
			Expect(testVP.isMutatingAdmissionPolicyEnabled(testCluster)).To(BeFalse())
		})

		It("should return false for K8s >= 1.34 and < 1.36 if feature gate is explicitly disabled", func() {
			testCluster.Shoot.Spec.Kubernetes.Version = "1.34.0"
			testCluster.Shoot.Spec.Kubernetes.KubeAPIServer = &gardencorev1beta1.KubeAPIServerConfig{
				KubernetesConfig: gardencorev1beta1.KubernetesConfig{
					FeatureGates: map[string]bool{"MutatingAdmissionPolicy": false},
				},
			}
			Expect(testVP.isMutatingAdmissionPolicyEnabled(testCluster)).To(BeFalse())
		})

		It("should return false for K8s >= 1.34 and < 1.36 if feature gate is enabled but RuntimeConfig is nil", func() {
			testCluster.Shoot.Spec.Kubernetes.Version = "1.34.0"
			testCluster.Shoot.Spec.Kubernetes.KubeAPIServer = &gardencorev1beta1.KubeAPIServerConfig{
				KubernetesConfig: gardencorev1beta1.KubernetesConfig{
					FeatureGates: map[string]bool{"MutatingAdmissionPolicy": true},
				},
			}
			Expect(testVP.isMutatingAdmissionPolicyEnabled(testCluster)).To(BeFalse())
		})

		It("should return false for K8s >= 1.34 and < 1.36 if feature gate is enabled but v1beta1 is not in RuntimeConfig", func() {
			testCluster.Shoot.Spec.Kubernetes.Version = "1.35.0"
			testCluster.Shoot.Spec.Kubernetes.KubeAPIServer = &gardencorev1beta1.KubeAPIServerConfig{
				KubernetesConfig: gardencorev1beta1.KubernetesConfig{
					FeatureGates: map[string]bool{"MutatingAdmissionPolicy": true},
				},
				RuntimeConfig: map[string]bool{"some.other/v1": true},
			}
			Expect(testVP.isMutatingAdmissionPolicyEnabled(testCluster)).To(BeFalse())
		})

		It("should return true for K8s >= 1.34 and < 1.36 if feature gate is enabled and v1beta1 is in RuntimeConfig", func() {
			testCluster.Shoot.Spec.Kubernetes.Version = "1.34.0"
			testCluster.Shoot.Spec.Kubernetes.KubeAPIServer = &gardencorev1beta1.KubeAPIServerConfig{
				KubernetesConfig: gardencorev1beta1.KubernetesConfig{
					FeatureGates: map[string]bool{"MutatingAdmissionPolicy": true},
				},
				RuntimeConfig: map[string]bool{"admissionregistration.k8s.io/v1beta1": true},
			}
			Expect(testVP.isMutatingAdmissionPolicyEnabled(testCluster)).To(BeTrue())
		})

		It("should return true for K8s 1.35 if feature gate is enabled and v1beta1 is in RuntimeConfig", func() {
			testCluster.Shoot.Spec.Kubernetes.Version = "1.35.0"
			testCluster.Shoot.Spec.Kubernetes.KubeAPIServer = &gardencorev1beta1.KubeAPIServerConfig{
				KubernetesConfig: gardencorev1beta1.KubernetesConfig{
					FeatureGates: map[string]bool{"MutatingAdmissionPolicy": true},
				},
				RuntimeConfig: map[string]bool{"admissionregistration.k8s.io/v1beta1": true},
			}
			Expect(testVP.isMutatingAdmissionPolicyEnabled(testCluster)).To(BeTrue())
		})

		It("should return true for K8s >= 1.36 even if feature gate is explicitly disabled (GA, locked on)", func() {
			testCluster.Shoot.Spec.Kubernetes.Version = "1.36.0"
			testCluster.Shoot.Spec.Kubernetes.KubeAPIServer = &gardencorev1beta1.KubeAPIServerConfig{
				KubernetesConfig: gardencorev1beta1.KubernetesConfig{
					FeatureGates: map[string]bool{"MutatingAdmissionPolicy": false},
				},
			}
			Expect(testVP.isMutatingAdmissionPolicyEnabled(testCluster)).To(BeTrue())
		})

		It("should return true for K8s >= 1.36 without any feature gate or RuntimeConfig (GA)", func() {
			testCluster.Shoot.Spec.Kubernetes.Version = "1.36.0"
			Expect(testVP.isMutatingAdmissionPolicyEnabled(testCluster)).To(BeTrue())
		})

		It("should return true for K8s >= 1.36 even without KubeAPIServer config (GA)", func() {
			testCluster.Shoot.Spec.Kubernetes.Version = "1.37.1"
			Expect(testVP.isMutatingAdmissionPolicyEnabled(testCluster)).To(BeTrue())
		})
	})

	Describe("#mutatingAdmissionPolicyAPIVersion", func() {
		var testCluster *extensionscontroller.Cluster

		BeforeEach(func() {
			testCluster = &extensionscontroller.Cluster{
				Shoot: &gardencorev1beta1.Shoot{
					Spec: gardencorev1beta1.ShootSpec{
						Kubernetes: gardencorev1beta1.Kubernetes{
							Version: "1.33.0",
						},
					},
				},
			}
		})

		It("should return v1alpha1 if no RuntimeConfig is set (< 1.34)", func() {
			Expect(mutatingAdmissionPolicyAPIVersion(testCluster)).To(Equal("v1alpha1"))
		})

		It("should return v1alpha1 if only v1alpha1 is in RuntimeConfig (< 1.34)", func() {
			testCluster.Shoot.Spec.Kubernetes.KubeAPIServer = &gardencorev1beta1.KubeAPIServerConfig{
				RuntimeConfig: map[string]bool{"admissionregistration.k8s.io/v1alpha1": true},
			}
			Expect(mutatingAdmissionPolicyAPIVersion(testCluster)).To(Equal("v1alpha1"))
		})

		It("should return v1alpha1 if v1beta1 is in RuntimeConfig (< 1.34, v1beta1 not supported)", func() {
			testCluster.Shoot.Spec.Kubernetes.KubeAPIServer = &gardencorev1beta1.KubeAPIServerConfig{
				RuntimeConfig: map[string]bool{"admissionregistration.k8s.io/v1beta1": true},
			}
			Expect(mutatingAdmissionPolicyAPIVersion(testCluster)).To(Equal("v1alpha1"))
		})

		It("should return v1alpha1 if both v1alpha1 and v1beta1 are in RuntimeConfig (< 1.34)", func() {
			testCluster.Shoot.Spec.Kubernetes.KubeAPIServer = &gardencorev1beta1.KubeAPIServerConfig{
				RuntimeConfig: map[string]bool{
					"admissionregistration.k8s.io/v1alpha1": true,
					"admissionregistration.k8s.io/v1beta1":  true,
				},
			}
			Expect(mutatingAdmissionPolicyAPIVersion(testCluster)).To(Equal("v1alpha1"))
		})

		It("should return v1alpha1 if v1beta1 is explicitly disabled in RuntimeConfig (< 1.34)", func() {
			testCluster.Shoot.Spec.Kubernetes.KubeAPIServer = &gardencorev1beta1.KubeAPIServerConfig{
				RuntimeConfig: map[string]bool{
					"admissionregistration.k8s.io/v1alpha1": true,
					"admissionregistration.k8s.io/v1beta1":  false,
				},
			}
			Expect(mutatingAdmissionPolicyAPIVersion(testCluster)).To(Equal("v1alpha1"))
		})

		It("should return v1beta1 for K8s >= 1.34 (beta)", func() {
			testCluster.Shoot.Spec.Kubernetes.Version = "1.34.0"
			Expect(mutatingAdmissionPolicyAPIVersion(testCluster)).To(Equal("v1beta1"))
		})

		It("should return v1beta1 for K8s 1.35 (beta)", func() {
			testCluster.Shoot.Spec.Kubernetes.Version = "1.35.0"
			Expect(mutatingAdmissionPolicyAPIVersion(testCluster)).To(Equal("v1beta1"))
		})

		It("should return v1 for K8s >= 1.36 (GA)", func() {
			testCluster.Shoot.Spec.Kubernetes.Version = "1.36.0"
			Expect(mutatingAdmissionPolicyAPIVersion(testCluster)).To(Equal("v1"))
		})

		It("should return v1 for K8s 1.36 even if v1beta1 is in RuntimeConfig", func() {
			testCluster.Shoot.Spec.Kubernetes.Version = "1.36.2"
			testCluster.Shoot.Spec.Kubernetes.KubeAPIServer = &gardencorev1beta1.KubeAPIServerConfig{
				RuntimeConfig: map[string]bool{"admissionregistration.k8s.io/v1beta1": true},
			}
			Expect(mutatingAdmissionPolicyAPIVersion(testCluster)).To(Equal("v1"))
		})

		It("should return v1 for K8s versions higher than 1.36", func() {
			testCluster.Shoot.Spec.Kubernetes.Version = "1.38.0"
			Expect(mutatingAdmissionPolicyAPIVersion(testCluster)).To(Equal("v1"))
		})
	})

	Describe("#getUserAgentHeaders", func() {
		var (
			vp      *valuesProvider
			cluster *extensionscontroller.Cluster
		)

		BeforeEach(func() {
			vp = &valuesProvider{}
			cluster = &extensionscontroller.Cluster{
				Shoot: &gardencorev1beta1.Shoot{
					Status: gardencorev1beta1.ShootStatus{
						TechnicalID: technicalID,
					},
				},
			}
		})

		It("should append sanitized domain and tenant followed by the technical ID", func() {
			creds := &openstack.Credentials{DomainName: "my-domain", TenantName: "my-tenant"}
			Expect(vp.getUserAgentHeaders(creds, cluster)).To(Equal([]string{"my-domain", "my-tenant", technicalID}))
		})

		It("should omit empty credential fields", func() {
			creds := &openstack.Credentials{DomainName: "my-domain"}
			Expect(vp.getUserAgentHeaders(creds, cluster)).To(Equal([]string{"my-domain", technicalID}))
		})

		It("should omit a credential field that sanitizes down to an empty string", func() {
			creds := &openstack.Credentials{DomainName: "my-domain", TenantName: "新/租户"}
			Expect(vp.getUserAgentHeaders(creds, cluster)).To(Equal([]string{"my-domain", technicalID}))
		})

		It("should handle nil credentials", func() {
			Expect(vp.getUserAgentHeaders(nil, cluster)).To(Equal([]string{technicalID}))
		})
	})

	Describe("#sanitizeUserAgentHeader", func() {
		It("should keep alphanumerics and -_.", func() {
			Expect(sanitizeUserAgentHeader("my-domain_1.0")).To(Equal("my-domain_1.0"))
		})

		It("should strip whitespace, newlines and other unsafe characters", func() {
			Expect(sanitizeUserAgentHeader("ev\nil: true /bad")).To(Equal("eviltruebad"))
		})

		It("should strip non-ASCII runes", func() {
			Expect(sanitizeUserAgentHeader("租户")).To(Equal(""))
		})
	})

	Describe("#gcfgEscape", func() {
		It("should pass through values with no special characters", func() {
			Expect(gcfgEscape("simple-value_123")).To(Equal("simple-value_123"))
		})

		It("should escape a single backslash to double backslash", func() {
			Expect(gcfgEscape(`secret\nvalue`)).To(Equal(`secret\\nvalue`))
		})

		It("should escape a trailing backslash", func() {
			Expect(gcfgEscape(`trailing\`)).To(Equal(`trailing\\`))
		})

		It("should escape double-quote to backslash-quote", func() {
			Expect(gcfgEscape(`pass"word`)).To(Equal(`pass\"word`))
		})

		It("should escape both backslash and double-quote", func() {
			Expect(gcfgEscape(`p\a"ss`)).To(Equal(`p\\a\"ss`))
		})

		It("should escape backslash before double-quote correctly (backslash first)", func() {
			// Input: \" (backslash then double-quote)
			// Expected: \\\" (escaped backslash then escaped double-quote)
			Expect(gcfgEscape(`\"`)).To(Equal(`\\\"`))
		})

		It("should allow interior spaces unchanged", func() {
			Expect(gcfgEscape("Default Domain")).To(Equal("Default Domain"))
		})

		// Round-trip tests: gcfgEscape produces output that, when embedded inside
		// double-quotes and parsed by a gcfg-compatible reader, reproduces the original.
		// gcfg uses the same escape sequences as Go interpreted string literals.
		DescribeTable("round-trip: unescape(gcfgEscape(v)) == v",
			func(original string) {
				escaped := gcfgEscape(original)
				// simulate gcfg parsing: interpret the escape sequences Go uses
				unescaped := strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(escaped)
				Expect(unescaped).To(Equal(original), "round-trip failed for %q", original)
			},
			Entry("plain value", "simple"),
			Entry("backslash-n literal", `secret\nvalue`),
			Entry("trailing backslash", `trailing\`),
			Entry("password with double-quote", `p@ss"word`),
			Entry("backslash and double-quote combined", `p\a"ss`),
			Entry("backslash followed by double-quote", `\"`),
			Entry("interior spaces (Keystone domain)", "Default Domain"),
			Entry("auth URL with double-quote", `https://keystone.example.com/"v3"`),
			Entry("multiple backslashes", `\\double\\`),
			Entry("floating subnet name with backslash", `public\q`),
			Entry("floating subnet tags with backslash-n", `tag\nvalue`),
			Entry("lb provider name with double-quote", `my"provider`),
		)
	})
})

func encode(obj runtime.Object) []byte {
	data, _ := json.Marshal(obj)
	return data
}
