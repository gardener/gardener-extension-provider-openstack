// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package bastion

import (
	"context"
	"fmt"
	"regexp"
	"slices"

	"github.com/gophercloud/gophercloud/v2/openstack/compute/v2/servers"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/extensions/layer3/floatingips"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/extensions/security/groups"

	openstackapi "github.com/gardener/gardener-extension-provider-openstack/pkg/apis/openstack"
	openstackclient "github.com/gardener/gardener-extension-provider-openstack/pkg/openstack/client"
)

type bastionResources struct {
	instance      *servers.Server
	securityGroup *groups.SecGroup
	floatingIP    *floatingips.FloatingIP
}

// discoverBastionResources checks resource identity:
//   - Exact instance/SG names and FIP description; at most one match per resource.
//   - Nonempty resource IDs and ownership matching the authenticated project.
//   - SG description matching the expected SG name.
//
// Missing resources are allowed. Callers must validate relationships before mutations.
func discoverBastionResources(ctx context.Context, compute openstackclient.Compute, networking openstackclient.Networking, opts BaseOptions) (bastionResources, error) {
	var resources bastionResources
	var err error
	resources.instance, err = findBastionInstance(ctx, compute, opts)
	if err != nil {
		return resources, err
	}
	resources.securityGroup, err = findBastionSecurityGroup(ctx, networking, opts)
	if err != nil {
		return resources, err
	}
	resources.floatingIP, err = findBastionFloatingIP(ctx, networking, opts)
	if err != nil {
		return resources, err
	}
	return resources, nil
}

func findBastionInstance(ctx context.Context, client openstackclient.Compute, opts BaseOptions) (*servers.Server, error) {
	instances, err := client.FindServersByName(ctx, "^"+regexp.QuoteMeta(opts.BastionInstanceName)+"$")
	if err != nil {
		return nil, err
	}
	instances = slices.DeleteFunc(instances, func(instance servers.Server) bool {
		return instance.Name != opts.BastionInstanceName
	})
	if len(instances) > 1 {
		return nil, fmt.Errorf("found %d bastion instances with exact name %q, expected at most one", len(instances), opts.BastionInstanceName)
	}
	if len(instances) == 0 {
		return nil, nil
	}
	instance := &instances[0]
	if err := validateProject("instance", instance.ID, instance.TenantID, "", opts.ProjectID); err != nil {
		return nil, err
	}
	return instance, nil
}

func findBastionSecurityGroup(ctx context.Context, client openstackclient.Networking, opts BaseOptions) (*groups.SecGroup, error) {
	securityGroups, err := client.GetSecurityGroupByName(ctx, opts.SecurityGroupName)
	if err != nil {
		return nil, err
	}
	securityGroups = slices.DeleteFunc(securityGroups, func(group groups.SecGroup) bool { return group.Name != opts.SecurityGroupName })
	if len(securityGroups) > 1 {
		return nil, fmt.Errorf("found %d security groups with exact name %q, expected at most one", len(securityGroups), opts.SecurityGroupName)
	}
	if len(securityGroups) == 0 {
		return nil, nil
	}
	group := &securityGroups[0]
	if err := validateProject("security group", group.ID, group.TenantID, group.ProjectID, opts.ProjectID); err != nil {
		return nil, err
	}
	if group.Description != opts.SecurityGroupName {
		return nil, fmt.Errorf(
			"security group %q has description %q, expected %q",
			group.ID, group.Description, opts.SecurityGroupName,
		)
	}
	return group, nil
}

func findBastionFloatingIP(ctx context.Context, client openstackclient.Networking, opts BaseOptions) (*floatingips.FloatingIP, error) {
	fips, err := client.GetFipByName(ctx, opts.BastionInstanceName)
	if err != nil {
		return nil, err
	}
	fips = slices.DeleteFunc(fips, func(fip floatingips.FloatingIP) bool { return fip.Description != opts.BastionInstanceName })
	if len(fips) > 1 {
		return nil, fmt.Errorf("found %d floating IPs with exact description %q, expected at most one", len(fips), opts.BastionInstanceName)
	}
	if len(fips) == 0 {
		return nil, nil
	}
	fip := &fips[0]
	if err := validateProject("floating IP", fip.ID, fip.TenantID, fip.ProjectID, opts.ProjectID); err != nil {
		return nil, err
	}
	return fip, nil
}

// validateProject requires nonempty resource and authenticated project IDs. At least
// one ownership field (tenantID or projectID) must exist, and every populated
// ownership field must match the authenticated project.
func validateProject(kind, id, tenantID, projectID, expected string) error {
	if id == "" || expected == "" || (tenantID == "" && projectID == "") ||
		(tenantID != "" && tenantID != expected) || (projectID != "" && projectID != expected) {
		return fmt.Errorf("cannot verify that %s %q belongs to the authenticated project %q: resource ID or project ownership is missing or inconsistent", kind, id, expected)
	}
	return nil
}

// validateForReconcile checks discovered resources before provisioning:
//   - The shoot network is known; any existing FIP uses the shoot's floating pool.
//   - Without an instance, any existing FIP must be detached (not associated with a
//     port and therefore not with an instance).
//   - With an instance, the bastion SG exists and bastionPortForReconcile accepts
//     the port associated with the FIP or finds an unambiguous port for a new association.
//
// This is preflight validation only. Ports are fetched and validated again after
// provisioning, when the selected port is used and readiness is checked.
func (r bastionResources) validateForReconcile(ctx context.Context, client openstackclient.Networking, infraStatus *openstackapi.InfrastructureStatus) error {
	if infraStatus == nil {
		return fmt.Errorf("infrastructure status is required for bastion reconciliation")
	}
	if infraStatus.Networks.ID == "" {
		return fmt.Errorf("shoot network ID must be known")
	}
	if r.floatingIP != nil {
		expected := infraStatus.Networks.FloatingPool.ID
		if expected == "" {
			return fmt.Errorf("shoot floating network ID must be known")
		}
		if r.floatingIP.FloatingNetworkID != expected {
			return fmt.Errorf(
				"floating IP %q belongs to floating network %q, expected %q",
				r.floatingIP.ID, r.floatingIP.FloatingNetworkID, expected,
			)
		}
	}
	if r.instance == nil {
		return r.validateAbsentInstance()
	}
	if r.securityGroup == nil {
		return fmt.Errorf("instance %q exists without the bastion security group", r.instance.ID)
	}
	instancePorts, err := client.GetInstancePorts(ctx, r.instance.ID)
	if err != nil {
		return err
	}
	_, err = bastionPortForReconcile(instancePorts, *r.instance, r.securityGroup.ID, infraStatus.Networks.ID, r.floatingIP)
	return err
}

// validateForDeletion checks only surviving relationships:
//   - Without an instance, any remaining FIP must be detached.
//   - An instance without ports is allowed if no FIP association remains.
//   - Otherwise, the bastion SG must exist. An associated FIP must reference a
//     valid instance port and IPv4 fixed IP; without an association, at least one
//     port must match the instance, compute owner, SG, project, and have an IPv4 IP.
//
// No infrastructure-network or readiness checks: interrupted cleanup and failed
// VMs must remain deletable. Multiple matching ports/IPs are allowed.
func (r bastionResources) validateForDeletion(ctx context.Context, client openstackclient.Networking) error {
	if r.instance == nil {
		return r.validateAbsentInstance()
	}
	instancePorts, err := client.GetInstancePorts(ctx, r.instance.ID)
	if err != nil {
		return err
	}
	if len(instancePorts) == 0 && (r.floatingIP == nil || r.floatingIP.PortID == "") {
		return nil
	}
	if r.securityGroup == nil {
		return fmt.Errorf("instance %q cannot be validated without the bastion security group while ports or an associated floating IP remain", r.instance.ID)
	}
	if r.floatingIP != nil && r.floatingIP.PortID != "" {
		_, err := associatedBastionPort(instancePorts, *r.instance, r.securityGroup.ID, *r.floatingIP)
		return err
	}
	return validatePortsForDeletion(instancePorts, *r.instance, r.securityGroup.ID)
}

func (r bastionResources) validateAbsentInstance() error {
	if r.floatingIP != nil && r.floatingIP.PortID != "" {
		return fmt.Errorf("floating IP %q is associated with a port but no matching bastion instance was found", r.floatingIP.ID)
	}
	return nil
}
