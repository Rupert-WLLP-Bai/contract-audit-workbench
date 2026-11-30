// File metadata (manifest mirror):
// Purpose: Workbench boundary tests for the case profile and task families: tenant-scoped case numbers, ownership binding, optimistic versioned updates, task authorization, cross-case finding references and immutable task provenance.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"reflect"
	"strings"
	"testing"

	"contractaudit/internal/accounts"
)

func TestWorkbenchProfileTenantNumberOwnershipAndVersionBoundaries(t *testing.T) {
	st, _ := openExecutionStore(t)
	actors := workbenchBoundaryDirectory(t)
	caseID := workbenchBoundaryCase(t, st, actors.owner, "资料所属案件")
	otherID := workbenchBoundaryCase(t, st, actors.otherOrg, "同租户其他部门案件")
	foreignID := workbenchBoundaryCase(t, st, actors.foreign, "其他租户案件")
	if err := st.AddMember(actors.owner, caseID, actors.reviewer.ID); err != nil {
		t.Fatal(err)
	}
	due := " 2026-11-01T08:30:00+08:00 "
	input := CaseProfileInput{
		Number: " WB-Shared-42 ", Customer: " 采购方 ", Supplier: " 服务商 ",
		ContractCategory: " 专线服务 ", OwnerID: " " + actors.reviewer.ID + " ", DueAt: &due,
	}
	profile, err := st.UpdateCaseProfile(actors.owner, " "+caseID+" ", input)
	if err != nil {
		t.Fatal(err)
	}
	if profile.Number != "WB-Shared-42" || profile.Customer != "采购方" || profile.Supplier != "服务商" ||
		profile.ContractCategory != "专线服务" || profile.OwnerID != actors.reviewer.ID || profile.Version != 1 ||
		profile.DueAt == nil || *profile.DueAt != "2026-11-01T00:30:00Z" {
		t.Fatalf("profile did not normalize and bind its owner: %+v", profile)
	}
	before := workbenchBoundaryState(t, st, actors.owner)
	if len(before.Profiles) != 1 || !reflect.DeepEqual(before.Profiles[0].Profile, profile) ||
		before.Profiles[0].TenantID != actors.owner.TenantID || before.Profiles[0].OrgID != actors.owner.OrgID {
		t.Fatalf("profile persisted with wrong contents or scope: %+v", before.Profiles)
	}
	detail, err := st.GetCase(actors.owner, caseID)
	if err != nil || detail.Case.OwnerID != actors.owner.ID {
		t.Fatalf("profile responsibility changed case authorization ownership: detail=%+v err=%v", detail, err)
	}

	duplicate := input
	duplicate.Number, duplicate.OwnerID = "wb-shared-42", actors.otherOrg.ID
	_, err = st.UpdateCaseProfile(actors.otherOrg, otherID, duplicate)
	workbenchBoundaryFault(t, err, 409, "conflict")
	workbenchBoundaryUnchanged(t, st, actors.owner, before)

	foreign := duplicate
	foreign.OwnerID = actors.foreign.ID
	if _, err := st.UpdateCaseProfile(actors.foreign, foreignID, foreign); err != nil {
		t.Fatalf("same number must remain available in another tenant: %v", err)
	}
	before = workbenchBoundaryState(t, st, actors.owner)
	if len(before.Profiles) != 2 {
		t.Fatalf("tenant-local number allocation lost a profile: %+v", before.Profiles)
	}

	for _, tc := range []struct {
		name   string
		actor  accounts.User
		change func(*CaseProfileInput)
		status int
		code   string
	}{
		{"stale create", actors.owner, func(in *CaseProfileInput) { in.ExpectedVersion = 0; in.Customer = "覆盖旧客户" }, 409, "conflict"},
		{"future version", actors.owner, func(in *CaseProfileInput) { in.ExpectedVersion = 9 }, 409, "conflict"},
		{"nonmember owner", actors.owner, func(in *CaseProfileInput) { in.OwnerID = actors.clerk.ID }, 422, "invalid"},
		{"disabled owner", actors.owner, func(in *CaseProfileInput) { in.OwnerID = actors.disabled.ID }, 422, "invalid"},
		{"foreign owner", actors.owner, func(in *CaseProfileInput) { in.OwnerID = actors.foreign.ID }, 422, "invalid"},
		{"reader cannot manage", actors.reviewer, func(in *CaseProfileInput) {}, 403, "forbidden"},
		{"nonmember cannot read", actors.clerk, func(in *CaseProfileInput) {}, 404, "not_found"},
		{"invalid due time", actors.owner, func(in *CaseProfileInput) { in.DueAt = new("next week") }, 422, "invalid"},
		{"negative version", actors.owner, func(in *CaseProfileInput) { in.ExpectedVersion = -1 }, 422, "invalid"},
		{"missing customer", actors.owner, func(in *CaseProfileInput) { in.Customer = " " }, 422, "invalid"},
		{"oversized number", actors.owner, func(in *CaseProfileInput) { in.Number = strings.Repeat("案", 65) }, 422, "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := input
			candidate.ExpectedVersion = 1
			tc.change(&candidate)
			_, err := st.UpdateCaseProfile(tc.actor, caseID, candidate)
			workbenchBoundaryFault(t, err, tc.status, tc.code)
			workbenchBoundaryUnchanged(t, st, actors.owner, before)
		})
	}
	missing := input
	missing.OwnerID, missing.ExpectedVersion = actors.otherOrg.ID, 1
	_, err = st.UpdateCaseProfile(actors.otherOrg, otherID, missing)
	workbenchBoundaryFault(t, err, 409, "conflict")
	workbenchBoundaryUnchanged(t, st, actors.owner, before)

	input.ExpectedVersion, input.Customer, input.DueAt = 1, "变更后的采购方", new(" \t ")
	updated, err := st.UpdateCaseProfile(actors.owner, caseID, input)
	if err != nil {
		t.Fatal(err)
	}
	loaded := workbenchBoundaryState(t, st, actors.owner)
	if updated.Version != 2 || updated.DueAt != nil || len(loaded.Profiles) != 2 ||
		!reflect.DeepEqual(loaded.Profiles[0].Profile, updated) || loaded.Profiles[0].Profile.Customer != "变更后的采购方" {
		t.Fatalf("successful versioned profile update not persisted: %+v", loaded.Profiles)
	}
}

func TestWorkbenchTaskAuthorizationReferencesAndOptimisticUpdates(t *testing.T) {
	st, _ := openExecutionStore(t)
	actors := workbenchBoundaryDirectory(t)
	caseID := workbenchBoundaryCase(t, st, actors.owner, "任务归属案件")
	otherID := workbenchBoundaryCase(t, st, actors.owner, "其他任务案件")
	for _, member := range []accounts.User{actors.reviewer, actors.viewer} {
		if err := st.AddMember(actors.owner, caseID, member.ID); err != nil {
			t.Fatal(err)
		}
	}
	workbenchBoundaryRun(t, st, actors.owner, caseID, "task-run", "completed", "2026-10-01T00:00:00Z",
		Attempt{ID: "task-attempt", Ordinal: 1, State: "completed"})
	workbenchBoundaryRun(t, st, actors.owner, otherID, "other-task-run", "completed", "2026-10-01T00:00:00Z",
		Attempt{ID: "other-task-attempt", Ordinal: 1, State: "completed"})
	workbenchBoundaryFinding(t, st, actors.owner, caseID, "task-run", "task-attempt", "task-finding", new("high"))
	workbenchBoundaryFinding(t, st, actors.owner, otherID, "other-task-run", "other-task-attempt", "foreign-case-finding", nil)
	input := WorkbenchTaskInput{Title: " 复核付款条款 ", Kind: " review ", AssigneeID: " " + actors.reviewer.ID + " ",
		Status: " open ", Priority: " high ", DueAt: new(" 2026-11-02T09:00:00+08:00 "), FindingID: new(" task-finding ")}
	created, err := st.CreateWorkbenchTask(actors.owner, " "+caseID+" ", input)
	if err != nil {
		t.Fatal(err)
	}
	if created.Title != "复核付款条款" || created.Kind != "review" || created.Status != "open" || created.Priority != "high" ||
		created.AssigneeID != actors.reviewer.ID || created.Version != 1 || created.CreatedBy == nil || *created.CreatedBy != actors.owner.ID ||
		created.DueAt == nil || *created.DueAt != "2026-11-02T01:00:00Z" || created.FindingID == nil || *created.FindingID != "task-finding" {
		t.Fatalf("task normalization or identity is incorrect: %+v", created)
	}
	before := workbenchBoundaryState(t, st, actors.owner)
	if len(before.Tasks) != 1 || !reflect.DeepEqual(before.Tasks[0].Task, created) {
		t.Fatalf("created task not persisted: %+v", before.Tasks)
	}
	for _, tc := range []struct {
		name   string
		actor  accounts.User
		change func(*WorkbenchTaskInput)
		status int
		code   string
	}{
		{"nonmember actor", actors.clerk, func(in *WorkbenchTaskInput) {}, 404, "not_found"},
		{"reviewer actor", actors.reviewer, func(in *WorkbenchTaskInput) {}, 403, "forbidden"},
		{"viewer actor", actors.viewer, func(in *WorkbenchTaskInput) {}, 403, "forbidden"},
		{"disabled actor", actors.disabled, func(in *WorkbenchTaskInput) {}, 401, "unauthenticated"},
		{"nonmember assignee", actors.owner, func(in *WorkbenchTaskInput) { in.AssigneeID = actors.clerk.ID }, 422, "invalid"},
		{"disabled assignee", actors.owner, func(in *WorkbenchTaskInput) { in.AssigneeID = actors.disabled.ID }, 422, "invalid"},
		{"foreign assignee", actors.owner, func(in *WorkbenchTaskInput) { in.AssigneeID = actors.foreign.ID }, 422, "invalid"},
		{"missing finding", actors.owner, func(in *WorkbenchTaskInput) { in.FindingID = new("missing-finding") }, 422, "invalid"},
		{"finding from other case", actors.owner, func(in *WorkbenchTaskInput) { in.FindingID = new("foreign-case-finding") }, 422, "invalid"},
		{"invalid title", actors.owner, func(in *WorkbenchTaskInput) { in.Title = " " }, 422, "invalid"},
		{"invalid kind", actors.owner, func(in *WorkbenchTaskInput) { in.Kind = "upload" }, 422, "invalid"},
		{"invalid status", actors.owner, func(in *WorkbenchTaskInput) { in.Status = "cancelled" }, 422, "invalid"},
		{"invalid priority", actors.owner, func(in *WorkbenchTaskInput) { in.Priority = "urgent" }, 422, "invalid"},
		{"invalid due time", actors.owner, func(in *WorkbenchTaskInput) { in.DueAt = new("tomorrow") }, 422, "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := input
			tc.change(&candidate)
			_, err := st.CreateWorkbenchTask(tc.actor, caseID, candidate)
			workbenchBoundaryFault(t, err, tc.status, tc.code)
			workbenchBoundaryUnchanged(t, st, actors.owner, before)
			candidate.ExpectedVersion = 1
			_, err = st.UpdateWorkbenchTask(tc.actor, caseID, created.ID, candidate)
			workbenchBoundaryFault(t, err, tc.status, tc.code)
			workbenchBoundaryUnchanged(t, st, actors.owner, before)
		})
	}
	input.ExpectedVersion = 1
	_, err = st.CreateWorkbenchTask(actors.owner, caseID, input)
	workbenchBoundaryFault(t, err, 422, "invalid")
	for _, tc := range []struct {
		caseID, taskID string
		version        int
		status         int
		code           string
	}{
		{caseID, created.ID, 0, 422, "invalid"},
		{caseID, " ", 1, 422, "invalid"},
		{caseID, "missing-task", 1, 404, "not_found"},
		{otherID, created.ID, 1, 404, "not_found"},
		{caseID, created.ID, 7, 409, "conflict"},
	} {
		candidate := input
		candidate.ExpectedVersion, candidate.Title = tc.version, "不得覆盖原任务"
		_, err := st.UpdateWorkbenchTask(actors.owner, tc.caseID, tc.taskID, candidate)
		workbenchBoundaryFault(t, err, tc.status, tc.code)
		workbenchBoundaryUnchanged(t, st, actors.owner, before)
	}
	for i, step := range []struct{ status, kind, priority string }{
		{"in_progress", "decision", "medium"}, {"completed", "remediation", "low"}, {"open", "general", "high"},
	} {
		input.ExpectedVersion, input.Status, input.Kind, input.Priority = i+1, step.status, step.kind, step.priority
		input.DueAt, input.FindingID = new(" "), new(" \t ")
		updated, err := st.UpdateWorkbenchTask(actors.owner, caseID, " "+created.ID+" ", input)
		if err != nil {
			t.Fatal(err)
		}
		loaded := workbenchBoundaryState(t, st, actors.owner)
		if len(loaded.Tasks) != 1 || !reflect.DeepEqual(loaded.Tasks[0].Task, updated) || updated.Version != i+2 ||
			updated.Status != step.status || updated.Kind != step.kind || updated.Priority != step.priority || updated.DueAt != nil || updated.FindingID != nil ||
			updated.CreatedAt != created.CreatedAt || updated.CreatedBy == nil || *updated.CreatedBy != actors.owner.ID {
			t.Fatalf("versioned task update lost fields or immutable provenance: %+v", loaded.Tasks)
		}
		stale := input
		stale.Title, stale.Status = "过期版本覆盖", "completed"
		_, err = st.UpdateWorkbenchTask(actors.owner, caseID, created.ID, stale)
		workbenchBoundaryFault(t, err, 409, "conflict")
		workbenchBoundaryUnchanged(t, st, actors.owner, loaded)
	}
}
