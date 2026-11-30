// File metadata (manifest mirror):
// Purpose: HTTP surface assembly: Options, Handler route wiring, handler state, and event-stream limits.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"context"
	"net/http"
	"time"

	"contractaudit/internal/accounts"
	"contractaudit/internal/apidocs"
	"contractaudit/internal/auditext"
	"contractaudit/internal/capabilitypack"
	"contractaudit/internal/identity"
	"contractaudit/internal/model"
	"contractaudit/internal/store"
	"contractaudit/internal/systemhealth"
)

const sessionCookie = "session"

const (
	maxEventStreams       = 128
	eventFallbackInterval = 2 * time.Second
	eventWriteTimeout     = 10 * time.Second
)

// Options configures the HTTP surface.

// Options configures the HTTP surface.
type Options struct {
	SystemHealth               systemhealth.Reader
	CORSOrigins                []string
	Models                     *model.Client
	OIDC                       *identity.Manager
	Durable                    bool
	SecureCookies              bool
	ContextSwitchEnabled       bool
	ExperienceWorkerCredential string
	DocumentIntakeCredential   string
	// ClauseOriginalCredential authorizes only Core's exact original-file GET.
	ClauseOriginalCredential     string
	ToolClaimAuthorityCredential string
	ModelAuthorityCredential     string
	PaymentReceiptSources        []PaymentReceiptSourceCredential
	AssetReceiptSources          []AssetReceiptSourceCredential
	ContractSourceCredentials    []ContractSourceCredential
	SessionAuthorityResolver     interface {
		AuthenticateSession(context.Context, string) (accounts.User, string, error)
	}
	experienceDeliveryEnabled bool

	// IntakeUploader is the authenticated Document upload entry used by the
	// atomic home-page intake flow. A nil uploader keeps newly created
	// operations pending with a stable, retryable identity.
	IntakeUploader store.CaseIntakeUploader

	// OperatorAuditEnabled is the server-side feature switch. The extension is
	// absent from the default review path and returns 503 until an operator
	// explicitly enables it.
	OperatorAuditEnabled  bool
	CapabilityPacks       *capabilitypack.Registry
	ExternalConnectors    map[string]auditext.ReadConnector
	ExternalConnectorInfo []OperatorConnectorInfo

	// ContractAuditBindingsEnabled gates binding an existing review attempt to
	// a frozen contract revision. Committed bindings remain readable after the
	// switch is turned off.
	ContractAuditBindingsEnabled bool
}

// Handler serves the review API the web client calls.

// Handler serves the review API the web client calls.
func Handler(st *store.Store, opt Options) http.Handler {
	if opt.SystemHealth == nil {
		opt.SystemHealth = systemhealth.New(systemhealth.Config{DatabaseReady: st.Ready})
	}
	h := &handler{contextSwitchEnabled: opt.ContextSwitchEnabled, store: st, sessionAuthority: opt.SessionAuthorityResolver, loginCounter: newLoginCounter(), cors: opt.CORSOrigins, models: opt.Models, oidc: opt.OIDC, durable: opt.Durable, secureCookies: opt.SecureCookies, systemHealth: opt.SystemHealth, experienceDeliveryEnabled: opt.experienceDeliveryEnabled, operatorAuditEnabled: opt.OperatorAuditEnabled, capabilityPacks: opt.CapabilityPacks, externalConnectors: opt.ExternalConnectors, externalConnectorInfo: opt.ExternalConnectorInfo, intakeUploader: opt.IntakeUploader, contractAuditBindingsEnabled: opt.ContractAuditBindingsEnabled, contractSources: opt.ContractSourceCredentials, eventStreams: make(chan struct{}, maxEventStreams), eventWakeups: newEventWakeups()}
	h.modelBudgetGateway = systemhealth.ModelGatewayBaseURLFromEnv()
	mux := http.NewServeMux()
	// Every binary in this repository serves the same probe surface so a manifest
	// can never point at a path no binary answers. Readiness is the shared
	// database connection only; liveness checks no dependency.
	MountHealth(mux, func(ctx context.Context) error { return st.Ready(ctx) })
	mux.HandleFunc("GET /openapi.json", apidocs.Serve)
	mux.HandleFunc("POST /api/session", h.login)
	mux.HandleFunc("GET /api/session", h.session)
	mux.HandleFunc("GET /api/auth/contexts", h.listSessionContexts)
	mux.HandleFunc("POST /api/auth/contexts/switch", h.switchSessionContext)
	mux.HandleFunc("GET /api/support-grants", h.listSupportGrants)
	mux.HandleFunc("POST /api/cases/{caseID}/support-grants", h.requestSupportGrant)
	mux.HandleFunc("POST /api/support-grants/{grantID}/approve", h.changeSupportGrant("approve"))
	mux.HandleFunc("POST /api/support-grants/{grantID}/revoke", h.changeSupportGrant("revoke"))
	mux.HandleFunc("GET /api/support-grants/{grantID}/case", h.readSupportCase)
	mux.HandleFunc("DELETE /api/session", h.logout)
	mux.HandleFunc("GET /api/settings", h.settings)
	mux.HandleFunc("GET /api/admin/settings", h.adminSettings)
	mux.HandleFunc("GET /api/admin/llm-endpoint", h.llmEndpoint)
	mux.HandleFunc("PUT /api/admin/llm-endpoint", h.saveLLMEndpoint)
	mux.HandleFunc("POST /api/admin/llm-endpoint/probe", h.probeLLMEndpoint)
	mux.HandleFunc("PUT /api/admin/llm-endpoint/models", h.saveLLMModels)
	mux.HandleFunc("GET /api/admin/system-health", h.adminSystemHealth)
	mux.HandleFunc("GET /api/admin/tenant-operations", h.tenantOperations)
	mux.HandleFunc("GET /api/admin/tenant-config", h.tenantConfig)
	mux.HandleFunc("GET /api/admin/tenant-cost-policy", h.tenantCostPolicy)
	mux.HandleFunc("PUT /api/admin/tenant-cost-policy", h.setTenantCostPolicy)
	mux.HandleFunc("POST /api/admin/tenant-cost-adjustments", h.createTenantCostAdjustment)
	mux.HandleFunc("PUT /api/admin/platform/model-money-policy", h.setPlatformModelMoneyPolicy)
	mux.HandleFunc("GET /api/admin/platform/model-money-policy", h.platformModelMoneyPolicy)
	mux.HandleFunc("GET /api/admin/platform/tenant-provision-operations", h.platformTenantProvisionOperations)
	mux.HandleFunc("POST /api/admin/platform/tenant-provision-operations", h.startPlatformTenantProvisionOperation)
	mux.HandleFunc("GET /api/admin/platform/tenant-provision-operations/{operationID}", h.readPlatformTenantProvisionOperation)
	mux.HandleFunc("POST /api/admin/platform/tenant-provision-operations/{operationID}/step", h.advancePlatformTenantProvisionOperation)
	mux.HandleFunc("GET /api/admin/jurisdiction/operations", h.jurisdictionOperations)
	mux.HandleFunc("POST /api/admin/tenant-config/preview", h.previewTenantConfig)
	mux.HandleFunc("PUT /api/admin/tenant-config/adoption", h.adoptTenantConfig)
	mux.HandleFunc("PUT /api/admin/tenant-config/live-control", h.setTenantLiveControl)
	mux.HandleFunc("GET /api/admin/rulepacks", h.listRulePacks)
	mux.HandleFunc("POST /api/admin/rulepacks", h.createRulePack)
	mux.HandleFunc("GET /api/admin/rulepacks/{packID}/versions/{version}", h.getRulePackVersion)
	mux.HandleFunc("PUT /api/admin/rulepacks/{packID}/versions/{version}", h.editRulePackVersion)
	mux.HandleFunc("POST /api/admin/rulepacks/{packID}/versions/{version}/validate", h.validateRulePackVersion)
	mux.HandleFunc("POST /api/admin/rulepacks/{packID}/versions/{version}/approve", h.approveRulePackVersion)
	mux.HandleFunc("POST /api/admin/rulepacks/{packID}/versions/{version}/publish", h.publishRulePackVersion)
	mux.HandleFunc("POST /api/admin/rulepacks/{packID}/versions/{version}/disable", h.disableRulePackVersion)
	mux.HandleFunc("POST /api/admin/rulepacks/{packID}/versions/{version}/test", h.testRulePackVersion)
	mux.HandleFunc("POST /api/admin/rulepacks/{packID}/rollback", h.rollbackRulePackVersion)
	mux.HandleFunc("GET /api/admin/rulepacks/{packID}/history", h.rulePackHistory)
	mux.HandleFunc("POST /api/admin/contract-workflow/templates", h.publishWorkflowTemplate)
	mux.HandleFunc("PUT /api/admin/contract-workflow/roles/{roleCode}", h.replaceWorkflowRoleBindings)
	registerRuleShadowRoutes(mux, h)
	registerGovernanceRoutes(mux, h)
	registerLegalKnowledgeRoutes(mux, h)
	registerContractCitationRoutes(mux, h)
	registerEvidenceRoutes(mux, h)
	registerManualFindingRoutes(mux, h)
	registerClauseProposalRoutes(mux, h)
	registerContractDraftRoutes(mux, h)
	registerContractAuditRoutes(mux, h)
	registerContractReferenceRoutes(mux, h)
	registerContractVersionRoutes(mux, h)
	registerContractSigningRoutes(mux, h)
	registerContractFulfillmentRoutes(mux, h)
	registerContractPaymentRoutes(mux, h)
	registerContractAssetRoutes(mux, h)
	registerContractSourceRoutes(mux, h)
	registerContractApprovalReadRoutes(mux, h)
	mux.HandleFunc("GET /api/auth/oidc/login", h.oidcLogin)
	mux.HandleFunc("GET /api/auth/oidc/callback", h.oidcCallback)
	mux.HandleFunc("GET /api/auth/oidc/memberships", h.pendingMemberships)
	mux.HandleFunc("POST /api/auth/oidc/memberships", h.selectPendingMembership)
	mux.HandleFunc("GET /api/templates", h.templates)
	mux.HandleFunc("GET /api/cases/{caseID}/playbooks", h.casePlaybooks)
	mux.HandleFunc("GET /api/capability-packs", h.listCapabilityPacks)
	mux.HandleFunc("GET /api/workbench", h.workbench)
	mux.HandleFunc("GET /api/system-health", h.healthSnapshot)
	mux.HandleFunc("PUT /api/cases/{caseID}/profile", h.updateCaseProfile)
	mux.HandleFunc("POST /api/cases/{caseID}/tasks", h.createWorkbenchTask)
	mux.HandleFunc("PUT /api/cases/{caseID}/tasks/{taskID}", h.updateWorkbenchTask)
	mux.HandleFunc("POST /api/cases/{caseID}/relations", h.createCaseRelation)
	mux.HandleFunc("DELETE /api/cases/{caseID}/relations/{relationID}", h.deleteCaseRelation)
	mux.HandleFunc("POST /api/knowledge", h.createKnowledge)
	mux.HandleFunc("GET /api/knowledge/{knowledgeID}", h.getKnowledge)
	mux.HandleFunc("GET /api/knowledge/{knowledgeID}/versions/{versionID}", h.getKnowledgeVersion)
	mux.HandleFunc("GET /api/intakes", h.getIntakeByKey)
	mux.HandleFunc("POST /api/intakes", h.createIntake)
	mux.HandleFunc("GET /api/intakes/{operationID}", h.getIntake)
	mux.HandleFunc("GET /api/intakes/pending", h.listPendingIntakes)
	mux.HandleFunc("GET /api/intakes/{operationID}/continuation", h.getIntakeContinuation)
	mux.HandleFunc("POST /api/intakes/{operationID}/archive", h.archiveIntake)
	mux.HandleFunc("GET /api/cases", h.listCases)
	mux.HandleFunc("POST /api/cases", h.createCase)
	mux.HandleFunc("GET /api/cases/{caseID}", h.getCase)
	mux.HandleFunc("GET /api/cases/{caseID}/subjects", h.listCaseSubjects)
	mux.HandleFunc("POST /api/cases/{caseID}/subjects", h.createCaseSubject)
	mux.HandleFunc("POST /api/cases/{caseID}/subjects/bind-existing", h.bindExistingSubject)
	mux.HandleFunc("GET /api/cases/{caseID}/subject-sources", h.listConfiguredSubjectSources)
	mux.HandleFunc("GET /api/cases/{caseID}/subject-source-snapshots", h.listSubjectSourceSnapshots)
	mux.HandleFunc("POST /api/cases/{caseID}/subject-source-snapshots", h.createSubjectSourceSnapshot)
	mux.HandleFunc("GET /api/cases/{caseID}/subject-source-snapshots/{snapshotID}", h.getSubjectSourceSnapshot)
	mux.HandleFunc("POST /api/cases/{caseID}/subject-source-snapshots/{snapshotID}/verify", h.verifySubjectSourceSnapshot)
	mux.HandleFunc("GET /api/cases/{caseID}/materials/{materialID}/versions/{version}/parsed-documents", h.listMaterialVersionParses)
	mux.HandleFunc("GET /api/cases/{caseID}/materials/{materialID}/versions/{version}/parsed-documents/{parsedDocumentID}", h.getMaterialVersionParsedChunk)
	mux.HandleFunc("GET /api/cases/{caseID}/subject-changes", h.listSubjectChanges)
	mux.HandleFunc("POST /api/cases/{caseID}/subject-changes", h.proposeSubjectChange)
	mux.HandleFunc("GET /api/cases/{caseID}/subject-changes/{requestID}", h.getSubjectChange)
	mux.HandleFunc("GET /api/cases/{caseID}/subject-changes/{requestID}/impact", h.getSubjectChangeImpact)
	mux.HandleFunc("POST /api/cases/{caseID}/subject-changes/{requestID}/decisions", h.decideSubjectChange)
	mux.HandleFunc("GET /api/subjects", h.listSubjects)
	mux.HandleFunc("POST /api/subjects", h.createUnboundSubject)
	mux.HandleFunc("GET /api/subjects/{subjectID}", h.getSubject)
	mux.HandleFunc("GET /api/subjects/{subjectID}/history", h.getSubjectHistory)
	mux.HandleFunc("GET /api/subjects/{subjectID}/case-links", h.listSubjectCaseLinks)
	mux.HandleFunc("POST /api/cases/{caseID}/members", h.addMember)
	mux.HandleFunc("POST /api/cases/{caseID}/documents", h.upload)
	mux.HandleFunc("POST /api/cases/{caseID}/materials/selection", h.confirmMaterialSelection)
	mux.HandleFunc("GET /api/cases/{caseID}/documents/{docID}/original", h.original)
	mux.HandleFunc("GET /api/cases/{caseID}/documents/{docID}/derived-preview", h.documentDerivedPreview)
	mux.HandleFunc("POST /api/cases/{caseID}/documents/{docID}/parse", h.reparse)
	mux.HandleFunc("POST /api/cases/{caseID}/object-bindings", h.createObjectBinding)
	mux.HandleFunc("POST /api/cases/{caseID}/object-bindings/{mappingID}/changes/preview", h.previewOperatorMappingChange)
	mux.HandleFunc("POST /api/cases/{caseID}/object-bindings/{mappingID}/changes", h.proposeOperatorMappingChange)
	mux.HandleFunc("GET /api/cases/{caseID}/object-binding-changes/{requestID}", h.getOperatorMappingChange)
	mux.HandleFunc("POST /api/cases/{caseID}/object-binding-changes/{requestID}/decision", h.decideOperatorMappingChange)
	mux.HandleFunc("GET /api/cases/{caseID}/service-objects", h.listServiceObjects)
	mux.HandleFunc("POST /api/cases/{caseID}/service-objects", h.createServiceObject)
	mux.HandleFunc("GET /api/cases/{caseID}/service-objects/{objectID}", h.getServiceObject)
	mux.HandleFunc("GET /api/cases/{caseID}/service-objects/{objectID}/versions", h.listServiceObjectVersions)
	mux.HandleFunc("GET /api/cases/{caseID}/service-objects/{objectID}/versions/{version}", h.getServiceObjectVersion)
	mux.HandleFunc("GET /api/cases/{caseID}/service-objects/{objectID}/associations", h.listServiceObjectAssociations)
	mux.HandleFunc("GET /api/cases/{caseID}/service-objects/{objectID}/associations/{associationVersion}", h.getServiceObjectAssociation)
	mux.HandleFunc("GET /api/cases/{caseID}/service-objects/{objectID}/association-candidates", h.getServiceObjectAssociationCandidates)
	mux.HandleFunc("POST /api/cases/{caseID}/service-objects/{objectID}/associations", h.createServiceObjectAssociation)
	mux.HandleFunc("GET /api/cases/{caseID}/review-readiness", h.reviewReadiness)
	mux.HandleFunc("POST /api/cases/{caseID}/external-collection-jobs", h.collectExternalSnapshot)
	mux.HandleFunc("GET /api/cases/{caseID}/external-collection-jobs/{collectionID}", h.getExternalCollectionJob)
	mux.HandleFunc("GET /api/cases/{caseID}/external-snapshots", h.listExternalSnapshots)
	mux.HandleFunc("POST /api/cases/{caseID}/fulfillment-evaluations", h.createFulfillmentEvaluation)
	mux.HandleFunc("GET /api/cases/{caseID}/fulfillment-evaluations/{evaluationID}", h.getFulfillmentEvaluation)
	mux.HandleFunc("GET /api/cases/{caseID}/fulfillment-evaluations/{evaluationID}/impact", h.getImpactPlan)
	mux.HandleFunc("POST /api/cases/{caseID}/generations", h.generate)
	mux.HandleFunc("POST /api/cases/{caseID}/remediations", h.createRemediation)
	mux.HandleFunc("POST /api/cases/{caseID}/remediations/{itemID}/submit", h.submitRemediation)
	mux.HandleFunc("POST /api/cases/{caseID}/remediations/{itemID}/verify", h.verifyRemediation)
	mux.HandleFunc("POST /api/cases/{caseID}/reports", h.createReport)
	mux.HandleFunc("GET /api/cases/{caseID}/reports/{reportID}", h.readReport)
	mux.HandleFunc("GET /api/cases/{caseID}/reports/{reportID}/evidence-bundle", h.downloadEvidenceBundle)
	mux.HandleFunc("POST /api/cases/{caseID}/archive", h.archive)
	mux.HandleFunc("POST /api/cases/{caseID}/reviews", h.startReview)
	mux.HandleFunc("GET /api/cases/{caseID}/reviews/{runID}", h.workspace)
	mux.HandleFunc("GET /api/cases/{caseID}/reviews/{runID}/diagnostics", h.reviewDiagnostics)
	mux.HandleFunc("POST /api/cases/{caseID}/reviews/{runID}/retry", h.retry)
	mux.HandleFunc("POST /api/cases/{caseID}/reviews/{runID}/cancel", h.cancelReview)
	mux.HandleFunc("POST /api/cases/{caseID}/reviews/{runID}/findings/{findingID}/decisions", h.decide)
	mux.HandleFunc("GET /api/cases/{caseID}/reviews/{runID}/events", h.events)
	return cors(opt.CORSOrigins, opt.SecureCookies, h.contextCommands(mux))
}

type handler struct {
	systemHealth       systemhealth.Reader
	modelBudgetGateway string
	store              *store.Store
	sessionAuthority   interface {
		AuthenticateSession(context.Context, string) (accounts.User, string, error)
	}
	cors                         []string
	models                       *model.Client
	oidc                         *identity.Manager
	durable                      bool
	secureCookies                bool
	contextSwitchEnabled         bool
	experienceDeliveryEnabled    bool
	operatorAuditEnabled         bool
	capabilityPacks              *capabilitypack.Registry
	externalConnectors           map[string]auditext.ReadConnector
	externalConnectorInfo        []OperatorConnectorInfo
	intakeUploader               store.CaseIntakeUploader
	contractAuditBindingsEnabled bool
	contractSources              []ContractSourceCredential
	loginCounter                 *loginCounter
	eventStreams                 chan struct{}
	eventWakeups                 *eventWakeups
}
