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
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/wso2/agent-manager/agent-manager-service/audit"
	"github.com/wso2/agent-manager/agent-manager-service/clients/clientmocks"
	"github.com/wso2/agent-manager/agent-manager-service/clients/openchoreosvc/client"
	"github.com/wso2/agent-manager/agent-manager-service/middleware/jwtassertion"
	"github.com/wso2/agent-manager/agent-manager-service/models"
	"github.com/wso2/agent-manager/agent-manager-service/rbac"
	"github.com/wso2/agent-manager/agent-manager-service/repositories"
	"github.com/wso2/agent-manager/agent-manager-service/repositories/repomocks"
	"github.com/wso2/agent-manager/agent-manager-service/spec"
	"github.com/wso2/agent-manager/agent-manager-service/utils"
)

const (
	pubOUID         = "ou-portal"
	pubProject      = "people"
	pubAgent        = "hr-helper"
	pubEnv          = "production"
	pubEnvLabel     = "Production"
	pubPortalOrigin = "https://portal.example.com"
	pubOwnerOrigin  = "http://localhost:3000"
	pubPublisherSub = "user-1"
)

var (
	pubEnvUUID   = uuid.MustParse("6f1c2c64-6a51-4f0e-9f53-2f2b5c0f6a11")
	pubListingID = uuid.MustParse("0b8d1f0e-3c2a-4c55-9a3e-7d1b2c3d4e5f")
)

// deploySettingsRecorder stands in for the agent service's deploy-settings save. Like the real
// one, a CORS change is persisted, so a later read of the agent's config sees it. A nil
// UpdateAgentDeploySettingsFunc fails the test: the path must not change the agent's CORS.
type deploySettingsRecorder struct {
	t                             *testing.T
	config                        **models.AgentConfig
	UpdateAgentDeploySettingsFunc func(req *spec.UpdateAgentDeploySettingsRequest) error
	origins                       [][]string
	environments                  []string
}

func (d *deploySettingsRecorder) UpdateAgentDeploySettings(
	_ context.Context, _, _, _ string, req *spec.UpdateAgentDeploySettingsRequest,
) error {
	if d.UpdateAgentDeploySettingsFunc == nil {
		d.t.Fatalf("the agent's CORS must not change on this path, but it was set to %v", req.CorsConfig.AllowOrigin)
	}
	d.origins = append(d.origins, req.CorsConfig.AllowOrigin)
	d.environments = append(d.environments, req.EnvironmentName)
	if err := d.UpdateAgentDeploySettingsFunc(req); err != nil {
		return err
	}
	(*d.config).CORSAllowOrigins = req.CorsConfig.AllowOrigin
	return nil
}

// publicationFixture is an eligible chat-api agent deployed in a production environment, with a
// listing but no versions yet. Tests change the fields before calling svc().
type publicationFixture struct {
	t        *testing.T
	agent    *models.AgentResponse
	env      *models.EnvironmentResponse
	listing  *models.AgentPortalListing
	config   *models.AgentConfig
	deployed bool
	oc       *clientmocks.OpenChoreoClientMock
	configs  *repomocks.AgentConfigRepositoryMock
	listings *repomocks.AgentPortalListingRepositoryMock
	repo     *repomocks.AgentPublicationRepositoryMock
	deploy   *deploySettingsRecorder
	added    []*models.AgentPublication
	saved    []*models.AgentPortalListing
	txs      int
}

func newPublicationFixture(t *testing.T) *publicationFixture {
	t.Helper()
	f := &publicationFixture{
		t: t,
		agent: &models.AgentResponse{
			Name:         pubAgent,
			ProjectName:  pubProject, // getAgent treats an agent in another project as missing
			Provisioning: models.Provisioning{Type: string(utils.InternalAgent)},
			Type:         models.AgentType{Type: string(utils.AgentTypeAPI), SubType: string(utils.AgentSubTypeChatAPI)},
		},
		env: &models.EnvironmentResponse{UUID: pubEnvUUID.String(), Name: pubEnv, DisplayName: pubEnvLabel, IsProduction: true},
		listing: &models.AgentPortalListing{
			ID: pubListingID, OUID: pubOUID, ProjectName: pubProject, AgentName: pubAgent,
			DisplayName: "HR Helper", Tags: []string{"HR"},
		},
		config:   &models.AgentConfig{EnableApiKeySecurity: true, CORSEnabled: true, CORSAllowOrigins: []string{pubOwnerOrigin}},
		deployed: true,
	}
	f.oc = &clientmocks.OpenChoreoClientMock{
		GetComponentFunc: func(_ context.Context, _, _, _ string) (*models.AgentResponse, error) {
			return f.agent, nil
		},
		GetEnvironmentFunc: func(_ context.Context, _, _ string) (*models.EnvironmentResponse, error) {
			return f.env, nil
		},
		ListEnvironmentsFunc: func(_ context.Context, _ string) ([]*models.EnvironmentResponse, error) {
			return []*models.EnvironmentResponse{f.env}, nil
		},
		GetReleaseBindingRolloutFunc: func(_ context.Context, _, _, _ string) (client.ReleaseBindingRollout, error) {
			return client.ReleaseBindingRollout{Deployed: f.deployed}, nil
		},
	}
	f.configs = &repomocks.AgentConfigRepositoryMock{
		GetFunc: func(_ context.Context, _, _, _, _ string) (*models.AgentConfig, error) {
			if f.config == nil {
				return nil, repositories.ErrAgentConfigNotFound
			}
			return f.config, nil
		},
	}
	f.listings = &repomocks.AgentPortalListingRepositoryMock{
		GetByAgentFunc: func(_ context.Context, ouID, _, _ string) (*models.AgentPortalListing, error) {
			assert.Equal(t, pubOUID, ouID)
			if f.listing == nil {
				return nil, repositories.ErrAgentPortalListingNotFound
			}
			return f.listing, nil
		},
		SaveFunc: func(_ context.Context, l *models.AgentPortalListing) (*models.AgentPortalListing, error) {
			f.saved = append(f.saved, l)
			out := *l
			out.ID = pubListingID
			return &out, nil
		},
	}
	f.listings.WithTxFunc = func(*gorm.DB) repositories.AgentPortalListingRepository { return f.listings }
	f.repo = &repomocks.AgentPublicationRepositoryMock{
		GetFunc: func(_ context.Context, _, _, _ string, _ uuid.UUID) (*models.AgentPublication, error) {
			return nil, repositories.ErrAgentPublicationNotFound
		},
		AddFunc: func(_ context.Context, ouID, _, _ string, v *models.AgentPublication) (*models.AgentPublication, bool, error) {
			assert.Equal(t, pubOUID, ouID)
			f.added = append(f.added, v)
			out := *v
			out.ID = uuid.New()
			out.ListingID = pubListingID
			return &out, true, nil
		},
		ListForListingsFunc: func(_ context.Context, _ string, _ []uuid.UUID) ([]models.AgentPublication, error) {
			return []models.AgentPublication{}, nil
		},
	}
	f.repo.WithTxFunc = func(*gorm.DB) repositories.AgentPublicationRepository { return f.repo }
	f.deploy = &deploySettingsRecorder{t: t, config: &f.config}
	return f
}

func (f *publicationFixture) svc() AgentPublicationService {
	return f.svcWithOrigin(pubPortalOrigin)
}

func (f *publicationFixture) svcWithOrigin(origin string) AgentPublicationService {
	tx := func(_ context.Context, fn func(tx *gorm.DB) error) error {
		f.txs++
		return fn(nil)
	}
	return NewAgentPublicationService(f.listings, f.repo, f.configs, f.oc, f.deploy, tx, origin, discardLogger())
}

// allowCORSChanges lets the path change the agent's CORS, as the real deploy-settings save would.
func (f *publicationFixture) allowCORSChanges() {
	f.deploy.UpdateAgentDeploySettingsFunc = func(*spec.UpdateAgentDeploySettingsRequest) error { return nil }
}

// publisherCtx is an owner allowed to publish: both environment tiers, as the production check needs.
func publisherCtx(t *testing.T) context.Context {
	t.Helper()
	return publisherCtxOn(auditableCtx(t))
}

func publisherCtxOn(ctx context.Context) context.Context {
	return jwtassertion.ContextWithTokenClaimsAndScope(ctx, &jwtassertion.TokenClaims{
		Sub:   pubPublisherSub,
		OuId:  pubOUID,
		Scope: audit.ScopesOf([]rbac.Permission{rbac.AgentEnvNonProduction, rbac.AgentEnvProduction}),
	})
}

// A caller allowed to publish, on a context with no audit recorder.
func unrecordedPublisherCtx() context.Context {
	return publisherCtxOn(context.Background())
}

// recordedPublisherCtx is publisherCtx with a recorder the test can read.
func recordedPublisherCtx() (context.Context, *captureRecorder) {
	recorder := newCaptureRecorder()
	return publisherCtxOn(audit.WithRecorder(context.Background(), recorder)), recorder
}

// completion is the last event the recorder saw: the outcome a completed attempt records.
func completion(t *testing.T, r *captureRecorder, action audit.Action) audit.Event {
	t.Helper()
	require.NotEmpty(t, r.events, "nothing was recorded")
	last := r.events[len(r.events)-1]
	require.Equal(t, action, last.Action)
	return last
}

func validListing() models.AgentPortalListingRequest {
	return models.AgentPortalListingRequest{DisplayName: "HR Helper", Description: "Leave and benefits", Tags: []string{"HR"}}
}

func checkByID(t *testing.T, checks []models.AgentPublicationCheck, id string) models.AgentPublicationCheck {
	t.Helper()
	for _, c := range checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no %s check in %+v", id, checks)
	return models.AgentPublicationCheck{}
}

// ---- GetPublication ----

func TestAgentPublicationGetReportsEveryCheckAndThisEnvironmentsVersion(t *testing.T) {
	f := newPublicationFixture(t)
	version := &models.AgentPublication{ID: uuid.New(), ListingID: pubListingID, EnvironmentUUID: pubEnvUUID}
	f.repo.GetFunc = func(_ context.Context, _, _, _ string, envUUID uuid.UUID) (*models.AgentPublication, error) {
		assert.Equal(t, pubEnvUUID, envUUID, "only this environment's version is read")
		return version, nil
	}

	// A plain context: reading needs no environment-tier permission.
	status, err := f.svc().GetPublication(context.Background(), pubOUID, pubProject, pubAgent, pubEnv)
	require.NoError(t, err)
	assert.Same(t, version, status.Publication)
	assert.True(t, status.Eligible())
	ids := make([]string, 0, len(status.Checks))
	for _, c := range status.Checks {
		ids = append(ids, c.ID)
		assert.Empty(t, c.Reason, "a passed check has no reason")
	}
	assert.Equal(t, []string{
		models.PublicationCheckProductionEnvironment, models.PublicationCheckChatAPI, models.PublicationCheckDeployed,
		models.PublicationCheckAPIKeySecurity, models.PublicationCheckCORSEnabled,
	}, ids)
}

func TestAgentPublicationGetReportsAnUnpublishedEnvironment(t *testing.T) {
	f := newPublicationFixture(t)

	status, err := f.svc().GetPublication(context.Background(), pubOUID, pubProject, pubAgent, pubEnv)
	require.NoError(t, err)
	assert.Nil(t, status.Publication)
}

func TestAgentPublicationEligibilityNamesEachFailedCheck(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(f *publicationFixture)
		failed []string
	}{
		{
			"non-production environment", func(f *publicationFixture) { f.env.IsProduction = false },
			[]string{models.PublicationCheckProductionEnvironment},
		},
		{
			"custom-api agent", func(f *publicationFixture) { f.agent.Type.SubType = string(utils.AgentSubTypeCustomAPI) },
			[]string{models.PublicationCheckChatAPI},
		},
		{"external agent", func(f *publicationFixture) {
			f.agent.Provisioning.Type = string(utils.ExternalAgent)
			f.oc.GetReleaseBindingRolloutFunc = nil // an external agent has no release binding to read
		}, []string{models.PublicationCheckChatAPI, models.PublicationCheckDeployed}},
		{
			"undeployed or suspended", func(f *publicationFixture) { f.deployed = false },
			[]string{models.PublicationCheckDeployed},
		},
		{
			"API-key security off", func(f *publicationFixture) { f.config.EnableApiKeySecurity = false },
			[]string{models.PublicationCheckAPIKeySecurity},
		},
		{"OAuth security", func(f *publicationFixture) {
			f.config.EnableApiKeySecurity, f.config.EnableOAuthSecurity = false, true
		}, []string{models.PublicationCheckAPIKeySecurity}},
		{
			"CORS disabled", func(f *publicationFixture) { f.config.CORSEnabled = false },
			[]string{models.PublicationCheckCORSEnabled},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newPublicationFixture(t)
			tc.mutate(f)

			status, err := f.svc().GetPublication(context.Background(), pubOUID, pubProject, pubAgent, pubEnv)
			require.NoError(t, err)
			assert.False(t, status.Eligible())
			for _, c := range status.Checks {
				shouldFail := false
				for _, id := range tc.failed {
					shouldFail = shouldFail || c.ID == id
				}
				assert.Equal(t, !shouldFail, c.Passed, c.ID)
				if shouldFail {
					assert.NotEmpty(t, c.Reason, "a failed check says why: %s", c.ID)
				}
			}
		})
	}
}

func TestAgentPublicationEligibilityUsesDefaultsWhenTheEnvironmentHasNoSettingsYet(t *testing.T) {
	f := newPublicationFixture(t)
	f.config = nil

	status, err := f.svc().GetPublication(context.Background(), pubOUID, pubProject, pubAgent, pubEnv)
	require.NoError(t, err)
	assert.True(t, checkByID(t, status.Checks, models.PublicationCheckAPIKeySecurity).Passed, "API-key security is on by default")
	assert.True(t, checkByID(t, status.Checks, models.PublicationCheckCORSEnabled).Passed, "CORS is on by default")
}

func TestAgentPublicationGetDoesNotMaskLookupErrors(t *testing.T) {
	boom := errors.New("openchoreo unavailable")
	t.Run("deployment state", func(t *testing.T) {
		f := newPublicationFixture(t)
		f.oc.GetReleaseBindingRolloutFunc = func(_ context.Context, _, _, _ string) (client.ReleaseBindingRollout, error) {
			return client.ReleaseBindingRollout{}, boom
		}
		_, err := f.svc().GetPublication(context.Background(), pubOUID, pubProject, pubAgent, pubEnv)
		assert.ErrorIs(t, err, boom, "a failed lookup is an error, not a failed check")
	})
	t.Run("version", func(t *testing.T) {
		f := newPublicationFixture(t)
		f.repo.GetFunc = func(_ context.Context, _, _, _ string, _ uuid.UUID) (*models.AgentPublication, error) {
			return nil, boom
		}
		_, err := f.svc().GetPublication(context.Background(), pubOUID, pubProject, pubAgent, pubEnv)
		assert.ErrorIs(t, err, boom)
		assert.NotErrorIs(t, err, utils.ErrAgentNotPublished)
	})
	t.Run("missing agent", func(t *testing.T) {
		f := newPublicationFixture(t)
		f.oc.GetComponentFunc = func(_ context.Context, _, _, _ string) (*models.AgentResponse, error) {
			return nil, utils.ErrNotFound
		}
		_, err := f.svc().GetPublication(context.Background(), pubOUID, pubProject, pubAgent, pubEnv)
		assert.ErrorIs(t, err, utils.ErrAgentNotFound)
	})
}

// ---- GetListing ----

func TestGetListingReportsEachVersionsAvailabilityAndLabel(t *testing.T) {
	f := newPublicationFixture(t)
	f.config.CORSAllowOrigins = []string{pubPortalOrigin}
	euUUID := uuid.New()
	older := models.AgentPublication{ID: uuid.New(), ListingID: pubListingID, EnvironmentUUID: pubEnvUUID, EnvironmentName: pubEnv}
	newer := models.AgentPublication{ID: uuid.New(), ListingID: pubListingID, EnvironmentUUID: euUUID, EnvironmentName: "production-eu"}
	f.repo.ListForListingsFunc = func(_ context.Context, ouID string, ids []uuid.UUID) ([]models.AgentPublication, error) {
		assert.Equal(t, pubOUID, ouID)
		assert.Equal(t, []uuid.UUID{pubListingID}, ids)
		return []models.AgentPublication{older, newer}, nil
	}
	f.oc.GetReleaseBindingRolloutFunc = func(_ context.Context, _, _, envName string) (client.ReleaseBindingRollout, error) {
		return client.ReleaseBindingRollout{Deployed: envName == pubEnv}, nil
	}

	agent, err := f.svc().GetListing(context.Background(), pubOUID, pubProject, pubAgent)
	require.NoError(t, err)
	assert.Equal(t, pubListingID, agent.Listing.ID)
	require.Len(t, agent.Versions, 2)
	assert.Equal(t, older.ID, agent.Versions[0].Publication.ID, "oldest first, as the repository returns them")
	assert.True(t, agent.Versions[0].Available)
	assert.Empty(t, agent.Versions[0].UnavailableReason)
	assert.Equal(t, pubEnvLabel, agent.Versions[0].Label, "the environment's display name")
	assert.False(t, agent.Versions[1].Available)
	assert.Equal(t, models.PortalVersionNotDeployed, agent.Versions[1].UnavailableReason)
	assert.Equal(t, "production-eu", agent.Versions[1].Label, "an environment it cannot find keeps its recorded name")
	assert.True(t, agent.Available, "one available version makes the agent available")
}

func TestGetListingReportsAnAgentWithoutAListing(t *testing.T) {
	f := newPublicationFixture(t)
	f.listing = nil

	_, err := f.svc().GetListing(context.Background(), pubOUID, pubProject, pubAgent)
	assert.ErrorIs(t, err, utils.ErrAgentPortalListingNotFound)
}

func TestGetListingShowsAListingWithNoVersions(t *testing.T) {
	f := newPublicationFixture(t)

	agent, err := f.svc().GetListing(context.Background(), pubOUID, pubProject, pubAgent)
	require.NoError(t, err)
	assert.Empty(t, agent.Versions)
	assert.NotNil(t, agent.Versions, "an empty list, not null")
	assert.False(t, agent.Available)
}

// ---- SaveListing ----

func TestSaveListingTrimsAndRecordsWhoSavedIt(t *testing.T) {
	f := newPublicationFixture(t)
	ctx, recorder := recordedPublisherCtx()
	req := models.AgentPortalListingRequest{DisplayName: "  HR Helper  ", Description: " Leave ", Tags: []string{" HR ", "Benefits"}}

	listing, err := f.svc().SaveListing(ctx, pubOUID, pubProject, pubAgent, req)
	require.NoError(t, err)
	assert.Equal(t, pubListingID, listing.ID)
	require.Len(t, f.saved, 1)
	saved := f.saved[0]
	assert.Equal(t, pubOUID, saved.OUID)
	assert.Equal(t, pubProject, saved.ProjectName)
	assert.Equal(t, pubAgent, saved.AgentName)
	assert.Equal(t, "HR Helper", saved.DisplayName)
	assert.Equal(t, "Leave", saved.Description)
	assert.Equal(t, []string{"HR", "Benefits"}, saved.Tags)
	assert.Equal(t, pubPublisherSub, saved.PublishedBy)

	done := completion(t, recorder, audit.ActionAgentSavePortalListing)
	assert.Equal(t, audit.OutcomeSuccess, done.Outcome)
	assert.Equal(t, pubListingID.String(), done.Details["listingId"])
}

func TestSaveListingValidatesBeforeLookingAnythingUp(t *testing.T) {
	tooManyTags := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k"}
	tests := map[string]models.AgentPortalListingRequest{
		"blank display name":  {DisplayName: "   "},
		"long display name":   {DisplayName: strings.Repeat("a", 101)},
		"long description":    {DisplayName: "HR", Description: strings.Repeat("a", 1001)},
		"tag with a symbol":   {DisplayName: "HR", Tags: []string{"H&R"}},
		"tag starting with -": {DisplayName: "HR", Tags: []string{"-HR"}},
		"long tag":            {DisplayName: "HR", Tags: []string{strings.Repeat("a", 33)}},
		"duplicate tag":       {DisplayName: "HR", Tags: []string{"HR", " HR"}},
		"too many tags":       {DisplayName: "HR", Tags: tooManyTags},
	}
	for name, req := range tests {
		t.Run(name, func(t *testing.T) {
			f := newPublicationFixture(t)
			f.oc = &clientmocks.OpenChoreoClientMock{} // any lookup panics

			_, err := f.svc().SaveListing(publisherCtx(t), pubOUID, pubProject, pubAgent, req)
			assert.NotNil(t, utils.IsValidationError(err), "want a validation error, got %v", err)
			assert.Empty(t, f.saved)
		})
	}
}

func TestSaveListingRefusesAMissingAgent(t *testing.T) {
	f := newPublicationFixture(t)
	f.oc.GetComponentFunc = func(_ context.Context, _, _, _ string) (*models.AgentResponse, error) {
		return nil, utils.ErrNotFound
	}

	_, err := f.svc().SaveListing(publisherCtx(t), pubOUID, pubProject, pubAgent, validListing())
	assert.ErrorIs(t, err, utils.ErrAgentNotFound)
	assert.Empty(t, f.saved)
}

func TestSaveListingIsRefusedWhenItCannotBeRecorded(t *testing.T) {
	f := newPublicationFixture(t)

	_, err := f.svc().SaveListing(unrecordedPublisherCtx(), pubOUID, pubProject, pubAgent, validListing())
	assert.ErrorIs(t, err, audit.ErrRecorderUnavailable)
	assert.Empty(t, f.saved)
}

func TestSaveListingRecordsAFailedSave(t *testing.T) {
	f := newPublicationFixture(t)
	boom := errors.New("database down")
	f.listings.SaveFunc = func(context.Context, *models.AgentPortalListing) (*models.AgentPortalListing, error) {
		return nil, boom
	}
	ctx, recorder := recordedPublisherCtx()

	_, err := f.svc().SaveListing(ctx, pubOUID, pubProject, pubAgent, validListing())
	assert.ErrorIs(t, err, boom)
	assert.Equal(t, audit.OutcomeFailure, completion(t, recorder, audit.ActionAgentSavePortalListing).Outcome)
}

// ---- RemoveListing ----

func TestRemoveListingRemovesEveryVersionAndCleansUpTheOriginsPublishingAdded(t *testing.T) {
	f := newPublicationFixture(t)
	f.allowCORSChanges()
	f.config.CORSAllowOrigins = []string{pubOwnerOrigin, pubPortalOrigin}
	f.repo.DeleteForAgentFunc = func(_ context.Context, ouID, projectName, agentName string) ([]models.AgentPublication, error) {
		assert.Equal(t, []string{pubOUID, pubProject, pubAgent}, []string{ouID, projectName, agentName})
		return []models.AgentPublication{
			{EnvironmentName: pubEnv, CORSOriginAdded: true},
			{EnvironmentName: "production-eu", CORSOriginAdded: false}, // the owner's origin: left alone
		}, nil
	}
	f.listings.DeleteFunc = func(_ context.Context, ouID, _, _ string) (*models.AgentPortalListing, error) {
		assert.Equal(t, pubOUID, ouID)
		return f.listing, nil
	}
	ctx, recorder := recordedPublisherCtx()

	require.NoError(t, f.svc().RemoveListing(ctx, pubOUID, pubProject, pubAgent))
	assert.Equal(t, 1, f.txs, "the versions and the listing go together")
	assert.Len(t, f.repo.DeleteForAgentCalls(), 1)
	assert.Len(t, f.listings.DeleteCalls(), 1)
	assert.Equal(t, []string{pubEnv}, f.deploy.environments, "only the origin publishing added is removed")
	assert.Equal(t, [][]string{{pubOwnerOrigin}}, f.deploy.origins)

	done := completion(t, recorder, audit.ActionAgentRemovePortalListing)
	assert.Equal(t, audit.OutcomeSuccess, done.Outcome)
	assert.Equal(t, []string{pubEnv, "production-eu"}, done.Details["environments"])
	assert.Equal(t, 1, done.Details["corsOriginsRemoved"])
	assert.Equal(t, 0, done.Details["corsOriginsLeft"])
	assert.Equal(t, pubListingID.String(), done.Details["listingId"])
}

func TestRemoveListingSucceedsWhenAnOriginCannotBeRemoved(t *testing.T) {
	f := newPublicationFixture(t)
	f.config.CORSAllowOrigins = []string{pubPortalOrigin} // the only origin: CORS must not change
	f.repo.DeleteForAgentFunc = func(context.Context, string, string, string) ([]models.AgentPublication, error) {
		return []models.AgentPublication{{EnvironmentName: pubEnv, CORSOriginAdded: true}}, nil
	}
	f.listings.DeleteFunc = func(context.Context, string, string, string) (*models.AgentPortalListing, error) {
		return f.listing, nil
	}
	ctx, recorder := recordedPublisherCtx()

	require.NoError(t, f.svc().RemoveListing(ctx, pubOUID, pubProject, pubAgent), "the listing is gone, so it succeeded")
	assert.Equal(t, 1, completion(t, recorder, audit.ActionAgentRemovePortalListing).Details["corsOriginsLeft"])
}

func TestRemoveListingReportsAnAgentWithoutAListing(t *testing.T) {
	f := newPublicationFixture(t) // DeleteForAgentFunc stays nil: nothing may be removed
	f.listing = nil

	err := f.svc().RemoveListing(publisherCtx(t), pubOUID, pubProject, pubAgent)
	assert.ErrorIs(t, err, utils.ErrAgentPortalListingNotFound)
	assert.Zero(t, f.txs)
}

func TestRemoveListingRollsBackAndReportsARepositoryError(t *testing.T) {
	f := newPublicationFixture(t)
	boom := errors.New("database down")
	f.repo.DeleteForAgentFunc = func(context.Context, string, string, string) ([]models.AgentPublication, error) {
		return nil, boom
	}
	ctx, recorder := recordedPublisherCtx()

	err := f.svc().RemoveListing(ctx, pubOUID, pubProject, pubAgent)
	assert.ErrorIs(t, err, boom)
	assert.Empty(t, f.listings.DeleteCalls(), "the listing stays when its versions could not be removed")
	assert.Equal(t, audit.OutcomeFailure, completion(t, recorder, audit.ActionAgentRemovePortalListing).Outcome)
}

func TestRemoveListingIsRefusedWhenItCannotBeRecorded(t *testing.T) {
	f := newPublicationFixture(t)

	err := f.svc().RemoveListing(unrecordedPublisherCtx(), pubOUID, pubProject, pubAgent)
	assert.ErrorIs(t, err, audit.ErrRecorderUnavailable)
	assert.Zero(t, f.txs)
}

// ---- PublishVersion ----

func TestPublishVersionAddsThePortalOriginWhenItIsMissing(t *testing.T) {
	f := newPublicationFixture(t)
	f.allowCORSChanges()
	ctx, recorder := recordedPublisherCtx()

	version, err := f.svc().PublishVersion(ctx, pubOUID, pubProject, pubAgent, pubEnv)
	require.NoError(t, err)
	assert.NotEqual(t, uuid.Nil, version.ID)
	assert.Equal(t, pubListingID, version.ListingID)
	assert.Equal(t, [][]string{{pubOwnerOrigin, pubPortalOrigin}}, f.deploy.origins, "the owner's origins are kept")

	require.Len(t, f.added, 1)
	added := f.added[0]
	assert.True(t, added.CORSOriginAdded)
	assert.Equal(t, pubPublisherSub, added.PublishedBy)
	assert.Equal(t, pubEnvUUID, added.EnvironmentUUID)
	assert.Equal(t, pubEnv, added.EnvironmentName)

	done := completion(t, recorder, audit.ActionAgentPublishToPortal)
	assert.Equal(t, audit.OutcomeSuccess, done.Outcome)
	assert.Equal(t, pubListingID.String(), done.Details["listingId"])
	assert.Equal(t, true, done.Details["corsOriginAdded"])
}

func TestPublishVersionLeavesCORSAloneWhenThePortalIsAlreadyAllowed(t *testing.T) {
	for name, origins := range map[string][]string{
		"exact origin":        {pubOwnerOrigin, pubPortalOrigin},
		"origin with a slash": {pubPortalOrigin + "/"},
		"wildcard":            {"*"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newPublicationFixture(t)
			f.config.CORSAllowOrigins = origins // UpdateAgentDeploySettingsFunc stays nil: no restart

			_, err := f.svc().PublishVersion(publisherCtx(t), pubOUID, pubProject, pubAgent, pubEnv)
			require.NoError(t, err)
			require.Len(t, f.added, 1)
			assert.False(t, f.added[0].CORSOriginAdded, "publishing did not add the origin, so unpublish must not remove it")
		})
	}
}

func TestPublishVersionAgainChangesNothingAndRecordsNothing(t *testing.T) {
	f := newPublicationFixture(t) // CORS changes stay disallowed; AddFunc is cleared below
	existing := &models.AgentPublication{ID: uuid.New(), ListingID: pubListingID, EnvironmentUUID: pubEnvUUID}
	f.repo.GetFunc = func(_ context.Context, _, _, _ string, _ uuid.UUID) (*models.AgentPublication, error) {
		return existing, nil
	}
	f.repo.AddFunc = nil
	ctx, recorder := recordedPublisherCtx()

	version, err := f.svc().PublishVersion(ctx, pubOUID, pubProject, pubAgent, pubEnv)
	require.NoError(t, err)
	assert.Same(t, existing, version)
	assert.Empty(t, recorder.events, "nothing changed, so nothing is recorded")
}

func TestPublishVersionRefusesWhenThePortalIsNotConfigured(t *testing.T) {
	f := newPublicationFixture(t)
	f.oc = &clientmocks.OpenChoreoClientMock{} // nothing is looked up

	_, err := f.svcWithOrigin("").PublishVersion(publisherCtx(t), pubOUID, pubProject, pubAgent, pubEnv)
	verr := utils.IsValidationError(err)
	require.NotNil(t, verr, "a 400, not a 500: %v", err)
	assert.Equal(t, "The Agent Portal is not configured on this platform", verr.Message)
}

func TestPublishVersionRefusesAnIneligibleAgentNamingTheCheck(t *testing.T) {
	f := newPublicationFixture(t)
	f.config.CORSEnabled = false

	_, err := f.svc().PublishVersion(publisherCtx(t), pubOUID, pubProject, pubAgent, pubEnv)
	verr := utils.IsValidationError(err)
	require.NotNil(t, verr, "want a validation error, got %v", err)
	assert.Contains(t, verr.Message, "CORS must be enabled")
	assert.Empty(t, f.added)
	assert.Empty(t, f.deploy.origins)
}

func TestPublishVersionRequiresTheProductionTier(t *testing.T) {
	f := newPublicationFixture(t)
	ctx := jwtassertion.ContextWithTokenClaimsAndScope(auditableCtx(t), &jwtassertion.TokenClaims{
		Sub: pubPublisherSub, OuId: pubOUID, Scope: audit.ScopesOf([]rbac.Permission{rbac.AgentEnvNonProduction}),
	})

	_, err := f.svc().PublishVersion(ctx, pubOUID, pubProject, pubAgent, pubEnv)
	assert.ErrorIs(t, err, utils.ErrForbidden)
	assert.Empty(t, f.added)
	assert.Empty(t, f.deploy.origins)
}

func TestPublishVersionWithoutAListingConflictsBeforeTouchingCORS(t *testing.T) {
	f := newPublicationFixture(t)
	f.listing = nil
	f.repo.AddFunc = nil // must not be reached

	_, err := f.svc().PublishVersion(publisherCtx(t), pubOUID, pubProject, pubAgent, pubEnv)
	assert.ErrorIs(t, err, utils.ErrAgentPortalListingRequired)
	assert.Empty(t, f.deploy.origins, "a doomed publish does not restart the agent")
}

func TestPublishVersionThatLosesTheRaceWithTheListingsRemovalTakesTheOriginBack(t *testing.T) {
	f := newPublicationFixture(t)
	f.allowCORSChanges()
	f.repo.AddFunc = func(context.Context, string, string, string, *models.AgentPublication) (*models.AgentPublication, bool, error) {
		return nil, false, repositories.ErrAgentPortalListingNotFound
	}
	ctx, recorder := recordedPublisherCtx()

	_, err := f.svc().PublishVersion(ctx, pubOUID, pubProject, pubAgent, pubEnv)
	assert.ErrorIs(t, err, utils.ErrAgentPortalListingRequired)
	assert.Equal(t, [][]string{{pubOwnerOrigin, pubPortalOrigin}, {pubOwnerOrigin}}, f.deploy.origins,
		"the origin is added, then taken back out")
	done := completion(t, recorder, audit.ActionAgentPublishToPortal)
	assert.Equal(t, audit.OutcomeFailure, done.Outcome)
	assert.Equal(t, true, done.Details["corsOriginRemoved"])
}

func TestPublishVersionThatLosesTheRaceWithTheSamePublishKeepsTheOrigin(t *testing.T) {
	f := newPublicationFixture(t)
	f.allowCORSChanges()
	existing := &models.AgentPublication{ID: uuid.New(), ListingID: pubListingID, EnvironmentUUID: pubEnvUUID}
	f.repo.AddFunc = func(context.Context, string, string, string, *models.AgentPublication) (*models.AgentPublication, bool, error) {
		return existing, false, nil
	}

	version, err := f.svc().PublishVersion(publisherCtx(t), pubOUID, pubProject, pubAgent, pubEnv)
	require.NoError(t, err)
	assert.Same(t, existing, version)
	assert.Equal(t, [][]string{{pubOwnerOrigin, pubPortalOrigin}}, f.deploy.origins,
		"the concurrent publish may rely on the origin, so it stays")
}

func TestPublishVersionDoesNotMaskARepositoryError(t *testing.T) {
	boom := errors.New("database down")
	t.Run("listing lookup", func(t *testing.T) {
		f := newPublicationFixture(t)
		f.listings.GetByAgentFunc = func(context.Context, string, string, string) (*models.AgentPortalListing, error) {
			return nil, boom
		}
		_, err := f.svc().PublishVersion(publisherCtx(t), pubOUID, pubProject, pubAgent, pubEnv)
		assert.ErrorIs(t, err, boom)
		assert.NotErrorIs(t, err, utils.ErrAgentPortalListingRequired)
		assert.Empty(t, f.deploy.origins)
	})
	t.Run("version lookup", func(t *testing.T) {
		f := newPublicationFixture(t)
		f.repo.GetFunc = func(context.Context, string, string, string, uuid.UUID) (*models.AgentPublication, error) {
			return nil, boom
		}
		_, err := f.svc().PublishVersion(publisherCtx(t), pubOUID, pubProject, pubAgent, pubEnv)
		assert.ErrorIs(t, err, boom)
		assert.Empty(t, f.deploy.origins)
	})
}

func TestPublishVersionReportsAFailedCORSUpdateWithoutPublishing(t *testing.T) {
	f := newPublicationFixture(t)
	boom := errors.New("release binding update failed")
	f.deploy.UpdateAgentDeploySettingsFunc = func(*spec.UpdateAgentDeploySettingsRequest) error { return boom }

	_, err := f.svc().PublishVersion(publisherCtx(t), pubOUID, pubProject, pubAgent, pubEnv)
	assert.ErrorIs(t, err, boom)
	assert.Empty(t, f.added, "a version the portal cannot reach is not published")
}

func TestPublishVersionIsRefusedWhenItCannotBeRecorded(t *testing.T) {
	f := newPublicationFixture(t) // CORS changes stay disallowed
	f.repo.AddFunc = nil          // must not be reached

	_, err := f.svc().PublishVersion(unrecordedPublisherCtx(), pubOUID, pubProject, pubAgent, pubEnv)
	assert.ErrorIs(t, err, audit.ErrRecorderUnavailable)
}

// ---- UnpublishVersion ----

func (f *publicationFixture) deleteReturns(row *models.AgentPublication, err error) {
	f.repo.DeleteFunc = func(_ context.Context, ouID, _, _ string, envUUID uuid.UUID) (*models.AgentPublication, error) {
		assert.Equal(f.t, pubOUID, ouID)
		assert.Equal(f.t, pubEnvUUID, envUUID, "only this environment's version is removed")
		return row, err
	}
}

func TestUnpublishVersionRemovesTheOriginPublishingAdded(t *testing.T) {
	f := newPublicationFixture(t)
	f.allowCORSChanges()
	f.config.CORSAllowOrigins = []string{pubOwnerOrigin, pubPortalOrigin}
	f.deleteReturns(&models.AgentPublication{ListingID: pubListingID, CORSOriginAdded: true}, nil)
	ctx, recorder := recordedPublisherCtx()

	require.NoError(t, f.svc().UnpublishVersion(ctx, pubOUID, pubProject, pubAgent, pubEnv))
	assert.Equal(t, [][]string{{pubOwnerOrigin}}, f.deploy.origins)
	done := completion(t, recorder, audit.ActionAgentUnpublishFromPortal)
	assert.Equal(t, audit.OutcomeSuccess, done.Outcome)
	assert.Equal(t, pubListingID.String(), done.Details["listingId"])
	assert.Equal(t, true, done.Details["corsOriginRemoved"])
}

func TestUnpublishVersionLeavesAnOriginTheOwnerAdded(t *testing.T) {
	f := newPublicationFixture(t)
	f.config.CORSAllowOrigins = []string{pubOwnerOrigin, pubPortalOrigin} // CORS must not change
	f.deleteReturns(&models.AgentPublication{CORSOriginAdded: false}, nil)

	require.NoError(t, f.svc().UnpublishVersion(publisherCtx(t), pubOUID, pubProject, pubAgent, pubEnv))
}

func TestUnpublishVersionSucceedsWhenTheOriginCannotBeRemoved(t *testing.T) {
	t.Run("the CORS update fails", func(t *testing.T) {
		f := newPublicationFixture(t)
		f.config.CORSAllowOrigins = []string{pubOwnerOrigin, pubPortalOrigin}
		f.deploy.UpdateAgentDeploySettingsFunc = func(*spec.UpdateAgentDeploySettingsRequest) error {
			return errors.New("release binding update failed")
		}
		f.deleteReturns(&models.AgentPublication{CORSOriginAdded: true}, nil)

		assert.NoError(t, f.svc().UnpublishVersion(publisherCtx(t), pubOUID, pubProject, pubAgent, pubEnv),
			"the version is gone, so the unpublish succeeded")
		assert.Len(t, f.deploy.origins, 1, "the removal was attempted")
	})
	t.Run("the portal is the only origin", func(t *testing.T) {
		f := newPublicationFixture(t)
		f.config.CORSAllowOrigins = []string{pubPortalOrigin} // an empty list cannot be saved: CORS must not change
		f.deleteReturns(&models.AgentPublication{CORSOriginAdded: true}, nil)

		assert.NoError(t, f.svc().UnpublishVersion(publisherCtx(t), pubOUID, pubProject, pubAgent, pubEnv))
	})
}

func TestUnpublishVersionReportsAnEnvironmentNotPublished(t *testing.T) {
	t.Run("no version here", func(t *testing.T) {
		f := newPublicationFixture(t)
		f.deleteReturns(nil, repositories.ErrAgentPublicationNotFound)

		err := f.svc().UnpublishVersion(publisherCtx(t), pubOUID, pubProject, pubAgent, pubEnv)
		assert.ErrorIs(t, err, utils.ErrAgentNotPublished)
	})
	t.Run("no listing at all", func(t *testing.T) {
		f := newPublicationFixture(t) // DeleteFunc stays nil: nothing may be removed
		f.listing = nil

		err := f.svc().UnpublishVersion(publisherCtx(t), pubOUID, pubProject, pubAgent, pubEnv)
		assert.ErrorIs(t, err, utils.ErrAgentNotPublished)
	})
}

func TestUnpublishVersionDoesNotMaskARepositoryErrorAsNotPublished(t *testing.T) {
	f := newPublicationFixture(t)
	boom := errors.New("database down")
	f.deleteReturns(nil, boom)

	err := f.svc().UnpublishVersion(publisherCtx(t), pubOUID, pubProject, pubAgent, pubEnv)
	assert.ErrorIs(t, err, boom)
	assert.NotErrorIs(t, err, utils.ErrAgentNotPublished)
}

func TestUnpublishVersionRequiresTheProductionTier(t *testing.T) {
	f := newPublicationFixture(t) // DeleteFunc stays nil: nothing may be removed
	ctx := jwtassertion.ContextWithTokenClaimsAndScope(auditableCtx(t), &jwtassertion.TokenClaims{
		Sub: pubPublisherSub, OuId: pubOUID, Scope: audit.ScopesOf([]rbac.Permission{rbac.AgentEnvNonProduction}),
	})

	err := f.svc().UnpublishVersion(ctx, pubOUID, pubProject, pubAgent, pubEnv)
	assert.ErrorIs(t, err, utils.ErrForbidden)
}

func TestUnpublishVersionIsRefusedWhenItCannotBeRecorded(t *testing.T) {
	f := newPublicationFixture(t) // DeleteFunc stays nil: nothing may be removed

	err := f.svc().UnpublishVersion(unrecordedPublisherCtx(), pubOUID, pubProject, pubAgent, pubEnv)
	assert.ErrorIs(t, err, audit.ErrRecorderUnavailable)
}
