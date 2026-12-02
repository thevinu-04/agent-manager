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

package services

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/wso2/agent-manager/agent-manager-service/audit"
	"github.com/wso2/agent-manager/agent-manager-service/clients/openchoreosvc/client"
	"github.com/wso2/agent-manager/agent-manager-service/middleware/jwtassertion"
	"github.com/wso2/agent-manager/agent-manager-service/models"
	"github.com/wso2/agent-manager/agent-manager-service/repositories"
	"github.com/wso2/agent-manager/agent-manager-service/spec"
	"github.com/wso2/agent-manager/agent-manager-service/utils"
)

// Listing limits, as the publication API documents them.
const (
	listingDisplayNameMaxLen = 100
	listingDescriptionMaxLen = 1000
	listingMaxTags           = 10
	listingTagMaxLen         = 32
)

var listingTagPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _-]*$`)

// AgentDeploySettingsUpdater is the part of the agent service publishing needs: it changes an
// agent's CORS through the same path, and with the same pod rollout, as the deploy-settings save.
type AgentDeploySettingsUpdater interface {
	UpdateAgentDeploySettings(ctx context.Context, ouID, projectName, agentName string, req *spec.UpdateAgentDeploySettingsRequest) error
}

// AgentPublicationService manages an agent's Agent Portal listing and publishes its production
// environments to it as versions.
type AgentPublicationService interface {
	// GetListing returns the agent's listing with every version and whether each is available.
	GetListing(ctx context.Context, ouID, projectName, agentName string) (*models.PortalAgent, error)
	// SaveListing creates the agent's listing or updates its details. It publishes nothing.
	SaveListing(ctx context.Context, ouID, projectName, agentName string, req models.AgentPortalListingRequest) (*models.AgentPortalListing, error)
	// RemoveListing unpublishes every version and deletes the listing, removing the portal origin
	// from the agent's CORS wherever publishing added it.
	RemoveListing(ctx context.Context, ouID, projectName, agentName string) error

	// GetPublication returns the agent's version in the environment, if any, and the eligibility
	// checks. Reading needs no environment-tier permission.
	GetPublication(ctx context.Context, ouID, projectName, agentName, envName string) (*models.AgentPublicationStatus, error)
	// PublishVersion publishes the environment as a version of the agent's listing, adding the
	// portal origin to its CORS when missing. Publishing an environment again changes nothing.
	PublishVersion(ctx context.Context, ouID, projectName, agentName, envName string) (*models.AgentPublication, error)
	// UnpublishVersion removes the environment's version, and the portal origin when publishing
	// added it. The listing stays, hidden from the portal once it has no versions.
	UnpublishVersion(ctx context.Context, ouID, projectName, agentName, envName string) error
}

type agentPublicationService struct {
	listingRepo     repositories.AgentPortalListingRepository
	repo            repositories.AgentPublicationRepository
	agentConfigRepo repositories.AgentConfigRepository
	ocClient        client.OpenChoreoClient
	deploySettings  AgentDeploySettingsUpdater
	tx              TxRunner
	availability    *portalAvailability
	// portalOrigin is PORTAL_PUBLIC_ORIGIN; empty when no portal is deployed.
	portalOrigin string
	logger       *slog.Logger
}

// NewAgentPublicationService creates an AgentPublicationService.
func NewAgentPublicationService(
	listingRepo repositories.AgentPortalListingRepository,
	repo repositories.AgentPublicationRepository,
	agentConfigRepo repositories.AgentConfigRepository,
	ocClient client.OpenChoreoClient,
	deploySettings AgentDeploySettingsUpdater,
	tx TxRunner,
	portalOrigin string,
	logger *slog.Logger,
) AgentPublicationService {
	return &agentPublicationService{
		listingRepo:     listingRepo,
		repo:            repo,
		agentConfigRepo: agentConfigRepo,
		ocClient:        ocClient,
		deploySettings:  deploySettings,
		tx:              tx,
		availability: &portalAvailability{
			agentConfigRepo: agentConfigRepo,
			ocClient:        ocClient,
			portalOrigin:    portalOrigin,
			logger:          logger,
		},
		portalOrigin: portalOrigin,
		logger:       logger,
	}
}

func (s *agentPublicationService) GetListing(ctx context.Context, ouID, projectName, agentName string) (*models.PortalAgent, error) {
	if _, err := getAgent(ctx, s.ocClient, ouID, projectName, agentName); err != nil {
		return nil, err
	}
	listing, err := s.listing(ctx, ouID, projectName, agentName, utils.ErrAgentPortalListingNotFound)
	if err != nil {
		return nil, err
	}
	versions, err := s.repo.ListForListings(ctx, ouID, []uuid.UUID{listing.ID})
	if err != nil {
		return nil, fmt.Errorf("failed to read the listing's versions: %w", err)
	}
	return &s.availability.describe(ctx, ouID, []models.AgentPortalListing{*listing}, versions)[0], nil
}

func (s *agentPublicationService) SaveListing(
	ctx context.Context, ouID, projectName, agentName string, req models.AgentPortalListingRequest,
) (*models.AgentPortalListing, error) {
	req, err := normalizeListingRequest(req)
	if err != nil {
		return nil, err
	}
	agent, err := getAgent(ctx, s.ocClient, ouID, projectName, agentName)
	if err != nil {
		return nil, err
	}
	// What everyone in the organization reads about the agent changes, so it is refused when it
	// cannot be recorded.
	attempt, err := s.beginAudit(ctx, audit.ActionAgentSavePortalListing, agent, ouID, projectName, "",
		audit.Detail("displayName", req.DisplayName), audit.Detail("tagCount", len(req.Tags)))
	if err != nil {
		return nil, err
	}
	listing, err := s.listingRepo.Save(ctx, &models.AgentPortalListing{
		OUID:        ouID,
		ProjectName: projectName,
		AgentName:   agentName,
		DisplayName: req.DisplayName,
		Description: req.Description,
		Tags:        req.Tags,
		PublishedBy: jwtassertion.CallerSubject(ctx),
	})
	if err != nil {
		err = fmt.Errorf("failed to save the Agent Portal listing: %w", err)
		attempt.Complete(ctx, err)
		return nil, err
	}
	attempt.Complete(ctx, nil, audit.Detail("listingId", listing.ID.String()))
	s.logger.Info("Agent Portal listing saved", "ouID", ouID, "projectName", projectName,
		"agentName", agentName, "listingId", listing.ID)
	return listing, nil
}

func (s *agentPublicationService) RemoveListing(ctx context.Context, ouID, projectName, agentName string) error {
	agent, err := getAgent(ctx, s.ocClient, ouID, projectName, agentName)
	if err != nil {
		return err
	}
	listing, err := s.listing(ctx, ouID, projectName, agentName, utils.ErrAgentPortalListingNotFound)
	if err != nil {
		return err
	}
	attempt, err := s.beginAudit(ctx, audit.ActionAgentRemovePortalListing, agent, ouID, projectName, "",
		audit.Detail("listingId", listing.ID.String()), audit.Detail("displayName", listing.DisplayName))
	if err != nil {
		return err
	}

	// The versions are removed first, and returned, so their CORS can be cleaned up; the listing
	// goes in the same transaction, so a version published meanwhile cannot outlive it.
	var removed []models.AgentPublication
	err = s.tx(ctx, func(tx *gorm.DB) error {
		var err error
		if removed, err = s.repo.WithTx(tx).DeleteForAgent(ctx, ouID, projectName, agentName); err != nil {
			return fmt.Errorf("failed to remove the listing's versions: %w", err)
		}
		if _, err = s.listingRepo.WithTx(tx).Delete(ctx, ouID, projectName, agentName); err != nil {
			if errors.Is(err, repositories.ErrAgentPortalListingNotFound) {
				// Removed concurrently.
				return utils.ErrAgentPortalListingNotFound
			}
			return fmt.Errorf("failed to remove the Agent Portal listing: %w", err)
		}
		return nil
	})
	if err != nil {
		attempt.Complete(ctx, err)
		return err
	}

	// Best effort, as for an unpublish: the listing is gone and no new keys are issued.
	environments := make([]string, 0, len(removed))
	originsRemoved, originsLeft := 0, 0
	for _, v := range removed {
		environments = append(environments, v.EnvironmentName)
		if !v.CORSOriginAdded {
			continue
		}
		if s.removePortalOrigin(ctx, ouID, projectName, agentName, v.EnvironmentName) {
			originsRemoved++
		} else {
			originsLeft++
		}
	}
	attempt.Complete(ctx, nil, audit.Detail("environments", environments),
		audit.Detail("corsOriginsRemoved", originsRemoved), audit.Detail("corsOriginsLeft", originsLeft))
	s.logger.Info("Agent removed from the Agent Portal", "ouID", ouID, "projectName", projectName,
		"agentName", agentName, "listingId", listing.ID, "versions", len(removed))
	return nil
}

func (s *agentPublicationService) GetPublication(ctx context.Context, ouID, projectName, agentName, envName string) (*models.AgentPublicationStatus, error) {
	agent, err := getAgent(ctx, s.ocClient, ouID, projectName, agentName)
	if err != nil {
		return nil, err
	}
	env, err := s.ocClient.GetEnvironment(ctx, ouID, envName)
	if err != nil {
		return nil, translateEnvironmentError(err)
	}
	envUUID, err := parseEnvUUID(env)
	if err != nil {
		return nil, err
	}
	checks, _, err := s.eligibility(ctx, ouID, projectName, agent, env)
	if err != nil {
		return nil, err
	}
	status := &models.AgentPublicationStatus{Checks: checks}

	switch version, err := s.repo.Get(ctx, ouID, projectName, agentName, envUUID); {
	case errors.Is(err, repositories.ErrAgentPublicationNotFound):
	case err != nil:
		return nil, fmt.Errorf("failed to read the agent's version in %s: %w", env.Name, err)
	default:
		status.Publication = version
	}
	return status, nil
}

func (s *agentPublicationService) PublishVersion(ctx context.Context, ouID, projectName, agentName, envName string) (*models.AgentPublication, error) {
	if s.portalOrigin == "" {
		return nil, utils.NewValidationError("The Agent Portal is not configured on this platform",
			"PORTAL_PUBLIC_ORIGIN is not set")
	}
	agent, err := getAgent(ctx, s.ocClient, ouID, projectName, agentName)
	if err != nil {
		return nil, err
	}
	// Loads the environment and refuses a caller without its tier: agent:env-production here.
	env, err := requireEnvironmentTier(ctx, s.ocClient, s.logger, ouID, envName)
	if err != nil {
		return nil, err
	}
	envUUID, err := parseEnvUUID(env)
	if err != nil {
		return nil, err
	}
	checks, apiCfg, err := s.eligibility(ctx, ouID, projectName, agent, env)
	if err != nil {
		return nil, err
	}
	if failed := models.FirstFailedPublicationCheck(checks); failed != nil {
		return nil, utils.NewValidationErrorf(failed.Reason, "eligibility check %s failed", failed.ID)
	}

	// Early exits only, so a doomed or repeated publish does not restart the agent's pods; Add decides.
	listing, err := s.listing(ctx, ouID, projectName, agentName, utils.ErrAgentPortalListingRequired)
	if err != nil {
		return nil, err
	}
	switch existing, err := s.repo.Get(ctx, ouID, projectName, agentName, envUUID); {
	case errors.Is(err, repositories.ErrAgentPublicationNotFound):
	case err != nil:
		return nil, fmt.Errorf("failed to read the agent's version in %s: %w", env.Name, err)
	default:
		// Already published: nothing changes, so nothing is recorded.
		return existing, nil
	}

	// Publishing exposes the agent to the whole organization and can restart it, so it is refused
	// when it cannot be recorded. Everything before this point changes nothing.
	attempt, err := s.beginAudit(ctx, audit.ActionAgentPublishToPortal, agent, ouID, projectName, env.Name,
		audit.Detail("listingId", listing.ID.String()), audit.Detail("displayName", listing.DisplayName))
	if err != nil {
		return nil, err
	}
	version, originAdded, originRemoved, err := s.applyPublish(ctx, ouID, projectName, agentName, env, envUUID, apiCfg)
	attempt.Complete(ctx, err, audit.Detail("corsOriginAdded", originAdded), audit.Detail("corsOriginRemoved", originRemoved))
	if err != nil {
		return nil, err
	}
	s.logger.Info("Agent environment published to the Agent Portal", "ouID", ouID, "projectName", projectName,
		"agentName", agentName, "environment", env.Name, "listingId", listing.ID, "publicationId", version.ID,
		"corsOriginAdded", originAdded)
	return version, nil
}

// applyPublish adds the portal origin when missing and adds the version. It reports whether it
// added the origin and, when adding the version failed, whether it took the origin back out.
func (s *agentPublicationService) applyPublish(
	ctx context.Context, ouID, projectName, agentName string, env *models.EnvironmentResponse, envUUID uuid.UUID,
	apiCfg resolvedCORSConfig,
) (version *models.AgentPublication, originAdded, originRemoved bool, err error) {
	if !originAllowed(apiCfg.CORSAllowOrigins, s.portalOrigin) {
		origins := append(slices.Clone(apiCfg.CORSAllowOrigins), s.portalOrigin)
		if err := s.setCORSOrigins(ctx, ouID, projectName, agentName, env.Name, origins); err != nil {
			return nil, false, false, fmt.Errorf("failed to add the Agent Portal origin to the agent's CORS: %w", err)
		}
		originAdded = true
	}

	version, created, err := s.repo.Add(ctx, ouID, projectName, agentName, &models.AgentPublication{
		EnvironmentUUID: envUUID,
		EnvironmentName: env.Name,
		CORSOriginAdded: originAdded,
		PublishedBy:     jwtassertion.CallerSubject(ctx),
	})
	if err != nil {
		if originAdded {
			// Nothing was published, so the origin this call added must not outlive it.
			originRemoved = s.removePortalOrigin(ctx, ouID, projectName, agentName, env.Name)
		}
		if errors.Is(err, repositories.ErrAgentPortalListingNotFound) {
			// Lost a race with the listing's removal.
			return nil, originAdded, originRemoved, utils.ErrAgentPortalListingRequired
		}
		return nil, originAdded, originRemoved, fmt.Errorf("failed to publish the version: %w", err)
	}
	if !created && originAdded {
		// Lost a race with a concurrent publish of the same environment. Its row says whether it
		// added the origin; the origin stays, since that publish may rely on it.
		s.logger.Warn("A concurrent publish already added this Agent Portal version; the CORS origin added here stays",
			"ouID", ouID, "agentName", agentName, "environment", env.Name, "publicationId", version.ID)
	}
	return version, originAdded, false, nil
}

func (s *agentPublicationService) UnpublishVersion(ctx context.Context, ouID, projectName, agentName, envName string) error {
	agent, err := getAgent(ctx, s.ocClient, ouID, projectName, agentName)
	if err != nil {
		return err
	}
	env, err := requireEnvironmentTier(ctx, s.ocClient, s.logger, ouID, envName)
	if err != nil {
		return err
	}
	envUUID, err := parseEnvUUID(env)
	if err != nil {
		return err
	}
	// With no listing there are no versions either.
	listing, err := s.listing(ctx, ouID, projectName, agentName, utils.ErrAgentNotPublished)
	if err != nil {
		return err
	}
	attempt, err := s.beginAudit(ctx, audit.ActionAgentUnpublishFromPortal, agent, ouID, projectName, env.Name,
		audit.Detail("listingId", listing.ID.String()), audit.Detail("displayName", listing.DisplayName))
	if err != nil {
		return err
	}
	removed, err := s.repo.Delete(ctx, ouID, projectName, agentName, envUUID)
	if errors.Is(err, repositories.ErrAgentPublicationNotFound) {
		err = utils.ErrAgentNotPublished
	} else if err != nil {
		err = fmt.Errorf("failed to unpublish the version: %w", err)
	}
	if err != nil {
		attempt.Complete(ctx, err)
		return err
	}
	// Best effort: the version is gone and no new keys are issued for it, so a leftover origin is
	// harmless. The record shows it: corsOriginAdded without corsOriginRemoved.
	originRemoved := false
	if removed.CORSOriginAdded {
		originRemoved = s.removePortalOrigin(ctx, ouID, projectName, agentName, env.Name)
	}
	attempt.Complete(ctx, nil,
		audit.Detail("corsOriginAdded", removed.CORSOriginAdded), audit.Detail("corsOriginRemoved", originRemoved))
	s.logger.Info("Agent environment unpublished from the Agent Portal", "ouID", ouID, "projectName", projectName,
		"agentName", agentName, "environment", env.Name, "listingId", listing.ID, "publicationId", removed.ID)
	return nil
}

// listing reads the agent's listing, returning notFound when it has none.
func (s *agentPublicationService) listing(ctx context.Context, ouID, projectName, agentName string, notFound error) (*models.AgentPortalListing, error) {
	listing, err := s.listingRepo.GetByAgent(ctx, ouID, projectName, agentName)
	if errors.Is(err, repositories.ErrAgentPortalListingNotFound) {
		return nil, notFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read the Agent Portal listing: %w", err)
	}
	return listing, nil
}

// beginAudit writes the intent record, or refuses the change with the error that maps to a 503.
// envName is empty for listing changes, which apply to no one environment.
func (s *agentPublicationService) beginAudit(
	ctx context.Context, action audit.Action, agent *models.AgentResponse, ouID, projectName, envName string, opts ...audit.Option,
) (*audit.Attempt, error) {
	all := []audit.Option{
		audit.Org(ouID),
		audit.ResourceNamed(audit.ResourceAgent, agent.UUID, agent.Name),
		audit.Project(projectName),
		audit.Detail("agentName", agent.Name),
	}
	if envName != "" {
		all = append(all, audit.Environment(envName))
	}
	all = append(all, opts...)
	attempt, err := audit.Begin(ctx, action, all...)
	if err == nil {
		return attempt, nil
	}
	s.logger.Error("Refusing the Agent Portal change: audit record could not be written",
		"action", action, "agentName", agent.Name, "error", err)
	if errors.Is(err, audit.ErrRecorderUnavailable) {
		return nil, err
	}
	return nil, fmt.Errorf("%w: %w", audit.ErrRecorderUnavailable, err)
}

// eligibility runs the publication checks and returns the agent's effective API settings in the
// environment, the ones its next deploy would use.
func (s *agentPublicationService) eligibility(
	ctx context.Context, ouID, projectName string, agent *models.AgentResponse, env *models.EnvironmentResponse,
) ([]models.AgentPublicationCheck, resolvedCORSConfig, error) {
	checks := make([]models.AgentPublicationCheck, 0, 5)
	add := func(id string, passed bool, reason string) {
		if passed {
			reason = ""
		}
		checks = append(checks, models.AgentPublicationCheck{ID: id, Passed: passed, Reason: reason})
	}

	add(models.PublicationCheckProductionEnvironment, env.IsProduction,
		"Only production environments can be published to the Agent Portal.")

	internal := !isExternalProvisioned(agent)
	add(models.PublicationCheckChatAPI,
		internal && agent.Type.Type == string(utils.AgentTypeAPI) && agent.Type.SubType == string(utils.AgentSubTypeChatAPI),
		"Only internal agents with the chat-api interface can be published to the Agent Portal.")

	if internal {
		rollout, err := s.ocClient.GetReleaseBindingRollout(ctx, ouID, agent.Name, env.Name)
		if err != nil {
			return nil, resolvedCORSConfig{}, fmt.Errorf("failed to read the agent's deployment in %s: %w", env.Name, err)
		}
		add(models.PublicationCheckDeployed, rollout.Deployed,
			"The agent is not deployed in this environment, or it is suspended. Deploy it first.")
	} else {
		add(models.PublicationCheckDeployed, false, "External agents are not deployed by the platform.")
	}

	var existing *models.AgentConfig
	switch cfg, err := s.agentConfigRepo.Get(ctx, ouID, projectName, agent.Name, env.Name); {
	case errors.Is(err, repositories.ErrAgentConfigNotFound):
	case err != nil:
		return nil, resolvedCORSConfig{}, fmt.Errorf("failed to read the agent's settings in %s: %w", env.Name, err)
	default:
		existing = cfg
	}
	apiCfg := resolveAPIConfig(existing, nil, nil, nil, nil, true)
	add(models.PublicationCheckAPIKeySecurity, apiCfg.EnableApiKeySecurity && !apiCfg.EnableOAuthSecurity,
		"API-key security must be on. Turn it on in the agent's deploy settings for this environment.")
	add(models.PublicationCheckCORSEnabled, apiCfg.CORSEnabled,
		"CORS must be enabled. Turn it on in the agent's deploy settings for this environment.")
	return checks, apiCfg, nil
}

// setCORSOrigins replaces the agent's CORS allowed origins in the environment, keeping every
// other setting. It rolls the agent's pods, as any deploy-settings save does.
func (s *agentPublicationService) setCORSOrigins(ctx context.Context, ouID, projectName, agentName, envName string, origins []string) error {
	return s.deploySettings.UpdateAgentDeploySettings(ctx, ouID, projectName, agentName, &spec.UpdateAgentDeploySettingsRequest{
		EnvironmentName: envName,
		CorsConfig:      &spec.CORSConfig{AllowOrigin: origins},
	})
}

// removePortalOrigin takes the portal origin back out of the agent's CORS. It never fails the
// caller: a leftover origin only lets the portal's browser tabs reach an agent they hold no key for.
// It reports whether the origin is gone from the agent's CORS.
func (s *agentPublicationService) removePortalOrigin(ctx context.Context, ouID, projectName, agentName, envName string) bool {
	log := s.logger.With("ouID", ouID, "projectName", projectName, "agentName", agentName, "environment", envName)
	cfg, err := s.agentConfigRepo.Get(ctx, ouID, projectName, agentName, envName)
	if err != nil {
		log.Error("Could not read the agent's CORS to remove the Agent Portal origin; it is left in place", "error", err)
		return false
	}
	origins := slices.DeleteFunc(slices.Clone(cfg.CORSAllowOrigins), func(o string) bool { return o == s.portalOrigin })
	if len(origins) == len(cfg.CORSAllowOrigins) {
		return true
	}
	if len(origins) == 0 {
		// The deploy-settings merge reads an empty list as "no change", so it cannot be emptied.
		log.Warn("The Agent Portal origin is the agent's only CORS origin, so it is left in place")
		return false
	}
	if err := s.setCORSOrigins(ctx, ouID, projectName, agentName, envName, origins); err != nil {
		log.Error("Could not remove the Agent Portal origin from the agent's CORS; it is left in place", "error", err)
		return false
	}
	return true
}

// originAllowed is true when CORS already lets origin in, by name or by wildcard.
func originAllowed(allowed []string, origin string) bool {
	return slices.ContainsFunc(allowed, func(o string) bool {
		return o == "*" || strings.TrimSuffix(o, "/") == origin
	})
}

func parseEnvUUID(env *models.EnvironmentResponse) (uuid.UUID, error) {
	id, err := uuid.Parse(env.UUID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("environment %s has an invalid UUID %q: %w", env.Name, env.UUID, err)
	}
	return id, nil
}

// normalizeListingRequest trims the listing and enforces the API's limits; route validation
// covers path parameters only, so the body is checked here.
func normalizeListingRequest(req models.AgentPortalListingRequest) (models.AgentPortalListingRequest, error) {
	req.DisplayName = strings.TrimSpace(req.DisplayName)
	req.Description = strings.TrimSpace(req.Description)

	if req.DisplayName == "" || utf8.RuneCountInString(req.DisplayName) > listingDisplayNameMaxLen {
		return req, utils.NewValidationErrorf(
			fmt.Sprintf("Display name is required and must be at most %d characters", listingDisplayNameMaxLen),
			"invalid displayName")
	}
	if utf8.RuneCountInString(req.Description) > listingDescriptionMaxLen {
		return req, utils.NewValidationErrorf(
			fmt.Sprintf("Description must be at most %d characters", listingDescriptionMaxLen), "invalid description")
	}
	if len(req.Tags) > listingMaxTags {
		return req, utils.NewValidationErrorf(fmt.Sprintf("At most %d tags are allowed", listingMaxTags), "too many tags")
	}
	tags := make([]string, 0, len(req.Tags))
	for _, tag := range req.Tags {
		tag = strings.TrimSpace(tag)
		if utf8.RuneCountInString(tag) > listingTagMaxLen || !listingTagPattern.MatchString(tag) {
			return req, utils.NewValidationErrorf(
				fmt.Sprintf("Tag %q must be 1 to %d letters, digits, spaces, '_' or '-', starting with a letter or digit",
					tag, listingTagMaxLen), "invalid tag")
		}
		if slices.Contains(tags, tag) {
			return req, utils.NewValidationErrorf(fmt.Sprintf("Tag %q is listed twice", tag), "duplicate tag")
		}
		tags = append(tags, tag)
	}
	req.Tags = tags
	return req, nil
}
