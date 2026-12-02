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

// AgentPublication is one version of a listing: a production environment the agent is published
// from. A listing has at most one per environment. The tenant is the listing's.
type AgentPublication struct {
	ID              uuid.UUID `gorm:"column:id;primaryKey;type:uuid;default:gen_random_uuid()"`
	ListingID       uuid.UUID `gorm:"column:listing_id;type:uuid;not null"`
	EnvironmentUUID uuid.UUID `gorm:"column:environment_uuid;type:uuid;not null"`
	EnvironmentName string    `gorm:"column:environment_name;not null"`
	// CORSOriginAdded is true when publishing added the portal origin to the agent's CORS in this
	// environment, so unpublishing removes only an origin it added.
	CORSOriginAdded bool `gorm:"column:cors_origin_added;not null;default:false"`
	// PublishedBy is the user ID of whoever published the version.
	PublishedBy string    `gorm:"column:published_by;not null;default:''"`
	CreatedAt   time.Time `gorm:"column:created_at;not null;default:NOW()"`
	UpdatedAt   time.Time `gorm:"column:updated_at;not null;default:NOW()"`
}

func (AgentPublication) TableName() string { return "agent_publications" }

// Eligibility check IDs, as the publication API reports them.
const (
	PublicationCheckProductionEnvironment = "PRODUCTION_ENVIRONMENT"
	PublicationCheckChatAPI               = "CHAT_API"
	PublicationCheckDeployed              = "DEPLOYED"
	PublicationCheckAPIKeySecurity        = "API_KEY_SECURITY"
	PublicationCheckCORSEnabled           = "CORS_ENABLED"
)

// AgentPublicationCheck is one requirement an agent must meet to be published. Reason says, in
// words an owner can act on, why it failed; it is empty when the check passed.
type AgentPublicationCheck struct {
	ID     string
	Passed bool
	Reason string
}

// AgentPublicationStatus is whether the agent is published from one environment, and whether it could be.
type AgentPublicationStatus struct {
	// Publication is nil when the agent is not published from the environment.
	Publication *AgentPublication
	Checks      []AgentPublicationCheck
}

// Eligible is true when every check passed.
func (s *AgentPublicationStatus) Eligible() bool {
	return FirstFailedPublicationCheck(s.Checks) == nil
}

// FirstFailedPublicationCheck returns the first check that failed, or nil when all passed.
func FirstFailedPublicationCheck(checks []AgentPublicationCheck) *AgentPublicationCheck {
	for i := range checks {
		if !checks[i].Passed {
			return &checks[i]
		}
	}
	return nil
}

// Why a version is unavailable, as the portal and publication APIs report it.
const (
	// PortalVersionNotDeployed: the deployment is suspended, undeployed or still rolling out.
	PortalVersionNotDeployed = "NOT_DEPLOYED"
	// PortalVersionAccessOff: CORS no longer allows the portal's origin, or API-key security is off.
	PortalVersionAccessOff = "PORTAL_ACCESS_OFF"
)

// PortalAgentVersion is one version with whether it can be chatted with now.
type PortalAgentVersion struct {
	Publication AgentPublication
	// Label is the environment's display name, read now, so a renamed environment shows its new name.
	Label     string
	Available bool
	// UnavailableReason is one of the PortalVersion* reasons; empty when Available.
	UnavailableReason string
}

// PortalAgent is a listing with its versions, oldest first. The portal catalog and the owner's
// Agent Portal page both show it.
type PortalAgent struct {
	Listing  AgentPortalListing
	Versions []PortalAgentVersion
	// Available is true when at least one version is.
	Available bool
}

// PortalAgentPage is one page of the portal catalog.
type PortalAgentPage struct {
	Agents []PortalAgent
	// Tags is every tag the organization's listed agents use, for the tag filter.
	Tags   []string
	Total  int64
	Limit  int
	Offset int
}

// PortalChatKey is what the portal needs to chat with an agent through its gateway.
type PortalChatKey struct {
	APIKey           string
	ExpiresAt        string
	GatewayConnected bool
	// ChatURL is the chat-api endpoint of the build deployed in the version's environment.
	ChatURL string
}
