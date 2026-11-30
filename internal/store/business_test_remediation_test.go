// File metadata (manifest mirror):
// Purpose: Covers remediation revision history, reference-set clone/reload fidelity, submitted draft pinning and verification attempts that cannot close a remediation.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
)

func TestRemediationRevisionPreservesSubmittedDraftIDs(t *testing.T) {
	submitted := Remediation{ID: "rem-1", Status: "submitted", Version: 2, DocumentIDs: []string{"doc-v1"}}
	history := appendRemediationRevision(nil, submitted, "2026-10-22T00:00:00.000Z")
	reopened := cloneRemediation(submitted)
	reopened.Status, reopened.Version = "reopened", 3
	reopened.DocumentIDs = []string{"doc-v1"}
	history = appendRemediationRevision(history, reopened, "2026-10-22T00:01:00.000Z")
	reopened.Status, reopened.Version = "submitted", 4
	reopened.DocumentIDs = []string{"doc-v2"}
	history = appendRemediationRevision(history, reopened, "2026-10-22T00:02:00.000Z")
	if len(history) != 3 || history[0].Record.DocumentIDs[0] != "doc-v1" || history[2].Record.DocumentIDs[0] != "doc-v2" {
		t.Fatalf("submission history rewrote a pinned draft: %+v", history)
	}
}

func TestRemediationReferenceSetsSurviveCloneAndReload(t *testing.T) {
	// The revision history gate compares the current projection to the last
	// revision with reflect.DeepEqual, so cloning must not turn an absent
	// reference set into an empty one or the reverse, and it must still detach
	// the slices it copies.
	absent := Remediation{ID: "rem_absent", FindingIDs: nil, DocumentIDs: nil}
	empty := Remediation{ID: "rem_empty", FindingIDs: []string{}, DocumentIDs: []string{}}
	present := Remediation{ID: "rem_present", FindingIDs: []string{"finding_a"}, DocumentIDs: []string{"doc_a"}}
	clonedAbsent, clonedEmpty, clonedPresent := cloneRemediation(absent), cloneRemediation(empty), cloneRemediation(present)
	if clonedAbsent.FindingIDs != nil || clonedAbsent.DocumentIDs != nil {
		t.Fatal("clone turned an absent reference set into an empty one")
	}
	if clonedEmpty.FindingIDs == nil || clonedEmpty.DocumentIDs == nil {
		t.Fatal("clone turned an empty reference set into an absent one")
	}
	clonedPresent.FindingIDs[0], clonedPresent.DocumentIDs[0] = "finding_b", "doc_b"
	if present.FindingIDs[0] != "finding_a" || present.DocumentIDs[0] != "doc_a" {
		t.Fatal("clone shared reference storage with the source record")
	}

	st, err := OpenTest(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	admin, ok := accounts.ByID("demo-admin")
	if !ok {
		t.Fatal("demo admin missing")
	}
	pack := publishSyntheticAcceptancePack(t, st, admin)
	publishSyntheticAcceptancePolicy(t, st, admin, pack)
	caseID, err := st.CreateCaseWithBusiness(admin, "整改引用集合回归", "service", "ENT", "telecom_dedicated_line")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddDocument(context.Background(), admin, caseID, "procurement", "purchase.txt", "text/plain", []byte("采购文件未提供任何合同阈值或审批依据。")); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddDocument(context.Background(), admin, caseID, "draft_contract", "draft.txt", "text/plain", []byte("拟签合同约定预付款比例 20%。")); err != nil {
		t.Fatal(err)
	}
	accepted, err := st.StartReviewAsyncAt(context.Background(), admin, caseID, acceptanceBusinessTime)
	if err != nil {
		t.Fatal(err)
	}
	now := stamp()
	records := []Remediation{
		{ID: "rem_absent", CaseID: caseID, RunID: accepted.RunID, AttemptID: accepted.AttemptID,
			Measure: "检查缺失引用集合", Status: "open", Version: 1, CreatedAt: now, UpdatedAt: now},
		{ID: "rem_empty", CaseID: caseID, RunID: accepted.RunID, AttemptID: accepted.AttemptID,
			FindingIDs: []string{}, Measure: "检查空引用集合", Status: "open", Version: 1,
			DocumentIDs: []string{}, CreatedAt: now, UpdatedAt: now},
	}
	if err := st.updateAs(admin, func(next *state) error {
		item, ok := next.caseByID(caseID)
		if !ok {
			return errors.New("business case disappeared")
		}
		for _, record := range records {
			wrapper := remediationRecord{Record: record, TenantID: item.TenantID, OrgID: item.OwnerOrgID}
			wrapper.History = appendRemediationRevision(nil, record, now)
			next.Remediations = append(next.Remediations, wrapper)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	reopened, err := st.Reopen()
	if err != nil {
		t.Fatalf("reopen rejected remediation reference sets stored as an empty array: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	loaded := reopened.snapshot()
	if len(loaded.Remediations) != 2 {
		t.Fatalf("reloaded %d remediations, want 2", len(loaded.Remediations))
	}
	for _, item := range loaded.Remediations {
		if len(item.History) != item.Record.Version || !reflect.DeepEqual(item.History[len(item.History)-1].Record, item.Record) {
			t.Fatalf("reloaded remediation projection does not match its revision history: %+v", item)
		}
	}
}

func TestSubmitRemediationPinsExactDraftAndVersion(t *testing.T) {
	st, err := OpenTest(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	admin, ok := accounts.ByID("demo-admin")
	if !ok {
		t.Fatal("demo admin missing")
	}
	pack := publishSyntheticAcceptancePack(t, st, admin)
	publishSyntheticAcceptancePolicy(t, st, admin, pack)
	caseID, err := st.CreateCaseWithBusiness(admin, "整改提交回归", "service", "ENT", "telecom_dedicated_line")
	if err != nil {
		t.Fatal(err)
	}
	generation, err := st.Generate(context.Background(), admin, caseID, telecomTemplateID, validTelecomTemplateFields())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddDocument(context.Background(), admin, caseID, "procurement", "purchase.txt", "text/plain", []byte("采购文件未提供任何合同阈值或审批依据。")); err != nil {
		t.Fatal(err)
	}
	remediationID, err := newID("rem_")
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := st.StartReviewAsyncAt(context.Background(), admin, caseID, acceptanceBusinessTime)
	if err != nil {
		t.Fatal(err)
	}
	now := stamp()
	remediation := Remediation{
		ID: remediationID, CaseID: caseID, RunID: accepted.RunID, AttemptID: accepted.AttemptID,
		FindingIDs: []string{"finding_fixture"}, Measure: "替换不一致条款", Status: "open", Version: 1,
		DocumentIDs: []string{}, CreatedAt: now, UpdatedAt: now,
	}
	wrapper := remediationRecord{Record: remediation}
	if err := st.updateAs(admin, func(next *state) error {
		item, ok := next.caseByID(caseID)
		if !ok {
			return errors.New("business case disappeared")
		}
		wrapper.TenantID, wrapper.OrgID = item.TenantID, item.OwnerOrgID
		wrapper.History = appendRemediationRevision(nil, remediation, now)
		next.Remediations = append(next.Remediations, wrapper)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SubmitRemediation(admin, caseID, remediationID, RemediationSubmitInput{
		DocumentIDs: []string{"not-the-current-draft"}, Reason: "提交修改稿", ExpectedVersion: 1,
	}); err == nil {
		t.Fatal("submission accepted a draft outside the case")
	}
	input := RemediationSubmitInput{
		DocumentIDs: []string{generation.DocumentID}, Reason: "提交已生成修改稿", ExpectedVersion: 1,
	}
	submitted, err := st.SubmitRemediation(admin, caseID, remediationID, input)
	if err != nil {
		t.Fatal(err)
	}
	if submitted.Status != "submitted" || submitted.Version != 2 || len(submitted.DocumentIDs) != 1 ||
		submitted.DocumentIDs[0] != generation.DocumentID {
		t.Fatalf("submission did not pin the selected draft: %+v", submitted)
	}
	input.DocumentIDs[0] = "caller-mutated"
	submitted.DocumentIDs[0] = "response-mutated"
	stored := st.snapshot()
	var persisted remediationRecord
	for _, item := range stored.Remediations {
		if item.Record.ID == remediationID {
			persisted = item
			break
		}
	}
	if persisted.Record.ID == "" || persisted.Record.DocumentIDs[0] != generation.DocumentID ||
		len(persisted.History) != 2 || persisted.History[1].Record.DocumentIDs[0] != generation.DocumentID {
		t.Fatalf("caller changes rewrote the immutable submitted draft identity: %+v", persisted)
	}
	if _, err := st.SubmitRemediation(admin, caseID, remediationID, RemediationSubmitInput{
		DocumentIDs: []string{generation.DocumentID}, Reason: "旧版本重提", ExpectedVersion: 1,
	}); err == nil {
		t.Fatal("stale remediation version was accepted")
	}
}

func TestRemediationCannotCloseOnSameOrUncomparableAttempt(t *testing.T) {
	st, err := OpenTest(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	assertConflict := func(err error, reason string) {
		t.Helper()
		var apiErr *fault.Error
		if !errors.As(err, &apiErr) || apiErr.Status != 409 || !strings.Contains(apiErr.Message, reason) {
			t.Fatalf("incomparable remediation verification returned %v, want conflict containing %q", err, reason)
		}
	}
	admin, ok := accounts.ByID("demo-admin")
	if !ok {
		t.Fatal("demo admin missing")
	}
	pack := publishSyntheticAcceptancePack(t, st, admin)
	publishSyntheticAcceptancePolicy(t, st, admin, pack)
	st.UseModels(&frozenOCRModel{})
	caseID, err := st.CreateCaseWithBusiness(admin, "授权不足整改回归", "service", "ENT", "telecom_dedicated_line")
	if err != nil {
		t.Fatal(err)
	}
	draft, err := st.Generate(context.Background(), admin, caseID, telecomTemplateID, validTelecomTemplateFields())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddDocument(context.Background(), admin, caseID, "procurement", "purchase.txt", "text/plain", []byte("采购文件未提供合同依据。")); err != nil {
		t.Fatal(err)
	}
	firstRunID, err := st.StartReviewAt(context.Background(), admin, caseID, acceptanceBusinessTime)
	if err != nil {
		t.Fatal(err)
	}
	firstWorkspace := waitTerminalWorkspace(t, st, admin, caseID, firstRunID)
	if firstWorkspace.Execution == nil || firstWorkspace.Execution.Attempt == nil {
		t.Fatal("first review did not produce a terminal attempt")
	}
	var target Finding
	for _, finding := range firstWorkspace.Findings {
		if finding.CapabilityID == "dedicated_line.minimum_bandwidth" && finding.Relation == "insufficient" {
			target = finding
			break
		}
	}
	if target.ID == "" {
		t.Fatalf("review did not retain the insufficient bandwidth finding: %+v", firstWorkspace.Findings)
	}
	created, err := st.CreateRemediation(admin, caseID, RemediationInput{
		RunID: firstRunID, AttemptID: firstWorkspace.Execution.Attempt.ID,
		FindingIDs: []string{target.ID}, Measure: "补充可核验的合同依据并重新审查",
	})
	if err != nil {
		t.Fatal(err)
	}
	submitted, err := st.SubmitRemediation(admin, caseID, created.ID, RemediationSubmitInput{
		DocumentIDs: []string{draft.DocumentID}, Reason: "提交修改稿", ExpectedVersion: created.Version,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, firstVerifyErr := st.VerifyRemediation(admin, caseID, created.ID, RemediationVerifyInput{
		RunID: firstRunID, AttemptID: firstWorkspace.Execution.Attempt.ID,
		Reason: "同一尝试不得关闭整改", ExpectedVersion: submitted.Version,
	})
	if firstVerifyErr == nil {
		t.Fatal("the original attempt closed its own remediation")
	}
	assertConflict(firstVerifyErr, "已完成或部分完成的新审查执行记录")
	detail, err := st.GetCase(admin, caseID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Remediations) != 1 || detail.Remediations[0].Status != "reopened" || detail.Remediations[0].Version != submitted.Version+1 {
		t.Fatalf("same-attempt verification did not reopen the remediation: %+v", detail.Remediations)
	}
	submitted, err = st.SubmitRemediation(admin, caseID, created.ID, RemediationSubmitInput{
		DocumentIDs: []string{draft.DocumentID}, Reason: "重新提交修改稿", ExpectedVersion: detail.Remediations[0].Version,
	})
	if err != nil {
		t.Fatal(err)
	}
	// A repeated StartReview with an unchanged configuration reuses the existing
	// run. A comparable second attempt has to come from an explicit retry of the
	// same run, which appends a frozen terminal attempt for the same inputs.
	if err := st.Retry(context.Background(), admin, caseID, firstRunID); err != nil {
		t.Fatal(err)
	}
	secondWorkspace := firstWorkspace
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		secondWorkspace, err = st.Workspace(admin, caseID, firstRunID)
		if err != nil {
			t.Fatal(err)
		}
		if secondWorkspace.Execution != nil && secondWorkspace.Execution.Attempt != nil &&
			secondWorkspace.Execution.Attempt.ID != firstWorkspace.Execution.Attempt.ID && secondWorkspace.Execution.Attempt.FinishedAt != nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if secondWorkspace.Execution == nil || secondWorkspace.Execution.Attempt == nil ||
		secondWorkspace.Execution.Attempt.ID == firstWorkspace.Execution.Attempt.ID {
		t.Fatalf("retry did not create a new terminal attempt: %+v", secondWorkspace.Execution)
	}
	_, secondVerifyErr := st.VerifyRemediation(admin, caseID, created.ID, RemediationVerifyInput{
		RunID: firstRunID, AttemptID: secondWorkspace.Execution.Attempt.ID,
		Reason: "新尝试仍缺少可比较的授权规则证据", ExpectedVersion: submitted.Version,
	})
	if secondVerifyErr == nil {
		t.Fatal("an attempt without comparable authority evidence closed the remediation")
	}
	assertConflict(secondVerifyErr, "规则包检查项目")
	detail, err = st.GetCase(admin, caseID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Remediations) != 1 || detail.Remediations[0].Status != "reopened" ||
		detail.Remediations[0].VerificationRunID == nil || *detail.Remediations[0].VerificationRunID != firstRunID {
		t.Fatalf("incomparable verification was not retained as an open remediation revision: %+v", detail.Remediations)
	}
}
