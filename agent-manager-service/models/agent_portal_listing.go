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

package models

import (
	"time"

	"github.com/google/uuid"
)

// AgentPortalListing lists an agent in the Agent Portal: the details portal users see, shared by
// every version. An agent has at most one. It appears in the portal catalog only while it has at
// least one version (AgentPublication).
type AgentPortalListing struct {
	ID          uuid.UUID `gorm:"column:id;primaryKey;type:uuid;default:gen_random_uuid()"`
	OUID        string    `gorm:"column:ou_id;not null"`
	ProjectName string    `gorm:"column:project_name;not null"`
	AgentName   string    `gorm:"column:agent_name;not null"`
	DisplayName string    `gorm:"column:display_name;not null"`
	Description string    `gorm:"column:description;not null;default:''"`
	Tags        []string  `gorm:"column:tags;type:jsonb;serializer:json;not null;default:'[]'"`
	// PublishedBy is the user ID of whoever last saved the details.
	PublishedBy string    `gorm:"column:published_by;not null;default:''"`
	CreatedAt   time.Time `gorm:"column:created_at;not null;default:NOW()"`
	// UpdatedAt changes when the details are saved or a version is added; the catalog sorts by it.
	UpdatedAt time.Time `gorm:"column:updated_at;not null;default:NOW()"`
}

func (AgentPortalListing) TableName() string { return "agent_portal_listings" }

// AgentPortalListingRequest is how an owner wants the agent shown in the portal catalog.
type AgentPortalListingRequest struct {
	DisplayName string
	Description string
	Tags        []string
}

// AgentPortalListingFilter narrows the portal catalog. Empty fields match everything.
type AgentPortalListingFilter struct {
	// Search is a case-insensitive substring of the display name or description.
	Search string
	// Tag keeps only listings carrying this tag.
	Tag    string
	Limit  int
	Offset int
}
