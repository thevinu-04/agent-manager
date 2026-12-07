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

import { useCallback } from "react";
import { Link, generatePath, useLocation, useParams } from "react-router-dom";
import {
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  Skeleton,
  Stack,
  Typography,
} from "@wso2/oxygen-ui";
import { MessagesSquare, ServerCrash, Trash } from "@wso2/oxygen-ui-icons-react";
import {
  EntityAvatar,
  PageLayout,
  StateNotice,
  returnToState,
} from "@agent-management-platform/views";
import {
  useGetAgentPortalListing,
  useRemoveAgentPortalListing,
} from "@agent-management-platform/api-client";
import {
  absoluteRouteMap,
  type AgentPortalListing,
  type AgentPortalListingVersion,
} from "@agent-management-platform/types";
import { useConfirmationDialog } from "@agent-management-platform/shared-component";
import { DangerZoneCard } from "../subComponents/DangerZoneCard";
import { SectionCard } from "../subComponents/SectionCard";

/** A button that opens a listing page and brings the user back here afterwards. */
function ListingPageButton(
  { label, variant, to }: { label: string; variant: "contained" | "outlined"; to: string },
) {
  const location = useLocation();
  return (
    <Button variant={variant} component={Link} to={to} state={returnToState(location)}>
      {label}
    </Button>
  );
}

const UNAVAILABLE_REASON: Record<string, string> = {
  NOT_DEPLOYED: "Not deployed",
  PORTAL_ACCESS_OFF: "Portal access is off",
};

/** The details portal users see, shared by every published environment. */
function ListingDetailsCard(
  { listing, editPath }: { listing: AgentPortalListing; editPath: string },
) {
  return (
    <Card variant="outlined">
      <CardContent sx={{ display: "flex", gap: 2, alignItems: "flex-start" }}>
        <EntityAvatar name={listing.displayName} shape="rounded" />
        <Stack spacing={1} sx={{ flexGrow: 1, minWidth: 0 }}>
          <Typography variant="h6">{listing.displayName}</Typography>
          <Typography variant="body2" color="text.secondary">
            {listing.description || "No description"}
          </Typography>
          {listing.tags.length > 0 && (
            <Stack direction="row" spacing={1} useFlexGap flexWrap="wrap">
              {listing.tags.map((tag) => (
                <Chip key={tag} label={tag} size="small" variant="outlined" />
              ))}
            </Stack>
          )}
        </Stack>
        <ListingPageButton label="Edit details" variant="outlined" to={editPath} />
      </CardContent>
    </Card>
  );
}

/**
 * Interim list of published environments. The next steps replace it with the table,
 * Unpublish and the Publish environment drawer.
 */
function PublishedEnvironmentsCard({ versions }: { versions: AgentPortalListingVersion[] }) {
  return (
    <SectionCard title="Published environments">
      {versions.length === 0 ? (
        <Typography variant="body2" color="text.secondary">
          Not visible in the Agent Portal until you publish an environment.
        </Typography>
      ) : (
        <Stack spacing={1}>
          {versions.map((version) => (
            <Typography key={version.id} variant="body2">
              {version.environmentName}
              {" · "}
              {version.available
                ? "Available"
                : `Unavailable (${UNAVAILABLE_REASON[version.unavailableReason ?? ""] ?? "unknown"})`}
            </Typography>
          ))}
        </Stack>
      )}
    </SectionCard>
  );
}

/** "production", "production and production-v1", or "a, b and c". */
function joinNames(names: string[]): string {
  if (names.length <= 1) return names.join("");
  return `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`;
}

export function AgentPortalPage() {
  const { orgId, projectId, agentId } = useParams<{
    orgId: string;
    projectId: string;
    agentId: string;
  }>();
  const params = { orgName: orgId, projName: projectId, agentName: agentId };
  const portalRoute =
    absoluteRouteMap.children.org.children.projects.children.agents.children.publish.children
      .agentPortal;
  const pathParams = { orgId: orgId ?? "", projectId: projectId ?? "", agentId: agentId ?? "" };
  const createPath = generatePath(portalRoute.children.create.path, pathParams);
  const editPath = generatePath(portalRoute.children.edit.path, pathParams);
  const { data: listing, isLoading, isError } = useGetAgentPortalListing(params);
  const { mutate: removeListing, isPending: isRemoving } = useRemoveAgentPortalListing();
  const { addConfirmation } = useConfirmationDialog();

  const handleRemove = useCallback(() => {
    const names = (listing?.versions ?? []).map((v) => v.environmentName);
    addConfirmation({
      analytics: { entity: "agent-portal-listing", action: "remove" },
      title: "Remove from Agent Portal",
      description: names.length
        ? `This unpublishes ${joinNames(names)} and deletes the listing. Staff can no longer ` +
          "find or chat with this agent; chat keys already issued expire within 10 minutes."
        : "This deletes the listing. No environment is published, so staff can't see it now.",
      confirmButtonText: "Remove",
      confirmButtonColor: "error",
      confirmButtonIcon: <Trash size={16} />,
      onConfirm: () => removeListing({ orgName: orgId, projName: projectId, agentName: agentId }),
    });
  }, [addConfirmation, listing, removeListing, orgId, projectId, agentId]);

  let content;
  if (isLoading) {
    content = (
      <Stack spacing={2}>
        <Skeleton variant="rounded" height={120} />
        <Skeleton variant="rounded" height={160} />
      </Stack>
    );
  } else if (isError) {
    content = (
      <StateNotice
        icon={ServerCrash}
        tone="error"
        title="Couldn't load the Agent Portal listing"
        description="The listing failed to load. Reload the page to try again."
        actions={
          <Button variant="outlined" onClick={() => window.location.reload()}>
            Reload page
          </Button>
        }
      />
    );
  } else if (!listing) {
    content = (
      <StateNotice
        icon={MessagesSquare}
        title="Not in the Agent Portal yet"
        description="Publish this agent so staff can find it in the Agent Portal and chat with it."
        actions={
          <ListingPageButton label="Publish to Agent Portal" variant="contained" to={createPath} />
        }
      />
    );
  } else {
    content = (
      <Stack spacing={2}>
        <ListingDetailsCard listing={listing} editPath={editPath} />
        <PublishedEnvironmentsCard versions={listing.versions} />
        <Box>
          <DangerZoneCard
            title="Remove from Agent Portal"
            description={
              "Unpublishes every environment and deletes the listing. " +
              "Issued chat keys expire within 10 minutes."
            }
            buttonLabel="Remove"
            pendingLabel="Removing…"
            isPending={isRemoving}
            onClick={handleRemove}
          />
        </Box>
      </Stack>
    );
  }

  return (
    <PageLayout
      title="Agent Portal"
      description="Make this agent available to staff in the Agent Portal."
      avatar={null}
    >
      {content}
    </PageLayout>
  );
}
