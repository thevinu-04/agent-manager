// Copyright (c) 2026, WSO2 LLC. (https://www.wso2.com).
//
// WSO2 LLC. licenses this file to you under the Apache License,
// Version 2.0 (the "License"); you may not use this file except
// in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied.  See the License for the
// specific language governing permissions and limitations
// under the License.

package services

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/wso2/agent-manager/agent-manager-service/clients/openchoreosvc/client"
	"github.com/wso2/agent-manager/agent-manager-service/models"
	"github.com/wso2/agent-manager/agent-manager-service/repositories"
	"github.com/wso2/agent-manager/agent-manager-service/utils"
)

// Catalog paging, as the portal API documents it.
const (
	portalDefaultLimit = 20
	portalMaxLimit     = 100
)

// PortalChatKeyIssuer issues the per-user key a portal user chats with one version of an agent through.
type PortalChatKeyIssuer interface {
	IssuePortalChatKey(ctx context.Context, ouID, projectName, agentName, envName, userSub, listingID, publicationID string) (*models.IssueTestAPIKeyResponse, error)
}

// AgentEndpointsResolver resolves an agent's browser-reachable endpoint URLs in an environment.
type AgentEndpointsResolver interface {
	GetAgentEndpoints(ctx context.Context, ouID, projectName, agentName, environmentName string) (map[string]models.EndpointsResponse, error)
}

// PortalService serves the Agent Portal: the catalog of listed agents with their versions, and
// the chat keys portal users chat with a version through. Chat traffic itself never passes through it.
type PortalService interface {
	// ListAgents returns one page of the organization's listings that have at least one version,
	// newest update first.
	ListAgents(ctx context.Context, ouID string, filter models.AgentPortalListingFilter) (*models.PortalAgentPage, error)
	// GetAgent returns one listing with its versions. A listing with no versions is not found.
	GetAgent(ctx context.Context, ouID string, listingID uuid.UUID) (*models.PortalAgent, error)
	// IssueChatKey issues or rotates the user's key for one version, refusing an unavailable version.
	IssueChatKey(ctx context.Context, ouID string, listingID, publicationID uuid.UUID, userSub string) (*models.PortalChatKey, error)
}

type portalService struct {
	listingRepo  repositories.AgentPortalListingRepository
	repo         repositories.AgentPublicationRepository
	endpoints    AgentEndpointsResolver
	keys         PortalChatKeyIssuer
	availability *portalAvailability
}

// NewPortalService creates a PortalService.
func NewPortalService(
	listingRepo repositories.AgentPortalListingRepository,
	repo repositories.AgentPublicationRepository,
	agentConfigRepo repositories.AgentConfigRepository,
	ocClient client.OpenChoreoClient,
	endpoints AgentEndpointsResolver,
	keys PortalChatKeyIssuer,
	portalOrigin string,
	logger *slog.Logger,
) PortalService {
	return &portalService{
		listingRepo: listingRepo,
		repo:        repo,
		endpoints:   endpoints,
		keys:        keys,
		availability: &portalAvailability{
			agentConfigRepo: agentConfigRepo,
			ocClient:        ocClient,
			portalOrigin:    portalOrigin,
			logger:          logger,
		},
	}
}

func (s *portalService) ListAgents(ctx context.Context, ouID string, filter models.AgentPortalListingFilter) (*models.PortalAgentPage, error) {
	filter.Search = strings.TrimSpace(filter.Search)
	filter.Tag = strings.TrimSpace(filter.Tag)
	if filter.Limit <= 0 {
		filter.Limit = portalDefaultLimit
	}
	filter.Limit = min(filter.Limit, portalMaxLimit)
	filter.Offset = max(filter.Offset, 0)

	listings, total, err := s.listingRepo.ListPublished(ctx, ouID, filter)
	if err != nil {
		return nil, fmt.Errorf("failed to list published agents: %w", err)
	}
	tags, err := s.listingRepo.ListPublishedTags(ctx, ouID)
	if err != nil {
		return nil, fmt.Errorf("failed to list catalog tags: %w", err)
	}
	ids := make([]uuid.UUID, len(listings))
	for i := range listings {
		ids[i] = listings[i].ID
	}
	versions, err := s.repo.ListForListings(ctx, ouID, ids)
	if err != nil {
		return nil, fmt.Errorf("failed to list the published agents' versions: %w", err)
	}

	agents := s.availability.describe(ctx, ouID, listings, versions)
	return &models.PortalAgentPage{Agents: agents, Tags: tags, Total: total, Limit: filter.Limit, Offset: filter.Offset}, nil
}

func (s *portalService) GetAgent(ctx context.Context, ouID string, listingID uuid.UUID) (*models.PortalAgent, error) {
	listing, err := s.listing(ctx, ouID, listingID)
	if err != nil {
		return nil, err
	}
	versions, err := s.repo.ListForListings(ctx, ouID, []uuid.UUID{listing.ID})
	if err != nil {
		return nil, fmt.Errorf("failed to read the published agent's versions: %w", err)
	}
	return &s.availability.describe(ctx, ouID, []models.AgentPortalListing{*listing}, versions)[0], nil
}

func (s *portalService) IssueChatKey(
	ctx context.Context, ouID string, listingID, publicationID uuid.UUID, userSub string,
) (*models.PortalChatKey, error) {
	if userSub == "" {
		return nil, fmt.Errorf("%w: chat keys are issued to signed-in users only", utils.ErrUnauthorized)
	}
	listing, err := s.listing(ctx, ouID, listingID)
	if err != nil {
		return nil, err
	}
	version, err := s.repo.GetInListing(ctx, ouID, listing.ID, publicationID)
	if errors.Is(err, repositories.ErrAgentPublicationNotFound) {
		return nil, utils.ErrPortalAgentNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read the published version: %w", err)
	}
	// Unlike the catalog, a failed check is an error here: the caller is told, not guessed for.
	reason, err := s.availability.check(ctx, listing, version)
	if err != nil {
		return nil, err
	}
	if reason != "" {
		return nil, utils.ErrPortalAgentUnavailable
	}
	// Resolved from the environment for every key, so staff always reach the build deployed now,
	// and before the key, so a failure never leaves a key nobody can use.
	endpoints, err := s.endpoints.GetAgentEndpoints(ctx, ouID, listing.ProjectName, listing.AgentName, version.EnvironmentName)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve the agent's chat endpoint: %w", err)
	}
	chatURL := chatURLOf(endpoints)
	if chatURL == "" {
		return nil, utils.ErrPortalAgentUnavailable
	}

	key, err := s.keys.IssuePortalChatKey(ctx, ouID, listing.ProjectName, listing.AgentName, version.EnvironmentName,
		userSub, listing.ID.String(), version.ID.String())
	if err != nil {
		return nil, err
	}
	return &models.PortalChatKey{
		APIKey:           key.APIKey,
		ExpiresAt:        key.ExpiresAt,
		GatewayConnected: key.GatewayConnected != nil && *key.GatewayConnected,
		ChatURL:          chatURL,
	}, nil
}

// listing reads a listing the portal can show: one with at least one version.
func (s *portalService) listing(ctx context.Context, ouID string, listingID uuid.UUID) (*models.AgentPortalListing, error) {
	listing, err := s.listingRepo.GetPublishedByID(ctx, ouID, listingID)
	if errors.Is(err, repositories.ErrAgentPortalListingNotFound) {
		return nil, utils.ErrPortalAgentNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read the published agent: %w", err)
	}
	return listing, nil
}

// chatURLOf is the chat-api URL of the agent's first endpoint by name, as console Try-It picks it.
func chatURLOf(endpoints map[string]models.EndpointsResponse) string {
	names := make([]string, 0, len(endpoints))
	for name, ep := range endpoints {
		if ep.URL != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	slices.Sort(names)
	return strings.TrimSuffix(endpoints[names[0]].URL, "/") + "/chat"
}
