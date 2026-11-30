// File metadata (manifest mirror):
// Purpose: Covers business report HTML escaping and CSP, business-label contract, report projection, coverage notice, frozen report digest and exact object-identity comparison.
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
	"encoding/json"
	"os"
	"testing"
)

func TestBusinessReportHTMLEscapesFrozenJSONAndHasNoScriptPolicy(t *testing.T) {
	raw := []byte(`{"claim":"<script>alert(1)</script>"}`)
	htmlBytes, err := renderBusinessReportHTML("合同 <script>", raw)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(htmlBytes, []byte("<script>")) || !bytes.Contains(htmlBytes, []byte("&lt;script&gt;")) {
		t.Fatalf("report HTML did not escape untrusted content: %s", htmlBytes)
	}
	if !bytes.Contains(htmlBytes, []byte("default-src 'none'")) {
		t.Fatal("report HTML is missing its restrictive content policy")
	}
}

func TestBusinessLabelContract(t *testing.T) {
	data, err := os.ReadFile("../../web/src/domain/business-labels.contract.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Field, Value, Label string }
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, item := range cases {
		if got := reportLabel(item.Field, item.Value); got != item.Label {
			t.Errorf("%s %q = %q; want %q", item.Field, item.Value, got, item.Label)
		}
	}
}

func TestBusinessReportHTMLBusinessProjection(t *testing.T) {
	envelope := reportEnvelope{
		Case:        reportCase{Title: "示例合同", BusinessLine: "ENT（测试）", Scenario: "telecom_dedicated_line", ContractType: "service"},
		RunSnapshot: RunSnapshot{ReviewScope: &ReviewScopeIdentity{ID: "full_review"}},
		Evaluations: []ConstraintEval{{CapabilityID: "dedicated_line.minimum_bandwidth", Relation: "insufficient", Reason: "缺少采购文件"}},
		Findings:    []Finding{{Origin: "model", Claim: "供应商名称为甲方有限公司 <script>", Relation: "unknown", UnverifiedReason: "引用尚未核验"}},
		Decisions:   []Decision{{Action: "confirm_risk", ActorName: "李四", Reason: "已人工核对原文"}},
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	original := append([]byte(nil), raw...)
	page, err := renderBusinessReportHTML("示例合同", raw)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, original) {
		t.Fatal("render changed the machine JSON")
	}
	for _, want := range []string{"业务条线待核对 / 政企专线 / 服务合同", "完整审查", "最低保障带宽", "信息不足", "模型建议", "甲方有限公司", "尚未核验", "人工决定历史", "确认风险", "李四", "完整技术详情", "ENT（测试）"} {
		if !bytes.Contains(page, []byte(want)) {
			t.Errorf("HTML is missing %q: %s", want, page)
		}
	}
	if bytes.Contains(page, []byte("<script>")) {
		t.Fatal("HTML contains unescaped user text")
	}
	if !bytes.Contains(page, []byte("<details><summary>完整技术详情</summary>")) {
		t.Fatal("raw JSON is not behind a disclosure")
	}
	t.Logf("HTML_SAMPLE=%s", page)
}

func TestReportCoverageNoticeUsesSelectedAttempt(t *testing.T) {
	for _, test := range []struct {
		name, state string
		precheck    bool
		want        string
	}{
		{"complete full review", "completed", false, ""},
		{"partial full review", "partial", false, "部分完成。本次审查未完整覆盖。本报告仅记录本次执行已返回的规则检查、审查发现和人工决定。未返回的检查项和风险线索不在报告覆盖范围内，不能据此认定没有风险。"},
		{"limited precheck", "partial", true, "部分完成。仅核对主合同中可识别的付款比例；跨材料比对、正式制度审查及其他风险未执行。应补齐材料后发起完整审查，识别结果仍需人工核对。"},
	} {
		t.Run(test.name, func(t *testing.T) {
			attempt := Attempt{State: test.state}
			envelope := reportEnvelope{Attempt: attempt, CoverageNotice: reportCoverageNotice(attempt, test.precheck)}
			if envelope.CoverageNotice != test.want {
				t.Fatalf("coverage notice = %q, want %q", envelope.CoverageNotice, test.want)
			}
			raw, err := json.Marshal(envelope)
			if err != nil {
				t.Fatal(err)
			}
			html, err := renderBusinessReportHTML("审查报告", raw)
			if err != nil {
				t.Fatal(err)
			}
			if test.want == "" {
				if bytes.Contains(raw, []byte(`"coverage_notice"`)) || bytes.Contains(html, []byte("部分完成")) {
					t.Fatal("completed review has a partial-coverage warning")
				}
			} else if !bytes.Contains(raw, []byte(`"coverage_notice":"`+test.want+`"`)) ||
				!bytes.Contains(html, []byte("<p>"+test.want+"</p>")) {
				t.Fatal("coverage notice must appear in JSON and visibly in HTML")
			}
		})
	}
}

func TestFrozenReportDigestCoversJSONAndHTMLBytes(t *testing.T) {
	jsonBytes := []byte(`{"attempt":"attempt-a"}`)
	htmlBytes := []byte("<p>attempt-a</p>")
	base := reportDigest(jsonBytes, htmlBytes)
	if base == "" || base != reportDigest(jsonBytes, htmlBytes) {
		t.Fatal("report digest was empty or nondeterministic")
	}
	if base == reportDigest([]byte(`{"attempt":"attempt-b"}`), htmlBytes) {
		t.Fatal("JSON changes did not change report digest")
	}
	if base == reportDigest(jsonBytes, []byte("<p>attempt-b</p>")) {
		t.Fatal("HTML changes did not change report digest")
	}
}

func TestFrozenLegalReportProjectionIsOptionalAndIntegrityBound(t *testing.T) {
	legacy := RunSnapshot{RunID: "run-legacy"}
	projection, err := frozenLegalReportProjection(legacy, "run-legacy", "")
	if err != nil || projection != nil {
		t.Fatalf("legacy report gained a synthetic legal projection: projection=%+v err=%v", projection, err)
	}
	raw, err := json.Marshal(reportEnvelope{SchemaVersion: businessReportSchema, RunSnapshot: legacy})
	if err != nil || bytes.Contains(raw, []byte(`"legal_review"`)) {
		t.Fatalf("legacy envelope serialized an AUTH03 field: %s err=%v", raw, err)
	}

	knowledge, err := sealKnowledgeSnapshot(legalReviewSnapshotFixture("2026-10-31T01:00:00Z", "acceptance_time", "", frozenLegalAuthorityFixture()))
	if err != nil {
		t.Fatal(err)
	}
	projection, err = frozenLegalReportProjection(RunSnapshot{RunID: "run-auth03", GovernedKnowledge: &knowledge}, "run-auth03", "attempt-auth03")
	if err != nil || projection == nil || projection.RunID != "run-auth03" || projection.AttemptID != "attempt-auth03" || projection.EvidenceCutoffAt != knowledge.EvidenceCutoffAt || len(projection.Authorities) != 1 ||
		projection.Authorities[0].CitationID == "" || projection.Authorities[0].Article == nil || projection.Authorities[0].Article.CanonicalBody != knowledge.LegalAuthorities[0].Article.CanonicalBody {
		t.Fatalf("report projection did not preserve the exact frozen legal authority: projection=%+v err=%v", projection, err)
	}
	tampered := knowledge
	tampered.LegalAuthorities = append([]FrozenLegalAuthority(nil), knowledge.LegalAuthorities...)
	tampered.LegalAuthorities[0].Outcome = "not_applicable"
	if _, err := frozenLegalReportProjection(RunSnapshot{RunID: "run-auth03", GovernedKnowledge: &tampered}, "run-auth03", "attempt-auth03"); err == nil {
		t.Fatal("report accepted a tampered frozen legal projection")
	}
}

func TestObjectIdentityComparisonRequiresExactUniqueRefs(t *testing.T) {
	if !sameStringSet([]string{"LINE-001"}, []string{"LINE-001"}) {
		t.Fatal("identical object identity did not compare")
	}
	if sameStringSet([]string{"LINE-001"}, []string{"LINE-002"}) ||
		sameStringSet([]string{"LINE-001", "LINE-001"}, []string{"LINE-001", "LINE-001"}) ||
		sameStringSet(nil, nil) {
		t.Fatal("different, duplicate, or missing object identity compared as equal")
	}
}

func TestBusinessReportHTMLEscapesTitleAndFrozenJSON(t *testing.T) {
	content := []byte(`{"claim":"</pre><script>alert(1)</script>"}`)
	page, err := renderBusinessReportHTML(`<script>alert(1)</script>`, content)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(page, []byte("<script>")) || bytes.Contains(page, []byte("</pre><script>")) {
		t.Fatalf("report HTML contains executable input: %s", page)
	}
	if !bytes.Contains(page, []byte("&lt;script&gt;")) {
		t.Fatalf("report HTML did not preserve the escaped content: %s", page)
	}
}
