// File metadata (manifest mirror):
// Purpose: OpenService assembles one independent service with its own database identity. Related `bootstrap` operations include OpenService, serviceSelection, serviceModelConfig, configuredAdvisoryProvider.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-14
// Revision: r3
// Copyright: See LICENSE
// End file metadata.

package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"strings"
	"time"

	"contractaudit/internal/advisory"
	"contractaudit/internal/agentflow"
	"contractaudit/internal/config"
	"contractaudit/internal/documentclient"
	"contractaudit/internal/documentcontract"
	"contractaudit/internal/experienceclient"
	"contractaudit/internal/jev"
	knowledgeApp "contractaudit/internal/knowledge/app"
	"contractaudit/internal/model"
	"contractaudit/internal/operationauthority"
	"contractaudit/internal/store"
	"contractaudit/internal/toolclient"
)

// OpenService assembles one independent service with its own database identity.
func OpenService(ctx context.Context, role string) (*Runtime, error) {
	switch role {
	case "core", "document", "execution", "worker", "model", "tool":
	default:
		return nil, errors.New("unknown service identity")
	}
	if configured := strings.TrimSpace(os.Getenv("SERVICE_ROLE")); configured != "" && configured != role {
		return nil, errors.New("configured service identity does not match executable")
	}
	return openConfigured(ctx, role == "core", role)
}

func serviceSelection(role string) (config.Selection, error) {
	if role == "" {
		return config.FromProcess()
	}
	key := map[string]string{"core": "CORE_DATABASE_URL", "document": "DOCUMENT_DATABASE_URL", "execution": "EXECUTION_DATABASE_URL", "worker": "EXECUTION_DATABASE_URL", "model": "MODEL_DATABASE_URL", "tool": "TOOL_DATABASE_URL"}[role]
	dsn := strings.TrimSpace(os.Getenv(key))
	if dsn == "" {
		return config.Selection{}, errors.New("service database identity is required")
	}
	environ := config.Environ{
		AppEnv: os.Getenv("APP_ENV"), DevDatabaseURL: os.Getenv("DEV_DATABASE_URL"),
		TestDatabaseURL: os.Getenv("TEST_DATABASE_URL"), ProdDatabaseURL: os.Getenv("PROD_DATABASE_URL"),
	}
	switch strings.ToLower(strings.TrimSpace(environ.AppEnv)) {
	case "", config.ModeDevelopment:
		environ.DevDatabaseURL = dsn
	case config.ModeTest:
		environ.TestDatabaseURL = dsn
	case config.ModeProduction:
		environ.ProdDatabaseURL = dsn
	default:
		return config.Selection{}, config.ErrUnknownMode
	}
	return config.Select(environ)
}

// serviceModelConfig assembles the model identity for one service role.
//
// Only the worker and the document service make model calls, so only they are
// required to hold a gateway URL and a private caller credential. The execution
// service never calls a model: in durable mode it accepts a persistent task and
// the worker runs the attempt, so execution only needs the same model
// *identity* to compute and compare a run signature. It therefore keeps the
// FromEnv chat/OCR model and endpoint values (which is what configurationID
// hashes) with the API key cleared, and is never given a caller credential.
//
// This makes LLM_BASE_URL / LLM_MODEL / OCR_MODEL part of the deployment
// contract for every service that computes a run signature: if an operator sets
// them, they must be set identically on the execution service and the worker,
// otherwise the two would derive different run signatures for the same run.
func serviceModelConfig(role string) (model.Config, error) {
	cfg := model.FromEnv()
	if role == "" {
		gateway := strings.TrimRight(strings.TrimSpace(os.Getenv("MODEL_GATEWAY_URL")), "/")
		worker := strings.TrimSpace(os.Getenv("WORKER_MODEL_TOKEN"))
		document := strings.TrimSpace(os.Getenv("DOCUMENT_MODEL_TOKEN"))
		if gateway == "" && worker == "" && document == "" {
			if strings.TrimSpace(os.Getenv("LLM_BASE_URL")) != "" || strings.TrimSpace(os.Getenv("LLM_API_KEY")) != "" {
				return model.Config{}, errors.New("embedded model calls require MODEL_GATEWAY_URL, WORKER_MODEL_TOKEN, DOCUMENT_MODEL_TOKEN and CORE_MODEL_AUTHORITY_TOKEN; start the existing model gateway or use offline mode")
			}
			return cfg, nil
		}
		authority := strings.TrimSpace(os.Getenv("CORE_MODEL_AUTHORITY_TOKEN"))
		if gateway == "" || len(worker) < 32 || len(document) < 32 || worker == document || len(authority) < 32 {
			return model.Config{}, errors.New("embedded model gateway requires MODEL_GATEWAY_URL and distinct WORKER_MODEL_TOKEN, DOCUMENT_MODEL_TOKEN and CORE_MODEL_AUTHORITY_TOKEN credentials of at least 32 characters")
		}
		for _, key := range []string{"WORKER_MODEL_TOKEN", "DOCUMENT_MODEL_TOKEN", "GATEWAY_CORE_TOKEN", "GATEWAY_TOOL_TOKEN", "GATEWAY_DOCUMENT_TOKEN", "GATEWAY_EXECUTION_TOKEN", "GATEWAY_ROLE_TOKEN", "WORKER_DOCUMENT_TOKEN", "WORKER_TOOL_TOKEN", "WORKER_CORE_TOKEN", "CORE_DOCUMENT_TOKEN", "TOOL_CORE_AUTHORITY_TOKEN"} {
			if other := strings.TrimSpace(os.Getenv(key)); other != "" && other == authority {
				return model.Config{}, errors.New("CORE_MODEL_AUTHORITY_TOKEN must be distinct from other service credentials")
			}
		}
		cfg.ProviderURL, cfg.BaseURL, cfg.APIKey, cfg.Gateway = cfg.BaseURL, gateway, worker, true
		return cfg, nil
	}
	if role == "model" {
		return cfg, nil
	}
	cfg.APIKey = ""
	if role != "worker" && role != "document" {
		return cfg, nil
	}
	gateway := strings.TrimRight(strings.TrimSpace(os.Getenv("MODEL_GATEWAY_URL")), "/")
	if gateway == "" {
		return model.Config{}, errors.New("MODEL_GATEWAY_URL is required for the worker and document services")
	}
	credential := strings.TrimSpace(os.Getenv("WORKER_MODEL_TOKEN"))
	if role == "document" {
		credential = strings.TrimSpace(os.Getenv("DOCUMENT_MODEL_TOKEN"))
	}
	if len(credential) < 32 {
		return model.Config{}, errors.New("a private model caller credential is required")
	}
	cfg.ProviderURL, cfg.BaseURL, cfg.APIKey, cfg.Gateway = cfg.BaseURL, gateway, credential, true
	return cfg, nil
}

// configuredAdvisoryProvider installs the suggestion-layer transport for the
// processes that execute review attempts. A missing or invalid advisory
// configuration leaves the provider nil: review acceptance and execution must
// continue on the deterministic path with an explicit unavailable record, not
// fail startup.
func configuredAdvisoryProvider(service string, models *model.Client) advisory.Provider {
	if service != "" && service != "worker" {
		return nil
	}
	configuration, reason := agentflow.ResolveAdvisoryConfiguration()
	if configuration == nil {
		if reason != "" && reason != "disabled" {
			log.Printf("advisory provider disabled: %s", reason)
		}
		return nil
	}
	return advisoryProviderFor(service, configuration, models)
}

func advisoryProviderFor(service string, configuration *agentflow.AdvisoryConfiguration, models *model.Client) advisory.Provider {
	switch configuration.Provider {
	case agentflow.AdvisoryProviderFixture:
		return advisory.FixtureProvider{}
	case agentflow.AdvisoryProviderGateway:
		return configuredGatewayAdvisoryProvider(models)
	case agentflow.AdvisoryProviderDirect:
		return configuredDirectAdvisoryProvider(service)
	default:
		log.Printf("advisory provider %q is not implemented", configuration.Provider)
		return nil
	}
}

func configuredGatewayAdvisoryProvider(models *model.Client) advisory.Provider {
	provider, err := advisory.NewGatewayProvider(models)
	if err != nil {
		log.Printf("advisory gateway provider unavailable: %v", err)
		return nil
	}
	return provider
}

func configuredDirectAdvisoryProvider(service string) advisory.Provider {
	if service != "" {
		log.Printf("advisory direct provider is only available to the single-process development mode")
		return nil
	}
	provider, err := advisory.NewDirectProvider(jev.FromEnv())
	if err != nil {
		log.Printf("advisory direct provider unavailable: %v", err)
		return nil
	}
	return provider
}

func configuredDocumentPreparer() (documentcontract.DocumentPreparer, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(os.Getenv("DOCUMENT_SERVICE_URL")), "/")
	credential := strings.TrimSpace(os.Getenv("WORKER_DOCUMENT_TOKEN"))
	if endpoint == "" || len(credential) < 32 {
		return nil, errors.New("document service endpoint and caller credential are required")
	}
	return documentclient.New(endpoint, credential, 2*time.Minute)
}

// ConfiguredIntakeUploader assembles Core's authenticated Document upload
// entry using a dedicated credential distinct from the worker's read/parse key.
func ConfiguredIntakeUploader() (documentcontract.CaseIntakeUploader, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(os.Getenv("DOCUMENT_SERVICE_URL")), "/")
	credential := strings.TrimSpace(os.Getenv("CORE_DOCUMENT_TOKEN"))
	if endpoint == "" || len(credential) < 32 {
		return nil, errors.New("DOCUMENT_SERVICE_URL and a private CORE_DOCUMENT_TOKEN of at least 32 bytes are required")
	}
	if credential == strings.TrimSpace(os.Getenv("WORKER_DOCUMENT_TOKEN")) {
		return nil, errors.New("CORE_DOCUMENT_TOKEN must differ from WORKER_DOCUMENT_TOKEN")
	}
	return documentclient.NewIntakeUploader(endpoint, credential, 5*time.Minute)
}

func configuredExperienceResultAcceptor() (knowledgeApp.ExperienceResultAcceptor, error) {
	endpoint := strings.TrimSpace(os.Getenv("CORE_SERVICE_URL"))
	credential := strings.TrimSpace(os.Getenv("WORKER_CORE_TOKEN"))
	if endpoint == "" && credential == "" {
		return nil, nil
	}
	if endpoint == "" || len(credential) < 32 {
		return nil, errors.New("core service endpoint and private worker credential must be configured together")
	}
	for _, name := range []string{"WORKER_DOCUMENT_TOKEN", "WORKER_MODEL_TOKEN", "WORKER_TOOL_TOKEN"} {
		if other := strings.TrimSpace(os.Getenv(name)); other != "" && other == credential {
			return nil, errors.New("core result credential must differ from other worker credentials")
		}
	}
	return experienceclient.New(endpoint, credential, 30*time.Second)
}

// configuredToolEvidenceReader assembles the worker's read-only tool caller. It
// is the only place the tool credential is read: the endpoint and the
// service-pair credential come from the deployment, never from a request.
func configuredToolEvidenceReader() (store.ToolEvidenceReader, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(os.Getenv("TOOL_GATEWAY_URL")), "/")
	credential := strings.TrimSpace(os.Getenv("WORKER_TOOL_TOKEN"))
	if endpoint == "" || len(credential) < 32 {
		return nil, errors.New("tool gateway endpoint and worker caller credential are required")
	}
	client, err := toolclient.New(endpoint, credential, 2*time.Minute)
	if err != nil {
		return nil, err
	}
	return toolEvidenceReader{client: client}, nil
}

// toolEvidenceReader passes the worker's job claim to the read-only MCP tool.
// It returns the tool response unchanged and reports tool failures as errors.
type toolEvidenceReader struct{ client *toolclient.Client }

func (r toolEvidenceReader) FrozenEvidence(ctx context.Context, in store.ToolEvidenceRequest) (json.RawMessage, error) {
	return r.client.FrozenEvidence(ctx, toolclient.Request{
		Claim: toolclient.Claim{
			TenantID: in.TenantID, OrgID: in.OrgID, JobID: in.JobID, WorkerID: in.WorkerID,
			Generation: in.Generation, AttemptID: in.AttemptID,
		},
		CaseID: in.CaseID, RunID: in.RunID, AttemptID: in.AttemptID,
		CapabilityID: in.CapabilityID, Deadline: in.Deadline,
	})
}

func configureOperationAuthority(st *store.Store, service string) error {
	key := map[string]string{"worker": "WORKER_CORE_TOKEN", "document": "CORE_DOCUMENT_TOKEN", "model": "CORE_MODEL_AUTHORITY_TOKEN"}[service]
	if key == "" {
		return nil
	}
	origin := strings.TrimSpace(os.Getenv("CORE_AUTHORITY_URL"))
	secret := strings.TrimSpace(os.Getenv(key))
	if origin == "" && secret == "" {
		return nil
	} // explicitly unconfigured isolated fixtures cannot authorize enterprise work
	for _, other := range []string{"GATEWAY_CORE_TOKEN", "GATEWAY_TOOL_TOKEN", "GATEWAY_DOCUMENT_TOKEN", "GATEWAY_EXECUTION_TOKEN", "GATEWAY_ROLE_TOKEN", "WORKER_DOCUMENT_TOKEN", "WORKER_MODEL_TOKEN", "WORKER_TOOL_TOKEN", "WORKER_CORE_TOKEN", "CORE_DOCUMENT_TOKEN", "DOCUMENT_MODEL_TOKEN", "TOOL_CORE_AUTHORITY_TOKEN", "CORE_MODEL_AUTHORITY_TOKEN"} {
		if other != key && secret != "" && secret == strings.TrimSpace(os.Getenv(other)) {
			return errors.New("operation authority credential must be pair-specific")
		}
	}
	insecure := false
	switch os.Getenv("CORE_AUTHORITY_ALLOW_INSECURE_DEV") {
	case "", "false":
	case "true":
		insecure = true
	default:
		return errors.New("CORE_AUTHORITY_ALLOW_INSECURE_DEV must be true or false")
	}
	mode := os.Getenv("APP_ENV")
	if mode == "" {
		mode = "development"
		if insecure {
			return errors.New("explicit APP_ENV required for insecure authority")
		}
	}
	client, err := operationauthority.NewOperationClient(origin, service, secret, os.Getenv("CORE_AUTHORITY_CA_FILE"), mode, insecure)
	if err != nil {
		return err
	}
	st.UseOperationAuthority(client)
	return nil
}

func configuredClauseOriginalReader() (store.ClauseOriginalReader, error) {
	endpoint := strings.TrimSpace(os.Getenv("DOCUMENT_SERVICE_URL"))
	if endpoint == "" {
		return nil, nil
	}
	return documentclient.NewClauseOriginalReader(endpoint, strings.TrimSpace(os.Getenv("CORE_DOCUMENT_TOKEN")), 2*time.Minute)
}
