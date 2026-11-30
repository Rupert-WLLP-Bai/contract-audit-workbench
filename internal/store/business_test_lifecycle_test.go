// File metadata (manifest mirror):
// Purpose: Covers business case creation validation order and defaults, generation scenario/template gating, archived-case write guard and generation idempotency.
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
	"testing"

	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
)

func TestBusinessCaseCreationPreservesValidationOrderAndDefaults(t *testing.T) {
	st, err := OpenTest(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	admin, ok := accounts.ByID("demo-admin")
	if !ok {
		t.Fatal("demo admin missing")
	}
	checks := []struct {
		name, title, contractType, line, scenario, want string
	}{
		{"title precedes contract type", " ", "invalid", "bad", "bad", "案件标题需要 1 到 120 个字"},
		{"contract type precedes business scope", "合同标题", "invalid value", "bad", "bad", "合同类型需要有效的标识"},
		{"scope precedes contract requirements", "合同标题", "unspecified", "ENT", "bad value", "业务线与场景不在本版范围内"},
		{"business contract requirement", "合同标题", "unspecified", "ENT", "telecom_dedicated_line", "政企业务案件需要明确合同类型"},
		{"cloud service contract requirement", "合同标题", "procurement_ict", "ENT", "cloud_services", "云服务案件需要服务合同类型"},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			_, err := st.CreateCaseWithBusiness(admin, check.title, check.contractType, check.line, check.scenario)
			if err == nil || err.Error() != check.want {
				t.Fatalf("CreateCaseWithBusiness error = %v, want %q", err, check.want)
			}
		})
	}
	id, err := st.CreateCaseWithBusiness(admin, "  默认业务范围  ", "service", " ", " ")
	if err != nil {
		t.Fatal(err)
	}
	detail, err := st.GetCase(admin, id)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Case.Title != "默认业务范围" || detail.BusinessLine != "unspecified" || detail.Scenario != "unspecified" {
		t.Fatalf("created case did not freeze normalized defaults: %+v", detail)
	}
}

func TestBusinessGenerationChecksCaseTemplateBeforeTemplateFields(t *testing.T) {
	st, err := OpenTest(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	admin, ok := accounts.ByID("demo-admin")
	if !ok {
		t.Fatal("demo admin missing")
	}
	caseID, err := st.CreateCaseWithBusiness(admin, "云服务模板优先级", "service", "ENT", "cloud_services")
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.Generate(context.Background(), admin, caseID, telecomTemplateID, nil)
	if err == nil || err.Error() != "合同模板与案件业务场景或版本不匹配" {
		t.Fatalf("Generate error = %v, want scenario mismatch before field validation", err)
	}
}

func TestBusinessWriteGuardRejectsArchivedCase(t *testing.T) {
	archivedAt := "2026-10-22T00:00:00.000Z"
	for _, item := range []Case{{BusinessStatus: "archived"}, {ArchivedAt: &archivedAt}} {
		err := businessWritable(item)
		var apiErr *fault.Error
		if !errors.As(err, &apiErr) || apiErr.Status != 409 {
			t.Fatalf("archived case guard returned %v", err)
		}
	}
	if err := businessWritable(Case{BusinessStatus: "active"}); err != nil {
		t.Fatalf("active case was rejected: %v", err)
	}
}

func TestGenerationIdempotencySeparatesUploadOperation(t *testing.T) {
	ctx := context.Background()
	st, err := OpenTest(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	admin, ok := accounts.ByID("demo-admin")
	if !ok {
		t.Fatal("demo admin missing")
	}
	caseID, err := st.CreateCaseWithBusiness(admin, "生成幂等操作隔离", "service", "ENT", "telecom_dedicated_line")
	if err != nil {
		t.Fatal(err)
	}
	fields := validTelecomTemplateFields()
	options := MaterialUploadOptions{IdempotencyKey: "shared-operation-key"}
	first, err := st.GenerateWithOptions(ctx, admin, caseID, telecomTemplateID, fields, options)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := st.GenerateWithOptions(ctx, admin, caseID, telecomTemplateID, fields, options)
	if err != nil || !replay.Replayed || replay.DocumentID != first.DocumentID || replay.MaterialID != first.MaterialID || replay.Version != first.Version {
		t.Fatalf("generation retry did not return its original result: first=%+v replay=%+v err=%v", first, replay, err)
	}
	filename, _ := businessDraftIdentity(telecomTemplateID)
	body, err := renderBusinessTemplate(telecomTemplateID, fields)
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.UploadMaterial(ctx, admin, caseID, "draft_contract", filename, "text/plain", body, options)
	var apiErr *fault.Error
	if !errors.As(err, &apiErr) || apiErr.Status != 409 || apiErr.Code != "conflict" {
		t.Fatalf("cross-operation key reuse should return 409 instead of generation replay failure: %v", err)
	}
}

// insertLegacyTelecomReportAttempt reconstructs a pending pre-governance run.
// Its empty policy and RulePack identities are inserted at creation; no frozen
// snapshot or input is rewritten to simulate historical evidence.
