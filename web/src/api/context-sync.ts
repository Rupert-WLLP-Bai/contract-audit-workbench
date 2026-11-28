// File metadata (manifest mirror):
// Purpose: Transports session-context invalidation between tabs with BroadcastChannel and a storage fallback, and disposes browser listeners.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-02
// Updated: 2026-11-28
// Revision: r3
// Copyright: See LICENSE
// End file metadata.

const CHANNEL_NAME = "caw-session-context";
const STORAGE_SIGNAL_KEY = "caw:session-context-invalidated";
const CONTEXT_BROADCAST_EVENT = "caw:context-broadcast";

export function broadcastContextInvalidation(): void {
  window.dispatchEvent(new Event(CONTEXT_BROADCAST_EVENT));
}

export function installContextInvalidation(onInvalidate: () => void): (() => void) | undefined {
  if (typeof window === "undefined") return;
  const listeners = new AbortController();
  const listenerOptions = { signal: listeners.signal };
  const channel =
    typeof BroadcastChannel !== "undefined" ? new BroadcastChannel(CHANNEL_NAME) : null;

  channel?.addEventListener(
    "message",
    (event: MessageEvent<unknown>) => {
      if (event.data === "invalidate") onInvalidate();
    },
    listenerOptions,
  );

  window.addEventListener(
    "storage",
    (event) => {
      // The sender also removes the temporary marker, which is not another signal.
      if (event.key === STORAGE_SIGNAL_KEY && event.newValue !== null) onInvalidate();
    },
    listenerOptions,
  );

  window.addEventListener(
    CONTEXT_BROADCAST_EVENT,
    () => {
      channel?.postMessage("invalidate");
      if (channel) return;
      try {
        localStorage.setItem(STORAGE_SIGNAL_KEY, crypto.randomUUID());
        localStorage.removeItem(STORAGE_SIGNAL_KEY);
      } catch {
        // Some browsing modes do not allow local storage.
      }
    },
    listenerOptions,
  );

  return () => {
    listeners.abort();
    channel?.close();
  };
}
