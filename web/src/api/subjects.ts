// File metadata (manifest mirror):
// Purpose: Defines the Subject HTTP client for party records, case bindings, changes and source verification.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-28
// Updated: 2026-11-28
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

import { jsonInit, requestJson } from "./http";
import { paths } from "./paths";
import {
  parseBindExistingSubjectResult,
  parseCaseRoleCreateResult,
  parseCaseSubjects,
  parseSubjectChangeDecisionResult,
  parseSubjectChangeDetail,
  parseSubjectChangeImpact,
  parseSubjectChangeList,
  parseSubjectChangeProposalResult,
  parseSubjectCreateResult,
  parseSubjectCaseLinks,
  parseSubjectDetail,
  parseSubjectHistory,
  parseSubjectList,
  parseSubjectSourceSnapshot,
  parseSubjectSourceSnapshotList,
  parseSubjectSourceSnapshotDetail,
  parseSubjectSourceDirectory,
  parseSubjectSourceVerificationResult,
} from "./subjects-parse";
import type {
  BindExistingSubjectInput,
  CaseRoleCreateInput,
  SubjectCreateInput,
  SubjectChangeDecisionInput,
  SubjectChangeProposalInput,
  SubjectChangeSummary,
  SubjectSourceSnapshotInput,
  SubjectSourceVerificationInput,
  SubjectSourceSnapshotList,
  SubjectSourceSnapshotDetail,
  SubjectSourceDirectory,
} from "./types";

export function listSubjects(
  caseId?: string,
  query?: string,
  cursor?: string | null,
  limit = 50,
  signal?: AbortSignal,
) {
  return requestJson(
    paths.subjects(caseId, query, cursor, limit),
    { method: "GET", signal },
    parseSubjectList,
  );
}

export function getSubject(subjectId: string, signal?: AbortSignal) {
  return requestJson(paths.subject(subjectId), { method: "GET", signal }, parseSubjectDetail);
}

export function getSubjectCaseLinks(
  subjectId: string,
  cursor: string | null = null,
  limit = 50,
  signal?: AbortSignal,
) {
  return requestJson(
    paths.subjectCaseLinks(subjectId, cursor, limit),
    { method: "GET", signal },
    parseSubjectCaseLinks,
  );
}

export function getSubjectHistory(subjectId: string, signal?: AbortSignal) {
  return requestJson(
    paths.subjectHistory(subjectId),
    { method: "GET", signal },
    parseSubjectHistory,
  );
}

export function getCaseSubjects(caseId: string, signal?: AbortSignal) {
  return requestJson(paths.caseSubjects(caseId), { method: "GET", signal }, parseCaseSubjects);
}

export function createSubject(input: SubjectCreateInput, idempotencyKey: string) {
  return requestJson(
    paths.subjects(),
    jsonInit("POST", input, { "Idempotency-Key": idempotencyKey }),
    parseSubjectCreateResult,
  );
}

export function createCaseRole(caseId: string, input: CaseRoleCreateInput, idempotencyKey: string) {
  return requestJson(
    paths.caseSubjects(caseId),
    jsonInit("POST", input, { "Idempotency-Key": idempotencyKey }),
    parseCaseRoleCreateResult,
  );
}

export function bindExistingSubject(
  caseId: string,
  input: BindExistingSubjectInput,
  idempotencyKey: string,
) {
  return requestJson(
    paths.caseSubjectsBindExisting(caseId),
    jsonInit("POST", input, { "Idempotency-Key": idempotencyKey }),
    parseBindExistingSubjectResult,
  );
}

export function listCaseSubjectChanges(
  caseId: string,
  cursor?: string | null,
  limit = 50,
  signal?: AbortSignal,
) {
  return requestJson(
    paths.caseSubjectChanges(caseId, cursor, limit),
    { method: "GET", signal },
    parseSubjectChangeList,
  );
}

export function getCaseSubjectChange(caseId: string, requestId: string, signal?: AbortSignal) {
  return requestJson(
    paths.caseSubjectChange(caseId, requestId),
    { method: "GET", signal },
    parseSubjectChangeDetail,
  );
}

export function getCaseSubjectChangeImpact(
  caseId: string,
  requestId: string,
  targetKind: SubjectChangeSummary["target_kind"],
  signal?: AbortSignal,
) {
  return requestJson(
    paths.caseSubjectChangeImpact(caseId, requestId),
    { method: "GET", signal },
    (value) => parseSubjectChangeImpact(value, targetKind),
  );
}

export function proposeSubjectChange(
  caseId: string,
  input: SubjectChangeProposalInput,
  idempotencyKey: string,
) {
  return requestJson(
    paths.caseSubjectChanges(caseId),
    jsonInit("POST", input, { "Idempotency-Key": idempotencyKey }),
    parseSubjectChangeProposalResult,
  );
}

export function decideSubjectChange(
  caseId: string,
  requestId: string,
  input: SubjectChangeDecisionInput,
  idempotencyKey: string,
) {
  return requestJson(
    paths.caseSubjectChangeDecisions(caseId, requestId),
    jsonInit("POST", input, { "Idempotency-Key": idempotencyKey }),
    parseSubjectChangeDecisionResult,
  );
}

export function createSubjectSourceSnapshot(
  caseId: string,
  input: SubjectSourceSnapshotInput,
  idempotencyKey: string,
) {
  return requestJson(
    paths.caseSubjectSourceSnapshots(caseId),
    jsonInit("POST", input, { "Idempotency-Key": idempotencyKey }),
    parseSubjectSourceSnapshot,
  );
}

export function listSubjectSourceSnapshots(
  caseId: string,
  cursor: string | null = null,
  limit = 50,
  signal?: AbortSignal,
): Promise<SubjectSourceSnapshotList> {
  return requestJson(
    paths.caseSubjectSourceSnapshots(caseId, cursor, limit),
    { method: "GET", signal },
    parseSubjectSourceSnapshotList,
  );
}

export function getSubjectSourceDirectory(
  caseId: string,
  signal?: AbortSignal,
): Promise<SubjectSourceDirectory> {
  return requestJson(
    paths.caseSubjectSources(caseId),
    { method: "GET", signal },
    parseSubjectSourceDirectory,
  );
}

export function getSubjectSourceSnapshot(
  caseId: string,
  snapshotId: string,
  signal?: AbortSignal,
): Promise<SubjectSourceSnapshotDetail> {
  return requestJson(
    paths.caseSubjectSourceSnapshot(caseId, snapshotId),
    { method: "GET", signal },
    parseSubjectSourceSnapshotDetail,
  );
}

export function verifySubjectAgainstSourceSnapshot(
  caseId: string,
  snapshotId: string,
  input: SubjectSourceVerificationInput,
  idempotencyKey: string,
) {
  return requestJson(
    paths.caseSubjectSourceSnapshotVerify(caseId, snapshotId),
    jsonInit("POST", input, { "Idempotency-Key": idempotencyKey }),
    parseSubjectSourceVerificationResult,
  );
}
