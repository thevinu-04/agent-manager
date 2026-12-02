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
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wso2/agent-manager/agent-manager-service/clients/clientmocks"
	"github.com/wso2/agent-manager/agent-manager-service/clients/openchoreosvc/client"
	"github.com/wso2/agent-manager/agent-manager-service/models"
	"github.com/wso2/agent-manager/agent-manager-service/repositories"
	"github.com/wso2/agent-manager/agent-manager-service/repositories/repomocks"
	"github.com/wso2/agent-manager/agent-manager-service/utils"
)

const (
	portalUserSub  = "staff-7"
	portalEUEnv    = "production-eu"
	portalEULabel  = "Production (EU)"
	portalChatHost = "https://gw.example.com/"
)

var portalEUEnvUUID = uuid.MustParse("1d3e5f70-2b4c-4d6e-8f90-a1b2c3d4e5f6")

// issuedKey is what the portal asked the API key service for.
type issuedKey struct {
	agentName, envName, userSub, listingID, publicationID string
}

// portalChatKeyRecorder stands in for the API key service. A nil IssuePortalChatKeyFunc fails
// the test: the path must not mint a key.
type portalChatKeyRecorder struct {
	t                      *testing.T
	IssuePortalChatKeyFunc func(k issuedKey) (*models.IssueTestAPIKeyResponse, error)
}

func (r *portalChatKeyRecorder) IssuePortalChatKey(
	_ context.Context, _, _, agentName, envName, userSub, listingID, publicationID string,
) (*models.IssueTestAPIKeyResponse, error) {
	if r.IssuePortalChatKeyFunc == nil {
		r.t.Fatalf("no chat key may be issued on this path (agent %s in %s)", agentName, envName)
	}
	return r.IssuePortalChatKeyFunc(issuedKey{agentName, envName, userSub, listingID, publicationID})
}

type endpointsFunc func(agentName, envName string) (map[string]models.EndpointsResponse, error)

func (f endpointsFunc) GetAgentEndpoints(_ context.Context, _, _, agentName, envName string) (map[string]models.EndpointsResponse, error) {
	return f(agentName, envName)
}

// portalFixture holds listed agents, one listing each with a version in the production
// environment. Every version is available unless a test says otherwise: deployed, API-key
// security on, CORS allowing the portal.
type portalFixture struct {
	t          *testing.T
	listings   []models.AgentPortalListing
	versions   []models.AgentPublication
	envs       []*models.EnvironmentResponse
	suspended  map[string]bool // by agent/environment
	configs    map[string]*models.AgentConfig
	lookupErr  map[string]error
	endpoints  map[string]map[string]models.EndpointsResponse // by agent/environment
	oc         *clientmocks.OpenChoreoClientMock
	listingsDB *repomocks.AgentPortalListingRepositoryMock
	repo       *repomocks.AgentPublicationRepositoryMock
	keys       *portalChatKeyRecorder
	listFilter models.AgentPortalListingFilter
}

func newPortalFixture(t *testing.T, agentNames ...string) *portalFixture {
	t.Helper()
	f := &portalFixture{
		t: t,
		envs: []*models.EnvironmentResponse{
			{UUID: pubEnvUUID.String(), Name: pubEnv, DisplayName: pubEnvLabel},
			{UUID: portalEUEnvUUID.String(), Name: portalEUEnv, DisplayName: portalEULabel},
		},
		suspended: map[string]bool{},
		configs:   map[string]*models.AgentConfig{},
		lookupErr: map[string]error{},
		endpoints: map[string]map[string]models.EndpointsResponse{},
		keys:      &portalChatKeyRecorder{t: t},
	}
	for _, name := range agentNames {
		f.listings = append(f.listings, models.AgentPortalListing{
			ID: uuid.New(), OUID: pubOUID, ProjectName: pubProject, AgentName: name, DisplayName: name, Tags: []string{"HR"},
		})
		f.configs[name] = &models.AgentConfig{
			EnableApiKeySecurity: true, CORSEnabled: true, CORSAllowOrigins: []string{pubOwnerOrigin, pubPortalOrigin},
		}
		f.addVersion(name, pubEnv, pubEnvUUID)
	}
	f.oc = &clientmocks.OpenChoreoClientMock{
		GetReleaseBindingRolloutFunc: func(_ context.Context, _, agentName, envName string) (client.ReleaseBindingRollout, error) {
			if err := f.lookupErr[agentName]; err != nil {
				return client.ReleaseBindingRollout{}, err
			}
			return client.ReleaseBindingRollout{Deployed: !f.suspended[agentName+"/"+envName]}, nil
		},
		ListEnvironmentsFunc: func(_ context.Context, ouID string) ([]*models.EnvironmentResponse, error) {
			assert.Equal(t, pubOUID, ouID)
			return f.envs, nil
		},
	}
	f.listingsDB = &repomocks.AgentPortalListingRepositoryMock{
		ListPublishedFunc: func(_ context.Context, ouID string, filter models.AgentPortalListingFilter) ([]models.AgentPortalListing, int64, error) {
			assert.Equal(t, pubOUID, ouID)
			f.listFilter = filter
			return f.listings, int64(len(f.listings)), nil
		},
		ListPublishedTagsFunc: func(_ context.Context, _ string) ([]string, error) { return []string{"HR", "IT"}, nil },
		GetPublishedByIDFunc: func(_ context.Context, ouID string, id uuid.UUID) (*models.AgentPortalListing, error) {
			for i := range f.listings {
				if f.listings[i].ID == id && f.listings[i].OUID == ouID {
					return &f.listings[i], nil
				}
			}
			return nil, repositories.ErrAgentPortalListingNotFound
		},
	}
	f.repo = &repomocks.AgentPublicationRepositoryMock{
		ListForListingsFunc: func(_ context.Context, ouID string, ids []uuid.UUID) ([]models.AgentPublication, error) {
			assert.Equal(t, pubOUID, ouID)
			var out []models.AgentPublication
			for _, id := range ids {
				for _, v := range f.versions {
					if v.ListingID == id {
						out = append(out, v)
					}
				}
			}
			return out, nil
		},
		GetInListingFunc: func(_ context.Context, ouID string, listingID, id uuid.UUID) (*models.AgentPublication, error) {
			assert.Equal(t, pubOUID, ouID)
			for i := range f.versions {
				if f.versions[i].ID == id && f.versions[i].ListingID == listingID {
					return &f.versions[i], nil
				}
			}
			return nil, repositories.ErrAgentPublicationNotFound
		},
	}
	return f
}

// addVersion publishes another environment of the named agent, after its existing versions.
func (f *portalFixture) addVersion(agentName, envName string, envUUID uuid.UUID) *models.AgentPublication {
	f.versions = append(f.versions, models.AgentPublication{
		ID: uuid.New(), ListingID: f.listing(agentName).ID, EnvironmentUUID: envUUID, EnvironmentName: envName,
	})
	f.endpoints[agentName+"/"+envName] = map[string]models.EndpointsResponse{
		"default": {Endpoint: models.Endpoint{URL: portalChatHost + envName + "/" + agentName}},
	}
	return &f.versions[len(f.versions)-1]
}

func (f *portalFixture) listing(agentName string) *models.AgentPortalListing {
	for i := range f.listings {
		if f.listings[i].AgentName == agentName {
			return &f.listings[i]
		}
	}
	f.t.Fatalf("no listing for %s", agentName)
	return nil
}

func (f *portalFixture) version(agentName, envName string) *models.AgentPublication {
	id := f.listing(agentName).ID
	for i := range f.versions {
		if f.versions[i].ListingID == id && f.versions[i].EnvironmentName == envName {
			return &f.versions[i]
		}
	}
	f.t.Fatalf("no %s version of %s", envName, agentName)
	return nil
}

func (f *portalFixture) svcWithOrigin(origin string) PortalService {
	configs := &repomocks.AgentConfigRepositoryMock{
		GetFunc: func(_ context.Context, _, _, agentName, _ string) (*models.AgentConfig, error) {
			if cfg := f.configs[agentName]; cfg != nil {
				return cfg, nil
			}
			return nil, repositories.ErrAgentConfigNotFound
		},
	}
	endpoints := endpointsFunc(func(agentName, envName string) (map[string]models.EndpointsResponse, error) {
		return f.endpoints[agentName+"/"+envName], nil
	})
	return NewPortalService(f.listingsDB, f.repo, configs, f.oc, endpoints, f.keys, origin, discardLogger())
}

func (f *portalFixture) svc() PortalService { return f.svcWithOrigin(pubPortalOrigin) }

func (f *portalFixture) allowKeys() *[]issuedKey {
	var issued []issuedKey
	f.keys.IssuePortalChatKeyFunc = func(k issuedKey) (*models.IssueTestAPIKeyResponse, error) {
		issued = append(issued, k)
		connected := true
		return &models.IssueTestAPIKeyResponse{APIKey: "key-value", ExpiresAt: "2026-11-23T10:42:00Z", GatewayConnected: &connected}, nil
	}
	return &issued
}

func (f *portalFixture) chatKey(t *testing.T, agentName, envName string) (*models.PortalChatKey, error) {
	t.Helper()
	return f.svc().IssueChatKey(publisherCtx(t), pubOUID, f.listing(agentName).ID, f.version(agentName, envName).ID, portalUserSub)
}

// reasons maps each agent to its versions' unavailable reasons ("" when available), in order.
func reasons(t *testing.T, page *models.PortalAgentPage) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, a := range page.Agents {
		rs := []string{}
		for _, v := range a.Versions {
			assert.Equal(t, v.Available, v.UnavailableReason == "", "a reason is set exactly when unavailable")
			rs = append(rs, v.UnavailableReason)
		}
		out[a.Listing.AgentName] = rs
	}
	return out
}

// ---- ListAgents ----

func TestPortalListGivesEachVersionItsAvailabilityAndReason(t *testing.T) {
	f := newPortalFixture(t, "ok", "suspended", "cors-drift", "oauth", "cors-off", "no-settings")
	f.suspended["suspended/"+pubEnv] = true
	f.configs["cors-drift"].CORSAllowOrigins = []string{pubOwnerOrigin}
	f.configs["oauth"].EnableApiKeySecurity, f.configs["oauth"].EnableOAuthSecurity = false, true
	f.configs["cors-off"].CORSEnabled = false
	f.configs["no-settings"] = nil // the platform defaults: API key on, CORS on, origin "*"

	page, err := f.svc().ListAgents(context.Background(), pubOUID, models.AgentPortalListingFilter{})
	require.NoError(t, err)
	off := models.PortalVersionAccessOff
	assert.Equal(t, map[string][]string{
		"ok": {""}, "suspended": {models.PortalVersionNotDeployed}, "cors-drift": {off}, "oauth": {off},
		"cors-off": {off}, "no-settings": {""},
	}, reasons(t, page))
	assert.Equal(t, []string{"HR", "IT"}, page.Tags)
	assert.EqualValues(t, 6, page.Total)
}

func TestPortalListGroupsVersionsUnderTheirAgentOldestFirst(t *testing.T) {
	f := newPortalFixture(t, "hr-helper", "it-helper")
	eu := f.addVersion("hr-helper", portalEUEnv, portalEUEnvUUID)
	f.suspended["hr-helper/"+pubEnv] = true

	page, err := f.svc().ListAgents(context.Background(), pubOUID, models.AgentPortalListingFilter{})
	require.NoError(t, err)
	require.Len(t, page.Agents, 2, "one entry per agent, however many versions")
	hr := page.Agents[0]
	require.Len(t, hr.Versions, 2)
	assert.Equal(t, f.version("hr-helper", pubEnv).ID, hr.Versions[0].Publication.ID)
	assert.Equal(t, pubEnvLabel, hr.Versions[0].Label)
	assert.Equal(t, eu.ID, hr.Versions[1].Publication.ID)
	assert.Equal(t, portalEULabel, hr.Versions[1].Label, "each version is labelled with its environment's display name")
	assert.True(t, hr.Available, "one available version makes the agent available")
	assert.Len(t, page.Agents[1].Versions, 1)
}

func TestPortalListShowsAnAgentWithNoAvailableVersionAsUnavailable(t *testing.T) {
	f := newPortalFixture(t, "hr-helper")
	f.addVersion("hr-helper", portalEUEnv, portalEUEnvUUID)
	f.suspended["hr-helper/"+pubEnv] = true
	f.suspended["hr-helper/"+portalEUEnv] = true

	page, err := f.svc().ListAgents(context.Background(), pubOUID, models.AgentPortalListingFilter{})
	require.NoError(t, err)
	require.Len(t, page.Agents, 1, "it stays listed")
	assert.False(t, page.Agents[0].Available)
}

func TestPortalListShowsAVersionWhoseLookupFailedAsUnavailable(t *testing.T) {
	f := newPortalFixture(t, "ok", "flaky")
	f.lookupErr["flaky"] = errors.New("openchoreo timeout")

	page, err := f.svc().ListAgents(context.Background(), pubOUID, models.AgentPortalListingFilter{})
	require.NoError(t, err, "one failed lookup does not fail the catalog")
	assert.Equal(t, map[string][]string{"ok": {""}, "flaky": {models.PortalVersionNotDeployed}}, reasons(t, page))
}

func TestPortalListFallsBackToEnvironmentNamesWhenEnvironmentsCannotBeListed(t *testing.T) {
	f := newPortalFixture(t, "ok")
	f.oc.ListEnvironmentsFunc = func(context.Context, string) ([]*models.EnvironmentResponse, error) {
		return nil, errors.New("openchoreo timeout")
	}

	page, err := f.svc().ListAgents(context.Background(), pubOUID, models.AgentPortalListingFilter{})
	require.NoError(t, err, "a label is not worth failing the catalog for")
	assert.Equal(t, pubEnv, page.Agents[0].Versions[0].Label)
}

func TestPortalListAppliesPagingDefaultsAndLimits(t *testing.T) {
	for name, tc := range map[string]struct {
		in, want models.AgentPortalListingFilter
	}{
		"defaults":            {models.AgentPortalListingFilter{}, models.AgentPortalListingFilter{Limit: 20}},
		"limit capped at 100": {models.AgentPortalListingFilter{Limit: 500}, models.AgentPortalListingFilter{Limit: 100}},
		"negative offset":     {models.AgentPortalListingFilter{Limit: 5, Offset: -3}, models.AgentPortalListingFilter{Limit: 5}},
		"search and tag trimmed": {
			models.AgentPortalListingFilter{Search: " leave ", Tag: " HR ", Limit: 10, Offset: 20},
			models.AgentPortalListingFilter{Search: "leave", Tag: "HR", Limit: 10, Offset: 20},
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newPortalFixture(t)
			page, err := f.svc().ListAgents(context.Background(), pubOUID, tc.in)
			require.NoError(t, err)
			assert.Equal(t, tc.want, f.listFilter)
			assert.Equal(t, tc.want.Limit, page.Limit)
			assert.Equal(t, tc.want.Offset, page.Offset)
		})
	}
}

func TestPortalListWithoutAConfiguredPortalListsEveryVersionUnavailable(t *testing.T) {
	f := newPortalFixture(t, "ok")
	f.oc.GetReleaseBindingRolloutFunc = nil // nothing to look up when no portal can reach the agent

	page, err := f.svcWithOrigin("").ListAgents(context.Background(), pubOUID, models.AgentPortalListingFilter{})
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"ok": {models.PortalVersionAccessOff}}, reasons(t, page))
}

func TestPortalListDoesNotMaskARepositoryError(t *testing.T) {
	boom := errors.New("database down")
	t.Run("listings", func(t *testing.T) {
		f := newPortalFixture(t)
		f.listingsDB.ListPublishedFunc = func(context.Context, string, models.AgentPortalListingFilter) ([]models.AgentPortalListing, int64, error) {
			return nil, 0, boom
		}
		_, err := f.svc().ListAgents(context.Background(), pubOUID, models.AgentPortalListingFilter{})
		assert.ErrorIs(t, err, boom)
	})
	t.Run("versions", func(t *testing.T) {
		f := newPortalFixture(t, "ok")
		f.repo.ListForListingsFunc = func(context.Context, string, []uuid.UUID) ([]models.AgentPublication, error) {
			return nil, boom
		}
		_, err := f.svc().ListAgents(context.Background(), pubOUID, models.AgentPortalListingFilter{})
		assert.ErrorIs(t, err, boom)
	})
}

// ---- GetAgent ----

func TestPortalGetAgent(t *testing.T) {
	t.Run("returns the agent and its versions", func(t *testing.T) {
		f := newPortalFixture(t, "ok")
		f.addVersion("ok", portalEUEnv, portalEUEnvUUID)
		agent, err := f.svc().GetAgent(context.Background(), pubOUID, f.listing("ok").ID)
		require.NoError(t, err)
		assert.Equal(t, "ok", agent.Listing.AgentName)
		assert.Len(t, agent.Versions, 2)
		assert.True(t, agent.Available)
	})
	t.Run("another organization's agent is not found", func(t *testing.T) {
		f := newPortalFixture(t, "ok")
		_, err := f.svc().GetAgent(context.Background(), "ou-other", f.listing("ok").ID)
		assert.ErrorIs(t, err, utils.ErrPortalAgentNotFound)
	})
	t.Run("a listing with no versions is not found", func(t *testing.T) {
		f := newPortalFixture(t, "ok")
		f.listingsDB.GetPublishedByIDFunc = func(context.Context, string, uuid.UUID) (*models.AgentPortalListing, error) {
			return nil, repositories.ErrAgentPortalListingNotFound // the repository hides it
		}
		_, err := f.svc().GetAgent(context.Background(), pubOUID, f.listing("ok").ID)
		assert.ErrorIs(t, err, utils.ErrPortalAgentNotFound)
	})
	t.Run("a repository error is not reported as not found", func(t *testing.T) {
		f := newPortalFixture(t, "ok")
		boom := errors.New("database down")
		f.listingsDB.GetPublishedByIDFunc = func(context.Context, string, uuid.UUID) (*models.AgentPortalListing, error) {
			return nil, boom
		}
		_, err := f.svc().GetAgent(context.Background(), pubOUID, f.listing("ok").ID)
		assert.ErrorIs(t, err, boom)
		assert.NotErrorIs(t, err, utils.ErrPortalAgentNotFound)
	})
}

// ---- IssueChatKey ----

func TestPortalChatKeyIssuesAKeyForTheVersionAndItsChatURL(t *testing.T) {
	f := newPortalFixture(t, "hr-helper")
	eu := f.addVersion("hr-helper", portalEUEnv, portalEUEnvUUID)
	f.endpoints["hr-helper/"+portalEUEnv] = map[string]models.EndpointsResponse{
		"zeta":    {Endpoint: models.Endpoint{URL: "https://gw.example.com/zeta"}},
		"default": {Endpoint: models.Endpoint{URL: "https://gw-eu.example.com/people/hr-helper/"}},
	}
	var got issuedKey
	f.keys.IssuePortalChatKeyFunc = func(k issuedKey) (*models.IssueTestAPIKeyResponse, error) {
		got = k
		return &models.IssueTestAPIKeyResponse{APIKey: "key-value", ExpiresAt: "2026-11-23T10:42:00Z"}, nil
	}

	key, err := f.chatKey(t, "hr-helper", portalEUEnv)
	require.NoError(t, err)
	assert.Equal(t, "https://gw-eu.example.com/people/hr-helper/chat", key.ChatURL,
		"the version's environment, first endpoint by name as Try-It picks it, with no double slash")
	assert.Equal(t, "key-value", key.APIKey)
	assert.False(t, key.GatewayConnected, "unknown connectivity is reported as not connected")
	assert.Equal(t, issuedKey{
		agentName: "hr-helper", envName: portalEUEnv, userSub: portalUserSub,
		listingID: f.listing("hr-helper").ID.String(), publicationID: eu.ID.String(),
	}, got, "one key per user and version, issued in the version's environment")
}

func TestPortalChatKeyServesAnAvailableVersionWhenAnotherIsUnavailable(t *testing.T) {
	f := newPortalFixture(t, "hr-helper")
	f.addVersion("hr-helper", portalEUEnv, portalEUEnvUUID)
	f.suspended["hr-helper/"+portalEUEnv] = true
	f.allowKeys()

	_, err := f.chatKey(t, "hr-helper", pubEnv)
	require.NoError(t, err)
	_, err = f.chatKey(t, "hr-helper", portalEUEnv)
	assert.ErrorIs(t, err, utils.ErrPortalAgentUnavailable)
}

func TestPortalChatKeyRefusesAnUnavailableVersionWithoutMintingAKey(t *testing.T) {
	for name, mutate := range map[string]func(f *portalFixture){
		"suspended":   func(f *portalFixture) { f.suspended["hr-helper/"+pubEnv] = true },
		"CORS drift":  func(f *portalFixture) { f.configs["hr-helper"].CORSAllowOrigins = []string{pubOwnerOrigin} },
		"API key off": func(f *portalFixture) { f.configs["hr-helper"].EnableApiKeySecurity = false },
		"no endpoint": func(f *portalFixture) { f.endpoints["hr-helper/"+pubEnv] = nil },
		"empty address": func(f *portalFixture) {
			f.endpoints["hr-helper/"+pubEnv]["default"] = models.EndpointsResponse{}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newPortalFixture(t, "hr-helper") // keys.IssuePortalChatKeyFunc stays nil
			mutate(f)

			_, err := f.chatKey(t, "hr-helper", pubEnv)
			assert.ErrorIs(t, err, utils.ErrPortalAgentUnavailable)
		})
	}
}

func TestPortalChatKeyReportsAFailedLookupAsAnError(t *testing.T) {
	f := newPortalFixture(t, "hr-helper")
	boom := errors.New("openchoreo timeout")
	f.lookupErr["hr-helper"] = boom

	_, err := f.chatKey(t, "hr-helper", pubEnv)
	assert.ErrorIs(t, err, boom, "the caller is told, not guessed for")
	assert.NotErrorIs(t, err, utils.ErrPortalAgentUnavailable)
}

func TestPortalChatKeyErrors(t *testing.T) {
	t.Run("an unknown listing is not found", func(t *testing.T) {
		f := newPortalFixture(t, "hr-helper")
		_, err := f.svc().IssueChatKey(publisherCtx(t), pubOUID, uuid.New(), f.version("hr-helper", pubEnv).ID, portalUserSub)
		assert.ErrorIs(t, err, utils.ErrPortalAgentNotFound)
	})
	t.Run("another listing's version is not found", func(t *testing.T) {
		f := newPortalFixture(t, "hr-helper", "it-helper")
		_, err := f.svc().IssueChatKey(publisherCtx(t), pubOUID, f.listing("hr-helper").ID,
			f.version("it-helper", pubEnv).ID, portalUserSub)
		assert.ErrorIs(t, err, utils.ErrPortalAgentNotFound)
	})
	t.Run("a caller with no user is refused before any lookup", func(t *testing.T) {
		f := newPortalFixture(t, "hr-helper")
		f.listingsDB.GetPublishedByIDFunc = nil
		_, err := f.svc().IssueChatKey(publisherCtx(t), pubOUID, f.listing("hr-helper").ID,
			f.version("hr-helper", pubEnv).ID, "")
		assert.ErrorIs(t, err, utils.ErrUnauthorized)
	})
	t.Run("a repository error is not reported as not found", func(t *testing.T) {
		f := newPortalFixture(t, "hr-helper")
		boom := errors.New("database down")
		f.repo.GetInListingFunc = func(context.Context, string, uuid.UUID, uuid.UUID) (*models.AgentPublication, error) {
			return nil, boom
		}
		_, err := f.chatKey(t, "hr-helper", pubEnv)
		assert.ErrorIs(t, err, boom)
		assert.NotErrorIs(t, err, utils.ErrPortalAgentNotFound)
	})
	t.Run("no gateway for the environment is passed through", func(t *testing.T) {
		f := newPortalFixture(t, "hr-helper")
		f.keys.IssuePortalChatKeyFunc = func(issuedKey) (*models.IssueTestAPIKeyResponse, error) {
			return nil, utils.ErrGatewayNotFound
		}
		_, err := f.chatKey(t, "hr-helper", pubEnv)
		assert.ErrorIs(t, err, utils.ErrGatewayNotFound)
	})
	t.Run("a connected gateway is reported", func(t *testing.T) {
		f := newPortalFixture(t, "hr-helper")
		f.allowKeys()
		key, err := f.chatKey(t, "hr-helper", pubEnv)
		require.NoError(t, err)
		assert.True(t, key.GatewayConnected)
	})
}
