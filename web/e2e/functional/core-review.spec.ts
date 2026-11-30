import { createHash, randomUUID } from "node:crypto";
import {
  test,
  expect,
  operations,
  apiURL,
  webURL,
  body,
  uiLogin,
  createCase,
  upload,
  waitWorkspace,
  evaluation,
  rows,
  detail,
  coreCommandHeaders,
} from "./helpers";
import { parseAcceptedReview } from "../../src/api/parse";

test.use({ actionTimeout: 15_000 });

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
