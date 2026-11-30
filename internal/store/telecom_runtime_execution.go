// File metadata (manifest mirror):
// Purpose: Telecom/cloud governed review execution pipeline: attempt authorization (authorizeTelecomStage, trustedTelecomReviewIdentity), execution orchestration (executeTelecomAttempt), frozen RulePack compilation/freeze helpers and the telecom attempt gate.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/docir"
	"contractaudit/internal/engine"
	"contractaudit/internal/execution"
	"contractaudit/internal/execution/steps"
	"contractaudit/internal/model"
	"contractaudit/internal/rulepack"
	"contractaudit/internal/telecom"

	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"time"
)

func (s *Store) telecomAttempt(st state, runID string) bool {
	run, ok := st.runByID(runID)
	if !ok {
		return false
	}
	item, ok := st.caseByID(run.CaseID)
	return ok && isGovernedReviewCase(item)
}

func (s *Store) authorizeTelecomStage(ctx context.Context, runID, attemptID string) (Case, access.Principal, access.Resource, error) {
	st, err := s.snapshotForAttemptMetadataContext(ctx, attemptID)
	if err != nil {
		return Case{}, access.Principal{}, access.Resource{}, err
	}
	run, ok := st.runByID(runID)
	if !ok {
		return Case{}, access.Principal{}, access.Resource{}, errors.New("governed review run is unavailable")
	}
	item, ok := st.caseByID(run.CaseID)
	if !ok || !isGovernedReviewCase(item) {
		return Case{}, access.Principal{}, access.Resource{}, errors.New("governed review case scope changed")
	}
	principal, resource, err := s.trustedTelecomReviewIdentity(st, runID, attemptID, item)
	return item, principal, resource, err
}

func (s *Store) executeTelecomAttempt(parent, ctx context.Context, runID, attemptID string, models Models, recorder attemptRecorder) {
	initial, err := s.snapshotForAttemptMetadataContext(ctx, attemptID)
	if err != nil {
		_ = s.finishAttemptAfterExecution(parent, ctx, runID, attemptID, "failed", "", "execution_persistence_failed")
		return
	}
	if attempt, ok := initial.attemptByID(attemptID); !ok || attempt.RunID != runID || !attemptActive(attempt.State) {
		return
	}
	priorResults, resultErr := telecomEvaluationsPresent(initial, attemptID)
	if resultErr != nil {
		if parent.Err() == nil {
			_ = s.finishAttemptAfterExecution(parent, ctx, runID, attemptID, "failed", "", "execution_failed")
		}
		return
	}

	var docs []Interpreted
	var caseItem Case
	var request rulepack.Request
	var report rulepack.Report
	var frozenSnapshot []byte
	var legacyFrozenAuthority bool
	var contentHash, snapshotDigest string
	var output telecomReviewOutput
	var modelErr error
	var toolEvidenceNote string
	var agentReviewIncomplete bool
	var agentReviewFailed bool
	agentReviewFailureCode := "agent_review_failed"
	if _, _, _, err := s.authorizeTelecomStage(ctx, runID, attemptID); err != nil {
		if parent.Err() == nil {
			code := "execution_failed"
			if errors.Is(err, errAttemptAuthorizationRevoked) {
				code = "authorization_revoked"
			}
			_ = s.finishAttemptAfterExecution(parent, ctx, runID, attemptID, "failed", "", code)
		}
		return
	}

	authorizeAndPrepare := execution.Stage{Name: "authorized_input", Run: func(stageCtx context.Context) error {
		authorizedCase, principal, resource, err := s.authorizeTelecomStage(stageCtx, runID, attemptID)
		if err != nil {
			return err
		}
		caseItem = authorizedCase
		if isGovernedReviewCase(caseItem) {
			stored, err := s.snapshotForAttemptMetadataContext(stageCtx, attemptID)
			if err != nil {
				return err
			}
			attempt, ok := stored.attemptByID(attemptID)
			if !ok || attempt.RunID != runID {
				return errors.New("frozen governed attempt identity is unavailable")
			}
			if attempt.RulePackCompilerRef == governedCompilerMarker {
				frozen := stored.snapshotOf(runID)
				if frozen.RunID != runID || frozen.GovernedKnowledge == nil {
					return errors.New("frozen governed review snapshot is unavailable")
				}
				actor, err := s.authorizeAttemptExecution(stored, runID, attemptID)
				if err != nil {
					return err
				}
				if err := s.ValidateFrozenGovernedKnowledgeSnapshot(stageCtx, actor, caseItem.ID, *frozen.GovernedKnowledge); err != nil {
					return err
				}
			}
			if isCloudServicesCase(caseItem) {
				if _, err := cloudPoliciesForAttempt(stored, caseItem, runID, attemptID); err != nil {
					return err
				}
			}
		}
		docs, err = s.prepareAttempt(stageCtx, runID, attemptID, models)
		if err != nil {
			return err
		}
		sources, err := telecomSources(docs)
		if err != nil {
			return err
		}
		request = rulepack.Request{
			Principal: principal, Resource: resource, BusinessLine: caseItem.BusinessLine,
			Scenario: caseItem.Scenario, ContractType: caseItem.ContractType, At: time.Now().UTC(), Sources: sources,
		}
		if isDeclaredReviewCase(caseItem) {
			stored, err := s.snapshotForAttemptMetadataContext(stageCtx, attemptID)
			if err != nil {
				return err
			}
			frozen := stored.snapshotOf(runID)
			if frozen.ComparatorRef != engine.ComparatorRef+"+"+telecom.DeclaredCompilerRef || frozen.GovernedKnowledge == nil {
				return errors.New("declared extractor identity or business time was not frozen")
			}
			request.At, err = time.Parse(time.RFC3339Nano, frozen.GovernedKnowledge.BusinessAt)
			if err != nil || request.At.IsZero() {
				return errors.New("declared review business time is invalid")
			}
		}
		return nil
	}}

	stages := []execution.Stage{authorizeAndPrepare}
	if priorResults == 0 {
		stages = append(stages,
			execution.Stage{Name: "fact_extraction", Run: func(stageCtx context.Context) error {
				_, principal, resource, authErr := s.authorizeTelecomStage(stageCtx, runID, attemptID)
				if authErr != nil {
					return authErr
				}
				request.Principal, request.Resource = principal, resource
				var facts []rulepack.Fact
				var err error
				if isDeclaredReviewCase(caseItem) {
					stored, loadErr := s.snapshotForAttemptMetadataContext(stageCtx, attemptID)
					if loadErr != nil {
						return loadErr
					}
					attempt, ok := stored.attemptByID(attemptID)
					if !ok || attempt.RunID != runID {
						return errors.New("declared review attempt is unavailable")
					}
					pack, loadErr := ParseFrozenGovernedRulePack(attempt, caseItem)
					if loadErr != nil {
						return loadErr
					}
					if pack == nil {
						return errors.New("declared review requires a frozen published RulePack")
					}
					facts, err = telecom.ExtractDeclared(request, pack)
				} else {
					facts, err = telecom.Extract(request)
				}
				if err != nil {
					return err
				}
				request.Facts = facts
				return nil
			}},
			execution.Stage{Name: "tool_evidence", Run: func(stageCtx context.Context) error {
				if isDeclaredReviewCase(caseItem) {
					return nil
				}
				// Only a durable worker claim with a configured reader consumes the
				// tool: the legacy in-process pipeline keeps its established
				// behaviour, and a missing reader is never treated as success.
				claim, ok := s.claimForAttempt(attemptID)
				if executionScopeRequiresClaim(stageCtx) && (!ok || !claimMatchesExecutionScope(stageCtx, claim)) {
					return errLeaseLost
				}
				if !ok || claim.JobID == "" || s.toolEvidenceReader() == nil {
					return nil
				}
				outcome, err := s.consumeToolEvidence(stageCtx, runID, attemptID, claim, caseItem, request, docs)
				for _, capability := range outcome.Capabilities {
					recorder.remember(recorder.RecordExecutionEvent(stageCtx, execution.Event{
						NodeKind: "tool_call", Phase: "evidence_tool", EventType: "tool_evidence",
						Status: capability.Status, ErrorCode: capability.ReasonCode, ModelRef: capability.CapabilityID,
					}))
				}
				if len(outcome.Accepted) > 0 {
					request.Facts = appendToolEvidenceFacts(request.Facts, outcome.Accepted)
				}
				switch {
				case err != nil:
					toolEvidenceNote = "工具冻结证据不可用，已保留确定性规则结果。"
				case outcome.Incomplete:
					toolEvidenceNote = "工具冻结证据存在失败或被拒绝的必检能力，已保留确定性规则结果。"
				case len(outcome.Accepted) == 0:
					toolEvidenceNote = "工具未找到可核验语句，已保留确定性规则结果。"
				}
				return nil
			}},
			execution.Stage{Name: "rulepack", Run: func(stageCtx context.Context) error {
				_, principal, resource, authErr := s.authorizeTelecomStage(stageCtx, runID, attemptID)
				if authErr != nil {
					return authErr
				}
				request.Principal, request.Resource = principal, resource
				stored, err := s.snapshotForAttemptMetadataContext(stageCtx, attemptID)
				if err != nil {
					return err
				}
				attempt, ok := stored.attemptByID(attemptID)
				if !ok || attempt.RunID != runID || !attemptActive(attempt.State) {
					return errAttemptTerminal
				}
				var frozenGovernedPack *rulepack.Pack
				hasGovernedIdentity := attempt.RulePackID != "" || attempt.RulePackVersion != "" || attempt.RulePackPointerRevision != 0
				if attempt.RulePackCompilerRef == governedCompilerMarker || hasGovernedIdentity {
					if attempt.RulePackCompilerRef != governedCompilerMarker {
						return errors.New("frozen governed RulePack compiler identity is incomplete")
					}
					frozenGovernedPack, err = ParseFrozenGovernedRulePack(attempt, caseItem)
					if err != nil {
						return err
					}
					frozenSnapshot = append([]byte(nil), attempt.RulePackSnapshot...)
					contentHash, snapshotDigest = attempt.RulePackHash, attempt.RulePackSnapshotDigest
					request.Facts = append([]rulepack.Fact(nil), request.Facts...)
					runSnapshot := stored.snapshotOf(runID)
					if runSnapshot.GovernedKnowledge != nil {
						request.AuthorityGates, err = rulepackAuthorityGates(runSnapshot.GovernedKnowledge)
						if err != nil {
							return err
						}
					} else {
						request.AuthorityGates = nil
					}
					legacyFrozenAuthority = legacyFrozenAuthoritySemantics(runSnapshot, frozenGovernedPack)
				} else if attempt.RulePackCompilerRef != "" || len(attempt.RulePackSnapshot) > 0 ||
					attempt.RulePackHash != "" || attempt.RulePackSnapshotDigest != "" {
					// Historical snapshots keep their original compiler ref. Replaying
					// one with the current extractor would change citations while
					// the frozen identity still said it was the old compiler.
					if attempt.RulePackCompilerRef != telecom.CompilerRef {
						return errors.New("frozen telecom compiler identity differs; start a new review run")
					}
					if len(attempt.RulePackSnapshot) > 0 {
						frozenSnapshot = append([]byte(nil), attempt.RulePackSnapshot...)
						contentHash, snapshotDigest, err = telecomSnapshotIdentity(frozenSnapshot)
						if err != nil || contentHash != attempt.RulePackHash || snapshotDigest != attempt.RulePackSnapshotDigest {
							return errors.New("frozen telecom RulePack identity is invalid")
						}
					} else if attempt.RulePackHash != "" || attempt.RulePackSnapshotDigest != "" {
						return errors.New("uncompiled telecom RulePack carries unexpected hashes")
					}
					request.Facts = append([]rulepack.Fact(nil), request.Facts...)
				} else {
					frozenSnapshot, err = telecom.Snapshot(request)
					if err != nil {
						return err
					}
					if len(frozenSnapshot) > 0 {
						contentHash, snapshotDigest, err = telecomSnapshotIdentity(frozenSnapshot)
						if err != nil {
							return err
						}
					} else {
						contentHash, snapshotDigest = "", ""
					}
					if err := s.freezeTelecomRulePack(stageCtx, runID, attemptID, telecom.CompilerRef, frozenSnapshot, contentHash, snapshotDigest); err != nil {
						return err
					}
				}
				if len(frozenSnapshot) > 0 && frozenGovernedPack == nil {
					pack, parseErr := rulepack.Parse(frozenSnapshot)
					if parseErr != nil || pack.Manifest().Lifecycle.State != rulepack.StatePublished {
						return errors.New("telecom compiler did not produce a published RulePack")
					}
				}
				_, principal, resource, authErr = s.authorizeTelecomStage(stageCtx, runID, attemptID)
				if authErr != nil {
					return authErr
				}
				request.Principal, request.Resource = principal, resource
				if frozenGovernedPack != nil {
					request, err = s.freezeAttemptRuleRequest(stageCtx, runID, attemptID, caseItem, request)
					if err != nil {
						return err
					}
				}
				if frozenGovernedPack != nil {
					if isDeclaredReviewCase(caseItem) {
						report, err = telecom.ExecuteDeclared(stageCtx, request, frozenGovernedPack)
					} else if legacyFrozenAuthority {
						report, err = telecom.ExecuteLegacyFrozen(stageCtx, request, frozenGovernedPack)
					} else {
						report, err = telecom.ExecuteFrozen(stageCtx, request, frozenGovernedPack)
					}
				} else {
					report, err = telecom.Execute(stageCtx, request)
				}
				if err != nil {
					return err
				}
				if len(frozenSnapshot) > 0 && report.PackHash != contentHash {
					return errors.New("telecom report does not match the frozen RulePack")
				}
				return nil
			}},
			execution.Stage{Name: "evidence_guard", Run: func(stageCtx context.Context) error {
				_, principal, resource, err := s.authorizeTelecomStage(stageCtx, runID, attemptID)
				if err != nil {
					return err
				}
				request.Principal, request.Resource = principal, resource
				output, err = guardTelecomReport(caseItem, runID, attemptID, docs, request, report, frozenSnapshot)
				return err
			}},
			execution.Stage{Name: "persistence", Run: func(stageCtx context.Context) error {
				if err := s.persistTelecomOutput(stageCtx, runID, attemptID, caseItem, output, docs, false); err != nil {
					return err
				}
				if hasVerifiedFinding(output.findings) {
					return s.recordFirstVerifiedFinding(stageCtx, recorder, attemptID)
				}
				return nil
			}},
		)
	} else {
		stages = append(stages, execution.Stage{Name: "persistence", Run: func(stageCtx context.Context) error {
			if err := s.persistTelecomOutput(stageCtx, runID, attemptID, caseItem, telecomReviewOutput{}, docs, true); err != nil {
				return err
			}
			st, err := s.snapshotForAttemptMetadataContext(stageCtx, attemptID)
			if err != nil {
				return err
			}
			findings := st.findingsForAttempt(runID, attemptID)
			if isCloudServicesCase(caseItem) {
				for _, finding := range findings {
					if finding.Origin == "rule" && hasVerifiedFinding([]Finding{finding}) {
						return s.recordFirstVerifiedFinding(stageCtx, recorder, attemptID)
					}
				}
			} else if hasVerifiedFinding(findings) {
				return s.recordFirstVerifiedFinding(stageCtx, recorder, attemptID)
			}
			return nil
		}})
	}

	if err := execution.Run(ctx, recorder, stages...); err != nil {
		if parent.Err() != nil {
			return
		}
		code := "execution_failed"
		if recorder.err() != nil {
			code = "execution_persistence_failed"
		}
		_ = s.finishAttemptAfterExecution(parent, ctx, runID, attemptID, "failed", "", code)
		return
	}
	if parent.Err() != nil {
		return
	}
	if recorder.err() != nil {
		_ = s.finishAttemptAfterExecution(parent, ctx, runID, attemptID, "failed", "", "execution_persistence_failed")
		return
	}

	latest, err := s.snapshotForAttemptMetadataContext(ctx, attemptID)
	if err != nil {
		_ = s.finishAttemptAfterExecution(parent, ctx, runID, attemptID, "failed", "", "execution_persistence_failed")
		return
	}
	if modelStage, done := telecomStageTerminal(latest.executionEvents(attemptID), "model_review"); done {
		if modelStage == "failed" {
			modelErr = errors.New("model_review_incomplete")
		}
	} else if citationStage, done := telecomStageTerminal(latest.executionEvents(attemptID), "citation_verification"); done {
		if citationStage == "failed" {
			modelErr = engine.ErrRejected
		}
	} else {
		modelErr = runApplicableTelecomModelReview(caseItem, func() error {
			return s.runTelecomModelReview(ctx, runID, attemptID, models, docs, caseItem, recorder)
		})
	}
	if parent.Err() != nil {
		return
	}
	if recorder.err() != nil {
		_ = s.finishAttemptAfterExecution(parent, ctx, runID, attemptID, "failed", "", "execution_persistence_failed")
		return
	}
	latest, err = s.snapshotForAttemptMetadataContext(ctx, attemptID)
	if err != nil {
		_ = s.finishAttemptAfterExecution(parent, ctx, runID, attemptID, "failed", "", "execution_persistence_failed")
		return
	}
	if attempt, ok := latest.attemptByID(attemptID); ok {
		_, stageRequired, configErr := frozenTelecomPlannerConfiguration(attempt)
		if configErr != nil {
			_ = s.finishAttemptAfterExecution(parent, ctx, runID, attemptID, "failed", "", "planner_configuration_integrity_failed")
			return
		}
		if stageRequired {
			claim, durable := s.claimForAttempt(attemptID)
			if executionScopeRequiresClaim(ctx) && (!durable || !claimMatchesExecutionScope(ctx, claim)) {
				return
			}
			if !durable || claim.JobID == "" || claim.RunID != runID {
				agentReviewIncomplete = true
			}
			if durable && claim.JobID != "" && claim.RunID == runID {
				agentEvents := latest.executionEvents(attemptID)
				if stageStatus, done := telecomStageTerminal(agentEvents, "agent_review"); done {
					resultStatus, resultCode := telecomAgentReviewResult(agentEvents)
					if resultStatus == "failed" || (stageStatus == "failed" && resultStatus != "partial") {
						if resultCode == "" {
							resultCode = "agent_review_failed"
						}
						_ = s.finishAttemptAfterExecution(parent, ctx, runID, attemptID, "failed", "", resultCode)
						return
					}
					agentReviewFailed = resultStatus == "partial" && (resultCode == "agent_review_failed" ||
						resultCode == "agent_step_failed" || resultCode == "agent_step_ambiguous")
					if agentReviewFailed {
						agentReviewFailureCode = resultCode
					}
					agentReviewIncomplete = stageStatus != "completed" || telecomAgentReviewWasPartial(agentEvents)
				} else {
					reviewRunErr := execution.Run(ctx, recorder, execution.Stage{Name: "agent_review", Run: func(stageCtx context.Context) error {
						incomplete, err := s.runTelecomAgentReview(stageCtx, runID, attemptID, docs, models, recorder)
						if err != nil {
							return err
						}
						agentReviewIncomplete = incomplete
						status, errorCode := "completed", ""
						if incomplete {
							status, errorCode = "partial", "agent_review_incomplete"
						}
						return recordTelecomAgentReviewResult(stageCtx, recorder, status, errorCode)
					}})
					if parent.Err() != nil {
						return
					}
					if recorder.err() != nil {
						_ = s.finishAttemptAfterExecution(parent, ctx, runID, attemptID, "failed", "", "execution_persistence_failed")
						return
					}
					if reviewRunErr != nil {
						if errors.Is(reviewRunErr, errAttemptTerminal) || errors.Is(reviewRunErr, errLeaseLost) || ctx.Err() != nil ||
							errors.Is(reviewRunErr, context.Canceled) || errors.Is(reviewRunErr, context.DeadlineExceeded) {
							return
						}
						status, errorCode := "partial", "agent_review_failed"
						switch {
						case isFatalAgentReviewBoundaryError(reviewRunErr):
							status, errorCode = agentReviewFatalResult(reviewRunErr)
						case errors.Is(reviewRunErr, steps.ErrAmbiguous):
							status, errorCode = "partial", "agent_step_ambiguous"
						case errors.Is(reviewRunErr, steps.ErrPriorFailure):
							status, errorCode = "partial", "agent_step_failed"
						}
						if eventErr := recordTelecomAgentReviewResult(ctx, recorder, status, errorCode); eventErr != nil {
							failureCode := "execution_persistence_failed"
							if errors.Is(eventErr, errAttemptAuthorizationRevoked) {
								failureCode = "authorization_revoked"
							}
							if !errors.Is(eventErr, errAttemptTerminal) {
								_ = s.finishAttemptAfterExecution(parent, ctx, runID, attemptID, "failed", "", failureCode)
							}
							return
						}
						if status == "failed" {
							_ = s.finishAttemptAfterExecution(parent, ctx, runID, attemptID, "failed", "", errorCode)
							return
						}
						agentReviewIncomplete = true
						agentReviewFailed = true
						agentReviewFailureCode = errorCode
					}
				}
			}
		}
	}
	if parent.Err() != nil {
		return
	}
	if recorder.err() != nil {
		_ = s.finishAttemptAfterExecution(parent, ctx, runID, attemptID, "failed", "", "execution_persistence_failed")
		return
	}

	terminalState, partialReason, errorCode := "completed", "", ""
	if modelErr != nil {
		terminalState = "partial"
		switch {
		case errors.Is(modelErr, model.ErrRequest):
			errorCode = "model_request_failed"
		case errors.Is(modelErr, model.ErrUnusable):
			errorCode = "model_output_unusable"
		case errors.Is(modelErr, engine.ErrRejected):
			errorCode = "model_evidence_rejected"
		case errors.Is(modelErr, errModelNotConfigured):
			errorCode = "model_not_configured"
		case errors.Is(modelErr, context.DeadlineExceeded):
			errorCode = "model_timeout"
		case errors.Is(modelErr, context.Canceled):
			errorCode = "model_cancelled"
		default:
			errorCode = "model_incomplete"
		}
		partialReason = publicModelError(modelErr)
	} else if toolEvidenceNote != "" {
		terminalState = "partial"
		partialReason = toolEvidenceNote
		errorCode = "tool_evidence_incomplete"
	} else if agentReviewFailed {
		terminalState = "partial"
		partialReason = "五域补充审查执行失败；专线必检规则结果保持独立。"
		errorCode = agentReviewFailureCode
	} else if readyCount(docs) < len(docs) {
		terminalState = "partial"
		partialReason = "有材料解析失败，结果不能当成完整审查。"
		if agentReviewIncomplete {
			partialReason += "五域补充审查也存在未解决或未执行的能力缺口。"
		}
		errorCode = "document_parse_incomplete"
	} else if agentReviewIncomplete {
		terminalState = "partial"
		partialReason = "五域补充审查存在未解决或未执行的能力缺口；专线必检规则结果保持独立。"
		errorCode = "agent_review_incomplete"
	}
	_ = s.finishAttemptAfterExecution(parent, ctx, runID, attemptID, terminalState, partialReason, errorCode)
}

func (s *Store) trustedTelecomReviewIdentity(st state, runID, attemptID string, caseItem Case) (access.Principal, access.Resource, error) {
	user, err := s.authorizeAttemptExecution(st, runID, attemptID)
	if err != nil {
		return access.Principal{}, access.Resource{}, err
	}
	principal := bindLocalDemoCaseGrant(caseItem, user, accounts.Principal(user))
	resource := access.Resource{TenantID: caseItem.TenantID, CaseID: caseItem.ID, OrgID: caseItem.OwnerOrgID, OwnerID: caseItem.OwnerID}
	if !access.Check(access.Review, principal, resource, time.Now().UTC()).Allowed {
		return access.Principal{}, access.Resource{}, rulepack.ErrUnauthorized
	}
	return principal, resource, nil
}

func telecomSources(docs []Interpreted) ([]rulepack.Source, error) {
	sources := make([]rulepack.Source, 0, len(docs))
	for _, doc := range docs {
		if !doc.Ready {
			continue
		}
		parsed := doc.ParsedDocument
		if parsed == nil || parsed.Status != "ready" {
			return nil, errors.New("ready telecom input lacks a frozen parsed identity")
		}
		if err := verifyParsed(*parsed, doc.Document); err != nil {
			return nil, fmt.Errorf("telecom parsed artifact integrity check: %w", err)
		}
		if doc.Text != parsed.Text || !reflect.DeepEqual(doc.IR, parsed.IR) || doc.FromOCR != parsed.FromOCR ||
			doc.ParseError != parsed.ParseError || doc.IR.CoordinateSpace != docir.CoordinateSpace {
			return nil, errors.New("telecom source differs from its frozen normalized parse")
		}
		sources = append(sources, rulepack.Source{
			ID: doc.Document.ID, Version: parsed.ID, TenantID: doc.Document.TenantID,
			CaseID: doc.Document.CaseID, Role: doc.Document.Role, Digest: parsed.NormalizedDigest, Text: parsed.Text,
		})
	}
	return sources, nil
}

func telecomSnapshotIdentity(raw []byte) (string, string, error) {
	if len(raw) == 0 {
		return "", "", errors.New("empty RulePack snapshot has no content identity")
	}
	pack, err := rulepack.Parse(raw)
	if err != nil {
		return "", "", err
	}
	digest := sha256.Sum256(raw)
	return pack.Hash(), hex.EncodeToString(digest[:]), nil
}

func (s *Store) freezeTelecomRulePack(ctx context.Context, runID, attemptID, compilerRef string, raw []byte, contentHash, snapshotDigest string) error {
	if compilerRef != telecom.CompilerRef {
		return errors.New("unknown telecom compiler identity")
	}
	if len(raw) == 0 {
		if contentHash != "" || snapshotDigest != "" {
			return errors.New("uncompiled RulePack has content hashes")
		}
	} else {
		actualHash, actualDigest, err := telecomSnapshotIdentity(raw)
		if err != nil || actualHash != contentHash || actualDigest != snapshotDigest {
			return errors.New("telecom RulePack content identity does not match its bytes")
		}
	}
	return s.updateAuthorizedExecution(ctx, runID, attemptID, func(st *state) error {
		attempt, ok := st.attemptByID(attemptID)
		if !ok || !attemptActive(attempt.State) {
			return errAttemptTerminal
		}
		run, ok := st.runByID(attempt.RunID)
		if !ok {
			return errors.New("telecom RulePack run is unavailable")
		}
		caseItem, ok := st.caseByID(run.CaseID)
		if !ok || !isTelecomDedicatedLineCase(caseItem) {
			return errors.New("telecom RulePack case scope changed")
		}
		if _, _, err := s.trustedTelecomReviewIdentity(*st, run.ID, attemptID, caseItem); err != nil {
			return err
		}
		if attempt.RulePackCompilerRef != "" || len(attempt.RulePackSnapshot) > 0 || attempt.RulePackHash != "" || attempt.RulePackSnapshotDigest != "" {
			if attempt.RulePackCompilerRef == compilerRef && bytes.Equal(attempt.RulePackSnapshot, raw) && attempt.RulePackHash == contentHash && attempt.RulePackSnapshotDigest == snapshotDigest {
				return nil
			}
			return errors.New("telecom RulePack snapshot is immutable once frozen")
		}
		for i := range st.Attempts {
			if st.Attempts[i].ID == attemptID {
				st.Attempts[i].RulePackSnapshot = append(st.Attempts[i].RulePackSnapshot[:0], raw...)
				st.Attempts[i].RulePackHash = contentHash
				st.Attempts[i].RulePackSnapshotDigest = snapshotDigest
				st.Attempts[i].RulePackCompilerRef = compilerRef
				return nil
			}
		}
		return errAttemptMissing
	})
}
