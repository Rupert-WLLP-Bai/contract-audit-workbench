// File metadata (manifest mirror):
// Purpose: Collects functional Playwright case results, failures, console/network observations, and artifact references into the run report without embedding application business data.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-15
// Revision: r2
// Copyright: See LICENSE
// End file metadata.

import type {
  FullConfig,
  FullResult,
  Reporter,
  Suite,
  TestCase,
  TestResult,
} from "playwright/types/testReporter";
import { readFileSync, mkdirSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";

function record(value: unknown): Record<string, unknown> {
  if (value === null || typeof value !== "object" || Array.isArray(value))
    throw new Error("Invalid operation inventory object");
  return value as Record<string, unknown>;
}

export default class FunctionalReporter implements Reporter {
  private suite!: Suite;
  private outcomes = new Map<string, string>();
  private routeFixtures = new Map<string, string[]>();
  onBegin(_config: FullConfig, suite: Suite) {
    this.suite = suite;
  }
  onTestEnd(test: TestCase, result: TestResult) {
    const fixtures = result.annotations
      .filter((annotation) => annotation.type === "route-fixture")
      .map((annotation) => annotation.description || "unspecified");
    if (fixtures.length) this.routeFixtures.set(test.id, fixtures);
    this.outcomes.set(
      test.id,
      result.status === "passed" ? "PASS" : result.status === "skipped" ? "NOT_RUN" : "FAIL",
    );
  }
  async onEnd(result: FullResult) {
    const root = resolve(import.meta.dirname, "../../..");
    const spec = record(
      JSON.parse(readFileSync(resolve(root, "internal/apidocs/openapi.json"), "utf8")),
    );
    const tests = this.suite.allTests().map((test) => ({
      feature: test.titlePath().slice(1).join(" > "),
      location: `${test.location.file.replace(root + "/", "")}:${test.location.line}`,
      classification: this.routeFixtures.has(test.id)
        ? "fixture"
        : test.tags.includes("@core-live")
          ? "core-live"
          : "functional",
      route_fixtures: this.routeFixtures.get(test.id) || [],
      tags: test.tags,
      operations: test.annotations.filter((a) => a.type === "operation").map((a) => a.description!),
      requirements: /pdf/i.test(test.title)
        ? ["DOC-02", "DOC-03", "NX-PARSE-001", "NX-PARSE-002", "AC-17", "AC-18"]
        : /docx/i.test(test.title)
          ? ["DOC-01", "DOC-03", "NX-PARSE-001", "NX-PARSE-002", "AC-17", "AC-18"]
          : /^Standalone (PNG|JPEG)/.test(test.title)
            ? ["DOC-03", "CA-002", "CA-004"]
            : [],
      test_outcome: this.outcomes.get(test.id) || "NOT_RUN",
      outcome:
        this.routeFixtures.has(test.id) && test.tags.includes("@core-live")
          ? "FAIL"
          : this.outcomes.get(test.id) || "NOT_RUN",
    }));
    const operations = Object.entries(record(spec.paths)).flatMap(([path, value]) =>
      Object.entries(record(value))
        .filter(([method]) => ["get", "post", "put", "patch", "delete"].includes(method))
        .map(([method, value]) => {
          const operationID = record(value).operationId;
          if (typeof operationID !== "string")
            throw new Error(`Missing operationId ${method} ${path}`);
          const mapped = tests.filter((test) => test.operations.includes(operationID));
          return {
            method: method.toUpperCase(),
            path,
            operation_id: operationID,
            tests: mapped.map((test) => test.feature),
            live_tests: mapped
              .filter((test) => test.classification === "core-live" && test.outcome === "PASS")
              .map((test) => test.feature),
            outcome:
              mapped.length === 0 || mapped.every((test) => test.outcome === "NOT_RUN")
                ? "NOT_RUN"
                : mapped.some((test) => test.outcome === "FAIL")
                  ? "FAIL"
                  : "PASS",
          };
        }),
    );
    const rejected =
      tests.length === 0 ||
      tests.some((test) => test.outcome !== "PASS") ||
      tests.some(
        (test) => test.tags.includes("@core-live") && test.classification !== "core-live",
      ) ||
      (!process.env.E2E_FUNCTIONAL_GREP &&
        operations.some((operation) => operation.outcome === "NOT_RUN"));
    const target = resolve(root, "artifacts/documents-functional");
    mkdirSync(target, { recursive: true });
    const report =
      JSON.stringify(
        {
          generated_at: new Date().toISOString(),
          suite_status: rejected ? "failed" : result.status,
          profile: process.env.E2E_REPORT_PROFILE || "functional",
          run_id: process.env.E2E_RUN_ID,
          selected_filter: process.env.E2E_FUNCTIONAL_GREP || null,
          chat_model: process.env.E2E_REPORT_PROFILE === "oidc" ? null : process.env.E2E_MODEL,
          ocr_profile:
            process.env.E2E_REPORT_PROFILE === "oidc" ? null : process.env.E2E_OCR_PROFILE,
          ocr_profile_id:
            process.env.E2E_REPORT_PROFILE === "oidc"
              ? null
              : process.env.E2E_OCR_PROFILE_ID || null,
          ocr_model:
            process.env.E2E_REPORT_PROFILE !== "oidc" &&
            process.env.E2E_OCR_PROFILE === "vision-api"
              ? process.env.E2E_OCR_MODEL
              : null,
          provider: process.env.E2E_REPORT_PROFILE === "oidc" ? null : process.env.E2E_PROVIDER,
          data_class: "synthetic",
          runtime:
            process.env.E2E_REPORT_PROFILE === "oidc"
              ? "real HTTP/PostgreSQL/loopback OIDC/authenticated sessions/Chromium; no model or OCR"
              : "real HTTP/PostgreSQL/durable worker/Model Gateway/configured model/Chromium; fixture features are classified separately",
          features: tests,
          operations,
          operation_mapping: "Declared test annotations, not observed HTTP requests",
          counts: Object.fromEntries(
            ["PASS", "FAIL", "NOT_RUN"].map((status) => [
              status,
              tests.filter((test) => test.outcome === status).length,
            ]),
          ),
          limitations: [
            "OIDC ledger and ordinary functional profiles have separate evidence",
            "Business UAT and future planned use cases are outside functional implementation coverage",
          ],
        },
        null,
        2,
      ) + "\n";
    if (!process.env.E2E_REPORT_PROFILE || process.env.E2E_REPORT_PROFILE === "ordinary")
      writeFileSync(resolve(target, "feature-outcomes.json"), report);
    const runTarget = resolve(
      target,
      process.env.E2E_RUN_ID!,
      ...(process.env.E2E_REPORT_PROFILE ? [process.env.E2E_REPORT_PROFILE] : []),
    );
    mkdirSync(runTarget, { recursive: true });
    writeFileSync(resolve(runTarget, "feature-outcomes.json"), report);
    if (rejected) return { status: "failed" as const };
  }
}
