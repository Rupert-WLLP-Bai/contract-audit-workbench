// File metadata (manifest mirror):
// Purpose: Owns actor-scoped workbench snapshot queries, task writes, and exact knowledge version hooks, using the shared case and session invalidation rules.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-28
// Updated: 2026-11-28
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  createKnowledge,
  createWorkbenchTask,
  getKnowledge,
  getWorkbench,
  updateWorkbenchTask,
} from "./endpoints";
import { assertCommandContextCurrent, type CommandContext } from "./http";
import { invalidateCaseViews, queryKeys } from "./queries";
import type {
  KnowledgeInput,
  WorkbenchPeriod,
  WorkbenchTaskInput,
  WorkbenchTaskUpdateInput,
} from "./types";

export function workbenchSnapshotKey(period: WorkbenchPeriod, actorScope: string) {
  return [...queryKeys.workbenchPrefix, period, actorScope] as const;
}

export function useWorkbench(
  period: WorkbenchPeriod,
  actorScope: string,
  { enabled = true, revalidateOnEntry = false } = {},
) {
  return useQuery({
    queryKey: workbenchSnapshotKey(period, actorScope),
    queryFn: ({ signal }) => getWorkbench(period, signal),
    enabled: enabled && actorScope !== "",
    staleTime: revalidateOnEntry ? 0 : 30_000,
    ...(revalidateOnEntry ? { refetchOnMount: "always" as const } : {}),
  });
}

export function useCreateWorkbenchTask() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      caseId,
      input,
      context,
    }: {
      caseId: string;
      input: WorkbenchTaskInput;
      context: CommandContext;
    }) => {
      assertCommandContextCurrent(context);
      return createWorkbenchTask(caseId, input);
    },
    onSuccess: (_task, { caseId }) => invalidateCaseViews(queryClient, caseId, { workbench: true }),
    onError: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: queryKeys.workbenchPrefix }),
        queryClient.invalidateQueries({ queryKey: queryKeys.session }),
      ]);
    },
  });
}

export function useUpdateWorkbenchTask() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: { caseId: string; taskId: string; update: WorkbenchTaskUpdateInput }) =>
      updateWorkbenchTask(input.caseId, input.taskId, input.update),
    onSuccess: (_task, input) =>
      invalidateCaseViews(queryClient, input.caseId, { workbench: true }),
    onError: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: queryKeys.workbenchPrefix }),
        queryClient.invalidateQueries({ queryKey: queryKeys.session }),
      ]);
    },
  });
}

export function useCreateKnowledge() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ input, context }: { input: KnowledgeInput; context: CommandContext }) => {
      assertCommandContextCurrent(context);
      return createKnowledge(input);
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: queryKeys.workbenchPrefix });
    },
  });
}

export function useKnowledge(knowledgeId: string, versionId: string) {
  return useQuery({
    queryKey: ["knowledge", knowledgeId, versionId] as const,
    queryFn: ({ signal }) => getKnowledge(knowledgeId, versionId, signal),
    enabled: knowledgeId !== "" && versionId !== "",
  });
}
