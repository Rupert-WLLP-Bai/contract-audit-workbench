// File metadata (manifest mirror):
// Purpose: Owns Subject TanStack Query reads, commands, cache keys and affected-case invalidation.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-28
// Updated: 2026-11-28
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { invalidateCaseViews } from "./queries";
import * as api from "./subjects";
import type {
  BindExistingSubjectInput,
  CaseRoleCreateInput,
  SubjectChangeDecisionInput,
  SubjectChangeProposalInput,
  SubjectChangeSummary,
  SubjectChangeDetail,
  SubjectChangeImpact,
  SubjectCreateInput,
  SubjectSourceSnapshotInput,
  SubjectSourceVerificationInput,
} from "./types";

const subjectQueryKeys = {
  lists: ["subjects", "list"] as const,
  listsForCase: (caseId: string | null) => [...subjectQueryKeys.lists, caseId] as const,
  caseLinks: (subjectId: string) => ["subjects", "case-links", subjectId] as const,
  caseChanges: (caseId: string) => ["cases", caseId, "subject-changes"] as const,
  caseSourceSnapshots: (caseId: string) => ["cases", caseId, "subject-source-snapshots"] as const,
  subjects: (query: string, cursor: string | null, caseId?: string) =>
    [...subjectQueryKeys.listsForCase(caseId ?? null), query, cursor] as const,
  subject: (subjectId: string) => ["subjects", "detail", subjectId] as const,
  subjectHistory: (subjectId: string) => ["subjects", "history", subjectId] as const,
  subjectCaseLinks: (subjectId: string, cursor: string | null) =>
    [...subjectQueryKeys.caseLinks(subjectId), cursor] as const,
  caseSubjects: (caseId: string) => ["cases", caseId, "subjects"] as const,
  caseSubjectChanges: (caseId: string, cursor: string | null) =>
    [...subjectQueryKeys.caseChanges(caseId), cursor] as const,
  caseSubjectChange: (caseId: string, requestId: string) =>
    [...subjectQueryKeys.caseChanges(caseId), requestId] as const,
  caseSubjectChangeImpact: (caseId: string, requestId: string) =>
    [...subjectQueryKeys.caseSubjectChange(caseId, requestId), "impact"] as const,
  caseSubjectSourceSnapshots: (caseId: string, cursor: string | null) =>
    [...subjectQueryKeys.caseSourceSnapshots(caseId), cursor] as const,
  caseSubjectSources: (caseId: string) => ["cases", caseId, "subject-sources"] as const,
  caseSubjectSourceSnapshot: (caseId: string, snapshotId: string) =>
    [...subjectQueryKeys.caseSourceSnapshots(caseId), snapshotId] as const,
};

function invalidateSubjectChangeViews(
  queryClient: QueryClient,
  caseId: string,
  requestId: string,
  approved: boolean,
) {
  const detail = queryClient.getQueryData<SubjectChangeDetail>(
    subjectQueryKeys.caseSubjectChange(caseId, requestId),
  );
  const impact = queryClient.getQueryData<SubjectChangeImpact>(
    subjectQueryKeys.caseSubjectChangeImpact(caseId, requestId),
  );
  const invalidations = [
    queryClient.invalidateQueries({
      queryKey: subjectQueryKeys.caseSubjectChange(caseId, requestId),
      exact: true,
    }),
    queryClient.invalidateQueries({
      queryKey: subjectQueryKeys.caseSubjectChangeImpact(caseId, requestId),
      exact: true,
    }),
    queryClient.invalidateQueries({
      queryKey: subjectQueryKeys.caseChanges(caseId),
    }),
    invalidateCaseViews(queryClient, caseId, { caseList: true }),
  ];
  if (!approved) return Promise.all(invalidations);

  invalidations.push(
    queryClient.invalidateQueries({
      queryKey: subjectQueryKeys.caseSubjects(caseId),
      exact: true,
    }),
    queryClient.invalidateQueries({ queryKey: subjectQueryKeys.lists }),
  );
  const subjectId =
    detail?.summary.target_subject_id ??
    (impact
      ? "subject_id" in impact.after
        ? impact.after.subject_id
        : impact.after.subject.subject_id
      : undefined);
  if (subjectId) {
    invalidations.push(
      queryClient.invalidateQueries({
        queryKey: subjectQueryKeys.subject(subjectId),
        exact: true,
      }),
      queryClient.invalidateQueries({
        queryKey: subjectQueryKeys.subjectHistory(subjectId),
        exact: true,
      }),
      queryClient.invalidateQueries({
        queryKey: subjectQueryKeys.caseLinks(subjectId),
      }),
    );
  }
  const affectedCaseIds = new Set(impact?.authorized_impact_cases.map((item) => item.case_id));
  for (const affectedCaseId of affectedCaseIds) {
    if (affectedCaseId === caseId) continue;
    invalidations.push(
      invalidateCaseViews(queryClient, affectedCaseId),
      queryClient.invalidateQueries({
        queryKey: subjectQueryKeys.caseSubjects(affectedCaseId),
        exact: true,
      }),
    );
  }
  return Promise.all(invalidations);
}

export function useSubjects(query: string, cursor: string | null, caseId?: string) {
  return useQuery({
    queryKey: subjectQueryKeys.subjects(query, cursor, caseId),
    queryFn: ({ signal }) => api.listSubjects(caseId, query, cursor, 50, signal),
    enabled: caseId === undefined || caseId !== "",
  });
}

export function useSubject(subjectId: string) {
  return useQuery({
    queryKey: subjectQueryKeys.subject(subjectId),
    queryFn: ({ signal }) => api.getSubject(subjectId, signal),
    enabled: subjectId !== "",
  });
}

export function useSubjectCaseLinks(subjectId: string, cursor: string | null = null) {
  return useQuery({
    queryKey: subjectQueryKeys.subjectCaseLinks(subjectId, cursor),
    queryFn: ({ signal }) => api.getSubjectCaseLinks(subjectId, cursor, 50, signal),
    enabled: subjectId !== "",
  });
}

export function useSubjectHistory(subjectId: string) {
  return useQuery({
    queryKey: subjectQueryKeys.subjectHistory(subjectId),
    queryFn: ({ signal }) => api.getSubjectHistory(subjectId, signal),
    enabled: subjectId !== "",
  });
}

export function useCaseSubjects(caseId: string) {
  return useQuery({
    queryKey: subjectQueryKeys.caseSubjects(caseId),
    queryFn: ({ signal }) => api.getCaseSubjects(caseId, signal),
    enabled: caseId !== "",
  });
}

export function useCreateSubject() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: { subject: SubjectCreateInput; idempotencyKey: string }) =>
      api.createSubject(input.subject, input.idempotencyKey),
    onSuccess: () =>
      queryClient.invalidateQueries({
        queryKey: subjectQueryKeys.listsForCase(null),
      }),
  });
}

export function useCreateCaseRole(caseId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: { value: CaseRoleCreateInput; idempotencyKey: string }) =>
      api.createCaseRole(caseId, input.value, input.idempotencyKey),
    onSuccess: async (result) => {
      const subjectId = result.subject_id;
      await Promise.all([
        queryClient.invalidateQueries({
          queryKey: subjectQueryKeys.caseSubjects(caseId),
          exact: true,
        }),
        invalidateCaseViews(queryClient, caseId, { caseList: true }),
        queryClient.invalidateQueries({
          queryKey: subjectQueryKeys.listsForCase(null),
        }),
        queryClient.invalidateQueries({
          queryKey: subjectQueryKeys.listsForCase(caseId),
        }),
        queryClient.invalidateQueries({
          queryKey: subjectQueryKeys.subject(subjectId),
          exact: true,
        }),
        queryClient.invalidateQueries({
          queryKey: subjectQueryKeys.subjectHistory(subjectId),
          exact: true,
        }),
        queryClient.invalidateQueries({
          queryKey: subjectQueryKeys.caseLinks(subjectId),
        }),
      ]);
    },
  });
}

export function useBindExistingSubject(caseId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: { value: BindExistingSubjectInput; idempotencyKey: string }) =>
      api.bindExistingSubject(caseId, input.value, input.idempotencyKey),
    onSuccess: async (_result, input) => {
      const subjectId = input.value.subject_id;
      await Promise.all([
        queryClient.invalidateQueries({
          queryKey: subjectQueryKeys.caseSubjects(caseId),
          exact: true,
        }),
        invalidateCaseViews(queryClient, caseId, { caseList: true }),
        queryClient.invalidateQueries({
          queryKey: subjectQueryKeys.listsForCase(caseId),
        }),
        queryClient.invalidateQueries({
          queryKey: subjectQueryKeys.caseLinks(subjectId),
        }),
      ]);
    },
  });
}

export function useCaseSubjectChanges(caseId: string, cursor: string | null = null) {
  return useQuery({
    queryKey: subjectQueryKeys.caseSubjectChanges(caseId, cursor),
    queryFn: ({ signal }) => api.listCaseSubjectChanges(caseId, cursor, 50, signal),
    enabled: caseId !== "",
  });
}

export function useCaseSubjectChange(caseId: string, requestId: string) {
  return useQuery({
    queryKey: subjectQueryKeys.caseSubjectChange(caseId, requestId),
    queryFn: ({ signal }) => api.getCaseSubjectChange(caseId, requestId, signal),
    enabled: caseId !== "" && requestId !== "",
  });
}

export function useCaseSubjectChangeImpact(
  caseId: string,
  requestId: string,
  targetKind: SubjectChangeSummary["target_kind"] | null,
) {
  return useQuery({
    queryKey: subjectQueryKeys.caseSubjectChangeImpact(caseId, requestId),
    queryFn: ({ signal }) => {
      if (targetKind === null) throw new Error("缺少更正目标类型");
      return api.getCaseSubjectChangeImpact(caseId, requestId, targetKind, signal);
    },
    enabled: caseId !== "" && requestId !== "" && targetKind !== null,
  });
}

export function useProposeSubjectChange(caseId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: { value: SubjectChangeProposalInput; idempotencyKey: string }) =>
      api.proposeSubjectChange(caseId, input.value, input.idempotencyKey),
    onSuccess: () =>
      queryClient.invalidateQueries({
        queryKey: subjectQueryKeys.caseSubjectChanges(caseId, null),
        exact: true,
      }),
  });
}

export function useDecideSubjectChange(caseId: string, requestId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: { value: SubjectChangeDecisionInput; idempotencyKey: string }) =>
      api.decideSubjectChange(caseId, requestId, input.value, input.idempotencyKey),
    onSuccess: (result) =>
      invalidateSubjectChangeViews(queryClient, caseId, requestId, result.decision === "approved"),
  });
}

export function useCreateSubjectSourceSnapshot(caseId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: { value: SubjectSourceSnapshotInput; idempotencyKey: string }) =>
      api.createSubjectSourceSnapshot(caseId, input.value, input.idempotencyKey),
    onSuccess: async (snapshot) => {
      await queryClient.invalidateQueries({
        queryKey: subjectQueryKeys.caseSubjectSourceSnapshots(caseId, null),
        exact: true,
      });
      await queryClient.invalidateQueries({
        queryKey: subjectQueryKeys.caseSubjectSourceSnapshot(caseId, snapshot.snapshot_id),
        exact: true,
      });
    },
  });
}

export function useSubjectSourceSnapshots(caseId: string, cursor: string | null = null) {
  return useQuery({
    queryKey: subjectQueryKeys.caseSubjectSourceSnapshots(caseId, cursor),
    queryFn: ({ signal }) => api.listSubjectSourceSnapshots(caseId, cursor, 50, signal),
    enabled: caseId !== "",
  });
}

export function useSubjectSourceDirectory(caseId: string) {
  return useQuery({
    queryKey: subjectQueryKeys.caseSubjectSources(caseId),
    queryFn: ({ signal }) => api.getSubjectSourceDirectory(caseId, signal),
    enabled: caseId !== "",
  });
}

export function useSubjectSourceSnapshot(caseId: string, snapshotId: string) {
  return useQuery({
    queryKey: subjectQueryKeys.caseSubjectSourceSnapshot(caseId, snapshotId),
    queryFn: ({ signal }) => api.getSubjectSourceSnapshot(caseId, snapshotId, signal),
    enabled: caseId !== "" && snapshotId !== "",
  });
}

export function useVerifySubjectAgainstSourceSnapshot(caseId: string, snapshotId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: { value: SubjectSourceVerificationInput; idempotencyKey: string }) =>
      api.verifySubjectAgainstSourceSnapshot(caseId, snapshotId, input.value, input.idempotencyKey),
    onSuccess: async (result) => {
      if (result.request_id !== null) {
        await queryClient.invalidateQueries({
          queryKey: subjectQueryKeys.caseSubjectChanges(caseId, null),
          exact: true,
        });
      }
    },
  });
}
