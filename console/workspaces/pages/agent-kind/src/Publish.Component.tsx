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

import React from "react";
import { Navigate, Route, Routes, generatePath, useParams } from "react-router-dom";
import { absoluteRouteMap, relativeRouteMap } from "@agent-management-platform/types";
import { useResourceAccess } from "@agent-management-platform/feature-management";
import { useGetAgent } from "@agent-management-platform/api-client";
import { useAgentPortalAccess } from "@agent-management-platform/shared-component";
import { FullPageLoader } from "@agent-management-platform/views";
import { AgentPortalPage } from "./AgentPortal/AgentPortal.Page";
import { AgentPortalListingPage } from "./AgentPortal/AgentPortal.ListingPage";
import { PublishedList } from "./Publish.List";
import { PublishVersionDetails } from "./Publish.VersionDetails";

export const PublishComponent: React.FC = () => {
  const { orgId, projectId, agentId } = useParams<{
    orgId: string;
    projectId: string;
    agentId: string;
  }>();
  const { canWrite } = useResourceAccess("agent_kind");
  // The Agent Portal page applies the sidebar's check, so a typed URL gets the same answer.
  const { data: agent, isLoading: isLoadingAgent } = useGetAgent({
    orgName: orgId,
    projName: projectId,
    agentName: agentId,
  });
  const { canUse: canUseAgentPortal, resolved: portalAccessResolved } = useAgentPortalAccess(agent);
  const portalAccessPending = isLoadingAgent || !portalAccessResolved;
  const publishPath = generatePath(
    absoluteRouteMap.children.org.children.projects.children.agents.children.publish.path,
    { orgId: orgId ?? "", projectId: projectId ?? "", agentId: agentId ?? "" },
  );

  // The Agent Portal pages share one check; a typed URL gets the sidebar's answer.
  const portalRoute = (page: React.ReactElement) =>
    portalAccessPending ? (
      <FullPageLoader />
    ) : canUseAgentPortal ? (
      page
    ) : (
      <Navigate to={publishPath} replace />
    );
  const agentPortalRoutes =
    relativeRouteMap.children.org.children.projects.children.agents.children.publish.children
      .agentPortal;

  return (
    <Routes>
      <Route index element={<PublishedList />} />
      {canWrite && <Route path="create-new-version" element={<PublishedList />} />}
      {canWrite && <Route path="edit-kind" element={<PublishedList />} />}
      <Route path="version-details/:versionId" element={<PublishVersionDetails />} />
      <Route path={agentPortalRoutes.path}>
        <Route index element={portalRoute(<AgentPortalPage />)} />
        <Route
          path={agentPortalRoutes.children.create.path}
          element={portalRoute(<AgentPortalListingPage key="create" mode="create" />)}
        />
        <Route
          path={agentPortalRoutes.children.edit.path}
          element={portalRoute(<AgentPortalListingPage key="edit" mode="edit" />)}
        />
      </Route>
      <Route
        path="*"
        element={
          <Navigate to={publishPath} />
        }
      />
    </Routes>
  );
};

export default PublishComponent;
