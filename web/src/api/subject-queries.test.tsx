// File metadata (manifest mirror):
// Purpose: Verifies Subject approval and rejection invalidate exactly the authorized views with a real QueryClient.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-28
// Updated: 2026-11-28
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

import { act, renderHook } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { bindTestIdempotency, clearTestSession, installTestSession } from "../test/session";
import { useDecideSubjectChange } from "./subject-queries";
import type { SubjectChangeImpact, SubjectVersionProjection } from "./types";

const subject: SubjectVersionProjection = {
  subject_id: "subject-1",
  version: 1,
  display_name: "示例公司",
  legal_name: null,
  verification_state: "pending_verification",
  source_kind: "user_asserted",
  basis_summary: "经办人录入",
  payload_hash: "a".repeat(64),
  identity_claims: [],
  aliases: [],
  created_by: { user_id: "user-1", issuer: "issuer", subject: "principal-1" },
  created_at: "2026-10-31T00:00:00Z",
};

const impact: SubjectChangeImpact = {
  request_id: "change-1",
  proposed_by_display_name: "经办人",
  can_decide: true,
  decision_blocked_reason: null,
  target_version: 1,
  payload_hash: subject.payload_hash,
  before: subject,
  after: { ...subject, display_name: "更正公司", version: 2 },
  basis_refs: [],
  impact_etag: "impact-1",
  visible_affected_count: 1,
  authorized_impact_cases: [
    { case_id: "case-2", case_title: "可见案件", business_status: "active" },
  ],
};

const impactKey = ["cases", "case-1", "subject-changes", "change-1", "impact"];
const decisionViews = [
  ["cases"],
  ["cases", "case-1"],
  ["cases", "case-1", "subject-changes", null],
  ["cases", "case-1", "subject-changes", "cursor-1"],
  impactKey,
];
const changedSubjectViews = [
  ["subjects", "list", null, "", null],
  ["subjects", "list", "case-2", "", null],
  ["subjects", "detail", "subject-1"],
  ["subjects", "history", "subject-1"],
  ["subjects", "case-links", "subject-1", "cursor-1"],
  ["cases", "case-1", "subjects"],
  ["cases", "case-2"],
  ["cases", "case-2", "subjects"],
];
const unrelatedViews = [
  ["cases", "case-3"],
  ["cases", "case-3", "subjects"],
  ["cases", "case-2", "materials", "material-1"],
  ["subjects", "detail", "subject-2"],
  ["workbench", "day"],
];

afterEach(() => clearTestSession());

it.each([
  { decision: "approve", outcome: "approved", invalidatesSubject: true },
  { decision: "reject", outcome: "rejected", invalidatesSubject: false },
] as const)(
  "refreshes the affected views after a subject change is $outcome",
  async ({ decision, outcome, invalidatesSubject }) => {
    installTestSession();
    bindTestIdempotency("subject-decision-key");
    vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(
        JSON.stringify({
          request_id: "change-1",
          decision: outcome,
          applied_subject_version: invalidatesSubject ? 2 : null,
          binding_versions_appended: 0,
        }),
      ),
    );

    const client = new QueryClient();
    for (const key of [...decisionViews, ...changedSubjectViews, ...unrelatedViews]) {
      client.setQueryData(key, {});
    }
    client.setQueryData(impactKey, impact);

    const { result, unmount } = renderHook(() => useDecideSubjectChange("case-1", "change-1"), {
      wrapper: ({ children }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    });
    try {
      await act(async () => {
        await result.current.mutateAsync({
          value: {
            decision,
            expected_subject_version: 1,
            expected_binding_version: null,
            expected_payload_hash: impact.payload_hash,
            expected_impact_etag: impact.impact_etag,
            reason: "依据已核对",
          },
          idempotencyKey: "subject-decision-key",
        });
      });

      const invalidated = client
        .getQueryCache()
        .findAll({ predicate: ({ state }) => state.isInvalidated })
        .map(({ queryKey }) => queryKey);
      expect(invalidated).toEqual(
        invalidatesSubject ? [...decisionViews, ...changedSubjectViews] : decisionViews,
      );
    } finally {
      unmount();
      client.clear();
    }
  },
);
