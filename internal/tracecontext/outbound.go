// File metadata (manifest mirror):
// Purpose: Generates service request IDs and W3C attempt trace headers without coupling HTTP clients to telemetry exporters.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

// Package tracecontext propagates attempt identity across internal HTTP calls.
package tracecontext

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
)

// SetAttemptHeaders starts a new request in the trace of the supplied attempt.
func SetAttemptHeaders(header http.Header, attemptID string) {
	header.Set("X-Request-Id", NewRequestID())
	if parent := attemptTraceparent(attemptID); parent != "" {
		header.Set("Traceparent", parent)
	}
}

func NewRequestID() string {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		// Crypto failure is a process-wide emergency; the boundary still answers
		// with a stable fallback identity rather than panicking the exchange.
		return "req-fallback"
	}
	return hex.EncodeToString(buf[:])
}

// attemptTraceparent renders a W3C trace context for one outbound worker call.
// The trace identity is the same deterministic identity the execution event
// exporter derives from the attempt, so an attempt and its model, tool, and
// document calls land in one trace.
func attemptTraceparent(attemptID string) string {
	attemptID = strings.TrimSpace(attemptID)
	if attemptID == "" {
		return ""
	}
	trace := traceSeed(attemptID)
	var span [8]byte
	if _, err := rand.Read(span[:]); err != nil {
		copy(span[:], trace[8:])
	}
	return "00-" + hex.EncodeToString(trace[:]) + "-" + hex.EncodeToString(span[:]) + "-01"
}

func traceSeed(attemptID string) [16]byte {
	sum := sha256.Sum256([]byte(attemptID))
	var trace [16]byte
	copy(trace[:], sum[:16])
	return trace
}
