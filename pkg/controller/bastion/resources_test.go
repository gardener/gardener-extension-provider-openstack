// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package bastion

import (
	"context"
	"errors"
	"net/http"

	"github.com/gardener/gardener/extensions/pkg/controller"
	extensionsv1alpha1 "github.com/gardener/gardener/pkg/apis/extensions/v1alpha1"
	"github.com/gophercloud/gophercloud/v2"
	"github.com/gophercloud/gophercloud/v2/openstack/compute/v2/servers"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/extensions/layer3/floatingips"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/extensions/layer3/routers"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/extensions/security/groups"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/extensions/security/rules"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/ports"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"go.uber.org/mock/gomock"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	openstackapi "github.com/gardener/gardener-extension-provider-openstack/pkg/apis/openstack"
	openstackv1alpha1 "github.com/gardener/gardener-extension-provider-openstack/pkg/apis/openstack/v1alpha1"
	mockclient "github.com/gardener/gardener-extension-provider-openstack/pkg/openstack/client/mocks"
)

var _ = Describe("Bastion resource discovery and associations", func() {
	var (
		ctx        context.Context
		compute    *mockclient.MockCompute
		networking *mockclient.MockNetworking
		opts       Options
		instance   servers.Server
		group      groups.SecGroup
		fip        floatingips.FloatingIP
		port       ports.Port
		infra      *openstackapi.InfrastructureStatus
	)
	BeforeEach(func() {
		ctx = context.Background()
		ctrl := gomock.NewController(GinkgoT())
		compute = mockclient.NewMockCompute(ctrl)
		networking = mockclient.NewMockNetworking(ctrl)
		opts = Options{BaseOptions: BaseOptions{BastionInstanceName: "bastion.name", SecurityGroupName: "bastion-sg", ProjectID: "project", Logr: logf.Log}, MachineType: "flavor", ImageID: "image"}
		instance = servers.Server{ID: "instance", Name: opts.BastionInstanceName, TenantID: "project", Status: "ACTIVE"}
		group = groups.SecGroup{ID: "sg", Name: opts.SecurityGroupName, Description: opts.SecurityGroupName, ProjectID: "project"}
		fip = floatingips.FloatingIP{ID: "fip", Description: opts.BastionInstanceName, ProjectID: "project", FloatingNetworkID: "external", FloatingIP: "203.0.113.1", Status: "ACTIVE"}
		port = ports.Port{ID: "port", DeviceID: instance.ID, DeviceOwner: "compute:nova", ProjectID: "project", NetworkID: "network", SecurityGroups: []string{group.ID}, Status: "ACTIVE", FixedIPs: []ports.IP{{SubnetID: "subnet", IPAddress: "10.0.0.2"}}}
		infra = &openstackapi.InfrastructureStatus{Networks: openstackapi.NetworkStatus{ID: "network", FloatingPool: openstackapi.FloatingPoolStatus{ID: "external"}, Subnets: []openstackapi.Subnet{{Purpose: openstackapi.PurposeNodes, ID: "subnet"}}}}
	})

	Describe("Discovery", func() {
		It("should escape and anchor Nova's regex and post-filter exact names", func() {
			compute.EXPECT().FindServersByName(ctx, `^bastion\.name$`).Return([]servers.Server{
				{ID: "substring", Name: "prefix-bastion.name-suffix"},
				{ID: "regex", Name: "bastionXname"}, instance,
			}, nil)
			match, err := findBastionInstance(ctx, compute, opts.BaseOptions)
			Expect(err).NotTo(HaveOccurred())
			Expect(match).To(Equal(&instance))
		})

		DescribeTable("should return nil when no exact instance matches", func(instances []servers.Server) {
			compute.EXPECT().FindServersByName(ctx, gomock.Any()).Return(instances, nil)
			match, err := findBastionInstance(ctx, compute, opts.BaseOptions)
			Expect(err).NotTo(HaveOccurred())
			Expect(match).To(BeNil())
		},
			Entry("nil results", []servers.Server(nil)),
			Entry("only nonmatching names", []servers.Server{{Name: "prefix-bastion.name-suffix"}, {Name: "bastionXname"}}),
		)

		DescribeTable("should propagate server listing failures rather than treating them as absence", func(err error) {
			compute.EXPECT().FindServersByName(ctx, gomock.Any()).Return(nil, err)
			_, actual := discoverBastionResources(ctx, compute, networking, opts.BaseOptions)
			Expect(actual).To(MatchError(err))
		},
			Entry("transport error", errors.New("connection failed")),
			Entry("not found from list endpoint", gophercloud.ErrUnexpectedResponseCode{Actual: http.StatusNotFound}),
		)

		It("should discover exact resource matches without inspecting port associations", func() {
			fip.PortID = "unrelated-port"
			compute.EXPECT().FindServersByName(ctx, gomock.Any()).Return([]servers.Server{instance}, nil)
			networking.EXPECT().GetSecurityGroupByName(ctx, opts.SecurityGroupName).Return([]groups.SecGroup{group}, nil)
			networking.EXPECT().GetFipByName(ctx, opts.BastionInstanceName).Return([]floatingips.FloatingIP{fip}, nil)
			resources, err := discoverBastionResources(ctx, compute, networking, opts.BaseOptions)
			Expect(err).NotTo(HaveOccurred())
			Expect(resources).To(Equal(bastionResources{instance: &instance, securityGroup: &group, floatingIP: &fip}))
		})

		DescribeTable("instance lookup should reject unverifiable project ownership", func(id, tenantID, expectedProject string) {
			instance.ID, instance.TenantID, opts.ProjectID = id, tenantID, expectedProject
			compute.EXPECT().FindServersByName(ctx, gomock.Any()).Return([]servers.Server{instance}, nil)
			match, err := findBastionInstance(ctx, compute, opts.BaseOptions)
			Expect(err).To(MatchError(ContainSubstring("authenticated project")))
			Expect(match).To(BeNil())
		},
			Entry("wrong project", "instance", "other", "project"),
			Entry("missing ownership", "instance", "", "project"),
			Entry("missing resource ID", "", "project", "project"),
			Entry("missing authenticated project", "instance", "project", ""),
		)

		DescribeTable("should reject invalid security group candidates", func(kind, message string) {
			candidates := []groups.SecGroup{group}
			switch kind {
			case "project":
				candidates[0].ProjectID = "other"
			case "description":
				candidates[0].Description = "unrelated"
			}
			networking.EXPECT().GetSecurityGroupByName(ctx, opts.SecurityGroupName).Return(candidates, nil)
			_, err := findBastionSecurityGroup(ctx, networking, opts.BaseOptions)
			Expect(err).To(MatchError(ContainSubstring(message)))
		},
			Entry("shared from another project", "project", `cannot verify that security group "sg" belongs to the authenticated project`),
			Entry("wrong description", "description", `security group "sg" has description "unrelated", expected "bastion-sg"`),
		)

		It("should reject a floating IP owned by another project", func() {
			fip.ProjectID = "other"
			networking.EXPECT().GetFipByName(ctx, opts.BastionInstanceName).Return([]floatingips.FloatingIP{fip}, nil)
			_, err := findBastionFloatingIP(ctx, networking, opts.BaseOptions)
			Expect(err).To(MatchError(ContainSubstring("authenticated project")))
		})

		It("should post-filter security groups and floating IPs by exact name and description", func() {
			otherGroup, otherFIP := group, fip
			otherGroup.Name, otherFIP.Description = "other", "other"
			networking.EXPECT().GetSecurityGroupByName(ctx, opts.SecurityGroupName).Return([]groups.SecGroup{otherGroup, group}, nil)
			actualGroup, err := findBastionSecurityGroup(ctx, networking, opts.BaseOptions)
			Expect(err).NotTo(HaveOccurred())
			Expect(actualGroup).To(Equal(&group))
			networking.EXPECT().GetFipByName(ctx, opts.BastionInstanceName).Return([]floatingips.FloatingIP{otherFIP, fip}, nil)
			actualFIP, err := findBastionFloatingIP(ctx, networking, opts.BaseOptions)
			Expect(err).NotTo(HaveOccurred())
			Expect(actualFIP).To(Equal(&fip))
		})

		DescribeTable("should propagate networking discovery errors", func(err error) {
			networking.EXPECT().GetSecurityGroupByName(ctx, opts.SecurityGroupName).Return(nil, err)
			_, actual := findBastionSecurityGroup(ctx, networking, opts.BaseOptions)
			Expect(actual).To(MatchError(err))
			networking.EXPECT().GetFipByName(ctx, opts.BastionInstanceName).Return(nil, err)
			_, actual = findBastionFloatingIP(ctx, networking, opts.BaseOptions)
			Expect(actual).To(MatchError(err))
		}, Entry("transport error", errors.New("connection failed")), Entry("not found", gophercloud.ErrUnexpectedResponseCode{Actual: http.StatusNotFound}))
	})

	Describe("Reconciliation validation", func() {
		It("should reject a floating IP from the wrong floating network", func() {
			fip.FloatingNetworkID = "other"
			resources := bastionResources{floatingIP: &fip}
			Expect(resources.validateForReconcile(ctx, networking, infra)).To(MatchError(`floating IP "fip" belongs to floating network "other", expected "external"`))
		})

		It("should report missing shoot floating network information separately", func() {
			infra.Networks.FloatingPool.ID = ""
			resources := bastionResources{floatingIP: &fip}
			Expect(resources.validateForReconcile(ctx, networking, infra)).To(MatchError("shoot floating network ID must be known"))
		})

		It("should reject an associated floating IP when the instance is absent", func() {
			fip.PortID = "other-port"
			resources := bastionResources{floatingIP: &fip}
			Expect(resources.validateForReconcile(ctx, networking, infra)).To(MatchError(ContainSubstring("no matching bastion instance")))
		})

		Describe("FIP port selection", func() {
			const noMatchingPortError = `expected one bastion port for instance "instance" on the expected network and security group, got 0`

			It("should reject an existing FIP association with duplicate entries for its port", func() {
				fip.PortID = port.ID
				_, err := associatedBastionPort([]ports.Port{port, port}, instance, group.ID, fip)
				Expect(err).To(MatchError(`cannot validate association of floating IP "fip": expected exactly one port with ID "port" on bastion instance "instance", found 2`))
			})

			DescribeTable("should reject a new FIP association when the only available port is unsuitable", func(kind, message string) {
				switch kind {
				case "network":
					port.NetworkID = "other"
				case "device":
					port.DeviceID = "other"
				case "owner":
					port.DeviceOwner = "network:router_interface"
				case "group":
					port.SecurityGroups = []string{"other"}
				case "project":
					port.ProjectID = "other"
				case "ipv6":
					port.FixedIPs[0].IPAddress = "2001:db8::1"
				}
				_, err := bastionPortForReconcile([]ports.Port{port}, instance, group.ID, infra.Networks.ID, nil)
				Expect(err).To(MatchError(ContainSubstring(message)))
			},
				Entry("wrong network", "network", noMatchingPortError),
				Entry("wrong device", "device", noMatchingPortError),
				Entry("non-compute owner", "owner", noMatchingPortError),
				Entry("wrong SG", "group", noMatchingPortError),
				Entry("wrong project", "project", `cannot verify that port "port" belongs to the authenticated project`),
				Entry("IPv6-only port", "ipv6", noMatchingPortError),
			)

			It("should allow a new FIP association with a bastion port on another subnet in the shoot network", func() {
				port.FixedIPs[0].SubnetID = "another-subnet-in-the-same-network"
				networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return([]ports.Port{port}, nil)
				networking.EXPECT().GetFloatingIP(ctx, floatingips.ListOpts{ID: fip.ID}).Return(fip, nil)
				networking.EXPECT().UpdateFIPWithPort(ctx, fip.ID, port.ID).Return(nil)
				Expect(ensureAssociateFIPWithInstance(ctx, networking, instance, fip, group.ID, infra.Networks.ID)).To(Succeed())
			})

			DescribeTable("should reject a new FIP association with ambiguous matching ports regardless of readiness", func(otherStatus string) {
				other := port
				other.ID, other.Status = "other-port", otherStatus
				_, err := bastionPortForReconcile([]ports.Port{other, port}, instance, group.ID, infra.Networks.ID, nil)
				Expect(err).To(MatchError(`expected one bastion port for instance "instance" on the expected network and security group, got 2`))
			}, Entry("both active", "ACTIVE"), Entry("one stopped", "DOWN"))

			DescribeTable("should validate an existing FIP association regardless of port list order", func(targetFirst bool) {
				other := port
				other.ID = "other-port"
				other.FixedIPs = []ports.IP{{SubnetID: "other-subnet", IPAddress: "10.0.1.2"}}
				fip.PortID, fip.FixedIP = port.ID, "10.0.0.2"
				instancePorts := []ports.Port{other, port}
				if targetFirst {
					instancePorts = []ports.Port{port, other}
				}
				networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return(instancePorts, nil)
				networking.EXPECT().GetFloatingIP(ctx, floatingips.ListOpts{ID: fip.ID}).Return(fip, nil)
				Expect(ensureAssociateFIPWithInstance(ctx, networking, instance, fip, group.ID, infra.Networks.ID)).To(Succeed())
			}, Entry("target first", true), Entry("target second", false))

			DescribeTable("should report why an existing FIP association's port is invalid without falling back to another port", func(invalid, message string) {
				other := port
				other.ID = "other-port"
				other.FixedIPs = []ports.IP{{SubnetID: "subnet", IPAddress: "10.0.0.3"}}
				fip.PortID, fip.FixedIP = port.ID, "10.0.0.2"
				switch invalid {
				case "missing":
					fip.PortID = "missing-port"
				case "network":
					port.NetworkID = "other-network"
				case "project":
					port.ProjectID = "other-project"
				case "group":
					port.SecurityGroups = []string{"other-group"}
				case "device":
					port.DeviceID = "other-instance"
				case "owner":
					port.DeviceOwner = "network:router_interface"
				case "fixed-ip":
					fip.FixedIP = "10.0.0.3"
				}
				networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return([]ports.Port{other, port}, nil)
				networking.EXPECT().GetFloatingIP(ctx, floatingips.ListOpts{ID: fip.ID}).Return(fip, nil)
				Expect(ensureAssociateFIPWithInstance(ctx, networking, instance, fip, group.ID, infra.Networks.ID)).To(MatchError(ContainSubstring(message)))
			},
				Entry("missing target", "missing", "cannot validate association of floating IP"),
				Entry("wrong network", "network", "belongs to network"),
				Entry("wrong project", "project", "authenticated project"),
				Entry("wrong security group", "group", "does not use bastion security group"),
				Entry("wrong VM", "device", "belongs to instance"),
				Entry("non-compute owner", "owner", "non-compute device owner"),
				Entry("fixed IP belongs to another port", "fixed-ip", "intended bastion port and fixed IP"),
			)

			DescribeTable("should validate an existing FIP association on a port with multiple IPv4 fixed IPs", func(fixedIP string, valid bool) {
				port.FixedIPs = append(port.FixedIPs, ports.IP{SubnetID: "other", IPAddress: "10.0.1.2"}, ports.IP{SubnetID: "ipv6", IPAddress: "2001:db8::1"})
				fip.PortID, fip.FixedIP = port.ID, fixedIP
				networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return([]ports.Port{port}, nil)
				networking.EXPECT().GetFloatingIP(ctx, floatingips.ListOpts{ID: fip.ID}).Return(fip, nil)
				err := ensureAssociateFIPWithInstance(ctx, networking, instance, fip, group.ID, infra.Networks.ID)
				if valid {
					Expect(err).NotTo(HaveOccurred())
				} else {
					Expect(err).To(MatchError(ContainSubstring("intended bastion port and fixed IP")))
				}
			}, Entry("first IPv4", "10.0.0.2", true), Entry("second IPv4 on another subnet", "10.0.1.2", true), Entry("unrelated IP", "10.0.2.2", false), Entry("IPv6 is not an IPv4 FIP target", "2001:db8::1", false))

			It("should allow a new FIP association with a dual-stack port with one IPv4 address", func() {
				port.FixedIPs = append(port.FixedIPs, ports.IP{SubnetID: "ipv6", IPAddress: "2001:db8::1"})
				networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return([]ports.Port{port}, nil)
				networking.EXPECT().GetFloatingIP(ctx, floatingips.ListOpts{ID: fip.ID}).Return(fip, nil)
				networking.EXPECT().UpdateFIPWithPort(ctx, fip.ID, port.ID).Return(nil)
				Expect(ensureAssociateFIPWithInstance(ctx, networking, instance, fip, group.ID, infra.Networks.ID)).To(Succeed())
			})

			It("should reject a new FIP association with inconsistent port ownership even when another port is valid", func() {
				other := port
				other.ID, other.ProjectID = "other-port", "other-project"
				_, err := bastionPortForReconcile([]ports.Port{port, other}, instance, group.ID, infra.Networks.ID, nil)
				Expect(err).To(MatchError(ContainSubstring("authenticated project")))
			})

		})

		It("should propagate port lookup errors", func() {
			lookupErr := errors.New("port lookup failed")
			resources := bastionResources{instance: &instance, securityGroup: &group}
			networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return(nil, lookupErr)
			Expect(resources.validateForReconcile(ctx, networking, infra)).To(MatchError(lookupErr))
		})

		It("should not require subnet information before creating an instance", func() {
			infra.Networks.Subnets = nil
			Expect((bastionResources{}).validateForReconcile(ctx, networking, infra)).To(Succeed())
		})

		It("should still require network information before creating an instance", func() {
			infra.Networks.ID = ""
			Expect((bastionResources{}).validateForReconcile(ctx, networking, infra)).To(MatchError("shoot network ID must be known"))
		})

		It("should require infrastructure status", func() {
			resources := bastionResources{instance: &instance, securityGroup: &group}
			Expect(resources.validateForReconcile(ctx, networking, nil)).To(MatchError("infrastructure status is required for bastion reconciliation"))
			_, err := bastionPortForReconcile([]ports.Port{port}, instance, group.ID, "", nil)
			Expect(err).To(MatchError("shoot network ID must be known"))
		})

		It("should require the bastion security group during reconciliation", func() {
			resources := bastionResources{instance: &instance}
			Expect(resources.validateForReconcile(ctx, networking, infra)).To(MatchError(ContainSubstring("without the bastion security group")))
		})

		It("should reject a portless instance during reconciliation", func() {
			resources := bastionResources{instance: &instance, securityGroup: &group}
			networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return(nil, nil)
			Expect(resources.validateForReconcile(ctx, networking, infra)).To(MatchError(ContainSubstring("expected one bastion port")))
		})

		It("should choose the port on the expected network for a new FIP association instead of the first active port", func() {
			other := port
			other.ID, other.NetworkID = "other", "other-network"
			networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return([]ports.Port{other, port}, nil)
			networking.EXPECT().GetFloatingIP(ctx, floatingips.ListOpts{ID: fip.ID}).Return(fip, nil)
			networking.EXPECT().UpdateFIPWithPort(ctx, fip.ID, port.ID).Return(nil)
			Expect(ensureAssociateFIPWithInstance(ctx, networking, instance, fip, group.ID, infra.Networks.ID)).To(Succeed())
		})

		It("should reject a new FIP association with a stopped port", func() {
			port.Status = "DOWN"
			networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return([]ports.Port{port}, nil)
			networking.EXPECT().GetFloatingIP(ctx, floatingips.ListOpts{ID: fip.ID}).Return(fip, nil)
			Expect(ensureAssociateFIPWithInstance(ctx, networking, instance, fip, group.ID, infra.Networks.ID)).To(MatchError(`bastion instance "instance" and its port must be active`))
		})

		DescribeTable("should use the refreshed FIP association instead of the discovery snapshot", func(target, status string) {
			current := fip
			current.PortID, current.Status = target, status
			if target != "" {
				current.FixedIP = port.FixedIPs[0].IPAddress
			}
			gomock.InOrder(
				networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return([]ports.Port{port}, nil),
				networking.EXPECT().GetFloatingIP(ctx, floatingips.ListOpts{ID: fip.ID}).Return(current, nil),
			)
			if target == "" {
				networking.EXPECT().UpdateFIPWithPort(ctx, fip.ID, port.ID).Return(nil)
			}
			err := ensureAssociateFIPWithInstance(ctx, networking, instance, fip, group.ID, infra.Networks.ID)
			if target == "other-port" {
				Expect(err).To(MatchError(ContainSubstring("cannot validate association")))
			} else {
				Expect(err).NotTo(HaveOccurred())
			}
		}, Entry("attached elsewhere during provisioning", "other-port", "ACTIVE"),
			Entry("already attached to the bastion", "port", "ACTIVE"),
			Entry("still detached and active", "", "ACTIVE"),
			Entry("still detached and down", "", "DOWN"))

		DescribeTable("should fail closed if the FIP cannot be refreshed or revalidated", func(invalid, message string) {
			current := fip
			var lookupErr error
			switch invalid {
			case "missing-id":
				fip.ID = ""
			case "missing":
				current = floatingips.FloatingIP{}
			case "different-id":
				current.ID = "other-fip"
			case "lookup":
				lookupErr = errors.New("lookup failed")
			case "project":
				current.ProjectID = "other-project"
			case "description":
				current.Description = "other-bastion"
			case "network":
				current.FloatingNetworkID = "other-network"
			case "status":
				current.Status = "ERROR"
			case "associated-down":
				current.Status, current.PortID, current.FixedIP = "DOWN", port.ID, port.FixedIPs[0].IPAddress
			case "fixed-ip":
				current.PortID, current.FixedIP = port.ID, "10.0.0.99"
			}
			networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return([]ports.Port{port}, nil)
			if fip.ID != "" {
				networking.EXPECT().GetFloatingIP(ctx, floatingips.ListOpts{ID: fip.ID}).Return(current, lookupErr)
			}
			Expect(ensureAssociateFIPWithInstance(ctx, networking, instance, fip, group.ID, infra.Networks.ID)).To(MatchError(ContainSubstring(message)))
		}, Entry("missing input ID does not trigger an unfiltered list", "missing-id", "without an ID"),
			Entry("deleted FIP", "missing", "not found when refreshing"),
			Entry("unexpected ID", "different-id", "not found when refreshing"),
			Entry("lookup failure", "lookup", "lookup failed"),
			Entry("changed project", "project", "authenticated project"),
			Entry("changed description", "description", "changed during provisioning"),
			Entry("changed network", "network", "changed during provisioning"),
			Entry("error state", "status", "not ready for use"),
			Entry("associated but down", "associated-down", "not ready for use"),
			Entry("invalid fixed IP", "fixed-ip", "intended bastion port and fixed IP"))
	})

	Describe("Deletion validation", func() {
		It("should reject an associated floating IP when the instance is absent", func() {
			fip.PortID = port.ID
			resources := bastionResources{floatingIP: &fip}
			Expect(resources.validateForDeletion(ctx, networking)).To(MatchError(ContainSubstring("no matching bastion instance")))
		})

		DescribeTable("should allow cleanup of stopped instances with multiple IPv4 addresses", func(associated bool) {
			instance.Status, port.Status = "SHUTOFF", "DOWN"
			port.FixedIPs = append(port.FixedIPs, ports.IP{SubnetID: "other", IPAddress: "10.0.1.2"})
			if associated {
				fip.PortID, fip.FixedIP = port.ID, "10.0.1.2"
			}
			resources := bastionResources{instance: &instance, securityGroup: &group, floatingIP: &fip}
			networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return([]ports.Port{port}, nil)
			Expect(resources.validateForDeletion(ctx, networking)).To(Succeed())
		}, Entry("associated FIP", true), Entry("unassociated FIP", false))

		DescribeTable("should allow a missing security group only when no ports or association remain", func(withPorts, associated bool) {
			var instancePorts []ports.Port
			if withPorts {
				instancePorts = []ports.Port{port}
			}
			if associated {
				fip.PortID, fip.FixedIP = port.ID, "10.0.0.2"
			}
			resources := bastionResources{instance: &instance, floatingIP: &fip}
			networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return(instancePorts, nil)
			err := resources.validateForDeletion(ctx, networking)
			if withPorts || associated {
				Expect(err).To(MatchError(ContainSubstring("without the bastion security group")))
			} else {
				Expect(err).NotTo(HaveOccurred())
			}
		},
			Entry("no ports or association", false, false),
			Entry("ports remain", true, false),
			Entry("association remains", false, true),
			Entry("ports and association remain", true, true),
		)

		It("should propagate port lookup errors", func() {
			lookupErr := errors.New("port lookup failed")
			resources := bastionResources{instance: &instance, securityGroup: &group}
			networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return(nil, lookupErr)
			Expect(resources.validateForDeletion(ctx, networking)).To(MatchError(lookupErr))
		})

		It("should reject inconsistent ownership even when another port is valid", func() {
			other := port
			other.ID, other.ProjectID = "other-port", "other-project"
			Expect(validatePortsForDeletion([]ports.Port{port, other}, instance, group.ID)).To(MatchError(ContainSubstring("authenticated project")))
		})

		It("should require relationship evidence when ports remain", func() {
			port.SecurityGroups = []string{"other-group"}
			Expect(validatePortsForDeletion([]ports.Port{port}, instance, group.ID)).To(MatchError(ContainSubstring("no bastion port")))
		})

		It("should validate the existing FIP target's fixed IP", func() {
			fip.PortID, fip.FixedIP = port.ID, "10.0.0.99"
			resources := bastionResources{instance: &instance, securityGroup: &group, floatingIP: &fip}
			networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return([]ports.Port{port}, nil)
			Expect(resources.validateForDeletion(ctx, networking)).To(MatchError(ContainSubstring("intended bastion port and fixed IP")))
		})

	})

	Describe("Actuator mutation boundaries", func() {
		var (
			a       *actuator
			cluster *controller.Cluster
			bastion *extensionsv1alpha1.Bastion
		)
		BeforeEach(func() {
			cluster, bastion = createOpenstackTestCluster(), createTestBastion()
			cluster.Shoot.Name = "shoot"
			bastion.Namespace = cluster.ObjectMeta.Name
			var err error
			opts, err = NewOpts(bastion, cluster, logf.Log)
			Expect(err).NotTo(HaveOccurred())
			opts.ProjectID = "project"
			instance.Name = opts.BastionInstanceName
			instance.Addresses = map[string]any{opts.ShootName: []map[string]any{{"addr": "10.0.0.2", "OS-EXT-IPS:type": "fixed", "version": 4}}}
			group.Name, group.Description = opts.SecurityGroupName, opts.SecurityGroupName
			fip.Description = opts.BastionInstanceName
			fip.PortID, fip.FixedIP = port.ID, port.FixedIPs[0].IPAddress
			infra.SecurityGroups = []openstackapi.SecurityGroup{{ID: "worker-sg"}}
			versionedInfra := &openstackv1alpha1.InfrastructureStatus{
				TypeMeta:       metav1.TypeMeta{APIVersion: openstackv1alpha1.SchemeGroupVersion.String(), Kind: "InfrastructureStatus"},
				Networks:       openstackv1alpha1.NetworkStatus{ID: "network", FloatingPool: openstackv1alpha1.FloatingPoolStatus{ID: "external"}, Subnets: []openstackv1alpha1.Subnet{{Purpose: openstackv1alpha1.PurposeNodes, ID: "subnet"}}},
				SecurityGroups: []openstackv1alpha1.SecurityGroup{{ID: "worker-sg"}},
			}
			versionedInfra.Networks.Router.ID = "router"
			worker := &extensionsv1alpha1.Worker{ObjectMeta: metav1.ObjectMeta{Namespace: cluster.ObjectMeta.Name, Name: cluster.Shoot.Name}}
			worker.Spec.InfrastructureProviderStatus = &runtime.RawExtension{Raw: mustEncode(versionedInfra)}
			secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: cluster.ObjectMeta.Name, Name: "cloudprovider"}, Data: map[string][]byte{
				"domainName": []byte("domain"), "tenantName": []byte("project"), "username": []byte("user"), "password": []byte("test-password"),
			}}
			scheme := runtime.NewScheme()
			Expect(corev1.AddToScheme(scheme)).To(Succeed())
			Expect(extensionsv1alpha1.AddToScheme(scheme)).To(Succeed())
			ctrl := gomock.NewController(GinkgoT())
			factoryFactory := mockclient.NewMockFactoryFactory(ctrl)
			factory := mockclient.NewMockFactory(ctrl)
			factoryFactory.EXPECT().NewFactory(ctx, gomock.Any()).Return(factory, nil).AnyTimes()
			factory.EXPECT().Compute().Return(compute, nil).AnyTimes()
			factory.EXPECT().Networking().Return(networking, nil).AnyTimes()
			factory.EXPECT().ProjectID().Return("project", nil).AnyTimes()
			a = &actuator{client: fake.NewClientBuilder().WithScheme(scheme).WithObjects(secret, worker, bastion).WithStatusSubresource(bastion).Build(), openstackClientFactory: factoryFactory}
		})

		for _, deleting := range []bool{false, true} {
			operation := "reconcile"
			if deleting {
				operation = "delete"
			}
			DescribeTable(operation+" should reject unsafe discovery without any cloud mutations", func(invalid, message string) {
				instances := []servers.Server{instance}
				securityGroups := []groups.SecGroup{group}
				fips := []floatingips.FloatingIP{fip}
				switch invalid {
				case "instance":
					instances = append(instances, instance)
				case "security group":
					securityGroups = append(securityGroups, group)
				case "floating IP":
					fips = append(fips, fip)
				case "association":
					fips[0].PortID = "unrelated-port"
				}
				// Repeat the duplicate-VM case to guard against quota growth on retries.
				attempts := 1
				if invalid == "instance" {
					attempts = 3
				}
				compute.EXPECT().FindServersByName(ctx, gomock.Any()).Return(instances, nil).Times(attempts)
				if invalid != "instance" {
					networking.EXPECT().GetSecurityGroupByName(ctx, opts.SecurityGroupName).Return(securityGroups, nil)
					if invalid != "security group" {
						networking.EXPECT().GetFipByName(ctx, opts.BastionInstanceName).Return(fips, nil)
						if invalid == "association" {
							networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return([]ports.Port{port}, nil)
						}
					}
				}
				for range attempts {
					var err error
					if deleting {
						err = a.Delete(ctx, logf.Log, bastion, cluster)
					} else {
						err = a.Reconcile(ctx, logf.Log, bastion, cluster)
					}
					Expect(err).To(MatchError(ContainSubstring(message)))
					Expect(bastion.Status.Ingress).To(BeNil())
				}
			},
				Entry("duplicate VMs", "instance", "found 2 bastion instances with exact name"),
				Entry("duplicate SGs", "security group", "found 2 security groups with exact name"),
				Entry("duplicate FIPs", "floating IP", "found 2 floating IPs with exact description"),
				Entry("wrong FIP destination", "association", `cannot validate association of floating IP "fip": expected exactly one port with ID "unrelated-port" on bastion instance "instance", found 0`),
			)
		}

		It("should reuse an existing bastion without creating a VM and publish its validated floating IP", func() {
			compute.EXPECT().FindServersByName(ctx, gomock.Any()).Return([]servers.Server{instance}, nil)
			networking.EXPECT().GetSecurityGroupByName(ctx, opts.SecurityGroupName).Return([]groups.SecGroup{group}, nil)
			networking.EXPECT().GetFipByName(ctx, opts.BastionInstanceName).Return([]floatingips.FloatingIP{fip}, nil)
			networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return([]ports.Port{port}, nil).Times(2)
			networking.EXPECT().GetFloatingIP(ctx, floatingips.ListOpts{ID: fip.ID}).Return(fip, nil)
			networking.EXPECT().ListRules(ctx, rules.ListOpts{SecGroupID: group.ID}).Return(nil, nil)
			networking.EXPECT().CreateRule(ctx, gomock.Any()).Return(&rules.SecGroupRule{}, nil).Times(3)
			Expect(a.Reconcile(ctx, logf.Log, bastion, cluster)).To(Succeed())
			stored := &extensionsv1alpha1.Bastion{}
			Expect(a.client.Get(ctx, client.ObjectKeyFromObject(bastion), stored)).To(Succeed())
			Expect(stored.Status.Ingress.IP).To(Equal(fip.FloatingIP))
		})

		DescribeTable("should revalidate ports and the FIP before granting access", func(changedFIP bool) {
			changedPort := port
			changedPort.SecurityGroups = []string{"other-group"}
			currentFIP := fip
			message := "does not use bastion security group"
			if changedFIP {
				changedPort = port
				currentFIP.PortID = "other-port"
				message = "cannot validate association"
			}
			compute.EXPECT().FindServersByName(ctx, gomock.Any()).Return([]servers.Server{instance}, nil)
			networking.EXPECT().GetSecurityGroupByName(ctx, opts.SecurityGroupName).Return([]groups.SecGroup{group}, nil)
			networking.EXPECT().GetFipByName(ctx, opts.BastionInstanceName).Return([]floatingips.FloatingIP{fip}, nil)
			gomock.InOrder(
				networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return([]ports.Port{port}, nil),
				networking.EXPECT().ListRules(ctx, rules.ListOpts{SecGroupID: group.ID}).Return(nil, nil),
				networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return([]ports.Port{changedPort}, nil),
				networking.EXPECT().GetFloatingIP(ctx, floatingips.ListOpts{ID: fip.ID}).Return(currentFIP, nil),
			)
			Expect(a.Reconcile(ctx, logf.Log, bastion, cluster)).To(MatchError(ContainSubstring(message)))
			Expect(bastion.Status.Ingress).To(BeNil())
		}, Entry("changed port", false), Entry("changed FIP", true))

		DescribeTable("should reject an ambiguous new FIP association before any cloud mutation", func(fipExists bool) {
			port.FixedIPs = append(port.FixedIPs, ports.IP{SubnetID: "other", IPAddress: "10.0.1.2"})
			fip.PortID, fip.FixedIP = "", ""
			var fips []floatingips.FloatingIP
			if fipExists {
				fips = []floatingips.FloatingIP{fip}
			}
			compute.EXPECT().FindServersByName(ctx, gomock.Any()).Return([]servers.Server{instance}, nil)
			networking.EXPECT().GetSecurityGroupByName(ctx, opts.SecurityGroupName).Return([]groups.SecGroup{group}, nil)
			networking.EXPECT().GetFipByName(ctx, opts.BastionInstanceName).Return(fips, nil)
			networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return([]ports.Port{port}, nil)
			Expect(a.Reconcile(ctx, logf.Log, bastion, cluster)).To(MatchError(ContainSubstring("exactly one is required for a new floating IP association")))
			Expect(bastion.Status.Ingress).To(BeNil())
		}, Entry("existing unassociated FIP", true), Entry("FIP not yet created", false))

		DescribeTable("should restrict egress before boot and validate association before granting access", func(groupExists, validPort, associationFails bool) {
			fip.PortID, fip.FixedIP, fip.Status = "", "", "DOWN"
			compute.EXPECT().FindServersByName(ctx, gomock.Any()).Return(nil, nil)
			var existingGroups []groups.SecGroup
			if groupExists {
				existingGroups = []groups.SecGroup{group}
			}
			networking.EXPECT().GetSecurityGroupByName(ctx, opts.SecurityGroupName).Return(existingGroups, nil)
			networking.EXPECT().GetFipByName(ctx, opts.BastionInstanceName).Return(nil, nil)
			if !groupExists {
				networking.EXPECT().CreateSecurityGroup(ctx, groups.CreateOpts{Name: opts.SecurityGroupName, Description: opts.SecurityGroupName}).Return(&group, nil)
			}
			gomock.InOrder(
				networking.EXPECT().ListRules(ctx, rules.ListOpts{SecGroupID: group.ID}).Return([]rules.SecGroupRule{
					{ID: "default-egress-v4", Direction: "egress", EtherType: "IPv4", SecGroupID: group.ID},
					{ID: "default-egress-v6", Direction: "egress", EtherType: "IPv6", SecGroupID: group.ID},
				}, nil),
				networking.EXPECT().DeleteRule(ctx, "default-egress-v4").Return(nil),
				networking.EXPECT().DeleteRule(ctx, "default-egress-v6").Return(nil),
				compute.EXPECT().FindFlavorID(ctx, opts.MachineType).Return("flavor", nil),
				compute.EXPECT().CreateServer(ctx, servers.CreateOpts{Name: opts.BastionInstanceName, FlavorRef: "flavor", ImageRef: opts.ImageID, SecurityGroups: []string{opts.SecurityGroupName}, Networks: []servers.Network{{UUID: "network"}}, UserData: opts.UserData}).Return(&servers.Server{ID: instance.ID}, nil),
			)
			compute.EXPECT().GetServer(ctx, instance.ID).Return(&instance, nil)
			networking.EXPECT().GetRouterByID(ctx, "router").Return(&routers.Router{ID: "router", Status: "ACTIVE", GatewayInfo: routers.GatewayInfo{ExternalFixedIPs: []routers.ExternalFixedIP{{SubnetID: "external-subnet", IPAddress: "203.0.113.2"}}}}, nil)
			networking.EXPECT().CreateFloatingIP(ctx, floatingips.CreateOpts{Description: opts.BastionInstanceName, FloatingNetworkID: "external", SubnetID: "external-subnet"}).Return(&fip, nil)
			networking.EXPECT().GetFloatingIP(ctx, floatingips.ListOpts{ID: fip.ID}).Return(fip, nil).Times(2)
			if !validPort {
				port.SecurityGroups = []string{"other-group"}
			}
			networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return([]ports.Port{port}, nil)
			if !validPort {
				Expect(a.Reconcile(ctx, logf.Log, bastion, cluster)).To(MatchError(ContainSubstring("expected one bastion port")))
				Expect(bastion.Status.Ingress).To(BeNil())
				return
			}
			if associationFails {
				associationErr := errors.New("association failed")
				networking.EXPECT().UpdateFIPWithPort(ctx, fip.ID, port.ID).Return(associationErr)
				Expect(a.Reconcile(ctx, logf.Log, bastion, cluster)).To(MatchError(ContainSubstring(associationErr.Error())))
				Expect(bastion.Status.Ingress).To(BeNil())
				return
			}
			gomock.InOrder(
				networking.EXPECT().UpdateFIPWithPort(ctx, fip.ID, port.ID).Return(nil),
				networking.EXPECT().CreateRule(ctx, gomock.Any()).Return(&rules.SecGroupRule{}, nil).Times(3),
			)
			Expect(a.Reconcile(ctx, logf.Log, bastion, cluster)).To(Succeed())
			Expect(bastion.Status.Ingress.IP).To(Equal(fip.FloatingIP))
		},
			Entry("fresh creation", false, true, false),
			Entry("interrupted creation after SG creation", true, true, false),
			Entry("invalid new port with a new SG", false, false, false),
			Entry("invalid new port with an existing SG", true, false, false),
			Entry("failed association does not grant access", false, true, true),
		)

		It("should revoke obsolete ingress even when FIP allocation fails", func() {
			bastion.Spec.Ingress[0].IPBlock.CIDR = "10.1.0.0/16"
			allocationErr := errors.New("floating IP quota exceeded")
			gomock.InOrder(
				compute.EXPECT().FindServersByName(ctx, gomock.Any()).Return([]servers.Server{instance}, nil),
				networking.EXPECT().GetSecurityGroupByName(ctx, opts.SecurityGroupName).Return([]groups.SecGroup{group}, nil),
				networking.EXPECT().GetFipByName(ctx, opts.BastionInstanceName).Return(nil, nil),
				networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return([]ports.Port{port}, nil),
				networking.EXPECT().ListRules(ctx, rules.ListOpts{SecGroupID: group.ID}).Return([]rules.SecGroupRule{{
					ID: "old-ingress", Direction: "ingress", EtherType: "IPv4", Protocol: "tcp", PortRangeMin: 22, PortRangeMax: 22,
					SecGroupID: group.ID, RemoteIPPrefix: "10.0.0.0/8", Description: ingressAllowSSHResourceName(opts.BastionInstanceName),
				}}, nil),
				networking.EXPECT().DeleteRule(ctx, "old-ingress").Return(nil),
				networking.EXPECT().GetRouterByID(ctx, "router").Return(&routers.Router{ID: "router", Status: "ACTIVE", GatewayInfo: routers.GatewayInfo{ExternalFixedIPs: []routers.ExternalFixedIP{{SubnetID: "external-subnet", IPAddress: "203.0.113.2"}}}}, nil),
				networking.EXPECT().CreateFloatingIP(ctx, gomock.Any()).Return(nil, allocationErr),
			)
			Expect(a.Reconcile(ctx, logf.Log, bastion, cluster)).To(MatchError(ContainSubstring(allocationErr.Error())))
			Expect(bastion.Status.Ingress).To(BeNil())
		})

		DescribeTable("should delete a detached bastion without IPv4 fixed addresses", func(fixedIPs []ports.IP, fipRemaining bool) {
			port.FixedIPs = fixedIPs
			fip.PortID, fip.FixedIP = "", ""
			var fips []floatingips.FloatingIP
			if fipRemaining {
				fips = []floatingips.FloatingIP{fip}
			}
			gomock.InOrder(
				compute.EXPECT().FindServersByName(ctx, gomock.Any()).Return([]servers.Server{instance}, nil),
				networking.EXPECT().GetSecurityGroupByName(ctx, opts.SecurityGroupName).Return([]groups.SecGroup{group}, nil),
				networking.EXPECT().GetFipByName(ctx, opts.BastionInstanceName).Return(fips, nil),
				networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return([]ports.Port{port}, nil),
			)
			if fipRemaining {
				networking.EXPECT().DeleteFloatingIP(ctx, fip.ID).Return(nil)
			}
			gomock.InOrder(
				compute.EXPECT().DeleteServer(ctx, instance.ID).Return(nil),
				compute.EXPECT().GetServer(ctx, instance.ID).Return(nil, nil),
				networking.EXPECT().DeleteSecurityGroup(ctx, group.ID).Return(nil),
			)
			Expect(a.Delete(ctx, logf.Log, bastion, cluster)).To(Succeed())
		}, Entry("IPv6 only with detached FIP", []ports.IP{{IPAddress: "2001:db8::1"}}, true),
			Entry("IPv6 only without FIP", []ports.IP{{IPAddress: "2001:db8::1"}}, false),
			Entry("no addresses with detached FIP", []ports.IP(nil), true),
			Entry("no addresses without FIP", []ports.IP(nil), false))

		DescribeTable("should finish cleanup after the instance and floating IP are gone", func(groupRemaining bool) {
			compute.EXPECT().FindServersByName(ctx, gomock.Any()).Return(nil, nil)
			var existingGroups []groups.SecGroup
			if groupRemaining {
				existingGroups = []groups.SecGroup{group}
			}
			networking.EXPECT().GetSecurityGroupByName(ctx, opts.SecurityGroupName).Return(existingGroups, nil)
			networking.EXPECT().GetFipByName(ctx, opts.BastionInstanceName).Return(nil, nil)
			if groupRemaining {
				networking.EXPECT().DeleteSecurityGroup(ctx, group.ID).Return(nil)
			}
			Expect(a.Delete(ctx, logf.Log, bastion, cluster)).To(Succeed())
		}, Entry("SG remains", true), Entry("nothing remains", false))

		DescribeTable("should delete validated resources without a surviving Shoot or CloudProfile", func(portCount int, notFound bool) {
			cluster.Shoot, cluster.CloudProfile = nil, nil
			instance.Status, port.Status = "SHUTOFF", "DOWN"
			instancePorts := []ports.Port{port}
			if portCount == 0 {
				instancePorts = nil
				fip.PortID = ""
			}
			if portCount == 2 {
				other := port
				other.ID = "other-port"
				other.FixedIPs = []ports.IP{{SubnetID: "other-subnet", IPAddress: "10.0.1.2"}}
				instancePorts = []ports.Port{other, port}
			}
			var deleteErr error
			if notFound {
				deleteErr = gophercloud.ErrUnexpectedResponseCode{Actual: http.StatusNotFound}
			}
			gomock.InOrder(
				compute.EXPECT().FindServersByName(ctx, gomock.Any()).Return([]servers.Server{instance}, nil),
				networking.EXPECT().GetSecurityGroupByName(ctx, opts.SecurityGroupName).Return([]groups.SecGroup{group}, nil),
				networking.EXPECT().GetFipByName(ctx, opts.BastionInstanceName).Return([]floatingips.FloatingIP{fip}, nil),
				networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return(instancePorts, nil),
				networking.EXPECT().DeleteFloatingIP(ctx, fip.ID).Return(deleteErr),
				compute.EXPECT().DeleteServer(ctx, instance.ID).Return(deleteErr),
				compute.EXPECT().GetServer(ctx, instance.ID).Return(nil, nil),
				networking.EXPECT().DeleteSecurityGroup(ctx, group.ID).Return(deleteErr),
			)
			Expect(a.Delete(ctx, logf.Log, bastion, cluster)).To(Succeed())
		}, Entry("stopped VM", 1, false), Entry("VM that has lost its ports", 0, false), Entry("resources concurrently deleted", 1, true), Entry("multiple ports with an existing association", 2, false))

		It("should retry deletion of a multi-port VM after its FIP was deleted", func() {
			other := port
			other.ID = "other-port"
			deleteErr := errors.New("temporary server deletion failure")
			gomock.InOrder(
				compute.EXPECT().FindServersByName(ctx, gomock.Any()).Return([]servers.Server{instance}, nil),
				networking.EXPECT().GetSecurityGroupByName(ctx, opts.SecurityGroupName).Return([]groups.SecGroup{group}, nil),
				networking.EXPECT().GetFipByName(ctx, opts.BastionInstanceName).Return([]floatingips.FloatingIP{fip}, nil),
				networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return([]ports.Port{other, port}, nil),
				networking.EXPECT().DeleteFloatingIP(ctx, fip.ID).Return(nil),
				compute.EXPECT().DeleteServer(ctx, instance.ID).Return(deleteErr),
				compute.EXPECT().FindServersByName(ctx, gomock.Any()).Return([]servers.Server{instance}, nil),
				networking.EXPECT().GetSecurityGroupByName(ctx, opts.SecurityGroupName).Return([]groups.SecGroup{group}, nil),
				networking.EXPECT().GetFipByName(ctx, opts.BastionInstanceName).Return(nil, nil),
				networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return([]ports.Port{other, port}, nil),
				compute.EXPECT().DeleteServer(ctx, instance.ID).Return(nil),
				compute.EXPECT().GetServer(ctx, instance.ID).Return(nil, nil),
				networking.EXPECT().DeleteSecurityGroup(ctx, group.ID).Return(nil),
			)
			Expect(a.Delete(ctx, logf.Log, bastion, cluster)).To(MatchError(ContainSubstring(deleteErr.Error())))
			Expect(a.Delete(ctx, logf.Log, bastion, cluster)).To(Succeed())
		})

		It("should not delete a portless VM with an associated floating IP", func() {
			compute.EXPECT().FindServersByName(ctx, gomock.Any()).Return([]servers.Server{instance}, nil)
			networking.EXPECT().GetSecurityGroupByName(ctx, opts.SecurityGroupName).Return([]groups.SecGroup{group}, nil)
			networking.EXPECT().GetFipByName(ctx, opts.BastionInstanceName).Return([]floatingips.FloatingIP{fip}, nil)
			networking.EXPECT().GetInstancePorts(ctx, instance.ID).Return(nil, nil)
			Expect(a.Delete(ctx, logf.Log, bastion, cluster)).To(MatchError(`cannot validate association of floating IP "fip": expected exactly one port with ID "port" on bastion instance "instance", found 0`))
		})
	})
})
