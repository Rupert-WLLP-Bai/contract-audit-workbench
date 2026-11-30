// File metadata (manifest mirror):
// Purpose: Covers frozen report creation over legacy pre-governance attempts, byte-for-byte JSON/HTML preservation across decisions, archive consumers and historical-fixture seeding.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"reflect"
	"testing"

	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
)

func TestBusinessGenerationAndArchivedReportConsumers(t *testing.T) {
	st, err := OpenTest(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	st.UseModels(&frozenOCRModel{})
	admin, ok := accounts.ByID("demo-admin")
	if !ok {
		t.Fatal("demo admin missing")
	}
	pack := publishSyntheticAcceptancePack(t, st, admin)
	publishSyntheticAcceptancePolicy(t, st, admin, pack)
	caseID, err := st.CreateCaseWithBusiness(admin, "政企专线业务回归", "service", "ENT", "telecom_dedicated_line")
	if err != nil {
		t.Fatal(err)
	}
	generation, err := st.Generate(context.Background(), admin, caseID, telecomTemplateID, validTelecomTemplateFields())
	if err != nil {
		t.Fatal(err)
	}
	sourceID, err := st.AddDocument(context.Background(), admin, caseID, "procurement", "purchase.txt", "text/plain", []byte("采购文件未提供任何合同阈值或审批依据。"))
	if err != nil {
		t.Fatal(err)
	}
	detail, err := st.GetCase(admin, caseID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.BusinessLine != "ENT" || detail.Scenario != "telecom_dedicated_line" ||
		len(detail.Generations) != 1 || detail.Generations[0].ID != generation.ID ||
		detail.Generations[0].DocumentID != generation.DocumentID ||
		detail.Generations[0].TemplateID != generation.TemplateID {
		t.Fatalf("generated business identity is missing from case detail: %+v", detail)
	}
	document, original, err := st.Original(admin, caseID, generation.DocumentID)
	if err != nil {
		t.Fatal(err)
	}
	if document.Origin != "generated" || !bytes.Contains(original, []byte("最低保障带宽 100 Mbit/s")) {
		t.Fatalf("generated document is not retrievable as an original: %+v", document)
	}

	runID, err := st.StartReviewAt(context.Background(), admin, caseID, acceptanceBusinessTime)
	if err != nil {
		t.Fatal(err)
	}
	workspace := waitTerminalWorkspace(t, st, admin, caseID, runID)
	if workspace.Execution == nil || workspace.Execution.Attempt == nil {
		t.Fatalf("archived-report test did not reach a frozen terminal attempt: %+v", workspace)
	}
	report, err := st.CreateReport(admin, caseID, runID, workspace.Execution.Attempt.ID)
	if err != nil {
		t.Fatal(err)
	}
	reportID := report.ID
	_, jsonBytes, err := st.ReadReport(admin, caseID, reportID, "json")
	if err != nil {
		t.Fatal(err)
	}
	_, htmlBytes, err := st.ReadReport(admin, caseID, reportID, "html")
	if err != nil {
		t.Fatal(err)
	}
	// Seed a separate report with the pre-projection template, as though its
	// bytes had been frozen before the HTML presentation changed.
	legacyRecord := report
	legacyRecord.ID += "-legacy"
	legacyRecord.Version++
	var legacyEnvelope reportEnvelope
	if err := json.Unmarshal(jsonBytes, &legacyEnvelope); err != nil {
		t.Fatal(err)
	}
	legacyEnvelope.ReportID, legacyEnvelope.ReportVersion = legacyRecord.ID, legacyRecord.Version
	legacyJSON, err := json.Marshal(legacyEnvelope)
	if err != nil {
		t.Fatal(err)
	}
	const legacyTemplate = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'"><meta name="viewport" content="width=device-width, initial-scale=1"><title>{{.CaseTitle}}</title><style>body{font-family:system-ui,sans-serif;max-width:72rem;margin:2rem auto;padding:0 1rem;color:#17212b}pre{white-space:pre-wrap;overflow-wrap:anywhere;background:#f4f6f8;padding:1rem;border-radius:.5rem}</style></head><body><h1>{{.CaseTitle}}</h1><p>本报告记录本次技术审查的内容，不构成法律意见或业务审批。</p><pre>{{.ReportJSON}}</pre></body></html>`
	legacyTpl, err := template.New("legacy-report").Parse(legacyTemplate)
	if err != nil {
		t.Fatal(err)
	}
	var legacyHTML bytes.Buffer
	if err := legacyTpl.Execute(&legacyHTML, reportHTMLModel{CaseTitle: legacyEnvelope.Case.Title, ReportJSON: string(legacyJSON)}); err != nil {
		t.Fatal(err)
	}
	legacyRecord.Digest = reportDigest(legacyJSON, legacyHTML.Bytes())
	ctx := context.Background()
	tx, err := st.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err := setLocalScope(ctx, tx, userScope(admin)); err != nil {
		t.Fatal(err)
	}
	if err := syncBusinessReports(ctx, tx, []frozenReport{{Record: legacyRecord, TenantID: admin.TenantID, OrgID: admin.OrgID, CaseID: caseID, JSONBytes: legacyJSON, HTMLBytes: legacyHTML.Bytes()}}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	assertLegacyReport := func() {
		t.Helper()
		for format, expected := range map[string][]byte{"json": legacyJSON, "html": legacyHTML.Bytes()} {
			gotRecord, got, err := st.ReadReport(admin, caseID, legacyRecord.ID, format)
			if err != nil || gotRecord != legacyRecord || !bytes.Equal(got, expected) {
				t.Fatalf("legacy %s report changed: record=%+v err=%v", format, gotRecord, err)
			}
		}
	}
	assertLegacyReport()
	archive, err := st.Archive(admin, caseID, reportID, "完成留档")
	if err != nil {
		t.Fatal(err)
	}
	if archive.ReportID != reportID {
		t.Fatalf("archive points to the wrong frozen report: %+v", archive)
	}
	detail, err = st.GetCase(admin, caseID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.BusinessStatus != "archived" || detail.ArchivedAt == nil || len(detail.Archives) != 1 || detail.Archives[0] != archive {
		t.Fatalf("archive identity is missing from case detail: %+v", detail)
	}
	archivedDocument, archivedOriginal, err := st.Original(admin, caseID, generation.DocumentID)
	if err != nil || archivedDocument.ID != generation.DocumentID || !bytes.Equal(archivedOriginal, original) {
		t.Fatalf("authorized source became unreadable after archive: document=%+v err=%v", archivedDocument, err)
	}
	record, frozenJSON, err := st.ReadReport(admin, caseID, reportID, "json")
	if err != nil || record.ID != reportID || !bytes.Equal(frozenJSON, jsonBytes) {
		t.Fatalf("archived report JSON was not readable byte-for-byte: record=%+v err=%v", record, err)
	}
	_, frozenHTML, err := st.ReadReport(admin, caseID, reportID, "html")
	if err != nil || !bytes.Equal(frozenHTML, htmlBytes) {
		t.Fatalf("archived report HTML was not readable byte-for-byte: %q err=%v", frozenHTML, err)
	}
	assertLegacyReport()
	assertArchivedWrite := func(name string, err error) {
		t.Helper()
		var apiErr *fault.Error
		if !errors.As(err, &apiErr) || apiErr.Status != 409 {
			t.Errorf("%s after archive returned %v, want conflict", name, err)
		}
	}
	assertArchivedWrite("generation", func() error {
		_, err := st.Generate(context.Background(), admin, caseID, telecomTemplateID, validTelecomTemplateFields())
		return err
	}())
	assertArchivedWrite("remediation creation", func() error {
		_, err := st.CreateRemediation(admin, caseID, RemediationInput{
			RunID: "run_fixture", AttemptID: "attempt_fixture", FindingIDs: []string{"finding_fixture"}, Measure: "复核归档状态",
		})
		return err
	}())
	assertArchivedWrite("remediation submission", func() error {
		_, err := st.SubmitRemediation(admin, caseID, "rem_fixture", RemediationSubmitInput{
			DocumentIDs: []string{generation.DocumentID}, Reason: "归档后不可提交", ExpectedVersion: 1,
		})
		return err
	}())
	assertArchivedWrite("remediation verification", func() error {
		_, err := st.VerifyRemediation(admin, caseID, "rem_fixture", RemediationVerifyInput{
			RunID: "run_verify_fixture", AttemptID: "attempt_verify_fixture", Reason: "归档后不可复核", ExpectedVersion: 1,
		})
		return err
	}())
	assertArchivedWrite("report creation", func() error {
		_, err := st.CreateReport(admin, caseID, "run_fixture", "attempt_fixture")
		return err
	}())
	assertArchivedWrite("document upload", func() error {
		_, err := st.AddDocument(context.Background(), admin, caseID, "attachment", "after-archive.txt", "text/plain", []byte("归档后新材料"))
		return err
	}())
	assertArchivedWrite("reparse", st.Reparse(context.Background(), admin, caseID, sourceID))
	assertArchivedWrite("idempotent review start", func() error {
		_, err := st.StartReviewAt(context.Background(), admin, caseID, acceptanceBusinessTime)
		return err
	}())
	assertArchivedWrite("durable review start", func() error {
		_, err := st.StartReviewAsyncAt(context.Background(), admin, caseID, acceptanceBusinessTime)
		return err
	}())
}

// insertLegacyTelecomReportAttempt reconstructs a pending pre-governance run.
// Its empty policy and RulePack identities are inserted at creation; no frozen
// snapshot or input is rewritten to simulate historical evidence.
func insertLegacyTelecomReportAttempt(t *testing.T, st *Store, user accounts.User, caseID string) string {
	t.Helper()
	ctx := context.Background()
	seen, err := st.snapshotAs(user)
	if err != nil {
		t.Fatal(err)
	}
	caseItem, ok := seen.caseByID(caseID)
	if !ok || !isTelecomDedicatedLineCase(caseItem) {
		t.Fatal("historical telecom case is unavailable")
	}
	documents := currentDocuments(seen.documents(caseID))
	if len(documents) < 2 {
		t.Fatal("historical telecom fixture needs two documents")
	}
	control, err := st.ReadTenantRuntimeControl(ctx, caseItem.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	epoch, ok := canonicalEpoch(control.LiveEpoch)
	if !ok {
		t.Fatalf("tenant runtime epoch is invalid: %q", control.LiveEpoch)
	}
	frozen, selections, err := st.acceptanceParsePlan(ctx, seen, documents, st.models)
	if err != nil {
		t.Fatal(err)
	}
	signature := st.currentSignatureWithRulePack(documentIDs(documents), frozen, nil, telecomCompilerRefForCase(caseItem), "")
	runID, err := newID("run_")
	if err != nil {
		t.Fatal(err)
	}
	attemptID, err := newID("att_")
	if err != nil {
		t.Fatal(err)
	}
	acceptedAt := stamp()
	attempt := Attempt{ID: attemptID, RunID: runID, Ordinal: 1, ActorID: user.ID, State: "accepted", AcceptedAt: acceptedAt, HistoryKind: "preparing", TenantLiveEpoch: &epoch}
	if !st.reserveExecution() {
		t.Fatal("could not reserve historical fixture execution")
	}
	launched := false
	defer func() {
		if !launched {
			st.releaseExecution()
		}
	}()
	err = st.updateCaseAs(user, caseID, func(next *state) error {
		if !sameDocumentSet(documentIDs(currentDocuments(next.documents(caseID))), signature.DocumentIDs) {
			return errors.New("historical fixture documents changed")
		}
		next.Runs = append(next.Runs, Run{ID: runID, CaseID: caseID, State: "accepted", ModelRef: signature.ModelRef, CreatedAt: acceptedAt, UpdatedAt: acceptedAt})
		if err := sealSnapshot(next, runID, signature); err != nil {
			return err
		}
		next.Attempts = append(next.Attempts, attempt)
		for _, selection := range selections {
			selection.RunID, selection.AttemptID = runID, attemptID
			next.AttemptParseSelections = append(next.AttemptParseSelections, selection)
		}
		next.ExecutionEvents = append(next.ExecutionEvents, acceptedEvent(attempt))
		appendRunEvent(next, runID, "accepted")
		return appendAudit(next, runID, user.ID, "review_started", []string{caseID})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.launchAttempt(context.Background(), runID, attemptID, st.models, caseItem, user); err != nil {
		t.Fatal(err)
	}
	launched = true
	return runID
}

func TestCreateReportFreezesAttemptAndDecisionBytes(t *testing.T) {
	st, err := OpenTest(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	admin, ok := accounts.ByID("demo-admin")
	if !ok {
		t.Fatal("demo admin missing")
	}
	st.UseModels(&frozenOCRModel{})
	caseID, err := st.CreateCaseWithBusiness(admin, "专线授权不足报告", "service", "ENT", "telecom_dedicated_line")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Generate(context.Background(), admin, caseID, telecomTemplateID, validTelecomTemplateFields()); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddDocument(context.Background(), admin, caseID, "procurement", "purchase.txt", "text/plain", []byte("采购文件未提供任何合同阈值或审批依据。")); err != nil {
		t.Fatal(err)
	}
	runID := insertLegacyTelecomReportAttempt(t, st, admin, caseID)
	workspace := waitTerminalWorkspace(t, st, admin, caseID, runID)
	if workspace.Execution == nil || workspace.Execution.Attempt == nil || len(workspace.Findings) == 0 {
		t.Fatalf("report test did not produce a terminal attempt and finding: %+v", workspace)
	}
	if workspace.Snapshot.GovernedKnowledge != nil || len(workspace.Execution.Attempt.RulePackSnapshot) != 0 || workspace.Execution.Attempt.InputHash == nil {
		t.Fatalf("historical fixture unexpectedly acquired governed evidence: %+v", workspace.Execution.Attempt)
	}
	legacySnapshot := workspace.Snapshot
	legacyInputHash := *workspace.Execution.Attempt.InputHash
	pack := publishSyntheticAcceptancePack(t, st, admin)
	publishSyntheticAcceptancePolicy(t, st, admin, pack)
	restored, err := st.Workspace(admin, caseID, runID, workspace.Execution.Attempt.ID)
	if err != nil || !reflect.DeepEqual(restored.Snapshot, legacySnapshot) || restored.Execution == nil || restored.Execution.Attempt == nil || restored.Execution.Attempt.InputHash == nil || *restored.Execution.Attempt.InputHash != legacyInputHash {
		t.Fatalf("publication changed the historical run or its frozen input: workspace=%+v err=%v", restored, err)
	}
	mandatoryResults := 0
	for _, evaluation := range workspace.Evaluations {
		if evaluation.Mandatory {
			mandatoryResults++
		}
	}
	if mandatoryResults != 3 {
		t.Fatalf("report requires all three telecom mandatory rules, got %d", mandatoryResults)
	}
	attemptID := workspace.Execution.Attempt.ID
	first, err := st.CreateReport(admin, caseID, runID, attemptID)
	if err != nil {
		t.Fatal(err)
	}
	_, originalJSON, err := st.ReadReport(admin, caseID, first.ID, "json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(originalJSON, []byte(`"availability":"unavailable"`)) ||
		!bytes.Contains(originalJSON, []byte(`"snapshot":null`)) ||
		!bytes.Contains(originalJSON, []byte(`"unavailable_reason":"此尝试未冻结可用 RulePack`)) ||
		!bytes.Contains(originalJSON, []byte("contractual_authority_missing")) {
		t.Fatalf("report omitted the honest unavailable RulePack evidence and reason: %s", originalJSON)
	}
	if !bytes.Contains(originalJSON, []byte("不构成法律意见或业务审批")) {
		t.Fatal("report omitted the legal and business approval boundary")
	}
	_, originalHTML, err := st.ReadReport(admin, caseID, first.ID, "html")
	if err != nil {
		t.Fatal(err)
	}
	secondJSON, secondHTML := []byte(nil), []byte(nil)
	finding := workspace.Findings[0]
	decisionReason := "按实际规则复核报告版本"
	if err := st.Decide(admin, caseID, runID, finding.ID, "freeze-report-decision", "insufficient_evidence", decisionReason, finding.Version); err != nil {
		t.Fatal(err)
	}
	second, err := st.CreateReport(admin, caseID, runID, attemptID)
	if err != nil {
		t.Fatal(err)
	}
	if second.Version != first.Version+1 || second.InputHash != first.InputHash || second.OutputHash != first.OutputHash ||
		second.DecisionSnapshotHash == first.DecisionSnapshotHash || second.Digest == first.Digest {
		t.Fatalf("new decision did not produce a separately versioned report snapshot: first=%+v second=%+v", first, second)
	}
	_, preservedJSON, err := st.ReadReport(admin, caseID, first.ID, "json")
	if err != nil || !bytes.Equal(preservedJSON, originalJSON) {
		t.Fatalf("new decision rewrote old report JSON: err=%v", err)
	}
	_, preservedHTML, err := st.ReadReport(admin, caseID, first.ID, "html")
	if err != nil || !bytes.Equal(preservedHTML, originalHTML) {
		t.Fatalf("new decision rewrote old report HTML: err=%v", err)
	}
	_, nextJSON, err := st.ReadReport(admin, caseID, second.ID, "json")
	if err != nil || !bytes.Contains(nextJSON, []byte(decisionReason)) {
		t.Fatalf("new report omitted the actual human decision: err=%v", err)
	}
	_, secondJSON, err = st.ReadReport(admin, caseID, second.ID, "json")
	if err != nil {
		t.Fatal(err)
	}
	_, secondHTML, err = st.ReadReport(admin, caseID, second.ID, "html")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddMember(admin, caseID, "demo-reviewer"); err != nil {
		t.Fatal(err)
	}
	created, replayed, err := st.CreateCaseSubject(context.Background(), admin, caseID, CaseSubjectCreateInput{Role: SubjectRoleSupplier,
		Subject: SubjectCreateInput{DisplayName: "报告冻结前的历史主体"}}, "report-subject-create")
	if err != nil || replayed || created.SubjectID == "" {
		t.Fatalf("create subject before report-preservation change: %+v replayed=%v err=%v", created, replayed, err)
	}
	current, err := st.snapshotAs(admin)
	if err != nil {
		t.Fatal(err)
	}
	var source Document
	for _, item := range current.Documents {
		if item.CaseID == caseID && item.Role == "procurement" {
			source = item
			break
		}
	}
	if source.ID == "" {
		t.Fatal("procurement evidence for the subject correction is missing")
	}
	parsed, err := st.ensureParsed(context.Background(), admin, source, false)
	if err != nil || parsed.Status != "ready" {
		t.Fatalf("parse report subject evidence: parsed=%+v err=%v", parsed, err)
	}
	var materialVersion MaterialVersion
	for _, item := range current.MaterialVersions {
		if item.DocumentID == source.ID && item.CaseID == caseID {
			materialVersion = item
			break
		}
	}
	if materialVersion.MaterialID == "" {
		t.Fatal("pinned material version for report evidence is missing")
	}
	quote := []rune(parsed.Text)
	quoteDigest := sha256.Sum256([]byte(string(quote)))
	basis, err := json.Marshal([]materialAnchorInput{{Kind: "material_anchor", MaterialID: materialVersion.MaterialID, MaterialVersion: materialVersion.Version,
		DocumentID: source.ID, ParsedDocumentID: parsed.ID, Start: 0, End: len(quote), QuoteDigest: hex.EncodeToString(quoteDigest[:])}})
	if err != nil {
		t.Fatal(err)
	}
	proposal, replayed, err := st.ProposeSubjectChange(context.Background(), admin, caseID, SubjectChangeCreateInput{Target: SubjectChangeTarget{Kind: "subject", SubjectID: created.SubjectID},
		ExpectedSubjectVersion: 1, Patch: json.RawMessage(`{"display_name":"报告审批后的新主体"}`), BasisNote: "依据已冻结材料更正主体名称", BasisRefs: basis}, "report-subject-correction")
	if err != nil || replayed || proposal.RequestID == "" {
		t.Fatalf("propose source-backed subject change: %+v replayed=%v err=%v", proposal, replayed, err)
	}
	reviewer, ok := accounts.ByID("demo-reviewer")
	if !ok {
		t.Fatal("reviewer missing")
	}
	impact, err := st.GetSubjectChangeImpact(context.Background(), reviewer, caseID, proposal.RequestID)
	if err != nil || !impact.CanDecide {
		t.Fatalf("independent reviewer could not see subject change: %+v err=%v", impact, err)
	}
	decision, replayed, err := st.DecideSubjectChange(context.Background(), reviewer, caseID, proposal.RequestID, SubjectChangeDecisionInput{Decision: "approve", ExpectedSubjectVersion: 1,
		ExpectedPayloadHash: proposal.PayloadHash, ExpectedImpactETag: impact.ImpactETag, Reason: "复核主体更正依据"}, "report-subject-correction-decision")
	if err != nil || replayed || decision.Decision != "approved" || decision.AppliedSubjectVersion == nil || *decision.AppliedSubjectVersion != 2 {
		t.Fatalf("independent approver did not apply subject correction: %+v replayed=%v err=%v", decision, replayed, err)
	}
	governedRunID, err := st.StartReviewAt(context.Background(), admin, caseID, acceptanceBusinessTime)
	if err != nil {
		t.Fatal(err)
	}
	governed := waitTerminalWorkspace(t, st, admin, caseID, governedRunID)
	if governedRunID == runID || governed.Snapshot.GovernedKnowledge == nil || governed.Snapshot.RulePackID != pack.Pack.ID {
		t.Fatalf("new review did not freeze published governance: %+v", governed.Snapshot)
	}
	_, afterGovernedJSON, err := st.ReadReport(admin, caseID, first.ID, "json")
	if err != nil || !bytes.Equal(afterGovernedJSON, originalJSON) {
		t.Fatalf("governed review rewrote historical report JSON: %v", err)
	}
	firstAfter, firstAfterJSON, err := st.ReadReport(admin, caseID, first.ID, "json")
	if err != nil || firstAfter.Digest != first.Digest || firstAfter.InputHash != first.InputHash || firstAfter.OutputHash != first.OutputHash || !bytes.Equal(firstAfterJSON, originalJSON) {
		t.Fatalf("approved subject and new review changed the original report record/JSON: report=%+v err=%v", firstAfter, err)
	}
	_, firstAfterHTML, err := st.ReadReport(admin, caseID, first.ID, "html")
	if err != nil || !bytes.Equal(firstAfterHTML, originalHTML) {
		t.Fatalf("approved subject and new review changed the original report HTML: %v", err)
	}
	secondAfter, secondAfterJSON, err := st.ReadReport(admin, caseID, second.ID, "json")
	if err != nil || secondAfter.Digest != second.Digest || !bytes.Equal(secondAfterJSON, secondJSON) {
		t.Fatalf("approved subject and new review changed the decision-version report/JSON: report=%+v err=%v", secondAfter, err)
	}
	_, secondAfterHTML, err := st.ReadReport(admin, caseID, second.ID, "html")
	if err != nil || !bytes.Equal(secondAfterHTML, secondHTML) {
		t.Fatalf("approved subject and new review changed the decision-version report HTML: %v", err)
	}
}
