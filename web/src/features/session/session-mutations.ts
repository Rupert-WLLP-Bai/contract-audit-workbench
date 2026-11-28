// File metadata (manifest mirror):
// Purpose: Owns Web session mutations, confirmation, epoch-checked revalidation, and session recovery.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-28
// Updated: 2026-11-28
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

import { useMutation, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { broadcastContextInvalidation } from "../../api/context-sync";
import { getSession, login, logout, switchContext } from "../../api/endpoints";
import {
  assertCommandContextCurrent,
  getSessionEpoch,
  invalidateSessionIdentity,
  setSessionIdentity,
  type CommandContext,
} from "../../api/http";
import { clearIdentityQueries, queryKeys } from "../../api/queries";
import type { Actor, SessionAudience } from "../../api/types";
import { clearAllDecisionDrafts } from "../../hooks/decision-drafts";
import { clearAllEvidenceDrafts } from "../review/evidence-request-drafts";

function publishSession(queryClient: QueryClient, audience: SessionAudience, actor: Actor): void {
  const queryKey = queryKeys.sessionFor(audience);
  // An earlier session read can still arrive after the confirmed session.
  void queryClient.cancelQueries({ queryKey, exact: true });
  queryClient.setQueryData(queryKey, actor);
}

export function revalidateSessionContext(
  queryClient: QueryClient,
  audience: SessionAudience,
): Promise<Actor | undefined> {
  const epoch = getSessionEpoch();
  return getSession(audience)
    .then((session) => {
      if (epoch !== getSessionEpoch()) return undefined;
      if (setSessionIdentity(session)) clearAllEvidenceDrafts();
      clearIdentityQueries(queryClient);
      publishSession(queryClient, audience, session);
      return session;
    })
    .catch(async (error: unknown) => {
      // A concurrent revalidation can publish its result before this catch runs.
      if (epoch !== getSessionEpoch()) return undefined;
      invalidateSessionIdentity();
      clearIdentityQueries(queryClient);
      await queryClient.resetQueries({ queryKey: queryKeys.sessionFor(audience) });
      throw error;
    });
}

export function useSwitchContext(audience: SessionAudience) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({
      membershipId,
      context,
    }: {
      membershipId: string;
      context: CommandContext;
    }) => {
      const actor = queryClient.getQueryData<Actor>(queryKeys.sessionFor(audience));
      if (!actor || !actor.context_switch_enabled) throw new Error("当前会话未启用上下文切换");
      assertCommandContextCurrent(context);
      return switchContext(audience, membershipId, context);
    },
    onMutate: async ({ context }) => {
      assertCommandContextCurrent(context);
      clearAllDecisionDrafts();
      clearAllEvidenceDrafts();
      await queryClient.cancelQueries();
      clearIdentityQueries(queryClient);
    },
    onSuccess: (session) => {
      setSessionIdentity(session);
      clearIdentityQueries(queryClient);
      publishSession(queryClient, audience, session);
      broadcastContextInvalidation();
    },
    onError: async () => {
      await revalidateSessionContext(queryClient, audience).catch(() => undefined);
    },
  });
}

export function useLogin(audience: SessionAudience = "client") {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: { username: string; password: string }) =>
      login(input.username, input.password, audience),
    onSuccess: (actor: Actor) => {
      if (setSessionIdentity(actor)) {
        clearAllEvidenceDrafts();
        clearIdentityQueries(queryClient);
      }
      publishSession(queryClient, audience, actor);
    },
  });
}

export function useLogout(audience: SessionAudience = "client") {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => logout(audience),
    onSettled: () => {
      setSessionIdentity(null);
      clearAllEvidenceDrafts();
      clearIdentityQueries(queryClient);
      void queryClient.resetQueries({
        queryKey: queryKeys.sessionFor(audience),
      });
    },
  });
}
