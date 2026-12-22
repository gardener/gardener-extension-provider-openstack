// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package openstack

import (
	"regexp"
	"strings"
)

const (
	// ServerTagClusterPrefix is the prefix of the server metadata key which machine-controller-manager-provider-openstack
	// uses to identify the servers belonging to a cluster. The full key is ServerTagClusterPrefix + <technical ID>.
	ServerTagClusterPrefix = "kubernetes.io-cluster-"
	// ServerTagRolePrefix is the prefix of the server metadata key which machine-controller-manager-provider-openstack
	// uses to identify the role of a server. The full key set for worker nodes is ServerTagRoleNode.
	ServerTagRolePrefix = "kubernetes.io-role-"
	// ServerTagRoleNode is the server metadata key identifying worker nodes.
	ServerTagRoleNode = ServerTagRolePrefix + "node"
)

var notAllowedServerTagKeyChars = regexp.MustCompile(`[^a-zA-Z0-9-_:. ]`)

// NormalizeServerTagKey replaces all characters which are not allowed in OpenStack server metadata keys
// (e.g. "/" which is common in Kubernetes label keys) with "-".
func NormalizeServerTagKey(key string) string {
	return notAllowedServerTagKeyChars.ReplaceAllLiteralString(key, "-")
}

// ServerTagCluster returns the server metadata key which marks a server as owned by the cluster with the given technical ID.
func ServerTagCluster(technicalID string) string {
	return ServerTagClusterPrefix + technicalID
}

// IsReservedServerTagKey reports whether the given key, after normalization, would be interpreted by
// machine-controller-manager-provider-openstack as a cluster ownership or node role tag. Such keys must only be
// set by the extension itself, otherwise a user could claim ownership of servers of another cluster sharing the
// same OpenStack project.
// The check intentionally uses substring matching (and not prefix matching) as the provider matches these keys
// via strings.Contains.
func IsReservedServerTagKey(key string) bool {
	normalized := NormalizeServerTagKey(key)
	return strings.Contains(normalized, ServerTagClusterPrefix) || strings.Contains(normalized, ServerTagRolePrefix)
}
