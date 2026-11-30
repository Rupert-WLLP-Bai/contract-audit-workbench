// File metadata (manifest mirror):
// Purpose: Runs the frozen evidence call flow: workspace loading, call reservation, result closing, and status determination.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package toolgateway

import (
	"context"
	toolwire "contractaudit/internal/toolcontract/wire"
	"errors"
	"log"
	"net/http"
	"strings"

	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
	"contractaudit/internal/toolcontract"
)

// logStoreFailure keeps the raw storage error in the server log and never in the
// client response, so an operator can see the SQLSTATE behind a 500 without the
// caller learning anything about the store.
func logStoreFailure(operation string, err error) {
	if err == nil {
		return
	}
	message := strings.ReplaceAll(err.Error(), "\n", " ")
	if len(message) > 400 {
		message = message[:400]
	}
	log.Printf("tool gateway %s failed: %s", operation, message)
}

func (h *handler) callFrozenEvidence(parent context.Context, user accounts.User, args toolArguments) ([]byte, *rpcFailure) {
	parent = nonNilContext(parent)
	ctx, cancel := context.WithDeadline(parent, args.deadline)
	defer cancel()
	workspace, failure := h.loadFrozenWorkspace(ctx, user, args)
	if failure != nil {
		return nil, failure
	}
	callID, failure := h.reserveFrozenEvidenceCall(parent, ctx, user, args)
	if failure != nil {
		return nil, failure
	}
	return h.completeFrozenEvidenceCall(parent, ctx, user, args, workspace, callID)
}

func nonNilContext(parent context.Context) context.Context {
	if parent == nil {
		return context.Background()
	}
	return parent
}

func (h *handler) loadFrozenWorkspace(ctx context.Context, user accounts.User, args toolArguments) (toolcontract.FrozenWorkspace, *rpcFailure) {
	if err := ctx.Err(); err != nil {
		return toolcontract.FrozenWorkspace{}, storeFailure(ctx, err)
	}
	workspace, err := h.store.ReadToolEvidence(user, args.caseID, args.runID, args.attemptID)
	if err != nil {
		logStoreFailure("workspace_attempt", err)
		return toolcontract.FrozenWorkspace{}, storeFailure(ctx, err)
	}
	if failure := validateWorkspaceBinding(user, args, workspace); failure != nil {
		return toolcontract.FrozenWorkspace{}, failure
	}
	if !toolcontract.SupportsDedicatedLineService(workspace.Case.BusinessLine, workspace.Case.Scenario, workspace.Case.ContractType) {
		return toolcontract.FrozenWorkspace{}, &rpcFailure{status: http.StatusUnprocessableEntity, code: codeInvalidParams, message: "This capability is only available for enterprise dedicated-line service cases.", data: map[string]string{"code": "unsupported_case_scope"}}
	}
	if err := ctx.Err(); err != nil {
		return toolcontract.FrozenWorkspace{}, storeFailure(ctx, err)
	}
	return workspace, nil
}

func (h *handler) reserveFrozenEvidenceCall(parent, ctx context.Context, user accounts.User, args toolArguments) (string, *rpcFailure) {
	callID, err := h.store.ReserveToolCall(ctx, user, toolcontract.CallRequest{
		CaseID: args.caseID, RunID: args.runID, AttemptID: args.attemptID,
		CapabilityID: args.capability.CapabilityID, ToolVersion: toolwire.EvidenceToolVersion, Deadline: args.deadline,
	})
	if err != nil {
		logStoreFailure("reserve_tool_call", err)
		if callID != "" {
			if finishErr := h.finishCall(user, callID, completionStatus(parent, ctx), 0); finishErr != nil {
				return "", toolAccountingFailure()
			}
		}
		return "", storeFailure(ctx, err)
	}
	if callID == "" {
		return "", invalidReservationFailure()
	}
	return callID, nil
}

func toolAccountingFailure() *rpcFailure {
	return &rpcFailure{status: http.StatusServiceUnavailable, code: codeInternalError, message: "Tool-call accounting could not be completed."}
}

func invalidReservationFailure() *rpcFailure {
	return &rpcFailure{status: http.StatusInternalServerError, code: codeInternalError, message: "Gateway storage returned an invalid reservation."}
}

func (h *handler) completeFrozenEvidenceCall(parent, ctx context.Context, user accounts.User, args toolArguments, workspace toolcontract.FrozenWorkspace, callID string) ([]byte, *rpcFailure) {
	status := "failed"
	var outputBytes int64
	finish := func() *rpcFailure {
		if failure := h.finishCall(user, callID, status, outputBytes); failure != nil {
			return toolAccountingFailure()
		}
		return nil
	}
	fail := func(failure *rpcFailure) ([]byte, *rpcFailure) {
		status = completionStatus(parent, ctx)
		if finishFailure := finish(); finishFailure != nil {
			return nil, finishFailure
		}
		return nil, failure
	}

	payload, failure := h.readStableEvidencePayload(ctx, user, args, workspace)
	if failure != nil {
		return fail(failure)
	}
	encoded, failure := encodeEvidenceResult(payload)
	if failure != nil {
		return fail(failure)
	}
	if err := ctx.Err(); err != nil {
		return fail(storeFailure(ctx, err))
	}
	outputBytes = int64(len(encoded))
	status = "completed"
	if failure := finish(); failure != nil {
		return nil, failure
	}
	return encoded, nil
}

func (h *handler) readStableEvidencePayload(ctx context.Context, user accounts.User, args toolArguments, workspace toolcontract.FrozenWorkspace) (toolwire.Evidence, *rpcFailure) {
	payload, err := buildEvidencePayload(ctx, user, args, workspace)
	if err != nil {
		return toolwire.Evidence{}, evidenceFailure(ctx, err)
	}
	if err := ctx.Err(); err != nil {
		return toolwire.Evidence{}, storeFailure(ctx, err)
	}
	current, err := h.store.ReadToolEvidence(user, args.caseID, args.runID, args.attemptID)
	if err != nil {
		logStoreFailure("workspace_recheck", err)
		return toolwire.Evidence{}, storeFailure(ctx, err)
	}
	if failure := validateWorkspaceBinding(user, args, current); failure != nil {
		return toolwire.Evidence{}, failure
	}
	if workspaceSignature(workspace) != workspaceSignature(current) {
		return toolwire.Evidence{}, &rpcFailure{status: http.StatusConflict, code: codeInternalError, message: "Frozen attempt evidence changed during the read.", data: map[string]string{"code": "frozen_attempt_changed"}}
	}
	if err := ctx.Err(); err != nil {
		return toolwire.Evidence{}, storeFailure(ctx, err)
	}
	return payload, nil
}

func completionStatus(parent, callCtx context.Context) string {
	if parent != nil && errors.Is(parent.Err(), context.Canceled) {
		return "cancelled"
	}
	if callCtx != nil && errors.Is(callCtx.Err(), context.Canceled) {
		return "cancelled"
	}
	return "failed"
}

func validateWorkspaceBinding(user accounts.User, args toolArguments, workspace toolcontract.FrozenWorkspace) *rpcFailure {
	tenantID := accounts.Tenant(user)
	if !workspaceCaseMatches(tenantID, args, workspace) || !workspaceAttemptMatches(args, workspace) {
		return &rpcFailure{status: http.StatusNotFound, code: codeInternalError, message: "No matching frozen attempt is available."}
	}
	return nil
}

func workspaceCaseMatches(tenantID string, args toolArguments, workspace toolcontract.FrozenWorkspace) bool {
	return workspace.Case.ID == args.caseID && workspace.Case.TenantID == tenantID && workspace.SnapshotRunID == args.runID
}

func workspaceAttemptMatches(args toolArguments, workspace toolcontract.FrozenWorkspace) bool {
	if workspace.Attempt == nil {
		return false
	}
	attempt := workspace.Attempt
	return attempt.ID == args.attemptID && attempt.RunID == args.runID && attempt.HistoryKind == "frozen" && attempt.InputHash != nil && *attempt.InputHash != ""
}

func evidenceFailure(ctx context.Context, err error) *rpcFailure {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return storeFailure(ctx, err)
	}
	var public *fault.Error
	if errors.As(err, &public) {
		return storeFailure(ctx, err)
	}
	if errors.Is(err, errFrozenIdentity) {
		return &rpcFailure{status: http.StatusConflict, code: codeInternalError, message: "Frozen evidence identity is incomplete or inconsistent.", data: map[string]string{"code": "frozen_evidence_integrity"}}
	}
	if errors.Is(err, errEvidenceLimit) {
		return &rpcFailure{status: http.StatusRequestEntityTooLarge, code: codeInternalError, message: "Frozen evidence exceeds the configured processing limit.", data: map[string]string{"code": "evidence_too_large"}}
	}
	return &rpcFailure{status: http.StatusInternalServerError, code: codeInternalError, message: "Frozen evidence could not be read."}
}
