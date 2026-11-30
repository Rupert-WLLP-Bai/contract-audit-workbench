// File metadata (manifest mirror):
// Purpose: Telecom review output layer: guarded report-to-evaluation/finding conversion (guardTelecomReport, validateTelecomEvidenceInput), evaluation persistence (persistTelecomOutput, telecomEvaluationsPresent), model review (runTelecomModelReview) and terminal agent-review event helpers.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"contractaudit/internal/docir"
	"contractaudit/internal/engine"
	"contractaudit/internal/execution"
	"contractaudit/internal/model"
	"contractaudit/internal/rulepack"
	"contractaudit/internal/telecom"

	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"
)

func guardTelecomReport(caseItem Case, runID, attemptID string, docs []Interpreted, request rulepack.Request, report rulepack.Report, frozenSnapshot []byte) (telecomReviewOutput, error) {
	capabilityList, err := capabilitiesForSnapshot(caseItem, frozenSnapshot)
	if err != nil {
		return telecomReviewOutput{}, err
	}
	if len(capabilityList) == 0 || len(report.Results) != len(capabilityList) {
		return telecomReviewOutput{}, errors.New("governed report does not contain all declared results")
	}
	if isDeclaredReviewCase(caseItem) {
		pack, parseErr := rulepack.Parse(frozenSnapshot)
		if parseErr != nil || report.PackHash != pack.Hash() || report.PackID != pack.Manifest().ID || report.PackVersion != pack.Manifest().Version {
			return telecomReviewOutput{}, errors.New("declared report differs from its frozen RulePack")
		}
	}
	capabilities := make(map[string]governedCapability, len(capabilityList))
	for _, capability := range capabilityList {
		capabilities[capability.ruleID] = capability
	}
	facts := make(map[string]rulepack.Fact, len(request.Facts))
	for _, fact := range request.Facts {
		if fact.ID == "" || fact.RuleID == "" {
			return telecomReviewOutput{}, errors.New("telecom extraction returned an incomplete fact identity")
		}
		if _, exists := facts[fact.ID]; exists {
			return telecomReviewOutput{}, errors.New("telecom extraction returned a duplicate fact identity")
		}
		facts[fact.ID] = fact
	}
	if request.Resource.TenantID != caseItem.TenantID || request.Resource.OrgID != caseItem.OwnerOrgID || request.Resource.CaseID != caseItem.ID {
		return telecomReviewOutput{}, errors.New("telecom request differs from the authorized case")
	}
	verifiedSources, err := telecomSources(docs)
	if err != nil {
		return telecomReviewOutput{}, err
	}
	verified := make(map[telecomSourceKey]rulepack.Source, len(verifiedSources))
	docsBySource := make(map[telecomSourceKey]Interpreted, len(verifiedSources))
	seenDocuments := make(map[string]bool, len(verifiedSources))
	for _, source := range verifiedSources {
		key := telecomSourceKey{id: source.ID, version: source.Version}
		if _, exists := verified[key]; exists {
			return telecomReviewOutput{}, errors.New("telecom source identity is not unique")
		}
		verified[key] = source
	}
	for _, doc := range docs {
		if !doc.Ready {
			continue
		}
		if doc.Document.TenantID != caseItem.TenantID || doc.Document.OrgID != caseItem.OwnerOrgID || doc.Document.CaseID != caseItem.ID {
			return telecomReviewOutput{}, errors.New("telecom parsed document is outside the authorized case")
		}
		if seenDocuments[doc.Document.ID] {
			return telecomReviewOutput{}, errors.New("telecom document identity is not unique")
		}
		seenDocuments[doc.Document.ID] = true
		key := telecomSourceKey{id: doc.Document.ID, version: doc.ParsedDocument.ID}
		docsBySource[key] = doc
	}
	sources := make(map[telecomSourceKey]rulepack.Source, len(request.Sources))
	for _, source := range request.Sources {
		key := telecomSourceKey{id: source.ID, version: source.Version}
		if trusted, exists := verified[key]; !exists || source != trusted {
			return telecomReviewOutput{}, errors.New("telecom source is not bound to the frozen parsed document")
		}
		sources[key] = source
	}
	if len(sources) != len(verified) {
		return telecomReviewOutput{}, errors.New("telecom request omitted a frozen source")
	}
	if err := rulepack.ValidateSources(request); err != nil {
		return telecomReviewOutput{}, err
	}
	seenRules, seenCapabilities := map[string]bool{}, map[string]bool{}
	output := telecomReviewOutput{
		evaluations: make([]ConstraintEval, 0, len(report.Results)),
		findings:    []Finding{},
	}
	var drafts []engine.Draft
	var draftResultIndexes []int
	var draftObjectRefs []string
	for _, result := range report.Results {
		expected, known := capabilities[result.RuleID]
		if !known || result.CapabilityID != expected.capabilityID || result.Domain != expected.domain ||
			result.RuleVersion == "" || (expected.version != "" && result.RuleVersion != expected.version) || result.Mandatory != expected.mandatory ||
			result.ReasonCode == "" || seenRules[result.RuleID] || (!isDeclaredReviewCase(caseItem) && seenCapabilities[result.CapabilityID]) {
			return telecomReviewOutput{}, errors.New("telecom result identity is incomplete or duplicated")
		}
		if result.Relation != rulepack.RelationCompatible && result.Relation != rulepack.RelationConflict &&
			result.Relation != rulepack.RelationInsufficient && result.Relation != rulepack.RelationNotApplicable {
			return telecomReviewOutput{}, errors.New("telecom result has an unsupported relation")
		}
		seenRules[result.RuleID] = true
		seenCapabilities[result.CapabilityID] = true
		objectRefs := make([]string, 0, len(result.FactIDs))
		objectSet := make(map[string]struct{}, len(result.FactIDs))
		factCitations := make(map[rulepack.Citation][]string)
		seenFacts := make(map[string]bool, len(result.FactIDs))
		for _, factID := range result.FactIDs {
			fact, exists := facts[factID]
			if !exists || fact.RuleID != result.RuleID || seenFacts[factID] {
				return telecomReviewOutput{}, errors.New("telecom result refers to a foreign fact")
			}
			seenFacts[factID] = true
			for _, citation := range fact.Citations {
				factCitations[citation] = append(factCitations[citation], factID)
			}
			if fact.ObjectRef != "" {
				objectSet[fact.ObjectRef] = struct{}{}
			}
		}
		for objectRef := range objectSet {
			objectRefs = append(objectRefs, objectRef)
		}
		sort.Strings(objectRefs)
		evalID, err := newID("evl_")
		if err != nil {
			return telecomReviewOutput{}, err
		}
		evaluation := ConstraintEval{
			ID: evalID, RunID: runID, AttemptID: attemptID, CaseID: caseItem.ID,
			Domain: result.Domain, RuleID: result.RuleID, RuleVersion: result.RuleVersion,
			CapabilityID: result.CapabilityID, Mandatory: result.Mandatory,
			Relation: string(result.Relation), ReasonCode: result.ReasonCode,
			Reason: telecomResultReason(result), FactIDs: append([]string(nil), result.FactIDs...),
			ObjectRefs: objectRefs,
		}
		if evaluation.FactIDs == nil {
			evaluation.FactIDs = []string{}
		}
		if evaluation.ObjectRefs == nil {
			evaluation.ObjectRefs = []string{}
		}
		anchors := make([]engine.Anchor, 0, len(result.Citations))
		seenCitations := make(map[telecomSourceKey]map[[2]int]struct{}, len(result.Citations))
		seenEvidence := make(map[EvaluationEvidence]struct{}, len(result.Citations))
		for _, citation := range result.Citations {
			key := telecomSourceKey{id: citation.SourceID, version: citation.SourceVersion}
			source, exists := sources[key]
			if !exists || citation.TenantID != request.Resource.TenantID || citation.CaseID != request.Resource.CaseID ||
				citation.TenantID != source.TenantID || citation.CaseID != source.CaseID || citation.SourceDigest != source.Digest {
				return telecomReviewOutput{}, errors.New("telecom citation identity differs from the frozen source")
			}
			factIDs := factCitations[citation]
			if len(factIDs) == 0 {
				// The compiler directly cites contractual authority and SLA
				// annexes in the result without adding them to its fact IDs.
				factIDs = []string{""}
			}
			doc := docsBySource[key]
			bound := docir.Bind(doc.IR, citation.Quote, citation.Start, citation.End)
			if bound.Status != docir.StatusLocated {
				return telecomReviewOutput{}, errors.New("telecom citation does not bind to the frozen Unicode code-point span")
			}
			ref := ExperienceEvidenceRef{DocumentID: doc.Document.ID, ParsedDocumentID: doc.ParsedDocument.ID,
				NormalizedDigest: doc.ParsedDocument.NormalizedDigest, Quote: bound.Quote, Start: bound.Start, End: bound.End}
			for _, factID := range factIDs {
				evidence := EvaluationEvidence{FactID: factID, Ref: ref}
				if _, exists := seenEvidence[evidence]; !exists {
					evaluation.Evidence = append(evaluation.Evidence, evidence)
					seenEvidence[evidence] = struct{}{}
				}
			}
			bySpan := seenCitations[key]
			if bySpan == nil {
				bySpan = make(map[[2]int]struct{})
				seenCitations[key] = bySpan
			}
			span := [2]int{citation.Start, citation.End}
			if _, exists := bySpan[span]; exists {
				continue
			}
			bySpan[span] = struct{}{}
			anchors = append(anchors, engine.Anchor{
				DocumentID: doc.Document.ID, Quote: bound.Quote, Status: bound.Status,
				Start: bound.Start, End: bound.End, Reason: bound.Reason,
				Page: bound.Page, ElementID: bound.ElementID,
			})
		}
		output.evaluations = append(output.evaluations, evaluation)
		if result.Relation == rulepack.RelationCompatible || result.Relation == rulepack.RelationNotApplicable {
			continue
		}
		objectRef := ""
		if len(objectRefs) == 1 {
			objectRef = objectRefs[0]
		}
		disposition := "insufficient_evidence"
		if result.Relation == rulepack.RelationConflict {
			disposition = "confirm_risk"
		}
		drafts = append(drafts, engine.Draft{
			Domain: result.Domain, Origin: "rule", Relation: string(result.Relation),
			Claim: telecomResultClaim(result), Disposition: disposition,
			UnverifiedReason: telecomUnverifiedReason(result), Anchors: anchors,
		})
		draftResultIndexes = append(draftResultIndexes, len(output.evaluations)-1)
		draftObjectRefs = append(draftObjectRefs, objectRef)
	}
	if len(seenRules) != len(capabilities) || (!isDeclaredReviewCase(caseItem) && len(seenCapabilities) != len(capabilities)) {
		return telecomReviewOutput{}, errors.New("telecom report omitted a mandatory rule")
	}
	if len(frozenSnapshot) == 0 {
		for _, result := range report.Results {
			if result.Relation != rulepack.RelationInsufficient || !isAuthorityReason(result.ReasonCode) {
				return telecomReviewOutput{}, errors.New("telecom compiler returned no snapshot for a non-authority result")
			}
		}
	} else if report.PackHash == "" {
		return telecomReviewOutput{}, errors.New("telecom published RulePack report omitted its content hash")
	}
	made, err := materialize(caseItem.ID, runID, attemptID, stamp(), drafts, docs)
	if err != nil {
		return telecomReviewOutput{}, err
	}
	for i := range made {
		resultIndex := draftResultIndexes[i]
		made[i].RuleID = output.evaluations[resultIndex].RuleID
		made[i].CapabilityID = output.evaluations[resultIndex].CapabilityID
		made[i].ObjectRef = draftObjectRefs[i]
		output.evaluations[resultIndex].FindingID = made[i].ID
	}
	output.findings = made
	return output, nil
}

func telecomResultReason(result rulepack.Result) string {
	if result.LegalAuthorityOutcome == "unknown" {
		reason := strings.TrimSpace(result.LegalAuthorityReason)
		if reason == "" {
			reason = "legal_applicability_unresolved"
		}
		return "法律适用所需的来源或事实依据尚未核实（" + reason + "）。"
	}
	if result.LegalAuthorityOutcome == "not_applicable" {
		return "本次审查冻结的事实条件表明该规范不适用于此规则。"
	}
	switch result.ReasonCode {
	case "contractual_authority_missing":
		return "缺少采购文件或中标文件中的合同依据。"
	case "contractual_authority_ambiguous":
		return "采购文件或中标文件中的合同依据存在歧义。"
	case "authority_value_out_of_range":
		return "合同依据中的阈值超出当前规则支持范围。"
	case "authority_semantics_unsupported":
		return "合同依据的表述无法支持当前规则比较。"
	case "authority_measurement_basis_missing":
		return "合同依据未完整说明可用率的统计口径。"
	case "authority_amount_basis_missing":
		return "合同依据未说明预付款比例的计算基础。"
	case "required_fact_missing":
		return "拟签合同中没有提取到该规则所需的条款。"
	case "required_fact_ambiguous":
		return "拟签合同中存在多个候选条款，无法确定唯一约定。"
	case "minimum_bandwidth_below_threshold":
		return "拟签合同的最低保障带宽低于采购依据要求。"
	case "monthly_availability_below_threshold":
		return "拟签合同的月度可用率低于采购依据要求。"
	case "advance_payment_exceeds_ceiling":
		return "拟签合同的预付款比例超过审批上限。"
	case "minimum_bandwidth_met":
		return "拟签合同的最低保障带宽达到采购依据要求。"
	case "monthly_availability_met":
		return "拟签合同的月度可用率达到采购依据要求。"
	case "advance_payment_within_ceiling":
		return "拟签合同的预付款比例未超过审批上限。"
	default:
		return fmt.Sprintf("规则 %s 的审查结果为 %s（%s）。", result.RuleID, result.Relation, result.ReasonCode)
	}
}

func telecomResultClaim(result rulepack.Result) string {
	reason := telecomResultReason(result)
	if result.Relation == rulepack.RelationConflict {
		return reason
	}
	return fmt.Sprintf("规则 %s 信息不足：%s", result.RuleID, reason)
}

func telecomUnverifiedReason(result rulepack.Result) string {
	if result.Relation != rulepack.RelationInsufficient {
		return ""
	}
	// The report gate for the no-authority path requires the displayed claim and
	// the unverified reason to be the same string, so the reason carries the same
	// rule identity prefix instead of a bare sentence.
	return telecomResultClaim(result)
}

func isAuthorityReason(reason string) bool {
	switch reason {
	case "contractual_authority_missing", "contractual_authority_ambiguous", "authority_value_out_of_range",
		"authority_semantics_unsupported", "authority_measurement_basis_missing", "authority_amount_basis_missing":
		return true
	default:
		return false
	}
}

// validateTelecomEvidenceInput binds the guarded citations to the immutable
// input selected for this attempt before publishing the evaluation rows.

// validateTelecomEvidenceInput binds the guarded citations to the immutable
// input selected for this attempt before publishing the evaluation rows.
func validateTelecomEvidenceInput(st state, attempt Attempt, caseItem Case, output telecomReviewOutput, docs []Interpreted) error {
	input, ok := st.attemptInput(attempt.ID)
	if !ok || attempt.HistoryKind != "frozen" || attempt.InputHash == nil || *attempt.InputHash == "" ||
		input.AttemptID != attempt.ID || input.RunID != attempt.RunID || input.InputHash != *attempt.InputHash ||
		!attemptSelectionsMatchFrozen(st.parseSelectionsForAttempt(attempt.ID), input.Documents) ||
		!frozenInputMatchesSnapshot(st.snapshotOf(attempt.RunID), input.Documents) {
		return errors.New("telecom evaluations lack the selected frozen attempt input")
	}
	frozenByID := make(map[string]FrozenDocument, len(input.Documents))
	for _, frozen := range input.Documents {
		if _, exists := frozenByID[frozen.Document.ID]; exists {
			return errors.New("telecom frozen input contains duplicate documents")
		}
		frozenByID[frozen.Document.ID] = frozen
	}
	docsByID := make(map[string]Interpreted, len(docs))
	for _, doc := range docs {
		if _, exists := docsByID[doc.Document.ID]; exists {
			return errors.New("telecom interpreted input contains duplicate documents")
		}
		docsByID[doc.Document.ID] = doc
	}
	for _, evaluation := range output.evaluations {
		if evaluation.RunID != attempt.RunID || evaluation.AttemptID != attempt.ID || evaluation.CaseID != caseItem.ID {
			return errors.New("telecom evaluation is outside the frozen attempt")
		}
		for _, evidence := range evaluation.Evidence {
			ref := evidence.Ref
			factPresent := evidence.FactID == ""
			for _, factID := range evaluation.FactIDs {
				if factID == evidence.FactID && factID != "" {
					factPresent = true
					break
				}
			}
			frozen, found := frozenByID[ref.DocumentID]
			doc, interpreted := docsByID[ref.DocumentID]
			if !factPresent || !found || !interpreted || !frozen.Ready || !doc.Ready || doc.ParsedDocument == nil ||
				frozen.Document.TenantID != caseItem.TenantID || frozen.Document.OrgID != caseItem.OwnerOrgID ||
				frozen.Document.CaseID != caseItem.ID || frozen.OriginalHash != frozen.Document.Digest ||
				doc.Document.ID != frozen.Document.ID || doc.Document.Digest != frozen.Document.Digest ||
				doc.Document.TenantID != frozen.Document.TenantID || doc.Document.OrgID != frozen.Document.OrgID ||
				doc.Document.CaseID != frozen.Document.CaseID || doc.Document.Role != frozen.Document.Role ||
				frozen.ParsedDocumentID != ref.ParsedDocumentID || frozen.NormalizedHash == nil || *frozen.NormalizedHash != ref.NormalizedDigest {
				return errors.New("telecom citation is outside the selected frozen document")
			}
			parsed := parsedDocumentFromFrozen(frozen)
			stored, exists := st.parsedByID(parsed.ID)
			if !exists || verifyParsed(parsed, frozen.Document) != nil || !reflect.DeepEqual(parsed, stored) ||
				!reflect.DeepEqual(parsed, *doc.ParsedDocument) || doc.Text != parsed.Text || !reflect.DeepEqual(doc.IR, parsed.IR) ||
				docir.Bind(parsed.IR, ref.Quote, ref.Start, ref.End).Status != docir.StatusLocated {
				return errors.New("telecom citation differs from the verified frozen parse")
			}
		}
	}
	return nil
}

func (s *Store) persistTelecomOutput(ctx context.Context, runID, attemptID string, caseItem Case, output telecomReviewOutput, docs []Interpreted, alreadyPresent bool) error {
	return s.updateAuthorizedGovernedExecution(ctx, runID, attemptID, func(st *state) error {
		attempt, ok := st.attemptByID(attemptID)
		if !ok || attempt.RunID != runID || !attemptActive(attempt.State) {
			return errAttemptTerminal
		}
		run, ok := st.runByID(runID)
		if !ok || run.CaseID != caseItem.ID {
			return errors.New("telecom persistence run identity changed")
		}
		currentCase, ok := st.caseByID(caseItem.ID)
		if !ok || !isGovernedReviewCase(currentCase) {
			return errors.New("governed persistence case scope changed")
		}
		if _, _, err := s.trustedTelecomReviewIdentity(*st, runID, attemptID, currentCase); err != nil {
			return err
		}
		if isCloudServicesCase(currentCase) {
			if _, err := cloudPoliciesForAttempt(*st, currentCase, runID, attemptID); err != nil {
				return err
			}
		}
		count, err := telecomEvaluationsPresent(*st, attemptID)
		if err != nil {
			return err
		}
		capabilities, err := capabilitiesForSnapshot(currentCase, attempt.RulePackSnapshot)
		if err != nil || len(capabilities) == 0 {
			return errors.New("frozen governed rule coverage is unavailable")
		}
		if alreadyPresent {
			if count != len(capabilities) {
				return errors.New("persisted telecom results are incomplete")
			}
			return nil
		}
		if count != 0 {
			if count == len(output.evaluations) && len(output.evaluations) == len(capabilities) {
				return nil
			}
			return errors.New("telecom results would overwrite an existing partial report")
		}
		if len(output.evaluations) != len(capabilities) {
			return errors.New("governed persistence requires every declared result")
		}
		if attempt.RulePackCompilerRef != telecom.CompilerRef && attempt.RulePackCompilerRef != governedCompilerMarker {
			return errors.New("telecom RulePack compiler identity was not frozen before results")
		}
		if err := validateTelecomEvidenceInput(*st, attempt, currentCase, output, docs); err != nil {
			return err
		}
		st.Findings = append(st.Findings, output.findings...)
		st.Evaluations = append(st.Evaluations, output.evaluations...)
		return nil
	})
}

func telecomEvaluationsPresent(st state, attemptID string) (int, error) {
	attempt, ok := st.attemptByID(attemptID)
	if !ok {
		return 0, errors.New("governed review attempt is unavailable")
	}
	run, ok := st.runByID(attempt.RunID)
	if !ok {
		return 0, errors.New("governed review run is unavailable")
	}
	caseItem, ok := st.caseByID(run.CaseID)
	if !ok {
		return 0, errors.New("governed review case is unavailable")
	}
	if isDeclaredReviewCase(caseItem) {
		pack, err := ParseFrozenGovernedRulePack(attempt, caseItem)
		if err != nil || pack == nil {
			return 0, errors.New("declared review has no valid frozen RulePack")
		}
	}
	capabilities, err := capabilitiesForSnapshot(caseItem, attempt.RulePackSnapshot)
	if err != nil {
		return 0, err
	}
	known := make(map[string]bool, len(capabilities))
	for _, capability := range capabilities {
		known[capability.ruleID] = true
	}
	if len(known) == 0 {
		return 0, errors.New("attempt is outside a governed review scope")
	}
	seen := make(map[string]bool, len(known))
	count := 0
	for _, evaluation := range st.Evaluations {
		if evaluation.AttemptID != attemptID || !known[evaluation.RuleID] {
			continue
		}
		if seen[evaluation.RuleID] {
			return 0, errors.New("duplicate persisted governed result")
		}
		seen[evaluation.RuleID] = true
		count++
	}
	if count != 0 && count != len(known) {
		return 0, errors.New("incomplete persisted governed result set")
	}
	return count, nil
}

// Dedicated-line reviews use their frozen rules and agent tools; the legacy
// non-cloud model entry point is a warranty-specific contract.

// Dedicated-line reviews use their frozen rules and agent tools; the legacy
// non-cloud model entry point is a warranty-specific contract.
func runApplicableTelecomModelReview(caseItem Case, run func() error) error {
	if isTelecomDedicatedLineCase(caseItem) {
		return nil
	}
	return run()
}

func (s *Store) runTelecomModelReview(ctx context.Context, runID, attemptID string, models Models, docs []Interpreted, caseItem Case, recorder attemptRecorder) error {
	var proposal model.Warranty
	var cloudProposals []struct {
		policy model.CloudPolicy
		review model.CloudReview
	}
	var modelErr error
	stages := []execution.Stage{
		{Name: "model_review", Run: func(stageCtx context.Context) error {
			if _, _, _, err := s.authorizeTelecomStage(stageCtx, runID, attemptID); err != nil {
				modelErr = err
				return err
			}
			if models == nil {
				modelErr = errModelNotConfigured
				return modelErr
			}
			if isCloudServicesCase(caseItem) {
				materials := make([]model.Material, 0, len(docs))
				for _, doc := range docs {
					if doc.Document.Role == "draft_contract" && doc.Ready {
						materials = append(materials, model.Material{ID: doc.Document.ID, Role: doc.Document.Role, Text: doc.Text, Ready: true})
					}
				}
				if len(materials) == 0 {
					modelErr = errors.New("insufficient_ready_documents")
					return modelErr
				}
				reviewer, ok := models.(interface {
					CloudContract(context.Context, model.CloudPolicy, []model.Material) (model.CloudReview, error)
				})
				if !ok {
					modelErr = errModelNotConfigured
					return modelErr
				}
				stored, err := s.snapshotForAttemptMetadataContext(stageCtx, attemptID)
				if err != nil {
					modelErr = err
					return err
				}
				policies, err := cloudPoliciesForAttempt(stored, caseItem, runID, attemptID)
				if err != nil {
					modelErr = err
					return err
				}
				for _, ref := range policies {
					policy, err := s.cloudPolicyForReview(stageCtx, caseItem, runID, attemptID, ref)
					if err != nil {
						modelErr = err
						return err
					}
					review, err := reviewer.CloudContract(stageCtx, policy, materials)
					if err != nil {
						modelErr = err
						return err
					}
					cloudProposals = append(cloudProposals, struct {
						policy model.CloudPolicy
						review model.CloudReview
					}{policy: policy, review: review})
				}
			} else {
				if readyCount(docs) < 2 {
					modelErr = errors.New("insufficient_ready_documents")
					return modelErr
				}
				materials := make([]model.Material, len(docs))
				for i, doc := range docs {
					materials[i] = model.Material{ID: doc.Document.ID, Role: doc.Document.Role, Text: doc.Text, Ready: doc.Ready, ParseError: doc.ParseError}
				}
				proposal, modelErr = models.Warranty(stageCtx, materials)
			}
			if recordErr := recorder.err(); recordErr != nil {
				return recordErr
			}
			return modelErr
		}},
		{Name: "citation_verification", Run: func(stageCtx context.Context) error {
			if _, _, _, err := s.authorizeTelecomStage(stageCtx, runID, attemptID); err != nil {
				modelErr = err
				return err
			}
			var drafts []engine.Draft
			var err error
			if isCloudServicesCase(caseItem) {
				for _, proposed := range cloudProposals {
					var reviewed []engine.Draft
					reviewed, err = cloudModelDrafts(proposed.review, docs, proposed.policy)
					if err != nil {
						break
					}
					drafts = append(drafts, reviewed...)
				}
			} else {
				sources := sourcesOf(docs)
				quotes := make([]engine.QuoteRef, len(proposal.Quotes))
				for i, quote := range proposal.Quotes {
					quotes[i] = engine.QuoteRef{DocumentID: quote.DocumentID, Quote: quote.Quote}
				}
				_, drafts, err = engine.AcceptWarranty(sources, engine.Proposal{
					Claim: proposal.Claim, Relation: proposal.Relation,
					Disposition: proposal.Disposition, Quotes: quotes,
				})
			}
			if err != nil {
				modelErr = err
				return err
			}
			made, err := materialize(caseItem.ID, runID, attemptID, stamp(), drafts, docs)
			if err != nil {
				modelErr = err
				return err
			}
			var added []Finding
			if err := s.updateAuthorizedGovernedExecution(stageCtx, runID, attemptID, func(next *state) error {
				attempt, ok := next.attemptByID(attemptID)
				if !ok || attempt.RunID != runID || !attemptActive(attempt.State) {
					return errAttemptTerminal
				}
				currentCase, ok := next.caseByID(caseItem.ID)
				if !ok {
					return errors.New("telecom model case is unavailable")
				}
				if _, _, err := s.trustedTelecomReviewIdentity(*next, runID, attemptID, currentCase); err != nil {
					return err
				}
				if isCloudServicesCase(currentCase) {
					if _, err := cloudPoliciesForAttempt(*next, currentCase, runID, attemptID); err != nil {
						return err
					}
				}
				for _, finding := range made {
					idx := -1
					for i := range next.Findings {
						current := &next.Findings[i]
						if current.AttemptID == attemptID && current.Origin == finding.Origin && current.Domain == finding.Domain && current.Relation == finding.Relation && current.Claim == finding.Claim &&
							(!isCloudServicesCase(currentCase) || current.UnverifiedReason == finding.UnverifiedReason) {
							idx = i
							break
						}
					}
					if idx < 0 {
						next.Findings = append(next.Findings, finding)
						added = append(added, finding)
						continue
					}
					existing := &next.Findings[idx]
					existing.DispositionSuggestion = finding.DispositionSuggestion
					existing.UnverifiedReason = finding.UnverifiedReason
					existing.Severity = finding.Severity
					existing.SeveritySource = finding.SeveritySource
					for _, anchor := range finding.Anchors {
						found := false
						for _, existingAnchor := range existing.Anchors {
							if existingAnchor.DocumentID == anchor.DocumentID && existingAnchor.ParsedDocumentID == anchor.ParsedDocumentID &&
								existingAnchor.Quote == anchor.Quote && existingAnchor.Status == anchor.Status &&
								existingAnchor.Start == anchor.Start && existingAnchor.End == anchor.End {
								found = true
								break
							}
						}
						if !found {
							existing.Anchors = append(existing.Anchors, anchor)
						}
					}
				}
				return nil
			}); err != nil {
				modelErr = err
				return err
			}
			if !isCloudServicesCase(caseItem) && hasVerifiedFinding(added) {
				return s.recordFirstVerifiedFinding(stageCtx, recorder, attemptID)
			}
			return nil
		}},
	}
	if err := execution.Run(ctx, recorder, stages...); err != nil {
		if recorder.err() != nil {
			return recorder.err()
		}
		if modelErr != nil {
			return modelErr
		}
		return err
	}
	return modelErr
}

func telecomStageTerminal(events []ExecutionEvent, phase string) (string, bool) {
	status := ""
	for _, event := range events {
		if event.Phase != phase {
			continue
		}
		if event.EventType == "node_completed" || event.EventType == "node_failed" {
			status = event.Status
		}
	}
	return status, status != ""
}

func telecomAgentReviewWasPartial(events []ExecutionEvent) bool {
	status := ""
	for _, event := range events {
		if event.Phase == "agent_review_result" && event.EventType == "agent_review_event" {
			status = event.Status
		}
	}
	return status != "" && status != "completed"
}

func telecomAgentReviewResult(events []ExecutionEvent) (string, string) {
	status, errorCode := "", ""
	for _, event := range events {
		if event.Phase != "agent_review_result" || event.EventType != "agent_review_event" {
			continue
		}
		status = event.Status
		if event.ErrorCode == nil {
			errorCode = ""
		} else {
			errorCode = *event.ErrorCode
		}
	}
	return status, errorCode
}

func recordTelecomAgentReviewResult(ctx context.Context, recorder attemptRecorder, status, errorCode string) error {
	return recorder.RecordExecutionEvent(ctx, execution.Event{
		ParentSpanID: execution.ParentSpanID(ctx), NodeKind: "agent_review", Phase: "agent_review_result",
		EventType: "agent_review_event", At: time.Now().UTC(), Status: status, ErrorCode: errorCode,
	})
}
