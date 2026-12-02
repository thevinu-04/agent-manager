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
	"sync"

	"github.com/google/uuid"

	"github.com/wso2/agent-manager/agent-manager-service/clients/openchoreosvc/client"
	"github.com/wso2/agent-manager/agent-manager-service/models"
	"github.com/wso2/agent-manager/agent-manager-service/repositories"
)

// portalAvailabilityLookups bounds the version checks one request runs at once.
const portalAvailabilityLookups = 8

// portalAvailability decides whether portal users can chat with a version now. The portal
// catalog and the owner's Agent Portal page share it, so both show the same reasons.
type portalAvailability struct {
	agentConfigRepo repositories.AgentConfigRepository
	ocClient        client.OpenChoreoClient
	// portalOrigin is PORTAL_PUBLIC_ORIGIN; with none, no version is reachable from a portal.
	portalOrigin string
	logger       *slog.Logger
}

// describe groups versions under their listings, in the listings' order, and checks each version.
// A failed check marks only that version unavailable, so one bad lookup never hides a page.
// versions must be grouped by listing and oldest first, as ListForListings returns them.
func (a *portalAvailability) describe(
	ctx context.Context, ouID string, listings []models.AgentPortalListing, versions []models.AgentPublication,
) []models.PortalAgent {
	byListing := make(map[uuid.UUID][]models.PortalAgentVersion, len(listings))
	for _, v := range versions {
		byListing[v.ListingID] = append(byListing[v.ListingID], models.PortalAgentVersion{Publication: v})
	}
	labels := a.environmentLabels(ctx, ouID)

	agents := make([]models.PortalAgent, len(listings))
	sem := make(chan struct{}, portalAvailabilityLookups)
	var wg sync.WaitGroup
	for i := range listings {
		agents[i] = models.PortalAgent{Listing: listings[i], Versions: byListing[listings[i].ID]}
		if agents[i].Versions == nil {
			agents[i].Versions = []models.PortalAgentVersion{}
		}
		for j := range agents[i].Versions {
			version := &agents[i].Versions[j]
			version.Label = labels[version.Publication.EnvironmentUUID]
			if version.Label == "" {
				version.Label = version.Publication.EnvironmentName
			}
			wg.Add(1)
			go func(listing *models.AgentPortalListing) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				reason, err := a.check(ctx, listing, &version.Publication)
				if err != nil {
					// The chat-key call checks again and reports the error there.
					a.logger.Warn("Could not check an Agent Portal version's availability; showing it as unavailable",
						"ouID", ouID, "listingId", listing.ID, "publicationId", version.Publication.ID,
						"agentName", listing.AgentName, "environment", version.Publication.EnvironmentName, "error", err)
					reason = models.PortalVersionNotDeployed
				}
				version.Available = reason == ""
				version.UnavailableReason = reason
			}(&agents[i].Listing)
		}
	}
	wg.Wait()

	for i := range agents {
		for _, v := range agents[i].Versions {
			agents[i].Available = agents[i].Available || v.Available
		}
	}
	return agents
}

// check returns why portal users cannot chat with the version now, or "" when they can: it must
// be deployed and not suspended, and its settings must still let the portal's browser tabs in
// with an API key.
func (a *portalAvailability) check(ctx context.Context, listing *models.AgentPortalListing, version *models.AgentPublication) (string, error) {
	if a.portalOrigin == "" {
		return models.PortalVersionAccessOff, nil
	}
	envName := version.EnvironmentName
	rollout, err := a.ocClient.GetReleaseBindingRollout(ctx, listing.OUID, listing.AgentName, envName)
	if err != nil {
		return "", fmt.Errorf("failed to read the agent's deployment in %s: %w", envName, err)
	}
	if !rollout.Deployed {
		return models.PortalVersionNotDeployed, nil
	}
	var existing *models.AgentConfig
	switch cfg, err := a.agentConfigRepo.Get(ctx, listing.OUID, listing.ProjectName, listing.AgentName, envName); {
	case errors.Is(err, repositories.ErrAgentConfigNotFound):
	case err != nil:
		return "", fmt.Errorf("failed to read the agent's settings in %s: %w", envName, err)
	default:
		existing = cfg
	}
	apiCfg := resolveAPIConfig(existing, nil, nil, nil, nil, true)
	if !apiCfg.EnableApiKeySecurity || apiCfg.EnableOAuthSecurity ||
		!apiCfg.CORSEnabled || !originAllowed(apiCfg.CORSAllowOrigins, a.portalOrigin) {
		return models.PortalVersionAccessOff, nil
	}
	return "", nil
}

// environmentLabels maps the organization's environments to their display names. On failure it
// returns none, and callers fall back to the environment name recorded with the version.
func (a *portalAvailability) environmentLabels(ctx context.Context, ouID string) map[uuid.UUID]string {
	labels := map[uuid.UUID]string{}
	envs, err := a.ocClient.ListEnvironments(ctx, ouID)
	if err != nil {
		a.logger.Warn("Could not list environments for Agent Portal version labels; using environment names",
			"ouID", ouID, "error", err)
		return labels
	}
	for _, env := range envs {
		id, err := uuid.Parse(env.UUID)
		if err != nil {
			continue
		}
		labels[id] = env.DisplayName
		if labels[id] == "" {
			labels[id] = env.Name
		}
	}
	return labels
}
