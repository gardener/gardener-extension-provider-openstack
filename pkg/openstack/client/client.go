// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net/http"
	"strings"

	"github.com/gophercloud/gophercloud/v2"
	"github.com/gophercloud/gophercloud/v2/openstack"
	"github.com/gophercloud/gophercloud/v2/openstack/config"
	"github.com/gophercloud/gophercloud/v2/openstack/identity/v3/tokens"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	os "github.com/gardener/gardener-extension-provider-openstack/pkg/openstack"
)

// NewProviderClient creates a new gophercloud ProviderClient from the given OpenStack credentials.
func NewProviderClient(ctx context.Context, credentials *os.Credentials) (*gophercloud.ProviderClient, error) {
	authOpts := gophercloud.AuthOptions{
		IdentityEndpoint: credentials.AuthURL,
		// AllowReauth should be set to true if you grant permission for Gophercloud to
		// cache your credentials in memory, and to allow Gophercloud to attempt to
		// re-authenticate automatically if/when your token expires.
		AllowReauth: true,
	}

	// according to: https://docs.openstack.org/keystone/2023.1/user/application_credentials.html#using-application-credentials
	if credentials.ApplicationCredentialID != "" {
		authOpts.ApplicationCredentialID = credentials.ApplicationCredentialID
		authOpts.ApplicationCredentialSecret = credentials.ApplicationCredentialSecret
	} else if credentials.ApplicationCredentialName != "" {
		authOpts.ApplicationCredentialName = credentials.ApplicationCredentialName
		authOpts.ApplicationCredentialSecret = credentials.ApplicationCredentialSecret
		authOpts.Username = credentials.Username
		authOpts.DomainName = credentials.DomainName
	} else {
		authOpts.Username = credentials.Username
		authOpts.Password = credentials.Password
		authOpts.DomainName = credentials.DomainName
		authOpts.TenantName = credentials.TenantName
	}

	tlsConfig := &tls.Config{
		InsecureSkipVerify: credentials.Insecure, // #nosec: G402 -- Can be parameterized.
	}
	if len(credentials.CACert) > 0 {
		pool := x509.NewCertPool()
		ok := pool.AppendCertsFromPEM([]byte(credentials.CACert))
		if !ok {
			return nil, fmt.Errorf("failed to load CA Bundle for KeyStone")
		}
		tlsConfig.RootCAs = pool
	}

	transport := &http.Transport{Proxy: http.ProxyFromEnvironment, TLSClientConfig: tlsConfig}
	httpClient := http.Client{
		Transport: transport,
	}

	return config.NewProviderClient(
		ctx,
		authOpts,
		config.WithTLSConfig(tlsConfig),
		config.WithHTTPClient(httpClient))
}

// NewOpenstackClientFromCredentials returns a Factory implementation that can be used to create clients for OpenStack services.
// TODO: respect CloudProfile's requestTimeout for the OpenStack client.
// see https://github.com/kubernetes/cloud-provider-openstack/blob/c44d941cdb5c7fe651f5cb9191d0af23e266c7cb/pkg/openstack/openstack.go#L257
func NewOpenstackClientFromCredentials(ctx context.Context, credentials *os.Credentials) (Factory, error) {
	provider, err := NewProviderClient(ctx, credentials)
	if err != nil {
		return nil, err
	}

	provider.UserAgent.Prepend("Gardener Extension for OpenStack provider")

	return &OpenstackClientFactory{
		providerClient: provider,
	}, nil
}

// NewOpenStackClientFromSecretRef returns a Factory implementation that can be used to create clients for OpenStack services.
// The credentials are fetched from the Kubernetes secret referenced by <secretRef>.
func NewOpenStackClientFromSecretRef(ctx context.Context, c client.Client, secretRef corev1.SecretReference, keyStoneUrl *string) (Factory, error) {
	creds, err := os.GetCredentials(ctx, c, secretRef, false)
	if err != nil {
		return nil, err
	}

	if len(strings.TrimSpace(creds.AuthURL)) == 0 && keyStoneUrl != nil {
		creds.AuthURL = *keyStoneUrl
	}
	return NewOpenstackClientFromCredentials(ctx, creds)
}

// ProjectID returns the project of the authenticated token, including application credentials.
func (oc *OpenstackClientFactory) ProjectID() (string, error) {
	result, ok := oc.providerClient.GetAuthResult().(interface {
		ExtractProject() (*tokens.Project, error)
	})
	if !ok {
		return "", fmt.Errorf("authentication result does not contain a project")
	}
	project, err := result.ExtractProject()
	if err != nil {
		return "", fmt.Errorf("could not extract authenticated project: %w", err)
	}
	if project == nil || project.ID == "" {
		return "", fmt.Errorf("authenticated project ID is empty")
	}
	return project.ID, nil
}

// WithRegion returns an Option that can modify the region a client targets.
func WithRegion(region string) Option {
	return func(opts gophercloud.EndpointOpts) gophercloud.EndpointOpts {
		opts.Region = region
		return opts
	}
}

// Storage returns a Storage client. The client uses Swift v1 API for issuing calls.
func (oc *OpenstackClientFactory) Storage(options ...Option) (Storage, error) {
	eo := gophercloud.EndpointOpts{}
	for _, opt := range options {
		eo = opt(eo)
	}
	storageClient, err := openstack.NewObjectStorageV1(oc.providerClient, eo)
	if err != nil {
		return nil, err
	}

	return &StorageClient{
		client: storageClient,
	}, nil
}

// Compute returns a Compute client. The client uses Nova v2 API for issuing calls.
func (oc *OpenstackClientFactory) Compute(options ...Option) (Compute, error) {
	eo := gophercloud.EndpointOpts{}
	for _, opt := range options {
		eo = opt(eo)
	}

	client, err := openstack.NewComputeV2(oc.providerClient, eo)
	if err != nil {
		return nil, err
	}

	return &ComputeClient{
		client: client,
	}, nil
}

// DNS returns a DNS client. The client uses Designate v2 API for issuing calls.
func (oc *OpenstackClientFactory) DNS(options ...Option) (DNS, error) {
	eo := gophercloud.EndpointOpts{}
	for _, opt := range options {
		eo = opt(eo)
	}

	client, err := openstack.NewDNSV2(oc.providerClient, eo)
	if err != nil {
		return nil, err
	}

	return &DNSClient{
		client: client,
	}, nil
}

// Networking returns a Networking client. The client uses Neutron v2 API for issuing calls.
func (oc *OpenstackClientFactory) Networking(options ...Option) (Networking, error) {
	eo := gophercloud.EndpointOpts{}
	for _, opt := range options {
		eo = opt(eo)
	}

	client, err := openstack.NewNetworkV2(oc.providerClient, eo)
	if err != nil {
		return nil, err
	}

	return &NetworkingClient{
		client: client,
	}, nil
}

// Loadbalancing creates a Loadbalancing client.
func (oc *OpenstackClientFactory) Loadbalancing(options ...Option) (Loadbalancing, error) {
	eo := gophercloud.EndpointOpts{}
	for _, opt := range options {
		eo = opt(eo)
	}

	client, err := openstack.NewLoadBalancerV2(oc.providerClient, eo)
	if err != nil {
		return nil, err
	}

	return &LoadbalancingClient{
		client: client,
	}, nil
}

// SharedFilesystem creates a new Manila client.
func (oc *OpenstackClientFactory) SharedFilesystem(options ...Option) (SharedFilesystem, error) {
	eo := gophercloud.EndpointOpts{}
	for _, opt := range options {
		eo = opt(eo)
	}

	client, err := openstack.NewSharedFileSystemV2(oc.providerClient, eo)
	if err != nil {
		return nil, err
	}

	return &SharedFilesystemClient{
		client: client,
	}, nil
}

// Images creates a Images client
func (oc *OpenstackClientFactory) Images(options ...Option) (Images, error) {
	eo := gophercloud.EndpointOpts{}
	for _, opt := range options {
		eo = opt(eo)
	}

	client, err := openstack.NewImageV2(oc.providerClient, eo)
	if err != nil {
		return nil, err
	}

	return &ImageClient{
		client: client,
	}, nil
}

// IsNotFoundError checks if an error returned by OpenStack is caused by HTTP 404 status code.
func IsNotFoundError(err error) bool {
	if err == nil {
		return false
	}

	if gophercloud.ResponseCodeIs(err, http.StatusNotFound) {
		return true
	}

	return false
}

// IgnoreNotFoundError ignore not found error
func IgnoreNotFoundError(err error) error {
	if IsNotFoundError(err) {
		return nil
	}
	return err
}

// IsConflictError checks if an error returned by OpenStack is caused by HTTP 409 status code.
func IsConflictError(err error) bool {
	if err == nil {
		return false
	}

	return gophercloud.ResponseCodeIs(err, http.StatusConflict)
}
