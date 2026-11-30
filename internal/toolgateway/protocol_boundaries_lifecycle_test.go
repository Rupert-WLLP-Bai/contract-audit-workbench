// File metadata (manifest mirror):
// Purpose: Tests protocol-boundary lifecycle: frozen identity changes, accounting failures, expired contexts, and reservation settlement on recheck failure.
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
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
	"contractaudit/internal/toolcontract"
)

func TestProtocolBoundaryWithholdsEvidenceWhenFrozenIdentityChangesDuringRead(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*toolcontract.FrozenWorkspace)
		status int
		code   string
	}{
		{"input hash changed", func(w *toolcontract.FrozenWorkspace) { changed := "changed-input"; w.Attempt.InputHash = &changed }, 409, "frozen_attempt_changed"},
		{"source digest changed", func(w *toolcontract.FrozenWorkspace) { w.Documents[0].Document.Digest = "changed-original" }, 409, "frozen_attempt_changed"},
		{"original parsed digest changed", func(w *toolcontract.FrozenWorkspace) {
			w.Documents[0].ParsedDocument.OriginalDigest = "changed-original"
		}, 409, "frozen_attempt_changed"},
		{"parser compiler release drift", func(w *toolcontract.FrozenWorkspace) { w.Documents[0].ParsedDocument.ParserVersion = "2" }, 409, "frozen_attempt_changed"},
		{"parser configuration drift", func(w *toolcontract.FrozenWorkspace) { w.Documents[0].ParsedDocument.ConfigHash = "changed-config" }, 409, "frozen_attempt_changed"},
		{"normalization release drift", func(w *toolcontract.FrozenWorkspace) { w.Documents[0].ParsedDocument.NormalizationVersion = "norm-v2" }, 409, "frozen_attempt_changed"},
		{"normalized source digest drift", func(w *toolcontract.FrozenWorkspace) {
			w.Documents[0].ParsedDocument.NormalizedDigest = "changed-normalized"
		}, 409, "frozen_attempt_changed"},
		{"parsed artifact digest drift", func(w *toolcontract.FrozenWorkspace) {
			w.Documents[0].ParsedDocument.ArtifactDigest = "changed-artifact"
		}, 409, "frozen_attempt_changed"},
		{"tenant authorization changed", func(w *toolcontract.FrozenWorkspace) { w.Case.TenantID = "private-other-tenant" }, 404, ""},
		{"attempt binding changed", func(w *toolcontract.FrozenWorkspace) { w.Attempt.ID = "other-attempt" }, 404, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := &protocolBoundaryBackend{gatewayFakeStore: testBackend(t)}
			changed := testBackend(t).workspace
			test.mutate(&changed)
			backend.workspaceRead = func(call int) (toolcontract.FrozenWorkspace, error) {
				if call == 1 {
					return backend.workspace, nil
				}
				return changed, nil
			}
			response := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(response, protocolRequest(t, "tools/call", nil))
			protocolFailure(t, response, test.status, codeInternalError, test.code)
			if backend.workspaceCalls != 2 || backend.finishCalls != 1 || backend.finishStatus != "failed" || backend.finishOutputSize != 0 {
				t.Fatal("evidence changed during the read was delivered or charged as completed")
			}
		})
	}
}

func TestProtocolBoundaryWithholdsEvidenceOnAccountingFailure(t *testing.T) {
	empty := ""
	for _, test := range []struct {
		name       string
		configure  func(*protocolBoundaryBackend)
		status     int
		publicCode string
		finish     int
	}{
		{"quota denied before reservation", func(b *protocolBoundaryBackend) {
			b.reserveID, b.reserveErr = &empty, fault.New(429, "tool_quota_exceeded", "Tool budget is exhausted.")
		}, 429, "tool_quota_exceeded", 0},
		{"reservation failed after allocation", func(b *protocolBoundaryBackend) { b.reserveErr = errors.New("private-reserve-storage") }, 500, "", 1},
		{"empty reservation identity", func(b *protocolBoundaryBackend) { b.reserveID = &empty }, 500, "", 0},
		{"failed allocation cannot settle", func(b *protocolBoundaryBackend) {
			b.reserveErr = errors.New("private-reserve-storage")
			b.finishErr = errors.New("private-finish-storage")
		}, 503, "", 1},
		{"completed evidence cannot settle", func(b *protocolBoundaryBackend) { b.finishErr = errors.New("private-finish-storage") }, 503, "", 1},
		{"integrity refusal cannot settle", func(b *protocolBoundaryBackend) {
			b.workspace.Documents[0].ParsedDocument.OriginalDigest = "changed-original"
			b.finishErr = errors.New("private-finish-storage")
		}, 503, "", 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := &protocolBoundaryBackend{gatewayFakeStore: testBackend(t)}
			test.configure(backend)
			response := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(response, protocolRequest(t, "tools/call", nil))
			protocolFailure(t, response, test.status, codeInternalError, test.publicCode)
			if backend.finishCalls != test.finish || strings.Contains(response.Body.String(), "最低保障带宽") {
				t.Fatal("accounting failure returned evidence or did not follow the reservation lifecycle")
			}
		})
	}
}

func TestProtocolBoundaryHonorsExpiredContextsBeforeAndAfterReservation(t *testing.T) {
	t.Run("expired HTTP context", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()
		backend := testBackend(t)
		response := httptest.NewRecorder()
		NewHandler(backend, Options{}).ServeHTTP(response, protocolRequest(t, "tools/call", nil).WithContext(ctx))
		protocolFailure(t, response, 504, codeInternalError, "")
		if backend.userCalls != 0 || backend.reserveCalls != 0 {
			t.Fatal("expired HTTP request performed authentication or consumed budget")
		}
	})
	t.Run("tool deadline during reservation", func(t *testing.T) {
		backend := &protocolBoundaryBackend{gatewayFakeStore: testBackend(t)}
		backend.onReserve = func(ctx context.Context) { <-ctx.Done() }
		request := protocolRequest(t, "tools/call", func(b map[string]any) {
			b["params"].(map[string]any)["arguments"].(map[string]any)["deadline"] = time.Now().Add(time.Second).Format(time.RFC3339Nano)
		})
		response := httptest.NewRecorder()
		NewHandler(backend, Options{}).ServeHTTP(response, request)
		protocolFailure(t, response, 504, codeInternalError, "")
		if backend.finishCalls != 1 || backend.finishStatus != "failed" || backend.finishOutputSize != 0 {
			t.Fatal("deadline expiry after admission did not terminally settle without output")
		}
	})
}

// A single in-flight slot makes a leaked reservation visible to the next HTTP
// caller. Finishing a failed read releases that slot.
type protocolRecheckBudgetBackend struct {
	*gatewayFakeStore
	pending    bool
	recheckErr error
}

func (b *protocolRecheckBudgetBackend) ReserveToolCall(ctx context.Context, user accounts.User, in toolcontract.CallRequest) (string, error) {
	if b.pending {
		return "", fault.New(429, "tool_quota_exceeded", "An unfinished tool call occupies the remaining budget.")
	}
	b.pending = true
	return b.gatewayFakeStore.ReserveToolCall(ctx, user, in)
}

func (b *protocolRecheckBudgetBackend) FinishToolCall(ctx context.Context, user accounts.User, callID, status string, outputBytes int64) error {
	b.pending = false
	return b.gatewayFakeStore.FinishToolCall(ctx, user, callID, status, outputBytes)
}

func TestProtocolBoundaryRecheckFailureSettlesReservationBeforeNextAuthorizedRead(t *testing.T) {
	for _, test := range []struct {
		name       string
		err        error
		status     int
		publicCode string
	}{
		{"authorization revoked", fault.Forbidden("Frozen attempt access was revoked."), 403, "forbidden"},
		{"storage unavailable", errors.New("private-recheck-storage-failure"), 500, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := &protocolRecheckBudgetBackend{gatewayFakeStore: testBackend(t), recheckErr: test.err}
			handler := NewHandler(backend, Options{})
			refused := httptest.NewRecorder()
			handler.ServeHTTP(refused, protocolRequest(t, "tools/call", nil))
			protocolFailure(t, refused, test.status, codeInternalError, test.publicCode)
			if strings.Contains(refused.Body.String(), "最低保障带宽") {
				t.Fatal("failed authorization recheck disclosed the built evidence")
			}
			backend.recheckErr = nil
			retried := httptest.NewRecorder()
			handler.ServeHTTP(retried, protocolRequest(t, "tools/call", nil))
			evidence := protocolEvidence(t, retried)
			if evidence.Status != "found" || len(evidence.Facts) != 1 || evidence.Facts[0].Value != "100" {
				t.Fatal("a failed recheck left a reservation that blocked the next authorized read")
			}
			if backend.finishCalls != 2 || backend.finishStatus != "completed" {
				t.Fatal("the rejected and successful reads did not each reach a terminal accounting state")
			}
		})
	}
}
