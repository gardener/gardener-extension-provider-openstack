// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package bastion

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gardener/gardener/extensions/pkg/controller"
	"github.com/gardener/gardener/extensions/pkg/util"
	extensionsv1alpha1 "github.com/gardener/gardener/pkg/apis/extensions/v1alpha1"
	ctrlerror "github.com/gardener/gardener/pkg/controllerutils/reconciler"
	"github.com/go-logr/logr"
	"github.com/gophercloud/gophercloud/v2/openstack/compute/v2/servers"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/extensions/layer3/floatingips"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/extensions/security/groups"

	"github.com/gardener/gardener-extension-provider-openstack/pkg/apis/openstack/helper"
	"github.com/gardener/gardener-extension-provider-openstack/pkg/openstack"
	openstackclient "github.com/gardener/gardener-extension-provider-openstack/pkg/openstack/client"
)

func (a *actuator) Delete(ctx context.Context, log logr.Logger, bastion *extensionsv1alpha1.Bastion, cluster *controller.Cluster) error {
	opts, err := NewBaseOpts(bastion, cluster, log)
	if err != nil {
		return err
	}

	credentials, err := openstack.GetCredentials(ctx, a.client, opts.SecretReference, false)
	if err != nil {
		return fmt.Errorf("could not get Openstack credentials: %w", err)
	}

	openstackClientFactory, err := a.openstackClientFactory.NewFactory(ctx, credentials)
	if err != nil {
		return util.DetermineError(fmt.Errorf("could not create openstack client factory: %w", err), helper.KnownCodes)
	}

	computeClient, err := openstackClientFactory.Compute()
	if err != nil {
		return util.DetermineError(err, helper.KnownCodes)
	}

	networkingClient, err := openstackClientFactory.Networking()
	if err != nil {
		return util.DetermineError(err, helper.KnownCodes)
	}

	opts.ProjectID, err = openstackClientFactory.ProjectID()
	if err != nil {
		return err
	}

	resources, err := discoverBastionResources(ctx, computeClient, networkingClient, opts)
	if err != nil {
		return util.DetermineError(err, helper.KnownCodes)
	}
	if err := resources.validateForDeletion(ctx, networkingClient); err != nil {
		return util.DetermineError(err, helper.KnownCodes)
	}

	// Remove the FIP first while its association can still be validated against
	// the instance. Subsequent retries may find the instance already deleted.
	if resources.floatingIP != nil {
		log.Info("Deleting bastion floating IP", "id", resources.floatingIP.ID)
	}
	err = removePublicIPAddress(ctx, networkingClient, resources.floatingIP)
	if err != nil {
		return util.DetermineError(fmt.Errorf("failed to remove public ip address: %w", err), helper.KnownCodes)
	}

	if resources.instance != nil {
		log.Info("Deleting bastion instance", "id", resources.instance.ID)
	}
	err = removeBastionInstance(ctx, computeClient, resources.instance)
	if err != nil {
		return util.DetermineError(fmt.Errorf("failed to remove bastion instance: %w", err), helper.KnownCodes)
	}

	if resources.instance != nil {
		instance, err := computeClient.GetServer(ctx, resources.instance.ID)
		if err != nil {
			return util.DetermineError(fmt.Errorf("failed to check for bastion instance: %w", err), helper.KnownCodes)
		}
		if instance != nil {
			return &ctrlerror.RequeueAfterError{
				RequeueAfter: 10 * time.Second,
				Cause:        errors.New("bastion instance is still deleting"),
			}
		}
	}

	// The ssh ingress rule for the bastion in the worker node security group was also deleted once the bastion security group was removed. Therefore, there's no need to manage its deletion.
	if resources.securityGroup != nil {
		log.Info("Deleting bastion security group", "id", resources.securityGroup.ID)
	}
	return util.DetermineError(removeSecurityGroup(ctx, networkingClient, resources.securityGroup), helper.KnownCodes)
}

func (a *actuator) ForceDelete(_ context.Context, _ logr.Logger, _ *extensionsv1alpha1.Bastion, _ *controller.Cluster) error {
	return nil
}

func removeBastionInstance(ctx context.Context, client openstackclient.Compute, instance *servers.Server) error {
	if instance == nil {
		return nil
	}
	if err := openstackclient.IgnoreNotFoundError(deleteBastionInstance(ctx, client, instance.ID)); err != nil {
		return fmt.Errorf("failed to terminate bastion instance: %w", err)
	}
	return nil
}

func removePublicIPAddress(ctx context.Context, client openstackclient.Networking, fip *floatingips.FloatingIP) error {
	if fip == nil {
		return nil
	}
	if err := openstackclient.IgnoreNotFoundError(client.DeleteFloatingIP(ctx, fip.ID)); err != nil {
		return fmt.Errorf("failed to terminate bastion Public IP: %w", err)
	}
	return nil
}

func removeSecurityGroup(ctx context.Context, client openstackclient.Networking, group *groups.SecGroup) error {
	if group == nil {
		return nil
	}
	return openstackclient.IgnoreNotFoundError(client.DeleteSecurityGroup(ctx, group.ID))
}
