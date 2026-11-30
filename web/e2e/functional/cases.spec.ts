// File metadata (manifest mirror):
// Purpose: Exercises the cases and materials entry and authorized case workflows through the client UI and API, including case creation, material handling and history.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-30
// Revision: r7
// Copyright: See LICENSE
// End file metadata.

import {
  test,
  expect,
  operations,
  apiURL,
  webURL,
  body,
  uiLogin,
  detail,
  createCase,
} from "./helpers";
import { parseCaseList } from "../../src/api/parse";

test(
  "case UI creates, searches, filters, sorts and opens a real case",
  operations("createCase", "listCases", "getCase"),
  async ({ page }) => {
    await uiLogin(page);
    await page
      .getByRole("navigation", { name: "主导航" })
      .getByRole("link", { name: "案件", exact: true })
      .click();
    await page.getByRole("button", { name: "新建空白案件", exact: true }).click();
    const dialog = page.getByRole("dialog");
    const title = `Playwright 案件 ${Date.now()}`;
    await dialog.getByLabel("案件名称", { exact: true }).fill(title);
    await expect(dialog.getByText("服务合同", { exact: true })).toBeVisible();
    await dialog.getByRole("button", { name: "创建", exact: true }).click();
    await expect(page).toHaveURL(/\/cases\/case_[^/?#]+$/);
    await expect(page.getByRole("heading", { name: title, exact: true })).toBeVisible();
    const caseID = new URL(page.url()).pathname.split("/").at(-1)!;
    const created = await detail(page.request, caseID);
    expect(created.title).toBe(title);
    expect(created.business_line).toBe("ENT");
    expect(created.scenario).toBe("telecom_dedicated_line");
    await page
      .getByRole("navigation", { name: "面包屑导航" })
      .getByRole("link", { name: "案件", exact: true })
      .click();
    await page.getByLabel("搜索案件", { exact: true }).fill(title);
    const row = page.getByRole("row").filter({ hasText: title });
    await expect(row.getByRole("link")).toHaveCount(1);
    await page.getByRole("button", { name: "状态与类型" }).click();
    const run = page.getByRole("combobox", { name: "运行状态" });
    await run.click();
    await page.getByTitle("失败", { exact: true }).click();
    await expect(row).toHaveCount(0);
    await run.click();
    await page.getByTitle("全部运行状态", { exact: true }).click();
    await page.getByRole("button", { name: "状态与类型" }).click();
    await page.getByRole("columnheader", { name: /案件/ }).click();
    await expect(page.locator('th[aria-sort="ascending"]')).toContainText("案件");
    await page.getByRole("columnheader", { name: /案件/ }).click();
    await expect(page.locator('th[aria-sort="descending"]')).toContainText("案件");
    await row.getByRole("link").click();
    await expect(page.getByRole("heading", { name: title, exact: true })).toBeVisible();
    const list = parseCaseList(await body(await page.request.get(`${apiURL}/api/cases`)));
    expect(list.find((item) => item.id === caseID)?.title).toBe(title);
  },
);

test(
  "material UI uploads TXT and MD, exact originals, reparse and superseded versions",
  {
    tag: ["@core-live", "@core-documents"],
    ...operations("uploadDocument", "getOriginal", "reparseDocument", "getCase"),
  },
  async ({ page }) => {
    await uiLogin(page);
    const caseID = await createCase(page.request, "原件历史");
    await page.goto(`${webURL}/cases/${caseID}`);
    const originalText = "采购文件要求质保36个月。😀\r\n合同总价100万元。";
    async function register(role: string, filename: string, text: string, replace = false) {
      await page.getByLabel("材料角色", { exact: true }).click();
      await page
        .getByTitle(role === "procurement" ? "采购文件" : "拟签合同", { exact: true })
        .last()
        .click();
      if (replace) {
        await page.getByLabel("材料操作", { exact: true }).click();
        await page.getByTitle("替换选中的材料", { exact: true }).last().click();
      }
      await page
        .getByLabel("文件", { exact: true })
        .setInputFiles({ name: filename, mimeType: "text/plain", buffer: Buffer.from(text) });
      const saved = page.waitForResponse(
        (response) =>
          response.request().method() === "POST" &&
          response.url().endsWith(`/cases/${caseID}/documents`),
      );
      await page
        .getByRole("button", { name: replace ? "替换材料" : "新增材料", exact: true })
        .click();
      expect((await saved).status()).toBe(201);
      await expect(page.getByText(filename, { exact: true })).toBeVisible();
    }
    await register("procurement", "合成采购.txt", originalText);
    await register("draft_contract", "拟签.md", "拟签合同约定质保24个月。");
    const first = await detail(page.request, caseID);
    const doc = first.documents.find((item) => item.filename === "合成采购.txt")!;
    expect(doc.parse_status).toBe("ready");
    const bytes = await page.request.get(
      `${apiURL}/api/cases/${caseID}/documents/${doc.id}/original`,
    );
    expect(await bytes.body()).toEqual(Buffer.from(originalText));
    expect(bytes.headers()["x-content-type-options"]).toBe("nosniff");
    const parsedID = doc.parsed_document?.id;
    await page.getByRole("button", { name: "重新解析 合成采购.txt", exact: true }).click();
    await expect
      .poll(
        async () =>
          (await detail(page.request, caseID)).documents.find((item) => item.id === doc.id)
            ?.parsed_document?.id,
      )
      .not.toBe(parsedID);
    await register("procurement", "修订采购.txt", "采购文件要求质保48个月。", true);
    const revised = await detail(page.request, caseID);
    expect(revised.documents.find((item) => item.id === doc.id)?.superseded).toBe(true);
    expect(revised.documents.find((item) => item.filename === "修订采购.txt")?.superseded).toBe(
      false,
    );
    const old = await page.request.get(
      `${apiURL}/api/cases/${caseID}/documents/${doc.id}/original`,
    );
    expect(await old.body()).toEqual(Buffer.from(originalText));
  },
);
