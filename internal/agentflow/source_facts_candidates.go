// File metadata (manifest mirror):
// Purpose: Extracts and normalizes finite source-fact candidates from frozen evidence text: amount, party, milestone, subject, approval-validity and contract-reference patterns, quote and date normalization, and amount comparison semantics.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package agentflow

import (
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

func candidatesFor(capability, text string) []semanticCandidate {
	if candidates, handled := commonCandidates(capability, text); handled {
		return candidates
	}
	return specializedCandidates(capability, text)
}

func commonCandidates(capability, text string) ([]semanticCandidate, bool) {
	switch capability {
	case "amount":
		return amountCandidates(text), true
	case "party", "party_a", "party_b", "party_buyer", "party_seller", "party_service_provider", "party_customer":
		return partyCandidates(capability, text), true
	case "approval_authority":
		return capturedCandidates(approvalPattern, "approval_authority", 3, text), true
	case "effective_scope", "scope":
		return capturedCandidates(scopePattern, capability, 3, text), true
	case "milestone", "milestone_delivery", "milestone_acceptance", "milestone_mobilization", "milestone_start", "milestone_activation", "milestone_launch":
		return milestoneCandidates(capability, text), true
	case "explicit_start_event":
		var candidates []semanticCandidate
		addWholeMatches(startEventPattern, capability, text, &candidates)
		return candidates, true
	default:
		return nil, false
	}
}

func specializedCandidates(capability, text string) []semanticCandidate {
	switch capability {
	case "subject_id", "subject_id_party_a", "subject_id_party_b", "subject_id_party_buyer", "subject_id_party_seller", "subject_id_party_service_provider", "subject_id_party_customer":
		return subjectCandidates(capability, text)
	case "signing_party":
		return namedPartyCandidates(signingPartyPattern, "signing_party", text)
	case "payee":
		return namedPartyCandidates(payeePattern, "payee", text)
	case "responsibility":
		var candidates []semanticCandidate
		addWholeMatches(responsibilityPattern, capability, text, &candidates)
		return candidates
	case "approval_validity", "approval_valid_from", "approval_valid_until":
		return approvalValidityCandidates(capability, text)
	case "contract_reference_date", "contract_signing_date", "contract_effective_date", "contract_review_basis_date":
		return contractReferenceCandidates(capability, text)
	default:
		return nil
	}
}

func capturedCandidates(pattern *regexp.Regexp, semanticType string, group int, text string) []semanticCandidate {
	var candidates []semanticCandidate
	for _, indexes := range pattern.FindAllStringSubmatchIndex(text, 32) {
		valueStart, valueEnd := group*2, group*2+1
		if len(indexes) <= valueEnd || indexes[0] < 0 || indexes[1] < indexes[0] ||
			indexes[valueStart] < 0 || indexes[valueEnd] < indexes[valueStart] {
			continue
		}
		value := normalizeSourceValue(text[indexes[valueStart]:indexes[valueEnd]])
		if value != "" {
			candidates = append(candidates, semanticCandidate{semanticType: semanticType, value: value, start: indexes[0], end: indexes[1]})
		}
	}
	return candidates
}

func amountCandidates(text string) []semanticCandidate {
	var candidates []semanticCandidate
	for _, indexes := range amountPattern.FindAllStringSubmatchIndex(text, 32) {
		quote := text[indexes[0]:indexes[1]]
		if amountNegatedBefore(text, indexes[0]) {
			continue
		}
		value, unit, currency, ok := normalizeQuotedAmount(quote)
		if ok {
			candidates = append(candidates, semanticCandidate{semanticType: amountSemanticType(text[indexes[4]:indexes[5]]), value: value,
				unit: unit, currency: currency, start: indexes[0], end: indexes[1]})
		}
	}
	return candidates
}

func partyCandidates(capability, text string) []semanticCandidate {
	var candidates []semanticCandidate
	for _, indexes := range partyPattern.FindAllStringSubmatchIndex(text, 32) {
		role := partySemanticType(text[indexes[4]:indexes[5]])
		if capability != "party" && role != capability {
			continue
		}
		candidates = append(candidates, semanticCandidate{semanticType: role,
			value: normalizeSourceValue(text[indexes[6]:indexes[7]]), start: indexes[0], end: indexes[1]})
	}
	return candidates
}

func milestoneCandidates(capability, text string) []semanticCandidate {
	var candidates []semanticCandidate
	for _, indexes := range milestonePattern.FindAllStringSubmatchIndex(text, 32) {
		kind := milestoneSemanticType(text[indexes[4]:indexes[5]])
		if capability != "milestone" && kind != capability {
			continue
		}
		value, ok := normalizeMilestoneDate(text[indexes[6]:indexes[7]])
		if !ok {
			continue
		}
		candidates = append(candidates, semanticCandidate{semanticType: kind, value: value, start: indexes[0], end: indexes[1]})
	}
	return candidates
}

func subjectCandidates(capability, text string) []semanticCandidate {
	var candidates []semanticCandidate
	for _, indexes := range subjectIDPattern.FindAllStringSubmatchIndex(text, 32) {
		value := text[indexes[6]:indexes[7]]
		if !validUnifiedSocialCreditCode(value) {
			continue
		}
		kind, start := subjectIDSemanticRole(text, indexes[0])
		if capability != "subject_id" && kind != capability {
			continue
		}
		candidates = append(candidates, semanticCandidate{semanticType: kind, value: value, start: start, end: indexes[1]})
	}
	return candidates
}

func namedPartyCandidates(pattern *regexp.Regexp, semanticType, text string) []semanticCandidate {
	var candidates []semanticCandidate
	for _, indexes := range pattern.FindAllStringSubmatchIndex(text, 32) {
		candidates = append(candidates, semanticCandidate{semanticType: semanticType,
			value: normalizeSourceValue(text[indexes[6]:indexes[7]]), role: partyRoleBefore(text, indexes[0]), start: indexes[0], end: indexes[1]})
	}
	return candidates
}

func approvalValidityCandidates(capability, text string) []semanticCandidate {
	var candidates []semanticCandidate
	for _, indexes := range approvalValidityPattern.FindAllStringSubmatchIndex(text, 32) {
		from, fromUnit, _, fromOK := normalizeSourceDate(text[indexes[4]:indexes[5]])
		until, untilUnit, _, untilOK := normalizeSourceDate(text[indexes[6]:indexes[7]])
		if !fromOK || !untilOK {
			continue
		}
		if capability != "approval_valid_until" {
			candidates = append(candidates, semanticCandidate{semanticType: "approval_valid_from", value: from, unit: fromUnit, start: indexes[0], end: indexes[1]})
		}
		if capability != "approval_valid_from" {
			candidates = append(candidates, semanticCandidate{semanticType: "approval_valid_until", value: until, unit: untilUnit, start: indexes[0], end: indexes[1]})
		}
	}
	return candidates
}

func contractReferenceCandidates(capability, text string) []semanticCandidate {
	var candidates []semanticCandidate
	for _, indexes := range contractReferencePattern.FindAllStringSubmatchIndex(text, 32) {
		semanticType := contractReferenceSemanticType(text[indexes[2]:indexes[3]])
		if capability != "contract_reference_date" && capability != semanticType {
			continue
		}
		value, unit, _, ok := normalizeSourceDate(text[indexes[4]:indexes[5]])
		if !ok {
			continue
		}
		candidates = append(candidates, semanticCandidate{semanticType: semanticType, value: value, unit: unit, start: indexes[0], end: indexes[1]})
	}
	return candidates
}

func normalizeMilestoneDate(raw string) (string, bool) {
	raw = normalizeSourceValue(raw)
	for _, layout := range []struct {
		pattern string
		output  string
	}{
		{"2006-01-02", "2006-01-02"},
		{"2006/01/02", "2006-01-02"},
		{"2006年1月2日", "2006-01-02"},
		{"2006-01-02 15:04", "2006-01-02T15:04:00"},
		{"2006-01-02 15:04:05", "2006-01-02T15:04:05"},
		{"2006/01/02 15:04", "2006-01-02T15:04:00"},
		{"2006/01/02 15:04:05", "2006-01-02T15:04:05"},
		{"2006年1月2日 15:04", "2006-01-02T15:04:00"},
		{"2006年1月2日 15:04:05", "2006-01-02T15:04:05"},
	} {
		parsed, err := time.Parse(layout.pattern, raw)
		if err == nil {
			return parsed.Format(layout.output), true
		}
	}
	return "", false
}

func normalizeSourceDate(raw string) (value, precision, currency string, ok bool) {
	raw = normalizeSourceValue(raw)
	canonical := strings.NewReplacer("年", "-", "月", "-", "日", "", "/", "-").Replace(raw)
	if !strings.ContainsAny(canonical, "Tt ") {
		parsed, err := time.Parse("2006-1-2", canonical)
		if err != nil {
			return "", "", "", false
		}
		return parsed.Format("2006-01-02"), "date", "", true
	}
	separator := strings.IndexAny(canonical, "Tt ")
	if separator < 0 || separator == len(canonical)-1 {
		return "", "", "", false
	}
	datePart := canonical[:separator]
	timePart := canonical[separator+1:]
	if !(strings.HasSuffix(timePart, "Z") || hasExplicitUTCOffset(timePart)) {
		return "", "", "", false
	}
	canonical = datePart + "T" + timePart
	for _, layout := range []string{
		"2006-1-2T15:04:05.999999999Z07:00",
		"2006-1-2T15:04:05Z07:00",
		"2006-1-2T15:04Z07:00",
	} {
		parsed, err := time.Parse(layout, canonical)
		if err == nil {
			return parsed.UTC().Format(time.RFC3339Nano), "instant", "", true
		}
	}
	return "", "", "", false
}

func hasExplicitUTCOffset(value string) bool {
	if len(value) < 6 {
		return false
	}
	index := len(value) - 6
	return (value[index] == '+' || value[index] == '-') && value[index+3] == ':'
}

func contractReferenceSemanticType(label string) string {
	switch {
	case strings.Contains(label, "签订"), strings.Contains(label, "签署"):
		return "contract_signing_date"
	case strings.Contains(label, "生效"):
		return "contract_effective_date"
	default:
		return "contract_review_basis_date"
	}
}

func partyRoleBefore(text string, start int) string {
	if start < 0 || start > len(text) {
		return ""
	}
	role, _ := subjectIDSemanticRole(text, start)
	if !strings.HasPrefix(role, "subject_id_") {
		return ""
	}
	return strings.TrimPrefix(role, "subject_id_")
}

func validUnifiedSocialCreditCode(value string) bool {
	if len(value) != 18 {
		return false
	}
	const alphabet = "0123456789ABCDEFGHJKLMNPQRTUWXY"
	weights := [...]int{1, 3, 9, 27, 19, 26, 16, 17, 20, 29, 25, 13, 8, 24, 10, 30, 28}
	sum := 0
	for index, weight := range weights {
		valueIndex := strings.IndexByte(alphabet, value[index])
		if valueIndex < 0 {
			return false
		}
		sum += valueIndex * weight
	}
	expected := alphabet[(31-sum%31)%31]
	return value[17] == expected
}

func addWholeMatches(pattern *regexp.Regexp, semanticType, text string, candidates *[]semanticCandidate) {
	for _, span := range pattern.FindAllStringIndex(text, 32) {
		if span[0] == span[1] {
			continue
		}
		quote := text[span[0]:span[1]]
		leading := len(quote) - len(strings.TrimLeftFunc(quote, unicode.IsSpace))
		quote = strings.TrimSpace(quote)
		if quote != "" {
			start := span[0] + leading
			*candidates = append(*candidates, semanticCandidate{semanticType: semanticType, value: normalizeSourceValue(quote), start: start, end: start + len(quote)})
		}
	}
}

func candidateFact(candidate semanticCandidate, sources []Evidence) (SemanticFact, Citation, error) {
	for _, evidence := range sources {
		if candidateEvidenceMatches(candidate, evidence) {
			return buildCandidateFact(candidate, evidence)
		}
	}
	return SemanticFact{}, Citation{}, ErrEvidence
}

func candidateEvidenceMatches(candidate semanticCandidate, evidence Evidence) bool {
	return evidence.ID == candidate.sourceID && candidate.start >= 0 && candidate.end <= len(evidence.Text) && candidate.end > candidate.start
}

func buildCandidateFact(candidate semanticCandidate, evidence Evidence) (SemanticFact, Citation, error) {
	quote := evidence.Text[candidate.start:candidate.end]
	value, unit, currency, ok := normalizeSemanticQuote(candidate.semanticType, quote)
	if !ok || value != candidate.value || unit != candidate.unit || currency != candidate.currency {
		return SemanticFact{}, Citation{}, ErrEvidence
	}
	start := utf8.RuneCountInString(evidence.Text[:candidate.start])
	end := start + utf8.RuneCountInString(quote)
	citation := Citation{EvidenceID: evidence.ID, Version: evidence.Version, Quote: quote, Start: start, End: end,
		DocumentID: evidence.DocumentID, ParsedDocumentID: evidence.ParsedDocumentID,
		NormalizedDigest: evidence.NormalizedDigest, Status: "located"}
	key := evidence.ID + "\x00" + candidate.semanticType + "\x00" + quote + "\x00" + candidate.value
	fact := SemanticFact{ID: "fact_" + TextHash(key)[:24], Type: candidate.semanticType,
		Value: candidate.value, Unit: candidate.unit, Currency: candidate.currency, Citation: citation}
	return fact, citation, nil
}

func sourceSemanticType(semanticType string) bool {
	switch semanticType {
	case "amount", "amount_total", "amount_ceiling", "liability_cap", "party", "party_a", "party_b", "party_buyer", "party_seller", "party_service_provider", "party_customer",
		"approval_authority", "effective_scope", "scope", "milestone", "milestone_delivery", "milestone_acceptance", "milestone_mobilization", "milestone_start", "milestone_activation", "milestone_launch",
		"explicit_start_event", "subject_id", "subject_id_party_a", "subject_id_party_b", "subject_id_party_buyer", "subject_id_party_seller", "subject_id_party_service_provider", "subject_id_party_customer",
		"signing_party", "payee", "responsibility", "approval_valid_from", "approval_valid_until", "contract_signing_date", "contract_effective_date", "contract_review_basis_date":
		return true
	default:
		return false
	}
}

func normalizeSemanticQuote(semanticType, quote string) (value, unit, currency string, ok bool) {
	if semanticType == "amount" || semanticType == "liability_cap" {
		return normalizeQuotedAmount(quote)
	}
	if semanticType == "amount_total" || semanticType == "amount_ceiling" {
		return normalizeTypedAmountQuote(semanticType, quote)
	}
	return normalizeCandidateQuote(semanticType, quote)
}

func normalizeTypedAmountQuote(semanticType, quote string) (string, string, string, bool) {
	value, unit, currency, ok := normalizeQuotedAmount(quote)
	if !ok {
		return "", "", "", false
	}
	match := amountPattern.FindStringSubmatch(quote)
	if len(match) != 6 || amountSemanticType(match[2]) != semanticType {
		return "", "", "", false
	}
	return value, unit, currency, true
}

func normalizeCandidateQuote(semanticType, quote string) (string, string, string, bool) {
	for _, candidate := range candidatesFor(semanticType, quote) {
		if candidate.start == 0 && candidate.end == len(quote) && candidateRepresents(candidate.semanticType, semanticType) {
			return candidate.value, candidate.unit, candidate.currency, true
		}
	}
	return "", "", "", false
}

func candidateRepresents(candidateType, requestedType string) bool {
	return candidateType == requestedType || requestedType == "party" || requestedType == "milestone"
}

func amountSemanticType(label string) string {
	switch label {
	case "合同金额", "合同总价", "合同价款", "采购金额":
		return "amount_total"
	case "采购预算", "项目预算", "审批金额", "审批额度", "授权额度", "预算上限", "最高限额", "最高金额", "责任上限", "赔偿上限":
		return "amount_ceiling"
	default:
		return "amount"
	}
}

func amountNegatedBefore(text string, start int) bool {
	clauseStart := strings.LastIndexAny(text[:start], "。；;\n") + 1
	return amountApprovalNegation.MatchString(strings.TrimSpace(text[clauseStart:start]))
}

func compareAmountCandidates(left, right semanticCandidate) (string, string, string) {
	if left.currency != right.currency {
		return "unsupported", "currency_conversion_not_supported", "两侧金额币种不同且本版没有汇率来源；未换算或推断比较结果。"
	}
	if status, code, summary, handled := compareAmountRoles(left, right); handled {
		return status, code, summary
	}
	return compareEqualAmountFields(left, right)
}

func compareAmountRoles(left, right semanticCandidate) (string, string, string, bool) {
	if left.semanticType == "amount_ceiling" && right.semanticType == "amount_total" {
		status, code, summary := compareAmountToCeiling(right.value, left.value)
		return status, code, summary, true
	}
	if right.semanticType == "amount_ceiling" && left.semanticType == "amount_total" {
		status, code, summary := compareAmountToCeiling(left.value, right.value)
		return status, code, summary, true
	}
	return "", "", "", false
}

func compareEqualAmountFields(left, right semanticCandidate) (string, string, string) {
	if left.value == right.value && left.unit == right.unit {
		return "compatible", "frozen_source_values_match", "两侧冻结来源中的受支持字段值一致；此结论仅限该字段的来源一致性。"
	}
	return "conflict", "frozen_source_values_differ", "两侧冻结来源中的受支持字段值不一致，需人工复核具体条款和适用背景。"
}

func compareAmountToCeiling(amount, ceiling string) (string, string, string) {
	comparison, ok := compareAmountValues(amount, ceiling)
	if !ok {
		return "unsupported", "amount_value_not_comparable", "金额值无法进行精确比较；未推断结果。"
	}
	if comparison <= 0 {
		return "compatible", "contract_amount_within_approved_ceiling", "合同金额未超过冻结来源列明的审批或预算上限。"
	}
	return "conflict", "contract_amount_exceeds_approved_ceiling", "合同金额超过冻结来源列明的审批或预算上限。"
}

func compareAmountValues(left, right string) (int, bool) {
	leftWhole, leftFraction, leftHasFraction := strings.Cut(left, ".")
	rightWhole, rightFraction, rightHasFraction := strings.Cut(right, ".")
	if !validAmountDecimal(leftWhole, leftFraction, leftHasFraction) ||
		!validAmountDecimal(rightWhole, rightFraction, rightHasFraction) {
		return 0, false
	}
	if comparison := compareAmountWhole(leftWhole, rightWhole); comparison != 0 {
		return comparison, true
	}
	return compareAmountFraction(leftFraction, rightFraction), true
}

func compareAmountWhole(left, right string) int {
	left = strings.TrimLeft(left, "0")
	right = strings.TrimLeft(right, "0")
	if left == "" {
		left = "0"
	}
	if right == "" {
		right = "0"
	}
	if len(left) != len(right) {
		return len(left) - len(right)
	}
	return strings.Compare(left, right)
}

func compareAmountFraction(leftFraction, rightFraction string) int {
	for index := range max(len(leftFraction), len(rightFraction)) {
		leftDigit, rightDigit := byte('0'), byte('0')
		if index < len(leftFraction) {
			leftDigit = leftFraction[index]
		}
		if index < len(rightFraction) {
			rightDigit = rightFraction[index]
		}
		if leftDigit != rightDigit {
			return int(leftDigit) - int(rightDigit)
		}
	}
	return 0
}

func validAmountDecimal(whole, fraction string, hasFraction bool) bool {
	return whole != "" && (!hasFraction || fraction != "") && decimalDigits(whole) && decimalDigits(fraction)
}

func decimalDigits(value string) bool {
	for index := range len(value) {
		if value[index] < '0' || value[index] > '9' {
			return false
		}
	}
	return true
}
func partySemanticType(label string) string {
	switch label {
	case "甲方":
		return "party_a"
	case "乙方":
		return "party_b"
	case "买方", "采购人":
		return "party_buyer"
	case "卖方", "供应商":
		return "party_seller"
	case "服务方":
		return "party_service_provider"
	case "客户":
		return "party_customer"
	default:
		return "party"
	}
}

func milestoneSemanticType(label string) string {
	switch label {
	case "交付节点", "交付时间", "交付日期":
		return "milestone_delivery"
	case "验收期限", "验收时间", "验收日期", "验收节点":
		return "milestone_acceptance"
	case "进场时间":
		return "milestone_mobilization"
	case "开工日期", "开工时间":
		return "milestone_start"
	case "开通日期":
		return "milestone_activation"
	case "上线日期":
		return "milestone_launch"
	default:
		return "milestone"
	}
}

func subjectIDSemanticRole(text string, idStart int) (string, int) {
	clauseStart := strings.LastIndexAny(text[:idStart], "。；;\n") + 1
	prefix := text[clauseStart:idStart]
	roleStart, role := -1, ""
	for _, label := range []string{"甲方", "乙方", "买方", "卖方", "采购人", "供应商", "服务方", "客户"} {
		if index := strings.LastIndex(prefix, label); index > roleStart {
			roleStart, role = index, partySemanticType(label)
		}
	}
	if roleStart < 0 {
		return "subject_id", idStart
	}
	return "subject_id_" + role, clauseStart + roleStart
}

func normalizeSourceValue(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func normalizeQuotedAmount(quote string) (value, unit, currency string, ok bool) {
	match := amountPattern.FindStringSubmatch(quote)
	if len(match) != 6 || match[0] != quote {
		return "", "", "", false
	}
	digits, fraction, valid := normalizedAmountDigits(match[3])
	if !valid {
		return "", "", "", false
	}
	value = scaleAmountDigits(digits, len(fraction)-amountUnitPower(match[5]))
	return value, "major_currency", amountCurrency(match[5]), true
}

func normalizedAmountDigits(number string) (string, string, bool) {
	whole, fraction, _ := strings.Cut(number, ".")
	groups := strings.Split(whole, ",")
	if groups[0] == "" || len(groups) > 1 && len(groups[0]) > 3 {
		return "", "", false
	}
	for _, group := range groups[1:] {
		if len(group) != 3 {
			return "", "", false
		}
	}
	digits := strings.TrimLeft(strings.Join(groups, "")+fraction, "0")
	if digits == "" {
		digits = "0"
	}
	return digits, fraction, true
}

func amountUnitPower(unit string) int {
	switch unit {
	case "亿元":
		return 8
	case "万元", "万":
		return 4
	default:
		return 0
	}
}

func scaleAmountDigits(digits string, scale int) string {
	if scale <= 0 {
		return digits + strings.Repeat("0", -scale)
	}
	if len(digits) <= scale {
		return "0." + strings.Repeat("0", scale-len(digits)) + digits
	}
	point := len(digits) - scale
	value := digits[:point] + "." + digits[point:]
	if strings.Contains(value, ".") {
		value = strings.TrimRight(strings.TrimRight(value, "0"), ".")
	}
	if value == "" {
		return "0"
	}
	return value
}

func amountCurrency(unit string) string {
	if unit == "美元" {
		return "USD"
	}
	if unit == "欧元" {
		return "EUR"
	}
	return "CNY"
}
