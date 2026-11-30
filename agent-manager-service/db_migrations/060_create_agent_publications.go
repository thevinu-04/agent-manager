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

package dbmigrations

import (
	"gorm.io/gorm"
)

// agent_portal_listings holds one row per agent listed in the Agent Portal: the details portal
// users see, shared by every version. agent_publications holds one row per production
// environment the agent is published from (a version). Agents and environments live in
// OpenChoreo, so they are not foreign keys; services clean up when either is deleted.
var migration060 = migration{
	ID: 60,
	Migrate: func(db *gorm.DB) error {
		return db.Transaction(func(tx *gorm.DB) error {
			createListings := `
			CREATE TABLE IF NOT EXISTS agent_portal_listings (
				id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
				ou_id        VARCHAR(255) NOT NULL,
				project_name VARCHAR(255) NOT NULL,
				agent_name   VARCHAR(255) NOT NULL,
				display_name VARCHAR(255) NOT NULL,
				description  TEXT NOT NULL DEFAULT '',
				tags         JSONB NOT NULL DEFAULT '[]',
				published_by VARCHAR(255) NOT NULL DEFAULT '',
				created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
				updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),

				CONSTRAINT uq_agent_portal_listings_agent
					UNIQUE (ou_id, project_name, agent_name)
			)`
			if err := runSQL(tx, createListings); err != nil {
				return err
			}

			// The portal catalog lists an org's listings newest update first.
			createCatalogIndex := `
			CREATE INDEX IF NOT EXISTS idx_agent_portal_listings_ou_updated
				ON agent_portal_listings (ou_id, updated_at DESC)`
			if err := runSQL(tx, createCatalogIndex); err != nil {
				return err
			}

			createPublications := `
			CREATE TABLE IF NOT EXISTS agent_publications (
				id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
				listing_id        UUID NOT NULL
					REFERENCES agent_portal_listings (id) ON DELETE CASCADE,
				environment_uuid  UUID NOT NULL,
				environment_name  VARCHAR(255) NOT NULL,
				cors_origin_added BOOLEAN NOT NULL DEFAULT FALSE,
				published_by      VARCHAR(255) NOT NULL DEFAULT '',
				created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
				updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),

				CONSTRAINT uq_agent_publications_env
					UNIQUE (listing_id, environment_uuid)
			)`
			if err := runSQL(tx, createPublications); err != nil {
				return err
			}

			// Deleting an environment removes its versions across every listing.
			createEnvironmentIndex := `
			CREATE INDEX IF NOT EXISTS idx_agent_publications_env
				ON agent_publications (environment_uuid)`
			return runSQL(tx, createEnvironmentIndex)
		})
	},
}
