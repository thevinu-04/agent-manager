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

//go:build integration

package repositories

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wso2/agent-manager/agent-manager-service/db"
	"github.com/wso2/agent-manager/agent-manager-service/models"
)

// portalRepos is both repositories on the test database.
type portalRepos struct {
	listings AgentPortalListingRepository
	versions AgentPublicationRepository
}

func newPortalRepos() portalRepos {
	return portalRepos{
		listings: NewAgentPortalListingRepository(db.GetDB()),
		versions: NewAgentPublicationRepository(db.GetDB()),
	}
}

// testOrg is a fresh organization, so tests never see each other's rows.
func testOrg() string { return "ou-" + uuid.New().String()[:8] }

// saveTestListing saves a listing for agentName in ouID and removes it, with its versions, after the test.
func (r portalRepos) saveTestListing(t *testing.T, ouID, agentName string) *models.AgentPortalListing {
	t.Helper()
	saved, err := r.listings.Save(context.Background(), &models.AgentPortalListing{
		OUID:        ouID,
		ProjectName: "people",
		AgentName:   agentName,
		DisplayName: "HR Helper",
		Description: "Answers leave and benefits questions",
		Tags:        []string{"HR"},
		PublishedBy: "user-1",
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = r.listings.Delete(context.Background(), ouID, "people", agentName)
	})
	return saved
}

// publish adds a version of the listing's agent in a new environment.
func (r portalRepos) publish(t *testing.T, l *models.AgentPortalListing, envName string) *models.AgentPublication {
	t.Helper()
	v, created, err := r.versions.Add(context.Background(), l.OUID, l.ProjectName, l.AgentName, &models.AgentPublication{
		EnvironmentUUID: uuid.New(), EnvironmentName: envName, PublishedBy: "user-1",
	})
	require.NoError(t, err)
	require.True(t, created)
	return v
}

func TestAgentPortalListingSaveCreatesThenUpdatesTheAgentsOneListing(t *testing.T) {
	r := newPortalRepos()
	ctx := context.Background()
	created := r.saveTestListing(t, testOrg(), "hr-helper")
	assert.NotEqual(t, uuid.Nil, created.ID)
	assert.Equal(t, []string{"HR"}, created.Tags)

	update := *created
	update.DisplayName, update.Tags, update.PublishedBy = "HR Assistant", []string{"HR", "Benefits"}, "user-2"
	updated, err := r.listings.Save(ctx, &update)
	require.NoError(t, err)
	assert.Equal(t, created.ID, updated.ID, "an agent has one listing; saving again keeps its ID")
	assert.Equal(t, created.CreatedAt, updated.CreatedAt)
	assert.Equal(t, "HR Assistant", updated.DisplayName)
	assert.Equal(t, []string{"HR", "Benefits"}, updated.Tags)
	assert.Equal(t, "user-2", updated.PublishedBy, "published_by is whoever last saved it")
	assert.False(t, updated.UpdatedAt.Before(created.UpdatedAt))

	got, err := r.listings.GetByAgent(ctx, created.OUID, "people", "hr-helper")
	require.NoError(t, err)
	assert.Equal(t, "HR Assistant", got.DisplayName)
}

func TestAgentPortalListingNilTagsAreStoredAsAnEmptyList(t *testing.T) {
	r := newPortalRepos()
	saved, err := r.listings.Save(context.Background(), &models.AgentPortalListing{
		OUID: testOrg(), ProjectName: "people", AgentName: "no-tags", DisplayName: "No tags",
	})
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = r.listings.Delete(context.Background(), saved.OUID, "people", "no-tags") })
	assert.Equal(t, []string{}, saved.Tags)
}

func TestAgentPortalListingWithNoVersionsIsHiddenFromThePortalButNotItsOwner(t *testing.T) {
	r := newPortalRepos()
	ctx := context.Background()
	l := r.saveTestListing(t, testOrg(), "hr-helper")

	_, err := r.listings.GetByAgent(ctx, l.OUID, "people", "hr-helper")
	require.NoError(t, err, "the owner still sees it")
	_, err = r.listings.GetPublishedByID(ctx, l.OUID, l.ID)
	assert.ErrorIs(t, err, ErrAgentPortalListingNotFound, "the portal does not")
	rows, total, err := r.listings.ListPublished(ctx, l.OUID, models.AgentPortalListingFilter{Limit: 20})
	require.NoError(t, err)
	assert.Zero(t, total)
	assert.Empty(t, rows)
	tags, err := r.listings.ListPublishedTags(ctx, l.OUID)
	require.NoError(t, err)
	assert.Empty(t, tags, "a hidden listing's tags are not offered as filters")

	v := r.publish(t, l, "production")
	got, err := r.listings.GetPublishedByID(ctx, l.OUID, l.ID)
	require.NoError(t, err, "a version shows it")
	assert.Equal(t, l.ID, got.ID)

	_, err = r.versions.Delete(ctx, l.OUID, "people", "hr-helper", v.EnvironmentUUID)
	require.NoError(t, err)
	_, err = r.listings.GetPublishedByID(ctx, l.OUID, l.ID)
	assert.ErrorIs(t, err, ErrAgentPortalListingNotFound, "removing the last version hides it again")
	_, err = r.listings.GetByAgent(ctx, l.OUID, "people", "hr-helper")
	assert.NoError(t, err, "but keeps it")
}

func TestAgentPortalListingLookupsAreOrgScoped(t *testing.T) {
	r := newPortalRepos()
	ctx := context.Background()
	l := r.saveTestListing(t, testOrg(), "hr-helper")
	r.publish(t, l, "production")

	_, err := r.listings.GetPublishedByID(ctx, "other-org", l.ID)
	assert.ErrorIs(t, err, ErrAgentPortalListingNotFound)
	_, err = r.listings.GetByAgent(ctx, "other-org", "people", "hr-helper")
	assert.ErrorIs(t, err, ErrAgentPortalListingNotFound)
	_, err = r.listings.GetPublishedByID(ctx, l.OUID, uuid.New())
	assert.ErrorIs(t, err, ErrAgentPortalListingNotFound)
	_, err = r.listings.Delete(ctx, "other-org", "people", "hr-helper")
	assert.ErrorIs(t, err, ErrAgentPortalListingNotFound, "another org cannot delete it")

	rows, total, err := r.listings.ListPublished(ctx, "other-org", models.AgentPortalListingFilter{Limit: 20})
	require.NoError(t, err)
	assert.Zero(t, total)
	assert.Empty(t, rows)
}

func TestAgentPortalListingCatalogFiltersPagesAndSortsNewestFirst(t *testing.T) {
	r := newPortalRepos()
	ctx := context.Background()
	org := testOrg()
	hr := r.saveTestListing(t, org, "hr-helper")
	r.publish(t, hr, "production")
	it := r.saveTestListing(t, org, "it-helpdesk")
	it.DisplayName, it.Description, it.Tags = "IT Helpdesk", "Resets passwords (100% self-service)", []string{"IT"}
	_, err := r.listings.Save(ctx, it)
	require.NoError(t, err)
	r.publish(t, it, "production")
	r.saveTestListing(t, org, "draft") // no version: never in the catalog

	all, total, err := r.listings.ListPublished(ctx, org, models.AgentPortalListingFilter{Limit: 20})
	require.NoError(t, err)
	assert.EqualValues(t, 2, total)
	require.Len(t, all, 2)
	assert.Equal(t, "it-helpdesk", all[0].AgentName, "the newest update comes first")

	byTag, total, err := r.listings.ListPublished(ctx, org, models.AgentPortalListingFilter{Tag: "HR", Limit: 20})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, byTag, 1)
	assert.Equal(t, "hr-helper", byTag[0].AgentName)

	bySearch, _, err := r.listings.ListPublished(ctx, org, models.AgentPortalListingFilter{Search: "PASSWORD", Limit: 20})
	require.NoError(t, err)
	require.Len(t, bySearch, 1, "search is case-insensitive and covers the description")
	assert.Equal(t, "it-helpdesk", bySearch[0].AgentName)

	literal, _, err := r.listings.ListPublished(ctx, org, models.AgentPortalListingFilter{Search: "%", Limit: 20})
	require.NoError(t, err)
	require.Len(t, literal, 1, "% in a search is matched literally, not as a wildcard")

	page, total, err := r.listings.ListPublished(ctx, org, models.AgentPortalListingFilter{Limit: 1, Offset: 1})
	require.NoError(t, err)
	assert.EqualValues(t, 2, total, "total counts every match, not just the page")
	require.Len(t, page, 1)
	assert.Equal(t, "hr-helper", page[0].AgentName)

	tags, err := r.listings.ListPublishedTags(ctx, org)
	require.NoError(t, err)
	assert.Equal(t, []string{"HR", "IT"}, tags)
}

func TestAgentPortalListingDeleteCascadesToItsVersions(t *testing.T) {
	r := newPortalRepos()
	ctx := context.Background()
	l := r.saveTestListing(t, testOrg(), "hr-helper")
	v := r.publish(t, l, "production")

	removed, err := r.listings.Delete(ctx, l.OUID, "people", "hr-helper")
	require.NoError(t, err)
	assert.Equal(t, l.ID, removed.ID)

	_, err = r.versions.Get(ctx, l.OUID, "people", "hr-helper", v.EnvironmentUUID)
	assert.ErrorIs(t, err, ErrAgentPublicationNotFound, "ON DELETE CASCADE removed the version")
	_, err = r.listings.Delete(ctx, l.OUID, "people", "hr-helper")
	assert.ErrorIs(t, err, ErrAgentPortalListingNotFound)
}
