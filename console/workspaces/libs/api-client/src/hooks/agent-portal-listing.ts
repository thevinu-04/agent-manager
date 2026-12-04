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

import { useQueryClient } from "@tanstack/react-query";
import { useAuthHooks } from "@agent-management-platform/auth";
import type {
  AgentPortalListing,
  AgentPortalListingPathParams,
  AgentPublication,
  AgentPublicationPathParams,
  AgentPublicationStatusResponse,
  SaveAgentPortalListingRequest,
} from "@agent-management-platform/types";
import { useApiMutation, useApiQuery } from "./react-query-notifications";
import {
  getAgentPortalListing,
  getAgentPublication,
  publishAgentVersion,
  removeAgentPortalListing,
  saveAgentPortalListing,
  unpublishAgentVersion,
} from "../apis/agent-portal-listing";
import { nullIfNotFound } from "../utils";

// The listing and every environment's publication share this prefix, so one
// invalidation refreshes everything the Agent Portal pages show for the agent.
const agentPortalQueryKey = (p: AgentPortalListingPathParams) =>
  ["agent-portal", p.orgName, p.projName, p.agentName] as const;

export const agentPortalListingQueryKey = (p: AgentPortalListingPathParams) =>
  [...agentPortalQueryKey(p), "listing"] as const;

export const agentPublicationQueryKey = (p: AgentPublicationPathParams) =>
  [...agentPortalQueryKey(p), "publication", p.envId] as const;

const hasAgent = (p: AgentPortalListingPathParams) => !!(p.orgName && p.projName && p.agentName);

/** The agent's listing with its versions; null when it has no listing yet (a 404). */
export function useGetAgentPortalListing(
  params: AgentPortalListingPathParams,
  options: { enabled?: boolean } = {},
) {
  const { getToken } = useAuthHooks();
  return useApiQuery<AgentPortalListing | null>({
    queryKey: agentPortalListingQueryKey(params),
    queryFn: () => nullIfNotFound(getAgentPortalListing(params, getToken)),
    enabled: (options.enabled ?? true) && hasAgent(params),
  });
}

/** One environment's published state and the eligibility checks for publishing it. */
export function useGetAgentPublication(
  params: AgentPublicationPathParams,
  options: { enabled?: boolean } = {},
) {
  const { getToken } = useAuthHooks();
  return useApiQuery<AgentPublicationStatusResponse>({
    queryKey: agentPublicationQueryKey(params),
    queryFn: () => getAgentPublication(params, getToken),
    enabled: (options.enabled ?? true) && hasAgent(params) && !!params.envId,
    silent: true,
  });
}

export function useSaveAgentPortalListing() {
  const { getToken } = useAuthHooks();
  const queryClient = useQueryClient();
  type Vars = { params: AgentPortalListingPathParams; body: SaveAgentPortalListingRequest };
  return useApiMutation<AgentPortalListing, unknown, Vars>({
    action: { verb: "update", target: "Agent Portal listing" },
    // A new listing's createdAt and updatedAt are the same instant; a later save moves updatedAt.
    successMessage: (listing) =>
      listing.createdAt === listing.updatedAt
        ? "Agent Portal listing created successfully"
        : "Agent Portal listing updated successfully",
    // In mutationFn, since useApiMutation does not await onSuccess.
    mutationFn: async ({ params, body }) => {
      const listing = await saveAgentPortalListing(params, body, getToken);
      queryClient.setQueryData(agentPortalListingQueryKey(params), listing);
      return listing;
    },
  });
}

export function useRemoveAgentPortalListing() {
  const { getToken } = useAuthHooks();
  const queryClient = useQueryClient();
  return useApiMutation<void, unknown, AgentPortalListingPathParams>({
    action: { verb: "remove", target: "Agent Portal listing" },
    // Removing the listing unpublishes every version, so each environment's status changes too.
    mutationFn: async (params) => {
      await removeAgentPortalListing(params, getToken);
      queryClient.setQueryData(agentPortalListingQueryKey(params), null);
      await queryClient.invalidateQueries({ queryKey: agentPortalQueryKey(params) });
    },
  });
}

/** `environmentLabel` names the environment in the toast; it defaults to the environment name. */
type VersionVars = { params: AgentPublicationPathParams; environmentLabel?: string };
const environmentOf = ({ params, environmentLabel }: VersionVars) =>
  environmentLabel || params.envId || "the environment";

export function usePublishAgentVersion() {
  const { getToken } = useAuthHooks();
  const queryClient = useQueryClient();
  return useApiMutation<AgentPublication, unknown, VersionVars>({
    action: { verb: "publish", target: "agent version" },
    successMessage: (_publication, vars) => `Published ${environmentOf(vars)} to the Agent Portal`,
    // The listing's versions and this environment's status both change.
    mutationFn: async ({ params }) => {
      const publication = await publishAgentVersion(params, getToken);
      await queryClient.invalidateQueries({ queryKey: agentPortalQueryKey(params) });
      return publication;
    },
  });
}

export function useUnpublishAgentVersion() {
  const { getToken } = useAuthHooks();
  const queryClient = useQueryClient();
  return useApiMutation<void, unknown, VersionVars>({
    action: { verb: "unpublish", target: "agent version" },
    successMessage: (_none, vars) => `Unpublished ${environmentOf(vars)} from the Agent Portal`,
    mutationFn: async ({ params }) => {
      await unpublishAgentVersion(params, getToken);
      await queryClient.invalidateQueries({ queryKey: agentPortalQueryKey(params) });
    },
  });
}
