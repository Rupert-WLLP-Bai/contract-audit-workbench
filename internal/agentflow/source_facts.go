// File metadata (manifest mirror):
// Purpose: SourceFactTools compares a finite set of explicit fields across the frozen procurement/award, draft-contract, and (when supplied) acceptance sources. It never queries an external… Related `agentflow` operations include SourceFactTools, Spec, Execute, validateSourceFactInput.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-26
// Revision: r3
// Copyright: See LICENSE
// End file metadata.

package agentflow

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"
)

type sourceFactTool struct {
	domain       Domain
	id           string
	capabilities []string
}

type semanticCandidate struct {
	semanticType string
	value        string
	unit         string
	currency     string
	role         string
	start        int
	end          int
	sourceID     string
}

var (
	amountPattern            = regexp.MustCompile(`((合同金额|合同总价|合同价款|采购金额|采购预算|项目预算|审批金额|审批额度|授权额度|预算上限|最高限额|最高金额|责任上限|赔偿上限)\s*[：:为是]?\s*)([0-9][0-9,]{0,39}(\.[0-9]{1,8})?)\s*(亿元|万元|万|元|美元|欧元)`)
	amountApprovalNegation   = regexp.MustCompile(`(?:未(?:经|获|得到|通过)?(?:批准|审批|授权|核准)|尚未(?:批准|审批|授权|核准))\s*$`)
	subjectIDPattern         = regexp.MustCompile(`((统一社会信用代码|社会信用代码)\s*[：:]?\s*)([0-9A-HJ-NPQRTUWXY]{18})`)
	partyPattern             = regexp.MustCompile(`((甲方|乙方|买方|卖方|采购人|供应商|服务方|客户)\s*[：:为是]?\s*)([^，。；;，,\n]{2,40})`)
	signingPartyPattern      = regexp.MustCompile(`((签署方|签约方)\s*[：:为是]?\s*)([^，。；;，,\n]{2,40})`)
	payeePattern             = regexp.MustCompile(`((收款人|收款方|收款单位|付款对象)\s*[：:为是]?\s*)([^，。；;，,\n]{2,40})`)
	scopePattern             = regexp.MustCompile(`((服务范围|适用范围|项目范围|实施范围|线路范围|接入范围|覆盖范围|授权范围)\s*[：:为是]?\s*)([^。；;\n]{2,100})`)
	approvalPattern          = regexp.MustCompile(`((审批部门|审批机关|审批人|授权主体|批准主体)\s*[：:为是]?\s*)([^，。；;，,\n]{2,60})`)
	milestonePattern         = regexp.MustCompile(`((里程碑|交付节点|交付时间|交付日期|验收期限|验收时间|验收日期|验收节点|进场时间|开工日期|开工时间|开通日期|上线日期)\s*[：:为是]?\s*)([^。；;\n]{1,60})`)
	startEventPattern        = regexp.MustCompile(`自[^。；;\n]{1,60}(之日起|开始|启动)`)
	responsibilityPattern    = regexp.MustCompile(`[^。；;\n]{0,40}(负责|责任|义务)[^。；;\n]{0,40}`)
	sourceDateToken          = `(?:[0-9]{4}-[0-9]{1,2}-[0-9]{1,2}|[0-9]{4}/[0-9]{1,2}/[0-9]{1,2}|[0-9]{4}年[0-9]{1,2}月[0-9]{1,2}日)(?:[Tt ](?:[0-9]{2}:[0-9]{2}(?::[0-9]{2}(?:\.[0-9]{1,9})?)?)(?:Z|[+-][0-9]{2}:[0-9]{2})?)?`
	approvalValidityPattern  = regexp.MustCompile(`((?:审批|授权|批准)?有效(?:期|期限)\s*(?:自|从)?\s*[：:]?\s*(` + sourceDateToken + `)\s*(?:起)?\s*(?:至|到|[-—–~～])\s*(` + sourceDateToken + `)(?:止)?)`)
	contractReferencePattern = regexp.MustCompile(`((?:合同)?(?:签订|签署)(?:日期|时间)|(?:合同)?生效(?:日期|时间)|(?:本次)?审查基准(?:日|日期|时间))\s*[：:]?\s*(` + sourceDateToken + `)`)
)

// SourceFactTools compares a finite set of explicit fields across the frozen
// procurement/award, draft-contract, and (when supplied) acceptance sources.
// It never queries an external registry or makes a general legal conclusion.
func SourceFactTools() []Tool {
	return []Tool{
		sourceFactTool{domain: Compliance, id: "source.compliance", capabilities: []string{"amount", "party", "approval_authority", "effective_scope", "approval_validity"}},
		sourceFactTool{domain: Commercial, id: "source.commercial", capabilities: []string{"amount"}},
		sourceFactTool{domain: Technical, id: "source.technical", capabilities: []string{"scope"}},
		sourceFactTool{domain: Fulfillment, id: "source.fulfillment", capabilities: []string{"milestone", "explicit_start_event"}},
		sourceFactTool{domain: Counterparty, id: "source.counterparty", capabilities: []string{"subject_id", "signing_party", "payee", "responsibility"}},
	}
}

func (tool sourceFactTool) Spec() ToolSpec {
	return ToolSpec{ID: tool.id, Domain: tool.domain, Version: "v1", Effect: "read", Capabilities: append([]string(nil), tool.capabilities...)}
}
func (tool sourceFactTool) Execute(ctx context.Context, input ToolInput) ([]Finding, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateSourceFactInput(tool, input); err != nil {
		return nil, err
	}
	leftDocs, rightDocs := comparisonSources(input.Gap.Domain, input.Gap.Capability, input.Evidence)
	finding := initialSourceFactFinding(tool, input.Gap.Capability)
	if len(leftDocs) == 0 || len(rightDocs) == 0 {
		return []Finding{finding}, nil
	}
	if input.Gap.Capability == "approval_validity" {
		return compareApprovalValidity(finding, leftDocs, rightDocs)
	}
	if input.Gap.Capability == "signing_party" || input.Gap.Capability == "payee" {
		return compareNamedCounterparty(input.Gap.Capability, finding, leftDocs, rightDocs)
	}
	return compareSourceCandidates(finding, input.Gap.Capability, leftDocs, rightDocs)
}

func validateSourceFactInput(tool sourceFactTool, input ToolInput) error {
	if !validSourceFactRequestIdentity(tool, input) {
		return ErrInput
	}
	for _, source := range input.Evidence {
		if !validSourceFactEvidence(source, input) {
			return ErrInput
		}
	}
	return nil
}

func validSourceFactRequestIdentity(tool sourceFactTool, input ToolInput) bool {
	return input.TenantID != "" && input.CaseID != "" && input.Gap.Domain == tool.domain && containsCapability(tool.capabilities, input.Gap.Capability)
}

func validSourceFactEvidence(source Evidence, input ToolInput) bool {
	return source.TenantID == input.TenantID && source.CaseID == input.CaseID && source.DocumentID != "" && source.ParsedDocumentID != "" &&
		source.SHA256 == TextHash(source.Text) && normalizedDigest.MatchString(source.NormalizedDigest)
}

func initialSourceFactFinding(tool sourceFactTool, capability string) Finding {
	finding := Finding{Domain: tool.domain, Capability: capability, RuleID: tool.id,
		Relation: "insufficient", Summary: "冻结来源缺少可直接比较的双方字段；此项不构成法律或主体资质结论。",
		ReasonCode: "required_source_or_field_missing", Facts: []SemanticFact{}, Citations: []Citation{}}
	if tool.domain == Counterparty {
		finding.Summary = "只比较本案上传材料中的稳定标识和主体表述，不查询外部登记或推断关联关系。"
	}
	return finding
}

func compareSourceCandidates(finding Finding, capability string, leftDocs, rightDocs []Evidence) ([]Finding, error) {
	left, leftAmbiguous := sideCandidate(capability, leftDocs)
	right, rightAmbiguous := sideCandidate(capability, rightDocs)
	if leftAmbiguous || rightAmbiguous {
		finding.ReasonCode = "multiple_source_values_require_review"
		finding.Summary = "冻结来源含多个不同的受支持字段值，已保留缺口供人工核对。"
		return []Finding{finding}, nil
	}
	if left == nil || right == nil {
		return findingForMissingCandidate(finding, capability, left, right, leftDocs, rightDocs), nil
	}
	return compareFactCandidatePair(finding, capability, *left, *right, leftDocs, rightDocs)
}

func findingForMissingCandidate(finding Finding, capability string, left, right *semanticCandidate, leftDocs, rightDocs []Evidence) []Finding {
	if unsupportedOnMissingSide(capability, left, right, leftDocs, rightDocs) {
		finding.Relation = "unsupported"
		finding.ReasonCode = "source_expression_not_supported"
		finding.Summary = "材料提到该检查项，但表达不在本片支持的有限语法内；未推断结果。"
	}
	return []Finding{finding}
}

func compareFactCandidatePair(finding Finding, capability string, left, right semanticCandidate, leftDocs, rightDocs []Evidence) ([]Finding, error) {
	leftFact, leftCitation, err := candidateFact(left, leftDocs)
	if err != nil {
		return nil, err
	}
	rightFact, rightCitation, err := candidateFact(right, rightDocs)
	if err != nil {
		return nil, err
	}
	finding.Facts = append(finding.Facts, leftFact, rightFact)
	finding.Citations = append(finding.Citations, leftCitation, rightCitation)
	finding.Relation, finding.ReasonCode, finding.Summary = compareSourceCandidateValues(capability, left, right)
	return []Finding{finding}, nil
}

func compareSourceCandidateValues(capability string, left, right semanticCandidate) (string, string, string) {
	if capability == "amount" {
		return compareAmountCandidates(left, right)
	}
	if status, code, summary, mismatch := candidateRoleMismatch(capability, left, right); mismatch {
		return status, code, summary
	}
	return compareCandidateValues(left, right)
}

func candidateRoleMismatch(capability string, left, right semanticCandidate) (string, string, string, bool) {
	if capability == "milestone" && left.semanticType != right.semanticType {
		return "insufficient", "milestone_event_type_mismatch", "两侧字段属于不同履约事件，不能因日期相同认定已核对。", true
	}
	if capability == "party" && left.semanticType != right.semanticType {
		return "insufficient", "party_role_mismatch", "两侧材料指向不同或未映射的主体角色，不能按名称相同判定一致。", true
	}
	if capability == "subject_id" && (left.semanticType == "subject_id" || right.semanticType == "subject_id" || left.semanticType != right.semanticType) {
		return "insufficient", "subject_role_not_comparable", "主体标识缺少相同且明确的角色关联，不能据此关闭主体核验缺口。", true
	}
	return "", "", "", false
}

func compareCandidateValues(left, right semanticCandidate) (string, string, string) {
	if left.value == right.value && left.unit == right.unit && left.currency == right.currency {
		return "compatible", "frozen_source_values_match", "两侧冻结来源中的受支持字段值一致；此结论仅限该字段的来源一致性。"
	}
	return "conflict", "frozen_source_values_differ", "两侧冻结来源中的受支持字段值不一致，需人工复核具体条款和适用背景。"
}

func containsCapability(capabilities []string, want string) bool {
	return slices.Contains(capabilities, want)
}

func comparisonSources(domain Domain, capability string, evidence []Evidence) (left, right []Evidence) {
	var contract, authority, acceptance []Evidence
	for _, item := range evidence {
		switch item.Role {
		case "draft_contract":
			contract = append(contract, item)
		case "procurement", "award":
			authority = append(authority, item)
		case "attachment":
			acceptance = append(acceptance, item)
		}
	}
	if domain == Fulfillment {
		return contract, acceptance
	}
	return authority, contract
}

func sideCandidate(capability string, sources []Evidence) (*semanticCandidate, bool) {
	values := make(map[string]semanticCandidate)
	for _, source := range sources {
		for _, candidate := range candidatesFor(capability, source.Text) {
			candidate.sourceID = source.ID
			key := candidate.semanticType + "\x00" + candidate.value + "\x00" + candidate.unit + "\x00" + candidate.currency + "\x00" + candidate.role
			if _, exists := values[key]; !exists {
				values[key] = candidate
			}
		}
	}
	if len(values) != 1 {
		return nil, len(values) > 1
	}
	for _, candidate := range values {
		copy := candidate
		return &copy, false
	}
	return nil, false
}

func compareApprovalValidity(finding Finding, authority, contract []Evidence) ([]Finding, error) {
	if rejectMalformedApprovalSources(&finding, authority, contract) {
		return []Finding{finding}, nil
	}
	from, until, valid := selectApprovalValidityInterval(&finding, authority)
	if !valid {
		return []Finding{finding}, nil
	}
	references, valid := selectContractReferenceDates(&finding, contract)
	if !valid {
		return []Finding{finding}, nil
	}
	if err := appendApprovalValidityFacts(&finding, from, until, references, authority, contract); err != nil {
		return nil, err
	}
	return compareApprovalDateWindow(finding, from, until, references)
}

func rejectMalformedApprovalSources(finding *Finding, authority, contract []Evidence) bool {
	if hasMalformedApprovalValidity(authority) {
		finding.Relation, finding.ReasonCode = "unsupported", "approval_validity_expression_unsupported"
		finding.Summary = "审批材料含无法准确解析的有效期端点；未用其他日期或当前日期替代。"
		return true
	}
	if hasMalformedContractReferenceDate(contract) {
		finding.Relation, finding.ReasonCode = "unsupported", "contract_reference_date_unsupported"
		finding.Summary = "合同材料含无法准确解析的签订、生效或审查基准日期；未用其他日期或当前日期替代。"
		return true
	}
	return false
}

func selectApprovalValidityInterval(finding *Finding, authority []Evidence) (*semanticCandidate, *semanticCandidate, bool) {
	from, fromAmbiguous := sideCandidate("approval_valid_from", authority)
	until, untilAmbiguous := sideCandidate("approval_valid_until", authority)
	if fromAmbiguous || untilAmbiguous {
		finding.Relation, finding.ReasonCode = "insufficient", "multiple_approval_validity_intervals_require_review"
		finding.Summary = "审批材料包含多个不同有效区间，需人工确认适用区间。"
		return nil, nil, false
	}
	if from == nil || until == nil {
		setMissingApprovalInterval(finding, authority)
		return nil, nil, false
	}
	if from.sourceID != until.sourceID || from.unit != until.unit {
		finding.Relation, finding.ReasonCode = "insufficient", "approval_validity_interval_not_comparable"
		finding.Summary = "有效区间端点缺少同一冻结来源或一致的日期/时区精度，未推断适用性。"
		return nil, nil, false
	}
	return from, until, true
}

func setMissingApprovalInterval(finding *Finding, authority []Evidence) {
	if hasUnsupportedIndicator("approval_validity", authority) {
		finding.Relation, finding.ReasonCode = "unsupported", "approval_validity_expression_unsupported"
		finding.Summary = "审批材料提及有效期，但日期不完整、含糊或不在支持的有限语法内；未推断结果。"
		return
	}
	finding.ReasonCode = "approval_validity_interval_missing"
	finding.Summary = "冻结审批材料没有可核验的完整有效区间。"
}

func selectContractReferenceDates(finding *Finding, contract []Evidence) ([]semanticCandidate, bool) {
	references := sourceCandidates("contract_reference_date", contract)
	if len(references) != 0 {
		return references, true
	}
	if hasUnsupportedIndicator("contract_reference_date", contract) {
		finding.Relation, finding.ReasonCode = "unsupported", "contract_reference_date_unsupported"
		finding.Summary = "合同材料提及签订、生效或审查基准日期，但日期格式或时区不受支持。"
	} else {
		finding.ReasonCode = "contract_reference_date_missing"
		finding.Summary = "合同材料没有明确的签订、生效或审查基准日期；不使用当前日期推断。"
	}
	return nil, false
}

func appendApprovalValidityFacts(finding *Finding, from, until *semanticCandidate, references []semanticCandidate, authority, contract []Evidence) error {
	candidates := []*semanticCandidate{from, until}
	for index := range references {
		candidates = append(candidates, &references[index])
	}
	return appendCandidateFacts(finding, candidates, append(append([]Evidence(nil), authority...), contract...))
}

func compareApprovalDateWindow(finding Finding, from, until *semanticCandidate, references []semanticCandidate) ([]Finding, error) {
	intervalOrder, ok := compareSourceDates(from.value, until.value, from.unit)
	if !ok || intervalOrder > 0 {
		finding.Relation, finding.ReasonCode = "unsupported", "approval_validity_interval_invalid"
		finding.Summary = "审批有效区间无效或端点无法准确比较；未推断适用性。"
		return []Finding{finding}, nil
	}
	for _, reference := range references {
		if result := compareOneApprovalReference(reference, from, until); result != "" {
			finding.Relation, finding.ReasonCode, finding.Summary = approvalReferenceRelation(result), approvalReferenceReason(result), approvalReferenceSummary(result)
			return []Finding{finding}, nil
		}
	}
	finding.Relation, finding.ReasonCode = "compatible", "contract_reference_within_approval_validity"
	finding.Summary = "合同明确的签订、生效或审查基准日期位于审批材料注明的有效区间内；仅核对材料中的日期关系。"
	return []Finding{finding}, nil
}

func compareOneApprovalReference(reference semanticCandidate, from, until *semanticCandidate) string {
	if reference.unit != from.unit {
		return "approval_validity_timezone_or_precision_mismatch"
	}
	startOrder, startOK := compareSourceDates(reference.value, from.value, from.unit)
	endOrder, endOK := compareSourceDates(reference.value, until.value, from.unit)
	if !startOK || !endOK {
		return "approval_validity_date_unparseable"
	}
	if startOrder < 0 || endOrder > 0 {
		return "contract_reference_outside_approval_validity"
	}
	return ""
}

func approvalReferenceReason(code string) string {
	return code
}

func approvalReferenceRelation(code string) string {
	if code == "contract_reference_outside_approval_validity" {
		return "conflict"
	}
	return "unsupported"
}

func approvalReferenceSummary(code string) string {
	switch code {
	case "approval_validity_timezone_or_precision_mismatch":
		return "审批有效期与合同基准日期的时区或日期精度不同，无法准确比较。"
	case "approval_validity_date_unparseable":
		return "审批有效期与合同基准日期无法准确比较；未推断适用性。"
	default:
		return "合同明确的签订、生效或审查基准日期超出审批材料注明的有效区间。"
	}
}

func compareNamedCounterparty(capability string, finding Finding, authority, contract []Evidence) ([]Finding, error) {
	left, right, complete := resolveNamedCounterpartyCandidates(capability, &finding, authority, contract)
	if !complete {
		return []Finding{finding}, nil
	}
	if err := appendCandidateFacts(&finding, []*semanticCandidate{left, right}, append(append([]Evidence(nil), authority...), contract...)); err != nil {
		return nil, err
	}
	if left.value != right.value {
		finding.Relation = "conflict"
		finding.ReasonCode = "counterparty_name_text_differs"
		finding.Summary = "冻结来源中的签约方或收款方名称文字不同；此比较不查询外部登记。"
		return []Finding{finding}, nil
	}
	if left.role == "" || right.role == "" || left.role != right.role {
		finding.ReasonCode = "counterparty_role_not_verified"
		finding.Summary = "名称文字相同，但材料未证明两侧名称对应同一明确主体角色；稳定主体缺口仍保留。"
		return []Finding{finding}, nil
	}
	return compareNamedStableIdentity(finding, left, right, authority, contract)
}

func resolveNamedCounterpartyCandidates(capability string, finding *Finding, authority, contract []Evidence) (*semanticCandidate, *semanticCandidate, bool) {
	left, leftAmbiguous := sideCandidate(capability, authority)
	right, rightAmbiguous := sideCandidate(capability, contract)
	if leftAmbiguous || rightAmbiguous {
		finding.ReasonCode = "multiple_counterparty_values_require_review"
		finding.Summary = "冻结来源包含多个不同的主体名称或角色，需人工核对。"
		return nil, nil, false
	}
	if left == nil || right == nil {
		if unsupportedOnMissingSide(capability, left, right, authority, contract) {
			finding.Relation = "unsupported"
			finding.ReasonCode = "counterparty_expression_unsupported"
			finding.Summary = "材料提及签约方或收款方，但主体表述不在支持的有限语法内。"
		}
		return nil, nil, false
	}
	return left, right, true
}

func compareNamedStableIdentity(finding Finding, left, right *semanticCandidate, authority, contract []Evidence) ([]Finding, error) {
	leftID, rightID, valid := resolveNamedStableIDs(&finding, left, right, authority, contract)
	if !valid {
		return []Finding{finding}, nil
	}
	allSources := append(append([]Evidence(nil), authority...), contract...)
	if err := appendCandidateFacts(&finding, []*semanticCandidate{leftID, rightID}, allSources); err != nil {
		return nil, err
	}
	return compareNamedStableIDValues(finding, leftID, rightID)
}

func resolveNamedStableIDs(finding *Finding, left, right *semanticCandidate, authority, contract []Evidence) (*semanticCandidate, *semanticCandidate, bool) {
	leftID, leftFound, leftOtherRole, leftIDAmbiguous := subjectIDForParty(*left, authority)
	rightID, rightFound, rightOtherRole, rightIDAmbiguous := subjectIDForParty(*right, contract)
	if leftIDAmbiguous || rightIDAmbiguous {
		finding.ReasonCode = "multiple_subject_ids_for_counterparty_role"
		finding.Summary = "同一主体角色关联到多个不同稳定标识，需人工核对。"
		return nil, nil, false
	}
	if !leftFound || !rightFound {
		if leftOtherRole || rightOtherRole {
			finding.ReasonCode = "subject_id_role_mismatch"
			finding.Summary = "稳定标识未与签约方或收款方的相同角色明确关联，不能据此关闭主体缺口。"
		} else {
			finding.ReasonCode = "stable_subject_id_required"
			finding.Summary = "名称文字相同但缺少两侧经校验且与相同角色关联的稳定主体标识；主体缺口仍保留。"
		}
		return nil, nil, false
	}
	if leftID.semanticType != rightID.semanticType {
		finding.ReasonCode = "subject_id_role_mismatch"
		finding.Summary = "两侧稳定标识对应的主体角色不同；主体缺口仍保留。"
		return nil, nil, false
	}
	return leftID, rightID, true
}

func compareNamedStableIDValues(finding Finding, leftID, rightID *semanticCandidate) ([]Finding, error) {
	if leftID.value != rightID.value {
		finding.Relation = "conflict"
		finding.ReasonCode = "stable_subject_id_differs_for_role"
		finding.Summary = "相同主体角色的稳定标识不同；名称相同不能消除主体冲突。"
		return []Finding{finding}, nil
	}
	finding.Relation = "compatible"
	finding.ReasonCode = "stable_subject_id_matches_for_role"
	finding.Summary = "名称、经校验的稳定主体标识及其材料内角色关联一致；仅属本案材料的一致性核对，不构成资质结论。"
	return []Finding{finding}, nil
}

func appendCandidateFacts(finding *Finding, candidates []*semanticCandidate, sources []Evidence) error {
	for _, candidate := range candidates {
		fact, citation, err := candidateFact(*candidate, sources)
		if err != nil {
			return err
		}
		finding.Facts = append(finding.Facts, fact)
		finding.Citations = append(finding.Citations, citation)
	}
	return nil
}

func subjectIDForParty(party semanticCandidate, sources []Evidence) (*semanticCandidate, bool, bool, bool) {
	var selected *semanticCandidate
	otherRole := false
	for _, source := range sources {
		if source.ID != party.sourceID {
			continue
		}
		candidates, mentionsOtherRole := matchingSubjectIDs(party, source)
		otherRole = otherRole || mentionsOtherRole
		for _, candidate := range candidates {
			if selected != nil && (selected.value != candidate.value || selected.semanticType != candidate.semanticType) {
				return nil, false, otherRole, true
			}
			copy := candidate
			selected = &copy
		}
	}
	return selected, selected != nil, otherRole, false
}

func matchingSubjectIDs(party semanticCandidate, source Evidence) ([]semanticCandidate, bool) {
	var matches []semanticCandidate
	otherRole := false
	for _, candidate := range candidatesFor("subject_id", source.Text) {
		if !sameSourceClause(source.Text, party.start, candidate.start) {
			continue
		}
		role := strings.TrimPrefix(candidate.semanticType, "subject_id_")
		if !strings.HasPrefix(candidate.semanticType, "subject_id_") || role != party.role {
			otherRole = true
			continue
		}
		candidate.sourceID = source.ID
		matches = append(matches, candidate)
	}
	return matches, otherRole
}

func sameSourceClause(text string, left, right int) bool {
	if left < 0 || right < 0 || left > len(text) || right > len(text) {
		return false
	}
	leftStart := strings.LastIndexAny(text[:left], "。；;\n") + 1
	leftEnd := len(text)
	if relative := strings.IndexAny(text[left:], "。；;\n"); relative >= 0 {
		leftEnd = left + relative
	}
	rightStart := strings.LastIndexAny(text[:right], "。；;\n") + 1
	return leftStart == rightStart && right >= leftStart && right <= leftEnd
}

func sourceCandidates(capability string, sources []Evidence) []semanticCandidate {
	seen := make(map[string]struct{})
	var candidates []semanticCandidate
	for _, source := range sources {
		for _, candidate := range candidatesFor(capability, source.Text) {
			candidate.sourceID = source.ID
			key := candidate.semanticType + "\x00" + candidate.value + "\x00" + candidate.unit + "\x00" + candidate.currency
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			candidates = append(candidates, candidate)
		}
	}
	return candidates
}

func compareSourceDates(left, right, precision string) (int, bool) {
	layout := "2006-01-02"
	if precision == "instant" {
		layout = time.RFC3339Nano
	} else if precision != "date" {
		return 0, false
	}
	leftTime, leftErr := time.Parse(layout, left)
	rightTime, rightErr := time.Parse(layout, right)
	if leftErr != nil || rightErr != nil {
		return 0, false
	}
	if leftTime.Before(rightTime) {
		return -1, true
	}
	if leftTime.After(rightTime) {
		return 1, true
	}
	return 0, true
}

func hasMalformedApprovalValidity(sources []Evidence) bool {
	for _, source := range sources {
		for _, indexes := range approvalValidityPattern.FindAllStringSubmatchIndex(source.Text, 32) {
			if _, _, _, ok := normalizeSourceDate(source.Text[indexes[4]:indexes[5]]); !ok {
				return true
			}
			if _, _, _, ok := normalizeSourceDate(source.Text[indexes[6]:indexes[7]]); !ok {
				return true
			}
		}
	}
	return false
}

func hasMalformedContractReferenceDate(sources []Evidence) bool {
	for _, source := range sources {
		for _, indexes := range contractReferencePattern.FindAllStringSubmatchIndex(source.Text, 32) {
			if _, _, _, ok := normalizeSourceDate(source.Text[indexes[4]:indexes[5]]); !ok {
				return true
			}
		}
	}
	return false
}
func unsupportedOnMissingSide(capability string, left, right *semanticCandidate, leftDocs, rightDocs []Evidence) bool {
	if left == nil && hasUnsupportedIndicator(capability, leftDocs) {
		return true
	}
	return right == nil && hasUnsupportedIndicator(capability, rightDocs)
}

func hasUnsupportedIndicator(capability string, sources []Evidence) bool {
	markers := map[string][]string{
		"amount":                  {"金额", "总价", "价款", "预算", "额度", "限额"},
		"party":                   {"甲方", "乙方", "采购人", "供应商", "买方", "卖方"},
		"approval_authority":      {"审批", "批准", "授权"},
		"effective_scope":         {"范围", "适用"},
		"scope":                   {"范围", "适用"},
		"milestone":               {"里程碑", "交付", "验收", "进场", "开工", "开通", "上线"},
		"explicit_start_event":    {"起算", "之日起", "开始", "启动"},
		"subject_id":              {"统一社会信用代码", "社会信用代码"},
		"signing_party":           {"签署方", "签约方"},
		"payee":                   {"收款人", "收款方", "收款单位", "付款对象"},
		"approval_validity":       {"有效期", "有效期限", "审批期间", "授权期限"},
		"contract_reference_date": {"签订日期", "签订时间", "签署日期", "签署时间", "生效日期", "生效时间", "审查基准"},
		"responsibility":          {"负责", "责任", "义务"},
	}
	for _, source := range sources {
		for _, marker := range markers[capability] {
			if strings.Contains(source.Text, marker) {
				return true
			}
		}
	}
	return false
}
