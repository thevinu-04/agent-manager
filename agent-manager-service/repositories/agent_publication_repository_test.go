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
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wso2/agent-manager/agent-manager-service/models"
)

func TestAgentPublicationAddPublishesSeveralEnvironmentsAsVersions(t *testing.T) {
	r := newPortalRepos()
	ctx := context.Background()
	l := r.saveTestListing(t, testOrg(), "hr-helper")

	prod := r.publish(t, l, "production")
	eu := r.publish(t, l, "production-eu")
	assert.Equal(t, l.ID, prod.ListingID)
	assert.Equal(t, l.ID, eu.ListingID)
	assert.NotEqual(t, prod.ID, eu.ID, "each environment is its own version")

	versions, err := r.versions.ListForListings(ctx, l.OUID, []uuid.UUID{l.ID})
	require.NoError(t, err)
	require.Len(t, versions, 2)
	assert.Equal(t, prod.ID, versions[0].ID, "oldest first")
	assert.Equal(t, eu.ID, versions[1].ID)
}

func TestAgentPublicationAddingTheSameEnvironmentAgainChangesNothing(t *testing.T) {
	r := newPortalRepos()
	ctx := context.Background()
	l := r.saveTestListing(t, testOrg(), "hr-helper")
	first, _, err := r.versions.Add(ctx, l.OUID, "people", "hr-helper", &models.AgentPublication{
		EnvironmentUUID: uuid.New(), EnvironmentName: "production", CORSOriginAdded: true, PublishedBy: "user-1",
	})
	require.NoError(t, err)

	again, created, err := r.versions.Add(ctx, l.OUID, "people", "hr-helper", &models.AgentPublication{
		EnvironmentUUID: first.EnvironmentUUID, EnvironmentName: "production", CORSOriginAdded: false, PublishedBy: "user-2",
	})
	require.NoError(t, err)
	assert.False(t, created)
	assert.Equal(t, first.ID, again.ID, "the unique key (listing, environment) returns the existing version")
	assert.True(t, again.CORSOriginAdded, "the first publish's record of adding the origin is kept")
	assert.Equal(t, "user-1", again.PublishedBy)

	versions, err := r.versions.ListForListings(ctx, l.OUID, []uuid.UUID{l.ID})
	require.NoError(t, err)
	assert.Len(t, versions, 1)
}

func TestAgentPublicationAddNeedsAListing(t *testing.T) {
	r := newPortalRepos()
	_, _, err := r.versions.Add(context.Background(), testOrg(), "people", "no-listing", &models.AgentPublication{
		EnvironmentUUID: uuid.New(), EnvironmentName: "production",
	})
	assert.ErrorIs(t, err, ErrAgentPortalListingNotFound)
}

func TestAgentPublicationAddBumpsTheListingSoItSortsFirst(t *testing.T) {
	r := newPortalRepos()
	ctx := context.Background()
	l := r.saveTestListing(t, testOrg(), "hr-helper")
	time.Sleep(10 * time.Millisecond) // NOW() is the transaction start; keep the two apart

	r.publish(t, l, "production")
	got, err := r.listings.GetByAgent(ctx, l.OUID, "people", "hr-helper")
	require.NoError(t, err)
	assert.True(t, got.UpdatedAt.After(l.UpdatedAt), "adding a version bumps the listing's updated_at")
}

func TestAgentPublicationLookupsAreOrgAndListingScoped(t *testing.T) {
	r := newPortalRepos()
	ctx := context.Background()
	org := testOrg()
	hr := r.saveTestListing(t, org, "hr-helper")
	it := r.saveTestListing(t, org, "it-helpdesk")
	v := r.publish(t, hr, "production")
	r.publish(t, it, "production")

	got, err := r.versions.GetInListing(ctx, org, hr.ID, v.ID)
	require.NoError(t, err)
	assert.Equal(t, v.ID, got.ID)

	_, err = r.versions.GetInListing(ctx, org, it.ID, v.ID)
	assert.ErrorIs(t, err, ErrAgentPublicationNotFound, "a version is reached only through its own listing")
	_, err = r.versions.GetInListing(ctx, "other-org", hr.ID, v.ID)
	assert.ErrorIs(t, err, ErrAgentPublicationNotFound, "another org cannot reach it")
	_, err = r.versions.Get(ctx, "other-org", "people", "hr-helper", v.EnvironmentUUID)
	assert.ErrorIs(t, err, ErrAgentPublicationNotFound)
	_, err = r.versions.Delete(ctx, "other-org", "people", "hr-helper", v.EnvironmentUUID)
	assert.ErrorIs(t, err, ErrAgentPublicationNotFound, "another org cannot unpublish it")

	others, err := r.versions.ListForListings(ctx, "other-org", []uuid.UUID{hr.ID, it.ID})
	require.NoError(t, err)
	assert.Empty(t, others)
	none, err := r.versions.ListForListings(ctx, org, nil)
	require.NoError(t, err)
	assert.Empty(t, none)
}

func TestAgentPublicationDeleteReturnsTheRemovedVersionOnly(t *testing.T) {
	r := newPortalRepos()
	ctx := context.Background()
	l := r.saveTestListing(t, testOrg(), "hr-helper")
	prod, _, err := r.versions.Add(ctx, l.OUID, "people", "hr-helper", &models.AgentPublication{
		EnvironmentUUID: uuid.New(), EnvironmentName: "production", CORSOriginAdded: true,
	})
	require.NoError(t, err)
	eu := r.publish(t, l, "production-eu")

	_, err = r.versions.Delete(ctx, l.OUID, "people", "hr-helper", uuid.New())
	assert.ErrorIs(t, err, ErrAgentPublicationNotFound, "an unpublished environment's delete removes nothing")

	removed, err := r.versions.Delete(ctx, l.OUID, "people", "hr-helper", prod.EnvironmentUUID)
	require.NoError(t, err)
	assert.Equal(t, prod.ID, removed.ID)
	assert.True(t, removed.CORSOriginAdded, "unpublish learns whether to remove the origin")

	_, err = r.versions.Get(ctx, l.OUID, "people", "hr-helper", eu.EnvironmentUUID)
	assert.NoError(t, err, "the other version stays")
	_, err = r.versions.Delete(ctx, l.OUID, "people", "hr-helper", prod.EnvironmentUUID)
	assert.ErrorIs(t, err, ErrAgentPublicationNotFound)
}

func TestAgentPublicationDeleteForAgentReturnsEveryVersionOldestFirst(t *testing.T) {
	r := newPortalRepos()
	ctx := context.Background()
	l := r.saveTestListing(t, testOrg(), "hr-helper")
	prod := r.publish(t, l, "production")
	eu := r.publish(t, l, "production-eu")

	removed, err := r.versions.DeleteForAgent(ctx, l.OUID, "people", "hr-helper")
	require.NoError(t, err)
	require.Len(t, removed, 2)
	assert.Equal(t, prod.ID, removed[0].ID)
	assert.Equal(t, eu.ID, removed[1].ID)

	_, err = r.listings.GetByAgent(ctx, l.OUID, "people", "hr-helper")
	assert.NoError(t, err, "the listing itself is removed separately")
	again, err := r.versions.DeleteForAgent(ctx, l.OUID, "people", "hr-helper")
	require.NoError(t, err)
	assert.Empty(t, again)
}

func TestAgentPublicationDeleteForEnvironmentRemovesItsVersionsAndKeepsEmptiedListings(t *testing.T) {
	r := newPortalRepos()
	ctx := context.Background()
	org := testOrg()
	hr := r.saveTestListing(t, org, "hr-helper")
	it := r.saveTestListing(t, org, "it-helpdesk")
	deleted := r.publish(t, hr, "production")
	r.publish(t, hr, "production-eu")
	only, _, err := r.versions.Add(ctx, org, "people", "it-helpdesk", &models.AgentPublication{
		EnvironmentUUID: deleted.EnvironmentUUID, EnvironmentName: "production",
	})
	require.NoError(t, err)

	require.NoError(t, r.versions.DeleteForEnvironment(ctx, org, deleted.EnvironmentUUID))

	versions, err := r.versions.ListForListings(ctx, org, []uuid.UUID{hr.ID, it.ID})
	require.NoError(t, err)
	require.Len(t, versions, 1, "both listings lose the deleted environment's version")
	assert.Equal(t, "production-eu", versions[0].EnvironmentName)
	assert.NotEqual(t, only.ID, versions[0].ID)

	_, err = r.listings.GetByAgent(ctx, org, "people", "it-helpdesk")
	assert.NoError(t, err, "an emptied listing stays")
	_, err = r.listings.GetPublishedByID(ctx, org, it.ID)
	assert.ErrorIs(t, err, ErrAgentPortalListingNotFound, "hidden until it has a version again")
}

func TestAgentPublicationDeleteForEnvironmentIsOrgScoped(t *testing.T) {
	r := newPortalRepos()
	ctx := context.Background()
	l := r.saveTestListing(t, testOrg(), "hr-helper")
	v := r.publish(t, l, "production")

	require.NoError(t, r.versions.DeleteForEnvironment(ctx, "other-org", v.EnvironmentUUID))
	_, err := r.versions.Get(ctx, l.OUID, "people", "hr-helper", v.EnvironmentUUID)
	assert.NoError(t, err, "another org's environment delete removes nothing here")
}
