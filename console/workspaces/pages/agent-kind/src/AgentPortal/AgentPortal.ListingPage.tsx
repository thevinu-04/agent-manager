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

import { useCallback, useEffect, useMemo, useState } from "react";
import { Navigate, generatePath, useNavigate, useParams } from "react-router-dom";
import { Skeleton, Stack } from "@wso2/oxygen-ui";
import { PageLayout, useReturnTo } from "@agent-management-platform/views";
import {
  useGetAgentPortalListing,
  useSaveAgentPortalListing,
} from "@agent-management-platform/api-client";
import { absoluteRouteMap } from "@agent-management-platform/types";
import { ListingForm } from "./ListingForm";
import { toSaveRequest, type ListingFormValues } from "./listingSchema";

const EMPTY: ListingFormValues = { displayName: "", description: "", tags: [] };

/**
 * The create (`…/agent-portal/create`) and edit (`…/agent-portal/edit`) listing pages.
 * Creating publishes nothing; both return to the Agent Portal page.
 */
export function AgentPortalListingPage({ mode }: { mode: "create" | "edit" }) {
  const { orgId, projectId, agentId } = useParams<{
    orgId: string;
    projectId: string;
    agentId: string;
  }>();
  const navigate = useNavigate();
  const params = useMemo(
    () => ({ orgName: orgId, projName: projectId, agentName: agentId }),
    [orgId, projectId, agentId],
  );
  const portalPath = generatePath(
    absoluteRouteMap.children.org.children.projects.children.agents.children.publish.children
      .agentPortal.path,
    { orgId: orgId ?? "", projectId: projectId ?? "", agentId: agentId ?? "" },
  );
  const returnTo = useReturnTo(portalPath);
  const { data: listing, isLoading } = useGetAgentPortalListing(params);
  const { mutateAsync: saveListing, isPending } = useSaveAgentPortalListing();

  const handleSubmit = useCallback(
    async (values: ListingFormValues) => {
      await saveListing({ params, body: toSaveRequest(values) });
    },
    [saveListing, params],
  );
  const handleDone = useCallback(() => navigate(returnTo), [navigate, returnTo]);

  const isCreate = mode === "create";
  // One listing per agent: create only while there is none, edit only once there is one.
  // Decided once, on first load: a successful create puts the listing in the cache before
  // the form navigates away, and must not turn into a redirect.
  const [allowed, setAllowed] = useState<boolean>();
  useEffect(() => {
    if (allowed === undefined && !isLoading) setAllowed(isCreate ? !listing : Boolean(listing));
  }, [allowed, isLoading, isCreate, listing]);
  const header = {
    title: isCreate ? "Publish to Agent Portal" : "Edit Agent Portal listing",
    description: "Shown to staff in the Agent Portal catalog. You publish environments next.",
    backHref: portalPath,
    backLabel: "Back to Agent Portal",
    avatar: null,
  };

  if (allowed === undefined) {
    return (
      <PageLayout {...header}>
        <Stack spacing={2}>
          <Skeleton variant="rounded" height={56} />
          <Skeleton variant="rounded" height={120} />
          <Skeleton variant="rounded" height={56} />
        </Stack>
      </PageLayout>
    );
  }

  if (!allowed) {
    return <Navigate to={portalPath} replace />;
  }

  return (
    <PageLayout {...header}>
      <ListingForm
        initialValues={
          !isCreate && listing
            ? {
                displayName: listing.displayName,
                description: listing.description,
                tags: listing.tags,
              }
            : EMPTY
        }
        submitLabel={isCreate ? "Create listing" : "Save changes"}
        submittingLabel={isCreate ? "Creating" : "Saving"}
        isSubmitting={isPending}
        onSubmit={handleSubmit}
        onDone={handleDone}
      />
    </PageLayout>
  );
}
