// File metadata (manifest mirror):
// Purpose: Exercises signed evidence export, frozen report and original verification using an independently supplied public key.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

import { randomUUID, createHash } from "node:crypto";
import { execFile } from "node:child_process";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { promisify } from "node:util";
import {
  test,
  expect,
  operations,
  apiURL,
  webURL,
  root,
  body,
  record,
  rows,
  uiLogin,
  createCase,
  upload,
  parseDocument,
  waitWorkspace,
  evaluation,
  fixture,
  detail,
  login,
  coreCommandHeaders,
} from "./helpers";
import { parseAcceptedReview, parseReportRecord, parseGenerationRecord } from "../../src/api/parse";

import { request } from "playwright/test";
import { publishPack, createPolicy, advancePolicy } from "./governed-policy";
import { parseKnowledgeVersion, type KnowledgeVersion } from "../../src/api/governed-knowledge";
import { parseRulePackDetail, type RulePackDetail } from "../../src/api/rulepacks";

const runFile = promisify(execFile);
test.use({ actionTimeout: 15_000, navigationTimeout: 30_000 });

test(
  "signed evidence export verifies the frozen report and original sources",
  {
    tag: ["@core-live", "@core-evidence"],
    ...operations("createReport", "readReport", "getWorkspace", "getOriginal"),
  },
  async ({ page }) => {
    test.setTimeout(480_000);
    const admin = await request.newContext();
    let pack: RulePackDetail | undefined;
    let policy: KnowledgeVersion | undefined;
    try {
      const adminActor = (await login(admin, undefined, undefined, "admin")).actor;
      const suffix = randomUUID().replaceAll("-", "");
      pack = await publishPack(
        admin,
        `evidence-pack-${suffix}`,
        `evidence-policy-${suffix}`,
        adminActor.tenant_id,
        Date.now(),
      );
      policy = await createPolicy(
        admin,
        pack,
        `evidence-policy-${suffix}`,
        `证据验收制度 ${suffix}`,
      );
      policy = await advancePolicy(
        admin,
        policy,
        ["submit", "validate", "approve", "publish"],
        `evidence-${suffix}`,
      );
      const publicKey = process.env.E2E_EVIDENCE_PUBLIC_KEY_FILE;
      expect(
        publicKey,
        "E2E_EVIDENCE_PUBLIC_KEY_FILE must point to the independently provisioned public key",
      ).toBeTruthy();
      await uiLogin(page);
      const api = page.request;
      const actor = record((await body(await api.get(`${apiURL}/api/session`))).actor);
      const tenant = actor.tenant_id;
      expect(typeof tenant).toBe("string");
      expect(tenant).toBeTruthy();
      const caseID = await createCase(api, "签名证据包", true);
      const dataset = record(
        JSON.parse((await fixture("testdata/telecom-c1b-v1.json")).toString("utf8")),
      );
      const scenario = rows(dataset.scenarios).find((item) => item.id === "conflict")!;
      const generated = parseGenerationRecord(
        await body(
          await api.post(`${apiURL}/api/cases/${caseID}/generations`, {
            headers: { ...(await coreCommandHeaders(api)), "Idempotency-Key": randomUUID() },
            data: { template_id: dataset.template_id, fields: record(scenario.fields) },
          }),
          201,
        ),
      );
      for (const source of rows(scenario.materials)) {
        await upload(
          api,
          caseID,
          String(source.role),
          String(source.filename),
          String(source.text),
        );
      }
      const documents = [];
      for (const doc of (await detail(api, caseID)).documents) {
        const parsed = await parseDocument(api, caseID, doc.id);
        const response = await api.get(
          `${apiURL}/api/cases/${caseID}/documents/${doc.id}/original`,
        );
        expect(response.status()).toBe(200);
        documents.push({
          id: doc.id,
          parsedID: parsed.parsed_document!.id,
          filename: doc.filename,
          digest: createHash("sha256")
            .update(await response.body())
            .digest("hex"),
        });
      }
      for (const source of rows(scenario.materials)) {
        const document = documents.find((item) => item.filename === source.filename);
        expect(document?.digest).toBe(
          createHash("sha256").update(String(source.text)).digest("hex"),
        );
      }
      expect(documents.some((doc) => doc.id === generated.document_id)).toBe(true);
      const started = parseAcceptedReview(
        await body(
          await api.post(`${apiURL}/api/cases/${caseID}/reviews`, {
            headers: { ...(await coreCommandHeaders(api)), "Idempotency-Key": randomUUID() },
            data: { business_at: new Date().toISOString() },
          }),
          202,
        ),
      );
      const ws = await waitWorkspace(api, caseID, started.id, started.attempt_id, [
        "awaiting_human",
        "completed",
        "partial",
      ]);
      if (ws.run.state === "partial") expect(ws.run.partial_reason).toBeTruthy();
      const expectedRelations = record(scenario.expected_relations);
      for (const ruleID of ["ENT-TECH-BW-001", "ENT-TECH-SLA-001", "ENT-COM-ADV-001"]) {
        const result = evaluation(ws, ruleID);
        expect(result.rule_version).toBeTruthy();
        expect(result.relation).toBe(expectedRelations[ruleID]);
      }
      const diagnostics = await body(
        await api.get(
          `${apiURL}/api/cases/${caseID}/reviews/${started.id}/diagnostics?attempt_id=${started.attempt_id}`,
        ),
      );
      const execution = record(diagnostics.execution);
      expect(Number(record(execution.usage).calls)).toBeGreaterThan(0);
      expect(
        rows(execution.events).some(
          (event) => event.node_kind === "model_call" && event.attempt_id === started.attempt_id,
        ),
      ).toBe(true);
      const report = parseReportRecord(
        await body(
          await api.post(`${apiURL}/api/cases/${caseID}/reports`, {
            headers: { ...(await coreCommandHeaders(api)), "Idempotency-Key": randomUUID() },
            data: {
              run_id: started.id,
              attempt_id: started.attempt_id,
            },
          }),
          201,
        ),
      );
      expect(report.run_id).toBe(started.id);
      expect(report.attempt_id).toBe(started.attempt_id);
      const reportSnapshot = await body(
        await api.get(`${apiURL}/api/cases/${caseID}/reports/${report.id}?format=json`),
      );
      expect(record(reportSnapshot.attempt)).toMatchObject({
        id: started.attempt_id,
        state: ws.review_attempts?.attempt.state,
      });
      expect(record(reportSnapshot.rulepack).availability).toBe("frozen");
      await page.goto(`${webURL}/cases/${caseID}`);
      await page.getByRole("tab", { name: "整改与报告", exact: true }).click();
      await page.getByText("展开审查报告与归档", { exact: true }).click();
      const link = page.getByRole("link", {
        name: "下载可验签证据包（含 PDF 和原件）",
        exact: true,
      });
      await expect(link).toHaveCount(1);
      const [response, download] = await Promise.all([
        page.waitForResponse(
          (response) =>
            new URL(response.url()).pathname ===
            `/api/cases/${caseID}/reports/${report.id}/evidence-bundle`,
          { timeout: 60_000 },
        ),
        page.waitForEvent("download", { timeout: 60_000 }),
        link.click(),
      ]);
      expect(response.status()).toBe(200);
      expect(await download.failure()).toBeNull();
      const dir = await mkdtemp(join(tmpdir(), "caw-evidence-e2e-"));
      try {
        const zip = join(dir, "evidence.zip");
        await download.saveAs(zip);
        const verified = JSON.parse(
          (
            await runFile(
              "go",
              [
                "run",
                "./cmd/verify-evidence",
                "-public-key",
                publicKey!,
                "-expected-tenant",
                String(tenant),
                zip,
              ],
              { cwd: root, timeout: 120_000 },
            )
          ).stdout,
        );
        expect(verified).toMatchObject({
          status: "verified",
          schema: "contract-audit-evidence/v2",
          tenant_status: "signed",
          identity: {
            tenant_id: tenant,
            case_id: caseID,
            report_id: report.id,
            report_version: report.version,
            run_id: started.id,
            attempt_id: started.attempt_id,
            input_sha256: report.input_hash,
            output_sha256: report.output_hash,
            decision_snapshot_sha256: report.decision_snapshot_hash,
          },
        });
        expect(verified.identity.decision_snapshot_sha256).toMatch(/^[a-f0-9]{64}$/);
        expect(verified.verified_entries).toBeGreaterThanOrEqual(7);
        const inspection = JSON.parse(
          (
            await runFile(
              "python3",
              [
                "-c",
                `import json,sys,zipfile,hashlib
with zipfile.ZipFile(sys.argv[1]) as z:
 index=json.loads(z.read('originals/index.json'))
 print(json.dumps({'index':index,'report':json.loads(z.read('report/report.json')),'pdf_header':z.read('report/report.pdf')[:5].decode('ascii'),'original_hashes':{e['document_id']:hashlib.sha256(z.read(e['path'])).hexdigest() for e in index['entries']}}))`,
                zip,
              ],
              { timeout: 30_000 },
            )
          ).stdout,
        );
        expect(inspection.pdf_header).toBe("%PDF-");
        expect(inspection.report).toEqual(reportSnapshot);
        expect(inspection.index).toMatchObject({
          case_id: caseID,
          run_id: started.id,
          attempt_id: started.attempt_id,
        });
        expect(inspection.index.entries).toHaveLength(documents.length);
        for (const doc of documents) {
          const digest = doc.digest;
          expect(inspection.index.entries).toEqual(
            expect.arrayContaining([
              expect.objectContaining({
                document_id: doc.id,
                parsed_document_id: doc.parsedID,
                filename: doc.filename,
                sha256: digest,
              }),
            ]),
          );
          expect(inspection.original_hashes[doc.id]).toBe(digest);
        }
      } finally {
        await rm(dir, { recursive: true, force: true });
      }
    } finally {
      if (policy?.active) {
        const withdrawn = parseKnowledgeVersion(
          await body(
            await admin.post(
              `${apiURL}/api/admin/governed-knowledge/${encodeURIComponent(policy.ref.knowledge_id)}/versions/${encodeURIComponent(policy.ref.version_id)}/commands`,
              {
                headers: {
                  ...(await coreCommandHeaders(admin, "admin")),
                  "Idempotency-Key": randomUUID(),
                },
                data: {
                  action: "withdraw",
                  expected_revision: policy.revision,
                  expected_content_sha256: policy.ref.content_sha256,
                  expected_pointer_revision: policy.pointer_revision,
                  reason: "合成验收结束",
                },
              },
            ),
          ),
        );
        expect(withdrawn.active).toBe(false);
      }
      if (pack?.pack.is_active) {
        const disabled = parseRulePackDetail(
          await body(
            await admin.post(
              `${apiURL}/api/admin/rulepacks/${encodeURIComponent(pack.pack.id)}/versions/${encodeURIComponent(pack.pack.version)}/disable`,
              {
                headers: {
                  ...(await coreCommandHeaders(admin, "admin")),
                  "Idempotency-Key": randomUUID(),
                },
                data: {
                  expected_revision: pack.pack.revision,
                  expected_pointer_revision: pack.pack.active_pointer_revision,
                },
              },
            ),
          ),
        );
        expect(disabled.pack.is_active).toBe(false);
      }
      await admin.dispose();
    }
  },
);
