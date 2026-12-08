// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"errors"
	"net/http"

	"github.com/gophercloud/gophercloud/v2"
	"github.com/gophercloud/gophercloud/v2/openstack/identity/v3/tokens"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Bastion client operations", func() {
	DescribeTable("GetServer should use the ID endpoint and only ignore not found", func(status int) {
		client := newServerGroupTestClient(func(request *http.Request) (*http.Response, error) {
			Expect(request.Method).To(Equal(http.MethodGet))
			Expect(request.URL.Path).To(Equal("/servers/instance-id"))
			Expect(request.URL.RawQuery).To(BeEmpty())
			return serverGroupTestResponse(status, `{"server":{"id":"instance-id","name":"bastion"}}`), nil
		})
		server, err := client.GetServer(context.Background(), "instance-id")
		switch status {
		case http.StatusOK:
			Expect(err).NotTo(HaveOccurred())
			Expect(server.ID).To(Equal("instance-id"))
		case http.StatusNotFound:
			Expect(err).NotTo(HaveOccurred())
			Expect(server).To(BeNil())
		default:
			var responseErr gophercloud.ErrUnexpectedResponseCode
			Expect(errors.As(err, &responseErr)).To(BeTrue())
			Expect(responseErr.Actual).To(Equal(status))
		}
	},
		Entry("found", http.StatusOK),
		Entry("deleted", http.StatusNotFound),
		Entry("forbidden", http.StatusForbidden),
		Entry("server error", http.StatusInternalServerError),
	)

	It("should send an anchored server query unchanged to Nova", func() {
		client := newServerGroupTestClient(func(request *http.Request) (*http.Response, error) {
			Expect(request.URL.Path).To(Equal("/servers/detail"))
			Expect(request.URL.Query().Get("name")).To(Equal(`^bastion\.name$`))
			return serverGroupTestResponse(http.StatusOK, `{"servers":[{"id":"instance-id","name":"bastion.name"}]}`), nil
		})
		servers, err := client.FindServersByName(context.Background(), `^bastion\.name$`)
		Expect(err).NotTo(HaveOccurred())
		Expect(servers).To(HaveLen(1))
	})

	DescribeTable("ProjectID should use the authenticated project and fail closed", func(project *tokens.Project, extractionErr error, expectedError string) {
		provider := &gophercloud.ProviderClient{}
		Expect(provider.SetTokenAndAuthResult(projectAuthResult{project: project, err: extractionErr})).To(Succeed())
		factory := &OpenstackClientFactory{providerClient: provider}
		id, err := factory.ProjectID()
		if expectedError != "" {
			Expect(err).To(MatchError(expectedError))
			Expect(id).To(BeEmpty())
			if extractionErr != nil {
				Expect(errors.Is(err, extractionErr)).To(BeTrue())
			}
		} else {
			Expect(err).NotTo(HaveOccurred())
			Expect(id).To(Equal("project-id"))
		}
	},
		Entry("project-scoped token", &tokens.Project{ID: "project-id"}, nil, ""),
		Entry("unscoped token", (*tokens.Project)(nil), nil, "authenticated project ID is empty"),
		Entry("empty project ID", &tokens.Project{}, nil, "authenticated project ID is empty"),
		Entry("extraction failure", (*tokens.Project)(nil), errors.New("invalid token response"), "could not extract authenticated project: invalid token response"),
	)

	It("should reject a missing authentication result", func() {
		factory := &OpenstackClientFactory{providerClient: &gophercloud.ProviderClient{}}
		_, err := factory.ProjectID()
		Expect(err).To(MatchError("authentication result does not contain a project"))
	})

	It("should extract the project from a Keystone v3 authentication response", func() {
		result := tokens.CreateResult{}
		result.Header = http.Header{"X-Subject-Token": []string{"token"}}
		result.Body = map[string]any{"token": map[string]any{"project": map[string]any{"id": "project-id"}}}
		provider := &gophercloud.ProviderClient{}
		Expect(provider.SetTokenAndAuthResult(result)).To(Succeed())
		factory := &OpenstackClientFactory{providerClient: provider}
		id, err := factory.ProjectID()
		Expect(err).NotTo(HaveOccurred())
		Expect(id).To(Equal("project-id"))
	})
})

type projectAuthResult struct {
	project *tokens.Project
	err     error
}

func (projectAuthResult) ExtractTokenID() (string, error) { return "token", nil }

func (r projectAuthResult) ExtractProject() (*tokens.Project, error) { return r.project, r.err }
