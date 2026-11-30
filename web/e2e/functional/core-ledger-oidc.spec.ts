// File metadata (manifest mirror):
// Purpose: Exercises authenticated OIDC contract approval and fulfillment ledger workflows through the live browser.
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
  apiURL,
  webURL,
  adminURL,
  body,
  record,
  rows,
  coreCommandHeaders,
  createCase,
  operations,
} from "./helpers";

function requiredID(value: unknown, name: string): string {
  if (typeof value !== "string" || !value.trim()) throw new Error(`Missing ${name}`);
  return value;
}

test(
  "OIDC approval, signing and reminder delivery preserve the contract revision",
  {
    tag: ["@core-live", "@core-approval-oidc"],
    ...operations(
      "createContractDraft",
      "freezeContractVersion",
      "submitContractApproval",
      "decideApprovalTask",
      "registerContractSigning",
      "listContractPayments",
      "listContractReminders",
      "createContractReminder",
      "listReminderInbox",
      "checkContractPaymentEligibility",
      "createContractDelivery",
      "listContractDeliveries",
      "createContractAcceptance",
      "listContractAcceptances",
    ),
  },
  async ({ browser }) => {
    const initiator = await browser.newContext();
    const admin = await browser.newContext();
    const reviewer = await browser.newContext();
    try {
      const page = await initiator.newPage();
      await page.goto(`${webURL}/login`);
      await page.getByRole("link", { name: "企业单点登录" }).click();
      await expect(page.getByRole("button", { name: "头像菜单" })).toBeVisible();
      expect(record((await body(await page.request.get(`${apiURL}/api/session`))).actor).id).toBe(
        "ledger-initiator",
      );
      const adminPage = await admin.newPage();
      await adminPage.goto(adminURL);
      await adminPage.getByRole("link", { name: "企业单点登录" }).click();
      await adminPage.waitForURL(/\/admin$/);
      await adminPage.goto(adminURL);
      await expect(adminPage.getByText("ledger-admin", { exact: true })).toBeVisible();
      expect(
        record((await body(await admin.request.get(`${apiURL}/api/session?audience=admin`))).actor)
          .id,
      ).toBe("ledger-admin");
      const reviewPage = await reviewer.newPage();
      await reviewPage.goto(`${webURL}/login`);
      await reviewPage.getByRole("link", { name: "企业单点登录" }).click();
      await expect(reviewPage.getByRole("button", { name: "头像菜单" })).toBeVisible();
      expect(
        record((await body(await reviewer.request.get(`${apiURL}/api/session`))).actor).id,
      ).toBe("ledger-reviewer");
      const adminHeaders = await coreCommandHeaders(admin.request, "admin");
      const nodes = [
        "department_head",
        "business_domain",
        "internal_control",
        "legal_counsel",
        "legal_officer",
        "business_leader",
        "handler_final_check",
      ].map((node_code, i) => ({
        node_code,
        title: `审批节点${i + 1}`,
        role_code: `role_ledger_${i}`,
        final: i === 6,
      }));
      await body(
        await admin.request.post(`${apiURL}/api/admin/contract-workflow/templates`, {
          headers: adminHeaders,
          data: {
            template_id: "clm-ledger",
            template_version: "1",
            name: "核心会签",
            start_action: "submit_contract",
            start_action_is_approval_node: false,
            execution: "sequential",
            nodes,
          },
        }),
        201,
      );
      for (const node of nodes)
        await body(
          await admin.request.put(`${apiURL}/api/admin/contract-workflow/roles/${node.role_code}`, {
            headers: adminHeaders,
            data: { bindings: [{ org_scope: "", user_ids: ["ledger-reviewer"] }] },
          }),
        );
      const headers = async () => ({
        ...(await coreCommandHeaders(page.request)),
        "Idempotency-Key": randomUUID(),
      });
      const name = `会签合同 ${randomUUID()}`;
      const itemID = randomUUID();
      const plannedDate = new Date(Date.now() - 86_400_000).toISOString().slice(0, 10);
      const draft = {
        contract: {
          name,
          currency: "CNY",
          amount: "100000.00",
          settlement_mode: "fixed_total",
          prices_include_tax: true,
        },
        items: [
          {
            item_id: itemID,
            name: "交换机",
            quantity: "10.000000",
            unit: "台",
            unit_price: "10000.0000",
            line_amount: "100000.00",
          },
        ],
        funding: [{ nature: "self", channel: "unit", amount: "100000.00" }],
        payments: [
          {
            sequence: 1,
            is_advance: false,
            condition: { type: "all_goods_accepted", due_rule: { trigger: "acceptance_passed" } },
            planned_date: plannedDate,
            amount: "100000.00",
            advance_amount: "0.00",
            unit_amount: "100000.00",
            fiscal_amount: "0.00",
          },
        ],
      };
      const created = await body(
        await page.request.post(`${apiURL}/api/contracts`, {
          headers: await headers(),
          data: { expected_row_version: 0, authority_mode: "native", draft },
        }),
        201,
      );
      const id = requiredID(record(created.summary).contract_id, "contract ID");
      const base = `${apiURL}/api/contracts/${id}`;
      const caseID = await createCase(page.request, "会签来源");
      const frozen = await body(
        await page.request.post(`${base}/revisions`, {
          headers: await headers(),
          data: { expected_row_version: 1, case_id: caseID },
        }),
        201,
      );
      const revisionID = requiredID(record(frozen.version).contract_revision_id, "revision ID");
      const submitted = await body(
        await page.request.post(`${base}/submissions`, {
          headers: await headers(),
          data: { expected_row_version: frozen.row_version },
        }),
        201,
      );
      const round = record(submitted.round);
      expect(round.contract_revision_id).toBe(revisionID);
      const roundID = requiredID(round.approval_round_id, "approval round ID");
      const tasks = rows(submitted.tasks);
      expect(tasks).toHaveLength(nodes.length);
      const task = tasks[0];
      if (!task) throw new Error("Submitted approval has no tasks");
      expect(task.assignee_user_ids).toEqual(["ledger-reviewer"]);
      const taskID = requiredID(task.approval_task_id, "approval task ID");
      const inbox = await body(
        await reviewer.request.get(`${apiURL}/api/approval-tasks?view=todo`),
      );
      expect(rows(inbox.items)).toContainEqual(
        expect.objectContaining({
          task_id: taskID,
          contract_id: id,
          contract_revision_id: revisionID,
          approval_round_id: roundID,
          assignee_subject_id: "ledger-reviewer",
        }),
      );
      await reviewPage.goto(`${webURL}/workbench/approvals`);
      await reviewPage.getByText(name, { exact: true }).click();
      const dialog = reviewPage.getByRole("dialog", { name: "会签详情" });
      await dialog.getByLabel("审批意见或退回理由").fill("验收同意");
      const refused = reviewPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === `/api/approval-tasks/${taskID}/decisions` &&
          r.request().method() === "POST" &&
          r.status() === 403,
      );
      const issued = reviewPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === `/api/approval-tasks/${taskID}/credentials` &&
          r.request().method() === "POST",
      );
      const decisionResponse = reviewPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === `/api/approval-tasks/${taskID}/decisions` &&
          r.request().method() === "POST" &&
          r.status() === 201,
      );
      await dialog.getByRole("button", { name: "同意通过" }).click();
      expect((await refused).status()).toBe(403);
      expect((await issued).status()).toBe(201);
      const decision = await body(await decisionResponse, 201);
      expect(decision.decision).toBe("approve");
      const history = await body(await page.request.get(`${base}/approval-rounds/${roundID}`));
      expect(record(history.round)).toMatchObject({
        contract_revision_id: revisionID,
        initiated_by: "ledger-initiator",
      });
      expect(rows(history.decisions)).toContainEqual(
        expect.objectContaining({
          task_id: taskID,
          actor_subject_id: "ledger-reviewer",
          action: "approve",
          opinion: "验收同意",
        }),
      );
      await reviewPage.reload();
      const done = await body(await reviewer.request.get(`${apiURL}/api/approval-tasks?view=done`));
      expect(rows(done.items)).toContainEqual(
        expect.objectContaining({
          task_id: taskID,
          contract_revision_id: revisionID,
          decision_actor_subject_id: "ledger-reviewer",
          decision_action: "approve",
        }),
      );
      let lastDecision = decision;
      for (const next of tasks.slice(1)) {
        const nextID = requiredID(next.approval_task_id, "approval task ID");
        const currentRound = record(lastDecision.round);
        const reviewerHeaders = async () => ({
          ...(await coreCommandHeaders(reviewer.request)),
          "Idempotency-Key": randomUUID(),
        });
        const credential = await body(
          await reviewer.request.post(`${apiURL}/api/approval-tasks/${nextID}/credentials`, {
            headers: await coreCommandHeaders(reviewer.request),
            data: {},
          }),
          201,
        );
        lastDecision = await body(
          await reviewer.request.post(`${apiURL}/api/approval-tasks/${nextID}/decisions`, {
            headers: await reviewerHeaders(),
            data: {
              decision: "approve",
              comment: "合成会签通过",
              expected_round_row_version: currentRound.row_version,
              credential: credential.credential,
            },
          }),
          201,
        );
        expect(record(lastDecision.task).approval_task_id).toBe(nextID);
      }
      expect(record(lastDecision.round).state).toBe("approved");
      const content = Buffer.from("合成签署证据");
      const digest = createHash("sha256").update(content).digest("hex");
      const uploaded = await body(
        await page.request.post(`${apiURL}/api/cases/${caseID}/documents`, {
          headers: await headers(),
          multipart: {
            role: "attachment",
            file: { name: "signed.txt", mimeType: "text/plain", buffer: content },
          },
        }),
        201,
      );
      const signing = await body(
        await page.request.post(`${base}/registrations`, {
          headers: await headers(),
          data: {
            expected_row_version: lastDecision.row_version,
            baseline_revision_id: revisionID,
            signing_date: new Date().toISOString().slice(0, 10),
            signed_evidence: {
              material_id: uploaded.material_id,
              material_version_id: uploaded.id,
              sha256: digest,
              purpose: "signed_contract",
            },
            signed_content: draft,
            manual_comparison: {
              confirmed: true,
              signed_material_digest: digest,
              contract_revision_id: revisionID,
              scope: "all_structured_business_fields_and_restricted_fields",
            },
            parties: [{ role: "buyer", name: "合成采购方" }],
          },
        }),
        201,
      );
      expect(signing.contract_revision_id).toBe(revisionID);
      expect(signing.contract_state).toBe("registered");
      const registered = await body(await page.request.get(base));
      expect(record(registered.summary)).toMatchObject({ contract_state: "registered" });
      expect(registered.current_revision_id).toBe(revisionID);
      expect(signing.registered_by).toBe("ledger-initiator");
      const paymentsResponse = await page.request.get(`${base}/payments`);
      expect(paymentsResponse.status()).toBe(200);
      expect(rows(await paymentsResponse.json())).toEqual([
        expect.objectContaining({
          contract_id: id,
          contract_revision_id: revisionID,
          payment_sequence: 1,
          planned_amount: "100000.00",
          net_paid: "0.00",
          state: "unknown",
          receipts: [],
        }),
      ]);
      const plans = await body(await page.request.get(`${base}/reminders`));
      expect(plans.contract_revision_id).toBe(revisionID);
      expect(rows(plans.plans)).toContainEqual(
        expect.objectContaining({
          kind: "payment",
          sequence: 1,
          planned_date: plannedDate,
        }),
      );
      const reminder = await body(
        await page.request.post(`${base}/reminders`, {
          headers: await headers(),
          data: {
            contract_revision_id: revisionID,
            plan_kind: "payment",
            plan_sequence: 1,
            timezone: "UTC",
            recipient_id: "ledger-initiator",
            lead_days: 0,
            expected_contract_row_version: signing.row_version,
          },
        }),
        201,
      );
      expect(reminder).toMatchObject({
        contract_id: id,
        contract_revision_id: revisionID,
        plan_kind: "payment",
        plan_sequence: 1,
        recipient_id: "ledger-initiator",
      });
      const reloaded = await body(await page.request.get(`${base}/reminders`));
      expect(rows(reloaded.reminders)).toContainEqual(
        expect.objectContaining({
          reminder_id: reminder.reminder_id,
          contract_revision_id: revisionID,
        }),
      );
      await expect
        .poll(
          async () =>
            rows((await body(await page.request.get(`${apiURL}/api/reminders`))).items).filter(
              (item) => item.reminder_id === reminder.reminder_id,
            ),
          { timeout: 15000 },
        )
        .toEqual([
          expect.objectContaining({
            reminder_id: reminder.reminder_id,
            contract_id: id,
            contract_revision_id: revisionID,
            plan_kind: "payment",
            plan_sequence: 1,
          }),
        ]);
      const otherInbox = await body(await reviewer.request.get(`${apiURL}/api/reminders`));
      expect(
        rows(otherInbox.items).filter((item) => item.reminder_id === reminder.reminder_id),
      ).toEqual([]);
      const delivered = await body(await page.request.get(`${base}/reminders`));
      expect(rows(delivered.reminders)).toContainEqual(
        expect.objectContaining({
          reminder_id: reminder.reminder_id,
          recipient_id: "ledger-initiator",
          status: "delivered",
        }),
      );
      await test.step("Record delivery and acceptance before payment eligibility", async () => {
        const latest = await body(await page.request.get(base));
        const blocked = await body(
          await page.request.post(`${base}/payment-eligibility-checks`, {
            headers: await headers(),
            data: {
              contract_revision_id: revisionID,
              payment_sequence: 1,
              expected_row_version: record(latest.summary).row_version,
            },
          }),
          201,
        );
        expect(blocked).toMatchObject({
          contract_id: id,
          contract_revision_id: revisionID,
          payment_sequence: 1,
          status: "blocked",
          initiates_payment: false,
        });
        expect(Array.isArray(blocked.reasons) && blocked.reasons.length > 0).toBe(true);

        const evidenceBytes = Buffer.from("合成设备交付与验收凭证");
        const evidenceDigest = createHash("sha256").update(evidenceBytes).digest("hex");
        const material = await body(
          await page.request.post(`${apiURL}/api/cases/${caseID}/documents`, {
            headers: await headers(),
            multipart: {
              role: "attachment",
              file: { name: "delivery.txt", mimeType: "text/plain", buffer: evidenceBytes },
            },
          }),
          201,
        );
        const evidence = {
          material_id: material.material_id,
          material_version_id: material.id,
          sha256: evidenceDigest,
        };
        const delivery = await body(
          await page.request.post(`${base}/deliveries`, {
            headers: await headers(),
            data: {
              expected_row_version: blocked.contract_row_version,
              contract_revision_id: revisionID,
              item_id: itemID,
              batch_reference: "synthetic-batch-10",
              quantity: "10.000000",
              actual_at: new Date().toISOString(),
              location: "合成仓库",
              evidence: [{ ...evidence, purpose: "supporting" }],
            },
          }),
          201,
        );
        expect(delivery).toMatchObject({
          contract_id: id,
          contract_revision_id: revisionID,
          item_id: itemID,
          quantity: "10.000000",
          recorded_by: "ledger-initiator",
        });
        expect(rows(delivery.evidence)).toContainEqual(
          expect.objectContaining({
            material_id: material.material_id,
            material_version_id: material.id,
            digest: evidenceDigest,
          }),
        );
        const deliveries = await body(await page.request.get(`${base}/deliveries`));
        expect(rows(deliveries.items)).toContainEqual(
          expect.objectContaining({
            delivery_id: delivery.delivery_id,
            contract_revision_id: revisionID,
            quantity: "10.000000",
          }),
        );
        const acceptance = await body(
          await page.request.post(`${base}/acceptances`, {
            headers: await headers(),
            data: {
              expected_row_version: deliveries.row_version,
              contract_revision_id: revisionID,
              delivery_id: delivery.delivery_id,
              scope_start: "0",
              scope_end: "10.000000",
              accepted_quantity: "10.000000",
              actual_at: new Date().toISOString(),
              standard: "按合成合同验收",
              evidence: [{ ...evidence, purpose: "acceptance" }],
            },
          }),
          201,
        );
        expect(acceptance).toMatchObject({
          contract_id: id,
          contract_revision_id: revisionID,
          delivery_id: delivery.delivery_id,
          item_id: itemID,
          accepted_quantity: "10.000000",
          failed_quantity: "0.000000",
          result: "passed",
          recorded_by: "ledger-initiator",
        });
        const acceptances = await body(await page.request.get(`${base}/acceptances`));
        expect(rows(acceptances.items)).toContainEqual(
          expect.objectContaining({
            acceptance_id: acceptance.acceptance_id,
            contract_revision_id: revisionID,
            delivery_id: delivery.delivery_id,
          }),
        );
        expect(rows(acceptances.summary)).toContainEqual(
          expect.objectContaining({
            contract_revision_id: revisionID,
            item_id: itemID,
            delivered_quantity: "10.000000",
            qualified_quantity: "10.000000",
          }),
        );
        const eligible = await body(
          await page.request.post(`${base}/payment-eligibility-checks`, {
            headers: await headers(),
            data: {
              contract_revision_id: revisionID,
              payment_sequence: 1,
              expected_row_version: acceptances.row_version,
            },
          }),
          201,
        );
        expect(eligible).toMatchObject({
          contract_id: id,
          contract_revision_id: revisionID,
          payment_sequence: 1,
          status: "eligible",
          initiates_payment: false,
        });
        const after = await page.request.get(`${base}/payments`);
        expect(after.status()).toBe(200);
        expect(rows(await after.json())).toEqual([
          expect.objectContaining({
            contract_id: id,
            contract_revision_id: revisionID,
            payment_sequence: 1,
            net_paid: "0.00",
            state: "unknown",
            receipts: [],
          }),
        ]);
      });
    } finally {
      await initiator.close();
      await admin.close();
      await reviewer.close();
    }
  },
);
