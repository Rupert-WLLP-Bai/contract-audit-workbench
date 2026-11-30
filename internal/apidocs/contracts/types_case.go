// File metadata (manifest mirror):
// Purpose: Defines HTTP wire schemas for cases, workbench, documents, clauses, findings, decisions, runs, remediation, reports, archives, and review readiness.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package contracts

type ReviewReadiness struct {
	Case_id                    string                    `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Revision                   string                    `json:"revision" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Business_at                string                    `json:"business_at,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Can_start                  bool                      `json:"can_start" openapi:"{\"type\":\"boolean\"}"`
	Material_selection_version int64                     `json:"material_selection_version" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Materials                  []ReviewReadinessMaterial `json:"materials" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ReviewReadinessMaterial\"}"`
	Scopes                     []ReviewReadinessScope    `json:"scopes" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ReviewReadinessScope\"}"`
}

type ReviewReadinessMaterial struct {
	Identity_kind string               `json:"identity_kind" openapi:"{\"type\":\"string\"}"`
	Material_id   string               `json:"material_id" openapi:"{\"type\":\"string\"}"`
	Version       int64                `json:"version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Document_id   string               `json:"document_id" openapi:"{\"type\":\"string\"}"`
	Filename      string               `json:"filename" openapi:"{\"type\":\"string\"}"`
	Role          string               `json:"role" openapi:"{\"type\":\"string\"}"`
	Purpose       string               `json:"purpose" openapi:"{\"type\":\"string\"}"`
	Selected      bool                 `json:"selected" openapi:"{\"type\":\"boolean\"}"`
	Parse         ReviewReadinessParse `json:"parse" openapi:"{\"$ref\":\"#/components/schemas/ReviewReadinessParse\"}"`
}

type ReviewReadinessParse struct {
	Status             string `json:"status" openapi:"{\"type\":\"string\"}"`
	Parsed_document_id string `json:"parsed_document_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Parser_id          string `json:"parser_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Parser_version     string `json:"parser_version,omitempty" openapi:"{\"type\":\"string\"}"`
	Next_action        string `json:"next_action" openapi:"{\"type\":\"string\"}"`
}

type ReviewReadinessScope struct {
	Id        string                   `json:"id" openapi:"{\"type\":\"string\",\"enum\":[\"full_review\",\"single_contract_precheck\"]}"`
	Status    string                   `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"ready\",\"blocked\"]}"`
	Can_start bool                     `json:"can_start" openapi:"{\"type\":\"boolean\"}"`
	Rule_pack ReviewReadinessRulePack  `json:"rule_pack,omitempty" openapi:"{\"$ref\":\"#/components/schemas/ReviewReadinessRulePack\"}"`
	Rule_set  ReviewScopeIdentity      `json:"rule_set,omitempty" openapi:"{\"$ref\":\"#/components/schemas/ReviewScopeIdentity\"}"`
	Checks    []ReviewReadinessCheck   `json:"checks" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ReviewReadinessCheck\"}"`
	Blockers  []ReviewReadinessBlocker `json:"blockers" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ReviewReadinessBlocker\"}"`
}

type ReviewScopeIdentity struct {
	Id               string `json:"id" openapi:"{\"type\":\"string\",\"const\":\"single_contract_precheck\"}"`
	Rule_set_id      string `json:"rule_set_id" openapi:"{\"type\":\"string\"}"`
	Rule_set_version string `json:"rule_set_version" openapi:"{\"type\":\"string\"}"`
	Rule_set_hash    string `json:"rule_set_hash" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
}

type ReviewReadinessRulePack struct {
	Pack_id           string                         `json:"pack_id" openapi:"{\"type\":\"string\"}"`
	Version           string                         `json:"version" openapi:"{\"type\":\"string\"}"`
	Snapshot_digest   string                         `json:"snapshot_digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Applicable_scopes []ReviewReadinessBusinessScope `json:"applicable_scopes,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ReviewReadinessBusinessScope\"}"`
}

type ReviewReadinessBusinessScope struct {
	Business_line string `json:"business_line" openapi:"{\"type\":\"string\"}"`
	Scenario      string `json:"scenario" openapi:"{\"type\":\"string\"}"`
	Contract_type string `json:"contract_type" openapi:"{\"type\":\"string\"}"`
}

type ReviewReadinessCheck struct {
	Rule_id              string   `json:"rule_id" openapi:"{\"type\":\"string\"}"`
	Comparator           string   `json:"comparator,omitempty" openapi:"{\"type\":\"string\"}"`
	Source_roles         []string `json:"source_roles,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Status               string   `json:"status" openapi:"{\"type\":\"string\"}"`
	Missing_dependencies []string `json:"missing_dependencies" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Next_action          string   `json:"next_action" openapi:"{\"type\":\"string\"}"`
}

type ReviewReadinessBlocker struct {
	Code                 string   `json:"code" openapi:"{\"type\":\"string\"}"`
	Status               string   `json:"status" openapi:"{\"type\":\"string\"}"`
	Message              string   `json:"message" openapi:"{\"type\":\"string\"}"`
	Missing_dependencies []string `json:"missing_dependencies" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Next_action          string   `json:"next_action" openapi:"{\"type\":\"string\"}"`
}

type ReviewStartRequest struct {
	Playbook_ref       *GovernedKnowledgeRef `json:"playbook_ref,omitempty" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeRef\"}"`
	Scope              string                `json:"scope,omitempty" openapi:"{\"type\":\"string\",\"enum\":[\"full_review\",\"single_contract_precheck\"],\"default\":\"full_review\",\"description\":\"单合同预审仅执行版本固定的单合同检查，不替代完整审查。\"}"`
	Business_at        string                `json:"business_at,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date-time\",\"description\":\"已治理案件必填，带时区的 RFC3339Nano 业务时间；界面按北京时间输入并提交 UTC。\"}"`
	Evidence_cutoff_at string                `json:"evidence_cutoff_at,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date-time\",\"description\":\"可选法律证据截止时间；省略时由受理事务采样。显式值按UTC微秒规范化且不得晚于受理时刻。\"}"`
	Readmit_cancelled  any                   `json:"readmit_cancelled,omitempty" openapi:"{\"type\":\"object\",\"description\":\"明确针对最近一次用户主动取消且尚未冻结输入的准备记录发起新审查；必须使用新的 Idempotency-Key。\",\"additionalProperties\":false,\"required\":[\"run_id\",\"attempt_id\"],\"properties\":{\"run_id\":{\"type\":\"string\",\"minLength\":1},\"attempt_id\":{\"type\":\"string\",\"minLength\":1}}}"`
}

type ReviewDiagnostics struct {
	Case_id      string                          `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Run_id       string                          `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Execution    any                             `json:"execution" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/Execution\"},{\"type\":\"null\"}]}"`
	Snapshot     Snapshot                        `json:"snapshot" openapi:"{\"$ref\":\"#/components/schemas/Snapshot\"}"`
	Audit_events []AuditEvent                    `json:"audit_events" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/AuditEvent\"}"`
	Documents    []Document                      `json:"documents" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/Document\"}"`
	Evidence     []ReviewDiagnosticsEvidenceItem `json:"evidence" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"finding_id\",\"anchors\"]}"`
}

type CaseProfile struct {
	Case_id           string `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Number            string `json:"number" openapi:"{\"type\":\"string\"}"`
	Customer          string `json:"customer" openapi:"{\"type\":\"string\"}"`
	Supplier          string `json:"supplier" openapi:"{\"type\":\"string\"}"`
	Contract_category string `json:"contract_category" openapi:"{\"type\":\"string\"}"`
	Owner_id          string `json:"owner_id" openapi:"{\"type\":\"string\"}"`
	Due_at            any    `json:"due_at" openapi:"{\"type\":[\"string\",\"null\"],\"format\":\"date-time\"}"`
	Version           int64  `json:"version" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Updated_at        string `json:"updated_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type CaseProfileInput struct {
	Number            string `json:"number" openapi:"{\"type\":\"string\"}"`
	Customer          string `json:"customer" openapi:"{\"type\":\"string\"}"`
	Supplier          string `json:"supplier" openapi:"{\"type\":\"string\"}"`
	Contract_category string `json:"contract_category" openapi:"{\"type\":\"string\"}"`
	Owner_id          string `json:"owner_id" openapi:"{\"type\":\"string\"}"`
	Due_at            any    `json:"due_at" openapi:"{\"type\":[\"string\",\"null\"],\"format\":\"date-time\"}"`
	Expected_version  int64  `json:"expected_version" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
}

type WorkbenchTask struct {
	Id          string `json:"id" openapi:"{\"type\":\"string\"}"`
	Case_id     string `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Title       string `json:"title" openapi:"{\"type\":\"string\"}"`
	Kind        string `json:"kind" openapi:"{\"type\":\"string\",\"enum\":[\"review\",\"decision\",\"remediation\",\"general\"]}"`
	Assignee_id string `json:"assignee_id" openapi:"{\"type\":\"string\"}"`
	Due_at      any    `json:"due_at" openapi:"{\"type\":[\"string\",\"null\"],\"format\":\"date-time\"}"`
	Status      string `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"open\",\"in_progress\",\"completed\"]}"`
	Priority    string `json:"priority" openapi:"{\"type\":\"string\",\"enum\":[\"high\",\"medium\",\"low\"]}"`
	Finding_id  any    `json:"finding_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Created_by  any    `json:"created_by" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Version     int64  `json:"version" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Created_at  string `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Updated_at  string `json:"updated_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type WorkbenchSnapshotTask struct {
	Id           string `json:"id" openapi:"{\"type\":\"string\"}"`
	Case_id      string `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Title        string `json:"title" openapi:"{\"type\":\"string\"}"`
	Kind         string `json:"kind" openapi:"{\"type\":\"string\",\"enum\":[\"review\",\"decision\",\"remediation\",\"general\"]}"`
	Assignee_id  string `json:"assignee_id" openapi:"{\"type\":\"string\"}"`
	Due_at       any    `json:"due_at" openapi:"{\"type\":[\"string\",\"null\"],\"format\":\"date-time\"}"`
	Status       string `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"open\",\"in_progress\",\"completed\"]}"`
	Priority     string `json:"priority" openapi:"{\"type\":\"string\",\"enum\":[\"high\",\"medium\",\"low\"]}"`
	Finding_id   any    `json:"finding_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Created_by   any    `json:"created_by" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Version      int64  `json:"version" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Created_at   string `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Updated_at   string `json:"updated_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Can_complete bool   `json:"can_complete,omitempty" openapi:"{\"type\":\"boolean\"}"`
}

type WorkbenchTaskInput struct {
	Title            string `json:"title" openapi:"{\"type\":\"string\"}"`
	Kind             string `json:"kind" openapi:"{\"type\":\"string\",\"enum\":[\"review\",\"decision\",\"remediation\",\"general\"]}"`
	Assignee_id      string `json:"assignee_id" openapi:"{\"type\":\"string\"}"`
	Due_at           any    `json:"due_at" openapi:"{\"type\":[\"string\",\"null\"],\"format\":\"date-time\"}"`
	Status           string `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"open\",\"in_progress\",\"completed\"]}"`
	Priority         string `json:"priority" openapi:"{\"type\":\"string\",\"enum\":[\"high\",\"medium\",\"low\"]}"`
	Finding_id       any    `json:"finding_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Expected_version int64  `json:"expected_version,omitempty" openapi:"{\"type\":\"integer\",\"const\":0}"`
}

type WorkbenchTaskUpdateInput struct {
	Title            string `json:"title" openapi:"{\"type\":\"string\"}"`
	Kind             string `json:"kind" openapi:"{\"type\":\"string\",\"enum\":[\"review\",\"decision\",\"remediation\",\"general\"]}"`
	Assignee_id      string `json:"assignee_id" openapi:"{\"type\":\"string\"}"`
	Due_at           any    `json:"due_at" openapi:"{\"type\":[\"string\",\"null\"],\"format\":\"date-time\"}"`
	Status           string `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"open\",\"in_progress\",\"completed\"]}"`
	Priority         string `json:"priority" openapi:"{\"type\":\"string\",\"enum\":[\"high\",\"medium\",\"low\"]}"`
	Finding_id       any    `json:"finding_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Expected_version int64  `json:"expected_version" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
}

type CaseRelation struct {
	Id              string `json:"id" openapi:"{\"type\":\"string\"}"`
	Case_id         string `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Related_case_id string `json:"related_case_id" openapi:"{\"type\":\"string\"}"`
	Reason          string `json:"reason" openapi:"{\"type\":\"string\"}"`
	Created_by      string `json:"created_by" openapi:"{\"type\":\"string\"}"`
	Created_at      string `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type CaseRelationInput struct {
	Related_case_id string `json:"related_case_id" openapi:"{\"type\":\"string\"}"`
	Reason          string `json:"reason" openapi:"{\"type\":\"string\"}"`
}

type Knowledge struct {
	Id           string `json:"id" openapi:"{\"type\":\"string\"}"`
	Title        string `json:"title" openapi:"{\"type\":\"string\"}"`
	Version      string `json:"version" openapi:"{\"type\":\"string\"}"`
	Version_id   string `json:"version_id" openapi:"{\"type\":\"string\",\"minLength\":64,\"maxLength\":64,\"pattern\":\"^[0-9a-f]{64}$\",\"description\":\"可信服务身份的租户、制度ID和展示版本组成的JSON字符串数组的SHA-256小写十六进制摘要。\"}"`
	Body         string `json:"body" openapi:"{\"type\":\"string\"}"`
	Source_type  string `json:"source_type" openapi:"{\"type\":\"string\",\"enum\":[\"synthetic_policy\",\"reference\"]}"`
	Effective_at any    `json:"effective_at" openapi:"{\"type\":[\"string\",\"null\"],\"format\":\"date-time\"}"`
	Created_by   string `json:"created_by" openapi:"{\"type\":\"string\"}"`
	Created_at   string `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type KnowledgeInput struct {
	Id           string `json:"id,omitempty" openapi:"{\"type\":\"string\"}"`
	Title        string `json:"title" openapi:"{\"type\":\"string\"}"`
	Version      string `json:"version" openapi:"{\"type\":\"string\"}"`
	Body         string `json:"body" openapi:"{\"type\":\"string\"}"`
	Source_type  string `json:"source_type" openapi:"{\"type\":\"string\",\"enum\":[\"synthetic_policy\",\"reference\"]}"`
	Effective_at any    `json:"effective_at,omitempty" openapi:"{\"type\":[\"string\",\"null\"],\"format\":\"date-time\"}"`
}

type SeveritySource struct {
	Policy_id      string `json:"policy_id" openapi:"{\"type\":\"string\"}"`
	Policy_version string `json:"policy_version" openapi:"{\"type\":\"string\"}"`
	Clause         string `json:"clause" openapi:"{\"type\":\"string\"}"`
	Reason         string `json:"reason" openapi:"{\"type\":\"string\"}"`
}

type WorkbenchDashboard struct {
	Visible_cases        int64                            `json:"visible_cases" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	My_pending_tasks     int64                            `json:"my_pending_tasks" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Overdue_tasks        int64                            `json:"overdue_tasks" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Pending_review_cases int64                            `json:"pending_review_cases" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Remediation_cases    int64                            `json:"remediation_cases" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Completed_reviews    int64                            `json:"completed_reviews" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Average_duration_ms  any                              `json:"average_duration_ms" openapi:"{\"type\":[\"integer\",\"null\"],\"minimum\":0}"`
	Progress             []WorkbenchDashboardProgressItem `json:"progress" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"status\",\"count\"]}"`
	Risks                []WorkbenchDashboardRisksItem    `json:"risks" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"severity\",\"count\"]}"`
}

type WorkbenchModel struct {
	Name     string `json:"name" openapi:"{\"type\":\"string\"}"`
	Ocr_name string `json:"ocr_name" openapi:"{\"type\":\"string\"}"`
	Status   string `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"configured\",\"unconfigured\"]}"`
	Label    string `json:"label" openapi:"{\"type\":\"string\"}"`
}

type WorkbenchTool struct {
	Id           string   `json:"id" openapi:"{\"type\":\"string\"}"`
	Name         string   `json:"name" openapi:"{\"type\":\"string\"}"`
	Description  string   `json:"description" openapi:"{\"type\":\"string\"}"`
	Capabilities []string `json:"capabilities" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Calls        int64    `json:"calls" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Last_status  any      `json:"last_status" openapi:"{\"type\":[\"string\",\"null\"]}"`
}

type WorkbenchRun struct {
	Id          string `json:"id" openapi:"{\"type\":\"string\"}"`
	Case_id     string `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Case_title  string `json:"case_title" openapi:"{\"type\":\"string\"}"`
	State       string `json:"state" openapi:"{\"type\":\"string\"}"`
	Created_at  string `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Updated_at  string `json:"updated_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Attempt_id  any    `json:"attempt_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Started_at  any    `json:"started_at" openapi:"{\"type\":[\"string\",\"null\"],\"format\":\"date-time\"}"`
	Finished_at any    `json:"finished_at" openapi:"{\"type\":[\"string\",\"null\"],\"format\":\"date-time\"}"`
	Usage       any    `json:"usage" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/ExecutionUsage\"},{\"type\":\"null\"}]}"`
}

type WorkbenchAudit struct {
	Id         string `json:"id" openapi:"{\"type\":\"string\"}"`
	Case_id    any    `json:"case_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Case_title any    `json:"case_title" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Actor_id   string `json:"actor_id" openapi:"{\"type\":\"string\"}"`
	Actor_name string `json:"actor_name" openapi:"{\"type\":\"string\"}"`
	Action     string `json:"action" openapi:"{\"type\":\"string\"}"`
	At         string `json:"at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Summary    string `json:"summary" openapi:"{\"type\":\"string\"}"`
}

type Workbench struct {
	Schema_version string                  `json:"schema_version" openapi:"{\"type\":\"string\",\"const\":\"workbench/v1\"}"`
	Generated_at   string                  `json:"generated_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Period         string                  `json:"period" openapi:"{\"type\":\"string\",\"enum\":[\"day\",\"week\",\"month\"]}"`
	Dashboard      WorkbenchDashboard      `json:"dashboard" openapi:"{\"$ref\":\"#/components/schemas/WorkbenchDashboard\"}"`
	Cases          []WorkbenchCase         `json:"cases" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/WorkbenchCase\"}"`
	Profiles       []CaseProfile           `json:"profiles" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/CaseProfile\"}"`
	Tasks          []WorkbenchSnapshotTask `json:"tasks" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/WorkbenchSnapshotTask\"}"`
	Relations      []CaseRelation          `json:"relations" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/CaseRelation\"}"`
	Knowledge      []Knowledge             `json:"knowledge" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/Knowledge\"}"`
	Members        []WorkbenchMember       `json:"members" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/WorkbenchMember\"}"`
	Remediations   []WorkbenchRemediation  `json:"remediations" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/WorkbenchRemediation\"}"`
	Reports        []WorkbenchReport       `json:"reports" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/WorkbenchReport\"}"`
	Documents      []WorkbenchDocument     `json:"documents" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/WorkbenchDocument\"}"`
	Runs           []WorkbenchRun          `json:"runs" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/WorkbenchRun\"}"`
	Audit          []WorkbenchAudit        `json:"audit" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/WorkbenchAudit\"}"`
	Templates      []Template              `json:"templates" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/Template\"}"`
	Tools          []WorkbenchTool         `json:"tools" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/WorkbenchTool\"}"`
	Model          WorkbenchModel          `json:"model" openapi:"{\"$ref\":\"#/components/schemas/WorkbenchModel\"}"`
}

type WorkbenchCase struct {
	Can_create_task   bool   `json:"can_create_task,omitempty" openapi:"{\"type\":\"boolean\"}"`
	Id                string `json:"id" openapi:"{\"type\":\"string\"}"`
	Title             string `json:"title" openapi:"{\"type\":\"string\"}"`
	Contract_type     string `json:"contract_type" openapi:"{\"type\":\"string\"}"`
	Document_count    int64  `json:"document_count" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Pending_decisions int64  `json:"pending_decisions" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Latest_run        any    `json:"latest_run" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/RunSummary\"},{\"type\":\"null\"}]}"`
	Updated_at        string `json:"updated_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Business_line     string `json:"business_line" openapi:"{\"type\":\"string\"}"`
	Scenario          string `json:"scenario" openapi:"{\"type\":\"string\"}"`
	Business_status   string `json:"business_status" openapi:"{\"type\":\"string\"}"`
	Archived_at       any    `json:"archived_at" openapi:"{\"anyOf\":[{\"type\":\"string\",\"format\":\"date-time\"},{\"type\":\"null\"}]}"`
	Profile           any    `json:"profile" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/CaseProfile\"},{\"type\":\"null\"}]}"`
	Severity          any    `json:"severity" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Progress          any    `json:"progress" openapi:"{\"type\":[\"number\",\"null\"],\"minimum\":0,\"maximum\":100}"`
}

type WorkbenchDocument struct {
	Id                     string `json:"id" openapi:"{\"type\":\"string\"}"`
	Role                   string `json:"role" openapi:"{\"type\":\"string\",\"enum\":[\"procurement\",\"award\",\"draft_contract\",\"attachment\"]}"`
	Filename               string `json:"filename" openapi:"{\"type\":\"string\"}"`
	Media_type             string `json:"media_type" openapi:"{\"type\":\"string\"}"`
	Digest                 string `json:"digest" openapi:"{\"type\":\"string\"}"`
	Size                   int64  `json:"size" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Parse_status           string `json:"parse_status" openapi:"{\"type\":\"string\",\"enum\":[\"pending\",\"ready\",\"failed\"]}"`
	Parse_error            any    `json:"parse_error" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Created_at             string `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Superseded             bool   `json:"superseded" openapi:"{\"type\":\"boolean\"}"`
	Coordinate_space       string `json:"coordinate_space,omitempty" openapi:"{\"type\":\"string\",\"const\":\"unicode_codepoint\"}"`
	Normalized_text_digest string `json:"normalized_text_digest,omitempty" openapi:"{\"type\":\"string\"}"`
	Parsed_document        any    `json:"parsed_document" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/ParsedDocument\"},{\"type\":\"null\"}]}"`
	Case_title             string `json:"case_title" openapi:"{\"type\":\"string\"}"`
	Case_id                string `json:"case_id" openapi:"{\"type\":\"string\"}"`
}

type WorkbenchRemediation struct {
	Id                      string   `json:"id" openapi:"{\"type\":\"string\"}"`
	Case_id                 string   `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Run_id                  string   `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Attempt_id              string   `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Finding_ids             []string `json:"finding_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Assignee_id             string   `json:"assignee_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Due_at                  string   `json:"due_at,omitempty" openapi:"{\"type\":\"string\"}"`
	Measure                 string   `json:"measure" openapi:"{\"type\":\"string\"}"`
	Status                  string   `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"open\",\"submitted\",\"closed\",\"reopened\"]}"`
	Version                 int64    `json:"version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Document_ids            []string `json:"document_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Reason                  string   `json:"reason" openapi:"{\"type\":\"string\"}"`
	Verification_run_id     string   `json:"verification_run_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Verification_attempt_id string   `json:"verification_attempt_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Created_at              string   `json:"created_at" openapi:"{\"type\":\"string\"}"`
	Updated_at              string   `json:"updated_at" openapi:"{\"type\":\"string\"}"`
	Case_title              string   `json:"case_title" openapi:"{\"type\":\"string\"}"`
}

type WorkbenchReport struct {
	Id                     string `json:"id" openapi:"{\"type\":\"string\"}"`
	Version                int64  `json:"version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Run_id                 string `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Attempt_id             string `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Input_hash             string `json:"input_hash" openapi:"{\"type\":\"string\"}"`
	Output_hash            string `json:"output_hash" openapi:"{\"type\":\"string\"}"`
	Decision_snapshot_hash string `json:"decision_snapshot_hash" openapi:"{\"type\":\"string\"}"`
	Digest                 string `json:"digest" openapi:"{\"type\":\"string\"}"`
	Created_at             string `json:"created_at" openapi:"{\"type\":\"string\"}"`
	Case_title             string `json:"case_title" openapi:"{\"type\":\"string\"}"`
	Case_id                string `json:"case_id" openapi:"{\"type\":\"string\"}"`
}

type WorkbenchMember struct {
	Id           string `json:"id" openapi:"{\"type\":\"string\"}"`
	Display_name string `json:"display_name" openapi:"{\"type\":\"string\"}"`
	Role         string `json:"role" openapi:"{\"type\":\"string\"}"`
	Tenant_id    string `json:"tenant_id" openapi:"{\"type\":\"string\"}"`
	Org_id       string `json:"org_id" openapi:"{\"type\":\"string\"}"`
}

type Template struct {
	Source  string          `json:"source" openapi:"{\"type\":\"string\",\"enum\":[\"builtin\",\"tenant\"]}"`
	Id      string          `json:"id" openapi:"{\"type\":\"string\"}"`
	Name    string          `json:"name" openapi:"{\"type\":\"string\"}"`
	Version string          `json:"version" openapi:"{\"type\":\"string\"}"`
	Digest  string          `json:"digest" openapi:"{\"type\":\"string\"}"`
	Fields  []TemplateField `json:"fields" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/TemplateField\"}"`
}

type TemplateField struct {
	Key      string `json:"key" openapi:"{\"type\":\"string\"}"`
	Label    string `json:"label" openapi:"{\"type\":\"string\"}"`
	Required bool   `json:"required" openapi:"{\"type\":\"boolean\"}"`
	Type     string `json:"type" openapi:"{\"type\":\"string\"}"`
}

type TemplateList struct {
	Items []Template `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/Template\"}"`
}

type CreateGenerationRequest struct {
	Template_version     string         `json:"template_version,omitempty" openapi:"{\"type\":\"string\"}"`
	Template_digest      string         `json:"template_digest,omitempty" openapi:"{\"type\":\"string\"}"`
	Template_id          string         `json:"template_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Fields               map[string]any `json:"fields" openapi:"{\"type\":\"object\",\"additionalProperties\":{\"type\":\"string\"}}"`
	Intent               string         `json:"intent,omitempty" openapi:"{\"type\":\"string\",\"enum\":[\"add\",\"replace\"],\"default\":\"add\"}"`
	Material_id          string         `json:"material_id,omitempty" openapi:"{\"type\":\"string\",\"description\":\"intent=replace 时必填\"}"`
	Replaces_document_id string         `json:"replaces_document_id,omitempty" openapi:"{\"type\":\"string\",\"description\":\"intent=replace 时的当前版本 CAS 目标\"}"`
}

type GenerationRecord struct {
	Template_digest  *string `json:"template_digest,omitempty" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Id               string  `json:"id" openapi:"{\"type\":\"string\"}"`
	Document_id      string  `json:"document_id" openapi:"{\"type\":\"string\"}"`
	Material_id      string  `json:"material_id" openapi:"{\"type\":\"string\"}"`
	Version          int64   `json:"version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Replayed         bool    `json:"replayed" openapi:"{\"type\":\"boolean\"}"`
	Template_id      string  `json:"template_id" openapi:"{\"type\":\"string\"}"`
	Template_version string  `json:"template_version" openapi:"{\"type\":\"string\"}"`
	Digest           string  `json:"digest" openapi:"{\"type\":\"string\"}"`
	Created_at       string  `json:"created_at" openapi:"{\"type\":\"string\"}"`
}

type Remediation struct {
	Id                      string   `json:"id" openapi:"{\"type\":\"string\"}"`
	Case_id                 string   `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Run_id                  string   `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Attempt_id              string   `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Finding_ids             []string `json:"finding_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Assignee_id             string   `json:"assignee_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Due_at                  string   `json:"due_at,omitempty" openapi:"{\"type\":\"string\"}"`
	Measure                 string   `json:"measure" openapi:"{\"type\":\"string\"}"`
	Status                  string   `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"open\",\"submitted\",\"closed\",\"reopened\"]}"`
	Version                 int64    `json:"version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Document_ids            []string `json:"document_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Reason                  string   `json:"reason" openapi:"{\"type\":\"string\"}"`
	Verification_run_id     string   `json:"verification_run_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Verification_attempt_id string   `json:"verification_attempt_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Created_at              string   `json:"created_at" openapi:"{\"type\":\"string\"}"`
	Updated_at              string   `json:"updated_at" openapi:"{\"type\":\"string\"}"`
}

type RemediationInput struct {
	Run_id      string   `json:"run_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Attempt_id  string   `json:"attempt_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Finding_ids []string `json:"finding_ids" openapi:"{\"type\":\"array\",\"minItems\":1}" openapi_items:"{\"type\":\"string\"}"`
	Assignee_id string   `json:"assignee_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Due_at      string   `json:"due_at,omitempty" openapi:"{\"type\":\"string\"}"`
	Measure     string   `json:"measure" openapi:"{\"type\":\"string\",\"minLength\":1}"`
}

type RemediationSubmitInput struct {
	Document_ids     []string `json:"document_ids" openapi:"{\"type\":\"array\",\"minItems\":1}" openapi_items:"{\"type\":\"string\"}"`
	Reason           string   `json:"reason" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Expected_version int64    `json:"expected_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
}

type RemediationVerifyInput struct {
	Run_id           string `json:"run_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Attempt_id       string `json:"attempt_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Reason           string `json:"reason" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Expected_version int64  `json:"expected_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
}

type CreateReportRequest struct {
	Run_id     string `json:"run_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Attempt_id string `json:"attempt_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
}

type ReportRecord struct {
	Id                     string `json:"id" openapi:"{\"type\":\"string\"}"`
	Version                int64  `json:"version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Run_id                 string `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Attempt_id             string `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Input_hash             string `json:"input_hash" openapi:"{\"type\":\"string\"}"`
	Output_hash            string `json:"output_hash" openapi:"{\"type\":\"string\"}"`
	Decision_snapshot_hash string `json:"decision_snapshot_hash" openapi:"{\"type\":\"string\"}"`
	Digest                 string `json:"digest" openapi:"{\"type\":\"string\"}"`
	Created_at             string `json:"created_at" openapi:"{\"type\":\"string\"}"`
}

type ReportDocument struct {
	Agent_review        any    `json:"agent_review,omitempty" openapi:"{\"oneOf\":[{\"type\":\"object\",\"additionalProperties\":true},{\"type\":\"null\"}],\"description\":\"同一次执行保存的五个方面的智能审查记录；较早的执行记录可能为 null。\"}"`
	Agent_review_bytes  string `json:"agent_review_bytes,omitempty" openapi:"{\"type\":\"string\",\"contentEncoding\":\"base64\",\"contentMediaType\":\"application/json\",\"description\":\"agent_review_sha256 所校验的原始投影字节，供精确复核。\"}"`
	Agent_review_sha256 string `json:"agent_review_sha256,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\",\"description\":\"agent_review_bytes 原始字节的 SHA-256；输出摘要使用同一值。\"}"`
}

type ArchiveRequest struct {
	Report_id string `json:"report_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Reason    string `json:"reason" openapi:"{\"type\":\"string\",\"minLength\":1}"`
}

type ArchiveRecord struct {
	Id          string `json:"id" openapi:"{\"type\":\"string\"}"`
	Case_id     string `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Report_id   string `json:"report_id" openapi:"{\"type\":\"string\"}"`
	Reason      string `json:"reason" openapi:"{\"type\":\"string\"}"`
	Archived_at string `json:"archived_at" openapi:"{\"type\":\"string\"}"`
}

type EmptyObject struct {
}

type ID struct {
	Id string `json:"id" openapi:"{\"type\":\"string\"}"`
}

type Actor struct {
	Id           string `json:"id" openapi:"{\"type\":\"string\"}"`
	Display_name string `json:"display_name" openapi:"{\"type\":\"string\"}"`
	Role         string `json:"role" openapi:"{\"type\":\"string\",\"enum\":[\"admin\",\"reviewer\",\"clerk\",\"viewer\"]}"`
	Tenant_id    string `json:"tenant_id" openapi:"{\"type\":\"string\"}"`
	Org_id       string `json:"org_id" openapi:"{\"type\":\"string\"}"`
}

type Session struct {
	Actor                  Actor         `json:"actor" openapi:"{\"$ref\":\"#/components/schemas/Actor\"}"`
	Audience               string        `json:"audience" openapi:"{\"type\":\"string\",\"enum\":[\"client\",\"admin\"]}"`
	Active_context         ActiveContext `json:"active_context" openapi:"{\"$ref\":\"#/components/schemas/ActiveContext\"}"`
	Csrf_token             string        `json:"csrf_token" openapi:"{\"type\":\"string\",\"minLength\":32,\"description\":\"Private unpredictable exact-session token. Never broadcast or put in URL.\"}"`
	Context_switch_enabled bool          `json:"context_switch_enabled" openapi:"{\"type\":\"boolean\"}"`
	Principal_id           *string       `json:"principal_id" openapi:"{\"type\":\"string\",\"nullable\":true,\"description\":\"Current authenticated PostgreSQL principal UUID; null only for local demo. Actor.id remains the legacy actor ID.\"}"`
}

type LoginRequest struct {
	Username string `json:"username" openapi:"{\"type\":\"string\"}"`
	Password string `json:"password" openapi:"{\"type\":\"string\",\"writeOnly\":true}"`
	Audience string `json:"audience,omitempty" openapi:"{\"type\":\"string\",\"enum\":[\"client\",\"admin\"],\"description\":\"缺省为 client；admin 需要当前平台管理权限。\"}"`
}

type CreateCaseRequest struct {
	Title         string `json:"title" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":120,\"description\":\"服务端去除首尾空白后按 Unicode 码点计数。\"}"`
	Contract_type string `json:"contract_type" openapi:"{\"type\":\"string\",\"pattern\":\"^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$\",\"description\":\"扩展合同类型须对应本租户已发布且生效的规则包；旧版未指定业务范围的类型仍可使用。\"}"`
	Business_line string `json:"business_line,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$\",\"description\":\"与 scenario 同时提供；两者均省略时记录为 unspecified，不从客户端推断租户。扩展范围须有本租户已发布且生效的规则包。\"}"`
	Scenario      string `json:"scenario,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$\",\"description\":\"与 business_line 同时提供；云服务使用 service 合同类型，扩展场景须在已发布规则包中声明。\"}"`
}

type AddMemberRequest struct {
	Actor_id string `json:"actor_id" openapi:"{\"type\":\"string\"}"`
}

type DecisionRequest struct {
	Action           string `json:"action" openapi:"{\"type\":\"string\",\"enum\":[\"confirm_risk\",\"false_positive\",\"insufficient_evidence\",\"accept_residual\"]}"`
	Reason           string `json:"reason" openapi:"{\"type\":\"string\",\"minLength\":2,\"maxLength\":1000,\"description\":\"服务端去除首尾空白后按 Unicode 码点计数。\"}"`
	Expected_version int64  `json:"expected_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
}

type Error struct {
	Error ErrorError `json:"error" openapi:"{\"type\":\"object\",\"required\":[\"code\",\"message\",\"retryable\"],\"additionalProperties\":false}"`
}

type RunSummary struct {
	Id         string `json:"id" openapi:"{\"type\":\"string\"}"`
	State      string `json:"state" openapi:"{\"type\":\"string\",\"description\":\"持久任务受理后，审查状态为 accepted；任务在 worker_jobs 中以 queued 排队，Worker 领取后变为 running。随后状态反映执行结果：completed、awaiting_human、partial、failed、cancelled 或 interrupted。租约过期后，其他 Worker 可以用新代次接管，旧代次的结果会被拒绝；这不代表跨故障域高可用或灾难恢复。\"}"`
	Updated_at string `json:"updated_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type CaseSummary struct {
	Id                string `json:"id" openapi:"{\"type\":\"string\"}"`
	Title             string `json:"title" openapi:"{\"type\":\"string\"}"`
	Contract_type     string `json:"contract_type" openapi:"{\"type\":\"string\"}"`
	Document_count    int64  `json:"document_count" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Pending_decisions int64  `json:"pending_decisions" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Latest_run        any    `json:"latest_run" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/RunSummary\"},{\"type\":\"null\"}]}"`
	Updated_at        string `json:"updated_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Business_line     string `json:"business_line" openapi:"{\"type\":\"string\"}"`
	Scenario          string `json:"scenario" openapi:"{\"type\":\"string\"}"`
	Business_status   string `json:"business_status" openapi:"{\"type\":\"string\"}"`
	Archived_at       any    `json:"archived_at" openapi:"{\"anyOf\":[{\"type\":\"string\",\"format\":\"date-time\"},{\"type\":\"null\"}]}"`
	Case_number       string `json:"case_number,omitempty" openapi:"{\"type\":\"string\",\"description\":\"可编辑的案件业务编号，不替代 id；仅在授权资料存在时返回。\"}"`
	Customer          string `json:"customer,omitempty" openapi:"{\"type\":\"string\"}"`
	Supplier          string `json:"supplier,omitempty" openapi:"{\"type\":\"string\"}"`
	Owner_name        string `json:"owner_name,omitempty" openapi:"{\"type\":\"string\"}"`
}

type CaseList struct {
	Items []CaseSummary `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/CaseSummary\"}"`
}

type ParsedDocument struct {
	Id                    string `json:"id" openapi:"{\"type\":\"string\"}"`
	Document_id           string `json:"document_id" openapi:"{\"type\":\"string\"}"`
	Original_digest       string `json:"original_digest" openapi:"{\"type\":\"string\"}"`
	Parser_id             string `json:"parser_id" openapi:"{\"type\":\"string\"}"`
	Parser_version        string `json:"parser_version" openapi:"{\"type\":\"string\"}"`
	Config_hash           string `json:"config_hash" openapi:"{\"type\":\"string\"}"`
	Normalization_version string `json:"normalization_version" openapi:"{\"type\":\"string\"}"`
	Normalized_digest     any    `json:"normalized_digest" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Ir_digest             any    `json:"ir_digest" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Artifact_digest       string `json:"artifact_digest" openapi:"{\"type\":\"string\"}"`
	Created_at            string `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Status                string `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"ready\",\"failed\"]}"`
}

type Document struct {
	Id                     string `json:"id" openapi:"{\"type\":\"string\"}"`
	Role                   string `json:"role" openapi:"{\"type\":\"string\",\"enum\":[\"procurement\",\"award\",\"draft_contract\",\"attachment\"]}"`
	Filename               string `json:"filename" openapi:"{\"type\":\"string\"}"`
	Media_type             string `json:"media_type" openapi:"{\"type\":\"string\"}"`
	Digest                 string `json:"digest" openapi:"{\"type\":\"string\"}"`
	Size                   int64  `json:"size" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Parse_status           string `json:"parse_status" openapi:"{\"type\":\"string\",\"enum\":[\"pending\",\"ready\",\"failed\"]}"`
	Parse_error            any    `json:"parse_error" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Created_at             string `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Superseded             bool   `json:"superseded" openapi:"{\"type\":\"boolean\"}"`
	Coordinate_space       string `json:"coordinate_space,omitempty" openapi:"{\"type\":\"string\",\"const\":\"unicode_codepoint\"}"`
	Normalized_text_digest string `json:"normalized_text_digest,omitempty" openapi:"{\"type\":\"string\"}"`
	Parsed_document        any    `json:"parsed_document" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/ParsedDocument\"},{\"type\":\"null\"}]}"`
}

type TextOffset struct {
	Start int64 `json:"start" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	End   int64 `json:"end" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
}

type Clause struct {
	Id          string     `json:"id" openapi:"{\"type\":\"string\"}"`
	Heading     string     `json:"heading" openapi:"{\"type\":\"string\"}"`
	Text_offset TextOffset `json:"text_offset" openapi:"{\"$ref\":\"#/components/schemas/TextOffset\"}"`
	Page        any        `json:"page" openapi:"{\"anyOf\":[{\"type\":\"integer\",\"minimum\":1},{\"type\":\"null\"}]}"`
}

type ReviewTableCell struct {
	Table_id    string     `json:"table_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Row         int64      `json:"row" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Column      int64      `json:"column" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Text_offset TextOffset `json:"text_offset" openapi:"{\"$ref\":\"#/components/schemas/TextOffset\"}"`
}

type ReviewDocument struct {
	Id                 string            `json:"id" openapi:"{\"type\":\"string\"}"`
	Role               string            `json:"role" openapi:"{\"type\":\"string\",\"enum\":[\"procurement\",\"award\",\"draft_contract\",\"attachment\"]}"`
	Filename           string            `json:"filename" openapi:"{\"type\":\"string\"}"`
	Media_type         string            `json:"media_type" openapi:"{\"type\":\"string\"}"`
	Size               int64             `json:"size" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Parse_status       string            `json:"parse_status" openapi:"{\"type\":\"string\",\"enum\":[\"pending\",\"ready\",\"failed\"]}"`
	Parse_error        any               `json:"parse_error" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Created_at         string            `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Superseded         bool              `json:"superseded" openapi:"{\"type\":\"boolean\"}"`
	Coordinate_space   string            `json:"coordinate_space,omitempty" openapi:"{\"type\":\"string\",\"const\":\"unicode_codepoint\"}"`
	Text               any               `json:"text" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Clauses            []Clause          `json:"clauses" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/Clause\"}"`
	Table_cells        []ReviewTableCell `json:"table_cells,omitempty" openapi:"{\"type\":\"array\",\"minItems\":1,\"maxItems\":4096}" openapi_items:"{\"$ref\":\"#/components/schemas/ReviewTableCell\"}"`
	Parsed_document    any               `json:"parsed_document" openapi:"{\"type\":\"null\"}"`
	Parsed_document_id any               `json:"parsed_document_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
}

type FindingCounts struct {
	Total        int64 `json:"total" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Undecided    int64 `json:"undecided" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Conflict     int64 `json:"conflict" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Insufficient int64 `json:"insufficient" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
}

type Activity struct {
	Id      string `json:"id" openapi:"{\"type\":\"string\"}"`
	At      string `json:"at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Summary string `json:"summary" openapi:"{\"type\":\"string\"}"`
}

type CaseDetail struct {
	Id                                       string                      `json:"id" openapi:"{\"type\":\"string\"}"`
	Materials                                []MaterialProjection        `json:"materials,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/MaterialProjection\"}"`
	Material_versions                        []MaterialVersionProjection `json:"material_versions,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/MaterialVersionProjection\"}"`
	Material_selection                       MaterialSelectionProjection `json:"material_selection,omitempty" openapi:"{\"$ref\":\"#/components/schemas/MaterialSelectionProjection\"}"`
	Business_line                            string                      `json:"business_line" openapi:"{\"type\":\"string\"}"`
	Scenario                                 string                      `json:"scenario" openapi:"{\"type\":\"string\"}"`
	Business_status                          string                      `json:"business_status" openapi:"{\"type\":\"string\"}"`
	Archived_at                              any                         `json:"archived_at" openapi:"{\"anyOf\":[{\"type\":\"string\",\"format\":\"date-time\"},{\"type\":\"null\"}]}"`
	Generations                              []GenerationRecord          `json:"generations" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/GenerationRecord\"}"`
	Remediations                             []Remediation               `json:"remediations" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/Remediation\"}"`
	Reports                                  []ReportRecord              `json:"reports" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ReportRecord\"}"`
	Archives                                 []ArchiveRecord             `json:"archives" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ArchiveRecord\"}"`
	Title                                    string                      `json:"title" openapi:"{\"type\":\"string\"}"`
	Contract_type                            string                      `json:"contract_type" openapi:"{\"type\":\"string\"}"`
	Document_count                           int64                       `json:"document_count" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Pending_decisions                        int64                       `json:"pending_decisions" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Latest_run                               any                         `json:"latest_run" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/RunSummary\"},{\"type\":\"null\"}]}"`
	Updated_at                               string                      `json:"updated_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Created_at                               string                      `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Documents                                []Document                  `json:"documents" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/Document\"}"`
	Revision_pending                         bool                        `json:"revision_pending" openapi:"{\"type\":\"boolean\"}"`
	Configuration_pending                    bool                        `json:"configuration_pending" openapi:"{\"type\":\"boolean\"}"`
	Subject_context_changed_after_latest_run bool                        `json:"subject_context_changed_after_latest_run" openapi:"{\"type\":\"boolean\",\"description\":\"当前主体上下文与最近一次审查冻结的主体上下文不同，需要发起新审查。\"}"`
	Finding_counts                           any                         `json:"finding_counts" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/FindingCounts\"},{\"type\":\"null\"}]}"`
	Activity                                 []Activity                  `json:"activity" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/Activity\"}"`
	Members                                  []Actor                     `json:"members" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/Actor\"}"`
}

type Anchor struct {
	Id                  string   `json:"id" openapi:"{\"type\":\"string\"}"`
	Document_version_id string   `json:"document_version_id" openapi:"{\"type\":\"string\"}"`
	Quote               string   `json:"quote" openapi:"{\"type\":\"string\"}"`
	Status              string   `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"located\",\"missing\",\"unlocatable\"]}"`
	Page                any      `json:"page" openapi:"{\"anyOf\":[{\"type\":\"integer\",\"minimum\":1},{\"type\":\"null\"}]}"`
	Text_offset         any      `json:"text_offset" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/TextOffset\"},{\"type\":\"null\"}]}"`
	Bbox                any      `json:"bbox" openapi:"{\"type\":\"null\",\"description\":\"当前 API 不输出推测的 PDF 边界框。\"}"`
	Element_id          any      `json:"element_id" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Mismatch_reason     any      `json:"mismatch_reason" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Parsed_document_id  any      `json:"parsed_document_id" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Observation_labels  []string `json:"observation_labels,omitempty" openapi:"{\"type\":\"array\",\"description\":\"付款与结算覆盖中该原句支持的观察项。\"}" openapi_items:"{\"type\":\"string\"}"`
}

type Decision struct {
	Id              string `json:"id" openapi:"{\"type\":\"string\"}"`
	Action          string `json:"action" openapi:"{\"type\":\"string\"}"`
	Reason          string `json:"reason" openapi:"{\"type\":\"string\"}"`
	Actor           string `json:"actor" openapi:"{\"type\":\"string\"}"`
	Decided_at      string `json:"decided_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Old_disposition string `json:"old_disposition" openapi:"{\"type\":\"string\"}"`
	New_disposition string `json:"new_disposition" openapi:"{\"type\":\"string\"}"`
}

type PriorDecision struct {
	Id         string `json:"id" openapi:"{\"type\":\"string\"}"`
	Action     string `json:"action" openapi:"{\"type\":\"string\"}"`
	Reason     string `json:"reason" openapi:"{\"type\":\"string\"}"`
	Actor      string `json:"actor" openapi:"{\"type\":\"string\"}"`
	Decided_at string `json:"decided_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type MaterialProjection struct {
	Material_id         string `json:"material_id" openapi:"{\"type\":\"string\"}"`
	Role                string `json:"role" openapi:"{\"type\":\"string\",\"enum\":[\"procurement\",\"award\",\"draft_contract\",\"attachment\"]}"`
	Purpose             string `json:"purpose" openapi:"{\"type\":\"string\",\"enum\":[\"primary_contract\",\"supplement\",\"procurement\",\"award\",\"acceptance\",\"invoice\",\"correspondence\",\"other\"]}"`
	Legacy_status       string `json:"legacy_status" openapi:"{\"type\":\"string\",\"enum\":[\"native\",\"pending_confirmation\",\"confirmed\"]}"`
	Legacy_selected     bool   `json:"legacy_selected" openapi:"{\"type\":\"boolean\"}"`
	Selected            bool   `json:"selected" openapi:"{\"type\":\"boolean\"}"`
	Current_document_id string `json:"current_document_id" openapi:"{\"type\":\"string\"}"`
	Current_version     int64  `json:"current_version" openapi:"{\"type\":\"integer\"}"`
}

type MaterialSelectionInput struct {
	Version      int64    `json:"version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Document_ids []string `json:"document_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\",\"minLength\":1}"`
}

type MaterialVersionProjection struct {
	Material_id          string `json:"material_id" openapi:"{\"type\":\"string\"}"`
	Version              int64  `json:"version" openapi:"{\"type\":\"integer\"}"`
	Document_id          string `json:"document_id" openapi:"{\"type\":\"string\"}"`
	Previous_document_id any    `json:"previous_document_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Created_at           string `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type MaterialSelectionProjection struct {
	Version                int64    `json:"version" openapi:"{\"type\":\"integer\"}"`
	Status                 string   `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"pending_confirmation\",\"confirmed\",\"not_applicable\"]}"`
	Document_ids           []string `json:"document_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Candidate_document_ids []string `json:"candidate_document_ids" openapi:"{\"type\":\"array\",\"description\":\"仅pending_confirmation时提供的服务端候选；不能视为已确认材料。\"}" openapi_items:"{\"type\":\"string\"}"`
	Primary_material_id    any      `json:"primary_material_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
}

type Finding struct {
	Severity               any        `json:"severity,omitempty" openapi:"{\"type\":[\"string\",\"null\"],\"enum\":[\"high\",\"medium\",\"low\",\"info\",null],\"description\":\"根据本次审查保存的适用制度独立分级，不会从规则比较结果或技术状态自动推导。历史记录未分级时为 null。\"}"`
	Severity_source        any        `json:"severity_source,omitempty" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/SeveritySource\"},{\"type\":\"null\"}]}"`
	Id                     string     `json:"id" openapi:"{\"type\":\"string\"}"`
	Origin                 string     `json:"origin" openapi:"{\"type\":\"string\"}"`
	Domain                 string     `json:"domain" openapi:"{\"type\":\"string\",\"description\":\"现有有限核验规则域，不等同目标产品的五个审计视角。\"}"`
	Claim                  string     `json:"claim" openapi:"{\"type\":\"string\"}"`
	Relation               string     `json:"relation" openapi:"{\"type\":\"string\",\"enum\":[\"compatible\",\"conflict\",\"insufficient\",\"not_applicable\"]}"`
	Confidence             any        `json:"confidence" openapi:"{\"type\":\"null\"}"`
	Evidence               []Anchor   `json:"evidence" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/Anchor\"}"`
	Disposition_suggestion any        `json:"disposition_suggestion" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Unverified_reason      any        `json:"unverified_reason" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Version                int64      `json:"version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Decisions              []Decision `json:"decisions" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/Decision\"}"`
	Revision_mark          any        `json:"revision_mark" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
}

type Run struct {
	Id              string `json:"id" openapi:"{\"type\":\"string\"}"`
	State           string `json:"state" openapi:"{\"type\":\"string\",\"description\":\"持久任务受理后，审查状态为 accepted；任务在 worker_jobs 中以 queued 排队，Worker 领取后变为 running。随后状态反映执行结果：completed、awaiting_human、partial、failed、cancelled 或 interrupted。租约过期后，其他 Worker 可以用新代次接管，旧代次的结果会被拒绝；这不代表跨故障域高可用或灾难恢复。\"}"`
	Updated_at      string `json:"updated_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Case_id         string `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Started_at      string `json:"started_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Partial_reason  any    `json:"partial_reason" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Failure_message any    `json:"failure_message" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
}

type FrozenPlannerIdentity struct {
	Mode                   string `json:"mode" openapi:"{\"type\":\"string\",\"enum\":[\"fixed_chain\",\"deterministic_planner\",\"model_fixture\",\"model_live\"]}"`
	Configuration_id       string `json:"configuration_id" openapi:"{\"type\":\"string\"}"`
	Model_configuration_id any    `json:"model_configuration_id" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Prompt_version         string `json:"prompt_version" openapi:"{\"type\":\"string\"}"`
	Schema_version         string `json:"schema_version" openapi:"{\"type\":\"string\"}"`
	Runtime_version        string `json:"runtime_version" openapi:"{\"type\":\"string\"}"`
	Tool_catalog_version   string `json:"tool_catalog_version" openapi:"{\"type\":\"string\"}"`
	Max_rounds             int64  `json:"max_rounds" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
}

type Snapshot struct {
	Adopted_playbook        *AdoptedPlaybookView   `json:"adopted_playbook,omitempty" openapi:"{\"$ref\":\"#/components/schemas/AdoptedPlaybookView\"}"`
	Adopted_tenant_config   any                    `json:"adopted_tenant_config" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/AdoptedTenantConfigIdentity\"},{\"type\":\"null\"}],\"description\":\"该次新运行实际冻结的租户配置版本；历史未记录时为null，不从当前配置推断。\"}"`
	Document_ids            []string               `json:"document_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Parsed_document_ids     []string               `json:"parsed_document_ids,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Parse_selection_hash    string                 `json:"parse_selection_hash,omitempty" openapi:"{\"type\":\"string\"}"`
	Parser_configuration_id string                 `json:"parser_configuration_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Rule_set_hash           string                 `json:"rule_set_hash" openapi:"{\"type\":\"string\"}"`
	Playbook_hash           string                 `json:"playbook_hash" openapi:"{\"type\":\"string\"}"`
	Model_ref               any                    `json:"model_ref" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Comparator_ref          any                    `json:"comparator_ref" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Review_scope            ReviewScopeIdentity    `json:"review_scope,omitempty" openapi:"{\"$ref\":\"#/components/schemas/ReviewScopeIdentity\"}"`
	Planner                 *FrozenPlannerIdentity `json:"planner,omitempty" openapi:"{\"$ref\":\"#/components/schemas/FrozenPlannerIdentity\"}"`
	Governed_knowledge      any                    `json:"governed_knowledge" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/ReviewKnowledgeSnapshot\"},{\"type\":\"null\"}]}"`
}

type Evaluation struct {
	Id            string   `json:"id" openapi:"{\"type\":\"string\"}"`
	Domain        string   `json:"domain" openapi:"{\"type\":\"string\"}"`
	Relation      string   `json:"relation" openapi:"{\"type\":\"string\",\"enum\":[\"compatible\",\"conflict\",\"insufficient\",\"not_applicable\"]}"`
	Rule_version  string   `json:"rule_version" openapi:"{\"type\":\"string\"}"`
	Reason        string   `json:"reason" openapi:"{\"type\":\"string\"}"`
	Finding_id    any      `json:"finding_id" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Rule_id       string   `json:"rule_id" openapi:"{\"type\":\"string\"}"`
	Capability_id string   `json:"capability_id" openapi:"{\"type\":\"string\"}"`
	Reason_code   string   `json:"reason_code" openapi:"{\"type\":\"string\"}"`
	Fact_ids      []string `json:"fact_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Object_refs   []string `json:"object_refs" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Evidence      []Anchor `json:"evidence,omitempty" openapi:"{\"type\":\"array\",\"description\":\"可定位的付款与结算原文引用，属于检查覆盖，不是风险发现。\"}" openapi_items:"{\"$ref\":\"#/components/schemas/Anchor\"}"`
}

type AuditEvent struct {
	Event_id        string   `json:"event_id" openapi:"{\"type\":\"string\"}"`
	Run_id          string   `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Actor           string   `json:"actor" openapi:"{\"type\":\"string\"}"`
	Seq             int64    `json:"seq" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Event_type      string   `json:"event_type" openapi:"{\"type\":\"string\"}"`
	Prev_hash       string   `json:"prev_hash" openapi:"{\"type\":\"string\"}"`
	Hash            string   `json:"hash" openapi:"{\"type\":\"string\"}"`
	Correlation_ids []string `json:"correlation_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
}

type Revision struct {
	Mark                string   `json:"mark" openapi:"{\"type\":\"string\",\"enum\":[\"新增\",\"持续\",\"消除\",\"未能判断\"]}"`
	Finding_id          any      `json:"finding_id" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Previous_finding_id any      `json:"previous_finding_id" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Domain              string   `json:"domain" openapi:"{\"type\":\"string\"}"`
	Relation            string   `json:"relation" openapi:"{\"type\":\"string\"}"`
	Claim               string   `json:"claim" openapi:"{\"type\":\"string\"}"`
	Evidence            []Anchor `json:"evidence" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/Anchor\"}"`
	Prior_decision      any      `json:"prior_decision" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/PriorDecision\"},{\"type\":\"null\"}]}"`
}

type Workspace struct {
	Run                        Run                         `json:"run" openapi:"{\"$ref\":\"#/components/schemas/Run\"}"`
	Documents                  []ReviewDocument            `json:"documents" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ReviewDocument\"}"`
	Findings                   []Finding                   `json:"findings" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/Finding\"}"`
	Evaluations                []Evaluation                `json:"evaluations" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/Evaluation\"}"`
	Snapshot                   BusinessSnapshot            `json:"snapshot" openapi:"{\"$ref\":\"#/components/schemas/BusinessSnapshot\"}"`
	Legal_authorities          FrozenLegalReviewProjection `json:"legal_authorities,omitempty" openapi:"{\"$ref\":\"#/components/schemas/FrozenLegalReviewProjection\"}"`
	Audit_events               []AuditEvent                `json:"audit_events" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/AuditEvent\"}"`
	Previous_run_id            any                         `json:"previous_run_id" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Revision_comparison_source any                         `json:"revision_comparison_source,omitempty" openapi:"{\"type\":\"object\",\"required\":[\"current\",\"previous\"],\"additionalProperties\":false,\"properties\":{\"current\":{\"type\":\"object\",\"required\":[\"case_id\",\"run_id\",\"attempt_id\"],\"additionalProperties\":false,\"properties\":{\"case_id\":{\"type\":\"string\",\"minLength\":1},\"run_id\":{\"type\":\"string\",\"minLength\":1},\"attempt_id\":{\"type\":\"string\",\"minLength\":1}}},\"previous\":{\"type\":\"object\",\"required\":[\"case_id\",\"run_id\",\"attempt_id\"],\"additionalProperties\":false,\"properties\":{\"case_id\":{\"type\":\"string\",\"minLength\":1},\"run_id\":{\"type\":\"string\",\"minLength\":1},\"attempt_id\":{\"type\":\"string\",\"minLength\":1}}}}}"`
	Revision_comparison_reason any                         `json:"revision_comparison_reason" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
	Revisions                  []Revision                  `json:"revisions" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/Revision\"}"`
	Execution                  any                         `json:"execution" openapi:"{\"type\":\"null\"}"`
	Review_attempts            any                         `json:"review_attempts" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/BusinessAttempts\"},{\"type\":\"null\"}]}"`
	Agent_review               any                         `json:"agent_review" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/BusinessAgentReview\"},{\"type\":\"null\"}]}"`
	Contract_facts             any                         `json:"contract_facts" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/ContractFactsProjection\"},{\"type\":\"null\"}],\"description\":\"单合同事实建议；独立于五域审查，不构成风险结论。\"}"`
	Business_events            []BusinessAuditEvent        `json:"business_events" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/BusinessAuditEvent\"}"`
}

type ReviewAccepted struct {
	Id         string `json:"id" openapi:"{\"type\":\"string\"}"`
	Attempt_id any    `json:"attempt_id" openapi:"{\"anyOf\":[{\"type\":\"string\"},{\"type\":\"null\"}]}"`
}

type NewReviewJobAccepted struct {
	Id         string `json:"id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Attempt_id string `json:"attempt_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Job_id     string `json:"job_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
}

type KnowledgeReadIdentity struct {
	Knowledge_id   string `json:"knowledge_id" openapi:"{\"type\":\"string\"}"`
	Version_id     string `json:"version_id" openapi:"{\"type\":\"string\"}"`
	Content_sha256 string `json:"content_sha256" openapi:"{\"type\":\"string\"}"`
	Text_sha256    string `json:"text_sha256" openapi:"{\"type\":\"string\"}"`
	Start          int64  `json:"start" openapi:"{\"type\":\"integer\"}"`
	End            int64  `json:"end" openapi:"{\"type\":\"integer\"}"`
}

type KnowledgeReadRecord struct {
	Knowledge_id   string `json:"knowledge_id" openapi:"{\"type\":\"string\"}"`
	Version_id     string `json:"version_id" openapi:"{\"type\":\"string\"}"`
	Content_sha256 string `json:"content_sha256" openapi:"{\"type\":\"string\"}"`
	Round          int64  `json:"round" openapi:"{\"type\":\"integer\"}"`
	Start          int64  `json:"start" openapi:"{\"type\":\"integer\"}"`
	End            int64  `json:"end" openapi:"{\"type\":\"integer\"}"`
	Bytes          int64  `json:"bytes" openapi:"{\"type\":\"integer\"}"`
	Status         string `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"completed\",\"failed\"]}"`
	Text_sha256    string `json:"text_sha256" openapi:"{\"type\":\"string\"}"`
}

type ReviewDiagnosticsEvidenceItem struct {
	Finding_id string                                     `json:"finding_id" openapi:"{\"type\":\"string\"}"`
	Anchors    []ReviewDiagnosticsEvidenceItemAnchorsItem `json:"anchors" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"id\",\"document_id\",\"parsed_document_id\",\"normalized_digest\"]}"`
}

type WorkbenchDashboardProgressItem struct {
	Status string `json:"status" openapi:"{\"type\":\"string\"}"`
	Count  int64  `json:"count" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
}

type WorkbenchDashboardRisksItem struct {
	Severity string `json:"severity" openapi:"{\"type\":\"string\",\"enum\":[\"high\",\"medium\",\"low\",\"info\",\"unrated\"]}"`
	Count    int64  `json:"count" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
}

type ErrorError struct {
	Code         string   `json:"code" openapi:"{\"type\":\"string\"}"`
	Message      string   `json:"message" openapi:"{\"type\":\"string\"}"`
	Retryable    bool     `json:"retryable" openapi:"{\"type\":\"boolean\"}"`
	Next_actions []string `json:"next_actions,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\",\"enum\":[\"separate_case\",\"explicit_replace\"]}"`
}

type ReviewDiagnosticsEvidenceItemAnchorsItem struct {
	Id                 string `json:"id" openapi:"{\"type\":\"string\"}"`
	Document_id        string `json:"document_id" openapi:"{\"type\":\"string\"}"`
	Parsed_document_id any    `json:"parsed_document_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Normalized_digest  any    `json:"normalized_digest" openapi:"{\"type\":[\"string\",\"null\"]}"`
}
