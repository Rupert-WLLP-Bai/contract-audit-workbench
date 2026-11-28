// File metadata (manifest mirror):
// Purpose: Defines React Query session/case/review queries and mutations, clears private cache on identity changes and applies bounded polling/idempotency behavior.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-28
// Revision: r9
// Copyright: See LICENSE
// End file metadata.

import { useMemo, useRef } from "react";
import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
} from "@tanstack/react-query";
import * as api from "./endpoints";
import {
  assertCommandContextCurrent,
  captureCommandContext,
  isForbidden,
  isUnauthenticated,
} from "./http";
import {
  clearPendingMutationKey,
  idempotencyActorScope,
  newIdempotencyKey,
  pendingMutationKey,
} from "./idempotency";
import type {
  Actor,
  CaseDetail,
  ArchiveInput,
  DecisionInput,
  GenerationInput,
  RemediationCreateInput,
  RemediationSubmitInput,
  RemediationVerifyInput,
  ReportCreateInput,
  SessionAudience,
  CaseProfileInput,
  CaseRelationInput,
  LLMEndpointInput,
  LLMModelSelectionInput,
  ReviewWorkspace,
  UploadDocumentInput,
} from "./types";
import { isActiveAttemptState } from "../domain/review";
import { actorReadContextKey } from "../domain/actor-read-context";
import {
  createClauseProposal,
  decideClauseProposal,
  deriveClauseProposalText,
  listClauseProposals,
  type ClauseProposalDecisionInput,
  type ClauseProposalDerivedTextInput,
  type CreateClauseProposalInput,
} from "./clause-proposals";

export const queryKeys = {
  session: ["session", "client"] as const,
  sessionFor: (audience: SessionAudience) =>
    audience === "admin" ? (["session", "admin"] as const) : queryKeys.session,
  pendingIntakesPrefix: ["intakes", "pending"] as const,
  contractDraftsPrefix: ["contracts", "drafts"] as const,
  contractDrafts: (actorScope: string) => ["contracts", "drafts", actorScope] as const,
  contractLedgerPrefix: ["contracts", "ledger"] as const,
  pendingIntakes: (actorScope: string, cursor: string | null) =>
    ["intakes", "pending", actorScope, cursor] as const,
  cases: ["cases"] as const,
  case: (caseId: string) => ["cases", caseId] as const,
  reviewPrefix: (caseId: string, runId: string) => ["cases", caseId, "reviews", runId] as const,
  review: (caseId: string, runId: string, attemptId?: string | null) =>
    [...queryKeys.reviewPrefix(caseId, runId), attemptId ?? null] as const,
  reviewDiagnostics: (caseId: string, runId: string, attemptId?: string | null) =>
    [...queryKeys.reviewPrefix(caseId, runId), "diagnostics", attemptId ?? null] as const,
  reviewHistory: (caseId: string, latestRunId: string) =>
    ["cases", caseId, "review-history", latestRunId] as const,
  clauseProposals: (caseId: string, actorScope: string) =>
    ["cases", caseId, "clause-proposals", actorScope] as const,
  templatesFor: (actorScope: string, caseId: string) => ["templates", actorScope, caseId] as const,
  settings: ["settings", "client"] as const,
  settingsFor: (audience: SessionAudience) =>
    audience === "admin" ? (["settings", "admin"] as const) : queryKeys.settings,
  llmEndpoint: ["admin", "llm-endpoint"] as const,
  workbenchPrefix: ["workbench"] as const,
  materialParsedDocuments: (caseId: string, materialId: string, version: number) =>
    ["cases", caseId, "materials", materialId, "versions", version, "parsed-documents"] as const,
  materialParsedText: (
    caseId: string,
    materialId: string,
    version: number,
    parsedDocumentId: string,
    offset: number,
  ) =>
    [
      "cases",
      caseId,
      "materials",
      materialId,
      "versions",
      version,
      "parsed-documents",
      parsedDocumentId,
      offset,
    ] as const,
};

async function keyedMutation<T>(
  client: QueryClient,
  operation: string,
  target: string,
  input: unknown,
  send: (key: string) => Promise<T>,
): Promise<T> {
  const actor = client.getQueryData<Actor>(queryKeys.session);
  if (!actor) throw new Error("登录状态不可用，请刷新后重试");
  const commandContext = captureCommandContext(actor);
  const pending = await pendingMutationKey(
    operation,
    idempotencyActorScope(actor),
    target,
    input,
    commandContext,
  );
  assertCommandContextCurrent(commandContext);
  const result = await send(pending.key);
  try {
    clearPendingMutationKey(pending.storageKey);
  } catch {
    try {
      sessionStorage.setItem(pending.storageKey, newIdempotencyKey());
    } catch {
      /* response already succeeded */
    }
  }
  return result;
}
export function clearIdentityQueries(queryClient: QueryClient): void {
  const filter = {
    predicate: (query: { queryKey: readonly unknown[] }) =>
      query.queryKey[0] !== queryKeys.session[0],
  };
  void queryClient.cancelQueries(filter);
  queryClient.removeQueries(filter);
}

export function useSession(audience: SessionAudience = "client") {
  return useQuery({
    queryKey: queryKeys.sessionFor(audience),
    queryFn: ({ signal }) => api.getSession(audience, signal),
    staleTime: 60_000,
    retry: false,
  });
}

export function useContextChoices(audience: SessionAudience) {
  return useQuery({
    queryKey: ["auth", "contexts", audience],
    queryFn: ({ signal }) => api.getContextChoices(audience, signal),
    staleTime: 0,
    retry: false,
  });
}

export function useCases() {
  return useQuery({
    queryKey: queryKeys.cases,
    queryFn: ({ signal }) => api.listCases(signal),
  });
}
export function invalidateCaseViews(
  queryClient: QueryClient,
  caseId: string,
  options: { caseList?: boolean; workbench?: boolean } = {},
): Promise<void[]> {
  const invalidations: Promise<void>[] = [
    queryClient.invalidateQueries({
      queryKey: queryKeys.case(caseId),
      exact: true,
    }),
  ];
  if (options.caseList) {
    invalidations.push(
      queryClient.invalidateQueries({
        queryKey: queryKeys.cases,
        exact: true,
      }),
    );
  }
  if (options.workbench) {
    invalidations.push(queryClient.invalidateQueries({ queryKey: queryKeys.workbenchPrefix }));
  }
  return Promise.all(invalidations);
}

function invalidateReviewHistory(
  queryClient: QueryClient,
  caseId: string,
  runId: string,
): Promise<void> {
  return queryClient.invalidateQueries({
    queryKey: queryKeys.reviewHistory(caseId, runId),
    exact: true,
  });
}

export async function invalidateReviewMutationViews(
  queryClient: QueryClient,
  caseId: string,
  runId: string,
): Promise<void> {
  await Promise.all([
    queryClient.invalidateQueries({
      queryKey: queryKeys.reviewPrefix(caseId, runId),
    }),
    invalidateReviewHistory(queryClient, caseId, runId),
    invalidateCaseViews(queryClient, caseId, {
      caseList: true,
      workbench: true,
    }),
  ]);
}

export function useUpdateCaseProfile(caseId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: CaseProfileInput) => api.updateCaseProfile(caseId, input),
    onSuccess: () =>
      invalidateCaseViews(queryClient, caseId, {
        caseList: true,
        workbench: true,
      }),
  });
}

export function useCreateCaseRelation(caseId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: CaseRelationInput) => api.createCaseRelation(caseId, input),
    onSuccess: () =>
      invalidateCaseViews(queryClient, caseId, {
        caseList: true,
        workbench: true,
      }),
  });
}

export function useDeleteCaseRelation(caseId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (relationId: string) => api.deleteCaseRelation(caseId, relationId),
    onSuccess: () =>
      invalidateCaseViews(queryClient, caseId, {
        caseList: true,
        workbench: true,
      }),
  });
}

export function useCreateCase() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: Parameters<typeof api.createCase>[0]) =>
      keyedMutation(queryClient, "case.create", "new", input, (key) => api.createCase(input, key)),
    onSuccess: () =>
      Promise.all([
        queryClient.invalidateQueries({
          queryKey: queryKeys.cases,
          exact: true,
        }),
        queryClient.invalidateQueries({
          queryKey: queryKeys.workbenchPrefix,
        }),
      ]),
  });
}

export function useCaseDetail(caseId: string) {
  return useQuery({
    queryKey: queryKeys.case(caseId),
    queryFn: ({ signal }) => api.getCase(caseId, signal),
    enabled: caseId !== "",
  });
}

export function useCaseClauseProposals(caseId: string, actorScope: string, enabled: boolean) {
  return useQuery({
    queryKey: queryKeys.clauseProposals(caseId, actorScope),
    queryFn: ({ signal }) => listClauseProposals(caseId, signal),
    enabled: enabled && caseId !== "" && actorScope !== "",
    retry: false,
  });
}

export function useCreateClauseProposal(caseId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: { value: CreateClauseProposalInput; idempotencyKey: string }) =>
      createClauseProposal(caseId, input.value, input.idempotencyKey),
    onSuccess: () =>
      queryClient.invalidateQueries({
        queryKey: ["cases", caseId, "clause-proposals"],
      }),
  });
}

export function useDeriveClauseProposalText(caseId: string, proposalId: string) {
  return useMutation({
    mutationFn: (input: ClauseProposalDerivedTextInput) =>
      deriveClauseProposalText(caseId, proposalId, input),
  });
}

export function useDecideClauseProposal(caseId: string, proposalId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: { value: ClauseProposalDecisionInput; idempotencyKey: string }) =>
      decideClauseProposal(caseId, proposalId, input.value, input.idempotencyKey),
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({
          queryKey: ["cases", caseId, "clause-proposals"],
        }),
        invalidateCaseViews(queryClient, caseId, { caseList: true, workbench: true }),
        queryClient.invalidateQueries({ queryKey: queryKeys.contractLedgerPrefix }),
      ]);
    },
  });
}

export function useMaterialParsedDocuments(
  caseId: string,
  materialId: string | undefined,
  version: number | undefined,
) {
  return useQuery({
    queryKey: queryKeys.materialParsedDocuments(caseId, materialId ?? "", version ?? 0),
    queryFn: ({ signal }) => {
      if (!materialId || !version) throw new Error("缺少材料版本");
      return api.listMaterialParsedDocuments(caseId, materialId, version, signal);
    },
    enabled: caseId !== "" && materialId !== undefined && version !== undefined,
  });
}

export function useMaterialParsedTextPage(
  caseId: string,
  materialId: string | undefined,
  version: number | undefined,
  parsedDocumentId: string | undefined,
  offset: number,
) {
  return useQuery({
    queryKey: queryKeys.materialParsedText(
      caseId,
      materialId ?? "",
      version ?? 0,
      parsedDocumentId ?? "",
      offset,
    ),
    queryFn: ({ signal }) => {
      if (!materialId || !version || !parsedDocumentId) throw new Error("缺少固定解析版本");
      return api.getMaterialParsedTextPage(
        caseId,
        materialId,
        version,
        parsedDocumentId,
        offset,
        32768,
        signal,
      );
    },
    enabled:
      caseId !== "" &&
      materialId !== undefined &&
      version !== undefined &&
      parsedDocumentId !== undefined,
  });
}

export function useTemplates(caseId: string, actor: Actor | null, enabled = true) {
  const actorScope = actorReadContextKey(actor);
  return useQuery({
    queryKey: queryKeys.templatesFor(actorScope, caseId),
    queryFn: ({ signal }) => api.listTemplates(caseId, signal),
    enabled: enabled && caseId !== "" && actor !== null,
    retry: false,
  });
}

export interface ReviewHistoryPageParam {
  runId: string;
  seenRunIds: string[];
}

export function useCaseReviewHistory(caseId: string, latestRunId: string | null) {
  const query = useInfiniteQuery({
    queryKey: queryKeys.reviewHistory(caseId, latestRunId ?? ""),
    queryFn: ({ pageParam, signal }) =>
      api.getReviewHistoryPage(caseId, pageParam.runId, pageParam.seenRunIds, signal),
    initialPageParam: {
      runId: latestRunId ?? "",
      seenRunIds: [],
    } as ReviewHistoryPageParam,
    getNextPageParam: (lastPage, allPages) =>
      lastPage.nextRunId === null || lastPage.cycleDetected
        ? undefined
        : {
            runId: lastPage.nextRunId,
            seenRunIds: allPages.map((page) => page.entry.runId),
          },
    enabled: caseId !== "" && latestRunId !== null,
  });
  const data = useMemo(() => query.data?.pages.map((page) => page.entry), [query.data]);
  // React Query marks the whole query as errored when fetchNextPage fails even
  // though earlier pages remain usable. Only a failure with no loaded page is
  // a total history error; older-page failures surface through olderError.
  const initialError = query.isError && query.data === undefined;
  return {
    ...query,
    data,
    isError: initialError,
    error: initialError ? query.error : null,
    // Background refreshes still count as fetching, but loading one older page
    // must not hide the latest record that is already on screen.
    isFetching: query.isFetching && !query.isFetchingNextPage,
    hasOlder: query.hasNextPage,
    isLoadingOlder: query.isFetchingNextPage,
    olderError: query.isFetchNextPageError ? query.error : null,
    cycleDetected: query.data?.pages.some((page) => page.cycleDetected) ?? false,
    fetchOlder: () => query.fetchNextPage(),
  };
}

export function useUploadDocument(caseId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: UploadDocumentInput) => api.uploadDocument(caseId, input),
    onSuccess: () =>
      invalidateCaseViews(queryClient, caseId, {
        caseList: true,
        workbench: true,
      }),
  });
}

export function useConfirmLegacyMaterialSelection(caseId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: { version: number; document_ids: string[] }) =>
      api.confirmLegacyMaterialSelection(caseId, input),
    onSuccess: () => invalidateCaseViews(queryClient, caseId),
  });
}

export function useReparse(caseId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (documentId: string) => api.reparseDocument(caseId, documentId),
    onSuccess: async (_result, documentId) => {
      const detail = queryClient.getQueryData<CaseDetail>(queryKeys.case(caseId));
      const materialVersion = detail?.material_versions?.find(
        (version) => version.document_id === documentId,
      );
      const parsedDocumentsKey = materialVersion
        ? queryKeys.materialParsedDocuments(
            caseId,
            materialVersion.material_id,
            materialVersion.version,
          )
        : (["cases", caseId, "materials"] as const);
      await Promise.all([
        invalidateCaseViews(queryClient, caseId, { workbench: true }),
        queryClient.invalidateQueries({ queryKey: parsedDocumentsKey }),
      ]);
    },
  });
}

export function useStartReview(caseId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: api.StartReviewInput) =>
      keyedMutation(queryClient, "review.start", caseId, input, (key) =>
        api.startReview(caseId, input, key),
      ),
    onSuccess: () =>
      invalidateCaseViews(queryClient, caseId, {
        caseList: true,
        workbench: true,
      }),
  });
}

interface ReviewPolling {
  scope: string;
  data: ReviewWorkspace | undefined;
  updateCount: number;
  unchanged: number;
  wasLive: boolean;
}

interface ReviewPollQuery {
  state: {
    data: ReviewWorkspace | undefined;
    dataUpdateCount: number;
    error: unknown;
  };
}

function reviewScope(caseId: string, runId: string, attemptId: string | null | undefined): string {
  return JSON.stringify([caseId, runId, attemptId ?? null]);
}

function activeReviewState(data: ReviewWorkspace | undefined): string | undefined {
  return data?.review_attempts?.attempt.state ?? data?.run.state;
}

function advanceReviewPolling(
  previous: ReviewPolling,
  data: ReviewWorkspace | undefined,
  updateCount: number,
  scope: string,
): ReviewPolling {
  if (previous.wasLive) {
    return { scope, data, updateCount, unchanged: 0, wasLive: false };
  }
  if (previous.updateCount !== updateCount) {
    // React Query retains the data reference for structurally identical reads.
    // Only completed unchanged reads advance the bounded 2/4/8s backoff.
    return {
      scope,
      data,
      updateCount,
      unchanged: previous.data === data ? Math.min(previous.unchanged + 1, 2) : 0,
      wasLive: false,
    };
  }
  return previous;
}

function reviewRefetchInterval(
  query: ReviewPollQuery,
  polling: { current: ReviewPolling },
  caseId: string,
  runId: string,
  attemptId: string | null | undefined,
  streamLive: boolean,
): number | false {
  if (isForbidden(query.state.error) || isUnauthenticated(query.state.error)) return false;
  const data = query.state.data;
  const state = activeReviewState(data);
  if (!state || !isActiveAttemptState(state)) return false;
  const scope = reviewScope(caseId, runId, attemptId);
  if (polling.current.scope !== scope) {
    polling.current = { scope, data: undefined, updateCount: 0, unchanged: 0, wasLive: false };
  }
  if (streamLive) {
    polling.current = {
      scope,
      data,
      updateCount: query.state.dataUpdateCount,
      unchanged: 0,
      wasLive: true,
    };
    // A live stream drives immediate refreshes; this is only a safety read.
    return 30_000;
  }
  polling.current = advanceReviewPolling(polling.current, data, query.state.dataUpdateCount, scope);
  return 2_000 * 2 ** polling.current.unchanged;
}

export function useReview(
  caseId: string,
  runId: string,
  attemptId?: string | null,
  streamLive = false,
) {
  const polling = useRef<ReviewPolling>({
    scope: "",
    data: undefined,
    updateCount: 0,
    unchanged: 0,
    wasLive: false,
  });
  return useQuery({
    queryKey: queryKeys.review(caseId, runId, attemptId),
    queryFn: ({ signal }) => api.getReview(caseId, runId, attemptId, signal),
    enabled: caseId !== "" && runId !== "",
    refetchInterval: (query) =>
      reviewRefetchInterval(query, polling, caseId, runId, attemptId, streamLive),
  });
}

export function useReviewDiagnostics(
  caseId: string,
  runId: string,
  attemptId: string | null,
  enabled: boolean,
) {
  return useQuery({
    queryKey: queryKeys.reviewDiagnostics(caseId, runId, attemptId),
    queryFn: ({ signal }) => api.getReviewDiagnostics(caseId, runId, attemptId, signal),
    enabled: enabled && caseId !== "" && runId !== "",
    retry: false,
  });
}

export function useRetryReview(caseId: string, runId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => api.retryReview(caseId, runId),
    onSuccess: () => invalidateReviewMutationViews(queryClient, caseId, runId),
  });
}

export function useCancelReview(caseId: string, runId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => api.cancelReview(caseId, runId),
    onSuccess: () => invalidateReviewMutationViews(queryClient, caseId, runId),
  });
}

export function useSubmitDecision(caseId: string, runId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: { findingId: string; decision: DecisionInput }) =>
      api.submitDecision(caseId, runId, input.findingId, input.decision),
    onSuccess: () => invalidateReviewMutationViews(queryClient, caseId, runId),
  });
}
export function useCreateGeneration(caseId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (command: { input: GenerationInput; idempotencyKey: string }) =>
      api.createGeneration(caseId, command.input, command.idempotencyKey),
    onSuccess: () =>
      invalidateCaseViews(queryClient, caseId, {
        caseList: true,
        workbench: true,
      }),
  });
}

export function useCreateRemediation(caseId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: RemediationCreateInput) => api.createRemediation(caseId, input),
    onSuccess: () =>
      invalidateCaseViews(queryClient, caseId, {
        caseList: true,
        workbench: true,
      }),
  });
}

export function useSubmitRemediation(caseId: string, itemId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: RemediationSubmitInput) => api.submitRemediation(caseId, itemId, input),
    onSuccess: () =>
      invalidateCaseViews(queryClient, caseId, {
        caseList: true,
        workbench: true,
      }),
  });
}

export function useVerifyRemediation(caseId: string, itemId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: RemediationVerifyInput) => api.verifyRemediation(caseId, itemId, input),
    onSuccess: () =>
      invalidateCaseViews(queryClient, caseId, {
        caseList: true,
        workbench: true,
      }),
  });
}

export function useCreateReport(caseId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: ReportCreateInput) =>
      keyedMutation(queryClient, "report.create", caseId, input, (key) =>
        api.createReport(caseId, input, key),
      ),
    onSuccess: () =>
      invalidateCaseViews(queryClient, caseId, {
        caseList: true,
        workbench: true,
      }),
  });
}

export function useArchiveCase(caseId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: ArchiveInput) => api.archiveCase(caseId, input),
    onSuccess: () =>
      invalidateCaseViews(queryClient, caseId, {
        caseList: true,
        workbench: true,
      }),
  });
}

export function useSettings(audience: SessionAudience = "client") {
  return useQuery({
    queryKey: queryKeys.settingsFor(audience),
    queryFn: ({ signal }) => api.getSettings(audience, signal),
  });
}

export function useLLMEndpoint(enabled = true) {
  return useQuery({
    queryKey: queryKeys.llmEndpoint,
    queryFn: ({ signal }) => api.getLLMEndpoint(signal),
    enabled,
    retry: false,
  });
}

function useRefreshLLMEndpoint() {
  const queryClient = useQueryClient();
  return async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: queryKeys.llmEndpoint }),
      queryClient.invalidateQueries({ queryKey: queryKeys.settingsFor("admin") }),
    ]);
  };
}

export function useProbeLLMEndpoint() {
  return useMutation({
    mutationFn: (input: {
      protocol: string;
      base_url: string;
      api_key?: string;
      clear_api_key?: boolean;
    }) => api.probeLLMEndpoint(input),
    retry: false,
  });
}

export function useSaveLLMEndpoint() {
  const refresh = useRefreshLLMEndpoint();
  return useMutation({
    mutationFn: (input: LLMEndpointInput) => api.saveLLMEndpoint(input),
    onSuccess: refresh,
    retry: false,
  });
}

export function useSaveLLMModels() {
  const refresh = useRefreshLLMEndpoint();
  return useMutation({
    mutationFn: (input: LLMModelSelectionInput) => api.saveLLMModels(input),
    onSuccess: refresh,
    retry: false,
  });
}
