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

import { beforeEach, describe, expect, it, vi } from "vitest";
import { httpDELETE, httpGET, httpPUT } from "../utils";
import {
  getAgentPortalListing,
  getAgentPublication,
  publishAgentVersion,
  removeAgentPortalListing,
  saveAgentPortalListing,
  unpublishAgentVersion,
} from "./agent-portal-listing";

vi.mock("../utils", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../utils")>()),
  httpGET: vi.fn(),
  httpPUT: vi.fn(),
  httpDELETE: vi.fn(),
}));

const AGENT = "/api/v1/orgs/acme/projects/people/agents/hr-helper";
const agent = { orgName: "acme", projName: "people", agentName: "hr-helper" };
const env = { ...agent, envId: "production" };
const getToken = async () => "jwt";

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
const noContent = () => new Response(null, { status: 204 });

beforeEach(() => {
  vi.mocked(httpGET).mockReset().mockImplementation(async () => json({}));
  vi.mocked(httpPUT).mockReset().mockImplementation(async () => json({}));
  vi.mocked(httpDELETE).mockReset().mockImplementation(async () => noContent());
});

describe("Agent Portal listing API", () => {
  it("reads the listing", async () => {
    vi.mocked(httpGET).mockImplementation(async () => json({ id: "l1", versions: [] }));
    const listing = await getAgentPortalListing(agent, getToken);
    expect(httpGET).toHaveBeenCalledWith(`${AGENT}/portal-listing`, { token: "jwt" });
    expect(listing.id).toBe("l1");
  });

  it("saves the listing with PUT and returns it", async () => {
    const body = { displayName: "HR Helper", description: "Leave and benefits", tags: ["HR"] };
    vi.mocked(httpPUT).mockImplementation(async () => json({ id: "l1", ...body, versions: [] }));
    const listing = await saveAgentPortalListing(agent, body, getToken);
    expect(httpPUT).toHaveBeenCalledWith(`${AGENT}/portal-listing`, body, { token: "jwt" });
    expect(listing.displayName).toBe("HR Helper");
  });

  it("removes the listing and accepts 204", async () => {
    await expect(removeAgentPortalListing(agent, getToken)).resolves.toBeUndefined();
    expect(httpDELETE).toHaveBeenCalledWith(`${AGENT}/portal-listing`, { token: "jwt" });
  });

  it("encodes every path part", async () => {
    await getAgentPortalListing({ orgName: "a b", projName: "p/q", agentName: "x?y" }, getToken);
    expect(httpGET).toHaveBeenCalledWith(
      "/api/v1/orgs/a%20b/projects/p%2Fq/agents/x%3Fy/portal-listing", { token: "jwt" });
  });

  it("refuses a missing path part instead of calling the API", async () => {
    await expect(getAgentPortalListing({ ...agent, agentName: undefined }, getToken))
      .rejects.toThrow("agentName");
    expect(httpGET).not.toHaveBeenCalled();
  });
});

describe("Agent Portal version API", () => {
  it("reads an environment's publication status", async () => {
    const status = { published: false, eligibility: { eligible: true, checks: [] } };
    vi.mocked(httpGET).mockImplementation(async () => json(status));
    await expect(getAgentPublication(env, getToken)).resolves.toEqual(status);
    expect(httpGET).toHaveBeenCalledWith(`${AGENT}/environments/production/publication`, { token: "jwt" });
  });

  it("publishes an environment with an empty PUT", async () => {
    vi.mocked(httpPUT).mockImplementation(async () => json({ id: "v1", environmentName: "production" }));
    const version = await publishAgentVersion(env, getToken);
    expect(httpPUT).toHaveBeenCalledWith(`${AGENT}/environments/production/publication`, {}, { token: "jwt" });
    expect(version.id).toBe("v1");
  });

  it("unpublishes an environment and accepts 204", async () => {
    await expect(unpublishAgentVersion(env, getToken)).resolves.toBeUndefined();
    expect(httpDELETE).toHaveBeenCalledWith(`${AGENT}/environments/production/publication`, { token: "jwt" });
  });

  it("refuses a missing environment", async () => {
    await expect(publishAgentVersion({ ...env, envId: undefined }, getToken)).rejects.toThrow("envId");
    expect(httpPUT).not.toHaveBeenCalled();
  });
});
