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

import type {
  AgentPortalListing,
  AgentPortalListingPathParams,
  AgentPublication,
  AgentPublicationPathParams,
  AgentPublicationStatusResponse,
  SaveAgentPortalListingRequest,
} from "@agent-management-platform/types";
import { encodeRequired, httpDELETE, httpGET, httpPUT, SERVICE_BASE } from "../utils";

function agentPath(params: AgentPortalListingPathParams): string {
  const org = encodeRequired(params.orgName, "orgName");
  const proj = encodeRequired(params.projName, "projName");
  const agent = encodeRequired(params.agentName, "agentName");
  return `${SERVICE_BASE}/orgs/${org}/projects/${proj}/agents/${agent}`;
}

function listingPath(params: AgentPortalListingPathParams): string {
  return `${agentPath(params)}/portal-listing`;
}

function publicationPath(params: AgentPublicationPathParams): string {
  const env = encodeRequired(params.envId, "envId");
  return `${agentPath(params)}/environments/${env}/publication`;
}

// The http helpers throw on non-2xx, so an agent with no listing surfaces as a 404 error.
export async function getAgentPortalListing(
  params: AgentPortalListingPathParams,
  getToken?: () => Promise<string>,
): Promise<AgentPortalListing> {
  const token = getToken ? await getToken() : undefined;
  const res = await httpGET(listingPath(params), { token });
  return res.json();
}

/** Creates the agent's listing, or updates its details; returns it with its versions. */
export async function saveAgentPortalListing(
  params: AgentPortalListingPathParams,
  body: SaveAgentPortalListingRequest,
  getToken?: () => Promise<string>,
): Promise<AgentPortalListing> {
  const token = getToken ? await getToken() : undefined;
  const res = await httpPUT(listingPath(params), body, { token });
  return res.json();
}

/** Removes the listing and every version. 204 carries no body. */
export async function removeAgentPortalListing(
  params: AgentPortalListingPathParams,
  getToken?: () => Promise<string>,
): Promise<void> {
  const token = getToken ? await getToken() : undefined;
  await httpDELETE(listingPath(params), { token });
}

/** Whether the environment is published as a version, and the eligibility checks for it. */
export async function getAgentPublication(
  params: AgentPublicationPathParams,
  getToken?: () => Promise<string>,
): Promise<AgentPublicationStatusResponse> {
  const token = getToken ? await getToken() : undefined;
  const res = await httpGET(publicationPath(params), { token });
  return res.json();
}

/** Publishes the environment as a version; the listing must exist. Repeating it changes nothing. */
export async function publishAgentVersion(
  params: AgentPublicationPathParams,
  getToken?: () => Promise<string>,
): Promise<AgentPublication> {
  const token = getToken ? await getToken() : undefined;
  const res = await httpPUT(publicationPath(params), {}, { token });
  return res.json();
}

/** Removes the environment's version. 204 carries no body. */
export async function unpublishAgentVersion(
  params: AgentPublicationPathParams,
  getToken?: () => Promise<string>,
): Promise<void> {
  const token = getToken ? await getToken() : undefined;
  await httpDELETE(publicationPath(params), { token });
}
