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

package repositories

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/wso2/agent-manager/agent-manager-service/models"
)

// ErrAgentPublicationNotFound means the environment is not published as a version.
var ErrAgentPublicationNotFound = errors.New("agent publication not found")

// AgentPublicationRepository stores the versions of Agent Portal listings: the production
// environments each agent is published from. A version has no tenant of its own, so every query
// joins to its listing and filters on the listing's ou_id.
//
//go:generate moq -rm -fmt goimports -skip-ensure -pkg repomocks -out repomocks/agent_publication_repository_mock.go . AgentPublicationRepository:AgentPublicationRepositoryMock
type AgentPublicationRepository interface {
	// WithTx returns the repository bound to tx, so its writes commit or roll back with the caller's.
	WithTx(tx *gorm.DB) AgentPublicationRepository

	// Add publishes the environment as a version of the agent's listing and bumps the listing's
	// updated_at. ListingID on the input is ignored: the listing is found by agent. When the
	// environment is already a version it changes nothing and returns that version with created
	// false. It returns ErrAgentPortalListingNotFound when the agent has no listing.
	Add(ctx context.Context, ouID, projectName, agentName string, version *models.AgentPublication) (*models.AgentPublication, bool, error)

	// Get returns the agent's version in the environment.
	Get(ctx context.Context, ouID, projectName, agentName string, environmentUUID uuid.UUID) (*models.AgentPublication, error)
	// GetInListing returns a version the portal addresses by listing and version ID. It returns
	// ErrAgentPublicationNotFound when the version is not one of the listing's.
	GetInListing(ctx context.Context, ouID string, listingID, id uuid.UUID) (*models.AgentPublication, error)
	// ListForListings returns the versions of the given listings, grouped by listing, oldest first.
	ListForListings(ctx context.Context, ouID string, listingIDs []uuid.UUID) ([]models.AgentPublication, error)

	// Delete removes the agent's version in the environment and returns the removed row. The
	// listing stays, even when it has no versions left. It returns ErrAgentPublicationNotFound
	// when the environment is not published.
	Delete(ctx context.Context, ouID, projectName, agentName string, environmentUUID uuid.UUID) (*models.AgentPublication, error)
	// DeleteForAgent removes every version of the agent's listing and returns them, oldest
	// first, so the caller can clean up CORS before deleting the listing.
	DeleteForAgent(ctx context.Context, ouID, projectName, agentName string) ([]models.AgentPublication, error)
	// DeleteForEnvironment removes every version in a deleted environment. Emptied listings stay.
	DeleteForEnvironment(ctx context.Context, ouID string, environmentUUID uuid.UUID) error
}

type agentPublicationRepository struct {
	db *gorm.DB
}

// NewAgentPublicationRepository creates an AgentPublicationRepository.
func NewAgentPublicationRepository(db *gorm.DB) AgentPublicationRepository {
	return &agentPublicationRepository{db: db}
}

func (r *agentPublicationRepository) WithTx(tx *gorm.DB) AgentPublicationRepository {
	return &agentPublicationRepository{db: tx}
}

// addAgentPublication finds the listing, inserts the version and bumps the listing in one
// statement, so a listing removed concurrently can't gain a version. It returns no row when the
// agent has no listing or the environment is already a version.
const addAgentPublication = `
WITH listing AS (
	SELECT id FROM agent_portal_listings
	WHERE ou_id = ? AND project_name = ? AND agent_name = ?
), inserted AS (
	INSERT INTO agent_publications (
		listing_id, environment_uuid, environment_name, cors_origin_added, published_by
	)
	SELECT listing.id, ?, ?, ?, ? FROM listing
	ON CONFLICT (listing_id, environment_uuid) DO NOTHING
	RETURNING *
), touched AS (
	UPDATE agent_portal_listings SET updated_at = NOW()
	WHERE id IN (SELECT listing_id FROM inserted)
)
SELECT * FROM inserted`

func (r *agentPublicationRepository) Add(ctx context.Context, ouID, projectName, agentName string, v *models.AgentPublication) (*models.AgentPublication, bool, error) {
	var row models.AgentPublication
	result := r.db.WithContext(ctx).Raw(addAgentPublication,
		ouID, projectName, agentName,
		v.EnvironmentUUID, v.EnvironmentName, v.CORSOriginAdded, v.PublishedBy,
	).Scan(&row)
	if result.Error != nil {
		return nil, false, result.Error
	}
	if result.RowsAffected > 0 {
		return &row, true, nil
	}

	// Nothing was inserted: either the environment is already a version, or there is no listing.
	existing, err := r.Get(ctx, ouID, projectName, agentName, v.EnvironmentUUID)
	if errors.Is(err, ErrAgentPublicationNotFound) {
		return nil, false, ErrAgentPortalListingNotFound
	}
	if err != nil {
		return nil, false, err
	}
	return existing, false, nil
}

// byAgent scopes versions to one agent's listing in the organization.
const byAgent = `listing_id IN (
	SELECT id FROM agent_portal_listings WHERE ou_id = ? AND project_name = ? AND agent_name = ?)`

// inOrg scopes versions to listings in the organization.
const inOrg = `listing_id IN (SELECT id FROM agent_portal_listings WHERE ou_id = ?)`

func (r *agentPublicationRepository) Get(ctx context.Context, ouID, projectName, agentName string, environmentUUID uuid.UUID) (*models.AgentPublication, error) {
	return firstVersion(r.db.WithContext(ctx).
		Where(byAgent, ouID, projectName, agentName).
		Where("environment_uuid = ?", environmentUUID))
}

func (r *agentPublicationRepository) GetInListing(ctx context.Context, ouID string, listingID, id uuid.UUID) (*models.AgentPublication, error) {
	return firstVersion(r.db.WithContext(ctx).
		Where(inOrg, ouID).
		Where("listing_id = ? AND id = ?", listingID, id))
}

// firstVersion returns the one version query matches, mapping no match to ErrAgentPublicationNotFound.
func firstVersion(query *gorm.DB) (*models.AgentPublication, error) {
	var row models.AgentPublication
	err := query.Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrAgentPublicationNotFound
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *agentPublicationRepository) ListForListings(ctx context.Context, ouID string, listingIDs []uuid.UUID) ([]models.AgentPublication, error) {
	rows := []models.AgentPublication{}
	if len(listingIDs) == 0 {
		return rows, nil
	}
	err := r.db.WithContext(ctx).
		Where(inOrg, ouID).
		Where("listing_id IN ?", listingIDs).
		// id breaks ties between versions published in the same instant.
		Order("listing_id, created_at ASC, id ASC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *agentPublicationRepository) Delete(ctx context.Context, ouID, projectName, agentName string, environmentUUID uuid.UUID) (*models.AgentPublication, error) {
	var row models.AgentPublication
	result := r.db.WithContext(ctx).Raw(`
		DELETE FROM agent_publications
		WHERE `+byAgent+` AND environment_uuid = ?
		RETURNING *`, ouID, projectName, agentName, environmentUUID).Scan(&row)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, ErrAgentPublicationNotFound
	}
	return &row, nil
}

func (r *agentPublicationRepository) DeleteForAgent(ctx context.Context, ouID, projectName, agentName string) ([]models.AgentPublication, error) {
	rows := []models.AgentPublication{}
	// RETURNING has no ORDER BY, so the CTE sorts the removed rows.
	err := r.db.WithContext(ctx).Raw(`
		WITH removed AS (
			DELETE FROM agent_publications
			WHERE `+byAgent+`
			RETURNING *
		)
		SELECT * FROM removed ORDER BY created_at ASC, id ASC`, ouID, projectName, agentName).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *agentPublicationRepository) DeleteForEnvironment(ctx context.Context, ouID string, environmentUUID uuid.UUID) error {
	return r.db.WithContext(ctx).
		Where(inOrg, ouID).
		Where("environment_uuid = ?", environmentUUID).
		Delete(&models.AgentPublication{}).Error
}
