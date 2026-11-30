// File metadata (manifest mirror):
// Purpose: Workbench boundary tests for case relations and frozen mutations: both relation endpoints must be visible to the actor, reverse duplicates are rejected, and read-only or archived cases reject profile, task and relation mutations while remaining readable.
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
	"reflect"
	"testing"

	"contractaudit/internal/accounts"
)

func TestWorkbenchRelationsRequireBothVisibleEndpointsAndRejectReverseDuplicates(t *testing.T) {
	st, _ := openExecutionStore(t)
	actors := workbenchBoundaryDirectory(t)
	left := workbenchBoundaryCase(t, st, actors.owner, "关联起点")
	right := workbenchBoundaryCase(t, st, actors.owner, "关联终点")
	private := workbenchBoundaryCase(t, st, actors.clerk, "不可见案件")
	foreign := workbenchBoundaryCase(t, st, actors.foreign, "跨租户案件")
	before := workbenchBoundaryState(t, st, actors.owner)
	for _, tc := range []struct {
		name   string
		actor  accounts.User
		source string
		input  CaseRelationInput
		status int
		code   string
	}{
		{"unauthorized source", actors.clerk, left, CaseRelationInput{RelatedCaseID: private, Reason: "同一项目"}, 404, "not_found"},
		{"unauthorized target", actors.owner, left, CaseRelationInput{RelatedCaseID: private, Reason: "同一项目"}, 404, "not_found"},
		{"foreign target", actors.owner, left, CaseRelationInput{RelatedCaseID: foreign, Reason: "跨租户项目"}, 404, "not_found"},
		{"foreign source", actors.owner, foreign, CaseRelationInput{RelatedCaseID: left, Reason: "跨租户项目"}, 404, "not_found"},
		{"reader cannot manage", actors.viewer, left, CaseRelationInput{RelatedCaseID: right, Reason: "同一项目"}, 403, "forbidden"},
		{"self relation", actors.owner, left, CaseRelationInput{RelatedCaseID: left, Reason: "自关联"}, 422, "invalid"},
		{"blank reason", actors.owner, left, CaseRelationInput{RelatedCaseID: right, Reason: " "}, 422, "invalid"},
		{"missing target", actors.owner, left, CaseRelationInput{RelatedCaseID: "missing-case", Reason: "同一项目"}, 404, "not_found"},
		{"disabled actor", actors.disabled, left, CaseRelationInput{RelatedCaseID: right, Reason: "同一项目"}, 401, "unauthenticated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := st.CreateCaseRelation(tc.actor, tc.source, tc.input)
			workbenchBoundaryFault(t, err, tc.status, tc.code)
			workbenchBoundaryUnchanged(t, st, actors.owner, before)
		})
	}
	relation, err := st.CreateCaseRelation(actors.owner, " "+left+" ", CaseRelationInput{RelatedCaseID: " " + right + " ", Reason: " 同一采购项目 "})
	if err != nil {
		t.Fatal(err)
	}
	before = workbenchBoundaryState(t, st, actors.owner)
	if len(before.Relations) != 1 || !reflect.DeepEqual(before.Relations[0].Relation, relation) ||
		relation.CaseID != left || relation.RelatedCaseID != right || relation.Reason != "同一采购项目" || relation.CreatedBy != actors.owner.ID {
		t.Fatalf("relation was not persisted with both endpoints: %+v", before.Relations)
	}
	for _, pair := range [][2]string{{left, right}, {right, left}} {
		_, err := st.CreateCaseRelation(actors.owner, pair[0], CaseRelationInput{RelatedCaseID: pair[1], Reason: "重复项目"})
		workbenchBoundaryFault(t, err, 409, "conflict")
		workbenchBoundaryUnchanged(t, st, actors.owner, before)
	}
	for _, tc := range []struct {
		actor  accounts.User
		source string
		id     string
		status int
		code   string
	}{
		{actors.owner, right, relation.ID, 404, "not_found"},
		{actors.owner, left, "missing-relation", 404, "not_found"},
		{actors.owner, left, " ", 422, "invalid"},
		{actors.owner, " ", relation.ID, 422, "invalid"},
		{actors.clerk, left, relation.ID, 404, "not_found"},
		{actors.viewer, left, relation.ID, 403, "forbidden"},
		{actors.disabled, left, relation.ID, 401, "unauthenticated"},
	} {
		err := st.DeleteCaseRelation(tc.actor, tc.source, tc.id)
		workbenchBoundaryFault(t, err, tc.status, tc.code)
		workbenchBoundaryUnchanged(t, st, actors.owner, before)
	}

	workbenchBoundaryGrant(t, actors.clerk.ID, left)
	clerkView, err := st.WorkbenchSnapshot(context.Background(), actors.clerk, "week", WorkbenchModel{})
	if err != nil {
		t.Fatal(err)
	}
	if len(clerkView.Relations) != 0 {
		t.Fatalf("relation disclosed an unreadable target: %+v", clerkView.Relations)
	}
	err = st.DeleteCaseRelation(actors.clerk, left, relation.ID)
	workbenchBoundaryFault(t, err, 404, "not_found")
	workbenchBoundaryUnchanged(t, st, actors.owner, before)
	workbenchBoundaryGrant(t, actors.clerk.ID, right)
	clerkView, err = st.WorkbenchSnapshot(context.Background(), actors.clerk, "week", WorkbenchModel{})
	if err != nil || len(clerkView.Relations) != 1 || clerkView.Relations[0].ID != relation.ID {
		t.Fatalf("authorized relation not projected: relations=%+v err=%v", clerkView.Relations, err)
	}
	if err := st.DeleteCaseRelation(actors.clerk, " "+left+" ", " "+relation.ID+" "); err != nil {
		t.Fatal(err)
	}
	after := workbenchBoundaryState(t, st, actors.owner)
	if len(after.Relations) != 0 || len(after.WorkbenchAudit) != len(before.WorkbenchAudit)+1 ||
		after.WorkbenchAudit[len(after.WorkbenchAudit)-1].Item.Action != "case.relation.deleted" {
		t.Fatalf("authorized deletion did not remove exactly the relation and record its audit: %+v", after.Relations)
	}
	_, err = st.CreateCaseRelation(actors.owner, right, CaseRelationInput{RelatedCaseID: left, Reason: "删除后重新关联"})
	if err != nil {
		t.Fatalf("deleted pair remained reserved: %v", err)
	}
	if loaded := workbenchBoundaryState(t, st, actors.owner); len(loaded.Relations) != 1 || loaded.Relations[0].Relation.CaseID != right {
		t.Fatalf("reverse recreation not persisted: %+v", loaded.Relations)
	}
}

func TestWorkbenchMutationsPreserveStateWhenReadOnlyOrArchived(t *testing.T) {
	st, owner := openExecutionStore(t)
	caseID := workbenchBoundaryCase(t, st, owner, "冻结工作台案件")
	relatedID := workbenchBoundaryCase(t, st, owner, "冻结关联案件")
	profileInput := CaseProfileInput{Number: "WB-FROZEN", Customer: "采购方", Supplier: "服务商", ContractCategory: "服务", OwnerID: owner.ID}
	if _, err := st.UpdateCaseProfile(owner, caseID, profileInput); err != nil {
		t.Fatal(err)
	}
	taskInput := WorkbenchTaskInput{Title: "待处理任务", Kind: "general", AssigneeID: owner.ID, Status: "open", Priority: "medium"}
	task, err := st.CreateWorkbenchTask(owner, caseID, taskInput)
	if err != nil {
		t.Fatal(err)
	}
	relation, err := st.CreateCaseRelation(owner, caseID, CaseRelationInput{RelatedCaseID: relatedID, Reason: "同一项目"})
	if err != nil {
		t.Fatal(err)
	}
	profileInput.ExpectedVersion, profileInput.Customer = 1, "冻结后不得更新"
	updateInput := taskInput
	updateInput.ExpectedVersion, updateInput.Status = 1, "completed"
	operations := []struct {
		name string
		run  func() error
	}{
		{"profile", func() error { _, err := st.UpdateCaseProfile(owner, caseID, profileInput); return err }},
		{"task create", func() error { _, err := st.CreateWorkbenchTask(owner, caseID, taskInput); return err }},
		{"task update", func() error { _, err := st.UpdateWorkbenchTask(owner, caseID, task.ID, updateInput); return err }},
		{"relation create", func() error {
			_, err := st.CreateCaseRelation(owner, caseID, CaseRelationInput{RelatedCaseID: relatedID, Reason: "冻结后关联"})
			return err
		}},
		{"relation delete", func() error { return st.DeleteCaseRelation(owner, caseID, relation.ID) }},
	}
	before := workbenchBoundaryState(t, st, owner)
	st.UseReadOnly(true)
	for _, operation := range operations {
		t.Run("read only/"+operation.name, func(t *testing.T) {
			workbenchBoundaryFault(t, operation.run(), 503, "read_only")
			workbenchBoundaryUnchanged(t, st, owner, before)
		})
	}
	st.UseReadOnly(false)
	if _, err := st.pool.Exec(context.Background(), `UPDATE cases SET business_status=$2, archived_at=$3, entity_version=entity_version+1 WHERE id=$1`,
		caseID, "archived", "2026-10-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	before = workbenchBoundaryState(t, st, owner)
	for _, operation := range operations {
		t.Run("archived/"+operation.name, func(t *testing.T) {
			workbenchBoundaryFault(t, operation.run(), 409, "conflict")
			workbenchBoundaryUnchanged(t, st, owner, before)
		})
	}
	snapshot, err := st.WorkbenchSnapshot(context.Background(), owner, "month", WorkbenchModel{})
	if err != nil || len(snapshot.Profiles) != 1 || len(snapshot.Tasks) != 1 || len(snapshot.Relations) != 1 || snapshot.Tasks[0].Status != "open" {
		t.Fatalf("frozen business data must remain readable: snapshot=%+v err=%v", snapshot, err)
	}
}
