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

import { describe, expect, it } from "vitest";
import { listingSchema, tagError, toSaveRequest } from "./listingSchema";

const valid = { displayName: "HR Helper", description: "Leave and benefits", tags: ["HR"] };

describe("listingSchema", () => {
  it("accepts a name with optional description and tags", () => {
    expect(listingSchema.safeParse(valid).success).toBe(true);
    expect(listingSchema.safeParse({ displayName: "HR", description: "", tags: [] }).success).toBe(true);
  });

  it("needs a display name of at most 100 characters", () => {
    expect(listingSchema.safeParse({ ...valid, displayName: "   " }).success).toBe(false);
    expect(listingSchema.safeParse({ ...valid, displayName: "x".repeat(101) }).success).toBe(false);
    expect(listingSchema.safeParse({ ...valid, displayName: "x".repeat(100) }).success).toBe(true);
  });

  it("caps the description at 1000 characters", () => {
    expect(listingSchema.safeParse({ ...valid, description: "x".repeat(1001) }).success).toBe(false);
  });

  it("refuses more than 10 tags, a bad tag or a duplicate", () => {
    const eleven = Array.from({ length: 11 }, (_, i) => `t${i}`);
    expect(listingSchema.safeParse({ ...valid, tags: eleven }).success).toBe(false);
    expect(listingSchema.safeParse({ ...valid, tags: ["#hr"] }).success).toBe(false);
    expect(listingSchema.safeParse({ ...valid, tags: ["HR", "HR"] }).success).toBe(false);
  });
});

describe("tagError", () => {
  it("accepts letters, digits, spaces, _ and -", () => {
    expect(tagError("Leave policy_2-b", [])).toBeUndefined();
  });

  it("explains each refusal", () => {
    expect(tagError("#hr", [])).toMatch(/letter or digit/);
    expect(tagError(" leading", [])).toBeUndefined(); // trimmed first
    expect(tagError("-hr", [])).toMatch(/letter or digit/);
    expect(tagError("x".repeat(33), [])).toMatch(/32 characters/);
    expect(tagError("HR", ["HR"])).toMatch(/already added/);
    expect(tagError("new", Array.from({ length: 10 }, (_, i) => `t${i}`))).toMatch(/at most 10/);
  });

  it("ignores an empty entry", () => {
    expect(tagError("   ", [])).toBeUndefined();
  });
});

describe("toSaveRequest", () => {
  it("trims and always sends description and tags, so clearing them clears the listing", () => {
    expect(toSaveRequest({ displayName: "  HR Helper ", description: "  ", tags: [] }))
      .toEqual({ displayName: "HR Helper", description: "", tags: [] });
  });
});
