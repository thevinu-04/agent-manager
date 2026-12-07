/**
 * Copyright (c) 2026, WSO2 LLC. (https://www.wso2.com).
 *
 * WSO2 LLC. licenses this file to you under the Apache License,
 * Version 2.0 (the "License"); you may not use this file except
 * in compliance with the License.
 * You may obtain a copy of the License at
 *
 * http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing,
 * software distributed under the License is distributed on an
 * "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
 * KIND, either express or implied.  See the License for the
 * specific language governing permissions and limitations
 * under the License.
 */

import { type AgentPathParams } from './common';

// An agent's Agent Portal listing holds the details portal users see; each production
// environment published from it is a version. Mirrors the agent-manager-service spec.

/** Set only when a version is unavailable. */
export type PortalVersionUnavailableReason = 'NOT_DEPLOYED' | 'PORTAL_ACCESS_OFF';

export interface AgentPortalListingVersion {
  /** Version (publication) ID. */
  id: string;
  environmentId: string;
  /** The environment's name, as used in the publication route. */
  environmentName: string;
  /** Whether portal users can chat with this version now. */
  available: boolean;
  unavailableReason?: PortalVersionUnavailableReason;
  /** User ID of whoever published the version. */
  publishedBy: string;
  createdAt: string;
}

export interface AgentPortalListing {
  /** Listing ID; the portal addresses agents by it. */
  id: string;
  displayName: string;
  description: string;
  tags: string[];
  createdAt: string;
  /** Last change to the details or to the versions. */
  updatedAt: string;
  /** Published environments, oldest first. Empty while nothing is published. */
  versions: AgentPortalListingVersion[];
}

/** The spec's limits on a listing's details; the form and the server enforce the same ones. */
export const AGENT_PORTAL_LISTING_LIMITS = {
  DISPLAY_NAME: 100,
  DESCRIPTION: 1000,
  TAGS: 10,
  TAG: 32,
  /** Starts with a letter or digit; then letters, digits, spaces, "_" and "-". */
  TAG_PATTERN: /^[A-Za-z0-9][A-Za-z0-9 _-]*$/,
} as const;

export interface SaveAgentPortalListingRequest {
  /** 1–100 characters. */
  displayName: string;
  /** Plain text, up to 1000 characters. */
  description?: string;
  /** Up to 10 unique tags of 1–32 characters: letters, digits, spaces, "_" and "-". */
  tags?: string[];
}

export interface AgentPublication {
  /** Version (publication) ID. */
  id: string;
  listingId: string;
  environmentId: string;
  environmentName: string;
  publishedBy: string;
  createdAt: string;
  updatedAt: string;
}

export type AgentPublicationEligibilityCheckId =
  | 'PRODUCTION_ENVIRONMENT'
  | 'CHAT_API'
  | 'DEPLOYED'
  | 'API_KEY_SECURITY'
  | 'CORS_ENABLED';

export interface AgentPublicationEligibilityCheck {
  id: AgentPublicationEligibilityCheckId;
  passed: boolean;
  /** Why the check failed, in words an owner can act on. Empty when it passed. */
  reason?: string;
}

export interface AgentPublicationEligibility {
  /** True when every check passed. */
  eligible: boolean;
  checks: AgentPublicationEligibilityCheck[];
}

/** Whether an environment is published as a version, and whether it could be. */
export interface AgentPublicationStatusResponse {
  published: boolean;
  publication?: AgentPublication;
  eligibility: AgentPublicationEligibility;
}

export type AgentPortalListingPathParams = AgentPathParams;

export interface AgentPublicationPathParams extends AgentPathParams {
  /** Environment name. */
  envId: string | undefined;
}
