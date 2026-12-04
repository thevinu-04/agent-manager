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

import { describe, expect, it, vi } from "vitest";

// Only the pure rule is tested; the hook's sources are stubbed so the module loads alone.
vi.mock("@agent-management-platform/api-client", () => ({ useTokenScopes: vi.fn() }));
vi.mock("@agent-management-platform/feature-management", () => ({
  useFeatureFlag: vi.fn(),
  useFeatureManagement: vi.fn(),
}));

import { canUseAgentPortal } from "./useAgentPortalAccess";

const chatAgent = { agentType: { subType: "chat-api" } };
const publisher = new Set(["amp:agent:read", "amp:agent:update", "amp:agent:env-production"]);
const allowAll = () => true;
const base = {
  flagEnabled: true,
  agent: chatAgent,
  scopesEnforced: true,
  scopes: publisher,
  hasAccess: allowAll,
};

describe("canUseAgentPortal", () => {
  it("is true for a chat-api agent and a user who may publish", () => {
    expect(canUseAgentPortal(base)).toBe(true);
  });

  it("is false with the flag off", () => {
    expect(canUseAgentPortal({ ...base, flagEnabled: false })).toBe(false);
  });

  it("is false for other agent types and while the agent is loading", () => {
    expect(canUseAgentPortal({ ...base, agent: { agentType: { subType: "custom-api" } } })).toBe(false);
    expect(canUseAgentPortal({ ...base, agent: undefined })).toBe(false);
  });

  it("needs both agent:update and agent:env-production", () => {
    expect(canUseAgentPortal({ ...base, scopes: new Set(["amp:agent:update"]) })).toBe(false);
    expect(canUseAgentPortal({ ...base, scopes: new Set(["amp:agent:env-production"]) })).toBe(false);
  });

  it("ignores scopes when auth is disabled", () => {
    expect(canUseAgentPortal({ ...base, scopesEnforced: false, scopes: new Set() })).toBe(true);
  });

  it("respects the host's access keys", () => {
    expect(canUseAgentPortal({ ...base, hasAccess: (key) => key !== "agent_deploy_production" })).toBe(false);
    expect(canUseAgentPortal({ ...base, hasAccess: (key) => key !== "agent_write" })).toBe(false);
  });
});
