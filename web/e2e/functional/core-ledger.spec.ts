// File metadata (manifest mirror):
// Purpose: Exercises contract ledger and payment eligibility workflows through the live browser.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

import { randomUUID } from "node:crypto";
import {
  test,
  expect,
  apiURL,
  webURL,
  uiLogin,
  login,
  body,
  record,
  coreCommandHeaders,
  createCase,
  operations,
} from "./helpers";

test(
  "contract draft and immutable issued versions survive updates",
  {
    tag: ["@core-live", "@core-ledger"],
    ...operations(
      "createContractDraft",
      "replaceContractDraft",
      "freezeContractVersion",
      "getContractVersion",
    ),
  },
  async ({ page, playwright }) => {
    await uiLogin(page);
    await page.goto(`${webURL}/contracts`);
    await page.getByRole("button", { name: "新建合同草稿", exact: true }).click();
    const name = `核心台账 ${randomUUID()}`;
    await page.getByLabel("合同名称", { exact: true }).fill(name);
    const createdResponse = page.waitForResponse(
      (r) => new URL(r.url()).pathname === "/api/contracts" && r.request().method() === "POST",
    );
    await page.getByRole("button", { name: "保存草稿", exact: true }).click();
    const created = await body(await createdResponse, 201);
    const summary = record(created.summary);
    const id = String(summary.contract_id);
    expect(id).toMatch(/^[0-9a-f-]{36}$/);
    expect(summary.row_version).toBe(1);
    expect(summary.contract_state).toBe("draft");
    const base = `${apiURL}/api/contracts/${id}`;
    const headers = async () => ({
      ...(await coreCommandHeaders(page.request)),
      "Idempotency-Key": randomUUID(),
    });
    const draft = {
      contract: {
        name,
        currency: "CNY",
        amount: "100000.00",
        settlement_mode: "fixed_total",
        prices_include_tax: true,
      },
      supplier: {
        name: "示例供应商有限公司",
        bank_account: "6222000000000001",
        payee_name: "示例供应商有限公司",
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
    const replaced = await body(
      await page.request.put(`${base}/draft`, {
        headers: await headers(),
        data: { expected_row_version: 1, replacement_draft: draft },
      }),
    );
    expect(record(replaced.summary).row_version).toBe(2);
    const stale = await page.request.put(`${base}/draft`, {
      headers: await headers(),
      data: { expected_row_version: 1, replacement_draft: draft },
    });
    expect(stale.status()).toBe(409);
    const caseID = await createCase(page.request, "台账来源");
    const frozen = await body(
      await page.request.post(`${base}/revisions`, {
        headers: await headers(),
        data: { expected_row_version: 2, case_id: caseID },
      }),
      201,
    );
    const version = record(frozen.version);
    const revisionID = String(version.contract_revision_id);
    expect(version.revision_number).toBe(1);
    expect(version.frozen_by).toBe("demo-admin");
    expect(frozen.current_revision_id).toBe(revisionID);
    expect(frozen.row_version).toBe(3);
    const snapshot = await body(await page.request.get(`${base}/revisions/${revisionID}`));
    expect(record(record(snapshot.draft).contract).name).toBe(name);
    const changedName = `${name} 更新`;
    const updated = await body(
      await page.request.put(`${base}/draft`, {
        headers: await headers(),
        data: {
          expected_row_version: 3,
          replacement_draft: { ...draft, contract: { ...draft.contract, name: changedName } },
        },
      }),
    );
    expect(record(updated.summary).row_version).toBe(4);
    const persisted = await body(await page.request.get(base));
    expect(record(record(persisted.draft).contract).name).toBe(changedName);
    const original = await body(await page.request.get(`${base}/revisions/${revisionID}`));
    expect(original).toEqual(snapshot);
    await page.reload();
    await page.getByRole("tab", { name: "我的草稿", exact: true }).click();
    await expect(
      page
        .getByRole("complementary", { name: "我的合同草稿" })
        .getByText(changedName, { exact: true }),
    ).toBeVisible();

    const admin = await playwright.request.newContext();
    const reviewer = await playwright.request.newContext();
    try {
      await login(admin, "demo-admin", "admin-demo", "admin");
      await login(reviewer, "demo-reviewer", "reviewer-demo");
      const adminHeaders = await coreCommandHeaders(admin, "admin");
      const codes = [
        "department_head",
        "business_domain",
        "internal_control",
        "legal_counsel",
        "legal_officer",
        "business_leader",
        "handler_final_check",
      ];
      const nodes = codes.map((node_code, index) => ({
        node_code,
        title: `节点${index + 1}`,
        role_code: `role_live_${index}`,
        final: index === 6,
      }));
      await body(
        await admin.post(`${apiURL}/api/admin/contract-workflow/templates`, {
          headers: adminHeaders,
          data: {
            template_id: "clm-live",
            template_version: "1",
            name: "核心验收会签",
            start_action: "submit_contract",
            start_action_is_approval_node: false,
            execution: "sequential",
            nodes,
          },
        }),
        201,
      );
      for (const node of nodes) {
        await body(
          await admin.put(`${apiURL}/api/admin/contract-workflow/roles/${node.role_code}`, {
            headers: adminHeaders,
            data: { bindings: [{ org_scope: "", user_ids: ["demo-reviewer"] }] },
          }),
        );
      }
      const second = await body(
        await page.request.post(`${base}/revisions`, {
          headers: await headers(),
          data: { expected_row_version: 4, case_id: caseID },
        }),
        201,
      );
      const secondID = String(record(second.version).contract_revision_id);
      expect(second.current_revision_id).toBe(secondID);
      expect(record(second.version).revision_number).toBe(2);
      const rejected = await page.request.post(`${base}/submissions`, {
        headers: await headers(),
        data: { expected_row_version: second.row_version },
      });
      expect(rejected.status()).toBe(409);
      expect(record((await rejected.json()).error)).toMatchObject({ code: "conflict" });
      const afterRejection = await body(await page.request.get(base));
      expect(record(afterRejection.summary).row_version).toBe(second.row_version);
      expect((await body(await page.request.get(`${base}/approval-rounds`))).items).toEqual([]);
    } finally {
      await admin.dispose();
      await reviewer.dispose();
    }
  },
);
