// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package bastion

import (
	"fmt"
	"slices"
	"strings"

	"github.com/gophercloud/gophercloud/v2/openstack/compute/v2/servers"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/extensions/layer3/floatingips"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/ports"
	"k8s.io/utils/net"
)

// bastionPortForReconcile validates an existing VM port, before and after provisioning:
//   - The port belongs to the instance, has a compute owner, uses the bastion SG,
//     belongs to the instance's project, and is on the shoot network.
//   - Existing FIP association: validate the port identified by fip.PortID and
//     require fip.FixedIP to be one of its IPv4 fixed addresses. Other ports and
//     addresses are allowed because the association already identifies both.
//   - New FIP association: require exactly one eligible port with exactly one
//     IPv4 fixed address, so neither choice is ambiguous. The association request
//     supplies only the port ID, leaving fixed-address selection to Neutron.
//
// Fixed-IP subnet IDs are not checked; any subnet in the shoot network is allowed.
// The caller checks readiness before association. This function creates no ports.
func bastionPortForReconcile(instancePorts []ports.Port, instance servers.Server, securityGroupID, networkID string, fip *floatingips.FloatingIP) (ports.Port, error) {
	if networkID == "" {
		return ports.Port{}, fmt.Errorf("shoot network ID must be known")
	}
	if fip == nil || fip.PortID == "" {
		return selectNewFIPPort(instancePorts, instance, securityGroupID, networkID)
	}
	port, err := associatedBastionPort(instancePorts, instance, securityGroupID, *fip)
	if err != nil {
		return ports.Port{}, err
	}
	if port.NetworkID != networkID {
		return ports.Port{}, fmt.Errorf("bastion port %q belongs to network %q, expected %q", port.ID, port.NetworkID, networkID)
	}
	return port, nil
}

// An existing FIP association identifies the port to validate, even on a
// multi-port VM. Never fall back to another port when that port is missing or
// fails validation.
func associatedBastionPort(instancePorts []ports.Port, instance servers.Server, securityGroupID string, fip floatingips.FloatingIP) (ports.Port, error) {
	var targets []ports.Port
	for _, port := range instancePorts {
		if port.ID == fip.PortID {
			targets = append(targets, port)
		}
	}
	if fip.PortID == "" || len(targets) != 1 {
		return ports.Port{}, fmt.Errorf("cannot validate association of floating IP %q: expected exactly one port with ID %q on bastion instance %q, found %d", fip.ID, fip.PortID, instance.ID, len(targets))
	}
	port := targets[0]
	if err := validatePortAttachment(port, instance.ID, securityGroupID); err != nil {
		return ports.Port{}, err
	}
	if err := validateProject("port", port.ID, port.TenantID, port.ProjectID, instance.TenantID); err != nil {
		return ports.Port{}, err
	}
	if !slices.ContainsFunc(port.FixedIPs, func(ip ports.IP) bool {
		return net.IsIPv4String(ip.IPAddress) && ip.IPAddress == fip.FixedIP
	}) {
		return ports.Port{}, fmt.Errorf("floating IP %q is not associated with the intended bastion port and fixed IP", fip.ID)
	}
	return port, nil
}

func selectNewFIPPort(instancePorts []ports.Port, instance servers.Server, securityGroupID, networkID string) (ports.Port, error) {
	var networkPorts []ports.Port
	for _, port := range instancePorts {
		if port.NetworkID == networkID {
			networkPorts = append(networkPorts, port)
		}
	}
	candidates, err := matchingBastionPorts(networkPorts, instance, securityGroupID)
	if err != nil {
		return ports.Port{}, err
	}
	candidates = slices.DeleteFunc(candidates, func(port ports.Port) bool { return ipv4FixedIPCount(port) == 0 })
	if len(candidates) != 1 {
		return ports.Port{}, fmt.Errorf("expected one bastion port for instance %q on the expected network and security group, got %d", instance.ID, len(candidates))
	}
	port := candidates[0]
	// Neutron chooses the fixed IP when associating by port alone. Existing
	// associations already identify theirs, but a new one must be unambiguous.
	if count := ipv4FixedIPCount(port); count != 1 {
		return ports.Port{}, fmt.Errorf("bastion port %q has %d IPv4 fixed IPs; exactly one is required for a new floating IP association", port.ID, count)
	}
	return port, nil
}

// After the FIP association is gone, cleanup needs relationship evidence, not a
// unique target for a new association. Multiple matching ports are acceptable.
func validatePortsForDeletion(instancePorts []ports.Port, instance servers.Server, securityGroupID string) error {
	candidates, err := matchingBastionPorts(instancePorts, instance, securityGroupID)
	if err != nil {
		return err
	}
	if len(candidates) == 0 {
		return fmt.Errorf("no bastion port for instance %q matches the expected security group and project", instance.ID)
	}
	return nil
}

func matchingBastionPorts(instancePorts []ports.Port, instance servers.Server, securityGroupID string) ([]ports.Port, error) {
	var candidates []ports.Port
	for _, port := range instancePorts {
		if err := validatePortAttachment(port, instance.ID, securityGroupID); err != nil {
			continue
		}
		// A structurally matching port with inconsistent ownership is an error,
		// not a candidate to silently discard in favor of another port.
		if err := validateProject("port", port.ID, port.TenantID, port.ProjectID, instance.TenantID); err != nil {
			return nil, err
		}
		candidates = append(candidates, port)
	}
	return candidates, nil
}

func validatePortAttachment(port ports.Port, instanceID, securityGroupID string) error {
	if port.DeviceID != instanceID {
		return fmt.Errorf("port %q belongs to instance %q, expected %q", port.ID, port.DeviceID, instanceID)
	}
	if !strings.HasPrefix(port.DeviceOwner, "compute:") {
		return fmt.Errorf("port %q has non-compute device owner %q", port.ID, port.DeviceOwner)
	}
	if securityGroupID == "" || !slices.Contains(port.SecurityGroups, securityGroupID) {
		return fmt.Errorf("port %q does not use bastion security group %q", port.ID, securityGroupID)
	}
	return nil
}

func ipv4FixedIPCount(port ports.Port) int {
	var count int
	for _, ip := range port.FixedIPs {
		if net.IsIPv4String(ip.IPAddress) {
			count++
		}
	}
	return count
}
