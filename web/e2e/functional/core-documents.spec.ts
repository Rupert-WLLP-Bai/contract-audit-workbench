// File metadata (manifest mirror):
// Purpose: Exercises real PDF, image OCR and DOCX document parsing, frozen citations and document versioning through the browser.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

import { createHash } from "node:crypto";
import {
  test,
  expect,
  apiURL,
  webURL,
  body,
  login,
  createCase,
  upload,
  fixture,
  detail,
  parseDocument,
  startReview,
  waitWorkspace,
  evaluation,
  operations,
  type APIRequestContext,
  type Page,
  type ReviewWorkspace,
} from "./helpers";

const docxMIME = "application/vnd.openxmlformats-officedocument.wordprocessingml.document";

function containerParserVersion(base: string) {
  if (process.env.E2E_OCR_PROFILE !== "mineru") return base;
  const profile = process.env.E2E_OCR_PROFILE_ID;
  if (!profile?.trim()) throw new Error("E2E_OCR_PROFILE_ID is required for MinerU");
  return `${base}+${profile}`;
}
test.use({ actionTimeout: 25_000 });
test.setTimeout(300_000);

async function original(api: APIRequestContext, caseID: string, documentID: string) {
  const response = await api.get(`${apiURL}/api/cases/${caseID}/documents/${documentID}/original`);
  expect(response.status()).toBe(200);
  return response.body();
}

async function uploadUI(
  page: Page,
  caseID: string,
  role: string,
  file: string,
  mimeType: string,
  bytes: Buffer,
) {
  await page.goto(`${webURL}/cases/${caseID}`);
  await page.getByLabel("材料角色", { exact: true }).click();
  await page.getByTitle(role, { exact: true }).last().click();
  await page
    .getByLabel("文件", { exact: true })
    .setInputFiles({ name: file, mimeType, buffer: bytes });
  const response = page.waitForResponse(
    (r) => r.request().method() === "POST" && r.url().endsWith(`/api/cases/${caseID}/documents`),
  );
  await page.getByRole("button", { name: "新增材料", exact: true }).click();
  const created = await body(await response, 201);
  expect(created.id).toMatch(/^doc_/);
  await expect(page.getByLabel("本次材料集合").getByText(file, { exact: true })).toBeVisible();
  return created.id as string;
}

async function frozen(
  api: APIRequestContext,
  caseID: string,
  ws: ReviewWorkspace,
  documentID: string,
) {
  const doc = ws.documents.find((item) => item.id === documentID);
  if (!doc?.parsed_document_id || doc.text === null)
    throw new Error(`Missing frozen source ${documentID}`);
  const version = (await detail(api, caseID)).material_versions?.find(
    (item) => item.document_id === documentID,
  );
  if (!version) throw new Error(`Missing material version ${documentID}`);
  const url = `${apiURL}/api/cases/${caseID}/materials/${version.material_id}/versions/${version.version}/parsed-documents`;
  const list = await body(await api.get(url));
  expect(list).toMatchObject({
    material_id: version.material_id,
    material_version: version.version,
    document_id: documentID,
  });
  const items = list.items as Array<Record<string, unknown>>;
  const artifact = items.find((item) => item.parsed_document_id === doc.parsed_document_id);
  expect(artifact).toMatchObject({
    parsed_document_id: doc.parsed_document_id,
    status: "ready",
    original_digest: createHash("sha256")
      .update(await original(api, caseID, documentID))
      .digest("hex"),
  });
  const text = await body(await api.get(`${url}/${doc.parsed_document_id}?offset=0&limit=32768`));
  expect(text).toMatchObject({
    material_id: version.material_id,
    material_version: version.version,
    document_id: documentID,
    parsed_document_id: doc.parsed_document_id,
    original_digest: artifact?.original_digest,
    text: doc.text,
    next_offset: null,
  });
  expect(text.parse_digest).toMatch(/^[a-f0-9]{64}$/);
  expect(createHash("sha256").update(doc.text).digest("hex")).toBe(artifact?.normalized_digest);
  expect(ws.review_attempts?.attempt.parsed_document_ids).toContain(doc.parsed_document_id);
  const anchors = ws.findings
    .flatMap((f) => f.evidence)
    .filter((a) => a.document_version_id === documentID && a.status === "located");
  expect(anchors.length).toBeGreaterThan(0);
  for (const anchor of anchors) {
    expect(anchor.parsed_document_id).toBe(doc.parsed_document_id);
    expect(anchor.text_offset).not.toBeNull();
    expect(
      Array.from(doc.text).slice(anchor.text_offset!.start, anchor.text_offset!.end).join(""),
    ).toBe(anchor.quote);
  }
  return { doc, artifact: artifact!, version, anchors };
}

async function review(page: Page, api: APIRequestContext, caseID: string) {
  const readiness = await body(await api.get(`${apiURL}/api/cases/${caseID}/review-readiness`));
  expect(readiness.case_id).toBe(caseID);
  const accepted = await startReview(api, caseID);
  const ws = await waitWorkspace(api, caseID, accepted.id, accepted.attempt_id);
  expect(evaluation(ws, "warranty").relation).toBe("conflict");
  await page.goto(
    `${webURL}/cases/${caseID}/reviews/${accepted.id}?attempt_id=${accepted.attempt_id}`,
  );
  await expect(page.getByRole("region", { name: "审查工作区" })).toBeVisible();
  return { accepted, ws };
}

async function showQuote(page: Page, ws: ReviewWorkspace, documentID: string) {
  const finding = ws.findings.find((f) =>
    f.evidence.some((a) => a.document_version_id === documentID && a.status === "located"),
  );
  if (!finding) throw new Error("No located finding");
  await page.getByRole("button", { name: `选择线索：${finding.claim}`, exact: true }).click();
  const pane = page.locator(`.doc-pane[data-document-version-id="${documentID}"]`);
  await expect(pane.locator("mark.hit-evidence").first()).toBeVisible();
  return pane;
}

test(
  "Native PDF real upload and frozen page citation",
  {
    tag: ["@core-live", "@core-documents"],
    ...operations("uploadDocument", "getOriginal", "startReview", "getWorkspace"),
  },
  async ({ page }) => {
    const api = page.context().request;
    await login(api);
    const caseID = await createCase(api, "原生PDF证据");
    const bytes = await fixture("internal/documentparse/testdata/pdf/single-native.pdf");
    const id = await uploadUI(
      page,
      caseID,
      "采购文件",
      "single-native.pdf",
      "application/pdf",
      bytes,
    );
    await upload(api, caseID, "draft_contract", "拟签合同.txt", "拟签合同约定质保12个月。");
    const parsed = await parseDocument(api, caseID, id);
    const run = await review(page, api, caseID);
    const source = await frozen(api, caseID, run.ws, id);
    expect(parsed.parsed_document?.id).toBe(source.doc.parsed_document_id);
    expect(source.artifact).toMatchObject({
      parser_id: "pdf",
      parser_version: containerParserVersion("pdf-poppler-v1"),
    });
    expect(source.doc.text).toBe("合成单页合同：质保36个月。");
    expect(source.anchors.some((anchor) => anchor.page === 1 && anchor.quote.includes("36"))).toBe(
      true,
    );
    const pane = page.getByRole("region", { name: "single-native.pdf原件与文字对照" });
    await expect(pane).toContainText("第 1 页");
    await expect(pane.getByText("质保36个月", { exact: true })).toBeVisible();
    expect(await original(api, caseID, id)).toEqual(bytes);
  },
);

test(
  "PNG real OCR and frozen citation",
  {
    tag: ["@core-live", "@core-documents"],
    ...operations("uploadDocument", "getOriginal", "startReview", "getWorkspace"),
  },
  async ({ page }) => {
    const api = page.context().request;
    await login(api);
    const caseID = await createCase(api, "图片OCR证据");
    const bytes = await fixture("web/e2e/fixtures/standalone-contract.png");
    const id = await uploadUI(
      page,
      caseID,
      "采购文件",
      "standalone-contract.png",
      "image/png",
      bytes,
    );
    await upload(api, caseID, "draft_contract", "拟签合同.txt", "拟签合同约定质保24个月。");
    page.context().setDefaultTimeout(150_000);
    const parsed = await parseDocument(api, caseID, id);
    page.context().setDefaultTimeout(25_000);
    const artifact = parsed.parsed_document!;
    const profile =
      process.env.E2E_OCR_PROFILE === "mineru"
        ? process.env.E2E_OCR_PROFILE_ID
        : process.env.E2E_OCR_MODEL;
    expect(artifact).toMatchObject({
      status: "ready",
      parser_id: "ocr",
      parser_version: profile,
      original_digest: createHash("sha256").update(bytes).digest("hex"),
    });
    const version = (await detail(api, caseID)).material_versions?.find(
      (item) => item.document_id === id,
    );
    if (!version) throw new Error(`Missing material version ${id}`);
    const parsedText = await body(
      await api.get(
        `${apiURL}/api/cases/${caseID}/materials/${version.material_id}/versions/${version.version}/parsed-documents/${artifact.id}?offset=0&limit=32768`,
      ),
    );
    expect(parsedText).toMatchObject({
      document_id: id,
      parsed_document_id: artifact.id,
      original_digest: artifact.original_digest,
      next_offset: null,
    });
    expect(typeof parsedText.text).toBe("string");
    expect(
      createHash("sha256")
        .update(parsedText.text as string)
        .digest("hex"),
    ).toBe(artifact.normalized_digest);
    const run = await review(page, api, caseID);
    const source = await frozen(api, caseID, run.ws, id);
    expect(artifact.id).toBe(source.doc.parsed_document_id);
    expect(source.doc.text).toBe(parsedText.text);
    expect(source.artifact.normalized_digest).toBe(artifact.normalized_digest);
    expect(source.artifact.original_digest).toBe(artifact.original_digest);
    expect(source.artifact).toMatchObject({
      parser_id: "ocr",
      parser_version:
        process.env.E2E_OCR_PROFILE === "mineru"
          ? process.env.E2E_OCR_PROFILE_ID
          : process.env.E2E_OCR_MODEL,
    });
    expect(source.doc.text).toMatch(/100\s*Mbps/i);
    expect(source.doc.text).toMatch(/质保期\s*36\s*个月/);
    expect(source.anchors.some((anchor) => anchor.quote.includes("36"))).toBe(true);
    expect(source.anchors.every((anchor) => anchor.page === null && anchor.bbox === null)).toBe(
      true,
    );
    await showQuote(page, run.ws, id);
    expect(await original(api, caseID, id)).toEqual(bytes);
  },
);

test(
  "DOCX frozen quote edit saves a new material version",
  {
    tag: ["@core-live", "@core-documents"],
    ...operations("uploadDocument", "getOriginal", "startReview", "getWorkspace"),
  },
  async ({ page }) => {
    const api = page.context().request;
    await login(api);
    const caseID = await createCase(api, "DOCX版本与冻结引用");
    const bytes = await fixture("internal/documentparse/testdata/docx/plain.docx");
    const id = await uploadUI(page, caseID, "拟签合同", "plain.docx", docxMIME, bytes);
    await upload(api, caseID, "procurement", "采购文件.txt", "采购要求质保24个月。");
    const parsed = await parseDocument(api, caseID, id);
    const run = await review(page, api, caseID);
    const before = await frozen(api, caseID, run.ws, id);
    expect(parsed.parsed_document?.id).toBe(before.doc.parsed_document_id);
    expect(before.artifact).toMatchObject({
      parser_id: "docx",
      parser_version: containerParserVersion("ooxml-docx-v2"),
    });
    expect(before.doc.text).toContain("质保期36个月");
    expect(before.anchors.some((anchor) => anchor.quote.includes("36个月"))).toBe(true);
    await showQuote(page, run.ws, id);
    const reader = page.getByRole("region", { name: "plain.docx原件与文字对照" });
    await reader.getByRole("button", { name: "编辑合同修改稿" }).click();
    const editor = page.getByRole("dialog", { name: "编辑合同修改稿" });
    await expect(editor.getByText("已定位原文引文，请核对上下文。")).toBeVisible();
    const save = editor.getByRole("button", { name: "保存为新版本" });
    await expect(save).toBeDisabled();
    const input = editor.locator('[contenteditable="true"]').first();
    await input.click();
    await page.keyboard.press("Control+End");
    await page.keyboard.type(" CoreEdit2026");
    await expect(save).toBeEnabled();
    await expect(editor.getByText("已定位原文引文，请核对上下文。")).toHaveCount(0);
    const response = page.waitForResponse(
      (r) => r.request().method() === "POST" && r.url().endsWith(`/api/cases/${caseID}/documents`),
    );
    await save.click();
    const replacement = await body(await response, 201);
    expect(replacement.id).toMatch(/^doc_/);
    const newID = replacement.id as string;
    expect(newID).not.toBe(id);
    await expect(editor.getByText("新版本已保存。请回到案件材料打开新版本。")).toBeVisible();
    const current = await detail(api, caseID);
    expect(
      current.materials?.find((item) => item.material_id === before.version.material_id),
    ).toMatchObject({ current_document_id: newID, current_version: before.version.version + 1 });
    expect(current.material_versions).toContainEqual(
      expect.objectContaining({
        material_id: before.version.material_id,
        document_id: newID,
        previous_document_id: id,
        version: before.version.version + 1,
      }),
    );
    expect(await original(api, caseID, newID)).not.toEqual(bytes);
    const replacementParsed = await parseDocument(api, caseID, newID);
    expect(replacementParsed.parsed_document?.original_digest).not.toBe(
      before.artifact.original_digest,
    );
    const replacementText = await body(
      await api.get(
        `${apiURL}/api/cases/${caseID}/materials/${before.version.material_id}/versions/${before.version.version + 1}/parsed-documents/${replacementParsed.parsed_document!.id}?offset=0&limit=32768`,
      ),
    );
    expect(replacementText).toMatchObject({
      material_id: before.version.material_id,
      material_version: before.version.version + 1,
      document_id: newID,
      parsed_document_id: replacementParsed.parsed_document!.id,
    });
    expect(replacementText.text).toContain("CoreEdit2026");
    const after = await waitWorkspace(api, caseID, run.accepted.id, run.accepted.attempt_id);
    const old = await frozen(api, caseID, after, id);
    expect(old.doc.text).toBe(before.doc.text);
    expect(old.artifact).toEqual(before.artifact);
    expect(after.findings).toEqual(run.ws.findings);
    expect(after.documents.some((item) => item.id === newID)).toBe(false);
    expect(await original(api, caseID, id)).toEqual(bytes);
  },
);
