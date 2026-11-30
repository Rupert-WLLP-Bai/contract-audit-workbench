// File metadata (manifest mirror):
// Purpose: Cloud-services review governance: capability selection for governed telecom/cloud cases and frozen cloud policy bindings (validateCloudPolicyBindings, cloudPoliciesForAttempt, cloudPolicyForReview) plus the cloud model draft converter.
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
	"contractaudit/internal/model"
	"contractaudit/internal/rulepack"
	"contractaudit/internal/telecom"

	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

func capabilitiesForCase(item Case) []governedCapability {
	if isTelecomDedicatedLineCase(item) {
		return telecomCapabilities
	}
	if isCloudServicesCase(item) {
		return cloudCapabilities
	}
	return nil
}

func capabilitiesForSnapshot(item Case, snapshot []byte) ([]governedCapability, error) {
	if !isDeclaredReviewCase(item) {
		return capabilitiesForCase(item), nil
	}
	pack, err := rulepack.Parse(snapshot)
	if err != nil || telecom.ValidateDeclaredPack(pack, rulepack.BusinessScope{
		BusinessLine: item.BusinessLine, Scenario: item.Scenario, ContractType: item.ContractType,
	}, item.TenantID) != nil {
		return nil, errors.New("declared RulePack snapshot does not match the case")
	}
	manifest := pack.Manifest()
	capabilities := make([]governedCapability, 0, len(manifest.Rules))
	for _, rule := range manifest.Rules {
		capabilities = append(capabilities, governedCapability{ruleID: rule.RuleID, capabilityID: rule.CapabilityID,
			domain: rule.Domain, version: rule.Version, mandatory: rule.Mandatory})
	}
	return capabilities, nil
}

type cloudPolicyRef struct {
	ref       KnowledgeRef
	version   string
	selection GovernedKnowledgeSelection
}

// validateCloudPolicyBindings requires a frozen, published policy source for
// every mandatory cloud rule. The identity uses the display version in the
// RulePack and the content-addressed version in the governance snapshot.

// validateCloudPolicyBindings requires a frozen, published policy source for
// every mandatory cloud rule. The identity uses the display version in the
// RulePack and the content-addressed version in the governance snapshot.
func validateCloudPolicyBindings(snapshot RunSnapshot, knowledge ReviewKnowledgeSnapshot, tenantID string) ([]cloudPolicyRef, error) {
	sealed, err := sealKnowledgeSnapshot(knowledge)
	if err != nil || knowledge.Encoding != "review-knowledge-snapshot/v1" ||
		knowledge.SnapshotSHA256 == "" || sealed.SnapshotSHA256 != knowledge.SnapshotSHA256 {
		return nil, errors.New("cloud governance snapshot is invalid")
	}
	if snapshot.RulePackCompilerRef != governedCompilerMarker || len(snapshot.RulePackSnapshot) == 0 ||
		sha256Bytes(snapshot.RulePackSnapshot) != snapshot.RulePackDigest ||
		telecom.ValidateCloudServicesRulePack(snapshot.RulePackSnapshot) != nil {
		return nil, errors.New("cloud governed RulePack freeze is invalid")
	}
	pack, err := rulepack.Parse(snapshot.RulePackSnapshot)
	if err != nil {
		return nil, errors.New("cloud governed RulePack cannot be decoded")
	}
	manifest := pack.Manifest()
	packRef := knowledge.RulePack
	if tenantID == "" || manifest.TenantID != tenantID || manifest.ID != snapshot.RulePackID ||
		manifest.Version != snapshot.RulePackVersion || pack.Hash() != snapshot.RulePackHash ||
		packRef.PackID != snapshot.RulePackID || packRef.Version != snapshot.RulePackVersion ||
		packRef.ContentHash != snapshot.RulePackHash || packRef.SnapshotDigest != snapshot.RulePackDigest ||
		packRef.CompilerRef != governedCompilerMarker || packRef.PointerRevision < 1 ||
		knowledge.Scope.BusinessLine != "ENT" || knowledge.Scope.Scenario != "cloud_services" || knowledge.Scope.ContractType != "service" {
		return nil, errors.New("cloud policy and RulePack identities differ")
	}
	required := make(map[string]bool, len(cloudCapabilities))
	for _, capability := range cloudCapabilities {
		required[capability.ruleID] = true
	}
	seenPolicies := make(map[KnowledgeRef]bool)
	var policies []cloudPolicyRef
	for _, rule := range manifest.Rules {
		if !required[rule.RuleID] {
			continue
		}
		matched := false
		for _, source := range rule.AuthoritySources {
			if source.Kind != "internal_policy" && source.Kind != "synthetic_demo" {
				continue
			}
			var selected *GovernedKnowledgeSelection
			for i := range knowledge.RequiredPolicies {
				candidate := &knowledge.RequiredPolicies[i]
				if candidate.Ref.KnowledgeID == source.ID && candidate.Ref.VersionID == knowledgeVersionID(tenantID, source.ID, source.Version) {
					if selected != nil {
						return nil, errors.New("cloud policy source is ambiguous")
					}
					selected = candidate
				}
			}
			if selected == nil || !selected.Required || selected.Kind != "policy" || selected.PointerRevision < 1 ||
				!validKnowledgeHash(selected.Ref.ContentSHA256) ||
				(source.Kind == "internal_policy" && selected.SourceType != "reference") ||
				(source.Kind == "synthetic_demo" && selected.SourceType != "synthetic_policy") {
				return nil, errors.New("cloud rule source is not an exact approved policy")
			}
			binding := selected.Binding
			if binding.PackID != packRef.PackID || binding.PackVersion != packRef.Version ||
				binding.PackContentHash != packRef.ContentHash || binding.PackSnapshotDigest != packRef.SnapshotDigest ||
				binding.CompilerRef != packRef.CompilerRef || !cloudBindingCoversRule(binding, rule.RuleID) {
				return nil, errors.New("cloud rule has no reviewed policy source binding")
			}
			matched = true
			if !seenPolicies[selected.Ref] {
				seenPolicies[selected.Ref] = true
				policies = append(policies, cloudPolicyRef{ref: selected.Ref, version: source.Version, selection: *selected})
			}
		}
		if !matched {
			return nil, errors.New("cloud mandatory rule has no approved policy source")
		}
	}
	return policies, nil
}

func cloudBindingCoversRule(binding PolicyRuleBinding, ruleID string) bool {
	bound := slices.Contains(binding.RuleIDs, ruleID)
	if !bound {
		return false
	}
	for _, span := range binding.SourceSpans {
		if span.RuleID == ruleID && span.Start >= 0 && span.End > span.Start && span.Quote != "" {
			return true
		}
	}
	return false
}

func cloudPoliciesForAttempt(st state, caseItem Case, runID, attemptID string) ([]cloudPolicyRef, error) {
	run, ok := st.runByID(runID)
	if !ok || run.CaseID != caseItem.ID || !isCloudServicesCase(caseItem) {
		return nil, errors.New("cloud review run or case scope changed")
	}
	attempt, ok := st.attemptByID(attemptID)
	if !ok || attempt.RunID != runID || !attemptActive(attempt.State) {
		return nil, errAttemptTerminal
	}
	snapshot := st.snapshotOf(runID)
	if snapshot.GovernedKnowledge == nil {
		return nil, errors.New("cloud review has no governed policy snapshot")
	}
	if _, err := ParseFrozenGovernedRulePack(attempt, caseItem); err != nil {
		return nil, err
	}
	if attempt.RulePackCompilerRef != snapshot.RulePackCompilerRef || attempt.RulePackID != snapshot.RulePackID ||
		attempt.RulePackVersion != snapshot.RulePackVersion || attempt.RulePackHash != snapshot.RulePackHash ||
		attempt.RulePackSnapshotDigest != snapshot.RulePackDigest ||
		attempt.RulePackPointerRevision != snapshot.GovernedKnowledge.RulePack.PointerRevision ||
		!bytes.Equal(attempt.RulePackSnapshot, snapshot.RulePackSnapshot) {
		return nil, errors.New("cloud attempt and governance RulePack freezes differ")
	}
	return validateCloudPolicyBindings(snapshot, *snapshot.GovernedKnowledge, caseItem.TenantID)
}

func (s *Store) cloudPolicyForReview(ctx context.Context, caseItem Case, runID, attemptID string, wanted cloudPolicyRef) (model.CloudPolicy, error) {
	st, err := s.snapshotForAttemptMetadataContext(ctx, attemptID)
	if err != nil {
		return model.CloudPolicy{}, err
	}
	currentCase, ok := st.caseByID(caseItem.ID)
	if !ok || !isCloudServicesCase(currentCase) {
		return model.CloudPolicy{}, errors.New("cloud review case scope changed")
	}
	actor, err := s.authorizeAttemptExecution(st, runID, attemptID)
	if err != nil {
		return model.CloudPolicy{}, err
	}
	snapshot := st.snapshotOf(runID)
	policies, err := cloudPoliciesForAttempt(st, currentCase, runID, attemptID)
	if err != nil {
		return model.CloudPolicy{}, err
	}
	var selected *cloudPolicyRef
	for i := range policies {
		if policies[i].ref == wanted.ref && policies[i].version == wanted.version {
			selected = &policies[i]
			break
		}
	}
	if selected == nil {
		return model.CloudPolicy{}, errors.New("cloud policy is absent from the frozen rule bindings")
	}
	content, err := s.ReadFrozenGovernedKnowledge(ctx, actor, currentCase.ID, *snapshot.GovernedKnowledge, selected.ref)
	if err != nil {
		return model.CloudPolicy{}, err
	}
	if content.Ref != selected.ref || content.Kind != "policy" || strings.TrimSpace(content.Body) == "" {
		return model.CloudPolicy{}, errors.New("frozen cloud policy content is invalid")
	}
	body := []rune(content.Body)
	for _, span := range selected.selection.Binding.SourceSpans {
		if span.Start < 0 || span.End <= span.Start || span.End > len(body) || string(body[span.Start:span.End]) != span.Quote {
			return model.CloudPolicy{}, errors.New("frozen cloud policy source span does not match its body")
		}
	}
	return model.CloudPolicy{ID: selected.ref.KnowledgeID, Version: selected.version, Body: content.Body}, nil
}

func cloudModelDrafts(review model.CloudReview, docs []Interpreted, policy model.CloudPolicy) ([]engine.Draft, error) {
	if len(review.Findings) > 4 || strings.TrimSpace(policy.ID) == "" || strings.TrimSpace(policy.Version) == "" || strings.TrimSpace(policy.Body) == "" {
		return nil, engine.ErrRejected
	}
	drafts := make([]engine.Draft, 0, len(review.Findings))
	seenDomains := make(map[string]bool, len(review.Findings))
	for _, proposed := range review.Findings {
		validDomain := proposed.Domain == "liability" || proposed.Domain == "data_security" || proposed.Domain == "intellectual_property" || proposed.Domain == "renewal"
		if !validDomain || seenDomains[proposed.Domain] || strings.TrimSpace(proposed.Claim) == "" || utf8.RuneCountInString(proposed.Claim) > 1000 ||
			strings.TrimSpace(proposed.PolicyClause) == "" || utf8.RuneCountInString(proposed.PolicyClause) > 1000 || !strings.Contains(policy.Body, proposed.PolicyClause) {
			return nil, engine.ErrRejected
		}
		seenDomains[proposed.Domain] = true
		var doc *Interpreted
		for i := range docs {
			if docs[i].Document.ID == proposed.DocumentID && docs[i].Document.Role == "draft_contract" {
				if doc != nil {
					return nil, engine.ErrRejected
				}
				doc = &docs[i]
			}
		}
		if doc == nil || !doc.Ready || doc.ParsedDocument == nil || doc.ParsedDocument.ID == "" ||
			doc.ParsedDocument.DocumentID != doc.Document.ID || doc.ParsedDocument.OriginalDigest != doc.Document.Digest ||
			doc.ParsedDocument.NormalizedDigest == "" || doc.ParsedDocument.NormalizedDigest != doc.IR.NormalizedDigest ||
			doc.ParsedDocument.ArtifactDigest == "" || proposed.Quote == "" || utf8.RuneCountInString(proposed.Quote) > 10000 ||
			!strings.Contains(doc.IR.NormalizedText, proposed.Quote) {
			return nil, engine.ErrRejected
		}
		byteStart := strings.Index(doc.IR.NormalizedText, proposed.Quote)
		start := utf8.RuneCountInString(doc.IR.NormalizedText[:byteStart])
		end := start + utf8.RuneCountInString(proposed.Quote)
		bound := docir.Bind(doc.IR, proposed.Quote, start, end)
		if bound.Status != docir.StatusLocated {
			return nil, engine.ErrRejected
		}
		anchor := engine.Anchor{DocumentID: doc.Document.ID, Quote: bound.Quote, Status: bound.Status,
			Start: bound.Start, End: bound.End, Reason: bound.Reason, Page: bound.Page, ElementID: bound.ElementID}
		drafts = append(drafts, engine.Draft{Domain: proposed.Domain, Origin: "model", Relation: "insufficient",
			Claim: proposed.Claim, Disposition: "insufficient_evidence", Anchors: []engine.Anchor{anchor},
			UnverifiedReason: fmt.Sprintf("模型建议尚需人工核验；引用制度 %s 版本 %s：%s", policy.ID, policy.Version, proposed.PolicyClause)})
	}
	return drafts, nil
}
