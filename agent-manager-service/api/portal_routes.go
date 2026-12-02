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

const portalAgentsBase = "/orgs/{orgName}/portal/agents"

// registerPortalRoutes serves the Agent Portal. Every portal user in the organization sees every
// listed agent; the chat key, issued per version, is the only write, and an audited credential issue.
func registerPortalRoutes(rr *middleware.RouteRegistrar, ctrl controllers.PortalController) {
	rr.HandleFuncWithValidationAndAuthz("GET "+portalAgentsBase, rbac.AgentPortalRead, ctrl.ListPortalAgents)
	rr.HandleFuncWithValidationAndAuthz("GET "+portalAgentsBase+"/{listingId}", rbac.AgentPortalRead, ctrl.GetPortalAgent)
	rr.HandleFuncWithValidationAndAuthz("POST "+portalAgentsBase+"/{listingId}/versions/{publicationId}/chat-key",
		rbac.AgentPortalChat, ctrl.IssuePortalChatKey)
}
