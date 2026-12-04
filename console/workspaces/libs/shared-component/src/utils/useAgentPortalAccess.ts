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

import {
  useFeatureFlag,
  useFeatureManagement,
} from "@agent-management-platform/feature-management";
import { useTokenScopes } from "@agent-management-platform/api-client";

/** The part of an agent that decides whether it can be in the Agent Portal. */
export interface AgentPortalCandidate {
  agentType?: { subType?: string };
}

// Publishing to the Agent Portal needs both, on the server too: agent:update plus the
// production-tier permission, since only production environments can be published.
const PUBLISH_SCOPES = ["amp:agent:update", "amp:agent:env-production"];

/** Whether the Agent Portal page applies to this agent and user. */
export function canUseAgentPortal(input: {
  flagEnabled: boolean;
  agent: AgentPortalCandidate | undefined;
  /** False when auth is disabled: the server then gates nothing. */
  scopesEnforced: boolean;
  scopes: ReadonlySet<string>;
  /** Host-provided access keys; standalone they are always true. */
  hasAccess: (key: "agent_write" | "agent_deploy_production") => boolean;
}): boolean {
  const { flagEnabled, agent, scopesEnforced, scopes, hasAccess } = input;
  return (
    flagEnabled &&
    agent?.agentType?.subType === "chat-api" &&
    hasAccess("agent_write") &&
    hasAccess("agent_deploy_production") &&
    (!scopesEnforced || PUBLISH_SCOPES.every((scope) => scopes.has(scope)))
  );
}

/**
 * Whether to show the Agent Portal page for `agent`: the enableAgentPortal flag is on,
 * the agent is a chat-api agent, and the user may publish (agent:update and
 * agent:env-production). The sidebar and the page's route use the same answer.
 * `resolved` is false until the token's scopes are read, so callers don't redirect early.
 */
export function useAgentPortalAccess(agent: AgentPortalCandidate | undefined): {
  canUse: boolean;
  resolved: boolean;
} {
  const flagEnabled = useFeatureFlag("enableAgentPortal");
  const { hasAccess } = useFeatureManagement();
  const { enforced, resolved, scopes } = useTokenScopes();
  return {
    canUse: canUseAgentPortal({ flagEnabled, agent, scopesEnforced: enforced, scopes, hasAccess }),
    resolved: !enforced || resolved,
  };
}
