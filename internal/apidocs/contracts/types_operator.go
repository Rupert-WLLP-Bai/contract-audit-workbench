// File metadata (manifest mirror):
// Purpose: Defines HTTP wire schemas for operator evidence collection, service objects, evidence requests, intake, manual findings, and rule shadow samples.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package contracts

type ManualSigningComparison struct {
	Confirmed              bool   `json:"confirmed" openapi:"{\"type\":\"boolean\",\"const\":true}"`
	Signed_material_digest string `json:"signed_material_digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[a-f0-9]{64}$\"}"`
	Contract_revision_id   string `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Scope                  string `json:"scope" openapi:"{\"type\":\"string\",\"const\":\"all_structured_business_fields_and_restricted_fields\"}"`
}

type DirectoryStatusSnapshot struct {
	Revision                       string `json:"revision" openapi:"{\"type\":\"string\"}"`
	Last_good_revision             string `json:"last_good_revision" openapi:"{\"type\":\"string\"}"`
	Checked_at                     string `json:"checked_at" openapi:"{\"type\":\"string\"}"`
	Loaded_at                      string `json:"loaded_at" openapi:"{\"type\":\"string\"}"`
	Refresh_error_code             string `json:"refresh_error_code" openapi:"{\"type\":\"string\"}"`
	Mode                           string `json:"mode" openapi:"{\"type\":\"string\",\"enum\":[\"local_demo\",\"enterprise\"]}"`
	State                          string `json:"state" openapi:"{\"type\":\"string\",\"enum\":[\"local_demo\",\"ready\",\"unavailable\"]}"`
	Local_verification_interval_ms int64  `json:"local_verification_interval_ms" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
}

type IntakeRequestIdentity struct {
	Title         string `json:"title" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":120}"`
	Contract_type string `json:"contract_type" openapi:"{\"type\":\"string\"}"`
	Business_line string `json:"business_line" openapi:"{\"type\":\"string\"}"`
	Scenario      string `json:"scenario" openapi:"{\"type\":\"string\"}"`
	File_name     string `json:"file_name" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	File_size     int64  `json:"file_size" openapi:"{\"type\":\"integer\",\"minimum\":0,\"maximum\":33554432}"`
	Media_type    string `json:"media_type" openapi:"{\"type\":\"string\",\"description\":\"原请求规范化后的媒体类型，续办时保持原值。\"}"`
	File_sha256   string `json:"file_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[a-f0-9]{64}$\"}"`
}

type PendingIntake struct {
	Operation_id string `json:"operation_id" openapi:"{\"type\":\"string\"}"`
	Case_id      string `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Title        string `json:"title" openapi:"{\"type\":\"string\"}"`
	State        any    `json:"state" openapi:"{\"const\":\"upload_pending\"}"`
	File_name    string `json:"file_name" openapi:"{\"type\":\"string\",\"description\":\"历史缺失请求标识时为空字符串。\"}"`
	File_size    any    `json:"file_size" openapi:"{\"type\":[\"integer\",\"null\"],\"minimum\":0,\"maximum\":33554432}"`
	Created_at   string `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Updated_at   string `json:"updated_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Error_code   string `json:"error_code" openapi:"{\"type\":\"string\"}"`
	Can_resume   bool   `json:"can_resume" openapi:"{\"type\":\"boolean\"}"`
	Can_archive  bool   `json:"can_archive" openapi:"{\"type\":\"boolean\"}"`
	Reason_code  string `json:"reason_code" openapi:"{\"type\":\"string\",\"enum\":[\"\",\"legacy_request_unavailable\",\"request_identity_invalid\",\"forbidden\",\"read_only\",\"case_not_writable\",\"completed\",\"archived\"]}"`
}

type PendingIntakesPage struct {
	Items       []PendingIntake `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/PendingIntake\"}"`
	Next_cursor any             `json:"next_cursor" openapi:"{\"type\":[\"string\",\"null\"]}"`
}

type IntakeContinuation struct {
	Operation_id    string `json:"operation_id" openapi:"{\"type\":\"string\"}"`
	Case_id         string `json:"case_id" openapi:"{\"type\":\"string\"}"`
	State           string `json:"state" openapi:"{\"type\":\"string\",\"enum\":[\"upload_pending\",\"completed\"]}"`
	Request         any    `json:"request" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/IntakeRequestIdentity\"},{\"type\":\"null\"}]}"`
	Idempotency_key any    `json:"idempotency_key" openapi:"{\"type\":[\"string\",\"null\"],\"minLength\":1,\"maxLength\":200,\"description\":\"只在原操作人可以继续上传时返回。\"}"`
	Can_resume      bool   `json:"can_resume" openapi:"{\"type\":\"boolean\"}"`
	Can_archive     bool   `json:"can_archive" openapi:"{\"type\":\"boolean\"}"`
	Reason_code     string `json:"reason_code" openapi:"{\"type\":\"string\",\"enum\":[\"\",\"legacy_request_unavailable\",\"request_identity_invalid\",\"forbidden\",\"read_only\",\"case_not_writable\",\"completed\",\"archived\"]}"`
}

type IntakeArchiveResult struct {
	Operation_id string `json:"operation_id" openapi:"{\"type\":\"string\"}"`
	Case_id      string `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Archived_at  string `json:"archived_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type IntakeOperation struct {
	Operation_id     string `json:"operation_id" openapi:"{\"type\":\"string\"}"`
	Case_id          string `json:"case_id" openapi:"{\"type\":\"string\"}"`
	State            string `json:"state" openapi:"{\"type\":\"string\",\"enum\":[\"upload_pending\",\"completed\"]}"`
	Material_id      string `json:"material_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Material_version int64  `json:"material_version,omitempty" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Document_id      string `json:"document_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Retryable        bool   `json:"retryable" openapi:"{\"type\":\"boolean\"}"`
	Error_code       string `json:"error_code,omitempty" openapi:"{\"type\":\"string\",\"enum\":[\"document_upload_unavailable\"]}"`
}

type IntakeCreateRequest struct {
	Title         string `json:"title" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":120,\"description\":\"服务端去除首尾空白后按 Unicode 码点计数。\"}"`
	Contract_type string `json:"contract_type" openapi:"{\"type\":\"string\",\"enum\":[\"procurement_ict\",\"network_engineering\",\"service\",\"unspecified\"]}"`
	Business_line string `json:"business_line,omitempty" openapi:"{\"type\":\"string\",\"enum\":[\"ENT\",\"unspecified\"],\"description\":\"与 scenario 同时提供；两者均省略时记录为 unspecified。\"}"`
	Scenario      string `json:"scenario,omitempty" openapi:"{\"type\":\"string\",\"enum\":[\"telecom_dedicated_line\",\"cloud_services\",\"unspecified\"],\"description\":\"ENT 支持 telecom_dedicated_line 或 cloud_services；云服务使用 service 合同类型。\"}"`
	File          string `json:"file" openapi:"{\"type\":\"string\",\"format\":\"binary\",\"description\":\"一份初始主合同，最大 32 MiB；完整 multipart 请求上限 33 MiB。\"}"`
	Intent        any    `json:"intent,omitempty" openapi:"{\"const\":\"add\",\"description\":\"服务端固定为新增，不接受其他意图。\"}"`
	Role          any    `json:"role,omitempty" openapi:"{\"const\":\"draft_contract\",\"description\":\"服务端固定材料角色。\"}"`
	Purpose       any    `json:"purpose,omitempty" openapi:"{\"const\":\"primary_contract\",\"description\":\"服务端固定主合同用途。\"}"`
}

type ManualFindingEvidence struct {
	Document_id        string `json:"document_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Parsed_document_id string `json:"parsed_document_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Normalized_digest  string `json:"normalized_digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Start              int64  `json:"start" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	End                int64  `json:"end" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Quote              string `json:"quote" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":4096}"`
}

type ManualFindingEvidenceInput struct {
	Document_id        string `json:"document_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Parsed_document_id string `json:"parsed_document_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Normalized_digest  string `json:"normalized_digest,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Start              int64  `json:"start" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	End                int64  `json:"end" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Quote              string `json:"quote" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":4096}"`
}

type ManualFindingRequest struct {
	Claim           string                     `json:"claim" openapi:"{\"type\":\"string\",\"minLength\":2,\"maxLength\":1000}"`
	Severity        string                     `json:"severity" openapi:"{\"type\":\"string\",\"enum\":[\"high\",\"medium\",\"low\",\"info\"]}"`
	Evidence        ManualFindingEvidenceInput `json:"evidence" openapi:"{\"$ref\":\"#/components/schemas/ManualFindingEvidenceInput\"}"`
	Idempotency_key string                     `json:"idempotency_key,omitempty" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":80}"`
}

type ManualFinding struct {
	Id         string                `json:"id" openapi:"{\"type\":\"string\"}"`
	Case_id    string                `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Run_id     string                `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Attempt_id string                `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Actor_id   string                `json:"actor_id" openapi:"{\"type\":\"string\"}"`
	Actor_name string                `json:"actor_name" openapi:"{\"type\":\"string\"}"`
	Claim      string                `json:"claim" openapi:"{\"type\":\"string\"}"`
	Severity   string                `json:"severity" openapi:"{\"type\":\"string\",\"enum\":[\"high\",\"medium\",\"low\",\"info\"]}"`
	Evidence   ManualFindingEvidence `json:"evidence" openapi:"{\"$ref\":\"#/components/schemas/ManualFindingEvidence\"}"`
	Created_at string                `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type RuleShadowSampleRef struct {
	Case_id    string `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Run_id     string `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Attempt_id string `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
}

type RuleShadowSampleOption struct {
	Case_id     string `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Run_id      string `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Attempt_id  string `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Finished_at string `json:"finished_at" openapi:"{\"type\":\"string\"}"`
	State       string `json:"state" openapi:"{\"type\":\"string\"}"`
}

type RuleShadowChange struct {
	Rule_id            string `json:"rule_id" openapi:"{\"type\":\"string\"}"`
	Kind               string `json:"kind" openapi:"{\"type\":\"string\",\"enum\":[\"changed\",\"removed\",\"unavailable\"]}"`
	Base_relation      string `json:"base_relation" openapi:"{\"type\":\"string\"}"`
	Candidate_relation string `json:"candidate_relation" openapi:"{\"type\":\"string\"}"`
	Base_reason        string `json:"base_reason" openapi:"{\"type\":\"string\"}"`
	Candidate_reason   string `json:"candidate_reason" openapi:"{\"type\":\"string\"}"`
	Detail             string `json:"detail" openapi:"{\"type\":\"string\"}"`
}

type RuleShadowSampleResult struct {
	Case_id                   string             `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Run_id                    string             `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Attempt_id                string             `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Case_authorized           bool               `json:"case_authorized" openapi:"{\"type\":\"boolean\"}"`
	Status                    string             `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"completed\",\"partial\",\"failed\"]}"`
	Error_code                string             `json:"error_code" openapi:"{\"type\":\"string\"}"`
	Message                   string             `json:"message" openapi:"{\"type\":\"string\"}"`
	Input_sha256              string             `json:"input_sha256" openapi:"{\"type\":\"string\"}"`
	Output_sha256             string             `json:"output_sha256" openapi:"{\"type\":\"string\"}"`
	Knowledge_sha256          string             `json:"knowledge_sha256" openapi:"{\"type\":\"string\"}"`
	Rule_request_sha256       string             `json:"rule_request_sha256" openapi:"{\"type\":\"string\"}"`
	Extractor_ref             string             `json:"extractor_ref" openapi:"{\"type\":\"string\"}"`
	Base_pack_id              string             `json:"base_pack_id" openapi:"{\"type\":\"string\"}"`
	Base_pack_version         string             `json:"base_pack_version" openapi:"{\"type\":\"string\"}"`
	Base_pack_sha256          string             `json:"base_pack_sha256" openapi:"{\"type\":\"string\"}"`
	Base_pack_snapshot_sha256 string             `json:"base_pack_snapshot_sha256" openapi:"{\"type\":\"string\"}"`
	Changes                   []RuleShadowChange `json:"changes" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/RuleShadowChange\"}"`
}

type RuleShadowEnvelope struct {
	Report_sha256 string                   `json:"report_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Report        RuleShadowEnvelopeReport `json:"report" openapi:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"schema_version\",\"id\",\"created_at\",\"created_by\",\"candidate\",\"samples\",\"completed\",\"partial\",\"failed\"]}"`
}

type OperatorCollectionJob struct {
	Collection_id   string  `json:"collection_id" openapi:"{\"type\":\"string\"}"`
	Case_id         string  `json:"case_id" openapi:"{\"type\":\"string\"}"`
	State           string  `json:"state" openapi:"{\"type\":\"string\",\"enum\":[\"in_progress\",\"retryable\",\"completed\"]}"`
	Retry_after     *string `json:"retry_after,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date-time\",\"nullable\":true}"`
	Snapshot_set_id *string `json:"snapshot_set_id,omitempty" openapi:"{\"type\":\"string\",\"nullable\":true}"`
	Snapshot_set    any     `json:"snapshot_set,omitempty" openapi:"{\"type\":\"object\",\"nullable\":true,\"description\":\"completed时返回的不可变外部快照集\"}"`
}

type OperatorTemporalProof any

type OperatorObservation struct {
	Schema_version         string                `json:"schema_version" openapi:"{\"type\":\"string\"}"`
	Snapshot_id            string                `json:"snapshot_id" openapi:"{\"type\":\"string\"}"`
	Tenant_id              string                `json:"tenant_id" openapi:"{\"type\":\"string\"}"`
	Case_id                string                `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Connector_id           string                `json:"connector_id" openapi:"{\"type\":\"string\"}"`
	Source_system          string                `json:"source_system" openapi:"{\"type\":\"string\"}"`
	Object_binding_version string                `json:"object_binding_version" openapi:"{\"type\":\"string\"}"`
	External_object_id     string                `json:"external_object_id" openapi:"{\"type\":\"string\"}"`
	Record_id              string                `json:"record_id" openapi:"{\"type\":\"string\"}"`
	Record_version         *string               `json:"record_version" openapi:"{\"type\":\"string\",\"nullable\":true}"`
	Observed_at            string                `json:"observed_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Source_updated_at      *string               `json:"source_updated_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\",\"nullable\":true}"`
	Effective_from         string                `json:"effective_from" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Effective_until        string                `json:"effective_until" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Availability           string                `json:"availability" openapi:"{\"type\":\"string\",\"enum\":[\"available\",\"unavailable\",\"stale\",\"rejected\"]}"`
	Reason_code            string                `json:"reason_code" openapi:"{\"type\":\"string\"}"`
	Payload_ref            *string               `json:"payload_ref" openapi:"{\"type\":\"string\",\"nullable\":true}"`
	Fields                 []any                 `json:"fields" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"object\"}"`
	Data_class             string                `json:"data_class" openapi:"{\"type\":\"string\",\"enum\":[\"synthetic\"]}"`
	Temporal_proof         OperatorTemporalProof `json:"temporal_proof,omitempty" openapi:"{\"$ref\":\"#/components/schemas/OperatorTemporalProof\"}"`
}

type OperatorSnapshotSet struct {
	Case_id            string                `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Snapshot_set_id    string                `json:"snapshot_set_id" openapi:"{\"type\":\"string\"}"`
	Binding_version    string                `json:"binding_version" openapi:"{\"type\":\"string\"}"`
	Connector_id       string                `json:"connector_id" openapi:"{\"type\":\"string\"}"`
	External_object_id string                `json:"external_object_id" openapi:"{\"type\":\"string\"}"`
	Source_system      string                `json:"source_system" openapi:"{\"type\":\"string\"}"`
	Business_at        string                `json:"business_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Status             string                `json:"status" openapi:"{\"type\":\"string\"}"`
	Reason_code        string                `json:"reason_code" openapi:"{\"type\":\"string\"}"`
	Collected_by       string                `json:"collected_by" openapi:"{\"type\":\"string\"}"`
	Collected_at       string                `json:"collected_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Observations       []OperatorObservation `json:"observations" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/OperatorObservation\"}"`
}

type OperatorCollectionResponse struct {
	Job_id             string              `json:"job_id" openapi:"{\"type\":\"string\"}"`
	Collection_id      string              `json:"collection_id" openapi:"{\"type\":\"string\"}"`
	Snapshot_set_id    string              `json:"snapshot_set_id" openapi:"{\"type\":\"string\"}"`
	State              string              `json:"state" openapi:"{\"type\":\"string\"}"`
	Connector_id       string              `json:"connector_id" openapi:"{\"type\":\"string\"}"`
	External_object_id string              `json:"external_object_id" openapi:"{\"type\":\"string\"}"`
	Accepted_at        string              `json:"accepted_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Snapshot_set       OperatorSnapshotSet `json:"snapshot_set" openapi:"{\"$ref\":\"#/components/schemas/OperatorSnapshotSet\"}"`
}

type OperatorSnapshotList struct {
	Items []any                 `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"allOf\":[{\"$ref\":\"#/components/schemas/OperatorObservation\"},{\"type\":\"object\",\"required\":[\"snapshot_set_id\"],\"properties\":{\"snapshot_set_id\":{\"type\":\"string\"}}}]}"`
	Sets  []OperatorSnapshotSet `json:"sets" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/OperatorSnapshotSet\"}"`
}

type OperatorEvaluation struct {
	Evaluation_id          string                     `json:"evaluation_id" openapi:"{\"type\":\"string\"}"`
	Pack                   OperatorEvaluationPack     `json:"pack" openapi:"{\"type\":\"object\",\"required\":[\"id\",\"version\"]}"`
	Source_review_id       string                     `json:"source_review_id" openapi:"{\"type\":\"string\"}"`
	Source_attempt_id      string                     `json:"source_attempt_id" openapi:"{\"type\":\"string\"}"`
	Contract_version       string                     `json:"contract_version" openapi:"{\"type\":\"string\"}"`
	Rule_pack_version      string                     `json:"rule_pack_version" openapi:"{\"type\":\"string\"}"`
	Object_binding_version string                     `json:"object_binding_version" openapi:"{\"type\":\"string\"}"`
	Snapshot_set_id        string                     `json:"snapshot_set_id" openapi:"{\"type\":\"string\"}"`
	Business_at            string                     `json:"business_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Evidence_cutoff_at     string                     `json:"evidence_cutoff_at,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Machine_status         string                     `json:"machine_status" openapi:"{\"type\":\"string\"}"`
	Checks                 []any                      `json:"checks" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\"}"`
	Contract_facts         []any                      `json:"contract_facts" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\"}"`
	Scope                  OperatorEvaluationScope    `json:"scope,omitempty" openapi:"{\"$ref\":\"#/components/schemas/OperatorEvaluationScope\"}"`
	Coverage               OperatorEvaluationCoverage `json:"coverage,omitempty" openapi:"{\"$ref\":\"#/components/schemas/OperatorEvaluationCoverage\"}"`
	Objects                []OperatorEvaluationObject `json:"objects,omitempty" openapi:"{\"type\":\"array\",\"maxItems\":100}" openapi_items:"{\"$ref\":\"#/components/schemas/OperatorEvaluationObject\"}"`
	Data_class             string                     `json:"data_class" openapi:"{\"type\":\"string\"}"`
	Created_at             string                     `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type OperatorEvaluationScope struct {
	Kind               string   `json:"kind" openapi:"{\"type\":\"string\",\"enum\":[\"whole_case\",\"explicit_subset\"]}"`
	Service_object_ids []string `json:"service_object_ids,omitempty" openapi:"{\"type\":\"array\",\"minItems\":1,\"maxItems\":100,\"uniqueItems\":true}" openapi_items:"{\"type\":\"string\"}"`
}

type OperatorEvaluationCoverage struct {
	Scope_kind         string `json:"scope_kind" openapi:"{\"type\":\"string\"}"`
	Candidate_count    int64  `json:"candidate_count" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Evaluated_count    int64  `json:"evaluated_count" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Unresolved_count   int64  `json:"unresolved_count" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Insufficient_count int64  `json:"insufficient_count" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Status             string `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"complete\",\"partial\"]}"`
	Reason_code        string `json:"reason_code,omitempty" openapi:"{\"type\":\"string\"}"`
}

type OperatorEvaluationObject struct {
	Object_ref             string                          `json:"object_ref" openapi:"{\"type\":\"string\"}"`
	Source                 *OperatorEvaluationObjectSource `json:"source" openapi:"{\"type\":\"object\",\"nullable\":true}"`
	Service_object_id      *string                         `json:"service_object_id" openapi:"{\"type\":\"string\",\"nullable\":true}"`
	Object_version         *int64                          `json:"object_version" openapi:"{\"type\":\"integer\",\"nullable\":true}"`
	Association_version    *int64                          `json:"association_version" openapi:"{\"type\":\"integer\",\"nullable\":true}"`
	Association_run_id     string                          `json:"association_run_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Association_attempt_id string                          `json:"association_attempt_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Mapping_id             *string                         `json:"mapping_id" openapi:"{\"type\":\"string\",\"nullable\":true}"`
	Mapping_version        *int64                          `json:"mapping_version" openapi:"{\"type\":\"integer\",\"nullable\":true}"`
	Binding_version        *string                         `json:"binding_version" openapi:"{\"type\":\"string\",\"nullable\":true}"`
	Snapshot_set_id        *string                         `json:"snapshot_set_id" openapi:"{\"type\":\"string\",\"nullable\":true}"`
	Snapshot_collected_at  string                          `json:"snapshot_collected_at,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Status                 string                          `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"evaluated\",\"unresolved\",\"insufficient\",\"not_applicable\"]}"`
	Reason_code            string                          `json:"reason_code" openapi:"{\"type\":\"string\"}"`
	Facts_sha256           string                          `json:"facts_sha256,omitempty" openapi:"{\"type\":\"string\"}"`
	Fact_refs              []ServiceObjectFactRef          `json:"fact_refs" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ServiceObjectFactRef\"}"`
	Facts                  []any                           `json:"facts" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\"}"`
	Checks                 []any                           `json:"checks" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\"}"`
}

type EvidenceRequestCreate struct {
	Case_id                string `json:"case_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Task_id                string `json:"task_id" openapi:"{\"type\":\"string\"}"`
	Task_version           int64  `json:"task_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Source_run_id          string `json:"source_run_id" openapi:"{\"type\":\"string\"}"`
	Source_attempt_id      string `json:"source_attempt_id" openapi:"{\"type\":\"string\"}"`
	Source_evaluation_id   string `json:"source_evaluation_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Source_gap_id          string `json:"source_gap_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Question               string `json:"question" openapi:"{\"type\":\"string\"}"`
	Material_role          string `json:"material_role,omitempty" openapi:"{\"type\":\"string\"}"`
	Verification_condition string `json:"verification_condition" openapi:"{\"type\":\"string\",\"enum\":[\"compatible\",\"conflict\",\"resolved\"]}"`
	Idempotency_key        string `json:"idempotency_key,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":80}"`
}

type EvidenceReceiptCreate struct {
	Case_id          string `json:"case_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Request_id       string `json:"request_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Document_id      string `json:"document_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Answer           string `json:"answer,omitempty" openapi:"{\"type\":\"string\"}"`
	Expected_version int64  `json:"expected_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Idempotency_key  string `json:"idempotency_key,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":80}"`
}

type EvidenceRequestVerify struct {
	Case_id          string                  `json:"case_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Request_id       string                  `json:"request_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Receipt_id       string                  `json:"receipt_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Run_id           string                  `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Attempt_id       string                  `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Evaluation_id    string                  `json:"evaluation_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Gap_id           string                  `json:"gap_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Evidence         []ExperienceEvidenceRef `json:"evidence" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ExperienceEvidenceRef\"}"`
	Reason           string                  `json:"reason" openapi:"{\"type\":\"string\"}"`
	Expected_version int64                   `json:"expected_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Idempotency_key  string                  `json:"idempotency_key,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":80}"`
}

type EvidenceSourceEvaluation struct {
	Id            string   `json:"id" openapi:"{\"type\":\"string\"}"`
	Run_id        string   `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Attempt_id    string   `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Case_id       string   `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Domain        string   `json:"domain" openapi:"{\"type\":\"string\"}"`
	Rule_id       string   `json:"rule_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Rule_version  string   `json:"rule_version" openapi:"{\"type\":\"string\"}"`
	Capability_id string   `json:"capability_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Mandatory     bool     `json:"mandatory,omitempty" openapi:"{\"type\":\"boolean\"}"`
	Relation      string   `json:"relation" openapi:"{\"type\":\"string\"}"`
	Reason_code   string   `json:"reason_code,omitempty" openapi:"{\"type\":\"string\"}"`
	Reason        string   `json:"reason" openapi:"{\"type\":\"string\"}"`
	Fact_ids      []string `json:"fact_ids,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Object_refs   []string `json:"object_refs,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Finding_id    string   `json:"finding_id,omitempty" openapi:"{\"type\":\"string\"}"`
}

type EvidenceSourceGap struct {
	Gap_id        string   `json:"gap_id" openapi:"{\"type\":\"string\"}"`
	Domain        string   `json:"domain" openapi:"{\"type\":\"string\"}"`
	Capability_id string   `json:"capability_id" openapi:"{\"type\":\"string\"}"`
	Mandatory     bool     `json:"mandatory,omitempty" openapi:"{\"type\":\"boolean\"}"`
	Status        string   `json:"status" openapi:"{\"type\":\"string\"}"`
	Reason_code   string   `json:"reason_code" openapi:"{\"type\":\"string\"}"`
	Evidence_ids  []string `json:"evidence_ids" openapi:"{\"type\":[\"array\",\"null\"]}" openapi_items:"{\"type\":\"string\"}"`
}

type EvidenceRequestVerification struct {
	Run_id        string                   `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Attempt_id    string                   `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Evaluation_id string                   `json:"evaluation_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Relation      string                   `json:"relation,omitempty" openapi:"{\"type\":\"string\"}"`
	Gap_id        string                   `json:"gap_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Gap_status    string                   `json:"gap_status,omitempty" openapi:"{\"type\":\"string\"}"`
	Receipt_id    string                   `json:"receipt_id" openapi:"{\"type\":\"string\"}"`
	Evidence      []ExperienceEvidenceView `json:"evidence" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ExperienceEvidenceView\"}"`
	Reason        string                   `json:"reason" openapi:"{\"type\":\"string\"}"`
	Verified_by   string                   `json:"verified_by" openapi:"{\"type\":\"string\"}"`
	Verified_at   string                   `json:"verified_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type EvidenceRequest struct {
	Id                     string                      `json:"id" openapi:"{\"type\":\"string\"}"`
	Case_id                string                      `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Task_id                string                      `json:"task_id" openapi:"{\"type\":\"string\"}"`
	Task_version           int64                       `json:"task_version" openapi:"{\"type\":\"integer\"}"`
	Assignee_id            string                      `json:"assignee_id" openapi:"{\"type\":\"string\"}"`
	Due_at                 string                      `json:"due_at" openapi:"{\"type\":\"string\"}"`
	Source_run_id          string                      `json:"source_run_id" openapi:"{\"type\":\"string\"}"`
	Source_attempt_id      string                      `json:"source_attempt_id" openapi:"{\"type\":\"string\"}"`
	Source_evaluation      EvidenceSourceEvaluation    `json:"source_evaluation,omitempty" openapi:"{\"$ref\":\"#/components/schemas/EvidenceSourceEvaluation\"}"`
	Source_gap             EvidenceSourceGap           `json:"source_gap,omitempty" openapi:"{\"$ref\":\"#/components/schemas/EvidenceSourceGap\"}"`
	Question               string                      `json:"question" openapi:"{\"type\":\"string\"}"`
	Material_role          string                      `json:"material_role,omitempty" openapi:"{\"type\":\"string\"}"`
	Verification_condition string                      `json:"verification_condition" openapi:"{\"type\":\"string\"}"`
	Status                 string                      `json:"status" openapi:"{\"type\":\"string\"}"`
	Version                int64                       `json:"version" openapi:"{\"type\":\"integer\"}"`
	Created_by             string                      `json:"created_by" openapi:"{\"type\":\"string\"}"`
	Created_at             string                      `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Updated_at             string                      `json:"updated_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Verification           EvidenceRequestVerification `json:"verification,omitempty" openapi:"{\"$ref\":\"#/components/schemas/EvidenceRequestVerification\"}"`
}

type EvidenceRequestList struct {
	Items []EvidenceRequest `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/EvidenceRequest\"}"`
}

type EvidenceReceipt struct {
	Id           string `json:"id" openapi:"{\"type\":\"string\"}"`
	Request_id   string `json:"request_id" openapi:"{\"type\":\"string\"}"`
	Case_id      string `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Document_id  string `json:"document_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Answer       string `json:"answer,omitempty" openapi:"{\"type\":\"string\"}"`
	Submitted_by string `json:"submitted_by" openapi:"{\"type\":\"string\"}"`
	Created_at   string `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type EvidenceReceiptResult struct {
	Request EvidenceRequest `json:"request" openapi:"{\"$ref\":\"#/components/schemas/EvidenceRequest\"}"`
	Receipt EvidenceReceipt `json:"receipt" openapi:"{\"$ref\":\"#/components/schemas/EvidenceReceipt\"}"`
}

type EvidenceRequestEvent struct {
	Type        string          `json:"type" openapi:"{\"type\":\"string\"}"`
	Actor_id    string          `json:"actor_id" openapi:"{\"type\":\"string\"}"`
	Occurred_at string          `json:"occurred_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Request     EvidenceRequest `json:"request" openapi:"{\"$ref\":\"#/components/schemas/EvidenceRequest\"}"`
	Receipt     EvidenceReceipt `json:"receipt,omitempty" openapi:"{\"$ref\":\"#/components/schemas/EvidenceReceipt\"}"`
}

type EvidenceRequestHistory struct {
	Items []EvidenceRequestEvent `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/EvidenceRequestEvent\"}"`
}

type ServiceObjectCreateRequest struct {
	Object_type   string                                  `json:"object_type" openapi:"{\"type\":\"string\",\"enum\":[\"dedicated_line\",\"service\"]}"`
	Display_name  string                                  `json:"display_name" openapi:"{\"type\":\"string\"}"`
	Business_code string                                  `json:"business_code,omitempty" openapi:"{\"type\":\"string\"}"`
	Aliases       []ServiceObjectCreateRequestAliasesItem `json:"aliases,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"kind\",\"value\"]}"`
	Basis_summary string                                  `json:"basis_summary,omitempty" openapi:"{\"type\":\"string\"}"`
}

type ServiceObjectMutationReceipt struct {
	Service_object_id   string `json:"service_object_id" openapi:"{\"type\":\"string\"}"`
	Version             int64  `json:"version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Association_version int64  `json:"association_version" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
}

type ServiceObjectSummary struct {
	Service_object_id           string               `json:"service_object_id" openapi:"{\"type\":\"string\"}"`
	Object_type                 string               `json:"object_type" openapi:"{\"type\":\"string\",\"enum\":[\"dedicated_line\",\"service\"]}"`
	State                       string               `json:"state" openapi:"{\"type\":\"string\",\"enum\":[\"pending_confirmation\",\"confirmed\",\"inactive\"]}"`
	Current_version             int64                `json:"current_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Current_association_version int64                `json:"current_association_version" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Display_name                string               `json:"display_name" openapi:"{\"type\":\"string\"}"`
	Business_code               string               `json:"business_code" openapi:"{\"type\":\"string\"}"`
	Aliases                     []ServiceObjectAlias `json:"aliases" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ServiceObjectAlias\"}"`
	Current_association         any                  `json:"current_association" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/ServiceObjectAssociationPin\"},{\"type\":\"null\"}]}"`
	Can_manage                  bool                 `json:"can_manage" openapi:"{\"type\":\"boolean\"}"`
	Needs_reassociation         bool                 `json:"needs_reassociation" openapi:"{\"type\":\"boolean\"}"`
}

type ServiceObjectAlias struct {
	Kind  string `json:"kind" openapi:"{\"type\":\"string\"}"`
	Value string `json:"value" openapi:"{\"type\":\"string\"}"`
}

type ServiceObjectAssociationPin struct {
	Association_version int64  `json:"association_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Object_version      int64  `json:"object_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Material_id         string `json:"material_id" openapi:"{\"type\":\"string\"}"`
	Material_version    int64  `json:"material_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Document_id         string `json:"document_id" openapi:"{\"type\":\"string\"}"`
	Parsed_document_id  string `json:"parsed_document_id" openapi:"{\"type\":\"string\"}"`
	Source_run_id       string `json:"source_run_id" openapi:"{\"type\":\"string\"}"`
	Source_attempt_id   string `json:"source_attempt_id" openapi:"{\"type\":\"string\"}"`
	Object_ref          string `json:"object_ref" openapi:"{\"type\":\"string\"}"`
	Facts_sha256        string `json:"facts_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Confirmed_by        string `json:"confirmed_by" openapi:"{\"type\":\"string\"}"`
	Confirmed_at        string `json:"confirmed_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ServiceObjectVersion struct {
	Service_object_id  string               `json:"service_object_id" openapi:"{\"type\":\"string\"}"`
	Version            int64                `json:"version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Object_type        string               `json:"object_type" openapi:"{\"type\":\"string\",\"enum\":[\"dedicated_line\",\"service\"]}"`
	Display_name       string               `json:"display_name" openapi:"{\"type\":\"string\"}"`
	Business_code      string               `json:"business_code" openapi:"{\"type\":\"string\"}"`
	Aliases            []ServiceObjectAlias `json:"aliases" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ServiceObjectAlias\"}"`
	State              string               `json:"state" openapi:"{\"type\":\"string\",\"enum\":[\"pending_confirmation\",\"confirmed\",\"inactive\"]}"`
	Basis_refs         []any                `json:"basis_refs" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\"}"`
	Basis_summary      string               `json:"basis_summary" openapi:"{\"type\":\"string\"}"`
	Change_decision_id string               `json:"change_decision_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Created_by         string               `json:"created_by" openapi:"{\"type\":\"string\"}"`
	Created_at         string               `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Effective_from     string               `json:"effective_from" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Payload_sha256     string               `json:"payload_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
}

type ServiceObjectFactRef struct {
	Fact                  ServiceObjectFact `json:"fact" openapi:"{\"$ref\":\"#/components/schemas/ServiceObjectFact\"}"`
	Document_id           string            `json:"document_id" openapi:"{\"type\":\"string\"}"`
	Parsed_document_id    string            `json:"parsed_document_id" openapi:"{\"type\":\"string\"}"`
	Canonical_fact_sha256 string            `json:"canonical_fact_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
}

type ServiceObjectFact struct {
	Id                 string                      `json:"id" openapi:"{\"type\":\"string\"}"`
	Rule_id            string                      `json:"rule_id" openapi:"{\"type\":\"string\"}"`
	Dimension          string                      `json:"dimension" openapi:"{\"type\":\"string\"}"`
	Object_ref         string                      `json:"object_ref" openapi:"{\"type\":\"string\"}"`
	Value              string                      `json:"value" openapi:"{\"type\":\"string\"}"`
	Unit               string                      `json:"unit" openapi:"{\"type\":\"string\"}"`
	Source_role        string                      `json:"source_role" openapi:"{\"type\":\"string\"}"`
	Measurement_window string                      `json:"measurement_window,omitempty" openapi:"{\"type\":\"string\"}"`
	Time_zone          string                      `json:"time_zone,omitempty" openapi:"{\"type\":\"string\"}"`
	Calendar           string                      `json:"calendar,omitempty" openapi:"{\"type\":\"string\"}"`
	Outage_definition  string                      `json:"outage_definition,omitempty" openapi:"{\"type\":\"string\"}"`
	Exclusions         []string                    `json:"exclusions,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Basis              string                      `json:"basis,omitempty" openapi:"{\"type\":\"string\"}"`
	Applicable         bool                        `json:"applicable,omitempty" openapi:"{\"type\":\"boolean\"}"`
	Citations          []ServiceObjectFactCitation `json:"citations" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ServiceObjectFactCitation\"}"`
}

type ServiceObjectFactCitation struct {
	Source_id      string `json:"source_id" openapi:"{\"type\":\"string\"}"`
	Source_version string `json:"source_version" openapi:"{\"type\":\"string\"}"`
	Tenant_id      string `json:"tenant_id" openapi:"{\"type\":\"string\"}"`
	Case_id        string `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Source_digest  string `json:"source_digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Start          int64  `json:"start" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	End            int64  `json:"end" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Quote          string `json:"quote" openapi:"{\"type\":\"string\"}"`
}

type ServiceObjectAssociation struct {
	Service_object_id           string                 `json:"service_object_id" openapi:"{\"type\":\"string\"}"`
	Association_version         int64                  `json:"association_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Object_version              int64                  `json:"object_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Material_id                 string                 `json:"material_id" openapi:"{\"type\":\"string\"}"`
	Material_version            int64                  `json:"material_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Document_id                 string                 `json:"document_id" openapi:"{\"type\":\"string\"}"`
	Parsed_document_id          string                 `json:"parsed_document_id" openapi:"{\"type\":\"string\"}"`
	Source_run_id               string                 `json:"source_run_id" openapi:"{\"type\":\"string\"}"`
	Source_attempt_id           string                 `json:"source_attempt_id" openapi:"{\"type\":\"string\"}"`
	Object_ref                  string                 `json:"object_ref" openapi:"{\"type\":\"string\"}"`
	Facts                       []ServiceObjectFactRef `json:"facts" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ServiceObjectFactRef\"}"`
	Basis_refs                  []any                  `json:"basis_refs" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\"}"`
	Confirmed_by                string                 `json:"confirmed_by" openapi:"{\"type\":\"string\"}"`
	Confirmed_at                string                 `json:"confirmed_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Identity_change_decision_id string                 `json:"identity_change_decision_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Facts_sha256                string                 `json:"facts_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Created_at                  string                 `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Payload_sha256              string                 `json:"payload_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
}

type ServiceObjectDetail struct {
	Service_object_id   string               `json:"service_object_id" openapi:"{\"type\":\"string\"}"`
	Current_version     int64                `json:"current_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Identity            ServiceObjectVersion `json:"identity" openapi:"{\"$ref\":\"#/components/schemas/ServiceObjectVersion\"}"`
	Association         any                  `json:"association" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/ServiceObjectAssociation\"},{\"type\":\"null\"}]}"`
	Mapping             any                  `json:"mapping" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/ServiceObjectMappingPin\"},{\"type\":\"null\"}]}"`
	Can_manage          bool                 `json:"can_manage" openapi:"{\"type\":\"boolean\"}"`
	Needs_reassociation bool                 `json:"needs_reassociation" openapi:"{\"type\":\"boolean\"}"`
}

type ServiceObjectMappingPin struct {
	Mapping_id          string                                 `json:"mapping_id" openapi:"{\"type\":\"string\"}"`
	Mapping_version     int64                                  `json:"mapping_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Binding_version     string                                 `json:"binding_version" openapi:"{\"type\":\"string\"}"`
	Object_version      int64                                  `json:"object_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Association_version int64                                  `json:"association_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	External_object     ServiceObjectMappingPinExternal_object `json:"external_object" openapi:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"connector_id\",\"external_object_id\"]}"`
	Effective_from      string                                 `json:"effective_from" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Effective_until     string                                 `json:"effective_until" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ServiceObjectVersionPage struct {
	Items       []ServiceObjectVersion `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ServiceObjectVersion\"}"`
	Next_cursor any                    `json:"next_cursor" openapi:"{\"type\":[\"string\",\"null\"]}"`
}

type ServiceObjectAssociationPage struct {
	Items       []ServiceObjectAssociation `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ServiceObjectAssociation\"}"`
	Next_cursor any                        `json:"next_cursor" openapi:"{\"type\":[\"string\",\"null\"]}"`
}

type ServiceObjectAssociationConfirmRequest struct {
	Confirmed                    any                                          `json:"confirmed" openapi:"{\"const\":true}"`
	Expected_object_version      int64                                        `json:"expected_object_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Expected_association_version int64                                        `json:"expected_association_version" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Source                       ServiceObjectAssociationConfirmRequestSource `json:"source" openapi:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"run_id\",\"attempt_id\",\"material_id\",\"material_version\",\"document_id\",\"parsed_document_id\"]}"`
	Object_ref                   string                                       `json:"object_ref" openapi:"{\"type\":\"string\"}"`
	Facts_sha256                 string                                       `json:"facts_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Candidate_sha256             string                                       `json:"candidate_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
}

type ServiceObjectAssociationPreview struct {
	Service_object_id            string                                       `json:"service_object_id" openapi:"{\"type\":\"string\"}"`
	Expected_object_version      int64                                        `json:"expected_object_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Expected_association_version int64                                        `json:"expected_association_version" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Run_id                       string                                       `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Attempt_id                   string                                       `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Material_id                  string                                       `json:"material_id" openapi:"{\"type\":\"string\"}"`
	Material_version             int64                                        `json:"material_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Document_id                  string                                       `json:"document_id" openapi:"{\"type\":\"string\"}"`
	Parsed_document_id           string                                       `json:"parsed_document_id" openapi:"{\"type\":\"string\"}"`
	Candidate_sha256             string                                       `json:"candidate_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Options                      []ServiceObjectAssociationPreviewOptionsItem `json:"options" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\",\"required\":[\"object_ref\",\"facts\",\"facts_sha256\",\"basis_refs\"]}"`
}

type OperatorMappingChangeCAS struct {
	Expected_mapping_version     int64  `json:"expected_mapping_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Expected_binding_version     string `json:"expected_binding_version" openapi:"{\"type\":\"string\"}"`
	Expected_object_version      int64  `json:"expected_object_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Expected_association_version int64  `json:"expected_association_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
}

type OperatorMappingChangePatch struct {
	Kind                 string                                    `json:"kind" openapi:"{\"type\":\"string\",\"enum\":[\"replace_mapping\",\"retire_mapping\",\"reactivate_mapping\",\"correct_identity\",\"correct_identity_and_mapping\",\"retire_service_object\"]}"`
	External_object      OperatorMappingChangePatchExternal_object `json:"external_object,omitempty" openapi:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"connector_id\",\"external_object_id\"]}"`
	Identity             OperatorServiceIdentityPatch              `json:"identity,omitempty" openapi:"{\"$ref\":\"#/components/schemas/OperatorServiceIdentityPatch\"}"`
	Contract_association ServiceObjectAssociationConfirmRequest    `json:"contract_association,omitempty" openapi:"{\"$ref\":\"#/components/schemas/ServiceObjectAssociationConfirmRequest\"}"`
	Effective_from       string                                    `json:"effective_from" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Effective_until      string                                    `json:"effective_until" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type OperatorServiceIdentityPatch struct {
	Object_type   string                                    `json:"object_type" openapi:"{\"type\":\"string\",\"enum\":[\"dedicated_line\",\"service\"]}"`
	Display_name  string                                    `json:"display_name" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":256}"`
	Business_code string                                    `json:"business_code" openapi:"{\"type\":\"string\",\"maxLength\":256}"`
	Aliases       []OperatorServiceIdentityPatchAliasesItem `json:"aliases" openapi:"{\"type\":\"array\",\"maxItems\":50}" openapi_items:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"kind\",\"value\"]}"`
	Basis_summary string                                    `json:"basis_summary" openapi:"{\"type\":\"string\",\"maxLength\":1000}"`
	Basis_refs    []MaterialAnchor                          `json:"basis_refs" openapi:"{\"type\":\"array\",\"minItems\":1,\"maxItems\":100}" openapi_items:"{\"$ref\":\"#/components/schemas/MaterialAnchor\"}"`
	State         string                                    `json:"state" openapi:"{\"type\":\"string\",\"enum\":[\"confirmed\",\"inactive\"]}"`
}

type MaterialAnchor struct {
	Kind               any    `json:"kind" openapi:"{\"const\":\"material_anchor\"}"`
	Material_id        string `json:"material_id" openapi:"{\"type\":\"string\"}"`
	Material_version   int64  `json:"material_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Document_id        string `json:"document_id" openapi:"{\"type\":\"string\"}"`
	Parsed_document_id string `json:"parsed_document_id" openapi:"{\"type\":\"string\"}"`
	Start              int64  `json:"start" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	End                int64  `json:"end" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Quote_digest       string `json:"quote_digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
}

type OperatorMappingChangePreview struct {
	Mapping_id        string                          `json:"mapping_id" openapi:"{\"type\":\"string\"}"`
	Service_object_id string                          `json:"service_object_id" openapi:"{\"type\":\"string\"}"`
	Cas               OperatorMappingChangeCAS        `json:"cas" openapi:"{\"$ref\":\"#/components/schemas/OperatorMappingChangeCAS\"}"`
	Before            any                             `json:"before" openapi:"{\"type\":\"object\"}"`
	After             any                             `json:"after" openapi:"{\"type\":\"object\"}"`
	Identity_after    ServiceObjectVersion            `json:"identity_after,omitempty" openapi:"{\"$ref\":\"#/components/schemas/ServiceObjectVersion\"}"`
	Association_after OperatorMappingAssociationAfter `json:"association_after,omitempty" openapi:"{\"$ref\":\"#/components/schemas/OperatorMappingAssociationAfter\"}"`
	Before_sha256     string                          `json:"before_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	After_sha256      string                          `json:"after_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Impact_sha256     string                          `json:"impact_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Basis_refs        []MaterialAnchor                `json:"basis_refs" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/MaterialAnchor\"}"`
}

type OperatorMappingAssociationAfter struct {
	Service_object_id   string                 `json:"service_object_id" openapi:"{\"type\":\"string\"}"`
	Object_version      int64                  `json:"object_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Association_version int64                  `json:"association_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Material_id         string                 `json:"material_id" openapi:"{\"type\":\"string\"}"`
	Material_version    int64                  `json:"material_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Document_id         string                 `json:"document_id" openapi:"{\"type\":\"string\"}"`
	Parsed_document_id  string                 `json:"parsed_document_id" openapi:"{\"type\":\"string\"}"`
	Source_run_id       string                 `json:"source_run_id" openapi:"{\"type\":\"string\"}"`
	Source_attempt_id   string                 `json:"source_attempt_id" openapi:"{\"type\":\"string\"}"`
	Object_ref          string                 `json:"object_ref" openapi:"{\"type\":\"string\"}"`
	Facts               []ServiceObjectFactRef `json:"facts" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ServiceObjectFactRef\"}"`
	Facts_sha256        string                 `json:"facts_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Basis_refs          []any                  `json:"basis_refs" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\"}"`
}

type OperatorMappingChangeRequest struct {
	Request_id                   string                     `json:"request_id" openapi:"{\"type\":\"string\"}"`
	Case_id                      string                     `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Mapping_id                   string                     `json:"mapping_id" openapi:"{\"type\":\"string\"}"`
	Service_object_id            string                     `json:"service_object_id" openapi:"{\"type\":\"string\"}"`
	Kind                         string                     `json:"kind" openapi:"{\"type\":\"string\"}"`
	Expected_mapping_version     int64                      `json:"expected_mapping_version" openapi:"{\"type\":\"integer\"}"`
	Expected_binding_version     string                     `json:"expected_binding_version" openapi:"{\"type\":\"string\"}"`
	Expected_object_version      int64                      `json:"expected_object_version" openapi:"{\"type\":\"integer\"}"`
	Expected_association_version int64                      `json:"expected_association_version" openapi:"{\"type\":\"integer\"}"`
	Before                       any                        `json:"before" openapi:"{\"type\":\"object\"}"`
	Before_sha256                string                     `json:"before_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	After                        any                        `json:"after" openapi:"{\"type\":\"object\"}"`
	After_sha256                 string                     `json:"after_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Patch                        OperatorMappingChangePatch `json:"patch" openapi:"{\"$ref\":\"#/components/schemas/OperatorMappingChangePatch\"}"`
	Patch_sha256                 string                     `json:"patch_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Basis_refs                   []MaterialAnchor           `json:"basis_refs" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/MaterialAnchor\"}"`
	Impact_sha256                string                     `json:"impact_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	State                        string                     `json:"state" openapi:"{\"type\":\"string\",\"enum\":[\"pending_decision\",\"approved\",\"rejected\"]}"`
	Proposed_by                  any                        `json:"proposed_by" openapi:"{\"type\":\"object\"}"`
	Created_at                   string                     `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type OperatorMappingChangeDecision struct {
	Decision_id string `json:"decision_id" openapi:"{\"type\":\"string\"}"`
	Request_id  string `json:"request_id" openapi:"{\"type\":\"string\"}"`
	Decision    string `json:"decision" openapi:"{\"type\":\"string\",\"enum\":[\"approved\",\"rejected\"]}"`
	Reason      string `json:"reason" openapi:"{\"type\":\"string\"}"`
	Decided_by  any    `json:"decided_by" openapi:"{\"type\":\"object\"}"`
	Created_at  string `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type RuleShadowEnvelopeReport struct {
	Schema_version any                               `json:"schema_version" openapi:"{\"const\":\"rulepack-shadow-report/v1\"}"`
	Id             string                            `json:"id" openapi:"{\"type\":\"string\"}"`
	Created_at     string                            `json:"created_at" openapi:"{\"type\":\"string\"}"`
	Created_by     string                            `json:"created_by" openapi:"{\"type\":\"string\"}"`
	Candidate      RuleShadowEnvelopeReportCandidate `json:"candidate" openapi:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"id\",\"version\",\"revision\",\"content_sha256\",\"snapshot_sha256\"]}"`
	Samples        []RuleShadowSampleResult          `json:"samples" openapi:"{\"type\":\"array\",\"maxItems\":20}" openapi_items:"{\"$ref\":\"#/components/schemas/RuleShadowSampleResult\"}"`
	Completed      int64                             `json:"completed" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Partial        int64                             `json:"partial" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Failed         int64                             `json:"failed" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
}

type OperatorSnapshotListItemsItemAllof1 struct {
	Snapshot_set_id string `json:"snapshot_set_id" openapi:"{\"type\":\"string\"}"`
}

type OperatorEvaluationPack struct {
	Id      string `json:"id" openapi:"{\"type\":\"string\"}"`
	Version string `json:"version" openapi:"{\"type\":\"string\"}"`
}

type OperatorEvaluationObjectSource struct {
	Run_id                 string `json:"run_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Attempt_id             string `json:"attempt_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Association_run_id     string `json:"association_run_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Association_attempt_id string `json:"association_attempt_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Document_id            string `json:"document_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Parsed_document_id     string `json:"parsed_document_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Material_id            string `json:"material_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Material_version       int64  `json:"material_version,omitempty" openapi:"{\"type\":\"integer\"}"`
	Purpose                string `json:"purpose,omitempty" openapi:"{\"type\":\"string\"}"`
	Role                   string `json:"role,omitempty" openapi:"{\"type\":\"string\"}"`
}

type ServiceObjectCreateRequestAliasesItem struct {
	Kind  string `json:"kind" openapi:"{\"type\":\"string\"}"`
	Value string `json:"value" openapi:"{\"type\":\"string\"}"`
}

type ServiceObjectMappingPinExternal_object struct {
	Connector_id       string `json:"connector_id" openapi:"{\"type\":\"string\"}"`
	External_object_id string `json:"external_object_id" openapi:"{\"type\":\"string\"}"`
}

type ServiceObjectAssociationConfirmRequestSource struct {
	Run_id             string `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Attempt_id         string `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Material_id        string `json:"material_id" openapi:"{\"type\":\"string\"}"`
	Material_version   int64  `json:"material_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Document_id        string `json:"document_id" openapi:"{\"type\":\"string\"}"`
	Parsed_document_id string `json:"parsed_document_id" openapi:"{\"type\":\"string\"}"`
}

type ServiceObjectAssociationPreviewOptionsItem struct {
	Object_ref   string `json:"object_ref" openapi:"{\"type\":\"string\"}"`
	Facts        []any  `json:"facts" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\"}"`
	Facts_sha256 string `json:"facts_sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Basis_refs   []any  `json:"basis_refs" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\"}"`
}

type OperatorMappingChangePatchExternal_object struct {
	Connector_id       string `json:"connector_id" openapi:"{\"type\":\"string\"}"`
	External_object_id string `json:"external_object_id" openapi:"{\"type\":\"string\"}"`
}

type OperatorServiceIdentityPatchAliasesItem struct {
	Kind  string `json:"kind" openapi:"{\"type\":\"string\",\"maxLength\":64}"`
	Value string `json:"value" openapi:"{\"type\":\"string\",\"maxLength\":256}"`
}

type RuleShadowEnvelopeReportCandidate struct {
	Id              string `json:"id" openapi:"{\"type\":\"string\"}"`
	Version         string `json:"version" openapi:"{\"type\":\"string\"}"`
	Revision        int64  `json:"revision" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Content_sha256  string `json:"content_sha256" openapi:"{\"type\":\"string\"}"`
	Snapshot_sha256 string `json:"snapshot_sha256" openapi:"{\"type\":\"string\"}"`
}
