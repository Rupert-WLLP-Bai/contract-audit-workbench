// File metadata (manifest mirror):
// Purpose: Exercises published governance templates and immutable generated document provenance through the live browser.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

import {
  test,
  expect,
  apiURL,
  adminURL,
  webURL,
  body,
  coreCommandHeaders,
  createCase,
  detail,
  login,
  uiLogin,
  operations,
} from "./helpers";
import { parseKnowledgeVersion } from "../../src/api/governed-knowledge";
import { randomUUID } from "node:crypto";

test(
  "published scoped template generates a draft with immutable provenance",
  {
    tag: ["@core-live", "@core-governance"],
    ...operations(
      "createGovernedKnowledge",
      "governedKnowledgeCommand",
      "getGovernedKnowledgeVersion",
      "createCase",
      "listTemplates",
      "generateDraft",
      "getCase",
      "getOriginal",
    ),
  },
  async ({ page, request }) => {
    test.setTimeout(180_000);
    page.setDefaultTimeout(30_000);
    const id = `core-template-${Date.now()}`;
    const text = "合同相对方：{{party}}。";
    await page.goto(adminURL);
    await page.getByLabel("账号", { exact: true }).fill("demo-admin");
    await page.getByLabel("密码", { exact: true }).fill("admin-demo");
    await page.getByRole("button", { name: "登录", exact: true }).click();
    await expect(page.getByRole("button", { name: "管理个人菜单" })).toBeVisible();
    const content = {
      knowledge_id: id,
      version: "1",
      kind: "template",
      title: `核心范本 ${id}`,
      body: text,
      summary: "生成合同草稿",
      source_type: "reference",
      source_reference: "合成验收范本",
      scope: { business_line: "ENT", scenario: "telecom_dedicated_line", contract_type: "service" },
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
    let version = parseKnowledgeVersion(
      await body(
        await page.request.post(`${apiURL}/api/admin/governed-knowledge`, {
          headers: {
            ...(await coreCommandHeaders(page.request, "admin")),
            "Idempotency-Key": randomUUID(),
          },
          data: { content },
        }),
        201,
      ),
    );
    expect(version.ref.knowledge_id).toBe(id);
    expect(version.status).toBe("draft");
    const base = `/api/admin/governed-knowledge/${id}/versions/${version.ref.version_id}`;
    await page.goto(
      `${new URL(adminURL).origin}/admin/governed-knowledge/${id}/versions/${version.ref.version_id}`,
    );
    await expect(page.getByRole("heading", { name: "治理操作", exact: true })).toBeVisible();
    for (const [button, status] of [
      ["提交", "submitted"],
      ["校验", "validated"],
      ["批准", "approved"],
      ["发布", "published"],
    ] as const) {
      await page.locator("#knowledge-action-reason").fill(`验收${button}`);
      const response = page.waitForResponse(
        (r) => r.request().method() === "POST" && new URL(r.url()).pathname === `${base}/commands`,
      );
      await page.getByRole("button", { name: new RegExp(button) }).click();
      expect((await response).status()).toBe(200);
      version = parseKnowledgeVersion(await body(await page.request.get(`${apiURL}${base}`)));
      expect(version.status).toBe(status);
      await expect(
        page.getByRole("status").filter({ hasText: `${button}操作已由服务端记录。` }),
      ).toBeVisible();
    }
    expect(version.active).toBe(true);
    expect(version.approval_actor_id).toBe("demo-admin");
    const frozen = version.ref;
    await login(request);
    const caseID = await createCase(request, "范本来源", true);
    await uiLogin(page);
    await page.goto(`${webURL}/cases/${caseID}`);
    await page.getByText("展开模板生成", { exact: true }).click();
    const selector = page.getByLabel("选择模板", { exact: true });
    await selector.click();
    await page
      .locator(".ant-select-item-option:visible")
      .filter({ hasText: content.title })
      .click();
    await page.getByLabel("相对方（必填）", { exact: true }).fill("合成甲公司");
    const generated = page.waitForResponse(
      (r) =>
        r.request().method() === "POST" &&
        new URL(r.url()).pathname === `/api/cases/${caseID}/generations`,
    );
    await page.getByRole("button", { name: "生成待审草稿", exact: true }).click();
    const response = await generated;
    expect(response.status()).toBe(201);
    const receipt = await response.json();
    expect(receipt).toMatchObject({
      template_id: id,
      template_version: frozen.version_id,
      template_digest: frozen.content_sha256,
    });
    const original = `${apiURL}/api/cases/${caseID}/documents/${receipt.document_id}/original`;
    const before = await request.get(original);
    expect(before.status()).toBe(200);
    expect(await before.text()).toBe("合同相对方：合成甲公司。");
    await page.reload();
    const persisted = await detail(request, caseID);
    expect(persisted.generations).toContainEqual(
      expect.objectContaining({
        id: receipt.id,
        document_id: receipt.document_id,
        template_id: id,
        template_version: frozen.version_id,
        template_digest: frozen.content_sha256,
      }),
    );
    expect(await (await request.get(original)).text()).toBe("合同相对方：合成甲公司。");
    await page.goto(adminURL);
    await expect(page.getByRole("button", { name: "管理个人菜单" })).toBeVisible();
    const text2 = "第二版相对方：{{party}}。";
    let second = parseKnowledgeVersion(
      await body(
        await page.request.post(`${apiURL}/api/admin/governed-knowledge`, {
          headers: {
            ...(await coreCommandHeaders(page.request, "admin")),
            "Idempotency-Key": randomUUID(),
          },
          data: {
            content: {
              ...content,
              version: "2",
              body: text2,
              template: { ...content.template, body: text2 },
            },
          },
        }),
        201,
      ),
    );
    const base2 = `/api/admin/governed-knowledge/${id}/versions/${second.ref.version_id}`;
    expect(second.ref.version_id).not.toBe(frozen.version_id);
    expect(second.ref.content_sha256).not.toBe(frozen.content_sha256);
    await page.goto(
      `${new URL(adminURL).origin}/admin/governed-knowledge/${id}/versions/${second.ref.version_id}`,
    );
    for (const [button, status] of [
      ["提交", "submitted"],
      ["校验", "validated"],
      ["批准", "approved"],
      ["发布", "published"],
    ] as const) {
      await page.locator("#knowledge-action-reason").fill(`验收第二版${button}`);
      const command = page.waitForResponse(
        (r) => r.request().method() === "POST" && new URL(r.url()).pathname === `${base2}/commands`,
      );
      await page.getByRole("button", { name: new RegExp(button) }).click();
      expect((await command).status()).toBe(200);
      second = parseKnowledgeVersion(await body(await page.request.get(`${apiURL}${base2}`)));
      expect(second.status).toBe(status);
      await expect(
        page.getByRole("status").filter({ hasText: `${button}操作已由服务端记录。` }),
      ).toBeVisible();
    }
    expect(second.active).toBe(true);
    const prior = parseKnowledgeVersion(await body(await page.request.get(`${apiURL}${base}`)));
    expect(prior.ref).toEqual(frozen);
    expect(prior.content.body).toBe(text);
    expect(prior.active).toBe(false);
    expect((await detail(request, caseID)).generations).toContainEqual(
      expect.objectContaining({
        id: receipt.id,
        document_id: receipt.document_id,
        template_id: id,
        template_version: frozen.version_id,
        template_digest: frozen.content_sha256,
      }),
    );
    expect(await (await request.get(original)).text()).toBe("合同相对方：合成甲公司。");
  },
);
