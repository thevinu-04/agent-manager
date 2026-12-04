/**
 * Copyright (c) 2026, WSO2 LLC. (https://www.wso2.com).
 *
 * WSO2 LLC. licenses this file to you under the Apache License,
 * Version 2.0 (the "License"); you may not use this file except
 * in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing,
 * software distributed under the License is distributed on an
 * "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
 * KIND, either express or implied.  See the License for the
 * specific language governing permissions and limitations
 * under the License.
 */

import { describe, expect, it, vi } from "vitest";

vi.mock("@agent-management-platform/auth", () => ({ useAuthHooks: () => ({}) }));

import { hasConsoleAccess } from "./token-scopes";

describe("hasConsoleAccess", () => {
  it("is false for an Agent Portal User's console token", () => {
    // The console doesn't request the portal scopes, so only the profile ones arrive.
    expect(hasConsoleAccess(["openid", "profile", "email", "amp:profile:read", "amp:profile:update-attributes"]))
      .toBe(false);
  });

  it("is false when the token does carry the portal scopes", () => {
    expect(hasConsoleAccess(["openid", "amp:agent-portal:read", "amp:agent-portal:chat", "amp:profile:read"]))
      .toBe(false);
  });

  it("is false with no scopes at all", () => {
    expect(hasConsoleAccess([])).toBe(false);
    expect(hasConsoleAccess(["openid", "profile", "email"])).toBe(false);
  });

  it("is true for any console scope, even alone", () => {
    expect(hasConsoleAccess(["amp:org:view"])).toBe(true);
    expect(hasConsoleAccess(new Set(["amp:profile:read", "amp:agent:read"]))).toBe(true);
  });

  it("is true for an Admin, who also holds the portal scopes", () => {
    expect(hasConsoleAccess(["openid", "amp:org:view", "amp:agent:update", "amp:agent-portal:read"])).toBe(true);
  });

  it("does not mistake a lookalike prefix for a portal scope", () => {
    expect(hasConsoleAccess(["amp:agent-portal-admin:manage"])).toBe(true);
  });
});
