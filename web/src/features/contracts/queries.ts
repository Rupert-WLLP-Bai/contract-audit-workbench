// File metadata (manifest mirror):
// Purpose: Provides contract-specific React Query reads with actor-scoped cache keys and cancellation.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-14
// Updated: 2026-11-14
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  createContractSavedView,
  deleteContractSavedView,
  listContractAcceptances,
  listContractDeliveries,
  listContractLedger,
  listContractReminders,
  listContractSavedViews,
  listMyContractReminderInbox,
  replaceContractSavedView,
  type ContractLedgerColumn,
  type ContractLedgerFilter,
} from "../../api/contracts";
import { queryKeys } from "../../api/queries";
import type { Actor } from "../../api/types";
import { actorReadContextKey } from "../../domain/actor-read-context";

const contractSavedViewsPrefix = ["contracts", "views"] as const;

export function useContractRemindersQuery(
  contractId: string,
  revisionId: string | null,
  rowVersion: number,
  actor: Actor | null,
  contractActive: boolean,
  enabled = true,
) {
  const actorScope = actorReadContextKey(actor);
  return useQuery({
    queryKey: [
      "contracts",
      "reminders",
      actorScope,
      contractId,
      revisionId,
      rowVersion,
      contractActive,
    ] as const,
    queryFn: ({ signal }) => listContractReminders(contractId, signal),
    enabled: enabled && actor !== null && contractId !== "",
    retry: false,
  });
}

export function useContractReminderInboxQuery(actor: Actor | null) {
  const actorScope = actorReadContextKey(actor);
  return useQuery({
    queryKey: ["contracts", "reminder-inbox", actorScope] as const,
    queryFn: ({ signal }) => listMyContractReminderInbox(signal),
    enabled: actor !== null,
    retry: false,
  });
}

export function useContractFulfillmentQuery(
  contractId: string,
  revisionId: string | null,
  rowVersion: number,
  actor: Actor | null,
  enabled = true,
) {
  const actorScope = actorReadContextKey(actor);
  return useQuery({
    queryKey: ["contracts", "fulfillment", actorScope, contractId, revisionId, rowVersion] as const,
    queryFn: async ({ signal }) => {
      const [deliveries, acceptances] = await Promise.all([
        listContractDeliveries(contractId, signal),
        listContractAcceptances(contractId, signal),
      ]);
      return { deliveries, acceptances };
    },
    enabled: enabled && actor !== null && contractId !== "",
    retry: false,
  });
}

export function useContractLedger(
  filter: ContractLedgerFilter,
  actorScope: string,
  enabled: boolean,
) {
  const query = JSON.stringify(filter);
  return useInfiniteQuery({
    queryKey: [...queryKeys.contractLedgerPrefix, actorScope, query] as const,
    queryFn: ({ pageParam, signal }) => listContractLedger(filter, pageParam, 25, signal),
    initialPageParam: null as string | null,
    getNextPageParam: (lastPage) => (lastPage.has_more ? lastPage.next_cursor : undefined),
    enabled,
  });
}

export function useContractSavedViews(actorScope: string, enabled: boolean) {
  return useQuery({
    queryKey: [...contractSavedViewsPrefix, actorScope] as const,
    queryFn: ({ signal }) => listContractSavedViews(signal),
    enabled,
  });
}

export function useCreateContractSavedView() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: {
      name: string;
      filter: ContractLedgerFilter;
      columns: ContractLedgerColumn[];
    }) => createContractSavedView(input.name, input.filter, input.columns),
    onSuccess: () =>
      queryClient.invalidateQueries({
        queryKey: contractSavedViewsPrefix,
      }),
  });
}

export function useReplaceContractSavedView() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: {
      viewId: string;
      expectedRowVersion: number;
      name: string;
      filter: ContractLedgerFilter;
      columns: ContractLedgerColumn[];
    }) =>
      replaceContractSavedView(
        input.viewId,
        input.expectedRowVersion,
        input.name,
        input.filter,
        input.columns,
      ),
    onSuccess: () =>
      queryClient.invalidateQueries({
        queryKey: contractSavedViewsPrefix,
      }),
  });
}

export function useDeleteContractSavedView() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: { viewId: string; expectedRowVersion: number }) =>
      deleteContractSavedView(input.viewId, input.expectedRowVersion),
    onSuccess: () =>
      queryClient.invalidateQueries({
        queryKey: contractSavedViewsPrefix,
      }),
  });
}
