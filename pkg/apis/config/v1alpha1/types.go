// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	healthcheckconfigv1alpha1 "github.com/gardener/gardener/extensions/pkg/apis/config/v1alpha1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	componentbaseconfigv1alpha1 "k8s.io/component-base/config/v1alpha1"
)

// +genclient
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// ControllerConfiguration defines the configuration for the OpenStack provider.
type ControllerConfiguration struct {
	metav1.TypeMeta `json:",inline"`

	// ClientConnection specifies the kubeconfig file and client connection
	// settings for the proxy server to use when communicating with the apiserver.
	// +optional
	ClientConnection *componentbaseconfigv1alpha1.ClientConnectionConfiguration `json:"clientConnection,omitempty"`
	// ETCD is the etcd configuration.
	ETCD ETCD `json:"etcd"`
	// HealthCheckConfig is the config for the health check controller
	// +optional
	HealthCheckConfig *healthcheckconfigv1alpha1.HealthCheckConfig `json:"healthCheckConfig,omitempty"`
	// BastionConfig the config for the Bastion
	// +optional
	// Deprecated: Configuring the bastion will be done via CloudProfile in future
	BastionConfig *BastionConfig `json:"bastionConfig,omitempty"`
	// Profiling holds configuration for profiling and debugging related features.
	// This configuration is meant for debugging purposes only
	// and should be used in production with caution
	// as pprof can expose sensitive information and impact performance.
	// +optional
	Profiling *ProfilingConfiguration `json:"profiling,omitempty"`
}

// ProfilingConfiguration contains debugging and profiling configuration.
type ProfilingConfiguration struct {
	// PprofBindAddress is the TCP address that the controller should bind to for serving pprof.
	// +optional
	PprofBindAddress *string `json:"pprofBindAddress,omitempty"`
	// EnableContentionProfiling enables block profiling, if PprofBindAddress is set.
	// +optional
	EnableContentionProfiling *bool `json:"enableContentionProfiling,omitempty"`
	// CloudControllerManager holds the profiling configuration of the cloud-controller-manager
	// deployed for shoot clusters. Profiling is disabled by default.
	// +optional
	CloudControllerManager *CloudControllerManagerProfilingConfiguration `json:"cloudControllerManager,omitempty"`
}

// CloudControllerManagerProfilingConfiguration contains the profiling configuration of the cloud-controller-manager.
type CloudControllerManagerProfilingConfiguration struct {
	// Enabled enables profiling via the web interface of the cloud-controller-manager.
	// +optional
	Enabled *bool `json:"enabled,omitempty"`
	// EnableContentionProfiling enables block profiling, if Enabled is true.
	// +optional
	EnableContentionProfiling *bool `json:"enableContentionProfiling,omitempty"`
}

// ETCD is an etcd configuration.
type ETCD struct {
	// ETCDStorage is the etcd storage configuration.
	Storage ETCDStorage `json:"storage"`
	// Optional storage config for etcd events.
	Events *ETCDStorage `json:"events,omitempty"`
	// ETCDBackup is the etcd backup configuration.
	Backup ETCDBackup `json:"backup"`
}

// ETCDStorage is an etcd storage configuration.
type ETCDStorage struct {
	// ClassName is the name of the storage class used in etcd-main volume claims.
	// +optional
	ClassName *string `json:"className,omitempty"`
	// Capacity is the storage capacity used in etcd-main volume claims.
	// +optional
	Capacity *resource.Quantity `json:"capacity,omitempty"`
}

// ETCDBackup is an etcd backup configuration.
type ETCDBackup struct {
	// Schedule is the etcd backup schedule.
	// +optional
	Schedule *string `json:"schedule,omitempty"`
}

// BastionConfig is the config for the Bastion
// Deprecated: Configuring the bastion will be done via CloudProfile in future
type BastionConfig struct {
	// ImageRef is the openstack image reference (name or id)
	ImageRef string `json:"imageRef,omitempty"`
	// FlavorRef is the openstack flavorRef reference
	FlavorRef string `json:"flavorRef,omitempty"`
}
