import { randomUUID } from "node:crypto";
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

test(
  "OIDC approver sees and decides the submitted contract revision",
  {
    tag: ["@core-live", "@core-approval-oidc"],
    ...operations(
      "createContractDraft",
      "freezeContractVersion",
      "submitContractApproval",
      "decideApprovalTask",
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
            item_id: randomUUID(),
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
      const id = String(record(created.summary).contract_id);
      const base = `${apiURL}/api/contracts/${id}`;
      const caseID = await createCase(page.request, "会签来源");
      const frozen = await body(
        await page.request.post(`${base}/revisions`, {
          headers: await headers(),
          data: { expected_row_version: 1, case_id: caseID },
        }),
        201,
      );
      const revisionID = String(record(frozen.version).contract_revision_id);
      const submitted = await body(
        await page.request.post(`${base}/submissions`, {
          headers: await headers(),
          data: { expected_row_version: frozen.row_version },
        }),
        201,
      );
      const round = record(submitted.round);
      expect(round.contract_revision_id).toBe(revisionID);
      const task = rows(submitted.tasks)[0];
      expect(task.assignee_user_ids).toEqual(["ledger-reviewer"]);
      const taskID = String(task.approval_task_id);
      const inbox = await body(
        await reviewer.request.get(`${apiURL}/api/approval-tasks?view=todo`),
      );
      expect(rows(inbox.items)).toContainEqual(
        expect.objectContaining({
          task_id: taskID,
          contract_id: id,
          contract_revision_id: revisionID,
          approval_round_id: round.approval_round_id,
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
      const history = await body(
        await page.request.get(`${base}/approval-rounds/${round.approval_round_id}`),
      );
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
    } finally {
      await initiator.close();
      await admin.close();
      await reviewer.close();
    }
  },
);
