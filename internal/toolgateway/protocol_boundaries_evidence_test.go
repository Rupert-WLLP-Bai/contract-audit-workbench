// File metadata (manifest mirror):
// Purpose: Tests protocol-boundary evidence: frozen attempt bindings, source and artifact identity matches, unicode quote offsets, selected artifacts, and processing and response limits.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package toolgateway

import (
	"contractaudit/internal/toolcontract"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProtocolBoundaryRejectsWrongFrozenAttemptBindingsBeforeReservation(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*toolcontract.FrozenWorkspace)
		status int
	}{
		{"foreign case", func(w *toolcontract.FrozenWorkspace) { w.Case.ID = "other-case" }, 404},
		{"foreign tenant", func(w *toolcontract.FrozenWorkspace) { w.Case.TenantID = "private-other-tenant" }, 404},
		{"foreign run", func(w *toolcontract.FrozenWorkspace) { w.SnapshotRunID = "other-run" }, 404},

		{"missing attempt", func(w *toolcontract.FrozenWorkspace) { w.Attempt = nil }, 404},
		{"foreign attempt", func(w *toolcontract.FrozenWorkspace) { w.Attempt.ID = "other-attempt" }, 404},
		{"attempt belongs to another run", func(w *toolcontract.FrozenWorkspace) { w.Attempt.RunID = "other-run" }, 404},
		{"unfrozen history", func(w *toolcontract.FrozenWorkspace) { w.Attempt.HistoryKind = "legacy" }, 404},
		{"missing input hash", func(w *toolcontract.FrozenWorkspace) { w.Attempt.InputHash = nil }, 404},
		{"empty input hash", func(w *toolcontract.FrozenWorkspace) { empty := ""; w.Attempt.InputHash = &empty }, 404},
		{"wrong business line", func(w *toolcontract.FrozenWorkspace) { w.Case.BusinessLine = "SMB" }, 422},
		{"wrong scenario", func(w *toolcontract.FrozenWorkspace) { w.Case.Scenario = "cloud_services" }, 422},
		{"wrong contract type", func(w *toolcontract.FrozenWorkspace) { w.Case.ContractType = "purchase" }, 422},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := testBackend(t)
			test.mutate(&backend.workspace)
			response := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(response, protocolRequest(t, "tools/call", nil))
			code, publicCode := codeInternalError, ""
			if test.status == 422 {
				code, publicCode = codeInvalidParams, "unsupported_case_scope"
			}
			protocolFailure(t, response, test.status, code, publicCode)
			if backend.reserveCalls != 0 || backend.finishCalls != 0 {
				t.Fatal("mismatched frozen attempt consumed a tool budget")
			}
		})
	}
}

func TestProtocolBoundaryRejectsSourceAndParsedArtifactIdentityMismatch(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*gatewayFakeStore)
	}{
		{"empty pinned parse id", func(b *gatewayFakeStore) { b.workspace.Attempt.ParsedDocumentIDs = []string{""} }},
		{"duplicate pinned parse", func(b *gatewayFakeStore) {
			b.workspace.Attempt.ParsedDocumentIDs = []string{"parsed-1", "parsed-1"}
		}},
		{"missing pinned parse", func(b *gatewayFakeStore) { b.workspace.Attempt.ParsedDocumentIDs = []string{"missing-parse"} }},
		{"duplicate selected document", func(b *gatewayFakeStore) {
			b.workspace.Documents = append(b.workspace.Documents, b.workspace.Documents[0])
		}},
		{"missing parsed artifact", func(b *gatewayFakeStore) { b.workspace.Documents[0].ParsedDocument = nil }},
		{"source case mismatch", func(b *gatewayFakeStore) { b.workspace.Documents[0].Document.CaseID = "other-case" }},
		{"source tenant mismatch", func(b *gatewayFakeStore) { b.workspace.Documents[0].Document.TenantID = "private-other-tenant" }},
		{"source digest missing", func(b *gatewayFakeStore) { b.workspace.Documents[0].Document.Digest = "" }},
		{"parsed source id mismatch", func(b *gatewayFakeStore) { b.workspace.Documents[0].ParsedDocument.DocumentID = "other-document" }},
		{"original digest mismatch", func(b *gatewayFakeStore) { b.workspace.Documents[0].ParsedDocument.OriginalDigest = "changed-original" }},
		{"artifact digest missing", func(b *gatewayFakeStore) { b.workspace.Documents[0].ParsedDocument.ArtifactDigest = "" }},
		{"parser id missing", func(b *gatewayFakeStore) { b.workspace.Documents[0].ParsedDocument.ParserID = "" }},
		{"parser release missing", func(b *gatewayFakeStore) { b.workspace.Documents[0].ParsedDocument.ParserVersion = "" }},
		{"parser configuration missing", func(b *gatewayFakeStore) { b.workspace.Documents[0].ParsedDocument.ConfigHash = "" }},
		{"normalization release missing", func(b *gatewayFakeStore) { b.workspace.Documents[0].ParsedDocument.NormalizationVersion = "" }},
		{"normalized digest missing", func(b *gatewayFakeStore) { b.workspace.Documents[0].ParsedDocument.NormalizedDigest = "" }},
		{"normalized digest mismatch", func(b *gatewayFakeStore) {
			b.workspace.Documents[0].ParsedDocument.NormalizedDigest = strings.Repeat("0", 64)
		}},
		{"workspace text drift", func(b *gatewayFakeStore) {
			b.workspace.Documents[0].Text = "电路 LINE-001：最低保障带宽 999 Mbit/s。"
		}},
		{"empty parsed text", func(b *gatewayFakeStore) { protocolSourceText(b, "") }},
		{"invalid UTF8 parsed text", func(b *gatewayFakeStore) { protocolSourceText(b, string([]byte{0xff})+b.workspace.Documents[0].Text) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := testBackend(t)
			test.mutate(backend)
			response := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(response, protocolRequest(t, "tools/call", nil))
			protocolFailure(t, response, 409, codeInternalError, "frozen_evidence_integrity")
			if backend.finishCalls != 1 || backend.finishStatus != "failed" || backend.finishOutputSize != 0 {
				t.Fatalf("integrity refusal did not settle without evidence bytes: status=%s bytes=%d", backend.finishStatus, backend.finishOutputSize)
			}
			if strings.Contains(response.Body.String(), "最低保障带宽") || strings.Contains(response.Body.String(), "original-digest") {
				t.Fatal("integrity failure disclosed untrusted evidence")
			}
		})
	}
}

func TestProtocolBoundaryKeepsUnicodeQuoteOffsetsAndCapabilitySemantics(t *testing.T) {
	backend := testBackend(t)
	protocolSourceText(backend, "序言🙂。 \n电路 LINE-001：最低保障带宽\n100 Mbit/s。\n附注。")
	response := httptest.NewRecorder()
	NewHandler(backend, Options{}).ServeHTTP(response, protocolRequest(t, "tools/call", nil))
	evidence := protocolEvidence(t, response)
	if evidence.Status != "found" || len(evidence.Facts) != 1 || len(evidence.Facts[0].Citations) != 1 {
		t.Fatalf("wrapped Unicode statement was not cited: %+v", evidence)
	}
	fact, cite := evidence.Facts[0], evidence.Facts[0].Citations[0]
	if fact.RuleID != "ENT-TECH-BW-001" || fact.ObjectRef != "LINE-001" || fact.Value != "100" || fact.Unit != "Mbit/s" ||
		cite.Start != 6 || cite.End != 36 || cite.Quote != "电路 LINE-001：最低保障带宽\n100 Mbit/s。" {
		t.Fatalf("Unicode citation lost exact codepoint positions or quote: %+v", fact)
	}
	if string([]rune(backend.workspace.Documents[0].Text)[cite.Start:cite.End]) != cite.Quote ||
		cite.SourceDigest != cite.NormalizedDigest || cite.SourceVersion != "parsed-1" || cite.ParserVersion != "1" {
		t.Fatal("citation is not anchored to the immutable normalized source")
	}
	for _, test := range []struct {
		capability, rule, value, unit string
	}{
		{"dedicated_line.monthly_availability", "ENT-TECH-SLA-001", "999/10", "percent"},
		{"payment.advance_ratio.ceiling", "ENT-COM-ADV-001", "1/5", "ratio"},
	} {
		t.Run(test.capability, func(t *testing.T) {
			backend := testBackend(t)
			protocolSourceText(backend, "电路 LINE-001：最低保障带宽 100 Mbit/s。电路 LINE-001：自然月可用率 99.9%，时区 Asia/Shanghai，公历 gregorian，故障口径 all_service_unavailability，无排除项。电路 LINE-001：预付款比例 20%，预付款以合同总额为基础。")
			request := protocolRequest(t, "tools/call", func(b map[string]any) {
				b["params"].(map[string]any)["arguments"].(map[string]any)["capability_id"] = test.capability
			})
			response := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(response, request)
			evidence := protocolEvidence(t, response)
			if evidence.Status != "found" || evidence.CapabilityID != test.capability || len(evidence.Facts) != 1 || len(evidence.Facts[0].Citations) != 1 {
				t.Fatalf("capability selection returned unrelated facts: %+v", evidence)
			}
			fact := evidence.Facts[0]
			if fact.RuleID != test.rule || fact.Value != test.value || fact.Unit != test.unit {
				t.Fatalf("capability lost numeric value or units: %+v", fact)
			}
			if test.unit == "percent" && (fact.MeasurementWindow != "calendar_month" || fact.TimeZone != "Asia/Shanghai" || fact.Calendar != "gregorian" || fact.OutageDefinition != "all_service_unavailability") {
				t.Fatalf("monthly availability lost its measurement semantics: %+v", fact)
			}
			if test.unit == "ratio" && fact.Basis != "contract_total" {
				t.Fatalf("advance-payment evidence lost its denominator: %+v", fact)
			}
		})
	}
}

func TestProtocolBoundaryIgnoresUnselectedArtifactsAndUnsupportedStatements(t *testing.T) {
	t.Run("newer unselected parse", func(t *testing.T) {
		backend := testBackend(t)
		other := testBackend(t)
		protocolSourceText(other, "电路 LINE-001：最低保障带宽 999 Mbit/s。")
		other.workspace.Documents[0].ParsedDocument.ID = "parsed-newer"
		backend.workspace.Documents = append([]toolcontract.EvidenceDocument{{}, other.workspace.Documents[0]}, backend.workspace.Documents...)
		response := httptest.NewRecorder()
		NewHandler(backend, Options{}).ServeHTTP(response, protocolRequest(t, "tools/call", nil))
		evidence := protocolEvidence(t, response)
		if len(evidence.Facts) != 1 || len(evidence.Facts[0].Citations) != 1 || evidence.Facts[0].Value != "100" || evidence.Facts[0].Citations[0].ParsedDocumentID != "parsed-1" {
			t.Fatalf("a later parse replaced the pinned evidence: %+v", evidence)
		}
	})
	for _, test := range []struct {
		name   string
		mutate func(*gatewayFakeStore)
	}{
		{"non draft role", func(b *gatewayFakeStore) { b.workspace.Documents[0].Document.Role = "procurement" }},
		{"document not ready", func(b *gatewayFakeStore) { b.workspace.Documents[0].Ready = false }},
		{"parse not ready", func(b *gatewayFakeStore) { b.workspace.Documents[0].ParsedDocument.Status = "failed" }},
		{"no supported statement", func(b *gatewayFakeStore) { protocolSourceText(b, "具体带宽另行协商。") }},
		{"negated wrapped statement", func(b *gatewayFakeStore) {
			protocolSourceText(b, "未承诺\n电路 LINE-001：最低保障带宽 100 Mbit/s。")
		}},
		{"negated CRLF statement", func(b *gatewayFakeStore) {
			protocolSourceText(b, "不保证\r\n电路 LINE-001：最低保障带宽 100 Mbit/s。")
		}},
		{"negation wrapped inside token", func(b *gatewayFakeStore) {
			protocolSourceText(b, "未承\n诺电路 LINE-001：最低保障带宽 100 Mbit/s。")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := testBackend(t)
			test.mutate(backend)
			response := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(response, protocolRequest(t, "tools/call", nil))
			evidence := protocolEvidence(t, response)
			if evidence.Status != "no_supported_statement" || len(evidence.Facts) != 0 {
				t.Fatalf("unsupported or negated source became an affirmative fact: %+v", evidence)
			}
			if backend.finishStatus != "completed" || backend.finishOutputSize <= 0 {
				t.Fatal("an honest empty evidence result was not charged as a completed response")
			}
		})
	}
}

func TestProtocolBoundaryRejectsEvidenceProcessingAndResponseLimits(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*gatewayFakeStore)
		status int
		code   string
	}{
		{"too many pinned documents", func(b *gatewayFakeStore) {
			b.workspace.Attempt.ParsedDocumentIDs = make([]string, 129)
			for i := range b.workspace.Attempt.ParsedDocumentIDs {
				b.workspace.Attempt.ParsedDocumentIDs[i] = fmt.Sprintf("parsed-%d", i)
			}
		}, 413, "evidence_too_large"},
		{"source byte budget", func(b *gatewayFakeStore) { protocolSourceText(b, strings.Repeat("说明。", (2<<20)/9+1)) }, 413, "evidence_too_large"},
		{"fact budget", func(b *gatewayFakeStore) {
			protocolSourceText(b, strings.Repeat("电路 LINE-001：最低保障带宽 100 Mbit/s。", 33))
		}, 413, "evidence_too_large"},
		{"quote codepoint budget", func(b *gatewayFakeStore) {
			protocolSourceText(b, strings.Repeat("说明", 2050)+"电路 LINE-001：最低保障带宽 100 Mbit/s。")
		}, 409, "frozen_evidence_integrity"},
		{"serialized output byte budget", func(b *gatewayFakeStore) {
			protocolSourceText(b, strings.Repeat(strings.Repeat("说明", 600)+"电路 LINE-001：最低保障带宽 100 Mbit/s。", 24))
		}, 413, "evidence_too_large"},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := testBackend(t)
			test.mutate(backend)
			response := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(response, protocolRequest(t, "tools/call", nil))
			protocolFailure(t, response, test.status, codeInternalError, test.code)
			if response.Body.Len() > 1024 || backend.finishStatus != "failed" || backend.finishOutputSize != 0 || backend.finishCalls != 1 {
				t.Fatalf("oversized evidence was disclosed or charged as output: bytes=%d status=%s output=%d", response.Body.Len(), backend.finishStatus, backend.finishOutputSize)
			}
		})
	}
	t.Run("maximum fact count remains usable", func(t *testing.T) {
		backend := testBackend(t)
		protocolSourceText(backend, strings.Repeat("电路 LINE-001：最低保障带宽 100 Mbit/s。", 32))
		response := httptest.NewRecorder()
		NewHandler(backend, Options{}).ServeHTTP(response, protocolRequest(t, "tools/call", nil))
		evidence := protocolEvidence(t, response)
		if evidence.Status != "found" || len(evidence.Facts) != 32 {
			t.Fatalf("in-budget evidence was lost: facts=%d status=%s", len(evidence.Facts), evidence.Status)
		}
		for index, fact := range evidence.Facts {
			if len(fact.Citations) != 1 || fact.Citations[0].Start != 30*index || fact.Citations[0].End != 30*(index+1) {
				t.Fatalf("fact %d lost deterministic source order or codepoint range: %+v", index, fact)
			}
		}
	})
}
