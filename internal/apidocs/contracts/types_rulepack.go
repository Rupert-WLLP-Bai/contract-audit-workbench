// File metadata (manifest mirror):
// Purpose: Defines HTTP wire schemas for rule packs, agent reviews, knowledge reads, executions, business agents, model endpoints, and platform health.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-26
// Updated: 2026-11-26
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package contracts

type BusinessSnapshot struct {
	Document_ids          []string            `json:"document_ids" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
	Business_at           any                 `json:"business_at,omitempty" openapi:"{\"type\":[\"string\",\"null\"],\"format\":\"date-time\",\"description\":\"该次审查尝试冻结的业务时间；历史记录未保存时为null，不取当前查询时间。\"}"`
	Review_scope          ReviewScopeIdentity `json:"review_scope,omitempty" openapi:"{\"$ref\":\"#/components/schemas/ReviewScopeIdentity\"}"`
	Adopted_tenant_config any                 `json:"adopted_tenant_config" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/AdoptedTenantConfigIdentity\"},{\"type\":\"null\"}],\"description\":\"该次新运行实际冻结的租户配置版本；历史未记录时为null，不从当前配置推断。\"}"`
}

type BusinessAttempt struct {
	Id                      string                  `json:"id" openapi:"{\"type\":\"string\"}"`
	Run_id                  string                  `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Ordinal                 int64                   `json:"ordinal" openapi:"{\"type\":\"integer\"}"`
	Retry_of_attempt_id     any                     `json:"retry_of_attempt_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	State                   string                  `json:"state" openapi:"{\"type\":\"string\"}"`
	Accepted_at             string                  `json:"accepted_at" openapi:"{\"type\":\"string\"}"`
	Started_at              any                     `json:"started_at" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Finished_at             any                     `json:"finished_at" openapi:"{\"type\":[\"string\",\"null\"]}"`
	History_kind            string                  `json:"history_kind" openapi:"{\"type\":\"string\"}"`
	Parsed_document_ids     []string                `json:"parsed_document_ids" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
	Review_scope            ReviewScopeIdentity     `json:"review_scope,omitempty" openapi:"{\"$ref\":\"#/components/schemas/ReviewScopeIdentity\"}"`
	Frozen_result_available bool                    `json:"frozen_result_available" openapi:"{\"type\":\"boolean\",\"description\":\"冻结输入和结果均已保存，可继续校验来源后参与复审对照。\"}"`
	Outcome                 *BusinessAttemptOutcome `json:"outcome,omitempty" openapi:"{\"$ref\":\"#/components/schemas/BusinessAttemptOutcome\"}"`
}

type BusinessAttemptOutcome struct {
	Reason      string `json:"reason" openapi:"{\"type\":\"string\",\"enum\":[\"unknown\",\"scope_limited\",\"material_unavailable\",\"transient_failure\",\"dependency_unavailable\",\"review_incomplete\",\"execution_failed\",\"cancelled\",\"cancelled_by_user\",\"authorization_revoked\"]}"`
	Agent_stage string `json:"agent_stage" openapi:"{\"type\":\"string\",\"enum\":[\"unknown\",\"completed\",\"skipped\",\"partial\",\"failed\"]}"`
	Retry_cause string `json:"retry_cause" openapi:"{\"type\":\"string\",\"enum\":[\"none\",\"model_timeout\"],\"description\":\"仅描述已记录的原因；重试仍由服务端核验。\"}"`
}

type BusinessAttempts struct {
	Attempt  any               `json:"attempt" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/BusinessAttempt\"},{\"type\":\"null\"}]}"`
	Attempts []BusinessAttempt `json:"attempts" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/BusinessAttempt\"}"`
}

type BusinessAuditEvent struct {
	Event_id        string   `json:"event_id" openapi:"{\"type\":\"string\"}"`
	Run_id          string   `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Actor           string   `json:"actor" openapi:"{\"type\":\"string\"}"`
	Seq             int64    `json:"seq" openapi:"{\"type\":\"integer\"}"`
	Event_type      string   `json:"event_type" openapi:"{\"type\":\"string\"}"`
	Correlation_ids []string `json:"correlation_ids" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
}

type BusinessAgentScope struct {
	Domain         string   `json:"domain" openapi:"{\"type\":\"string\"}"`
	Capability_ids []string `json:"capability_ids" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
	Source_ids     []string `json:"source_ids" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
}

type BusinessAgentCapability struct {
	Capability_id            string   `json:"capability_id" openapi:"{\"type\":\"string\"}"`
	Mandatory                bool     `json:"mandatory" openapi:"{\"type\":\"boolean\"}"`
	Status                   string   `json:"status" openapi:"{\"type\":\"string\"}"`
	Relation                 any      `json:"relation" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Reason_code              string   `json:"reason_code" openapi:"{\"type\":\"string\"}"`
	Evidence_ids             []string `json:"evidence_ids" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
	Canonical_evaluation_ids []string `json:"canonical_evaluation_ids" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
}

type BusinessAgentDomain struct {
	Domain       string                    `json:"domain" openapi:"{\"type\":\"string\"}"`
	Status       string                    `json:"status" openapi:"{\"type\":\"string\"}"`
	Capabilities []BusinessAgentCapability `json:"capabilities" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"$ref\":\"#/components/schemas/BusinessAgentCapability\"}"`
}

type BusinessAgentGap struct {
	Gap_id        string   `json:"gap_id" openapi:"{\"type\":\"string\"}"`
	Domain        string   `json:"domain" openapi:"{\"type\":\"string\"}"`
	Capability_id string   `json:"capability_id" openapi:"{\"type\":\"string\"}"`
	Mandatory     bool     `json:"mandatory" openapi:"{\"type\":\"boolean\"}"`
	Status        string   `json:"status" openapi:"{\"type\":\"string\"}"`
	Reason_code   string   `json:"reason_code" openapi:"{\"type\":\"string\"}"`
	Evidence_ids  []string `json:"evidence_ids" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
}

type BusinessEvidenceAnchor struct {
	Id                 string `json:"id" openapi:"{\"type\":\"string\"}"`
	Document_id        string `json:"document_id" openapi:"{\"type\":\"string\"}"`
	Parsed_document_id string `json:"parsed_document_id" openapi:"{\"type\":\"string\"}"`
	Quote              string `json:"quote" openapi:"{\"type\":\"string\"}"`
	Status             string `json:"status" openapi:"{\"type\":\"string\"}"`
	Start              int64  `json:"start" openapi:"{\"type\":\"integer\"}"`
	End                int64  `json:"end" openapi:"{\"type\":\"integer\"}"`
	Reason             any    `json:"reason" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Page               any    `json:"page" openapi:"{\"type\":[\"integer\",\"null\"]}"`
	Element_id         any    `json:"element_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
}

type BusinessAgentEvidence struct {
	Evidence_id   string                 `json:"evidence_id" openapi:"{\"type\":\"string\"}"`
	Semantic_type string                 `json:"semantic_type" openapi:"{\"type\":\"string\"}"`
	Value         string                 `json:"value" openapi:"{\"type\":\"string\"}"`
	Unit          any                    `json:"unit" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Currency      any                    `json:"currency" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Verification  string                 `json:"verification" openapi:"{\"type\":\"string\"}"`
	Anchor        BusinessEvidenceAnchor `json:"anchor" openapi:"{\"$ref\":\"#/components/schemas/BusinessEvidenceAnchor\"}"`
}

type BusinessAgentReview struct {
	Attempt_id         any                         `json:"attempt_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Status             any                         `json:"status" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Rulepack           BusinessAgentReviewRulepack `json:"rulepack" openapi:"{\"type\":[\"object\",\"null\"],\"additionalProperties\":false,\"required\":[\"id\",\"version\"]}"`
	Scope              []BusinessAgentScope        `json:"scope" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"$ref\":\"#/components/schemas/BusinessAgentScope\"}"`
	Domains            []BusinessAgentDomain       `json:"domains" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"$ref\":\"#/components/schemas/BusinessAgentDomain\"}"`
	Gaps               []BusinessAgentGap          `json:"gaps" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"$ref\":\"#/components/schemas/BusinessAgentGap\"}"`
	Evidence           []BusinessAgentEvidence     `json:"evidence" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"$ref\":\"#/components/schemas/BusinessAgentEvidence\"}"`
	Unresolved_gap_ids []string                    `json:"unresolved_gap_ids" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
	Observations       []BusinessAgentObservation  `json:"observations" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"$ref\":\"#/components/schemas/BusinessAgentObservation\"}"`
}

type BusinessAgentObservation struct {
	Round                int64    `json:"round" openapi:"{\"type\":\"integer\"}"`
	Call_id              string   `json:"call_id" openapi:"{\"type\":\"string\"}"`
	Gap_id               string   `json:"gap_id" openapi:"{\"type\":\"string\"}"`
	Tool_id              string   `json:"tool_id" openapi:"{\"type\":\"string\"}"`
	Reported_relation    string   `json:"reported_relation" openapi:"{\"type\":\"string\"}"`
	Reason_code          string   `json:"reason_code" openapi:"{\"type\":\"string\"}"`
	Summary              string   `json:"summary" openapi:"{\"type\":\"string\"}"`
	Claim_status         string   `json:"claim_status" openapi:"{\"type\":\"string\"}"`
	Fact_ids             []string `json:"fact_ids" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
	Located_evidence_ids []string `json:"located_evidence_ids" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
	Truncated            bool     `json:"truncated" openapi:"{\"type\":\"boolean\"}"`
}

type Settings struct {
	Model            SettingsModel          `json:"model" openapi:"{\"type\":\"object\",\"required\":[\"status\",\"label\"],\"additionalProperties\":false}"`
	Queue            SettingsQueue          `json:"queue" openapi:"{\"type\":\"object\",\"required\":[\"depth\",\"oldest_wait_ms\"],\"additionalProperties\":false}"`
	Redaction_policy string                 `json:"redaction_policy" openapi:"{\"type\":\"string\"}"`
	Users            []Actor                `json:"users" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/Actor\"}"`
	Operator_audit   SettingsOperator_audit `json:"operator_audit" openapi:"{\"type\":\"object\",\"required\":[\"enabled\",\"connectors\"],\"additionalProperties\":false}"`
	Execution        SettingsExecution      `json:"execution,omitempty" openapi:"{\"type\":\"object\",\"required\":[\"total_attempts\",\"running_attempts\",\"completed_attempts\",\"partial_attempts\",\"failed_attempts\",\"cancelled_attempts\",\"model_calls\",\"unknown_usage_calls\",\"queue_depth\"],\"additionalProperties\":false}"`
}

type StreamEvent struct {
	Seq   int64  `json:"seq" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Type  string `json:"type" openapi:"{\"type\":\"string\",\"enum\":[\"state\",\"decision\"]}"`
	State string `json:"state" openapi:"{\"type\":\"string\"}"`
}

type Health struct {
	Status string `json:"status" openapi:"{\"type\":\"string\",\"const\":\"ok\"}"`
}

type OpenAPIDocument struct {
	Openapi    string `json:"openapi" openapi:"{\"type\":\"string\",\"const\":\"3.1.1\"}"`
	Info       any    `json:"info" openapi:"{\"type\":\"object\"}"`
	Paths      any    `json:"paths" openapi:"{\"type\":\"object\"}"`
	Components any    `json:"components" openapi:"{\"type\":\"object\"}"`
}

type ExecutionUsage struct {
	Input_tokens    any      `json:"input_tokens" openapi:"{\"anyOf\":[{\"type\":\"integer\",\"minimum\":0},{\"type\":\"null\"}]}"`
	Output_tokens   any      `json:"output_tokens" openapi:"{\"anyOf\":[{\"type\":\"integer\",\"minimum\":0},{\"type\":\"null\"}]}"`
	Total_tokens    any      `json:"total_tokens" openapi:"{\"anyOf\":[{\"type\":\"integer\",\"minimum\":0},{\"type\":\"null\"}]}"`
	Calls           int64    `json:"calls" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Unknown_calls   int64    `json:"unknown_calls" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Sources         []string `json:"sources" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Known_subtotals any      `json:"known_subtotals" openapi:"{\"anyOf\":[{\"type\":\"object\",\"properties\":{\"input_tokens\":{\"anyOf\":[{\"type\":\"integer\",\"minimum\":0},{\"type\":\"null\"}]},\"output_tokens\":{\"anyOf\":[{\"type\":\"integer\",\"minimum\":0},{\"type\":\"null\"}]},\"total_tokens\":{\"anyOf\":[{\"type\":\"integer\",\"minimum\":0},{\"type\":\"null\"}]}},\"required\":[\"input_tokens\",\"output_tokens\",\"total_tokens\"],\"additionalProperties\":false},{\"type\":\"null\"}]}"`
	Cost            any      `json:"cost" openapi:"{\"type\":\"null\"}"`
}

type ReviewAttempt struct {
	Review_scope        ReviewScopeIdentity `json:"review_scope,omitempty" openapi:"{\"$ref\":\"#/components/schemas/ReviewScopeIdentity\"}"`
	Id                  string              `json:"id" openapi:"{\"type\":\"string\"}"`
	Run_id              string              `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Actor_id            string              `json:"actor_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Ordinal             int64               `json:"ordinal" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Retry_of_attempt_id any                 `json:"retry_of_attempt_id" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	State               string              `json:"state" openapi:"{\"type\":\"string\"}"`
	Accepted_at         string              `json:"accepted_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Started_at          any                 `json:"started_at" openapi:"{\"anyOf\":[{\"type\":\"string\",\"format\":\"date-time\"},{\"type\":\"null\"}]}"`
	Finished_at         any                 `json:"finished_at" openapi:"{\"anyOf\":[{\"type\":\"string\",\"format\":\"date-time\"},{\"type\":\"null\"}]}"`
	Input_hash          any                 `json:"input_hash" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Output_hash         any                 `json:"output_hash" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Error_code          any                 `json:"error_code" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	History_kind        string              `json:"history_kind" openapi:"{\"type\":\"string\"}"`
	Parsed_document_ids []string            `json:"parsed_document_ids" openapi:"{\"type\":\"array\",\"description\":\"本次执行保存的输入解析结果 ID，不包含版本对照额外使用的材料；尚未准备或较早来源信息不足时为空。\"}" openapi_items:"{\"type\":\"string\"}"`
}

type ExecutionCallUsage struct {
	Source        string `json:"source" openapi:"{\"type\":\"string\"}"`
	Input_tokens  any    `json:"input_tokens" openapi:"{\"anyOf\":[{\"type\":\"integer\",\"minimum\":0},{\"type\":\"null\"}]}"`
	Output_tokens any    `json:"output_tokens" openapi:"{\"anyOf\":[{\"type\":\"integer\",\"minimum\":0},{\"type\":\"null\"}]}"`
	Total_tokens  any    `json:"total_tokens" openapi:"{\"anyOf\":[{\"type\":\"integer\",\"minimum\":0},{\"type\":\"null\"}]}"`
}

type ExecutionEvent struct {
	Seq            int64  `json:"seq" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Attempt_id     string `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Span_id        any    `json:"span_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Parent_span_id any    `json:"parent_span_id" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Node_kind      string `json:"node_kind" openapi:"{\"type\":\"string\"}"`
	Phase          string `json:"phase" openapi:"{\"type\":\"string\"}"`
	Event_type     string `json:"event_type" openapi:"{\"type\":\"string\"}"`
	At             string `json:"at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Recorded_at    string `json:"recorded_at,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Event_key      string `json:"event_key,omitempty" openapi:"{\"type\":\"string\"}"`
	Generation     int64  `json:"generation,omitempty" openapi:"{\"type\":\"integer\"}"`
	Duration_ms    any    `json:"duration_ms" openapi:"{\"anyOf\":[{\"type\":\"number\",\"minimum\":0},{\"type\":\"null\"}]}"`
	Status         string `json:"status" openapi:"{\"type\":\"string\"}"`
	Error_code     any    `json:"error_code" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Model_ref      any    `json:"model_ref" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Usage          any    `json:"usage" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/ExecutionCallUsage\"},{\"type\":\"null\"}]}"`
	Trace          any    `json:"trace,omitempty" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/ModelCallTrace\"},{\"type\":\"null\"}]}"`
}

type ModelCallTrace struct {
	Requested_model    string                  `json:"requested_model" openapi:"{\"type\":\"string\"}"`
	Reported_model     string                  `json:"reported_model,omitempty" openapi:"{\"type\":\"string\"}"`
	Status             string                  `json:"status" openapi:"{\"type\":\"string\"}"`
	Error_code         string                  `json:"error_code,omitempty" openapi:"{\"type\":\"string\"}"`
	Started_at         string                  `json:"started_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Finished_at        string                  `json:"finished_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Request_sha256     string                  `json:"request_sha256" openapi:"{\"type\":\"string\"}"`
	Request_bytes      int64                   `json:"request_bytes" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Request_messages   []ModelCallTraceMessage `json:"request_messages" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ModelCallTraceMessage\"}"`
	Request_truncated  bool                    `json:"request_truncated" openapi:"{\"type\":\"boolean\"}"`
	Response_sha256    string                  `json:"response_sha256,omitempty" openapi:"{\"type\":\"string\"}"`
	Response_bytes     int64                   `json:"response_bytes" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Response_text      string                  `json:"response_text,omitempty" openapi:"{\"type\":\"string\"}"`
	Response_truncated bool                    `json:"response_truncated" openapi:"{\"type\":\"boolean\"}"`
}

type ModelCallTraceMessage struct {
	Role      string `json:"role" openapi:"{\"type\":\"string\"}"`
	Content   string `json:"content" openapi:"{\"type\":\"string\"}"`
	Truncated bool   `json:"truncated" openapi:"{\"type\":\"boolean\"}"`
}

type Execution struct {
	Schema_version            string           `json:"schema_version" openapi:"{\"type\":\"string\",\"const\":\"audit-execution/v1\"}"`
	Attempt                   ReviewAttempt    `json:"attempt" openapi:"{\"$ref\":\"#/components/schemas/ReviewAttempt\"}"`
	Attempts                  []ReviewAttempt  `json:"attempts" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ReviewAttempt\"}"`
	Events                    []ExecutionEvent `json:"events" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ExecutionEvent\"}"`
	Usage                     ExecutionUsage   `json:"usage" openapi:"{\"$ref\":\"#/components/schemas/ExecutionUsage\"}"`
	All_attempts_usage        ExecutionUsage   `json:"all_attempts_usage" openapi:"{\"$ref\":\"#/components/schemas/ExecutionUsage\"}"`
	First_verified_finding_ms any              `json:"first_verified_finding_ms" openapi:"{\"anyOf\":[{\"type\":\"number\",\"minimum\":0},{\"type\":\"null\"}]}"`
	Duration_ms               any              `json:"duration_ms" openapi:"{\"anyOf\":[{\"type\":\"number\",\"minimum\":0},{\"type\":\"null\"}]}"`
	Queue_wait_ms             any              `json:"queue_wait_ms" openapi:"{\"type\":\"null\"}"`
	Agent_review              any              `json:"agent_review" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/AgentReview\"},{\"type\":\"null\"}]}"`
}

type RulePackSummary struct {
	Id                      string   `json:"id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Version                 string   `json:"version" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Tenant_id               string   `json:"tenant_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Status                  string   `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"draft\",\"validated\",\"approved\",\"published\"]}"`
	Revision                int64    `json:"revision" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Content_hash            string   `json:"content_hash" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Snapshot_sha256         string   `json:"snapshot_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Effective_from          string   `json:"effective_from" openapi:"{\"type\":\"string\"}"`
	Effective_until         string   `json:"effective_until" openapi:"{\"type\":\"string\"}"`
	Authority_sources       []string `json:"authority_sources" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Is_active               bool     `json:"is_active" openapi:"{\"type\":\"boolean\"}"`
	Active_pointer_revision int64    `json:"active_pointer_revision" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
}

type RulePackDetail struct {
	Pack     RulePackSummary          `json:"pack" openapi:"{\"$ref\":\"#/components/schemas/RulePackSummary\"}"`
	Manifest RulePackManifestSnapshot `json:"manifest" openapi:"{\"$ref\":\"#/components/schemas/RulePackManifestSnapshot\"}"`
}

type RulePackList struct {
	Items []RulePackSummary `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/RulePackSummary\"}"`
}

type RulePackHistory struct {
	Items []RulePackHistoryEntry `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/RulePackHistoryEntry\"}"`
}

type RulePackHistoryEntry struct {
	Sequence          int64  `json:"sequence" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Pack_id           string `json:"pack_id" openapi:"{\"type\":\"string\"}"`
	Version           string `json:"version" openapi:"{\"type\":\"string\"}"`
	Action            string `json:"action" openapi:"{\"type\":\"string\",\"enum\":[\"create\",\"edit\",\"validate\",\"approve\",\"publish\",\"disable\",\"rollback\",\"test\"]}"`
	Actor_id          string `json:"actor_id" openapi:"{\"type\":\"string\"}"`
	Content_hash      string `json:"content_hash" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Pointer_revision  int64  `json:"pointer_revision" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Created_at        string `json:"created_at" openapi:"{\"type\":\"string\"}"`
	Previous_version  any    `json:"previous_version" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Previous_active   any    `json:"previous_active" openapi:"{\"type\":[\"boolean\",\"null\"]}"`
	Resulting_version any    `json:"resulting_version" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Resulting_active  any    `json:"resulting_active" openapi:"{\"type\":[\"boolean\",\"null\"]}"`
}

type RulePackCreateRequest struct {
	Manifest RulePackManifestInput `json:"manifest" openapi:"{\"$ref\":\"#/components/schemas/RulePackManifestInput\"}"`
}

type RulePackEditRequest struct {
	Expected_revision int64                 `json:"expected_revision" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Manifest          RulePackManifestInput `json:"manifest" openapi:"{\"$ref\":\"#/components/schemas/RulePackManifestInput\"}"`
}

type RulePackRevisionRequest struct {
	Expected_revision int64 `json:"expected_revision" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
}

type RulePackApproveRequest struct {
	Expected_revision     int64  `json:"expected_revision" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Expected_content_hash string `json:"expected_content_hash" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
}

type RulePackPointerRequest struct {
	Expected_revision         int64 `json:"expected_revision" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Expected_pointer_revision int64 `json:"expected_pointer_revision" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
}

type RulePackRollbackRequest struct {
	Version                   string `json:"version" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Expected_pointer_revision int64  `json:"expected_pointer_revision" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
}

type RulePackTestSource struct {
	Id      string `json:"id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Version string `json:"version" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Role    string `json:"role" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Text    string `json:"text" openapi:"{\"type\":\"string\"}"`
}

type RulePackTestCitation struct {
	Source_id      string `json:"source_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Source_version string `json:"source_version" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Start          int64  `json:"start" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	End            int64  `json:"end" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Quote          string `json:"quote" openapi:"{\"type\":\"string\"}"`
}

type RulePackTestFact struct {
	Id                 string                 `json:"id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Rule_id            string                 `json:"rule_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Dimension          string                 `json:"dimension" openapi:"{\"type\":\"string\"}"`
	Object_ref         string                 `json:"object_ref" openapi:"{\"type\":\"string\"}"`
	Value              string                 `json:"value" openapi:"{\"type\":\"string\"}"`
	Unit               string                 `json:"unit" openapi:"{\"type\":\"string\"}"`
	Source_role        string                 `json:"source_role" openapi:"{\"type\":\"string\"}"`
	Measurement_window string                 `json:"measurement_window,omitempty" openapi:"{\"type\":\"string\"}"`
	Time_zone          string                 `json:"time_zone,omitempty" openapi:"{\"type\":\"string\"}"`
	Calendar           string                 `json:"calendar,omitempty" openapi:"{\"type\":\"string\"}"`
	Outage_definition  string                 `json:"outage_definition,omitempty" openapi:"{\"type\":\"string\"}"`
	Exclusions         []string               `json:"exclusions,omitempty" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
	Basis              string                 `json:"basis,omitempty" openapi:"{\"type\":\"string\"}"`
	Applicable         bool                   `json:"applicable,omitempty" openapi:"{\"type\":\"boolean\"}"`
	Citations          []RulePackTestCitation `json:"citations" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/RulePackTestCitation\"}"`
}

type RulePackFixtureSuite struct {
	Schema_version any                   `json:"schema_version" openapi:"{\"const\":\"rulepack-fixture-suite/v1\"}"`
	Id             string                `json:"id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Pack_id        string                `json:"pack_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Pack_version   string                `json:"pack_version" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Data_class     any                   `json:"data_class" openapi:"{\"const\":\"synthetic\"}"`
	Cases          []RulePackFixtureCase `json:"cases" openapi:"{\"type\":\"array\",\"minItems\":3,\"maxItems\":32}" openapi_items:"{\"$ref\":\"#/components/schemas/RulePackFixtureCase\"}"`
}

type RulePackFixtureCase struct {
	Id       string                    `json:"id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Title    string                    `json:"title" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Kind     any                       `json:"kind" openapi:"{\"enum\":[\"positive\",\"negative\",\"insufficient\"]}"`
	Input    RulePackFixtureInput      `json:"input" openapi:"{\"$ref\":\"#/components/schemas/RulePackFixtureInput\"}"`
	Expected []RulePackFixtureExpected `json:"expected" openapi:"{\"type\":\"array\",\"minItems\":1}" openapi_items:"{\"$ref\":\"#/components/schemas/RulePackFixtureExpected\"}"`
}

type RulePackFixtureInput struct {
	Business_line   string                                    `json:"business_line" openapi:"{\"type\":\"string\"}"`
	Scenario        string                                    `json:"scenario" openapi:"{\"type\":\"string\"}"`
	Contract_type   string                                    `json:"contract_type" openapi:"{\"type\":\"string\"}"`
	At              string                                    `json:"at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Sources         []RulePackTestSource                      `json:"sources" openapi:"{\"type\":\"array\",\"minItems\":1,\"maxItems\":16}" openapi_items:"{\"$ref\":\"#/components/schemas/RulePackTestSource\"}"`
	Facts           []RulePackTestFact                        `json:"facts" openapi:"{\"type\":\"array\",\"maxItems\":128}" openapi_items:"{\"$ref\":\"#/components/schemas/RulePackTestFact\"}"`
	Authority_gates []RulePackFixtureInputAuthority_gatesItem `json:"authority_gates,omitempty" openapi:"{\"type\":\"array\",\"maxItems\":128}" openapi_items:"{\"type\":\"object\",\"required\":[\"rule_id\",\"source_id\",\"source_version\",\"outcome\"],\"additionalProperties\":false}"`
}

type RulePackFixtureExpected struct {
	Rule_id      string                 `json:"rule_id" openapi:"{\"type\":\"string\"}"`
	Rule_version string                 `json:"rule_version" openapi:"{\"type\":\"string\"}"`
	Relation     any                    `json:"relation" openapi:"{\"enum\":[\"compatible\",\"conflict\",\"insufficient\",\"not_applicable\"]}"`
	Reason_code  string                 `json:"reason_code" openapi:"{\"type\":\"string\"}"`
	Citations    []RulePackTestCitation `json:"citations" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/RulePackTestCitation\"}"`
}

type RulePackFixtureResponse struct {
	Revision         int64                             `json:"revision" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Content_hash     string                            `json:"content_hash" openapi:"{\"type\":\"string\"}"`
	Suite            RulePackFixtureRun                `json:"suite" openapi:"{\"$ref\":\"#/components/schemas/RulePackFixtureRun\"}"`
	Compare_revision int64                             `json:"compare_revision,omitempty" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Comparison       RulePackFixtureResponseComparison `json:"comparison,omitempty" openapi:"{\"type\":\"object\",\"required\":[\"baseline\",\"changes\"],\"additionalProperties\":false}"`
}

type RulePackFixtureRun struct {
	Suite_id     string                        `json:"suite_id" openapi:"{\"type\":\"string\"}"`
	Pack_id      string                        `json:"pack_id" openapi:"{\"type\":\"string\"}"`
	Pack_version string                        `json:"pack_version" openapi:"{\"type\":\"string\"}"`
	Pack_hash    string                        `json:"pack_hash" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Passed       bool                          `json:"passed" openapi:"{\"type\":\"boolean\"}"`
	Cases        []RulePackFixtureRunCasesItem `json:"cases" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\",\"required\":[\"id\",\"title\",\"kind\",\"passed\",\"failures\"],\"additionalProperties\":false}"`
}

type RulePackFixtureChange struct {
	Case_id      string               `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Rule_id      string               `json:"rule_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Before       RulePackReportResult `json:"before,omitempty" openapi:"{\"$ref\":\"#/components/schemas/RulePackReportResult\"}"`
	After        RulePackReportResult `json:"after,omitempty" openapi:"{\"$ref\":\"#/components/schemas/RulePackReportResult\"}"`
	Before_error string               `json:"before_error,omitempty" openapi:"{\"type\":\"string\"}"`
	After_error  string               `json:"after_error,omitempty" openapi:"{\"type\":\"string\"}"`
}

type RulePackTestRequest struct {
	Expected_revision         int64                `json:"expected_revision" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Run_fixture_suite         bool                 `json:"run_fixture_suite,omitempty" openapi:"{\"type\":\"boolean\"}"`
	Expected_content_hash     string               `json:"expected_content_hash,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Compare_version           string               `json:"compare_version,omitempty" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Compare_expected_revision int64                `json:"compare_expected_revision,omitempty" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Compare_expected_hash     string               `json:"compare_expected_hash,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Business_line             string               `json:"business_line,omitempty" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Scenario                  string               `json:"scenario,omitempty" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Contract_type             string               `json:"contract_type,omitempty" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	At                        string               `json:"at,omitempty" openapi:"{\"type\":\"string\"}"`
	Sources                   []RulePackTestSource `json:"sources,omitempty" openapi:"{\"type\":\"array\",\"maxItems\":16}" openapi_items:"{\"$ref\":\"#/components/schemas/RulePackTestSource\"}"`
	Facts                     []RulePackTestFact   `json:"facts,omitempty" openapi:"{\"type\":\"array\",\"maxItems\":128}" openapi_items:"{\"$ref\":\"#/components/schemas/RulePackTestFact\"}"`
}

type RulePackTestResult struct {
	Revision     int64          `json:"revision" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Content_hash string         `json:"content_hash" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Report       RulePackReport `json:"report" openapi:"{\"$ref\":\"#/components/schemas/RulePackReport\"}"`
}

type AgentReviewLimits struct {
	Max_rounds         int64 `json:"max_rounds" openapi:"{\"type\":\"integer\",\"minimum\":1,\"maximum\":3}"`
	Max_calls          int64 `json:"max_calls" openapi:"{\"type\":\"integer\",\"minimum\":1,\"maximum\":16}"`
	Max_duration_ms    int64 `json:"max_duration_ms" openapi:"{\"type\":\"integer\",\"minimum\":1000,\"maximum\":120000}"`
	Max_evidence_bytes int64 `json:"max_evidence_bytes" openapi:"{\"type\":\"integer\",\"minimum\":1,\"maximum\":8388608}"`
}

type AgentReviewPlanner struct {
	Identity               string            `json:"identity" openapi:"{\"type\":\"string\"}"`
	Configuration_id       string            `json:"configuration_id" openapi:"{\"type\":\"string\"}"`
	Model_configuration_id any               `json:"model_configuration_id" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Prompt_version         string            `json:"prompt_version" openapi:"{\"type\":\"string\"}"`
	Prompt_sha256          string            `json:"prompt_sha256" openapi:"{\"type\":\"string\"}"`
	Schema_version         string            `json:"schema_version" openapi:"{\"type\":\"string\"}"`
	Runtime_version        string            `json:"runtime_version" openapi:"{\"type\":\"string\"}"`
	Tool_catalog_version   string            `json:"tool_catalog_version" openapi:"{\"type\":\"string\"}"`
	Fallback_used          bool              `json:"fallback_used" openapi:"{\"type\":\"boolean\"}"`
	Fallback_code          any               `json:"fallback_code" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Limits                 AgentReviewLimits `json:"limits" openapi:"{\"$ref\":\"#/components/schemas/AgentReviewLimits\"}"`
}

type AgentReviewRulePackIdentity struct {
	Id             any `json:"id" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Version        any `json:"version" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Content_sha256 any `json:"content_sha256" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
}

type AgentReviewSourceSnapshot struct {
	Document_ids            []string `json:"document_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Parsed_document_ids     []string `json:"parsed_document_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Parse_selection_hash    string   `json:"parse_selection_hash" openapi:"{\"type\":\"string\"}"`
	Parser_configuration_id string   `json:"parser_configuration_id" openapi:"{\"type\":\"string\"}"`
}

type AgentReviewDomainScope struct {
	Domain         string   `json:"domain" openapi:"{\"type\":\"string\",\"enum\":[\"compliance\",\"commercial\",\"technical\",\"fulfillment\",\"counterparty\"]}"`
	Capability_ids []string `json:"capability_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Source_ids     []string `json:"source_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
}

type AgentReviewCapability struct {
	Capability_id            string   `json:"capability_id" openapi:"{\"type\":\"string\"}"`
	Mandatory                bool     `json:"mandatory,omitempty" openapi:"{\"type\":\"boolean\"}"`
	Status                   string   `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"supported\",\"completed\",\"insufficient\",\"partial\",\"unknown\",\"unsupported\",\"not_applicable\"]}"`
	Relation                 any      `json:"relation" openapi:"{\"anyOf\":[{\"type\":\"string\",\"enum\":[\"compatible\",\"conflict\",\"insufficient\",\"not_applicable\"]},{\"type\":\"null\"}]}"`
	Reason_code              string   `json:"reason_code" openapi:"{\"type\":\"string\"}"`
	Evidence_ids             []string `json:"evidence_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Canonical_evaluation_ids []string `json:"canonical_evaluation_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
}

type AgentReviewDomainCoverage struct {
	Domain       string                  `json:"domain" openapi:"{\"type\":\"string\",\"enum\":[\"compliance\",\"commercial\",\"technical\",\"fulfillment\",\"counterparty\"]}"`
	Status       string                  `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"not_requested\",\"supported\",\"completed\",\"insufficient\",\"partial\",\"unknown\",\"unsupported\",\"not_applicable\"]}"`
	Capabilities []AgentReviewCapability `json:"capabilities" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/AgentReviewCapability\"}"`
}

type AgentReviewGap struct {
	Gap_id        string   `json:"gap_id" openapi:"{\"type\":\"string\"}"`
	Domain        string   `json:"domain" openapi:"{\"type\":\"string\",\"enum\":[\"compliance\",\"commercial\",\"technical\",\"fulfillment\",\"counterparty\"]}"`
	Capability_id string   `json:"capability_id" openapi:"{\"type\":\"string\"}"`
	Mandatory     bool     `json:"mandatory,omitempty" openapi:"{\"type\":\"boolean\"}"`
	Status        string   `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"open\",\"resolved\",\"completed\",\"insufficient\",\"unsupported\",\"unknown\"]}"`
	Reason_code   string   `json:"reason_code" openapi:"{\"type\":\"string\"}"`
	Evidence_ids  []string `json:"evidence_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
}

type AgentReviewCall struct {
	Call_id       string   `json:"call_id" openapi:"{\"type\":\"string\"}"`
	Tool_id       string   `json:"tool_id" openapi:"{\"type\":\"string\"}"`
	Tool_version  string   `json:"tool_version" openapi:"{\"type\":\"string\"}"`
	Domain        string   `json:"domain" openapi:"{\"type\":\"string\",\"enum\":[\"compliance\",\"commercial\",\"technical\",\"fulfillment\",\"counterparty\"]}"`
	Capability_id string   `json:"capability_id" openapi:"{\"type\":\"string\"}"`
	Gap_id        string   `json:"gap_id" openapi:"{\"type\":\"string\"}"`
	Status        string   `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"planned\",\"running\",\"completed\",\"failed\",\"denied\",\"cancelled\",\"insufficient\",\"unsupported\"]}"`
	Reason_code   any      `json:"reason_code" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Evidence_ids  []string `json:"evidence_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
}

type AgentReviewRound struct {
	Round            int64             `json:"round" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Status           string            `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"accepted\",\"guard_rejected\",\"completed\",\"partial\",\"no_progress\",\"budget_exhausted\",\"cancelled\",\"failed\"]}"`
	Gap_ids          []string          `json:"gap_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Calls            []AgentReviewCall `json:"calls" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/AgentReviewCall\"}"`
	New_evidence_ids []string          `json:"new_evidence_ids" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
	Resolved_gap_ids []string          `json:"resolved_gap_ids" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
	Termination_code any               `json:"termination_code" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
}

type AgentReviewPlan struct {
	Status         string             `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"not_planned\",\"accepted\",\"guard_rejected\",\"executing\",\"completed\",\"partial\",\"fallback\"]}"`
	Rejection_code any                `json:"rejection_code" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Calls          []AgentReviewCall  `json:"calls" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/AgentReviewCall\"}"`
	Rounds         []AgentReviewRound `json:"rounds" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/AgentReviewRound\"}"`
}

type AgentReviewAnchor struct {
	Id                 string `json:"id" openapi:"{\"type\":\"string\"}"`
	Document_id        string `json:"document_id" openapi:"{\"type\":\"string\"}"`
	Parsed_document_id string `json:"parsed_document_id" openapi:"{\"type\":\"string\"}"`
	Normalized_digest  string `json:"normalized_digest" openapi:"{\"type\":\"string\"}"`
	Quote              string `json:"quote" openapi:"{\"type\":\"string\"}"`
	Status             string `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"located\",\"unlocatable\"]}"`
	Start              int64  `json:"start" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	End                int64  `json:"end" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Reason             any    `json:"reason" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Page               any    `json:"page" openapi:"{\"anyOf\":[{\"type\":\"integer\"},{\"type\":\"null\"}]}"`
	Element_id         any    `json:"element_id" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
}

type AgentReviewEvidence struct {
	Evidence_id   string            `json:"evidence_id" openapi:"{\"type\":\"string\"}"`
	Semantic_type string            `json:"semantic_type" openapi:"{\"type\":\"string\"}"`
	Value         string            `json:"value" openapi:"{\"type\":\"string\"}"`
	Unit          any               `json:"unit" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Currency      any               `json:"currency" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Verification  string            `json:"verification" openapi:"{\"type\":\"string\",\"enum\":[\"verified\",\"typed_semantic_and_frozen_quote_verified\",\"unknown\",\"rejected\"]}"`
	Anchor        AgentReviewAnchor `json:"anchor" openapi:"{\"$ref\":\"#/components/schemas/AgentReviewAnchor\"}"`
}

type AgentReviewUsage struct {
	Planner_calls int64 `json:"planner_calls" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Input_tokens  any   `json:"input_tokens" openapi:"{\"anyOf\":[{\"type\":\"integer\"},{\"type\":\"null\"}]}"`
	Output_tokens any   `json:"output_tokens" openapi:"{\"anyOf\":[{\"type\":\"integer\"},{\"type\":\"null\"}]}"`
	Total_tokens  any   `json:"total_tokens" openapi:"{\"anyOf\":[{\"type\":\"integer\"},{\"type\":\"null\"}]}"`
}

type AgentReviewEvent struct {
	Event_id    string `json:"event_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Occurred_at string `json:"occurred_at,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Sequence    int64  `json:"sequence" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Round       int64  `json:"round" openapi:"{\"type\":\"integer\",\"minimum\":0,\"maximum\":3}"`
	Kind        string `json:"kind" openapi:"{\"type\":\"string\",\"enum\":[\"planning\",\"guard\",\"tool_call\",\"evidence\",\"budget\",\"terminal\",\"authorization\",\"input\",\"gap_unsupported\",\"plan_rejected\",\"planner_fallback\",\"plan\",\"plan_accepted\",\"tool_failed\",\"tool_completed\",\"tool_started\",\"tool_observed\",\"run_cancelled\",\"knowledge_read_started\",\"knowledge_read_completed\",\"knowledge_read_failed\"]}"`
	Call_id     any    `json:"call_id" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Tool_id     string `json:"tool_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Gap_id      string `json:"gap_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Domain      any    `json:"domain" openapi:"{\"anyOf\":[{\"type\":\"string\",\"enum\":[\"compliance\",\"commercial\",\"technical\",\"fulfillment\",\"counterparty\"]},{\"type\":\"null\"}]}"`
	Code        string `json:"code" openapi:"{\"type\":\"string\"}"`
	Duration_ms int64  `json:"duration_ms" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
}

type AgentReviewObservation struct {
	Round                int64    `json:"round" openapi:"{\"type\":\"integer\"}"`
	Call_id              string   `json:"call_id" openapi:"{\"type\":\"string\"}"`
	Gap_id               string   `json:"gap_id" openapi:"{\"type\":\"string\"}"`
	Tool_id              string   `json:"tool_id" openapi:"{\"type\":\"string\"}"`
	Reported_relation    string   `json:"reported_relation" openapi:"{\"type\":\"string\"}"`
	Reason_code          string   `json:"reason_code,omitempty" openapi:"{\"type\":\"string\"}"`
	Summary              string   `json:"summary" openapi:"{\"type\":\"string\"}"`
	Claim_status         string   `json:"claim_status" openapi:"{\"type\":\"string\"}"`
	Fact_ids             []string `json:"fact_ids" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
	Located_evidence_ids []string `json:"located_evidence_ids" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
	Truncated            bool     `json:"truncated" openapi:"{\"type\":\"boolean\"}"`
}

type AgentReviewKnowledgeRead struct {
	Knowledge_id   string `json:"knowledge_id" openapi:"{\"type\":\"string\"}"`
	Version_id     string `json:"version_id" openapi:"{\"type\":\"string\"}"`
	Content_sha256 string `json:"content_sha256" openapi:"{\"type\":\"string\"}"`
	Start          int64  `json:"start" openapi:"{\"type\":\"integer\"}"`
	End            int64  `json:"end" openapi:"{\"type\":\"integer\"}"`
	Text_sha256    string `json:"text_sha256" openapi:"{\"type\":\"string\"}"`
	Text           string `json:"text" openapi:"{\"type\":\"string\"}"`
}

type AgentKnowledgeSelection struct {
	Snapshot_sha256 string                                      `json:"snapshot_sha256" openapi:"{\"type\":\"string\"}"`
	Algorithm       string                                      `json:"algorithm" openapi:"{\"type\":\"string\"}"`
	Policy_status   string                                      `json:"policy_status" openapi:"{\"type\":\"string\",\"enum\":[\"available\",\"unknown\"]}"`
	Policy_reason   string                                      `json:"policy_reason" openapi:"{\"type\":\"string\"}"`
	Input           AgentKnowledgeSelectionInput                `json:"input" openapi:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"business_line\",\"scenario\",\"contract_type\",\"gaps\",\"evidence\"]}"`
	Candidates      []AgentKnowledgeSelectionCandidatesItem     `json:"candidates" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"knowledge_id\",\"version_id\",\"content_sha256\",\"kind\",\"required\",\"score\",\"decision\",\"reason\",\"truncated\",\"requires_fact_evaluation\"]}"`
	Budget          AgentKnowledgeSelectionBudget               `json:"budget" openapi:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"reference_limit\",\"field_bytes\",\"evidence_runes_per_document\",\"required_count\",\"optional_candidates\",\"optional_selected\",\"optional_omitted\",\"acceptance_omitted\",\"acceptance_truncated\",\"content_bytes_limit\",\"content_bytes_used\",\"read_calls_limit\",\"read_max_runes\",\"read_max_bytes\",\"prior_read_calls\",\"prior_read_reserved_bytes\"]}"`
	Planner_rounds  []AgentKnowledgeSelectionPlanner_roundsItem `json:"planner_rounds" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"round\",\"references_provided\",\"read_observations_provided\",\"outcome\"]}"`
	Reads           []KnowledgeReadRecord                       `json:"reads" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/KnowledgeReadRecord\"}"`
}

type AgentReview struct {
	Schema_version      string                      `json:"schema_version" openapi:"{\"type\":\"string\",\"const\":\"five-domain-review/v1\"}"`
	Attempt_id          string                      `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Status              string                      `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"queued\",\"planning\",\"running\",\"completed\",\"partial\",\"blocked_live\",\"cancelled\",\"failed\",\"rejected\"]}"`
	Mode                string                      `json:"mode" openapi:"{\"type\":\"string\",\"enum\":[\"fixed_chain\",\"deterministic_planner\",\"model_fixture\",\"model_live\"]}"`
	Source_snapshot     any                         `json:"source_snapshot" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/AgentReviewSourceSnapshot\"},{\"type\":\"null\"}]}"`
	Rulepack            any                         `json:"rulepack" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/AgentReviewRulePackIdentity\"},{\"type\":\"null\"}]}"`
	Planner             AgentReviewPlanner          `json:"planner" openapi:"{\"$ref\":\"#/components/schemas/AgentReviewPlanner\"}"`
	Knowledge_selection AgentKnowledgeSelection     `json:"knowledge_selection,omitempty" openapi:"{\"$ref\":\"#/components/schemas/AgentKnowledgeSelection\"}"`
	Scope               []AgentReviewDomainScope    `json:"scope" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/AgentReviewDomainScope\"}"`
	Domains             []AgentReviewDomainCoverage `json:"domains" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/AgentReviewDomainCoverage\"}"`
	Gaps                []AgentReviewGap            `json:"gaps" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/AgentReviewGap\"}"`
	Plan                AgentReviewPlan             `json:"plan" openapi:"{\"$ref\":\"#/components/schemas/AgentReviewPlan\"}"`
	Evidence            []AgentReviewEvidence       `json:"evidence" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/AgentReviewEvidence\"}"`
	Usage               AgentReviewUsage            `json:"usage" openapi:"{\"$ref\":\"#/components/schemas/AgentReviewUsage\"}"`
	Unresolved_gap_ids  []string                    `json:"unresolved_gap_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Events              []AgentReviewEvent          `json:"events" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/AgentReviewEvent\"}"`
	Observations        []AgentReviewObservation    `json:"observations,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/AgentReviewObservation\"}"`
	Knowledge_reads     []AgentReviewKnowledgeRead  `json:"knowledge_reads,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/AgentReviewKnowledgeRead\"}"`
}

type RulePackLifecycle struct {
	State        string `json:"state" openapi:"{\"type\":\"string\",\"enum\":[\"draft\",\"validated\",\"approved\",\"published\"]}"`
	Verification any    `json:"verification,omitempty" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/RulePackVerification\"},{\"type\":\"null\"}]}"`
	Approval     any    `json:"approval,omitempty" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/RulePackApproval\"},{\"type\":\"null\"}]}"`
	Release      any    `json:"release,omitempty" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/RulePackRelease\"},{\"type\":\"null\"}]}"`
}

type RulePackVerification struct {
	Manifest_hash    string `json:"manifest_hash" openapi:"{\"type\":\"string\"}"`
	Verifier_version string `json:"verifier_version" openapi:"{\"type\":\"string\"}"`
	Passed           bool   `json:"passed" openapi:"{\"type\":\"boolean\"}"`
}

type RulePackApproval struct {
	Manifest_hash     string `json:"manifest_hash" openapi:"{\"type\":\"string\"}"`
	Verification_hash string `json:"verification_hash" openapi:"{\"type\":\"string\"}"`
	Actor_id          string `json:"actor_id" openapi:"{\"type\":\"string\"}"`
}

type RulePackRelease struct {
	Manifest_hash string `json:"manifest_hash" openapi:"{\"type\":\"string\"}"`
	Approval_hash string `json:"approval_hash" openapi:"{\"type\":\"string\"}"`
	Release_hash  string `json:"release_hash" openapi:"{\"type\":\"string\"}"`
}

type RulePackManifestInput struct {
	Schema_version  string               `json:"schema_version" openapi:"{\"type\":\"string\",\"const\":\"rulepack/v1\"}"`
	Id              string               `json:"id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Version         string               `json:"version" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Tenant_id       string               `json:"tenant_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Effective_from  string               `json:"effective_from" openapi:"{\"type\":\"string\"}"`
	Effective_until string               `json:"effective_until" openapi:"{\"type\":\"string\"}"`
	Rules           []any                `json:"rules" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\"}"`
	Fixture_suite   RulePackFixtureSuite `json:"fixture_suite,omitempty" openapi:"{\"$ref\":\"#/components/schemas/RulePackFixtureSuite\"}"`
}

type RulePackManifestSnapshot struct {
	Schema_version  string               `json:"schema_version" openapi:"{\"type\":\"string\",\"const\":\"rulepack/v1\"}"`
	Id              string               `json:"id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Version         string               `json:"version" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Tenant_id       string               `json:"tenant_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Effective_from  string               `json:"effective_from" openapi:"{\"type\":\"string\"}"`
	Effective_until string               `json:"effective_until" openapi:"{\"type\":\"string\"}"`
	Rules           []any                `json:"rules" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\"}"`
	Fixture_suite   RulePackFixtureSuite `json:"fixture_suite,omitempty" openapi:"{\"$ref\":\"#/components/schemas/RulePackFixtureSuite\"}"`
	Lifecycle       RulePackLifecycle    `json:"lifecycle" openapi:"{\"$ref\":\"#/components/schemas/RulePackLifecycle\"}"`
}

type RulePackReportCitation struct {
	Source_id      string `json:"source_id" openapi:"{\"type\":\"string\"}"`
	Source_version string `json:"source_version" openapi:"{\"type\":\"string\"}"`
	Tenant_id      string `json:"tenant_id" openapi:"{\"type\":\"string\"}"`
	Case_id        string `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Source_digest  string `json:"source_digest" openapi:"{\"type\":\"string\"}"`
	Start          int64  `json:"start" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	End            int64  `json:"end" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Quote          string `json:"quote" openapi:"{\"type\":\"string\"}"`
}

type RulePackReportResult struct {
	Rule_id                 string                   `json:"rule_id" openapi:"{\"type\":\"string\"}"`
	Rule_version            string                   `json:"rule_version" openapi:"{\"type\":\"string\"}"`
	Domain                  string                   `json:"domain" openapi:"{\"type\":\"string\",\"enum\":[\"compliance\",\"commercial\",\"technical\",\"fulfillment\",\"counterparty\"]}"`
	Capability_id           string                   `json:"capability_id" openapi:"{\"type\":\"string\"}"`
	Mandatory               bool                     `json:"mandatory" openapi:"{\"type\":\"boolean\"}"`
	Relation                string                   `json:"relation" openapi:"{\"type\":\"string\",\"enum\":[\"compatible\",\"conflict\",\"insufficient\",\"not_applicable\"]}"`
	Reason_code             string                   `json:"reason_code" openapi:"{\"type\":\"string\"}"`
	Legal_authority_outcome string                   `json:"legal_authority_outcome,omitempty" openapi:"{\"type\":\"string\"}"`
	Legal_authority_reason  string                   `json:"legal_authority_reason,omitempty" openapi:"{\"type\":\"string\"}"`
	Fact_ids                []string                 `json:"fact_ids,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Citations               []RulePackReportCitation `json:"citations,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/RulePackReportCitation\"}"`
}

type RulePackReport struct {
	Pack_id      string                 `json:"pack_id" openapi:"{\"type\":\"string\"}"`
	Pack_version string                 `json:"pack_version" openapi:"{\"type\":\"string\"}"`
	Pack_hash    string                 `json:"pack_hash" openapi:"{\"type\":\"string\"}"`
	Relations    []string               `json:"relations" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\",\"enum\":[\"compatible\",\"conflict\",\"insufficient\",\"not_applicable\"]}"`
	Results      []RulePackReportResult `json:"results" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/RulePackReportResult\"}"`
}

type SystemHealth struct {
	Schema_version string                         `json:"schema_version" openapi:"{\"type\":\"string\",\"const\":\"system-health/v1\"}"`
	Observed_at    string                         `json:"observed_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Mode           string                         `json:"mode" openapi:"{\"type\":\"string\"}"`
	Source         string                         `json:"source" openapi:"{\"type\":\"string\"}"`
	Cluster        any                            `json:"cluster" openapi:"{\"oneOf\":[{\"type\":\"null\"},{\"$ref\":\"#/components/schemas/SystemHealthCluster\"}]}"`
	Services       []SystemHealthServicesItem     `json:"services" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"id\",\"name\",\"category\",\"kind\",\"detail\",\"target\",\"status\",\"depends_on\",\"container\",\"probe\"]}"`
	Architecture   []SystemHealthArchitectureItem `json:"architecture" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"id\",\"name\",\"category\",\"target\",\"observed\",\"state\",\"verification\",\"service_ids\",\"reference\"]}"`
}

type SystemHealthCluster struct {
	Status      string             `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"ready\",\"unavailable\"]}"`
	Namespace   string             `json:"namespace" openapi:"{\"type\":\"string\"}"`
	Observed_at string             `json:"observed_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Detail      string             `json:"detail" openapi:"{\"type\":\"string\"}"`
	Nodes       []SystemHealthNode `json:"nodes" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/SystemHealthNode\"}"`
}

type SystemHealthNode struct {
	Name    string `json:"name" openapi:"{\"type\":\"string\"}"`
	Status  string `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"ready\",\"unavailable\",\"unknown\"]}"`
	Version string `json:"version" openapi:"{\"type\":\"string\"}"`
}

type LLMEndpointView struct {
	Configured   bool     `json:"configured" openapi:"{\"type\":\"boolean\"}"`
	Name         string   `json:"name" openapi:"{\"type\":\"string\"}"`
	Protocol     string   `json:"protocol" openapi:"{\"type\":\"string\",\"enum\":[\"openai-compatible\"]}"`
	Base_url     string   `json:"base_url" openapi:"{\"type\":\"string\"}"`
	Models       []string `json:"models" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Review_model string   `json:"review_model" openapi:"{\"type\":\"string\"}"`
	Ocr_model    string   `json:"ocr_model" openapi:"{\"type\":\"string\"}"`
	Has_api_key  bool     `json:"has_api_key" openapi:"{\"type\":\"boolean\"}"`
	Revision     int64    `json:"revision" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Updated_at   string   `json:"updated_at" openapi:"{\"type\":\"string\"}"`
	Updated_by   string   `json:"updated_by" openapi:"{\"type\":\"string\"}"`
}

type LLMEndpointProbeRequest struct {
	Protocol      string `json:"protocol" openapi:"{\"type\":\"string\",\"enum\":[\"openai-compatible\"]}"`
	Base_url      string `json:"base_url" openapi:"{\"type\":\"string\"}"`
	Api_key       string `json:"api_key,omitempty" openapi:"{\"type\":\"string\",\"description\":\"可选。仅在地址和协议与已保存端点一致时，为空才复用服务端已保存的密钥；不会写入日志或响应。\"}"`
	Clear_api_key bool   `json:"clear_api_key,omitempty" openapi:"{\"type\":\"boolean\",\"description\":\"为 true 时明确不使用已保存的密钥。\"}"`
}

type LLMEndpointProbeResult struct {
	Models     []string `json:"models" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Latency_ms int64    `json:"latency_ms" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
}

type LLMEndpointInput struct {
	Name              string   `json:"name" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":80}"`
	Protocol          string   `json:"protocol" openapi:"{\"type\":\"string\",\"enum\":[\"openai-compatible\"]}"`
	Base_url          string   `json:"base_url" openapi:"{\"type\":\"string\"}"`
	Models            []string `json:"models" openapi:"{\"type\":\"array\",\"minItems\":1,\"maxItems\":512}" openapi_items:"{\"type\":\"string\"}"`
	Review_model      string   `json:"review_model,omitempty" openapi:"{\"type\":\"string\"}"`
	Ocr_model         string   `json:"ocr_model,omitempty" openapi:"{\"type\":\"string\"}"`
	Api_key           string   `json:"api_key,omitempty" openapi:"{\"type\":\"string\",\"description\":\"可选。非空时封存并替换已存密钥；为空且 clear_api_key=false 时保留，但更换 base_url 或 protocol 时必须重新输入或清除。\"}"`
	Clear_api_key     bool     `json:"clear_api_key,omitempty" openapi:"{\"type\":\"boolean\"}"`
	Expected_revision int64    `json:"expected_revision,omitempty" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
}

type LLMModelSelectionInput struct {
	Review_model      string `json:"review_model" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Ocr_model         string `json:"ocr_model" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Expected_revision int64  `json:"expected_revision,omitempty" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
}

type BusinessAgentReviewRulepack struct {
	Id      string `json:"id" openapi:"{\"type\":\"string\"}"`
	Version string `json:"version" openapi:"{\"type\":\"string\"}"`
}

type SettingsModel struct {
	Status string `json:"status" openapi:"{\"type\":\"string\"}"`
	Label  string `json:"label" openapi:"{\"type\":\"string\"}"`
}

type SettingsQueue struct {
	Depth          any `json:"depth" openapi:"{\"anyOf\":[{\"type\":\"integer\",\"minimum\":0},{\"type\":\"null\"}]}"`
	Oldest_wait_ms any `json:"oldest_wait_ms" openapi:"{\"anyOf\":[{\"type\":\"integer\",\"minimum\":0},{\"type\":\"null\"}]}"`
}

type SettingsOperator_audit struct {
	Enabled    bool                                   `json:"enabled" openapi:"{\"type\":\"boolean\"}"`
	Connectors []SettingsOperator_auditConnectorsItem `json:"connectors" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\",\"required\":[\"connector_id\",\"source_system\",\"allowed_objects\"],\"additionalProperties\":false}"`
}

type SettingsExecution struct {
	Total_attempts      int64 `json:"total_attempts" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Running_attempts    int64 `json:"running_attempts" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Completed_attempts  int64 `json:"completed_attempts" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Partial_attempts    int64 `json:"partial_attempts" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Failed_attempts     int64 `json:"failed_attempts" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Cancelled_attempts  int64 `json:"cancelled_attempts" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Model_calls         int64 `json:"model_calls" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Unknown_usage_calls int64 `json:"unknown_usage_calls" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Queue_depth         any   `json:"queue_depth" openapi:"{\"type\":\"null\"}"`
}

type ExecutionUsageKnown_subtotalsAnyof0 struct {
	Input_tokens  any `json:"input_tokens" openapi:"{\"anyOf\":[{\"type\":\"integer\",\"minimum\":0},{\"type\":\"null\"}]}"`
	Output_tokens any `json:"output_tokens" openapi:"{\"anyOf\":[{\"type\":\"integer\",\"minimum\":0},{\"type\":\"null\"}]}"`
	Total_tokens  any `json:"total_tokens" openapi:"{\"anyOf\":[{\"type\":\"integer\",\"minimum\":0},{\"type\":\"null\"}]}"`
}

type RulePackFixtureInputAuthority_gatesItem struct {
	Rule_id           string `json:"rule_id" openapi:"{\"type\":\"string\"}"`
	Source_id         string `json:"source_id" openapi:"{\"type\":\"string\"}"`
	Source_version    string `json:"source_version" openapi:"{\"type\":\"string\"}"`
	Outcome           string `json:"outcome" openapi:"{\"type\":\"string\"}"`
	Reason            string `json:"reason,omitempty" openapi:"{\"type\":\"string\"}"`
	Reference_missing bool   `json:"reference_missing,omitempty" openapi:"{\"type\":\"boolean\"}"`
}

type RulePackFixtureResponseComparison struct {
	Baseline RulePackFixtureRun      `json:"baseline" openapi:"{\"$ref\":\"#/components/schemas/RulePackFixtureRun\"}"`
	Changes  []RulePackFixtureChange `json:"changes" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/RulePackFixtureChange\"}"`
}

type RulePackFixtureRunCasesItem struct {
	Id       string         `json:"id" openapi:"{\"type\":\"string\"}"`
	Title    string         `json:"title" openapi:"{\"type\":\"string\"}"`
	Kind     string         `json:"kind" openapi:"{\"type\":\"string\"}"`
	Passed   bool           `json:"passed" openapi:"{\"type\":\"boolean\"}"`
	Failures []string       `json:"failures" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Report   RulePackReport `json:"report,omitempty" openapi:"{\"$ref\":\"#/components/schemas/RulePackReport\"}"`
}

type AgentKnowledgeSelectionInput struct {
	Business_line string                                     `json:"business_line" openapi:"{\"type\":\"string\"}"`
	Scenario      string                                     `json:"scenario" openapi:"{\"type\":\"string\"}"`
	Contract_type string                                     `json:"contract_type" openapi:"{\"type\":\"string\"}"`
	Gaps          []AgentKnowledgeSelectionInputGapsItem     `json:"gaps" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"gap_id\",\"domain\",\"capability\",\"question\"]}"`
	Evidence      []AgentKnowledgeSelectionInputEvidenceItem `json:"evidence" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"evidence_id\",\"role\",\"sha256\",\"scanned_runes\",\"total_runes\"]}"`
}

type AgentKnowledgeSelectionCandidatesItem struct {
	Knowledge_id             string `json:"knowledge_id" openapi:"{\"type\":\"string\"}"`
	Version_id               string `json:"version_id" openapi:"{\"type\":\"string\"}"`
	Content_sha256           string `json:"content_sha256" openapi:"{\"type\":\"string\"}"`
	Kind                     string `json:"kind" openapi:"{\"type\":\"string\"}"`
	Required                 bool   `json:"required" openapi:"{\"type\":\"boolean\"}"`
	Score                    int64  `json:"score" openapi:"{\"type\":\"integer\"}"`
	Decision                 string `json:"decision" openapi:"{\"type\":\"string\",\"enum\":[\"selected\",\"omitted\"]}"`
	Reason                   string `json:"reason" openapi:"{\"type\":\"string\",\"enum\":[\"required_policy\",\"relevance\",\"no_relevance\",\"planner_budget\",\"acceptance_optional_budget\"]}"`
	Truncated                bool   `json:"truncated" openapi:"{\"type\":\"boolean\"}"`
	Requires_fact_evaluation bool   `json:"requires_fact_evaluation" openapi:"{\"type\":\"boolean\"}"`
}

type AgentKnowledgeSelectionBudget struct {
	Reference_limit             int64 `json:"reference_limit" openapi:"{\"type\":\"integer\"}"`
	Field_bytes                 int64 `json:"field_bytes" openapi:"{\"type\":\"integer\"}"`
	Evidence_runes_per_document int64 `json:"evidence_runes_per_document" openapi:"{\"type\":\"integer\"}"`
	Required_count              int64 `json:"required_count" openapi:"{\"type\":\"integer\"}"`
	Optional_candidates         int64 `json:"optional_candidates" openapi:"{\"type\":\"integer\"}"`
	Optional_selected           int64 `json:"optional_selected" openapi:"{\"type\":\"integer\"}"`
	Optional_omitted            int64 `json:"optional_omitted" openapi:"{\"type\":\"integer\"}"`
	Acceptance_omitted          int64 `json:"acceptance_omitted" openapi:"{\"type\":\"integer\"}"`
	Acceptance_truncated        bool  `json:"acceptance_truncated" openapi:"{\"type\":\"boolean\",\"description\":\"当 acceptance_omitted 大于零时为 true。\"}"`
	Content_bytes_limit         int64 `json:"content_bytes_limit" openapi:"{\"type\":\"integer\"}"`
	Content_bytes_used          int64 `json:"content_bytes_used" openapi:"{\"type\":\"integer\"}"`
	Read_calls_limit            int64 `json:"read_calls_limit" openapi:"{\"type\":\"integer\"}"`
	Read_max_runes              int64 `json:"read_max_runes" openapi:"{\"type\":\"integer\"}"`
	Read_max_bytes              int64 `json:"read_max_bytes" openapi:"{\"type\":\"integer\"}"`
	Prior_read_calls            int64 `json:"prior_read_calls" openapi:"{\"type\":\"integer\"}"`
	Prior_read_reserved_bytes   int64 `json:"prior_read_reserved_bytes" openapi:"{\"type\":\"integer\"}"`
}

type AgentKnowledgeSelectionPlanner_roundsItem struct {
	Round                      int64                   `json:"round" openapi:"{\"type\":\"integer\"}"`
	References_provided        []GovernedKnowledgeRef  `json:"references_provided" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeRef\"}"`
	Read_observations_provided []KnowledgeReadIdentity `json:"read_observations_provided" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/KnowledgeReadIdentity\"}"`
	Outcome                    string                  `json:"outcome" openapi:"{\"type\":\"string\",\"enum\":[\"returned\",\"failed\"]}"`
}

type SystemHealthServicesItem struct {
	Id         string   `json:"id" openapi:"{\"type\":\"string\"}"`
	Name       string   `json:"name" openapi:"{\"type\":\"string\"}"`
	Category   string   `json:"category" openapi:"{\"type\":\"string\"}"`
	Kind       string   `json:"kind" openapi:"{\"type\":\"string\"}"`
	Detail     string   `json:"detail" openapi:"{\"type\":\"string\"}"`
	Target     string   `json:"target" openapi:"{\"type\":\"string\"}"`
	Status     string   `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"ready\",\"unavailable\",\"unknown\",\"unconfigured\",\"stopped\",\"starting\",\"completed\"]}"`
	Depends_on []string `json:"depends_on" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Container  any      `json:"container" openapi:"{\"oneOf\":[{\"type\":\"null\"},{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"id\",\"name\",\"image\",\"state\",\"health\",\"started_at\",\"restarts\"],\"properties\":{\"id\":{\"type\":\"string\"},\"name\":{\"type\":\"string\"},\"image\":{\"type\":\"string\"},\"state\":{\"type\":\"string\"},\"health\":{\"type\":\"string\"},\"started_at\":{\"type\":\"string\"},\"restarts\":{\"type\":\"integer\",\"minimum\":0}}}]}"`
	Probe      any      `json:"probe" openapi:"{\"oneOf\":[{\"type\":\"null\"},{\"type\":\"object\",\"required\":[\"kind\",\"status\",\"duration_ms\"],\"properties\":{\"kind\":{\"type\":\"string\"},\"status\":{\"type\":\"string\"},\"duration_ms\":{\"type\":\"integer\",\"minimum\":0}}}]}"`
}

type SystemHealthArchitectureItem struct {
	Id           string   `json:"id" openapi:"{\"type\":\"string\"}"`
	Name         string   `json:"name" openapi:"{\"type\":\"string\"}"`
	Category     string   `json:"category" openapi:"{\"type\":\"string\",\"enum\":[\"platform\",\"storage\",\"messaging\",\"identity\",\"observability\",\"application\"]}"`
	Target       string   `json:"target" openapi:"{\"type\":\"string\"}"`
	Observed     string   `json:"observed" openapi:"{\"type\":\"string\"}"`
	State        string   `json:"state" openapi:"{\"type\":\"string\",\"enum\":[\"observed\",\"not_connected\"]}"`
	Verification string   `json:"verification" openapi:"{\"type\":\"string\",\"const\":\"NOT_RUN\"}"`
	Service_ids  []string `json:"service_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Reference    string   `json:"reference" openapi:"{\"type\":\"string\",\"format\":\"uri\"}"`
}

type SettingsOperator_auditConnectorsItem struct {
	Connector_id    string   `json:"connector_id" openapi:"{\"type\":\"string\"}"`
	Source_system   any      `json:"source_system" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Allowed_objects []string `json:"allowed_objects" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
}

type AgentKnowledgeSelectionInputGapsItem struct {
	Gap_id     string `json:"gap_id" openapi:"{\"type\":\"string\"}"`
	Domain     string `json:"domain" openapi:"{\"type\":\"string\"}"`
	Capability string `json:"capability" openapi:"{\"type\":\"string\"}"`
	Question   string `json:"question" openapi:"{\"type\":\"string\"}"`
}

type AgentKnowledgeSelectionInputEvidenceItem struct {
	Evidence_id   string `json:"evidence_id" openapi:"{\"type\":\"string\"}"`
	Role          string `json:"role" openapi:"{\"type\":\"string\"}"`
	Sha256        string `json:"sha256" openapi:"{\"type\":\"string\"}"`
	Scanned_runes int64  `json:"scanned_runes" openapi:"{\"type\":\"integer\"}"`
	Total_runes   int64  `json:"total_runes" openapi:"{\"type\":\"integer\"}"`
}

type SystemHealthServicesItemContainerOneof1 struct {
	Id         string `json:"id" openapi:"{\"type\":\"string\"}"`
	Name       string `json:"name" openapi:"{\"type\":\"string\"}"`
	Image      string `json:"image" openapi:"{\"type\":\"string\"}"`
	State      string `json:"state" openapi:"{\"type\":\"string\"}"`
	Health     string `json:"health" openapi:"{\"type\":\"string\"}"`
	Started_at string `json:"started_at" openapi:"{\"type\":\"string\"}"`
	Restarts   int64  `json:"restarts" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
}

type SystemHealthServicesItemProbeOneof1 struct {
	Kind        string `json:"kind" openapi:"{\"type\":\"string\"}"`
	Status      string `json:"status" openapi:"{\"type\":\"string\"}"`
	Duration_ms int64  `json:"duration_ms" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
}
