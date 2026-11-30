// File metadata (manifest mirror):
// Purpose: Exercises authenticated session and authorization boundaries through the live browser.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

import { test, expect, apiURL, uiLogin, login, detail, operations } from "./helpers";

test(
  "core session creates a persisted case and denies another organization",
  {
    tag: ["@core-live", "@core-governance"],
    ...operations("createSession", "createCase", "getCase"),
  },
  async ({ page, playwright }) => {
    await uiLogin(page);
    await page
      .getByRole("navigation", { name: "主导航" })
      .getByRole("link", { name: "案件", exact: true })
      .click();
    await page.getByRole("button", { name: "新建空白案件", exact: true }).click();
    const dialog = page.getByRole("dialog");
    const title = `核心验收 ${Date.now()}`;
    await dialog.getByLabel("案件名称", { exact: true }).fill(title);
    await dialog.getByRole("button", { name: "创建", exact: true }).click();
    await expect(page).toHaveURL(/\/cases\/case_[^/?#]+$/);
    const id = new URL(page.url()).pathname.split("/").at(-1)!;
    expect((await detail(page.request, id)).title).toBe(title);
    const other = await playwright.request.newContext();
    try {
      await login(other, "demo-otherorg-clerk", "otherorg-clerk-demo");
      expect([403, 404]).toContain((await other.get(`${apiURL}/api/cases/${id}`)).status());
    } finally {
      await other.dispose();
    }
  },
);
