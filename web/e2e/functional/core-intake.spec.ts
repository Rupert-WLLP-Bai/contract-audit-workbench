// File metadata (manifest mirror):
// Purpose: Exercises real contract intake persistence and idempotent replay through the browser.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

import { test, expect, apiURL, uiLogin, detail, operations } from "./helpers";
import { parseCaseList } from "../../src/api/parse";

test(
  "home intake persists and replays one primary contract @core-live @core-intake",
  operations(
    "createSession",
    "createIntake",
    "getIntake",
    "getIntakeByKey",
    "listCases",
    "getCase",
    "getOriginal",
  ),
  async ({ page }) => {
    const title = `主合同接收 ${Date.now()}`;
    const original = Buffer.from("合成主合同：服务期限十二个月。\r\n质保三十六个月。\n", "utf8");
    await uiLogin(page);
    await page.getByRole("button", { name: "审一份合同", exact: true }).click();
    const dialog = page.getByRole("dialog", { name: "审一份合同" });
    await dialog
      .getByLabel("选择主合同文件")
      .setInputFiles({ name: "合成主合同.txt", mimeType: "text/plain", buffer: original });
    await dialog.getByLabel("案件名称").fill(title);
    const responsePromise = page.waitForResponse(
      (response) =>
        response.request().method() === "POST" &&
        new URL(response.url()).pathname === "/api/intakes",
    );
    await dialog.getByRole("button", { name: "开始建档" }).click();
    const response = await responsePromise;
    expect(response.status()).toBe(201);
    const receiptBytes = await response.body();
    const receipt = JSON.parse(receiptBytes.toString()) as {
      state: string;
      operation_id: string;
      case_id: string;
      document_id: string;
      material_id: string;
      material_version: number;
    };
    expect(receipt.state).toBe("completed");
    expect(receipt.operation_id).toMatch(/^intake_/);
    expect(receipt.material_version).toBe(1);
    for (const id of [
      receipt.operation_id,
      receipt.case_id,
      receipt.document_id,
      receipt.material_id,
    ]) {
      if (typeof id !== "string" || !id.trim()) throw new Error("Intake receipt is missing an ID");
    }
    const command = response.request();
    const headers = await command.allHeaders();
    const idempotencyKey = headers["idempotency-key"];
    const contextVersion = headers["x-context-version"];
    const csrfToken = headers["x-csrf-token"];
    if (!idempotencyKey || !contextVersion || !csrfToken)
      throw new Error("Intake command is missing required headers");
    const replay = await page.request.post(`${apiURL}/api/intakes`, {
      headers: {
        "idempotency-key": idempotencyKey,
        "x-context-version": contextVersion,
        "x-csrf-token": csrfToken,
      },
      multipart: {
        title,
        contract_type: "service",
        business_line: "ENT",
        scenario: "telecom_dedicated_line",
        file: { name: "合成主合同.txt", mimeType: "text/plain", buffer: original },
      },
    });
    expect(replay.status()).toBe(201);
    expect(await replay.body()).toEqual(receiptBytes);
    for (const path of [
      `/api/intakes/${receipt.operation_id}`,
      `/api/intakes?key=${encodeURIComponent(idempotencyKey)}`,
    ]) {
      const fetched = await page.request.get(`${apiURL}${path}`);
      expect(fetched.status()).toBe(200);
      expect(await fetched.body()).toEqual(receiptBytes);
    }
    const casesResponse = await page.request.get(`${apiURL}/api/cases`);
    expect(casesResponse.status()).toBe(200);
    expect(
      parseCaseList(await casesResponse.json())
        .filter((item) => item.title === title)
        .map((item) => item.id),
    ).toEqual([receipt.case_id]);
    const current = await detail(page.request, receipt.case_id);
    if (!current.materials || !current.material_versions)
      throw new Error("Case detail is missing materials or material versions");
    expect(current.documents).toHaveLength(1);
    const document = current.documents[0];
    if (!document) throw new Error("Case detail is missing its document");
    expect(document.id).toBe(receipt.document_id);
    expect(current.materials).toHaveLength(1);
    expect(current.materials[0]).toMatchObject({
      material_id: receipt.material_id,
      purpose: "primary_contract",
      role: "draft_contract",
      current_document_id: receipt.document_id,
      current_version: 1,
    });
    expect(current.material_versions).toHaveLength(1);
    expect(current.material_versions[0]).toMatchObject({
      material_id: receipt.material_id,
      document_id: receipt.document_id,
      version: 1,
    });
    expect(document.role).toBe("draft_contract");
    const file = await page.request.get(
      `${apiURL}/api/cases/${receipt.case_id}/documents/${receipt.document_id}/original`,
    );
    expect(file.status()).toBe(200);
    expect(await file.body()).toEqual(original);
    await expect(page).toHaveURL(new RegExp(`/cases/${receipt.case_id}`));
    await page.reload();
    await expect(page.getByText("合成主合同.txt", { exact: true })).toBeVisible();
  },
);
