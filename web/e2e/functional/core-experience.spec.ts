// File metadata (manifest mirror):
// Purpose: Exercises review feedback, real model distillation and candidate provenance through authenticated browser workflows.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

import { createHash, randomUUID } from "node:crypto";
import {
  test,
  expect,
  operations,
  apiURL,
  webURL,
  body,
  record,
  rows,
  login,
  uiLogin,
  coreCommandHeaders,
  createCase,
  upload,
  waitWorkspace,
  fixture,
  evaluation,
} from "./helpers";
import { publishPack, createPolicy, advancePolicy } from "./governed-policy";
import { parseKnowledgeVersion } from "../../src/api/governed-knowledge";
import { parseRulePackDetail } from "../../src/api/rulepacks";
import { parseAcceptedReview, parseGenerationRecord, parseTemplateList } from "../../src/api/parse";

test(
  "real experience distillation preserves frozen feedback provenance",
  {
    tag: ["@core-live", "@core-experience"],
    ...operations(
      "createSession",
      "createRulePack",
      "validateRulePackVersion",
      "approveRulePackVersion",
      "publishRulePackVersion",
      "disableRulePackVersion",
      "createGovernedKnowledge",
      "governedKnowledgeCommand",
      "getGovernedKnowledgeVersion",
      "createCase",
      "listTemplates",
      "generateDraft",
      "getReviewDiagnostics",
      "uploadDocument",
      "startReview",
      "getWorkspace",
      "decideFinding",
      "submitExperienceFeedback",
      "getExperienceFeedback",
      "requestExperienceDistillation",
      "getExperienceDistillation",
      "getExperienceCandidate",
    ),
  },
  async ({ page, request, playwright }, testInfo) => {
    test.setTimeout(360_000);
    page.setDefaultTimeout(30_000);
    const stamp = randomUUID();
    const packID = `live-experience-pack-${stamp}`;
    const knowledgeID = `live-experience-policy-${stamp}`;
    const admin = await playwright.request.newContext({ extraHTTPHeaders: { Referer: apiURL } });
    let failure: unknown;
    let cleanupFailure: unknown;
    try {
      const actor = await login(admin, "demo-admin", "admin-demo", "admin");
      const pack = await publishPack(admin, packID, knowledgeID, actor.actor.tenant_id, Date.now());
      const policy = await createPolicy(admin, pack, knowledgeID, `经验来源制度 ${stamp}`);
      const published = await advancePolicy(
        admin,
        policy,
        ["submit", "validate", "approve", "publish"],
        `exp-${stamp}`,
      );
      expect(published.active).toBe(true);
      await login(request);
      const caseID = await createCase(request, "经验提炼", true);
      const dataset = record(
        JSON.parse((await fixture("testdata/telecom-c1b-v1.json")).toString("utf8")),
      );
      const scenario = rows(dataset.scenarios).find((item) => item.id === "conflict");
      if (!scenario || typeof dataset.template_id !== "string")
        throw new Error("Synthetic conflict scenario unavailable");
      const fields = Object.fromEntries(
        Object.entries(record(scenario.fields)).map(([key, value]) => {
          if (typeof value !== "string") throw new Error(`Invalid field ${key}`);
          return [key, value];
        }),
      );
      const templates = parseTemplateList(await body(await request.get(`${apiURL}/api/templates`)));
      expect(templates.find((item) => item.id === dataset.template_id)?.version).toBe("1.0.0");
      const generation = parseGenerationRecord(
        await body(
          await request.post(`${apiURL}/api/cases/${caseID}/generations`, {
            headers: { ...(await coreCommandHeaders(request)), "Idempotency-Key": randomUUID() },
            data: { template_id: dataset.template_id, fields },
          }),
          201,
        ),
      );
      for (const material of rows(scenario.materials)) {
        if (
          typeof material.role !== "string" ||
          typeof material.filename !== "string" ||
          typeof material.text !== "string"
        )
          throw new Error("Invalid synthetic material");
        await upload(request, caseID, material.role, material.filename, material.text);
      }
      const source = parseAcceptedReview(
        await body(
          await request.post(`${apiURL}/api/cases/${caseID}/reviews`, {
            headers: { ...(await coreCommandHeaders(request)), "Idempotency-Key": randomUUID() },
            data: { business_at: "2026-02-03T01:05:06Z" },
          }),
          202,
        ),
      );
      const workspace = await waitWorkspace(request, caseID, source.id, source.attempt_id, [
        "awaiting_human",
        "completed",
        "partial",
      ]);
      if (workspace.run.state === "partial") {
        expect(workspace.review_attempts?.attempt?.outcome).toMatchObject({
          reason: "review_incomplete",
          agent_stage: "partial",
        });
        expect(workspace.review_attempts?.attempt?.history_kind).toBe("frozen");
        testInfo.annotations.push({
          type: "review_qualification",
          description:
            "Source review is partial; verified rule conflicts and real model events are checked separately.",
        });
      }
      for (const [ruleID, relation] of Object.entries(record(scenario.expected_relations)))
        expect(evaluation(workspace, ruleID).relation).toBe(relation);
      expect(workspace.documents.map((document) => document.id)).toContain(generation.document_id);
      const diagnostics = await body(
        await request.get(
          `${apiURL}/api/cases/${caseID}/reviews/${source.id}/diagnostics?attempt_id=${encodeURIComponent(source.attempt_id)}`,
        ),
      );
      const execution = record(diagnostics.execution);
      expect(
        rows(execution.events).some(
          (event) =>
            event.node_kind === "model_call" &&
            typeof event.model_ref === "string" &&
            event.model_ref.length > 0,
        ),
      ).toBe(true);
      const frozen = record(record(diagnostics.snapshot).governed_knowledge);
      const frozenRefs = rows(frozen.required_policies).map((item) => record(item.ref));
      expect(frozenRefs).toContainEqual(published.ref);
      expect(record(frozen.rule_pack)).toMatchObject({
        pack_id: packID,
        version: "1",
        content_sha256: pack.pack.content_hash,
      });
      const finding = workspace.findings.find(
        (item) =>
          item.origin === "rule" &&
          item.relation === "conflict" &&
          item.version !== null &&
          item.evidence.some(
            (anchor) =>
              anchor.status === "located" &&
              anchor.parsed_document_id &&
              anchor.text_offset &&
              anchor.quote,
          ),
      );
      if (!finding) throw new Error("Review has no versioned conflict with a located frozen quote");
      const decisionReason = `核对冻结原文 ${stamp}`;
      await body(
        await request.post(
          `${apiURL}/api/cases/${caseID}/reviews/${source.id}/findings/${finding.id}/decisions`,
          {
            headers: { ...(await coreCommandHeaders(request)), "Idempotency-Key": randomUUID() },
            data: {
              action: "confirm_risk",
              reason: decisionReason,
              expected_version: finding.version,
            },
          },
        ),
        204,
      );
      const updated = await waitWorkspace(request, caseID, source.id, source.attempt_id, [
        "awaiting_human",
        "completed",
        "partial",
      ]);
      const decision = updated.findings
        .find((item) => item.id === finding.id)
        ?.decisions.find(
          (item) => item.action === "confirm_risk" && item.reason === decisionReason,
        );
      if (!decision?.id) throw new Error("Appended decision missing from frozen workspace");
      const anchor = finding.evidence.find(
        (item) =>
          item.status === "located" && item.parsed_document_id && item.text_offset && item.quote,
      );
      if (!anchor?.parsed_document_id || !anchor.text_offset)
        throw new Error("Verified finding has no located frozen quote");
      const document = workspace.documents.find((item) => item.id === anchor.document_version_id);
      if (!document?.text || document.parsed_document_id !== anchor.parsed_document_id)
        throw new Error("Finding quote is not from a frozen document");
      expect(
        Array.from(document.text).slice(anchor.text_offset.start, anchor.text_offset.end).join(""),
      ).toBe(anchor.quote);
      const evidence = {
        document_id: document.id,
        parsed_document_id: anchor.parsed_document_id,
        quote: anchor.quote,
        start: anchor.text_offset.start,
        end: anchor.text_offset.end,
      };
      const feedback = await body(
        await request.post(`${apiURL}/api/cases/${caseID}/experience-feedback`, {
          headers: { ...(await coreCommandHeaders(request)), "Idempotency-Key": randomUUID() },
          data: {
            run_id: source.id,
            attempt_id: source.attempt_id,
            finding_id: finding.id,
            decision_id: decision.id,
            reason: `记录人工判断依据 ${stamp}`,
            evidence_refs: [evidence],
          },
        }),
        201,
      );
      expect(feedback).toMatchObject({
        case_id: caseID,
        run_id: source.id,
        attempt_id: source.attempt_id,
        finding_id: finding.id,
        decision_id: decision.id,
        decision_action: "confirm_risk",
        applicant_id: "demo-admin",
        evidence_refs: [evidence],
      });
      const feedbackID = String(feedback.feedback_id);
      const feedbackPath = `${apiURL}/api/cases/${caseID}/experience-feedback/${feedbackID}`;
      expect(await body(await request.get(feedbackPath))).toEqual(feedback);
      const receipt = await body(
        await request.post(`${feedbackPath}/distillations`, {
          headers: { ...(await coreCommandHeaders(request)), "Idempotency-Key": randomUUID() },
          data: {},
        }),
        202,
      );
      const jobID = String(receipt.job_id);
      expect(jobID).toMatch(/^job_/);
      let job = record({});
      await expect
        .poll(
          async () => {
            job = await body(await request.get(`${feedbackPath}/distillations/${jobID}`));
            return job.state;
          },
          { timeout: 150_000, intervals: [500, 1000, 2000] },
        )
        .toMatch(/^(completed|failed)$/);
      expect(job, `distillation terminal result: ${JSON.stringify(job)}`).toMatchObject({
        job_id: jobID,
        feedback_id: feedbackID,
        state: "completed",
      });
      expect(typeof job.candidate_id).toBe("string");
      expect(typeof job.version_id).toBe("string");
      const candidatePath = `${apiURL}/api/cases/${caseID}/experience-candidates/${job.candidate_id}/versions/${job.version_id}`;
      const candidate = await body(await request.get(candidatePath));
      expect(candidate).toMatchObject({
        tenant_id: actor.actor.tenant_id,
        case_id: caseID,
        feedback_id: feedbackID,
        candidate_id: job.candidate_id,
        version_id: job.version_id,
        job_id: jobID,
        generation: 1,
        template_ref: "experience-distill-prompt/v2",
      });
      expect(candidate.model_ref).toEqual(expect.any(String));
      expect(String(candidate.model_ref).trim()).not.toBe("");
      expect(candidate.input_sha256).toMatch(/^[0-9a-f]{64}$/);
      expect(candidate.result_sha256).toMatch(/^[0-9a-f]{64}$/);
      expect(candidate.content_sha256).toBe(candidate.result_sha256);
      const version = createHash("sha256")
        .update(
          JSON.stringify([
            "experience-candidate-version/v1",
            candidate.tenant_id,
            candidate.candidate_id,
            jobID,
            candidate.generation,
            candidate.result_sha256,
          ]),
        )
        .digest("hex");
      expect(candidate.version_id).toBe(version);
      const content = record(candidate.content);
      expect(content.schema_version).toBe("experience-candidate/v1");
      if (content.policy_refs !== null)
        for (const ref of rows(content.policy_refs)) expect(frozenRefs).toContainEqual(ref);
      expect(await body(await request.get(candidatePath))).toEqual(candidate);
      await uiLogin(page);
      await page.goto(
        `${webURL}/cases/${caseID}/reviews/${source.id}?attempt_id=${source.attempt_id}&finding=${finding.id}`,
      );
      await expect(page.getByRole("region", { name: "审查工作区" })).toBeVisible();
      await page.getByRole("button", { name: "审查记录", exact: true }).click();
      await page.getByRole("tab", { name: "本次审查", exact: true }).click();
      const panel = page.locator(".workflow-panel").filter({ hasText: "复盘经验建议" });
      await panel.getByText("用反馈编号和任务编号恢复状态", { exact: true }).click();
      await panel.getByLabel("反馈编号", { exact: true }).fill(feedbackID);
      await panel.getByLabel("任务编号", { exact: true }).fill(jobID);
      await panel.getByRole("button", { name: "读取反馈和任务", exact: true }).click();
      const draft = panel.getByRole("region", { name: "经验候选内容" });
      await expect(draft).toBeVisible();
      await expect(
        draft.getByText("候选还需要治理审核后才能发布。", { exact: true }),
      ).toBeVisible();
      expect(await body(await request.get(feedbackPath))).toEqual(feedback);
    } catch (error) {
      failure = error;
      throw error;
    } finally {
      try {
        const list = rows(
          (await body(await admin.get(`${apiURL}/api/admin/governed-knowledge`))).items,
        );
        const active = list.find(
          (item) => record(item.ref).knowledge_id === knowledgeID && item.active,
        );
        if (active) {
          const ref = record(active.ref);
          const url = `${apiURL}/api/admin/governed-knowledge/${knowledgeID}/versions/${ref.version_id}`;
          const current = parseKnowledgeVersion(await body(await admin.get(url)));
          await body(
            await admin.post(`${url}/commands`, {
              headers: {
                ...(await coreCommandHeaders(admin, "admin")),
                "Idempotency-Key": randomUUID(),
              },
              data: {
                action: "withdraw",
                expected_revision: current.revision,
                expected_content_sha256: current.ref.content_sha256,
                expected_pointer_revision: current.pointer_revision,
                reason: "结束本次经验验收",
              },
            }),
          );
        }
        const packs = rows((await body(await admin.get(`${apiURL}/api/admin/rulepacks`))).items);
        if (packs.some((item) => item.id === packID && item.is_active)) {
          const url = `${apiURL}/api/admin/rulepacks/${packID}/versions/1`;
          const current = parseRulePackDetail(await body(await admin.get(url)));
          await body(
            await admin.post(`${url}/disable`, {
              headers: {
                ...(await coreCommandHeaders(admin, "admin")),
                "Idempotency-Key": randomUUID(),
              },
              data: {
                expected_revision: current.pack.revision,
                expected_pointer_revision: current.pack.active_pointer_revision,
              },
            }),
          );
        }
      } catch (cleanupError) {
        if (failure === undefined) cleanupFailure = cleanupError;
        else
          testInfo.annotations.push({ type: "cleanup_failure", description: String(cleanupError) });
      } finally {
        await admin.dispose();
      }
    }
    if (cleanupFailure !== undefined) throw cleanupFailure;
  },
);
