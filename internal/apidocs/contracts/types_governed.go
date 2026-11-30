// File metadata (manifest mirror):
// Purpose: Defines HTTP wire schemas for governed knowledge, experience, policies, playbooks, legal authority, tenant configuration, model budgets, and reminders.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-26
// Updated: 2026-11-26
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package contracts

import "contractaudit/internal/platform/modelbudget"

type ModelBudgetCapacity = modelbudget.Capacity

// ModelBudgetGatewayStatus keeps the published const-only property schemas.
type ModelBudgetGatewayStatus struct {
	Schema_version any                 `json:"schema_version" openapi:"{\"const\":\"model-budget/v1\"}"`
	Revision       string              `json:"revision" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Mode           string              `json:"mode" openapi:"{\"type\":\"string\"}"`
	Window_seconds any                 `json:"window_seconds" openapi:"{\"const\":60}"`
	Tenant         ModelBudgetCapacity `json:"tenant" openapi:"{\"$ref\":\"#/components/schemas/ModelBudgetCapacity\"}"`
	Global         ModelBudgetCapacity `json:"global" openapi:"{\"$ref\":\"#/components/schemas/ModelBudgetCapacity\"}"`
}

type TenantModelUsage struct {
	Active_calls        int64  `json:"active_calls" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Window_calls        int64  `json:"window_calls" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Charged_tokens      int64  `json:"charged_tokens" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Reserved_tokens     int64  `json:"reserved_tokens" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Unknown_usage_calls int64  `json:"unknown_usage_calls" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Observed_at         string `json:"observed_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Window_start        string `json:"window_start" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Window_seconds      any    `json:"window_seconds" openapi:"{\"const\":60}"`
}

type TenantRuntimeControl struct {
	Status     string `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"active\",\"suspended\",\"closed\"]}"`
	Live_epoch string `json:"live_epoch" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]*)$\",\"description\":\"0 仅用于非生产 local demo；受管租户从 1 开始。\"}"`
}

type TenantExecutionQueue struct {
	Policy_hash            string `json:"policy_hash" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Policy_version         string `json:"policy_version" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":80}"`
	Tenant_weight          int64  `json:"tenant_weight" openapi:"{\"type\":\"integer\",\"minimum\":1,\"maximum\":100}"`
	Tenant_in_flight_limit int64  `json:"tenant_in_flight_limit" openapi:"{\"type\":\"integer\",\"minimum\":1,\"maximum\":1024}"`
	Tenant_pending_limit   int64  `json:"tenant_pending_limit" openapi:"{\"type\":\"integer\",\"minimum\":1,\"maximum\":100000}"`
	Tenant_live            bool   `json:"tenant_live" openapi:"{\"type\":\"boolean\",\"description\":\"仅当 tenant_control.status 为 active 时为 true；与目录可用状态独立。\"}"`
}

type TenantCostWindow struct {
	Period_key         string `json:"period_key" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9]{4}-[0-9]{2}(-[0-9]{2})?$\"}"`
	Limit_minor        any    `json:"limit_minor" openapi:"{\"type\":[\"string\",\"null\"],\"pattern\":\"^(0|[1-9][0-9]*)$\"}"`
	Reserved_minor     any    `json:"reserved_minor" openapi:"{\"type\":[\"string\",\"null\"],\"pattern\":\"^(0|[1-9][0-9]*)$\"}"`
	Settled_minor      any    `json:"settled_minor" openapi:"{\"type\":[\"string\",\"null\"],\"pattern\":\"^(0|[1-9][0-9]*)$\"}"`
	Unknown_hold_minor any    `json:"unknown_hold_minor" openapi:"{\"type\":[\"string\",\"null\"],\"pattern\":\"^(0|[1-9][0-9]*)$\"}"`
	Known              bool   `json:"known" openapi:"{\"type\":\"boolean\",\"description\":\"金额分项未知时对应minor字段为null；不得以0替代未知。\"}"`
}

type TenantCost struct {
	Currency         any              `json:"currency" openapi:"{\"const\":\"USD\"}"`
	Minor_unit_scale any              `json:"minor_unit_scale" openapi:"{\"const\":6}"`
	Timezone         any              `json:"timezone" openapi:"{\"const\":\"UTC\"}"`
	Day              TenantCostWindow `json:"day" openapi:"{\"$ref\":\"#/components/schemas/TenantCostWindow\"}"`
	Month            TenantCostWindow `json:"month" openapi:"{\"$ref\":\"#/components/schemas/TenantCostWindow\"}"`
}

type TenantConfigRef struct {
	Id      string `json:"id" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":160}"`
	Version string `json:"version" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":160}"`
	Digest  string `json:"digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
}

type TenantConfigCatalogEntry struct {
	Id      string `json:"id" openapi:"{\"type\":\"string\"}"`
	Version string `json:"version" openapi:"{\"type\":\"string\"}"`
	Digest  string `json:"digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Title   string `json:"title" openapi:"{\"type\":\"string\"}"`
	Kind    string `json:"kind" openapi:"{\"type\":\"string\",\"enum\":[\"public_template\",\"private_policy\"]}"`
}

type TenantModelCatalogEntry struct {
	Id             string `json:"id" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Revision       string `json:"revision" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]*)$\"}"`
	Provider_label string `json:"provider_label" openapi:"{\"type\":\"string\"}"`
	Chat_model     string `json:"chat_model" openapi:"{\"type\":\"string\"}"`
	Ocr_model      string `json:"ocr_model" openapi:"{\"type\":\"string\"}"`
}

type TenantCredentialRef struct {
	Id    any    `json:"id" openapi:"{\"const\":\"platform/llm-endpoint/active\"}"`
	Label string `json:"label" openapi:"{\"type\":\"string\"}"`
}

type TenantConfigSelection struct {
	Public_template_ref TenantConfigRef   `json:"public_template_ref" openapi:"{\"$ref\":\"#/components/schemas/TenantConfigRef\"}"`
	Private_policy_refs []TenantConfigRef `json:"private_policy_refs" openapi:"{\"type\":\"array\",\"maxItems\":100}" openapi_items:"{\"$ref\":\"#/components/schemas/TenantConfigRef\"}"`
	Model_catalog_ref   string            `json:"model_catalog_ref" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Credential_ref      any               `json:"credential_ref" openapi:"{\"type\":[\"string\",\"null\"],\"enum\":[\"platform/llm-endpoint/active\",null]}"`
	Egress_mode         any               `json:"egress_mode" openapi:"{\"const\":\"approved_only\"}"`
}

type AdoptedTenantConfig struct {
	Config_version      string                     `json:"config_version" openapi:"{\"type\":\"string\",\"pattern\":\"^[1-9][0-9]*$\"}"`
	Version_id          string                     `json:"version_id" openapi:"{\"type\":\"string\",\"pattern\":\"^tcv_[a-zA-Z0-9_-]{8,120}$\"}"`
	Digest              string                     `json:"digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Public_template     TenantConfigCatalogEntry   `json:"public_template" openapi:"{\"$ref\":\"#/components/schemas/TenantConfigCatalogEntry\"}"`
	Private_policy_refs []TenantConfigCatalogEntry `json:"private_policy_refs" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/TenantConfigCatalogEntry\"}"`
	Model_catalog_ref   string                     `json:"model_catalog_ref" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Credential_ref      any                        `json:"credential_ref" openapi:"{\"type\":[\"string\",\"null\"],\"enum\":[\"platform/llm-endpoint/active\",null]}"`
	Egress_mode         any                        `json:"egress_mode" openapi:"{\"const\":\"approved_only\"}"`
	Adopted_at          string                     `json:"adopted_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Adopted_by          string                     `json:"adopted_by" openapi:"{\"type\":\"string\"}"`
}

type TenantConfigView struct {
	Schema_version          any                          `json:"schema_version" openapi:"{\"const\":\"tenant-config/v1\"}"`
	Tenant_id               string                       `json:"tenant_id" openapi:"{\"type\":\"string\"}"`
	Revision                string                       `json:"revision" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]*)$\"}"`
	Current                 any                          `json:"current" openapi:"{\"oneOf\":[{\"$ref\":\"#/components/schemas/AdoptedTenantConfig\"},{\"type\":\"null\"}]}"`
	Public_template_catalog []TenantConfigCatalogEntry   `json:"public_template_catalog" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/TenantConfigCatalogEntry\"}"`
	Private_policy_catalog  []TenantConfigCatalogEntry   `json:"private_policy_catalog" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/TenantConfigCatalogEntry\"}"`
	Model_catalog           []TenantModelCatalogEntry    `json:"model_catalog" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/TenantModelCatalogEntry\"}"`
	Credential_refs         []TenantCredentialRef        `json:"credential_refs" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/TenantCredentialRef\"}"`
	Live_control            TenantConfigViewLive_control `json:"live_control" openapi:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"enabled\",\"revision\",\"updated_at\"]}"`
}

type TenantConfigPreviewRequest struct {
	Expected_revision string                `json:"expected_revision" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]*)$\"}"`
	Selection         TenantConfigSelection `json:"selection" openapi:"{\"$ref\":\"#/components/schemas/TenantConfigSelection\"}"`
}

type TenantConfigDiff struct {
	Path   string `json:"path" openapi:"{\"type\":\"string\"}"`
	Change string `json:"change" openapi:"{\"type\":\"string\",\"enum\":[\"added\",\"removed\",\"changed\"]}"`
	Before any    `json:"before" openapi:"{\"type\":[\"string\",\"null\"]}"`
	After  any    `json:"after" openapi:"{\"type\":[\"string\",\"null\"]}"`
}

type TenantConfigValidationError struct {
	Path string `json:"path" openapi:"{\"type\":\"string\"}"`
	Code string `json:"code" openapi:"{\"type\":\"string\"}"`
}

type TenantConfigPreview struct {
	Valid  bool                          `json:"valid" openapi:"{\"type\":\"boolean\"}"`
	Diff   []TenantConfigDiff            `json:"diff" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/TenantConfigDiff\"}"`
	Errors []TenantConfigValidationError `json:"errors" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/TenantConfigValidationError\"}"`
}

type TenantConfigAdoptionRequest TenantConfigPreviewRequest

type TenantConfigAdoptionResult struct {
	Revision       string              `json:"revision" openapi:"{\"type\":\"string\",\"pattern\":\"^[1-9][0-9]*$\"}"`
	Adopted_config AdoptedTenantConfig `json:"adopted_config" openapi:"{\"$ref\":\"#/components/schemas/AdoptedTenantConfig\"}"`
}

type TenantLiveControlRequest struct {
	Expected_revision string `json:"expected_revision" openapi:"{\"type\":\"string\",\"pattern\":\"^[1-9][0-9]*$\"}"`
	Enabled           bool   `json:"enabled" openapi:"{\"type\":\"boolean\"}"`
}

type TenantLiveControlResult struct {
	Revision string `json:"revision" openapi:"{\"type\":\"string\",\"pattern\":\"^[1-9][0-9]*$\"}"`
	Enabled  bool   `json:"enabled" openapi:"{\"type\":\"boolean\"}"`
}

type TenantOperations struct {
	Schema_version         any                     `json:"schema_version" openapi:"{\"const\":\"tenant-operations/v3\"}"`
	Tenant_id              string                  `json:"tenant_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Directory              DirectoryStatusSnapshot `json:"directory" openapi:"{\"$ref\":\"#/components/schemas/DirectoryStatusSnapshot\"}"`
	Login_rate_limit_scope any                     `json:"login_rate_limit_scope" openapi:"{\"const\":\"process\"}"`
	Budget_state           string                  `json:"budget_state" openapi:"{\"type\":\"string\",\"enum\":[\"ready\",\"unconfigured\",\"unavailable\"]}"`
	Budget                 any                     `json:"budget" openapi:"{\"oneOf\":[{\"$ref\":\"#/components/schemas/ModelBudgetGatewayStatus\"},{\"type\":\"null\"}]}"`
	Usage                  TenantModelUsage        `json:"usage" openapi:"{\"$ref\":\"#/components/schemas/TenantModelUsage\"}"`
	Tenant_control         TenantRuntimeControl    `json:"tenant_control" openapi:"{\"$ref\":\"#/components/schemas/TenantRuntimeControl\"}"`
	Execution_queue        TenantExecutionQueue    `json:"execution_queue" openapi:"{\"$ref\":\"#/components/schemas/TenantExecutionQueue\"}"`
	Cost                   TenantCost              `json:"cost" openapi:"{\"$ref\":\"#/components/schemas/TenantCost\"}"`
}

type ExperienceEvidenceRef struct {
	Document_id        string `json:"document_id" openapi:"{\"type\":\"string\"}"`
	Parsed_document_id string `json:"parsed_document_id" openapi:"{\"type\":\"string\"}"`
	Normalized_digest  string `json:"normalized_digest,omitempty" openapi:"{\"type\":\"string\"}"`
	Quote              string `json:"quote" openapi:"{\"type\":\"string\"}"`
	Start              int64  `json:"start" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	End                int64  `json:"end" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
}

type ExperienceEvidenceView struct {
	Document_id        string `json:"document_id" openapi:"{\"type\":\"string\"}"`
	Parsed_document_id string `json:"parsed_document_id" openapi:"{\"type\":\"string\"}"`
	Quote              string `json:"quote" openapi:"{\"type\":\"string\"}"`
	Start              int64  `json:"start" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	End                int64  `json:"end" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
}

type ExperienceFeedbackRequest struct {
	Case_id         string                  `json:"case_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Run_id          string                  `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Attempt_id      string                  `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Finding_id      string                  `json:"finding_id" openapi:"{\"type\":\"string\"}"`
	Decision_id     string                  `json:"decision_id" openapi:"{\"type\":\"string\"}"`
	Reason          string                  `json:"reason" openapi:"{\"type\":\"string\"}"`
	Evidence_refs   []ExperienceEvidenceRef `json:"evidence_refs" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ExperienceEvidenceRef\"}"`
	Idempotency_key string                  `json:"idempotency_key,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":80}"`
}

type ExperienceFeedback struct {
	Feedback_id          string                   `json:"feedback_id" openapi:"{\"type\":\"string\"}"`
	Tenant_id            string                   `json:"tenant_id" openapi:"{\"type\":\"string\"}"`
	Org_id               string                   `json:"org_id" openapi:"{\"type\":\"string\"}"`
	Case_id              string                   `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Run_id               string                   `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Attempt_id           string                   `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Finding_id           string                   `json:"finding_id" openapi:"{\"type\":\"string\"}"`
	Decision_id          string                   `json:"decision_id" openapi:"{\"type\":\"string\"}"`
	Decision_action      string                   `json:"decision_action" openapi:"{\"type\":\"string\"}"`
	Decision_disposition string                   `json:"decision_disposition" openapi:"{\"type\":\"string\"}"`
	Reason               string                   `json:"reason" openapi:"{\"type\":\"string\"}"`
	Evidence_refs        []ExperienceEvidenceView `json:"evidence_refs" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ExperienceEvidenceView\"}"`
	Applicant_id         string                   `json:"applicant_id" openapi:"{\"type\":\"string\"}"`
	Created_at           string                   `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ExperienceDistillationRequest struct {
	Case_id         string `json:"case_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Feedback_id     string `json:"feedback_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Candidate_id    string `json:"candidate_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Base_version_id string `json:"base_version_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Idempotency_key string `json:"idempotency_key,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":80}"`
}

type ExperienceDistillationReceipt struct {
	Job_id string `json:"job_id" openapi:"{\"type\":\"string\"}"`
}

type ExperienceDistillationStatus struct {
	Job_id       string `json:"job_id" openapi:"{\"type\":\"string\"}"`
	Feedback_id  string `json:"feedback_id" openapi:"{\"type\":\"string\"}"`
	State        string `json:"state" openapi:"{\"type\":\"string\"}"`
	Failure_code string `json:"failure_code,omitempty" openapi:"{\"type\":\"string\"}"`
	Candidate_id string `json:"candidate_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Version_id   string `json:"version_id,omitempty" openapi:"{\"type\":\"string\"}"`
}

type GovernedKnowledgeRef struct {
	Knowledge_id   string `json:"knowledge_id" openapi:"{\"type\":\"string\"}"`
	Version_id     string `json:"version_id" openapi:"{\"type\":\"string\"}"`
	Content_sha256 string `json:"content_sha256" openapi:"{\"type\":\"string\"}"`
}

type ExperienceUsageRequest struct {
	Case_id         string               `json:"case_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Run_id          string               `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Attempt_id      string               `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Finding_id      string               `json:"finding_id" openapi:"{\"type\":\"string\"}"`
	Ref             GovernedKnowledgeRef `json:"ref" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeRef\"}"`
	Expected_action string               `json:"expected_action" openapi:"{\"type\":\"string\",\"enum\":[\"\",\"confirm_risk\",\"false_positive\"]}"`
}

type ExperienceUsage struct {
	Case_id         string               `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Run_id          string               `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Attempt_id      string               `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Finding_id      string               `json:"finding_id" openapi:"{\"type\":\"string\"}"`
	Ref             GovernedKnowledgeRef `json:"ref" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeRef\"}"`
	Snapshot_sha256 string               `json:"snapshot_sha256" openapi:"{\"type\":\"string\"}"`
	Input_sha256    string               `json:"input_sha256" openapi:"{\"type\":\"string\"}"`
	Expected_action string               `json:"expected_action" openapi:"{\"type\":\"string\",\"enum\":[\"\",\"confirm_risk\",\"false_positive\"]}"`
	Recorded_by     string               `json:"recorded_by" openapi:"{\"type\":\"string\"}"`
	Usage_sha256    string               `json:"usage_sha256" openapi:"{\"type\":\"string\"}"`
	Recorded_at     string               `json:"recorded_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ExperienceUsageOption struct {
	Ref                    GovernedKnowledgeRef `json:"ref" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeRef\"}"`
	Title                  string               `json:"title" openapi:"{\"type\":\"string\"}"`
	Body                   string               `json:"body" openapi:"{\"type\":\"string\"}"`
	Summary                string               `json:"summary" openapi:"{\"type\":\"string\"}"`
	Check_action           string               `json:"check_action" openapi:"{\"type\":\"string\"}"`
	Minimum_evidence       string               `json:"minimum_evidence" openapi:"{\"type\":\"string\"}"`
	Reviewed_applicability []string             `json:"reviewed_applicability" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
	Reviewed_exclusions    []string             `json:"reviewed_exclusions" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
	Counterexamples        []string             `json:"counterexamples" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
	Usage                  any                  `json:"usage" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/ExperienceUsage\"},{\"type\":\"null\"}]}"`
}

type ExperienceUsageOptions struct {
	Items      []ExperienceUsageOption `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ExperienceUsageOption\"}"`
	Can_record bool                    `json:"can_record" openapi:"{\"type\":\"boolean\"}"`
}

type ExperienceMetricsSample struct {
	Case_id              string `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Run_id               string `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Attempt_id           string `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Finding_id           string `json:"finding_id" openapi:"{\"type\":\"string\"}"`
	Input_sha256         string `json:"input_sha256" openapi:"{\"type\":\"string\"}"`
	Snapshot_sha256      string `json:"snapshot_sha256" openapi:"{\"type\":\"string\"}"`
	Usage_sha256         string `json:"usage_sha256" openapi:"{\"type\":\"string\"}"`
	Expected_action      string `json:"expected_action" openapi:"{\"type\":\"string\",\"enum\":[\"\",\"confirm_risk\",\"false_positive\"]}"`
	Decision_id          string `json:"decision_id" openapi:"{\"type\":\"string\"}"`
	Decision_action      string `json:"decision_action" openapi:"{\"type\":\"string\"}"`
	Decision_disposition string `json:"decision_disposition" openapi:"{\"type\":\"string\"}"`
	Outcome              string `json:"outcome" openapi:"{\"type\":\"string\",\"enum\":[\"pending\",\"adopted\",\"overturned\",\"other\"]}"`
	Used_at              string `json:"used_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ExperienceMetrics struct {
	Ref                GovernedKnowledgeRef      `json:"ref" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeRef\"}"`
	Has_been_published bool                      `json:"has_been_published" openapi:"{\"type\":\"boolean\"}"`
	Usage_count        int64                     `json:"usage_count" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Pending_count      int64                     `json:"pending_count" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Adopted_count      int64                     `json:"adopted_count" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Overturned_count   int64                     `json:"overturned_count" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Other_count        int64                     `json:"other_count" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Samples            []ExperienceMetricsSample `json:"samples" openapi:"{\"type\":\"array\",\"maxItems\":20}" openapi_items:"{\"$ref\":\"#/components/schemas/ExperienceMetricsSample\"}"`
}

type PolicyThresholdCandidate struct {
	Comparator string `json:"comparator" openapi:"{\"type\":\"string\"}"`
	Value      string `json:"value" openapi:"{\"type\":\"string\"}"`
	Unit       string `json:"unit" openapi:"{\"type\":\"string\"}"`
	Basis      string `json:"basis,omitempty" openapi:"{\"type\":\"string\"}"`
	Start      int64  `json:"start" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	End        int64  `json:"end" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Quote      string `json:"quote" openapi:"{\"type\":\"string\"}"`
}

type PolicyRuleThreshold struct {
	Value string `json:"value" openapi:"{\"type\":\"string\"}"`
	Unit  string `json:"unit" openapi:"{\"type\":\"string\"}"`
	Basis string `json:"basis,omitempty" openapi:"{\"type\":\"string\"}"`
}

type PolicyRuleComparison struct {
	Rule_id        string                   `json:"rule_id" openapi:"{\"type\":\"string\"}"`
	Comparator     string                   `json:"comparator" openapi:"{\"type\":\"string\"}"`
	Candidate      PolicyThresholdCandidate `json:"candidate,omitempty" openapi:"{\"$ref\":\"#/components/schemas/PolicyThresholdCandidate\"}"`
	Rule_threshold PolicyRuleThreshold      `json:"rule_threshold" openapi:"{\"$ref\":\"#/components/schemas/PolicyRuleThreshold\"}"`
	Status         string                   `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"match\",\"different\",\"ambiguous\",\"unexpressible\"]}"`
	Reason         string                   `json:"reason,omitempty" openapi:"{\"type\":\"string\"}"`
}

type PolicyTextIssue struct {
	Start  int64  `json:"start" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	End    int64  `json:"end" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Quote  string `json:"quote" openapi:"{\"type\":\"string\"}"`
	Reason string `json:"reason" openapi:"{\"type\":\"string\"}"`
}

type GovernedPolicyPreview struct {
	Ref           GovernedKnowledgeRef   `json:"ref" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeRef\"}"`
	Extractor_ref string                 `json:"extractor_ref" openapi:"{\"type\":\"string\"}"`
	Comparisons   []PolicyRuleComparison `json:"comparisons" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/PolicyRuleComparison\"}"`
	Issues        []PolicyTextIssue      `json:"issues" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/PolicyTextIssue\"}"`
	Semantic_only []PolicyTextIssue      `json:"semantic_only" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/PolicyTextIssue\"}"`
	Approvable    bool                   `json:"approvable" openapi:"{\"type\":\"boolean\"}"`
}

type GovernedRulePackRef struct {
	Pack_id          string `json:"pack_id" openapi:"{\"type\":\"string\"}"`
	Version          string `json:"version" openapi:"{\"type\":\"string\"}"`
	Content_sha256   string `json:"content_sha256" openapi:"{\"type\":\"string\"}"`
	Snapshot_sha256  string `json:"snapshot_sha256" openapi:"{\"type\":\"string\"}"`
	Compiler_ref     string `json:"compiler_ref" openapi:"{\"type\":\"string\"}"`
	Pointer_revision int64  `json:"pointer_revision" openapi:"{\"type\":\"integer\"}"`
}

type GovernedKnowledgeSelection struct {
	Ref                      GovernedKnowledgeRef         `json:"ref" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeRef\"}"`
	Kind                     string                       `json:"kind" openapi:"{\"type\":\"string\"}"`
	Source_type              string                       `json:"source_type" openapi:"{\"type\":\"string\"}"`
	Scope                    GovernedKnowledgeScope       `json:"scope" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeScope\"}"`
	Required                 bool                         `json:"required" openapi:"{\"type\":\"boolean\"}"`
	Summary                  string                       `json:"summary" openapi:"{\"type\":\"string\"}"`
	Valid_from               string                       `json:"valid_from" openapi:"{\"type\":\"string\"}"`
	Valid_until              string                       `json:"valid_until" openapi:"{\"type\":\"string\"}"`
	Exception_basis          string                       `json:"exception_basis,omitempty" openapi:"{\"type\":\"string\"}"`
	Policy_refs              []GovernedKnowledgeRef       `json:"policy_refs,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeRef\"}"`
	Applicability            []GovernedKnowledgeCondition `json:"applicability" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeCondition\"}"`
	Exclusions               []GovernedKnowledgeCondition `json:"exclusions" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeCondition\"}"`
	Reviewed_applicability   []string                     `json:"reviewed_applicability,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Reviewed_exclusions      []string                     `json:"reviewed_exclusions,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Check_action             string                       `json:"check_action,omitempty" openapi:"{\"type\":\"string\"}"`
	Minimum_evidence         string                       `json:"minimum_evidence,omitempty" openapi:"{\"type\":\"string\"}"`
	Counterexamples          []string                     `json:"counterexamples,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Semantic_only            []PolicyTextIssue            `json:"semantic_only,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/PolicyTextIssue\"}"`
	Requires_fact_evaluation bool                         `json:"requires_fact_evaluation,omitempty" openapi:"{\"type\":\"boolean\"}"`
	Pointer_revision         int64                        `json:"pointer_revision" openapi:"{\"type\":\"integer\"}"`
	Binding                  GovernedKnowledgeBinding     `json:"binding" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeBinding\"}"`
	Selection_reason         string                       `json:"selection_reason" openapi:"{\"type\":\"string\"}"`
}

type ReviewKnowledgeSnapshot struct {
	Encoding                    string                                `json:"encoding" openapi:"{\"type\":\"string\"}"`
	Business_at                 string                                `json:"business_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Scope                       GovernedKnowledgeScope                `json:"scope" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeScope\"}"`
	Authorization_revision      string                                `json:"authorization_revision" openapi:"{\"type\":\"string\"}"`
	Rule_pack                   GovernedRulePackRef                   `json:"rule_pack" openapi:"{\"$ref\":\"#/components/schemas/GovernedRulePackRef\"}"`
	Required_policies           []GovernedKnowledgeSelection          `json:"required_policies" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeSelection\"}"`
	Optional_candidates         []GovernedKnowledgeSelection          `json:"optional_candidates" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeSelection\"}"`
	Excluded                    []ReviewKnowledgeSnapshotExcludedItem `json:"excluded" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"ref\",\"reason\"]}"`
	Optional_truncated          bool                                  `json:"optional_truncated" openapi:"{\"type\":\"boolean\"}"`
	Snapshot_sha256             string                                `json:"snapshot_sha256" openapi:"{\"type\":\"string\"}"`
	Evidence_cutoff_at          string                                `json:"evidence_cutoff_at,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Evidence_cutoff_mode        string                                `json:"evidence_cutoff_mode,omitempty" openapi:"{\"type\":\"string\",\"enum\":[\"explicit\",\"acceptance_time\"]}"`
	Explicit_evidence_cutoff_at string                                `json:"explicit_evidence_cutoff_at,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Legal_authorities           []FrozenLegalAuthority                `json:"legal_authorities,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/FrozenLegalAuthority\"}"`
	Legal_reuse_fingerprint     string                                `json:"legal_reuse_fingerprint,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
}

type FrozenLegalAuthority struct {
	Citation_id              string `json:"citation_id" openapi:"{\"type\":\"string\",\"pattern\":\"^[a-f0-9]{64}$\"}"`
	Rule_id                  string `json:"rule_id" openapi:"{\"type\":\"string\"}"`
	Authority_source_id      string `json:"authority_source_id" openapi:"{\"type\":\"string\"}"`
	Authority_source_version string `json:"authority_source_version" openapi:"{\"type\":\"string\"}"`
	Rulepack_id              string `json:"rulepack_id" openapi:"{\"type\":\"string\"}"`
	Rulepack_version         string `json:"rulepack_version" openapi:"{\"type\":\"string\"}"`
	Rulepack_content_sha256  string `json:"rulepack_content_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Exact_reference          any    `json:"exact_reference,omitempty" openapi:"{\"type\":\"object\"}"`
	Article                  any    `json:"article,omitempty" openapi:"{\"type\":\"object\"}"`
	Outcome                  string `json:"outcome" openapi:"{\"type\":\"string\",\"enum\":[\"applicable\",\"not_applicable\",\"unknown\"]}"`
	Outcome_reason           string `json:"outcome_reason,omitempty" openapi:"{\"type\":\"string\"}"`
	Conditions               []any  `json:"conditions" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\"}"`
	Selected_fact_versions   []any  `json:"selected_fact_versions" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\"}"`
	Missing_dependencies     []any  `json:"missing_dependencies" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\"}"`
	Legacy_rule_gap          bool   `json:"legacy_rule_gap,omitempty" openapi:"{\"type\":\"boolean\"}"`
	Legal_review_status      string `json:"legal_review_status" openapi:"{\"type\":\"string\",\"enum\":[\"NOT_RUN\"]}"`
	Reviewer                 any    `json:"reviewer" openapi:"{\"type\":[\"string\",\"null\"]}"`
}

type FrozenLegalReviewProjection struct {
	Run_id                      string                 `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Attempt_id                  string                 `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Evidence_cutoff_at          string                 `json:"evidence_cutoff_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Evidence_cutoff_mode        string                 `json:"evidence_cutoff_mode" openapi:"{\"type\":\"string\",\"enum\":[\"explicit\",\"acceptance_time\"]}"`
	Explicit_evidence_cutoff_at string                 `json:"explicit_evidence_cutoff_at,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Authorities                 []FrozenLegalAuthority `json:"authorities" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/FrozenLegalAuthority\"}"`
}

type ExperienceCandidateContent struct {
	Schema_version   string                 `json:"schema_version" openapi:"{\"type\":\"string\"}"`
	Applicability    []string               `json:"applicability" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
	Exclusions       []string               `json:"exclusions" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
	Check_action     string                 `json:"check_action" openapi:"{\"type\":\"string\"}"`
	Minimum_evidence []string               `json:"minimum_evidence" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
	Counterexamples  []string               `json:"counterexamples" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
	Valid_from       string                 `json:"valid_from" openapi:"{\"type\":\"string\"}"`
	Valid_until      string                 `json:"valid_until" openapi:"{\"type\":\"string\"}"`
	Policy_refs      []GovernedKnowledgeRef `json:"policy_refs" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeRef\"}"`
	Review_diff      string                 `json:"review_diff" openapi:"{\"type\":\"string\"}"`
}

type ExperienceCandidate struct {
	Tenant_id       string                     `json:"tenant_id" openapi:"{\"type\":\"string\"}"`
	Org_id          string                     `json:"org_id" openapi:"{\"type\":\"string\"}"`
	Case_id         string                     `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Feedback_id     string                     `json:"feedback_id" openapi:"{\"type\":\"string\"}"`
	Candidate_id    string                     `json:"candidate_id" openapi:"{\"type\":\"string\"}"`
	Version_id      string                     `json:"version_id" openapi:"{\"type\":\"string\"}"`
	Base_version_id string                     `json:"base_version_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Content_sha256  string                     `json:"content_sha256" openapi:"{\"type\":\"string\"}"`
	Job_id          string                     `json:"job_id" openapi:"{\"type\":\"string\"}"`
	Generation      int64                      `json:"generation" openapi:"{\"type\":\"integer\"}"`
	Input_sha256    string                     `json:"input_sha256" openapi:"{\"type\":\"string\"}"`
	Result_sha256   string                     `json:"result_sha256" openapi:"{\"type\":\"string\"}"`
	Model_ref       string                     `json:"model_ref" openapi:"{\"type\":\"string\"}"`
	Template_ref    string                     `json:"template_ref" openapi:"{\"type\":\"string\"}"`
	Content         ExperienceCandidateContent `json:"content" openapi:"{\"$ref\":\"#/components/schemas/ExperienceCandidateContent\"}"`
	Created_at      string                     `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type GovernedKnowledgeScope struct {
	Org_id        string `json:"org_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Case_id       string `json:"case_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Business_line string `json:"business_line" openapi:"{\"type\":\"string\"}"`
	Scenario      string `json:"scenario" openapi:"{\"type\":\"string\"}"`
	Contract_type string `json:"contract_type" openapi:"{\"type\":\"string\"}"`
}

type GovernedKnowledgeCondition struct {
	Field  string `json:"field" openapi:"{\"type\":\"string\"}"`
	Equals string `json:"equals" openapi:"{\"type\":\"string\"}"`
}

type GovernedKnowledgeSourceSpan struct {
	Rule_id string `json:"rule_id" openapi:"{\"type\":\"string\"}"`
	Start   int64  `json:"start" openapi:"{\"type\":\"integer\"}"`
	End     int64  `json:"end" openapi:"{\"type\":\"integer\"}"`
	Quote   string `json:"quote" openapi:"{\"type\":\"string\"}"`
}

type GovernedKnowledgeBinding struct {
	Pack_id                 string                        `json:"pack_id" openapi:"{\"type\":\"string\"}"`
	Pack_version            string                        `json:"pack_version" openapi:"{\"type\":\"string\"}"`
	Pack_content_hash       string                        `json:"pack_content_hash" openapi:"{\"type\":\"string\"}"`
	Pack_snapshot_digest    string                        `json:"pack_snapshot_digest" openapi:"{\"type\":\"string\"}"`
	Compiler_ref            string                        `json:"compiler_ref" openapi:"{\"type\":\"string\"}"`
	Extraction_compiler_ref string                        `json:"extraction_compiler_ref,omitempty" openapi:"{\"type\":\"string\"}"`
	Rule_ids                []string                      `json:"rule_ids" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
	Source_spans            []GovernedKnowledgeSourceSpan `json:"source_spans" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeSourceSpan\"}"`
	Candidate_diff          string                        `json:"candidate_diff" openapi:"{\"type\":\"string\"}"`
	Validation_evidence     string                        `json:"validation_evidence" openapi:"{\"type\":\"string\"}"`
}

type GovernedTextTemplate struct {
	Body   string          `json:"body" openapi:"{\"type\":\"string\"}"`
	Fields []TemplateField `json:"fields" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/TemplateField\"}"`
}

type PlaybookTemplateRef struct {
	Template_id      string `json:"template_id" openapi:"{\"type\":\"string\"}"`
	Template_version string `json:"template_version" openapi:"{\"type\":\"string\"}"`
	Template_digest  string `json:"template_digest" openapi:"{\"type\":\"string\"}"`
}

type PlaybookClause struct {
	Rule_id              string `json:"rule_id" openapi:"{\"type\":\"string\"}"`
	Standard_clause      string `json:"standard_clause" openapi:"{\"type\":\"string\"}"`
	Acceptable_deviation string `json:"acceptable_deviation" openapi:"{\"type\":\"string\"}"`
	Hard_constraint      string `json:"hard_constraint" openapi:"{\"type\":\"string\"}"`
	Proposed_wording     string `json:"proposed_wording" openapi:"{\"type\":\"string\"}"`
	Escalation_condition string `json:"escalation_condition" openapi:"{\"type\":\"string\"}"`
}

type GovernedPlaybook struct {
	Template PlaybookTemplateRef `json:"template" openapi:"{\"$ref\":\"#/components/schemas/PlaybookTemplateRef\"}"`
	Clauses  []PlaybookClause    `json:"clauses" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/PlaybookClause\"}"`
}

type PlaybookOption struct {
	Ref   GovernedKnowledgeRef `json:"ref" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeRef\"}"`
	Title string               `json:"title" openapi:"{\"type\":\"string\"}"`
}

type PlaybookOptions struct {
	Items  []PlaybookOption `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/PlaybookOption\"}"`
	Reason string           `json:"reason,omitempty" openapi:"{\"type\":\"string\"}"`
}

type AdoptedPlaybookView struct {
	Ref                        GovernedKnowledgeRef `json:"ref" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeRef\"}"`
	Content_unavailable_reason string               `json:"content_unavailable_reason" openapi:"{\"type\":\"string\"}"`
}

type GovernedKnowledgeContent struct {
	Playbook                 *GovernedPlaybook            `json:"playbook,omitempty" openapi:"{\"$ref\":\"#/components/schemas/GovernedPlaybook\"}"`
	Template                 *GovernedTextTemplate        `json:"template,omitempty" openapi:"{\"$ref\":\"#/components/schemas/GovernedTextTemplate\"}"`
	Encoding                 string                       `json:"encoding,omitempty" openapi:"{\"type\":\"string\"}"`
	Knowledge_id             string                       `json:"knowledge_id" openapi:"{\"type\":\"string\"}"`
	Version                  string                       `json:"version" openapi:"{\"type\":\"string\"}"`
	Kind                     string                       `json:"kind" openapi:"{\"type\":\"string\",\"enum\":[\"policy\",\"guidance\",\"exception\",\"experience\",\"template\",\"playbook\"]}"`
	Title                    string                       `json:"title" openapi:"{\"type\":\"string\"}"`
	Body                     string                       `json:"body" openapi:"{\"type\":\"string\"}"`
	Summary                  string                       `json:"summary" openapi:"{\"type\":\"string\"}"`
	Source_type              string                       `json:"source_type" openapi:"{\"type\":\"string\"}"`
	Source_reference         string                       `json:"source_reference" openapi:"{\"type\":\"string\"}"`
	Source_case_id           string                       `json:"source_case_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Source_org_id            string                       `json:"source_org_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Source_feedback_id       string                       `json:"source_feedback_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Candidate_id             string                       `json:"candidate_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Candidate_version_id     string                       `json:"candidate_version_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Candidate_content_sha256 string                       `json:"candidate_content_sha256,omitempty" openapi:"{\"type\":\"string\"}"`
	Candidate_review_diff    string                       `json:"candidate_review_diff,omitempty" openapi:"{\"type\":\"string\"}"`
	Reviewed_applicability   []string                     `json:"reviewed_applicability,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Reviewed_exclusions      []string                     `json:"reviewed_exclusions,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Scope                    GovernedKnowledgeScope       `json:"scope" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeScope\"}"`
	Valid_from               string                       `json:"valid_from" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Valid_until              string                       `json:"valid_until" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Applicability            []GovernedKnowledgeCondition `json:"applicability,omitempty" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeCondition\"}"`
	Exclusions               []GovernedKnowledgeCondition `json:"exclusions,omitempty" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeCondition\"}"`
	Binding                  GovernedKnowledgeBinding     `json:"binding" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeBinding\"}"`
	Exception_basis          string                       `json:"exception_basis,omitempty" openapi:"{\"type\":\"string\"}"`
	Check_action             string                       `json:"check_action,omitempty" openapi:"{\"type\":\"string\"}"`
	Minimum_evidence         string                       `json:"minimum_evidence,omitempty" openapi:"{\"type\":\"string\"}"`
	Counterexamples          []string                     `json:"counterexamples,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Policy_refs              []GovernedKnowledgeRef       `json:"policy_refs,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeRef\"}"`
}

type GovernedKnowledgeCreateRequest struct {
	Content         GovernedKnowledgeContent `json:"content" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeContent\"}"`
	Idempotency_key string                   `json:"idempotency_key,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":80}"`
}

type GovernedKnowledgeCommandRequest struct {
	Knowledge_id              string `json:"knowledge_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Version_id                string `json:"version_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Action                    string `json:"action" openapi:"{\"type\":\"string\",\"enum\":[\"submit\",\"validate\",\"approve\",\"publish\",\"withdraw\",\"rollback\"]}"`
	Expected_revision         int64  `json:"expected_revision" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Expected_content_sha256   string `json:"expected_content_sha256" openapi:"{\"type\":\"string\"}"`
	Expected_pointer_revision int64  `json:"expected_pointer_revision,omitempty" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Reason                    string `json:"reason" openapi:"{\"type\":\"string\"}"`
	Cross_case_reviewed       bool   `json:"cross_case_reviewed,omitempty" openapi:"{\"type\":\"boolean\"}"`
	Idempotency_key           string `json:"idempotency_key,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":80}"`
}

type GovernedKnowledgeVersion struct {
	Ref                 GovernedKnowledgeRef     `json:"ref" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeRef\"}"`
	Content             GovernedKnowledgeContent `json:"content" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeContent\"}"`
	Status              string                   `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"draft\",\"submitted\",\"validated\",\"approved\",\"published\",\"withdrawn\"]}"`
	Revision            int64                    `json:"revision" openapi:"{\"type\":\"integer\"}"`
	Approved_digest     string                   `json:"approved_digest,omitempty" openapi:"{\"type\":\"string\"}"`
	Approval_actor_id   string                   `json:"approval_actor_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Approval_reason     string                   `json:"approval_reason,omitempty" openapi:"{\"type\":\"string\"}"`
	Cross_case_reviewed bool                     `json:"cross_case_reviewed" openapi:"{\"type\":\"boolean\"}"`
	Active              bool                     `json:"active" openapi:"{\"type\":\"boolean\"}"`
	Pointer_revision    int64                    `json:"pointer_revision" openapi:"{\"type\":\"integer\"}"`
	Created_by          string                   `json:"created_by" openapi:"{\"type\":\"string\"}"`
	Created_at          string                   `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type GovernedKnowledgeSummary struct {
	Ref              GovernedKnowledgeRef   `json:"ref" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeRef\"}"`
	Version          string                 `json:"version" openapi:"{\"type\":\"string\"}"`
	Title            string                 `json:"title" openapi:"{\"type\":\"string\"}"`
	Kind             string                 `json:"kind" openapi:"{\"type\":\"string\"}"`
	Source_type      string                 `json:"source_type" openapi:"{\"type\":\"string\"}"`
	Scope            GovernedKnowledgeScope `json:"scope" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeScope\"}"`
	Valid_from       string                 `json:"valid_from" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Valid_until      string                 `json:"valid_until" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Status           string                 `json:"status" openapi:"{\"type\":\"string\"}"`
	Revision         int64                  `json:"revision" openapi:"{\"type\":\"integer\"}"`
	Pointer_revision int64                  `json:"pointer_revision" openapi:"{\"type\":\"integer\"}"`
	Active           bool                   `json:"active" openapi:"{\"type\":\"boolean\"}"`
}

type GovernedKnowledgeList struct {
	Items []GovernedKnowledgeSummary `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeSummary\"}"`
}

type GovernedKnowledgeHistoryEntry struct {
	Sequence             int64                `json:"sequence" openapi:"{\"type\":\"integer\"}"`
	Ref                  GovernedKnowledgeRef `json:"ref" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeRef\"}"`
	Action               string               `json:"action" openapi:"{\"type\":\"string\"}"`
	Revision             int64                `json:"revision" openapi:"{\"type\":\"integer\"}"`
	Pointer_revision     int64                `json:"pointer_revision" openapi:"{\"type\":\"integer\"}"`
	Actor_id             string               `json:"actor_id" openapi:"{\"type\":\"string\"}"`
	Reason               string               `json:"reason" openapi:"{\"type\":\"string\"}"`
	Previous_version_id  string               `json:"previous_version_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Previous_active      bool                 `json:"previous_active" openapi:"{\"type\":\"boolean\"}"`
	Resulting_version_id string               `json:"resulting_version_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Resulting_active     bool                 `json:"resulting_active" openapi:"{\"type\":\"boolean\"}"`
	Occurred_at          string               `json:"occurred_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type GovernedKnowledgeHistory struct {
	Items []GovernedKnowledgeHistoryEntry `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeHistoryEntry\"}"`
}

type AdoptedTenantConfigIdentity struct {
	Version_id string `json:"version_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Digest     string `json:"digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
}

type TenantConfigViewLive_control struct {
	Enabled    bool   `json:"enabled" openapi:"{\"type\":\"boolean\"}"`
	Revision   string `json:"revision" openapi:"{\"type\":\"string\",\"pattern\":\"^[1-9][0-9]*$\"}"`
	Updated_at string `json:"updated_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ReviewKnowledgeSnapshotExcludedItem struct {
	Ref    GovernedKnowledgeRef `json:"ref" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeRef\"}"`
	Reason string               `json:"reason" openapi:"{\"type\":\"string\"}"`
}

type ReminderPlan struct {
	Kind        string `json:"kind"`
	Sequence    int    `json:"sequence"`
	PlannedDate string `json:"planned_date"`
	Description string `json:"description"`
}

type Reminder struct {
	ReminderID         string `json:"reminder_id"`
	ContractID         string `json:"contract_id"`
	ContractRevisionID string `json:"contract_revision_id"`
	PlanKind           string `json:"plan_kind"`
	PlanSequence       int    `json:"plan_sequence"`
	PlannedDate        string `json:"planned_date"`
	Timezone           string `json:"timezone"`
	RecipientID        string `json:"recipient_id"`
	LeadDays           int    `json:"lead_days"`
	DueAt              string `json:"due_at"`
	Status             string `json:"status"`
	Version            int64  `json:"version"`
	ConfirmedBy        string `json:"confirmed_by"`
	ConfirmedAt        string `json:"confirmed_at"`
}

type ReminderList struct {
	ContractRevisionID string         `json:"contract_revision_id"`
	ContractRowVersion int64          `json:"contract_row_version"`
	Plans              []ReminderPlan `json:"plans"`
	Reminders          []Reminder     `json:"reminders"`
}

type ReminderCreateInput struct {
	ContractRevisionID         string `json:"contract_revision_id"`
	PlanKind                   string `json:"plan_kind"`
	PlanSequence               int    `json:"plan_sequence"`
	Timezone                   string `json:"timezone"`
	RecipientID                string `json:"recipient_id"`
	LeadDays                   int    `json:"lead_days"`
	ExpectedContractRowVersion int64  `json:"expected_contract_row_version"`
}

type ReminderCancelInput struct {
	ExpectedVersion int64 `json:"expected_version"`
}

type ReminderDelivery struct {
	ReminderID         string `json:"reminder_id"`
	ContractID         string `json:"contract_id"`
	ContractRevisionID string `json:"contract_revision_id"`
	PlanKind           string `json:"plan_kind"`
	PlanSequence       int    `json:"plan_sequence"`
	PlannedDate        string `json:"planned_date"`
	Timezone           string `json:"timezone"`
	DeliveredAt        string `json:"delivered_at"`
}

type ReminderInbox struct {
	Items []ReminderDelivery `json:"items"`
}
