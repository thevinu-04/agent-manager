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
	"gorm.io/gorm/clause"

	"github.com/wso2/agent-manager/agent-manager-service/models"
)

// ErrAgentPortalListingNotFound means the agent has no Agent Portal listing, or (for the portal
// reads) the listing has no versions and is hidden.
var ErrAgentPortalListingNotFound = errors.New("agent portal listing not found")

// hasVersions keeps only listings with at least one version: the portal catalog hides the rest.
const hasVersions = "EXISTS (SELECT 1 FROM agent_publications p WHERE p.listing_id = agent_portal_listings.id)"

// AgentPortalListingRepository stores the details agents are listed with in the Agent Portal, one
// listing per agent. Every query is scoped by the caller's organization.
//
//go:generate moq -rm -fmt goimports -skip-ensure -pkg repomocks -out repomocks/agent_portal_listing_repository_mock.go . AgentPortalListingRepository:AgentPortalListingRepositoryMock
type AgentPortalListingRepository interface {
	// WithTx returns the repository bound to tx, so its writes commit or roll back with the caller's.
	WithTx(tx *gorm.DB) AgentPortalListingRepository

	// Save creates the agent's listing, or updates its details, keeping its ID and creation time.
	Save(ctx context.Context, listing *models.AgentPortalListing) (*models.AgentPortalListing, error)

	// GetByAgent returns the agent's listing, with or without versions, for its owner.
	GetByAgent(ctx context.Context, ouID, projectName, agentName string) (*models.AgentPortalListing, error)
	// GetPublishedByID returns a listing the portal addresses by ID. A listing with no versions
	// is hidden, so it returns ErrAgentPortalListingNotFound.
	GetPublishedByID(ctx context.Context, ouID string, id uuid.UUID) (*models.AgentPortalListing, error)
	// ListPublished returns one page of the organization's listings that have at least one
	// version, newest update first, and the number matching the filter.
	ListPublished(ctx context.Context, ouID string, filter models.AgentPortalListingFilter) ([]models.AgentPortalListing, int64, error)
	// ListPublishedTags returns every tag used by the organization's listings that have at least
	// one version, sorted.
	ListPublishedTags(ctx context.Context, ouID string) ([]string, error)

	// Delete removes the agent's listing and returns it; ON DELETE CASCADE removes its versions.
	// Callers that need the versions (for CORS cleanup) remove them first with
	// AgentPublicationRepository.DeleteForListing in the same transaction.
	// It returns ErrAgentPortalListingNotFound when the agent has no listing.
	Delete(ctx context.Context, ouID, projectName, agentName string) (*models.AgentPortalListing, error)
}

type agentPortalListingRepository struct {
	db *gorm.DB
}

// NewAgentPortalListingRepository creates an AgentPortalListingRepository.
func NewAgentPortalListingRepository(db *gorm.DB) AgentPortalListingRepository {
	return &agentPortalListingRepository{db: db}
}

func (r *agentPortalListingRepository) WithTx(tx *gorm.DB) AgentPortalListingRepository {
	return &agentPortalListingRepository{db: tx}
}

const saveAgentPortalListing = `
INSERT INTO agent_portal_listings (
	ou_id, project_name, agent_name, display_name, description, tags, published_by
) VALUES (?, ?, ?, ?, ?, ?::jsonb, ?)
ON CONFLICT (ou_id, project_name, agent_name) DO UPDATE SET
	display_name = EXCLUDED.display_name,
	description  = EXCLUDED.description,
	tags         = EXCLUDED.tags,
	published_by = EXCLUDED.published_by,
	updated_at   = NOW()
RETURNING *`

func (r *agentPortalListingRepository) Save(ctx context.Context, l *models.AgentPortalListing) (*models.AgentPortalListing, error) {
	tags := l.Tags
	if tags == nil {
		tags = []string{}
	}
	var row models.AgentPortalListing
	err := r.db.WithContext(ctx).Raw(saveAgentPortalListing,
		l.OUID, l.ProjectName, l.AgentName, l.DisplayName, l.Description, toJSONArray(tags), l.PublishedBy,
	).Scan(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *agentPortalListingRepository) GetByAgent(ctx context.Context, ouID, projectName, agentName string) (*models.AgentPortalListing, error) {
	return firstListing(r.db.WithContext(ctx).
		Where("ou_id = ? AND project_name = ? AND agent_name = ?", ouID, projectName, agentName))
}

func (r *agentPortalListingRepository) GetPublishedByID(ctx context.Context, ouID string, id uuid.UUID) (*models.AgentPortalListing, error) {
	return firstListing(r.db.WithContext(ctx).Where("ou_id = ? AND id = ?", ouID, id).Where(hasVersions))
}

// firstListing returns the one listing query matches, mapping no match to ErrAgentPortalListingNotFound.
func firstListing(query *gorm.DB) (*models.AgentPortalListing, error) {
	var row models.AgentPortalListing
	err := query.Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrAgentPortalListingNotFound
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *agentPortalListingRepository) ListPublished(ctx context.Context, ouID string, filter models.AgentPortalListingFilter) ([]models.AgentPortalListing, int64, error) {
	query := r.db.WithContext(ctx).Model(&models.AgentPortalListing{}).
		Where("ou_id = ?", ouID).
		Where(hasVersions)
	if filter.Search != "" {
		search := "%" + escapeLikePattern(filter.Search) + "%"
		query = query.Where("(display_name ILIKE ? OR description ILIKE ?)", search, search)
	}
	if filter.Tag != "" {
		query = query.Where("tags @> ?::jsonb", toJSONArray([]string{filter.Tag}))
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var rows []models.AgentPortalListing
	// id breaks ties so pages never overlap or skip rows.
	err := query.Order("updated_at DESC, id ASC").Limit(filter.Limit).Offset(filter.Offset).Find(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

func (r *agentPortalListingRepository) ListPublishedTags(ctx context.Context, ouID string) ([]string, error) {
	tags := []string{}
	err := r.db.WithContext(ctx).Raw(`
		SELECT DISTINCT t.tag
		FROM agent_portal_listings
		CROSS JOIN LATERAL jsonb_array_elements_text(agent_portal_listings.tags) AS t(tag)
		WHERE agent_portal_listings.ou_id = ? AND `+hasVersions+`
		ORDER BY t.tag`, ouID).Scan(&tags).Error
	if err != nil {
		return nil, err
	}
	return tags, nil
}

func (r *agentPortalListingRepository) Delete(ctx context.Context, ouID, projectName, agentName string) (*models.AgentPortalListing, error) {
	var row models.AgentPortalListing
	result := r.db.WithContext(ctx).Clauses(clause.Returning{}).
		Where("ou_id = ? AND project_name = ? AND agent_name = ?", ouID, projectName, agentName).
		Delete(&row)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, ErrAgentPortalListingNotFound
	}
	return &row, nil
}
