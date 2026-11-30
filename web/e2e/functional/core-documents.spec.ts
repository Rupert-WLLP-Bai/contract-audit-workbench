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
    expect(source.artifact).toMatchObject({ parser_id: "pdf", parser_version: "pdf-poppler-v1" });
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
    const run = await review(page, api, caseID);
    const source = await frozen(api, caseID, run.ws, id);
    const parsed = (await detail(api, caseID)).documents.find((document) => document.id === id)!;
    expect(parsed.parsed_document?.status).toBe("ready");
    expect(parsed.parsed_document?.id).toBe(source.doc.parsed_document_id);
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
