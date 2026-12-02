// Copyright (c) 2026, WSO2 LLC. (https://www.wso2.com).
//
// WSO2 LLC. licenses this file to you under the Apache License,
// Version 2.0 (the "License"); you may not use this file except
// in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied.  See the License for the
// specific language governing permissions and limitations
// under the License.

package api

import (
	"github.com/wso2/agent-manager/agent-manager-service/controllers"
	"github.com/wso2/agent-manager/agent-manager-service/middleware"
	"github.com/wso2/agent-manager/agent-manager-service/rbac"
)

const (
	agentPortalListingPath = "/orgs/{orgName}/projects/{projName}/agents/{agentName}/portal-listing"
	agentPublicationBase   = "/orgs/{orgName}/projects/{projName}/agents/{agentName}/environments/{envID}/publication"
)

// registerAgentPublicationRoutes gates the listing and its versions. Listing writes name no
// environment, yet they change what the production versions show, so they declare
// agent:env-production on the route. Version writes are gated like the deploy-settings save:
// agent:update is the capability and the tier floor the early deny. Only production environments
// can be published, so the service's requireEnvironmentTier also demands agent:env-production.
func registerAgentPublicationRoutes(rr *middleware.RouteRegistrar, ctrl controllers.AgentPublicationController) {
	rr.HandleFuncWithValidationAndAuthz("GET "+agentPortalListingPath, rbac.AgentRead, ctrl.GetAgentPortalListing)
	rr.HandleFuncWithValidationAndAllAuthz("PUT "+agentPortalListingPath, ctrl.SaveAgentPortalListing,
		rbac.AgentUpdate, rbac.AgentEnvProduction)
	rr.HandleFuncWithValidationAndAllAuthz("DELETE "+agentPortalListingPath, ctrl.RemoveAgentPortalListing,
		rbac.AgentUpdate, rbac.AgentEnvProduction)

	rr.HandleFuncWithValidationAndAuthz("GET "+agentPublicationBase, rbac.AgentRead, ctrl.GetAgentPublication)
	rr.HandleFuncWithValidationAndAllAuthz("PUT "+agentPublicationBase, ctrl.PublishAgentVersion,
		rbac.AgentUpdate, rbac.AgentEnvNonProduction)
	rr.HandleFuncWithValidationAndAllAuthz("DELETE "+agentPublicationBase, ctrl.UnpublishAgentVersion,
		rbac.AgentUpdate, rbac.AgentEnvNonProduction)
}
