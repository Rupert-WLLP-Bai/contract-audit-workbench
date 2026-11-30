// File metadata (manifest mirror):
// Purpose: Defines HTTP wire schemas for approval rounds, tasks, decisions, and workflow templates.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-26
// Updated: 2026-11-26
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package contracts

type ApprovalInboxItem struct {
	View                      string   `json:"view" openapi:"{\"type\":\"string\",\"enum\":[\"todo\",\"done\",\"initiated\"]}"`
	Contract_id               string   `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_name             string   `json:"contract_name" openapi:"{\"type\":\"string\"}"`
	Contract_number           any      `json:"contract_number" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Contract_state            string   `json:"contract_state" openapi:"{\"type\":\"string\"}"`
	Contract_revision_id      string   `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Approval_round_id         string   `json:"approval_round_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Round_number              int64    `json:"round_number" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Round_state               string   `json:"round_state" openapi:"{\"type\":\"string\",\"enum\":[\"in_review\",\"returned\",\"withdrawn\",\"approved\",\"terminated\"]}"`
	Round_started_at          string   `json:"round_started_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Round_ended_at            any      `json:"round_ended_at" openapi:"{\"type\":[\"string\",\"null\"],\"format\":\"date-time\"}"`
	Task_id                   any      `json:"task_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Node_order                any      `json:"node_order" openapi:"{\"type\":[\"integer\",\"null\"],\"minimum\":1}"`
	Node_code                 any      `json:"node_code" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Role_code                 any      `json:"role_code" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Assignee_subject_id       any      `json:"assignee_subject_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Assignee_display          any      `json:"assignee_display" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Task_state                any      `json:"task_state" openapi:"{\"anyOf\":[{\"type\":\"string\",\"enum\":[\"queued\",\"active\",\"approved\",\"returned\",\"cancelled\"]},{\"type\":\"null\"}]}"`
	Task_row_version          any      `json:"task_row_version" openapi:"{\"type\":[\"integer\",\"null\"],\"minimum\":1}"`
	Task_activated_at         any      `json:"task_activated_at" openapi:"{\"type\":[\"string\",\"null\"],\"format\":\"date-time\"}"`
	Task_decided_at           any      `json:"task_decided_at" openapi:"{\"type\":[\"string\",\"null\"],\"format\":\"date-time\"}"`
	Decision_id               any      `json:"decision_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Decision_action           any      `json:"decision_action" openapi:"{\"anyOf\":[{\"type\":\"string\",\"enum\":[\"approve\",\"return\"]},{\"type\":\"null\"}]}"`
	Decision_actor_subject_id any      `json:"decision_actor_subject_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Decision_actor_display    any      `json:"decision_actor_display" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Decision_opinion          any      `json:"decision_opinion" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Decision_decided_at       any      `json:"decision_decided_at" openapi:"{\"type\":[\"string\",\"null\"],\"format\":\"date-time\"}"`
	Allowed_actions           []string `json:"allowed_actions" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\",\"enum\":[\"approve\",\"return\"]}"`
}

type ApprovalInboxPage struct {
	Items       []ApprovalInboxItem `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ApprovalInboxItem\"}"`
	Next_cursor any                 `json:"next_cursor" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Has_more    bool                `json:"has_more" openapi:"{\"type\":\"boolean\"}"`
}

type ApprovalRoundReadSummary struct {
	Approval_round_id         string `json:"approval_round_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Round_number              int64  `json:"round_number" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Contract_revision_id      string `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	State                     string `json:"state" openapi:"{\"type\":\"string\",\"enum\":[\"in_review\",\"returned\",\"withdrawn\",\"approved\",\"terminated\"]}"`
	Workflow_template_id      string `json:"workflow_template_id" openapi:"{\"type\":\"string\"}"`
	Workflow_template_version string `json:"workflow_template_version" openapi:"{\"type\":\"string\"}"`
	Initiated_by              string `json:"initiated_by" openapi:"{\"type\":\"string\"}"`
	Initiated_by_display      string `json:"initiated_by_display" openapi:"{\"type\":\"string\"}"`
	Started_at                string `json:"started_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Ended_at                  any    `json:"ended_at" openapi:"{\"type\":[\"string\",\"null\"],\"format\":\"date-time\"}"`
	Previous_round_id         any    `json:"previous_round_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Row_version               int64  `json:"row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
}

type ApprovalReadTask struct {
	Task_id             string `json:"task_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Node_order          int64  `json:"node_order" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Node_code           string `json:"node_code" openapi:"{\"type\":\"string\"}"`
	Role_code           string `json:"role_code" openapi:"{\"type\":\"string\"}"`
	Assignee_subject_id string `json:"assignee_subject_id" openapi:"{\"type\":\"string\"}"`
	Assignee_display    string `json:"assignee_display" openapi:"{\"type\":\"string\"}"`
	State               string `json:"state" openapi:"{\"type\":\"string\",\"enum\":[\"queued\",\"active\",\"approved\",\"returned\",\"cancelled\"]}"`
	Row_version         int64  `json:"row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Activated_at        any    `json:"activated_at" openapi:"{\"type\":[\"string\",\"null\"],\"format\":\"date-time\"}"`
	Decided_at          any    `json:"decided_at" openapi:"{\"type\":[\"string\",\"null\"],\"format\":\"date-time\"}"`
}

type ApprovalReadDecision struct {
	Decision_id      string `json:"decision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Task_id          string `json:"task_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Node_order       int64  `json:"node_order" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Node_code        string `json:"node_code" openapi:"{\"type\":\"string\"}"`
	Action           string `json:"action" openapi:"{\"type\":\"string\",\"enum\":[\"approve\",\"return\"]}"`
	Actor_subject_id string `json:"actor_subject_id" openapi:"{\"type\":\"string\"}"`
	Actor_display    string `json:"actor_display" openapi:"{\"type\":\"string\"}"`
	Opinion          string `json:"opinion" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":2000}"`
	Decided_at       string `json:"decided_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ApprovalRoundReadDetail struct {
	Adopted_playbook        *AdoptedPlaybookView     `json:"adopted_playbook,omitempty" openapi:"{\"$ref\":\"#/components/schemas/AdoptedPlaybookView\"}"`
	Contract_id             string                   `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_name           string                   `json:"contract_name" openapi:"{\"type\":\"string\"}"`
	Contract_number         any                      `json:"contract_number" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Contract_state          string                   `json:"contract_state" openapi:"{\"type\":\"string\"}"`
	Contract_row_version    int64                    `json:"contract_row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Current_revision_id     any                      `json:"current_revision_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Round                   ApprovalRoundReadSummary `json:"round" openapi:"{\"$ref\":\"#/components/schemas/ApprovalRoundReadSummary\"}"`
	Tasks                   []ApprovalReadTask       `json:"tasks" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ApprovalReadTask\"}"`
	Decisions               []ApprovalReadDecision   `json:"decisions" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ApprovalReadDecision\"}"`
	Active_task_id          any                      `json:"active_task_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Risk_disposition_state  string                   `json:"risk_disposition_state" openapi:"{\"type\":\"string\"}"`
	Risk_disposition_reason string                   `json:"risk_disposition_reason,omitempty" openapi:"{\"type\":\"string\"}"`
	Previous_round          any                      `json:"previous_round" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/ApprovalRoundReadSummary\"},{\"type\":\"null\"}]}"`
	Revision_changed        bool                     `json:"revision_changed" openapi:"{\"type\":\"boolean\"}"`
	Revision_diff           any                      `json:"revision_diff" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/ContractVersionDiff\"},{\"type\":\"null\"}]}"`
	Allowed_actions         []string                 `json:"allowed_actions" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\",\"enum\":[\"approve\",\"return\"]}"`
}

type ApprovalTaskReadDetail struct {
	Selected_task_id string                    `json:"selected_task_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Round_detail     ApprovalRoundReadDetail   `json:"round_detail" openapi:"{\"$ref\":\"#/components/schemas/ApprovalRoundReadDetail\"}"`
	Materials        []ContractVersionMaterial `json:"materials" openapi:"{\"type\":\"array\",\"description\":\"冻结版本材料与该任务提交时白名单的交集；空数组表示默认拒绝，不回退为全部材料。\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractVersionMaterial\"}"`
}

type ApprovalRoundHistoryItem struct {
	Round          ApprovalRoundReadSummary `json:"round" openapi:"{\"$ref\":\"#/components/schemas/ApprovalRoundReadSummary\"}"`
	Active_task    any                      `json:"active_task" openapi:"{\"anyOf\":[{\"$ref\":\"#/components/schemas/ApprovalReadTask\"},{\"type\":\"null\"}]}"`
	Task_count     int64                    `json:"task_count" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Decision_count int64                    `json:"decision_count" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
}

type ApprovalRoundHistoryPage struct {
	Items       []ApprovalRoundHistoryItem `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ApprovalRoundHistoryItem\"}"`
	Next_cursor any                        `json:"next_cursor" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Has_more    bool                       `json:"has_more" openapi:"{\"type\":\"boolean\"}"`
}

type ApprovalDecisionRequest struct {
	Decision                   string `json:"decision" openapi:"{\"type\":\"string\",\"enum\":[\"approve\",\"return\"]}"`
	Comment                    string `json:"comment,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":2000,\"description\":\"退回时必填，最多 2000 字符。\"}"`
	Expected_round_row_version int64  `json:"expected_round_row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Credential                 string `json:"credential,omitempty" openapi:"{\"type\":\"string\",\"description\":\"启用审批内部凭证时必填；由 credentials 接口签发，绑定任务、冻结版本与行版本。\"}"`
}

type ApprovalCredentialRequest struct {
}

type ApprovalCredentialClaims struct {
	Task_id              string `json:"task_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_id          string `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Approval_round_id    string `json:"approval_round_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_revision_id string `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Revision_number      int64  `json:"revision_number" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Snapshot_digest      string `json:"snapshot_digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[a-f0-9]{64}$\"}"`
	Task_row_version     int64  `json:"task_row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Contract_row_version int64  `json:"contract_row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Amount_limit         string `json:"amount_limit" openapi:"{\"type\":\"string\"}"`
	Currency             string `json:"currency" openapi:"{\"type\":\"string\",\"pattern\":\"^[A-Z]{3}$\"}"`
	Role                 string `json:"role" openapi:"{\"type\":\"string\"}"`
	Org_id               string `json:"org_id" openapi:"{\"type\":\"string\"}"`
	Expires_at           string `json:"expires_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ApprovalCredentialResult struct {
	Credential string                   `json:"credential" openapi:"{\"type\":\"string\",\"description\":\"短时 HMAC 内部凭证；不是 CA 证书或电子签名。\"}"`
	Claims     ApprovalCredentialClaims `json:"claims" openapi:"{\"$ref\":\"#/components/schemas/ApprovalCredentialClaims\"}"`
}

type ApprovalTransferRequest struct {
	To_user_id                string `json:"to_user_id" openapi:"{\"type\":\"string\"}"`
	Reason                    string `json:"reason" openapi:"{\"type\":\"string\",\"maxLength\":1000}"`
	Expected_task_row_version int64  `json:"expected_task_row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
}

type ApprovalTransferResult struct {
	Transfer_id    string `json:"transfer_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Task_id        string `json:"task_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	From_user_id   string `json:"from_user_id" openapi:"{\"type\":\"string\"}"`
	To_user_id     string `json:"to_user_id" openapi:"{\"type\":\"string\"}"`
	Actor_id       string `json:"actor_id" openapi:"{\"type\":\"string\"}"`
	Row_version    int64  `json:"row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Transferred_at string `json:"transferred_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ApprovalDecisionResult struct {
	Decision_id    string        `json:"decision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Decision       string        `json:"decision" openapi:"{\"type\":\"string\",\"enum\":[\"approve\",\"return\"]}"`
	Round          ApprovalRound `json:"round" openapi:"{\"$ref\":\"#/components/schemas/ApprovalRound\"}"`
	Task           ApprovalTask  `json:"task" openapi:"{\"$ref\":\"#/components/schemas/ApprovalTask\"}"`
	Next_task      any           `json:"next_task" openapi:"{\"oneOf\":[{\"$ref\":\"#/components/schemas/ApprovalTask\"},{\"type\":\"null\"}]}"`
	Contract_state string        `json:"contract_state" openapi:"{\"type\":\"string\"}"`
	Workflow_state string        `json:"workflow_state" openapi:"{\"type\":\"string\",\"enum\":[\"in_review\",\"approved\",\"returned\"]}"`
	Row_version    int64         `json:"row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
}

type ApprovalSubmissionRequest struct {
	Playbook_ref         *GovernedKnowledgeRef `json:"playbook_ref,omitempty" openapi:"{\"$ref\":\"#/components/schemas/GovernedKnowledgeRef\"}"`
	Expected_row_version int64                 `json:"expected_row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Template_id          string                `json:"template_id,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":64,\"description\":\"可选的当前生效模板；省略时使用租户默认模板。\"}"`
}

type ApprovalRound struct {
	Approval_round_id         string `json:"approval_round_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_revision_id      string `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Round_number              int64  `json:"round_number" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	State                     string `json:"state" openapi:"{\"type\":\"string\",\"enum\":[\"in_review\",\"returned\",\"withdrawn\",\"approved\",\"terminated\"]}"`
	Workflow_template_id      string `json:"workflow_template_id" openapi:"{\"type\":\"string\"}"`
	Workflow_template_version string `json:"workflow_template_version" openapi:"{\"type\":\"string\"}"`
	Routing_digest            string `json:"routing_digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[a-f0-9]{64}$\"}"`
	Row_version               int64  `json:"row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Started_at                string `json:"started_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Ended_at                  any    `json:"ended_at" openapi:"{\"type\":[\"string\",\"null\"],\"format\":\"date-time\"}"`
}

type ApprovalTask struct {
	Approval_task_id  string   `json:"approval_task_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Node_code         string   `json:"node_code" openapi:"{\"type\":\"string\"}"`
	Node_order        int64    `json:"node_order" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Title             string   `json:"title" openapi:"{\"type\":\"string\"}"`
	Role_code         string   `json:"role_code" openapi:"{\"type\":\"string\"}"`
	Final             bool     `json:"final" openapi:"{\"type\":\"boolean\"}"`
	State             string   `json:"state" openapi:"{\"type\":\"string\",\"enum\":[\"pending\",\"active\",\"approved\",\"returned\",\"cancelled\"]}"`
	Assignee_user_ids []string `json:"assignee_user_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
}

type ApprovalSubmissionResult struct {
	Round            ApprovalRound  `json:"round" openapi:"{\"$ref\":\"#/components/schemas/ApprovalRound\"}"`
	Tasks            []ApprovalTask `json:"tasks" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ApprovalTask\"}"`
	Contract_state   string         `json:"contract_state" openapi:"{\"type\":\"string\"}"`
	Workflow_state   string         `json:"workflow_state" openapi:"{\"type\":\"string\"}"`
	Row_version      int64          `json:"row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Allowed_commands []string       `json:"allowed_commands" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
}

type WorkflowTemplateNodeInput struct {
	Node_code string `json:"node_code" openapi:"{\"type\":\"string\"}"`
	Title     string `json:"title" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":120}"`
	Role_code string `json:"role_code" openapi:"{\"type\":\"string\",\"pattern\":\"^[a-z][a-z0-9_]{2,63}$\"}"`
	Final     bool   `json:"final" openapi:"{\"type\":\"boolean\"}"`
}

type WorkflowTemplateNode struct {
	Node_code  string `json:"node_code" openapi:"{\"type\":\"string\"}"`
	Node_order int64  `json:"node_order" openapi:"{\"type\":\"integer\",\"minimum\":1,\"maximum\":7}"`
	Title      string `json:"title" openapi:"{\"type\":\"string\"}"`
	Role_code  string `json:"role_code" openapi:"{\"type\":\"string\"}"`
	Final      bool   `json:"final" openapi:"{\"type\":\"boolean\"}"`
}

type WorkflowTemplatePublishRequest struct {
	Template_id                   string                      `json:"template_id" openapi:"{\"type\":\"string\",\"pattern\":\"^[a-z][a-z0-9._-]{2,63}$\"}"`
	Template_version              string                      `json:"template_version" openapi:"{\"type\":\"string\",\"pattern\":\"^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$\"}"`
	Name                          string                      `json:"name" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":120}"`
	Start_action                  string                      `json:"start_action" openapi:"{\"type\":\"string\",\"const\":\"submit_contract\"}"`
	Start_action_is_approval_node bool                        `json:"start_action_is_approval_node" openapi:"{\"type\":\"boolean\",\"const\":false}"`
	Execution                     string                      `json:"execution" openapi:"{\"type\":\"string\",\"const\":\"sequential\"}"`
	Nodes                         []WorkflowTemplateNodeInput `json:"nodes" openapi:"{\"type\":\"array\",\"minItems\":7,\"maxItems\":7}" openapi_items:"{\"$ref\":\"#/components/schemas/WorkflowTemplateNodeInput\"}"`
}

type WorkflowTemplate struct {
	Template_id                   string                 `json:"template_id" openapi:"{\"type\":\"string\"}"`
	Template_version              string                 `json:"template_version" openapi:"{\"type\":\"string\"}"`
	Name                          string                 `json:"name" openapi:"{\"type\":\"string\"}"`
	Start_action                  string                 `json:"start_action" openapi:"{\"type\":\"string\"}"`
	Start_action_is_approval_node bool                   `json:"start_action_is_approval_node" openapi:"{\"type\":\"boolean\"}"`
	Execution                     string                 `json:"execution" openapi:"{\"type\":\"string\"}"`
	Nodes                         []WorkflowTemplateNode `json:"nodes" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/WorkflowTemplateNode\"}"`
	Template_digest               string                 `json:"template_digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[a-f0-9]{64}$\"}"`
	Published_by                  string                 `json:"published_by" openapi:"{\"type\":\"string\"}"`
	Published_at                  string                 `json:"published_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type WorkflowRoleBindingInput struct {
	Org_scope string   `json:"org_scope" openapi:"{\"type\":\"string\",\"maxLength\":100,\"description\":\"空字符串表示租户范围；否则必须等于合同所属组织。\"}"`
	User_ids  []string `json:"user_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
}

type WorkflowRoleReplaceRequest struct {
	Bindings []WorkflowRoleBindingInput `json:"bindings" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/WorkflowRoleBindingInput\"}"`
}

type WorkflowRoleBinding struct {
	Org_scope string   `json:"org_scope" openapi:"{\"type\":\"string\"}"`
	User_ids  []string `json:"user_ids" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
}

type WorkflowRole struct {
	Role_code   string                `json:"role_code" openapi:"{\"type\":\"string\"}"`
	Row_version int64                 `json:"row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Bindings    []WorkflowRoleBinding `json:"bindings" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/WorkflowRoleBinding\"}"`
	Updated_by  string                `json:"updated_by" openapi:"{\"type\":\"string\"}"`
	Updated_at  string                `json:"updated_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}
