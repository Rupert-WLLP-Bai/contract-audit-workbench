// File metadata (manifest mirror):
// Purpose: Owns RulePack queries, lifecycle mutations, cache keys and invalidation for the administration screens.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-28
// Updated: 2026-11-28
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  approveRulePack,
  createRulePack,
  disableRulePack,
  editRulePack,
  getRulePack,
  getRulePackHistory,
  listRulePacks,
  publishRulePack,
  rollbackRulePack,
  testRulePack,
  validateRulePack,
  type RulePackManifestInput,
  type RulePackTestInput,
} from "./rulepacks";

const rulePackPrefix = ["admin", "rulepacks"] as const;
const rulePackQueryKeys = {
  list: [...rulePackPrefix, "list"] as const,
  detail: (packId: string, version: string) =>
    [...rulePackPrefix, "detail", packId, version] as const,
  history: (packId: string) => [...rulePackPrefix, "history", packId] as const,
};

export function useRulePacks(enabled = true) {
  return useQuery({
    queryKey: rulePackQueryKeys.list,
    queryFn: ({ signal }) => listRulePacks(signal),
    enabled,
    retry: false,
  });
}

export function useRulePack(packId: string, version: string) {
  return useQuery({
    queryKey: rulePackQueryKeys.detail(packId, version),
    queryFn: ({ signal }) => getRulePack(packId, version, signal),
    enabled: packId !== "" && version !== "",
    retry: false,
  });
}

export function useRulePackHistory(packId: string) {
  return useQuery({
    queryKey: rulePackQueryKeys.history(packId),
    queryFn: ({ signal }) => getRulePackHistory(packId, signal),
    enabled: packId !== "",
    retry: false,
  });
}

function useRulePackMutation<TInput, TOutput>(mutationFn: (input: TInput) => Promise<TOutput>) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn,
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: rulePackPrefix });
    },
    retry: false,
  });
}

export function useCreateRulePack() {
  return useRulePackMutation((manifest: RulePackManifestInput) => createRulePack(manifest));
}

export function useEditRulePack(packId: string, version: string) {
  return useRulePackMutation(
    (input: { expectedRevision: number; manifest: RulePackManifestInput }) =>
      editRulePack(packId, version, input.expectedRevision, input.manifest),
  );
}

export function useValidateRulePack(packId: string, version: string) {
  return useRulePackMutation((expectedRevision: number) =>
    validateRulePack(packId, version, expectedRevision),
  );
}

export function useApproveRulePack(packId: string, version: string) {
  return useRulePackMutation((input: { expectedRevision: number; expectedContentHash: string }) =>
    approveRulePack(packId, version, input.expectedRevision, input.expectedContentHash),
  );
}

export function usePublishRulePack(packId: string, version: string) {
  return useRulePackMutation(
    (input: {
      expectedRevision: number;
      expectedPointerRevision: number;
      idempotencyKey: string;
    }) =>
      publishRulePack(
        packId,
        version,
        input.expectedRevision,
        input.expectedPointerRevision,
        input.idempotencyKey,
      ),
  );
}

export function useDisableRulePack(packId: string, version: string) {
  return useRulePackMutation(
    (input: { expectedRevision: number; expectedPointerRevision: number }) =>
      disableRulePack(packId, version, input.expectedRevision, input.expectedPointerRevision),
  );
}

export function useRollbackRulePack(packId: string) {
  return useRulePackMutation(
    (input: { version: string; expectedPointerRevision: number; idempotencyKey: string }) =>
      rollbackRulePack(packId, input.version, input.expectedPointerRevision, input.idempotencyKey),
  );
}

export function useTestRulePack(packId: string, version: string) {
  return useMutation({
    mutationFn: (input: RulePackTestInput) => testRulePack(packId, version, input),
    retry: false,
  });
}
