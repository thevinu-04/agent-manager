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

package controllers

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/wso2/agent-manager/agent-manager-service/middleware"
	"github.com/wso2/agent-manager/agent-manager-service/middleware/logger"
	"github.com/wso2/agent-manager/agent-manager-service/models"
	"github.com/wso2/agent-manager/agent-manager-service/services"
	"github.com/wso2/agent-manager/agent-manager-service/spec"
	"github.com/wso2/agent-manager/agent-manager-service/utils"
)

// AgentPublicationController manages an agent's Agent Portal listing and publishes its
// production environments to it as versions.
type AgentPublicationController interface {
	GetAgentPortalListing(w http.ResponseWriter, r *http.Request)
	SaveAgentPortalListing(w http.ResponseWriter, r *http.Request)
	RemoveAgentPortalListing(w http.ResponseWriter, r *http.Request)
	GetAgentPublication(w http.ResponseWriter, r *http.Request)
	PublishAgentVersion(w http.ResponseWriter, r *http.Request)
	UnpublishAgentVersion(w http.ResponseWriter, r *http.Request)
}

type agentPublicationController struct {
	publicationService services.AgentPublicationService
}

// NewAgentPublicationController creates an AgentPublicationController.
func NewAgentPublicationController(publicationService services.AgentPublicationService) AgentPublicationController {
	return &agentPublicationController{publicationService: publicationService}
}

func (c *agentPublicationController) GetAgentPortalListing(w http.ResponseWriter, r *http.Request) {
	ouID, projName, agentName := agentPath(r)
	agent, err := c.publicationService.GetListing(r.Context(), ouID, projName, agentName)
	if err != nil {
		writeAgentPublicationError(w, r, err, "Failed to get the agent's Agent Portal listing")
		return
	}
	utils.WriteSuccessResponse(w, http.StatusOK, toSpecAgentPortalListing(&agent.Listing, agent.Versions))
}

func (c *agentPublicationController) SaveAgentPortalListing(w http.ResponseWriter, r *http.Request) {
	ouID, projName, agentName := agentPath(r)
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req spec.SaveAgentPortalListingRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		utils.WriteErrorResponse(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	listing, err := c.publicationService.SaveListing(r.Context(), ouID, projName, agentName, models.AgentPortalListingRequest{
		DisplayName: req.DisplayName,
		Description: req.GetDescription(),
		Tags:        req.Tags,
	})
	if err != nil {
		writeAgentPublicationError(w, r, err, "Failed to save the agent's Agent Portal listing")
		return
	}
	// A saved listing's versions are unchanged; the console re-reads the listing to show them.
	agent, err := c.publicationService.GetListing(r.Context(), ouID, projName, agentName)
	if err != nil {
		// Saved, but the versions could not be read: answer with the details alone.
		logger.GetLogger(r.Context()).Warn("Could not read the saved listing's versions", "listingId", listing.ID, "error", err)
		utils.WriteSuccessResponse(w, http.StatusOK, toSpecAgentPortalListing(listing, nil))
		return
	}
	utils.WriteSuccessResponse(w, http.StatusOK, toSpecAgentPortalListing(&agent.Listing, agent.Versions))
}

func (c *agentPublicationController) RemoveAgentPortalListing(w http.ResponseWriter, r *http.Request) {
	ouID, projName, agentName := agentPath(r)
	if err := c.publicationService.RemoveListing(r.Context(), ouID, projName, agentName); err != nil {
		writeAgentPublicationError(w, r, err, "Failed to remove the agent from the Agent Portal")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (c *agentPublicationController) GetAgentPublication(w http.ResponseWriter, r *http.Request) {
	ouID, projName, agentName, envName := agentCardPath(r)
	status, err := c.publicationService.GetPublication(r.Context(), ouID, projName, agentName, envName)
	if err != nil {
		writeAgentPublicationError(w, r, err, "Failed to get the agent's publication")
		return
	}
	resp := spec.NewAgentPublicationStatusResponse(status.Publication != nil, toSpecEligibility(status))
	if status.Publication != nil {
		resp.SetPublication(toSpecAgentPublication(status.Publication))
	}
	utils.WriteSuccessResponse(w, http.StatusOK, resp)
}

func (c *agentPublicationController) PublishAgentVersion(w http.ResponseWriter, r *http.Request) {
	ouID, projName, agentName, envName := agentCardPath(r)
	version, err := c.publicationService.PublishVersion(r.Context(), ouID, projName, agentName, envName)
	if err != nil {
		writeAgentPublicationError(w, r, err, "Failed to publish the environment")
		return
	}
	utils.WriteSuccessResponse(w, http.StatusOK, toSpecAgentPublication(version))
}

func (c *agentPublicationController) UnpublishAgentVersion(w http.ResponseWriter, r *http.Request) {
	ouID, projName, agentName, envName := agentCardPath(r)
	if err := c.publicationService.UnpublishVersion(r.Context(), ouID, projName, agentName, envName); err != nil {
		writeAgentPublicationError(w, r, err, "Failed to unpublish the environment")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func agentPath(r *http.Request) (ouID, projName, agentName string) {
	return middleware.OUIDFromRequest(r), r.PathValue(utils.PathParamProjName), r.PathValue(utils.PathParamAgentName)
}

func toSpecAgentPortalListing(l *models.AgentPortalListing, versions []models.PortalAgentVersion) spec.AgentPortalListing {
	out := make([]spec.AgentPortalListingVersion, 0, len(versions))
	for i := range versions {
		v := &versions[i]
		p := &v.Publication
		sv := spec.NewAgentPortalListingVersion(p.ID.String(), p.EnvironmentUUID.String(), p.EnvironmentName,
			v.Available, p.PublishedBy, p.CreatedAt)
		if v.UnavailableReason != "" {
			sv.SetUnavailableReason(spec.PortalVersionUnavailableReason(v.UnavailableReason))
		}
		out = append(out, *sv)
	}
	return *spec.NewAgentPortalListing(l.ID.String(), l.DisplayName, l.Description, nonNilTags(l.Tags),
		l.CreatedAt, l.UpdatedAt, out)
}

func toSpecAgentPublication(p *models.AgentPublication) spec.AgentPublication {
	return *spec.NewAgentPublication(p.ID.String(), p.ListingID.String(), p.EnvironmentUUID.String(),
		p.EnvironmentName, p.PublishedBy, p.CreatedAt, p.UpdatedAt)
}

// nonNilTags keeps a listing without tags an empty JSON array rather than null.
func nonNilTags(tags []string) []string {
	if tags == nil {
		return []string{}
	}
	return tags
}

func toSpecEligibility(status *models.AgentPublicationStatus) spec.AgentPublicationEligibility {
	checks := make([]spec.AgentPublicationEligibilityCheck, 0, len(status.Checks))
	for _, c := range status.Checks {
		check := spec.NewAgentPublicationEligibilityCheck(c.ID, c.Passed)
		if c.Reason != "" {
			check.SetReason(c.Reason)
		}
		checks = append(checks, *check)
	}
	return *spec.NewAgentPublicationEligibility(status.Eligible(), checks)
}

// writeAgentPublicationError maps the publication sentinels, then defers to handleCommonErrors
// (validation errors, not-found, the tier 403 and the audit 503).
func writeAgentPublicationError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	logger.GetLogger(r.Context()).Warn("Agent publication request failed", "path", r.URL.Path, "error", err)
	switch {
	case errors.Is(err, utils.ErrAgentNotPublished), errors.Is(err, utils.ErrAgentPortalListingNotFound):
		utils.WriteErrorResponse(w, http.StatusNotFound, err.Error())
	case errors.Is(err, utils.ErrAgentPortalListingRequired):
		// The console shows the message, so it carries the way out.
		utils.WriteErrorResponse(w, http.StatusConflict, err.Error())
	default:
		handleCommonErrors(w, err, fallback)
	}
}
