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

import { z } from "zod";
import {
  AGENT_PORTAL_LISTING_LIMITS as LIMITS,
  type SaveAgentPortalListingRequest,
} from "@agent-management-platform/types";

export interface ListingFormValues {
  displayName: string;
  description: string;
  tags: string[];
}

/** Why `tag` can't be added next to `existing`, or undefined when it can. */
export function tagError(tag: string, existing: string[]): string | undefined {
  const value = tag.trim();
  if (!value) return undefined;
  if (existing.length >= LIMITS.TAGS) return `Use at most ${LIMITS.TAGS} tags`;
  if (value.length > LIMITS.TAG) return `Keep each tag to ${LIMITS.TAG} characters or fewer`;
  if (!LIMITS.TAG_PATTERN.test(value)) {
    return "Start with a letter or digit; then use letters, digits, spaces, _ or -";
  }
  if (existing.includes(value)) return `"${value}" is already added`;
  return undefined;
}

export const listingSchema = z.object({
  displayName: z
    .string()
    .trim()
    .min(1, "Enter a display name")
    .max(LIMITS.DISPLAY_NAME, `Keep the name to ${LIMITS.DISPLAY_NAME} characters or fewer`),
  description: z
    .string()
    .trim()
    .max(LIMITS.DESCRIPTION, `Keep the description to ${LIMITS.DESCRIPTION} characters or fewer`),
  tags: z
    .array(z.string())
    .max(LIMITS.TAGS, `Use at most ${LIMITS.TAGS} tags`)
    .refine(
      (tags) => tags.every((tag, i) => !tagError(tag, tags.slice(0, i))),
      "One of the tags isn't valid",
    ),
});

/**
 * The request the form sends, trimmed. Description and tags are always sent, even empty,
 * so clearing them on the edit page clears them on the listing.
 */
export function toSaveRequest(values: ListingFormValues): SaveAgentPortalListingRequest {
  return {
    displayName: values.displayName.trim(),
    description: values.description.trim(),
    tags: values.tags,
  };
}
