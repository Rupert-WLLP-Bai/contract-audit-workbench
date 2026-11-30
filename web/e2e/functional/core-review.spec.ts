// File metadata (manifest mirror):
// Purpose: Exercises real contract review and evidence prechecks through the live browser.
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
  uiLogin,
  login,
  createCase,
  upload,
  waitWorkspace,
  evaluation,
  record,
  fixture,
  rows,
  detail,
  coreCommandHeaders,
} from "./helpers";
import { parseAcceptedReview } from "../../src/api/parse";
import { formatDateTime } from "../../src/domain/time";
import {
  reviewChoiceKey,
  reviewChoiceLabel,
  reviewChoiceShortLabel,
} from "../../src/domain/workflow";
import { request, type Locator, type Page } from "playwright/test";
import { publishPack, createPolicy, advancePolicy } from "./governed-policy";
import { parseRulePackDetail, type RulePackDetail } from "../../src/api/rulepacks";
import { parseKnowledgeVersion, type KnowledgeVersion } from "../../src/api/governed-knowledge";
import type { ReviewWorkspace } from "../../src/api/types";

test.use({ actionTimeout: 30_000 });

async function selectedAntLabel(select: Locator): Promise<string> {
  const root = select.locator(
    "xpath=ancestor-or-self::*[contains(concat(' ', normalize-space(@class), ' '), ' ant-select ')][1]",
  );
  return ((await root.locator(".ant-select-content").first().textContent()) ?? "")
    .replace(/\s+/g, " ")
    .trim();
}

async function selectOption(page: Page, select: Locator, label: string) {
  await select.click();
  const id = await select.getAttribute("aria-controls");
  expect(id).toBeTruthy();
  const listbox = page.locator(`[role="listbox"][id=${JSON.stringify(id)}]`);
  const dropdown = listbox.locator(
    "xpath=ancestor::*[contains(concat(' ', normalize-space(@class), ' '), ' ant-select-dropdown ')][1]",
  );
  await expect(dropdown).toBeVisible();
  await dropdown.getByTitle(label, { exact: true }).click();
}

function assertGovernedOutcome(workspace: ReviewWorkspace, bandwidth: "conflict" | "compatible") {
  expect(workspace.review_attempts?.attempt.history_kind).toBe("frozen");
  expect(workspace.evaluations).toHaveLength(3);
  expect(evaluation(workspace, "ENT-TECH-BW-001").relation).toBe(bandwidth);
  expect(evaluation(workspace, "ENT-TECH-SLA-001").relation).toBe("compatible");
  expect(evaluation(workspace, "ENT-COM-ADV-001").relation).toBe("compatible");
  if (workspace.run.state === "partial") {
    expect(workspace.run.partial_reason).toBe("审查未完整完成；可定位的规则结果仍然保留。");
    expect(workspace.review_attempts?.attempt.outcome?.agent_stage).toBe("partial");
    expect(
      workspace.agent_review?.gaps?.some(
        (gap) => !gap.mandatory && gap.reason_code === "max_calls_reached",
      ),
    ).toBe(true);
  }
}

async function createSelectedReport(page: Page, caseID: string, workspace: ReviewWorkspace) {
  if (workspace.run.state === "partial") {
    await page.getByRole("button", { name: "生成报告", exact: true }).click();
    const preflight = page.getByRole("dialog", { name: "部分报告预检" });
    await expect(preflight.getByText("智能审查未完成", { exact: true })).toBeVisible();
    await expect(
      preflight.getByText("报告将标注审查范围和完成状态。", { exact: true }),
    ).toBeVisible();
    const [response] = await Promise.all([
      page.waitForResponse(
        (item) =>
          item.request().method() === "POST" && item.url().endsWith(`/cases/${caseID}/reports`),
      ),
      preflight.getByRole("button", { name: "仍出部分报告", exact: true }).click(),
    ]);
    expect(response.status()).toBe(201);
  } else {
    const [response] = await Promise.all([
      page.waitForResponse(
        (item) =>
          item.request().method() === "POST" && item.url().endsWith(`/cases/${caseID}/reports`),
      ),
      page.getByRole("button", { name: "生成报告", exact: true }).click(),
    ]);
    expect(response.status()).toBe(201);
  }
}

async function selectAttempt(page: Page, select: Locator, workspace: ReviewWorkspace) {
  const attempt = workspace.review_attempts!.attempt;
  const choice = {
    key: reviewChoiceKey(workspace.run.id, attempt.id),
    runId: workspace.run.id,
    attempt,
    workspace,
  };
  const label = reviewChoiceLabel(choice);
  await selectOption(page, select, label);
  await expect.poll(() => selectedAntLabel(select)).toBe(reviewChoiceShortLabel(choice));
  const title = await select.locator("xpath=ancestor::*[@title][1]").getAttribute("title");
  expect(title).toContain(workspace.run.id);
  expect(title).toContain(attempt.id);
}

test(
  "governed bandwidth review, human decision, remediation and immutable report preserve attempt lineage",
  {
    tag: ["@core-live", "@core-review"],
    ...operations(
      "createRemediation",
      "submitRemediation",
      "verifyRemediation",
      "createReport",
      "readReport",
      "decideFinding",
      "getCase",
      "getWorkspace",
    ),
  },
  async ({ page }) => {
    test.setTimeout(480_000);
    const admin = await request.newContext();
    let pack: RulePackDetail | undefined;
    let policy: KnowledgeVersion | undefined;
    try {
      const adminActor = (await login(admin, undefined, undefined, "admin")).actor;
      const stamp = Date.now();
      const suffix = randomUUID().replaceAll("-", "");
      const packID = `review-pack-${suffix}`;
      const policyID = `review-policy-${suffix}`;
      pack = await publishPack(admin, packID, policyID, adminActor.tenant_id, stamp);
      policy = await createPolicy(admin, pack, policyID, `审查验收制度 ${suffix}`);
      policy = await advancePolicy(
        admin,
        policy,
        ["submit", "validate", "approve", "publish"],
        `review-${suffix}`,
      );
      expect(policy.active).toBe(true);
      await uiLogin(page);
      const api = page.request;
      const actor = record((await body(await api.get(`${apiURL}/api/session`))).actor);
      expect(actor.id).toBe("demo-admin");
      const caseID = await createCase(api, "整改报告闭环", true);
      const fixtureData = record(
        JSON.parse((await fixture("testdata/telecom-c1b-v1.json")).toString("utf8")),
      );
      const scenario = rows(fixtureData.scenarios).find((entry) => entry.id === "conflict")!;
      for (const material of rows(scenario.materials)) {
        await upload(
          api,
          caseID,
          String(material.role),
          String(material.filename),
          String(material.text),
        );
      }
      const draftText = (bandwidth: number) =>
        `拟签合同 🧾\n电路 LINE-001：最低保障带宽 ${bandwidth} Mbit/s。\n电路 LINE-001：SLA 可用率 99.9%；统计周期：自然月；时区 Asia/Shanghai；公历 gregorian；故障口径 all_service_unavailability；无排除项。\n电路 LINE-001：预付款比例 20%，预付款以合同总额为基础，含税。\n电路 LINE-001：合同总额 100000 元，含税。`;
      const original = await body(
        await api.post(`${apiURL}/api/cases/${caseID}/documents`, {
          headers: { ...(await coreCommandHeaders(api)), "Idempotency-Key": randomUUID() },
          multipart: {
            role: "draft_contract",
            file: {
              name: "拟签.txt",
              mimeType: "text/plain",
              buffer: Buffer.from(draftText(80)),
            },
          },
        }),
        201,
      );
      const businessAt = new Date().toISOString();
      const startFullReview = async () =>
        parseAcceptedReview(
          await body(
            await api.post(`${apiURL}/api/cases/${caseID}/reviews`, {
              headers: { ...(await coreCommandHeaders(api)), "Idempotency-Key": randomUUID() },
              data: { business_at: businessAt },
            }),
            202,
          ),
        );
      const started = await startFullReview();
      const runID = started.id;
      const first = await waitWorkspace(api, caseID, runID, started.attempt_id, [
        "awaiting_human",
        "completed",
        "partial",
      ]);
      assertGovernedOutcome(first, "conflict");
      await page.goto(
        `${webURL}/cases/${caseID}/reviews/${runID}?attempt_id=${started.attempt_id}`,
      );
      const diagnostics = await body(
        await api.get(
          `${apiURL}/api/cases/${caseID}/reviews/${runID}/diagnostics?attempt_id=${started.attempt_id}`,
        ),
      );
      expect(diagnostics.run_id).toBe(runID);
      const execution = record(diagnostics.execution);
      expect(record(execution.attempt).id).toBe(started.attempt_id);
      const modelRef = record(diagnostics.snapshot).model_ref;
      expect(typeof modelRef).toBe("string");
      expect(String(modelRef).length).toBeGreaterThan(0);
      expect(Number(record(execution.usage).calls)).toBeGreaterThan(0);
      expect(
        rows(execution.events).some(
          (event) =>
            event.node_kind === "model_call" &&
            event.attempt_id === started.attempt_id &&
            event.model_ref === modelRef,
        ),
      ).toBe(true);
      const originals = (await detail(api, caseID)).documents;
      for (const found of first.findings)
        for (const anchor of found.evidence) {
          if (anchor.status !== "located") continue;
          const frozen = first.documents.find(
            (document) => document.id === anchor.document_version_id,
          );
          const current = originals.find((document) => document.id === anchor.document_version_id);
          expect(frozen?.parsed_document_id).toBe(anchor.parsed_document_id);
          expect(current?.parsed_document?.id).toBe(anchor.parsed_document_id);
          expect(current?.parsed_document?.normalized_digest).toBe(
            createHash("sha256").update(frozen!.text!).digest("hex"),
          );
          expect(anchor.text_offset).not.toBeNull();
          expect(
            Array.from(frozen!.text!)
              .slice(anchor.text_offset!.start, anchor.text_offset!.end)
              .join(""),
          ).toBe(anchor.quote);
        }
      const attemptID = started.attempt_id;
      const findingID = first.evaluations!.find(
        (item) => item.rule_id === "ENT-TECH-BW-001",
      )!.finding_id!;
      const finding = first.findings.find((item) => item.id === findingID)!;
      await page.getByRole("button", { name: `选择线索：${finding.claim}`, exact: true }).click();
      await page.locator('input[type="radio"][value="confirm_risk"]').check();
      await page
        .getByLabel("理由", { exact: true })
        .fill("采购要求带宽100 Mbit/s，拟签仅80 Mbit/s，必须整改。");
      const [decisionResponse] = await Promise.all([
        page.waitForResponse(
          (response) =>
            response.request().method() === "POST" &&
            response.url().includes(`/findings/${findingID}/decisions`),
        ),
        page.getByRole("button", { name: "保存判断", exact: true }).click(),
      ]);
      expect(decisionResponse.status()).toBe(204);
      const findingsPanel = page.getByRole("region", { name: "风险线索" });
      await findingsPanel.getByRole("button", { name: "已判断", exact: true }).click();
      await findingsPanel
        .getByRole("button", { name: `选择线索：${finding.claim}`, exact: true })
        .click();
      await page.getByRole("button", { name: "审查记录", exact: true }).click();
      await page.getByRole("tab", { name: "这条线索", exact: true }).click();
      await expect(
        page
          .getByRole("dialog")
          .getByText("采购要求带宽100 Mbit/s，拟签仅80 Mbit/s，必须整改。", { exact: true }),
      ).toBeVisible();
      await page.keyboard.press("Escape");
      const draftAnchor = finding.evidence.find(
        (anchor) => anchor.document_version_id === original.id && anchor.status === "located",
      )!;
      const draftParsed = originals.find(
        (document) => document.id === original.id,
      )?.parsed_document;
      expect(draftParsed?.id).toBe(draftAnchor.parsed_document_id);
      expect(draftAnchor.text_offset).not.toBeNull();
      const proposalEvidence = {
        document_id: original.id,
        parsed_document_id: draftAnchor.parsed_document_id,
        normalized_digest: draftParsed!.normalized_digest,
        start: draftAnchor.text_offset!.start,
        end: draftAnchor.text_offset!.end,
        quote: draftAnchor.quote,
      };
      const proposal = await body(
        await api.post(`${apiURL}/api/cases/${caseID}/clause-proposals`, {
          headers: { ...(await coreCommandHeaders(api)), "Idempotency-Key": randomUUID() },
          data: {
            run_id: runID,
            attempt_id: attemptID,
            finding_id: findingID,
            evidence: proposalEvidence,
            proposed_text: "拟签合同 🧾\n电路 LINE-001：最低保障带宽 100 Mbit/s。",
            reason: "带宽须符合采购要求。",
          },
        }),
        201,
      );
      expect(proposal.evidence_verified).toBe(true);
      expect(proposal.evidence).toEqual(proposalEvidence);
      expect(proposal.status).toBe("pending");
      expect(proposal.version).toBe(1);
      await page.reload();
      await page
        .getByRole("region", { name: "风险线索" })
        .getByRole("button", { name: "已判断", exact: true })
        .click();
      await page.getByRole("button", { name: `选择线索：${finding.claim}`, exact: true }).click();
      await page.getByRole("button", { name: "拒绝建议", exact: true }).click();
      await page.getByLabel("拒绝理由", { exact: true }).fill("先按整改流程核对完整材料。");
      await page.getByRole("checkbox", { name: "我确认拒绝这条条款建议。" }).check();
      const [proposalDecision] = await Promise.all([
        page.waitForResponse(
          (response) =>
            response.request().method() === "POST" &&
            response.url().endsWith(`/clause-proposals/${proposal.id}/decisions`),
        ),
        page.getByRole("button", { name: "确认拒绝", exact: true }).click(),
      ]);
      expect(proposalDecision.status()).toBe(200);
      const rejectedProposal = record(await proposalDecision.json());
      expect(rejectedProposal.id).toBe(proposal.id);
      expect(rejectedProposal.status).toBe("reject");
      expect(rejectedProposal.version).toBe(2);
      expect(rows(rejectedProposal.history)).toEqual([
        expect.objectContaining({
          action: "reject",
          actor_id: actor.id,
          reason: "先按整改流程核对完整材料。",
        }),
      ]);
      expect((await detail(api, caseID)).documents.map((document) => document.id).sort()).toEqual(
        originals.map((document) => document.id).sort(),
      );
      const decided = await waitWorkspace(api, caseID, runID, attemptID, [
        "awaiting_human",
        "completed",
        "partial",
      ]);
      expect(decided.findings.find((item) => item.id === findingID)?.decisions).toEqual([
        expect.objectContaining({
          actor: actor.display_name,
          action: "confirm_risk",
          reason: "采购要求带宽100 Mbit/s，拟签仅80 Mbit/s，必须整改。",
        }),
      ]);
      const stale = await api.post(
        `${apiURL}/api/cases/${caseID}/reviews/${runID}/findings/${findingID}/decisions`,
        {
          headers: { ...(await coreCommandHeaders(api)), "Idempotency-Key": randomUUID() },
          data: {
            action: "false_positive",
            reason: "旧版本必须被拒绝",
            expected_version: finding.version,
          },
        },
      );
      expect(stale.status()).toBe(409);
      expect(
        (
          await waitWorkspace(api, caseID, runID, attemptID, [
            "awaiting_human",
            "completed",
            "partial",
          ])
        ).findings.find((item) => item.id === findingID)?.decisions,
      ).toEqual(decided.findings.find((item) => item.id === findingID)?.decisions);
      await page.reload();
      const savedProposals = rows(
        (await body(await api.get(`${apiURL}/api/cases/${caseID}/clause-proposals`))).items,
      );
      expect(savedProposals.find((entry) => entry.id === proposal.id)).toEqual(
        expect.objectContaining({ status: "reject", version: 2, evidence: proposalEvidence }),
      );
      await page
        .getByRole("region", { name: "风险线索" })
        .getByRole("button", { name: "已判断", exact: true })
        .click();
      await page.getByRole("button", { name: `选择线索：${finding.claim}`, exact: true }).click();
      await page.getByRole("button", { name: "审查记录", exact: true }).click();
      await page.getByRole("tab", { name: "这条线索", exact: true }).click();
      await expect(
        page
          .getByRole("dialog")
          .getByText("采购要求带宽100 Mbit/s，拟签仅80 Mbit/s，必须整改。", { exact: true }),
      ).toBeVisible();
      await page.keyboard.press("Escape");
      await page.getByRole("link", { name: "返回案件", exact: true }).click();
      await page.getByRole("tab", { name: "整改与报告", exact: true }).click({ noWaitAfter: true });
      await expect(page.getByRole("tabpanel", { name: "整改与报告", exact: true })).toBeVisible();
      await page.getByText("展开审查报告与归档", { exact: true }).click();
      await page.getByText("展开整改与复核", { exact: true }).click();
      await selectAttempt(page, page.getByLabel("选择审查和执行记录", { exact: true }), first);
      await createSelectedReport(page, caseID, first);
      await expect.poll(async () => (await detail(api, caseID)).reports.length).toBe(1);
      const report = (await detail(api, caseID)).reports[0]!;
      expect(report.run_id).toBe(runID);
      expect(report.attempt_id).toBe(attemptID);
      const reportBase = `${apiURL}/api/cases/${caseID}/reports/${report.id}`;
      const jsonResponse = await api.get(reportBase + "?format=json");
      const htmlResponse = await api.get(reportBase + "?format=html");
      expect(jsonResponse.status()).toBe(200);
      expect(htmlResponse.status()).toBe(200);
      const frozenJSON = await jsonResponse.body();
      const frozenHTML = await htmlResponse.body();
      const reportSnapshot = record(JSON.parse(frozenJSON.toString()));
      expect(record(reportSnapshot.run).id).toBe(runID);
      expect(record(reportSnapshot.attempt).id).toBe(attemptID);
      expect(record(reportSnapshot.attempt).state).toBe(first.review_attempts?.attempt.state);
      const frozenRulepack = record(reportSnapshot.rulepack);
      expect(frozenRulepack.availability).toBe("frozen");
      expect(record(frozenRulepack.snapshot).id).toBe(packID);
      expect(record(frozenRulepack.snapshot).version).toBe(pack!.pack.version);
      const governed = record(record(reportSnapshot.run_snapshot).governed_knowledge);
      expect(
        rows(governed.required_policies).map((entry) => record(entry.ref).knowledge_id),
      ).toContain(policyID);
      if (first.run.state === "partial") {
        expect(record(reportSnapshot.run).state).toBe("partial");
        expect(record(reportSnapshot.run).partial_reason).toContain(
          "五域补充审查存在未解决或未执行的能力缺口",
        );
        expect(reportSnapshot.coverage_notice).toContain("部分完成。审查未完整完成");
        expect(reportSnapshot.coverage_notice).toContain(
          "未返回的检查项和风险线索不在报告覆盖范围内",
        );
      }
      expect(frozenJSON.toString()).toContain("100 Mbit/s");
      expect(frozenHTML.toString()).toContain("采购要求带宽100 Mbit/s");
      await selectAttempt(page, page.getByLabel("选择原审查和执行记录", { exact: true }), first);
      const group = page.getByRole("group", { name: "绑定发现（至少选择一项）", exact: true });
      await group
        .getByRole("checkbox", {
          name: new RegExp(finding.claim.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")),
        })
        .check();
      await page.getByLabel("负责人 ID", { exact: true }).fill("demo-admin");
      const due = page.getByLabel("截止时间", { exact: true });
      await due.fill(
        (await due.getAttribute("type")) === "date" ? "2027-01-01" : "2027-01-01T00:00",
      );
      await page.getByLabel("整改措施", { exact: true }).fill("带宽修订到100 Mbit/s并重新审查。");
      await page.getByRole("button", { name: "创建整改", exact: true }).click();
      await expect.poll(async () => (await detail(api, caseID)).remediations.length).toBe(1);
      let item = (await detail(api, caseID)).remediations[0]!;
      expect(item.run_id).toBe(runID);
      expect(item.attempt_id).toBe(attemptID);
      expect(item.finding_ids).toEqual([findingID]);
      const revised = await body(
        await api.post(`${apiURL}/api/cases/${caseID}/documents`, {
          headers: { ...(await coreCommandHeaders(api)), "Idempotency-Key": randomUUID() },
          multipart: {
            role: "draft_contract",
            intent: "replace",
            material_id: String(original.material_id),
            replaces_document_id: String(original.id),
            file: {
              name: "修订拟签.txt",
              mimeType: "text/plain",
              buffer: Buffer.from(draftText(100)),
            },
          },
        }),
        201,
      );
      const revisedID = String(revised.id);
      const next = await startFullReview();
      const second = await waitWorkspace(api, caseID, next.id, next.attempt_id, [
        "awaiting_human",
        "completed",
        "partial",
      ]);
      assertGovernedOutcome(second, "compatible");
      expect(next.id).not.toBe(runID);
      expect(next.attempt_id).not.toBe(attemptID);
      expect(second.previous_run_id).toBe(runID);
      const revisedDocument = (await detail(api, caseID)).documents.find(
        (document) => document.id === revisedID,
      )!;
      const frozenRevised = second.documents.find((document) => document.id === revisedID)!;
      expect(frozenRevised.parsed_document_id).toBe(revisedDocument.parsed_document?.id);
      expect(frozenRevised.text).toBe(draftText(100));
      expect(revisedDocument.parsed_document?.normalized_digest).toBe(
        createHash("sha256").update(draftText(100)).digest("hex"),
      );
      expect(second.review_attempts?.attempt.parsed_document_ids).toContain(
        frozenRevised.parsed_document_id,
      );
      expect(second.review_attempts?.attempt.parsed_document_ids).not.toContain(
        first.documents.find((document) => document.id === original.id)?.parsed_document_id,
      );
      expect(second.evaluations!.find((item) => item.rule_id === "ENT-TECH-BW-001")!.relation).toBe(
        "compatible",
      );
      expect(
        second.revisions?.some(
          (change) => change.previous_finding_id === findingID && change.mark === "消除",
        ),
      ).toBe(true);
      expect(
        (
          await api.post(`${apiURL}/api/cases/${caseID}/remediations/${item.id}/submit`, {
            headers: await coreCommandHeaders(api),
            data: {
              document_ids: [revisedID],
              reason: "陈旧版本必须拒绝",
              expected_version: item.version + 1,
            },
          })
        ).status(),
      ).toBe(409);
      await page.goto(`${webURL}/cases/${caseID}`);
      await page.getByRole("tab", { name: "整改与报告", exact: true }).click({ noWaitAfter: true });
      await expect(page.getByRole("tabpanel", { name: "整改与报告", exact: true })).toBeVisible();
      await page.getByText("展开审查报告与归档", { exact: true }).click();
      await page.getByText("展开整改与复核", { exact: true }).click();
      await page
        .getByRole("group", { name: "本案当前的拟签合同修改稿", exact: true })
        .getByRole("radio")
        .check();
      await page.getByLabel("提交理由", { exact: true }).fill("已修订带宽并提交真实新版本");
      await page.getByRole("button", { name: "提交修改稿", exact: true }).click();
      await expect
        .poll(async () => (await detail(api, caseID)).remediations[0]?.status)
        .toBe("submitted");
      await selectAttempt(
        page,
        page.getByLabel("选择复核的审查和执行记录", { exact: true }),
        second,
      );
      await expect(page.getByLabel("复核理由", { exact: true })).toBeEnabled();
      await page
        .getByLabel("复核理由", { exact: true })
        .fill("同一对象的新审查已核对带宽，符合要求，关闭整改。");
      await page.getByRole("button", { name: "提交复核", exact: true }).click();
      await expect
        .poll(async () => (await detail(api, caseID)).remediations[0]?.status)
        .toBe("closed");
      item = (await detail(api, caseID)).remediations[0]!;
      expect(item.status).toBe("closed");
      expect(item.verification_run_id).toBe(next.id);
      expect(item.verification_attempt_id).toBe(next.attempt_id);
      expect(item.document_ids).toEqual([revisedID]);
      expect(item.run_id).toBe(runID);
      expect(item.attempt_id).toBe(attemptID);
      expect(item.finding_ids).toEqual([findingID]);
      expect(await (await api.get(reportBase + "?format=json")).body()).toEqual(frozenJSON);
      expect(await (await api.get(reportBase + "?format=html")).body()).toEqual(frozenHTML);
      const old = await waitWorkspace(api, caseID, runID, attemptID, [
        "awaiting_human",
        "completed",
        "partial",
      ]);
      expect(old.evaluations!.find((item) => item.rule_id === "ENT-TECH-BW-001")!.relation).toBe(
        "conflict",
      );
      expect(old.findings.find((item) => item.id === findingID)?.decisions[0]?.reason).toBe(
        "采购要求带宽100 Mbit/s，拟签仅80 Mbit/s，必须整改。",
      );
      await selectAttempt(page, page.getByLabel("选择审查和执行记录", { exact: true }), second);
      await createSelectedReport(page, caseID, second);
      await expect.poll(async () => (await detail(api, caseID)).reports.length).toBe(2);
      const finalReport = (await detail(api, caseID)).reports.find(
        (entry) => entry.run_id === next.id && entry.attempt_id === next.attempt_id,
      )!;
      expect(finalReport).toBeDefined();
      const archiveSelect = page.getByLabel("归档所依据的报告", { exact: true });
      const reportLabel = `版本 ${finalReport.version}，创建于 ${formatDateTime(finalReport.created_at)}`;
      await selectOption(page, archiveSelect, reportLabel);
      await expect.poll(() => selectedAntLabel(archiveSelect)).toBe(reportLabel);
      await page.getByLabel("归档理由", { exact: true }).fill("合成闭环验收结束，归档只读。");
      const [archiveResponse] = await Promise.all([
        page.waitForResponse(
          (response) =>
            response.request().method() === "POST" &&
            response.url().endsWith(`/cases/${caseID}/archive`),
        ),
        page.getByRole("button", { name: "归档案件", exact: true }).click(),
      ]);
      expect(archiveResponse.status()).toBe(200);
      await expect.poll(async () => (await detail(api, caseID)).archived_at).not.toBeNull();
      const archived = await detail(api, caseID);
      expect(archived.archives.at(-1)).toEqual(
        expect.objectContaining({
          report_id: finalReport.id,
          reason: "合成闭环验收结束，归档只读。",
        }),
      );
      const rejected = await api.post(`${apiURL}/api/cases/${caseID}/reviews`, {
        headers: { ...(await coreCommandHeaders(api)), "Idempotency-Key": randomUUID() },
        data: { business_at: businessAt },
      });
      expect(rejected.status()).toBe(409);
      await page.reload();
      await expect(page.getByText("已归档", { exact: true })).toBeVisible();
      await page.getByRole("link", { name: "查看已有报告与归档记录", exact: true }).click();
      await expect(
        page
          .getByRole("region", { name: "归档记录" })
          .getByText("合成闭环验收结束，归档只读。", { exact: true }),
      ).toBeVisible();
      await expect(
        page
          .getByRole("region", { name: "报告历史" })
          .locator(`a[href="/api/cases/${caseID}/reports/${finalReport.id}?format=json"]`),
      ).toHaveText("查看 JSON 报告");
    } finally {
      if (policy?.active) {
        const withdrawn = parseKnowledgeVersion(
          await body(
            await admin.post(
              `${apiURL}/api/admin/governed-knowledge/${encodeURIComponent(policy.ref.knowledge_id)}/versions/${encodeURIComponent(policy.ref.version_id)}/commands`,
              {
                headers: {
                  ...(await coreCommandHeaders(admin, "admin")),
                  "Idempotency-Key": randomUUID(),
                },
                data: {
                  action: "withdraw",
                  expected_revision: policy.revision,
                  expected_content_sha256: policy.ref.content_sha256,
                  expected_pointer_revision: policy.pointer_revision,
                  reason: "合成验收结束",
                },
              },
            ),
            200,
          ),
        );
        expect(withdrawn.status).toBe("withdrawn");
        expect(withdrawn.active).toBe(false);
      }
      if (pack?.pack.is_active) {
        const disabled = parseRulePackDetail(
          await body(
            await admin.post(
              `${apiURL}/api/admin/rulepacks/${encodeURIComponent(pack.pack.id)}/versions/${encodeURIComponent(pack.pack.version)}/disable`,
              {
                headers: {
                  ...(await coreCommandHeaders(admin, "admin")),
                  "Idempotency-Key": randomUUID(),
                },
                data: {
                  expected_revision: pack.pack.revision,
                  expected_pointer_revision: pack.pack.active_pointer_revision,
                },
              },
            ),
            200,
          ),
        );
        expect(disabled.pack.is_active).toBe(false);
      }
      await admin.dispose();
    }
  },
);

test(
  "single contract precheck preserves exact payment observations and limited coverage",
  {
    tag: ["@core-live", "@core-review"],
    ...operations("startReview", "getWorkspace", "createReport", "readReport"),
  },
  async ({ page }) => {
    await uiLogin(page);
    const api = page.request;
    const caseID = await createCase(api, "合成付款覆盖");
    const source =
      "😀费用按实际使用量结算。收到发票后十个工作日内支付。首期款比例为20%。尾款比例为80%。税率6%。";
    const documentID = await upload(api, caseID, "draft_contract", "synthetic.txt", source);
    const accepted = parseAcceptedReview(
      await body(
        await api.post(`${apiURL}/api/cases/${caseID}/reviews`, {
          headers: { ...(await coreCommandHeaders(api)), "Idempotency-Key": randomUUID() },
          data: { scope: "single_contract_precheck" },
        }),
        202,
      ),
    );
    const ws = await waitWorkspace(api, caseID, accepted.id, accepted.attempt_id, ["partial"]);
    expect(ws.run.state).toBe("partial");
    expect(ws.run.partial_reason).toBeTruthy();
    expect(ws.review_attempts?.attempt.id).toBe(accepted.attempt_id);
    expect(ws.findings).toEqual([]);
    expect(ws.evaluations).toHaveLength(1);
    const result = evaluation(ws, "single-payment-terms-v2");
    expect(result.reason_code).toBe("payment_terms_observed");
    expect(result.finding_id).toBeNull();
    expect(result.evidence).toHaveLength(4);
    const frozen = ws.documents.find((document) => document.id === documentID)!;
    expect(frozen.text).toBe(source);
    const parsed = (await detail(api, caseID)).documents.find(
      (document) => document.id === documentID,
    )?.parsed_document;
    expect(parsed?.id).toBe(frozen.parsed_document_id);
    expect(ws.snapshot?.document_ids).toContain(documentID);
    expect(ws.review_attempts?.attempt.parsed_document_ids).toContain(frozen.parsed_document_id);
    expect(parsed?.normalized_digest).toBe(createHash("sha256").update(frozen.text!).digest("hex"));
    for (const anchor of result.evidence!) {
      expect(anchor.status).toBe("located");
      expect(anchor.document_version_id).toBe(documentID);
      expect(anchor.parsed_document_id).toBe(frozen.parsed_document_id);
      if (anchor.normalized_digest !== null)
        expect(anchor.normalized_digest).toBe(parsed?.normalized_digest);
      expect(anchor.observation_labels?.length).toBeGreaterThan(0);
      expect(anchor.text_offset).not.toBeNull();
      expect(
        Array.from(frozen.text!).slice(anchor.text_offset!.start, anchor.text_offset!.end).join(""),
      ).toBe(anchor.quote);
    }
    const reread = await waitWorkspace(api, caseID, accepted.id, accepted.attempt_id, ["partial"]);
    expect(reread.snapshot).toEqual(ws.snapshot);
    expect(reread.documents).toEqual(ws.documents);
    expect(reread.evaluations).toEqual(ws.evaluations);
    await page.goto(
      `${webURL}/cases/${caseID}/reviews/${accepted.id}?attempt_id=${accepted.attempt_id}`,
    );
    await page.getByRole("button", { name: "单合同预审已结束 · 待判断 0" }).click();
    const coverage = page.getByRole("dialog").getByRole("region", { name: "本次单合同预审范围" });
    await expect(coverage.getByText("付款与结算原文", { exact: true })).toBeVisible();
    await expect(coverage.getByText("已定位原文", { exact: true })).toBeVisible();
    await expect(coverage.getByText("范围外，未执行", { exact: true })).toBeVisible();
    const report = await body(
      await api.post(`${apiURL}/api/cases/${caseID}/reports`, {
        headers: { ...(await coreCommandHeaders(api)), "Idempotency-Key": randomUUID() },
        data: { run_id: accepted.id, attempt_id: accepted.attempt_id },
      }),
      201,
    );
    expect(report.run_id).toBe(accepted.id);
    expect(report.attempt_id).toBe(accepted.attempt_id);
    const snapshot = await body(
      await api.get(`${apiURL}/api/cases/${caseID}/reports/${report.id}?format=json`),
    );
    expect(record(snapshot.attempt).id).toBe(accepted.attempt_id);
    expect(record(snapshot.attempt).state).toBe("partial");
    expect(snapshot.coverage_notice).toContain("仅核对主合同中可识别的付款比例");
    expect(snapshot.coverage_notice).toContain("跨材料比对、正式制度审查及其他风险未执行");
    expect(
      snapshot.findings === null ||
        (Array.isArray(snapshot.findings) && snapshot.findings.length === 0),
    ).toBe(true);
    expect(rows(snapshot.evaluations)).toHaveLength(1);
  },
);
