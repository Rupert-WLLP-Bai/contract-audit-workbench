// File metadata (manifest mirror):
// Purpose: Workbench boundary test for the knowledge version family: immutable and idempotent version history, tenant scoping across organizations, exact version reads, validation of inputs and read-only behavior.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"contractaudit/internal/accounts"
)

func TestWorkbenchKnowledgeVersionsAreImmutableIdempotentAndTenantScoped(t *testing.T) {
	st, _ := openExecutionStore(t)
	actors := workbenchBoundaryDirectory(t)
	older := Knowledge{ID: "shared-policy", Title: "旧制度", Version: "99.0", Body: "旧版本保留原始内容。",
		SourceType: "reference", CreatedBy: actors.owner.ID, CreatedAt: "2020-01-01T00:00:00.000Z"}
	body, err := json.Marshal(older)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(context.Background(), `INSERT INTO business_knowledge (tenant_id,org_id,id,version,source_type,record_json) VALUES ($1,$2,$3,$4,$5,$6)`,
		actors.owner.TenantID, actors.owner.OrgID, older.ID, older.Version, older.SourceType, body); err != nil {
		t.Fatal(err)
	}
	var legacyBytes string
	if err := st.pool.QueryRow(context.Background(), `SELECT record_json::text FROM business_knowledge WHERE tenant_id=$1 AND id=$2 AND version=$3`,
		actors.owner.TenantID, older.ID, older.Version).Scan(&legacyBytes); err != nil {
		t.Fatal(err)
	}
	input := KnowledgeInput{ID: " shared-policy ", Title: " 当前制度 ", Version: " 2.0 ", Body: "应保留采购审批依据。",
		SourceType: "synthetic_policy", EffectiveAt: new(" 2026-11-01T08:00:00+08:00 ")}
	created, err := st.CreateKnowledge(actors.owner, input)
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "shared-policy" || created.Title != "当前制度" || created.Version != "2.0" ||
		created.VersionID != "6661823983d620b839dcde99484faf9adc49f445d2fd822f03457568355e911e" ||
		created.EffectiveAt == nil || *created.EffectiveAt != "2026-11-01T00:00:00Z" || created.CreatedBy != actors.owner.ID {
		t.Fatalf("knowledge normalization or provenance incorrect: %+v", created)
	}
	before := workbenchBoundaryState(t, st, actors.owner)
	if len(before.Knowledge) != 2 || !reflect.DeepEqual(before.Knowledge[0].Item, older) || !reflect.DeepEqual(before.Knowledge[1].Item, created.Knowledge) {
		t.Fatalf("creating a version rewrote or lost history: %+v", before.Knowledge)
	}
	idempotent := input
	idempotent.EffectiveAt = new("2026-11-01T00:00:00Z")
	duplicate, err := st.CreateKnowledge(actors.otherOrg, idempotent)
	if err != nil || !reflect.DeepEqual(duplicate, created) {
		t.Fatalf("identical content from another author must return the original version: got=%+v err=%v", duplicate, err)
	}
	workbenchBoundaryUnchanged(t, st, actors.owner, before)
	olderID := "ec6b8e8fbe8559aee0352f8d2fcf6560a763d971aaaebffc6550a28b5a2e5480"
	olderView, err := st.GetKnowledgeVersion(actors.otherOrg, older.ID, olderID)
	if err != nil || olderView.VersionID != olderID || !reflect.DeepEqual(olderView.Knowledge, older) {
		t.Fatalf("exact older version not returned across the tenant: got=%+v err=%v", olderView, err)
	}
	newerView, err := st.GetKnowledgeVersion(actors.owner, created.ID, created.VersionID)
	if err != nil || !reflect.DeepEqual(newerView, created) {
		t.Fatalf("exact newer version not returned: got=%+v err=%v", newerView, err)
	}
	olderInput := KnowledgeInput{ID: older.ID, Title: older.Title, Version: older.Version, Body: older.Body, SourceType: older.SourceType}
	olderDuplicate, err := st.CreateKnowledge(actors.owner, olderInput)
	if err != nil || !reflect.DeepEqual(olderDuplicate, olderView) {
		t.Fatalf("duplicate of an older version returned the wrong version: got=%+v err=%v", olderDuplicate, err)
	}
	workbenchBoundaryUnchanged(t, st, actors.owner, before)
	for _, invalid := range []string{"", "not-a-version-id", strings.ToUpper(created.VersionID), strings.Repeat("0", 64)} {
		_, err := st.GetKnowledgeVersion(actors.owner, created.ID, invalid)
		workbenchBoundaryFault(t, err, 404, "not_found")
	}
	_, err = st.GetKnowledgeVersion(actors.owner, "other-policy", created.VersionID)
	workbenchBoundaryFault(t, err, 404, "not_found")
	_, err = st.GetKnowledgeVersion(actors.disabled, created.ID, created.VersionID)
	workbenchBoundaryFault(t, err, 401, "unauthenticated")
	for _, mutate := range []func(*KnowledgeInput){
		func(in *KnowledgeInput) { in.Title = "不同标题" },
		func(in *KnowledgeInput) { in.Body = "不得覆盖历史正文。" },
		func(in *KnowledgeInput) { in.SourceType = "reference" },
		func(in *KnowledgeInput) { in.EffectiveAt = nil },
	} {
		candidate := input
		mutate(&candidate)
		_, err := st.CreateKnowledge(actors.otherOrg, candidate)
		workbenchBoundaryFault(t, err, 409, "conflict")
		workbenchBoundaryUnchanged(t, st, actors.owner, before)
	}
	latest, err := st.GetKnowledge(actors.otherOrg, " shared-policy ")
	if err != nil || !reflect.DeepEqual(latest, created) {
		t.Fatalf("latest knowledge must follow creation time across tenant organizations, not lexical version: got=%+v err=%v", latest, err)
	}
	_, err = st.GetKnowledge(actors.foreign, created.ID)
	workbenchBoundaryFault(t, err, 404, "not_found")
	foreign := input
	foreign.Body = "另一租户独立的审批制度。"
	foreignKnowledge, err := st.CreateKnowledge(actors.foreign, foreign)
	if err != nil {
		t.Fatalf("another tenant cannot use its own ID and version: %v", err)
	}
	if foreignKnowledge.VersionID == created.VersionID {
		t.Fatal("the same knowledge ID and display version shared an identity across tenants")
	}
	_, err = st.GetKnowledgeVersion(actors.foreign, created.ID, created.VersionID)
	workbenchBoundaryFault(t, err, 404, "not_found")
	_, err = st.GetKnowledgeVersion(actors.owner, created.ID, foreignKnowledge.VersionID)
	workbenchBoundaryFault(t, err, 404, "not_found")
	foreignExact, err := st.GetKnowledgeVersion(actors.foreign, foreignKnowledge.ID, foreignKnowledge.VersionID)
	if err != nil || !reflect.DeepEqual(foreignExact, foreignKnowledge) {
		t.Fatalf("foreign tenant could not read its own version: got=%+v err=%v", foreignExact, err)
	}
	forged := actors.owner
	forged.TenantID = actors.foreign.TenantID
	_, err = st.GetKnowledgeVersion(forged, created.ID, foreignKnowledge.VersionID)
	workbenchBoundaryFault(t, err, 401, "unauthenticated")
	for _, actor := range []accounts.User{actors.owner, actors.otherOrg, actors.foreign} {
		got, err := st.GetKnowledge(actor, created.ID)
		want := created
		if actor.ID == actors.foreign.ID {
			want = foreignKnowledge
		}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("tenant knowledge selection leaked another tenant: actor=%s got=%+v err=%v", actor.ID, got, err)
		}
		snapshot, err := st.WorkbenchSnapshot(context.Background(), actor, "week", WorkbenchModel{}, true)
		if err != nil {
			t.Fatal(err)
		}
		if actor.ID == actors.foreign.ID {
			if len(snapshot.Knowledge) != 1 || !reflect.DeepEqual(snapshot.Knowledge[0], foreignKnowledge) {
				t.Fatalf("foreign tenant snapshot leaked knowledge: %+v", snapshot.Knowledge)
			}
		} else if len(snapshot.Knowledge) != 2 || !reflect.DeepEqual(snapshot.Knowledge[0], created) || !reflect.DeepEqual(snapshot.Knowledge[1], olderView) {
			t.Fatalf("knowledge history is not scoped and ordered by creation time: %+v", snapshot.Knowledge)
		}
	}
	before = workbenchBoundaryState(t, st, actors.owner)
	_, err = st.GetKnowledge(actors.owner, " \t ")
	workbenchBoundaryFault(t, err, 422, "invalid")
	_, err = st.GetKnowledge(actors.owner, "absent-policy")
	workbenchBoundaryFault(t, err, 404, "not_found")
	_, err = st.GetKnowledge(actors.disabled, created.ID)
	workbenchBoundaryFault(t, err, 401, "unauthenticated")
	_, err = st.CreateKnowledge(actors.viewer, input)
	workbenchBoundaryFault(t, err, 403, "forbidden")
	_, err = st.CreateKnowledge(actors.disabled, input)
	workbenchBoundaryFault(t, err, 401, "unauthenticated")
	for _, mutate := range []func(*KnowledgeInput){
		func(in *KnowledgeInput) { in.ID = "policy/path" },
		func(in *KnowledgeInput) { in.Version = "two words" },
		func(in *KnowledgeInput) { in.Title = " " },
		func(in *KnowledgeInput) { in.Body = " \n " },
		func(in *KnowledgeInput) { in.SourceType = "untrusted" },
		func(in *KnowledgeInput) { in.EffectiveAt = new("tomorrow") },
	} {
		candidate := input
		mutate(&candidate)
		_, err := st.CreateKnowledge(actors.owner, candidate)
		workbenchBoundaryFault(t, err, 422, "invalid")
		workbenchBoundaryUnchanged(t, st, actors.owner, before)
	}
	st.UseReadOnly(true)
	_, err = st.CreateKnowledge(actors.owner, input)
	workbenchBoundaryFault(t, err, 503, "read_only")
	workbenchBoundaryUnchanged(t, st, actors.owner, before)
	if got, err := st.GetKnowledge(actors.owner, created.ID); err != nil || !reflect.DeepEqual(got, created) {
		t.Fatalf("read-only mode prevented reading immutable knowledge: got=%+v err=%v", got, err)
	}
	st.UseReadOnly(false)
	generated := input
	generated.ID, generated.EffectiveAt = " ", new(" \t ")
	auto, err := st.CreateKnowledge(actors.owner, generated)
	if err != nil || !strings.HasPrefix(auto.ID, "knowledge_") || auto.EffectiveAt != nil {
		t.Fatalf("auto ID or absent effective date not normalized: got=%+v err=%v", auto, err)
	}
	if got, err := st.GetKnowledge(actors.owner, auto.ID); err != nil || !reflect.DeepEqual(got, auto) {
		t.Fatalf("generated knowledge ID did not address persisted content: got=%+v err=%v", got, err)
	}
	var preservedBytes string
	if err := st.pool.QueryRow(context.Background(), `SELECT record_json::text FROM business_knowledge WHERE tenant_id=$1 AND id=$2 AND version=$3`,
		actors.owner.TenantID, older.ID, older.Version).Scan(&preservedBytes); err != nil {
		t.Fatal(err)
	}
	if preservedBytes != legacyBytes || strings.Contains(preservedBytes, `"version_id"`) {
		t.Fatalf("legacy knowledge JSON changed: before=%s after=%s", legacyBytes, preservedBytes)
	}
}
