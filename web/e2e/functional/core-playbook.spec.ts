// File metadata (manifest mirror):
// Purpose: Exercises governed playbook adoption and withdrawal with frozen policy references and review outcomes.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

import { request } from "playwright/test";
import { createHash, randomUUID } from "node:crypto";
import {
  test,
  expect,
  apiURL,
  webURL,
  body,
  login,
  uiLogin,
  createCase,
  upload,
  parseDocument,
  waitWorkspace,
  coreCommandHeaders,
  record,
  rows,
  fixture,
  evaluation,
  operations,
  type APIRequestContext,
} from "./helpers";
import { parseRulePackDetail, type RulePackDetail } from "../../src/api/rulepacks";
import {
  parseKnowledgeVersion,
  type KnowledgeContent,
  type KnowledgeVersion,
} from "../../src/api/governed-knowledge";
import {
  parseAcceptedReview,
  parseGenerationRecord,
  parseReviewDiagnostics,
} from "../../src/api/parse";
import { publishPack, createPolicy, advancePolicy } from "./governed-policy";
import { paths } from "../../src/api/paths";

const ENT = { business_line: "ENT", scenario: "telecom_dedicated_line", contract_type: "service" };

async function adminPost(api: APIRequestContext, path: string, data: unknown, expected: number) {
  return body(
    await api.post(`${apiURL}${path}`, {
      headers: { ...(await coreCommandHeaders(api, "admin")), "Idempotency-Key": randomUUID() },
      data,
    }),
    expected,
  );
}

async function publishKnowledge(
  api: APIRequestContext,
  content: KnowledgeContent,
): Promise<KnowledgeVersion> {
  let current = parseKnowledgeVersion(
    await adminPost(api, "/api/admin/governed-knowledge", { content }, 201),
  );
  for (const action of ["submit", "validate", "approve", "publish"]) {
    current = await knowledgeCommand(api, current, action);
  }
  expect(current.status).toBe("published");
  expect(current.active).toBe(true);
  return current;
}

async function knowledgeCommand(api: APIRequestContext, version: KnowledgeVersion, action: string) {
  return parseKnowledgeVersion(
    await adminPost(
      api,
      `/api/admin/governed-knowledge/${encodeURIComponent(version.ref.knowledge_id)}/versions/${encodeURIComponent(version.ref.version_id)}/commands`,
      {
        action,
        expected_revision: version.revision,
        expected_content_sha256: version.ref.content_sha256,
        expected_pointer_revision: version.pointer_revision,
        reason: "合成验收，核对版本和适用范围",
        cross_case_reviewed: true,
      },
      200,
    ),
  );
}

test(
  "governed playbook is adopted and frozen across withdrawal @core-live @core-playbook",
  operations(
    "createSession",
    "createCase",
    "generateDraft",
    "uploadDocument",
    "reparseDocument",
    "createRulePack",
    "validateRulePackVersion",
    "approveRulePackVersion",
    "publishRulePackVersion",
    "disableRulePackVersion",
    "createGovernedKnowledge",
    "governedKnowledgeCommand",
    "listCasePlaybooks",
    "startReview",
    "getWorkspace",
    "getReviewDiagnostics",
    "getOriginal",
  ),
  async ({ page }) => {
    test.setTimeout(240_000);
    const admin = await request.newContext();
    let pack: RulePackDetail | undefined;
    const published: KnowledgeVersion[] = [];
    try {
      const { actor } = await login(admin, undefined, undefined, "admin");
      await uiLogin(page);
      const client = page.request;
      const caseID = await createCase(client, "合成手册审查", true);
      const dataset = record(
        JSON.parse((await fixture("testdata/telecom-c1b-v1.json")).toString("utf8")),
      );
      const scenario = rows(dataset.scenarios).find((item) => item.id === "compatible");
      if (!scenario || typeof dataset.template_id !== "string")
        throw new Error("Missing compatible telecom fixture");
      const generation = parseGenerationRecord(
        await body(
          await client.post(`${apiURL}/api/cases/${caseID}/generations`, {
            headers: { ...(await coreCommandHeaders(client)), "Idempotency-Key": randomUUID() },
            data: { template_id: dataset.template_id, fields: record(scenario.fields) },
          }),
          201,
        ),
      );
      const documentID = generation.document_id;
      await parseDocument(client, caseID, documentID);
      let evidenceDocumentID = "";
      let evidenceText = "";
      for (const material of rows(scenario.materials)) {
        if (
          typeof material.role !== "string" ||
          typeof material.filename !== "string" ||
          typeof material.text !== "string"
        )
          throw new Error("Invalid synthetic material");
        const id = await upload(client, caseID, material.role, material.filename, material.text);
        await parseDocument(client, caseID, id);
        if (material.role === "procurement") {
          evidenceDocumentID = id;
          evidenceText = material.text;
        }
      }
      expect(evidenceDocumentID).not.toBe("");
      const originalPath = `${apiURL}/api/cases/${caseID}/documents/${evidenceDocumentID}/original`;
      const beforeOriginal = await client.get(originalPath);
      expect(beforeOriginal.status()).toBe(200);
      const beforeBytes = await beforeOriginal.body();
      expect(beforeBytes.toString("utf8")).toBe(evidenceText);
      const originalHash = createHash("sha256").update(beforeBytes).digest("hex");
      const suffix = randomUUID().replaceAll("-", "");
      const packID = `core-pack-${suffix}`;
      const authorityID = `core-policy-${suffix}`;
      pack = await publishPack(admin, packID, authorityID, actor.tenant_id, Date.now());
      expect(pack.pack.is_active).toBe(true);
      const draftPolicy = await createPolicy(admin, pack, authorityID, `合成制度 ${suffix}`);
      const policy = await advancePolicy(
        admin,
        draftPolicy,
        ["submit", "validate", "approve", "publish"],
        `core-${suffix}`,
      );
      published.push(policy);
      const text = "合同相对方：{{party}}。";
      const templateContent: KnowledgeContent = {
        knowledge_id: `core-template-${suffix}`,
        version: "1",
        kind: "template",
        title: "合成正文范本",
        body: text,
        summary: "合成范本",
        source_type: "reference",
        source_reference: "合成来源",
        scope: ENT,
        valid_from: "2020-01-01T00:00:00Z",
        valid_until: "2100-01-01T00:00:00Z",
        applicability: null,
        exclusions: null,
        binding: {
          pack_id: "",
          pack_version: "",
          pack_content_hash: "",
          pack_snapshot_digest: "",
          compiler_ref: "",
          rule_ids: null,
          source_spans: null,
          candidate_diff: "",
          validation_evidence: "",
        },
        template: {
          body: text,
          fields: [{ key: "party", label: "相对方", type: "string", required: true }],
        },
      };
      const template = await publishKnowledge(admin, templateContent);
      published.push(template);
      const title = `合成审查手册 ${suffix}`;
      const playbookContent: KnowledgeContent = {
        ...policy.content,
        knowledge_id: `core-playbook-${suffix}`,
        title,
      };
      playbookContent.kind = "playbook";
      playbookContent.scope = { ...ENT, org_id: actor.org_id, case_id: caseID };
      playbookContent.playbook = {
        template: {
          template_id: template.ref.knowledge_id,
          template_version: template.ref.version_id,
          template_digest: template.ref.content_sha256,
        },
        clauses: [
          {
            rule_id: "ENT-TECH-BW-001",
            standard_clause: "带宽不低于100 Mbit/s",
            acceptable_deviation: "经批准的有限偏差",
            hard_constraint: "不得低于最低带宽",
            proposed_wording: "带宽不低于100 Mbit/s",
            escalation_condition: "低于底线时升级",
          },
        ],
      };
      const playbook = await publishKnowledge(admin, playbookContent);
      published.push(playbook);
      await page.goto(`${webURL}/cases/${caseID}`);
      await page.getByRole("tab", { name: "审查记录" }).click();
      const picker = page.getByRole("combobox", { name: "采用的审查手册" });
      await picker.click({ timeout: 15_000 });
      await page.getByTitle(title, { exact: true }).click();
      await expect(page.getByRole("button", { name: "本次不采用手册" })).toBeVisible();
      const reviewPath = `/api/cases/${caseID}/reviews`;
      const start = async (ref: typeof playbook.ref) =>
        client.post(`${apiURL}${reviewPath}`, {
          headers: { ...(await coreCommandHeaders(client)), "Idempotency-Key": randomUUID() },
          data: { playbook_ref: ref, business_at: new Date().toISOString() },
        });
      const stale = await start({ ...playbook.ref, content_sha256: "0".repeat(64) });
      expect(stale.status(), await stale.text()).toBe(409);
      const accepted = parseAcceptedReview(await body(await start(playbook.ref), 202));
      const workspace = await waitWorkspace(client, caseID, accepted.id, accepted.attempt_id, [
        "awaiting_human",
        "completed",
        "partial",
      ]);
      const diagnostics = async () =>
        body(
          await client.get(
            `${apiURL}${paths.reviewDiagnostics(caseID, accepted.id, accepted.attempt_id)}`,
          ),
        );
      const diagnosticsBefore = await diagnostics();
      const projection = parseReviewDiagnostics(diagnosticsBefore).execution?.agent_review;
      for (const rule of ["ENT-TECH-BW-001", "ENT-TECH-SLA-001", "ENT-COM-ADV-001"]) {
        expect(evaluation(workspace, rule).relation).toBe("compatible");
      }
      expect(projection?.mode).toBe("model_live");
      expect(projection?.usage.planner_calls).toBeGreaterThan(0);
      if (workspace.run.state === "partial") {
        expect(workspace.review_attempts?.attempt.outcome).toMatchObject({
          reason: "review_incomplete",
          agent_stage: "partial",
          retry_cause: "none",
        });
        expect(workspace.review_attempts?.attempt.frozen_result_available).toBe(true);
        expect(projection?.status, JSON.stringify(projection)).toBe("partial");
        expect(projection?.planner.fallback_used).toBe(false);
        const lastRound = projection?.plan.rounds.at(-1);
        expect(
          ["max_calls_reached", "max_rounds_reached", "evidence_budget_exhausted"],
          JSON.stringify(projection),
        ).toContain(lastRound?.termination_code);
        expect(
          projection?.domains.some(
            (domain) =>
              ["compliance", "counterparty", "fulfillment"].includes(domain.domain) &&
              domain.status === "partial",
          ),
          JSON.stringify(projection),
        ).toBe(true);
        test
          .info()
          .annotations.push({
            type: "upstream-review-partial",
            description: `review_incomplete: ${lastRound?.termination_code}`,
          });
      }
      const frozen = record(record(diagnosticsBefore.snapshot).governed_knowledge);
      expect(frozen.rule_pack).toMatchObject({
        pack_id: packID,
        version: "1",
        content_sha256: pack.pack.content_hash,
        snapshot_sha256: pack.pack.snapshot_sha256,
      });
      expect(frozen.adopted_playbook).toMatchObject({
        ref: playbook.ref,
        content: { playbook: { template: playbookContent.playbook.template } },
      });
      const withdrawn = await knowledgeCommand(admin, playbook, "withdraw");
      published.pop();
      expect(withdrawn.active).toBe(false);
      const rejected = await start(playbook.ref);
      expect(rejected.status(), await rejected.text()).toBe(409);
      const after = record(record((await diagnostics()).snapshot).governed_knowledge);
      expect(after.adopted_playbook).toEqual(frozen.adopted_playbook);
      expect(after.rule_pack).toEqual(frozen.rule_pack);
      const oldWorkspace = await waitWorkspace(client, caseID, accepted.id, accepted.attempt_id, [
        "awaiting_human",
        "completed",
        "partial",
      ]);
      expect(oldWorkspace.documents.some((document) => document.id === documentID)).toBe(true);
      const original = await client.get(originalPath);
      expect(original.status()).toBe(200);
      expect(
        createHash("sha256")
          .update(await original.body())
          .digest("hex"),
      ).toBe(originalHash);
    } finally {
      for (const item of published.reverse()) {
        const withdrawn = await knowledgeCommand(admin, item, "withdraw");
        expect(withdrawn.status).toBe("withdrawn");
        expect(withdrawn.active).toBe(false);
      }
      if (pack?.pack.is_active) {
        const disabled = parseRulePackDetail(
          await adminPost(
            admin,
            `/api/admin/rulepacks/${pack.pack.id}/versions/${pack.pack.version}/disable`,
            {
              expected_revision: pack.pack.revision,
              expected_pointer_revision: pack.pack.active_pointer_revision,
            },
            200,
          ),
        );
        expect(disabled.pack.is_active).toBe(false);
      }
      await admin.dispose();
    }
  },
);
