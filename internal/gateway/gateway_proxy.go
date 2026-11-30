// File metadata (manifest mirror):
// Purpose: Implements the gateway's reverse proxy internals: per-service upstream and replica state, the replica transport with stream-header budgets and retries, replayable request bodies, and healthy-replica picking. Related `gateway` operations include newUpstream, serve, newProxy, replicaTransport, requestForReplica.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"contractaudit/internal/telemetry"
)

type replica struct {
	target             *url.URL
	identity           string
	checked            bool
	healthy            bool
	failures           int
	successes          int
	failureSince       time.Time
	unhealthySince     time.Time
	lastRequestFailure time.Time
}

type upstream struct {
	role            string
	replicas        []*replica
	token           string
	requestSequence atomic.Uint64

	mu                sync.Mutex
	next              int
	failureThreshold  int
	recoveryThreshold int
	transports        []*http.Transport

	// pooled and stream may retry only safe reads before any response is
	// returned. nonReplayable handles methods and bodies that must be sent once.
	pooled        *httputil.ReverseProxy
	nonReplayable *httputil.ReverseProxy
	stream        *httputil.ReverseProxy
}

func newUpstream(role string, urls []*url.URL, token string, failureThreshold, recoveryThreshold int) *upstream {
	up := &upstream{
		role:              role,
		replicas:          make([]*replica, len(urls)),
		token:             token,
		failureThreshold:  failureThreshold,
		recoveryThreshold: recoveryThreshold,
	}
	for i, target := range urls {
		identity := sha256.Sum256([]byte(target.String()))
		up.replicas[i] = &replica{target: target, identity: hex.EncodeToString(identity[:8])}
	}
	pooledTransport := upstreamTransport(upstreamHeaderTimeout, true)
	headerTimeout := upstreamHeaderTimeout
	if role == "document" {
		// Document uploads and parsing can take longer than the generic header
		// timeout. Their request contexts already enforce the configured limits.
		headerTimeout = 0
	}
	nonReplayableTransport := upstreamTransport(headerTimeout, false)
	streamTransport := upstreamTransport(streamHeaderTimeout, true)
	up.transports = []*http.Transport{pooledTransport, nonReplayableTransport, streamTransport}
	up.pooled = up.newProxy(pooledTransport, 0)
	up.nonReplayable = up.newProxy(nonReplayableTransport, 0)
	up.stream = up.newProxy(streamTransport, streamHeaderTimeout)
	return up
}

func (up *upstream) close() {
	for _, transport := range up.transports {
		transport.CloseIdleConnections()
	}
}

func upstreamTransport(headerTimeout time.Duration, keepAlives bool) *http.Transport {
	return &http.Transport{
		DisableKeepAlives: !keepAlives,
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   32,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: headerTimeout,
	}
}

// propagateBoundaryHeaders continues the trace and request identity the edge
// boundary assigned onto the proxied request. Both identities live in the
// request context the boundary established, so a caller-supplied header is
// replaced by the validated bounded identity rather than forwarded as-is.
// The next hop's own boundary revalidates them: defense in depth, not trust.
func propagateBoundaryHeaders(request *http.Request) {
	boundary, ok := telemetry.BoundaryFromContext(request.Context())
	if !ok {
		request.Header.Del("X-Request-Id")
		request.Header.Del("Traceparent")
		return
	}
	request.Header.Set("X-Request-Id", boundary.RequestID)
	request.Header.Set("Traceparent", boundary.Traceparent())
}

// idempotent reports whether the transport may reuse a connection for this
// method. Only methods the frozen contract treats as safe are pooled.
func idempotent(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	default:
		return false
	}
}

func (up *upstream) serve(method string, class class, w http.ResponseWriter, r *http.Request) {
	proxy := up.nonReplayable
	if idempotent(method) {
		proxy = up.pooled
		if class == classStream {
			proxy = up.stream
		}
	}
	proxy.ServeHTTP(w, r)
}

func (up *upstream) newProxy(transport http.RoundTripper, streamHeaderBudget time.Duration) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Transport:     &replicaTransport{upstream: up, base: transport, streamHeaderBudget: streamHeaderBudget},
		FlushInterval: -1,
		ErrorLog:      log.New(log.Writer(), "gateway "+up.role+": ", log.LstdFlags),
		ErrorHandler:  proxyError,
		// The edge boundary already wrote the authoritative request identity,
		// and the upstream echoes the same propagated identity. Its copy is
		// dropped so the client sees exactly one value.
		ModifyResponse: func(response *http.Response) error {
			response.Header.Del("X-Request-Id")
			response.Header.Del("Traceparent")
			return nil
		},
		Director: func(request *http.Request) {
			// ReverseProxy requires an absolute target before it invokes Transport.
			// replicaTransport replaces this placeholder with a currently healthy target.
			target := up.replicas[0].target
			request.URL.Scheme = target.Scheme
			request.URL.Host = target.Host
			// The incoming Host header is preserved: a service decides whether a
			// browser origin matches its own host, and rewriting Host would break
			// that check without adding any authority here.
			stripForgedHeaders(request.Header)
			request.Header.Set("X-Contract-Service-Key", up.token)
			propagateBoundaryHeaders(request)
		},
	}
}

type replicaTransport struct {
	upstream           *upstream
	base               http.RoundTripper
	streamHeaderBudget time.Duration
}

func (transport *replicaTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	requestID := transport.upstream.requestSequence.Add(1)
	if err := request.Context().Err(); err != nil {
		logGatewayRequestAttempt(transport.upstream, requestID, 0, nil, request.Method, "context_closed", 0, time.Now())
		return nil, err
	}
	retrySafe := retrySafeRequest(request)
	maxAttempts := 1
	if retrySafe {
		maxAttempts = len(transport.upstream.replicas)
	}
	var tried [maxReplicasPerService]bool
	streamGuard := newStreamHeaderGuard(request, transport.streamHeaderBudget)
	defer streamGuard.stop()
	for attempt := range maxAttempts {
		attemptStarted := time.Now()
		replica, ok := transport.upstream.pickHealthy(tried[:len(transport.upstream.replicas)])
		if !ok {
			streamGuard.stop()
			logGatewayRequestAttempt(transport.upstream, requestID, attempt+1, nil, request.Method, "no_healthy_replica", 0, attemptStarted)
			return nil, errNoHealthyReplica
		}
		response, err, requestBuildFailed := transport.roundTripAttempt(request, replica, attempt, streamGuard, requestID, attemptStarted)
		if requestBuildFailed {
			return nil, err
		}
		if err == nil {
			return transport.finishResponse(response, replica, request.Method, streamGuard, requestID, attempt+1, attemptStarted)
		}
		if terminalErr := transport.reportRoundTripFailure(request, replica, streamGuard, requestID, attempt+1, attemptStarted); terminalErr != nil {
			return nil, terminalErr
		}
		if !retrySafe {
			return nil, err
		}
	}
	return nil, errNoHealthyReplica
}

func (transport *replicaTransport) finishResponse(response *http.Response, replica *replica, method string, guard *streamHeaderGuard, requestID uint64, attempt int, started time.Time) (*http.Response, error) {
	if guard.responseTimedOut(response) {
		logGatewayRequestAttempt(transport.upstream, requestID, attempt, replica, method, "stream_header_timeout", 0, started)
		return nil, context.DeadlineExceeded
	}
	logGatewayRequestAttempt(transport.upstream, requestID, attempt, replica, method, "response_headers", response.StatusCode, started)
	return response, nil
}

func retrySafeRequest(request *http.Request) bool {
	return (request.Method == http.MethodGet || request.Method == http.MethodHead) && replayableBody(request)
}

type streamHeaderGuard struct {
	requestContext context.Context
	cancel         context.CancelFunc
	timer          *time.Timer
	deadline       <-chan struct{}
}

func newStreamHeaderGuard(request *http.Request, budget time.Duration) *streamHeaderGuard {
	guard := &streamHeaderGuard{}
	if budget <= 0 {
		return guard
	}
	if _, hasDeadline := request.Context().Deadline(); hasDeadline {
		return guard
	}
	streamContext, cancel := context.WithCancel(request.Context())
	deadline := make(chan struct{})
	guard.requestContext = streamContext
	guard.cancel = cancel
	guard.deadline = deadline
	guard.timer = time.AfterFunc(budget, func() {
		close(deadline)
		cancel()
	})
	return guard
}

func (guard *streamHeaderGuard) stop() {
	if guard.timer != nil {
		guard.timer.Stop()
	}
	if guard.cancel != nil {
		guard.cancel()
	}
}

func (guard *streamHeaderGuard) bind(request *http.Request) *http.Request {
	if guard.requestContext == nil {
		return request
	}
	return request.WithContext(guard.requestContext)
}

func (guard *streamHeaderGuard) responseTimedOut(response *http.Response) bool {
	if guard.timer == nil {
		return false
	}
	if !guard.timer.Stop() {
		if response.Body != nil {
			_ = response.Body.Close()
		}
		guard.cancel()
		return true
	}
	if response.Body != nil {
		response.Body = &cancelReadCloser{ReadCloser: response.Body, cancel: guard.cancel}
		guard.cancel = nil
	} else {
		guard.cancel()
		guard.cancel = nil
	}
	guard.timer = nil
	return false
}

func (transport *replicaTransport) roundTripAttempt(request *http.Request, replica *replica, attempt int, guard *streamHeaderGuard, requestID uint64, started time.Time) (*http.Response, error, bool) {
	attemptRequest, err := requestForReplica(request, replica.target, attempt > 0)
	if err != nil {
		guard.stop()
		logGatewayRequestAttempt(transport.upstream, requestID, attempt+1, replica, request.Method, "request_build_failure", 0, started)
		return nil, err, true
	}
	attemptRequest = guard.bind(attemptRequest)
	response, err := transport.base.RoundTrip(attemptRequest)
	return response, err, false
}

func (transport *replicaTransport) reportRoundTripFailure(request *http.Request, replica *replica, guard *streamHeaderGuard, requestID uint64, attempt int, started time.Time) error {
	select {
	case <-guard.deadline:
		guard.stop()
		logGatewayRequestAttempt(transport.upstream, requestID, attempt, replica, request.Method, "stream_header_timeout", 0, started)
		return context.DeadlineExceeded
	default:
	}
	if err := request.Context().Err(); err != nil {
		guard.stop()
		outcome := "context_cancelled"
		if errors.Is(err, context.DeadlineExceeded) {
			outcome = "context_deadline"
		}
		logGatewayRequestAttempt(transport.upstream, requestID, attempt, replica, request.Method, outcome, 0, started)
		return err
	}
	transport.upstream.observeRequestFailure(replica)
	logGatewayRequestAttempt(transport.upstream, requestID, attempt, replica, request.Method, "transport_failure", 0, started)
	return nil
}

func logGatewayRequestAttempt(upstream *upstream, requestID uint64, attempt int, replica *replica, method, outcome string, status int, started time.Time) {
	replicaID := "none"
	if replica != nil {
		replicaID = replica.identity
	}
	log.Printf("gateway_upstream_request role=%s request=%d attempt=%d replica=%s method=%s outcome=%s status=%d elapsed_ms=%d", upstream.role, requestID, attempt, replicaID, method, outcome, status, time.Since(started).Milliseconds())
}

type cancelReadCloser struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (body *cancelReadCloser) Close() error {
	err := body.ReadCloser.Close()
	body.cancel()
	return err
}

func replayableBody(request *http.Request) bool {
	return request.Body == nil || request.Body == http.NoBody || request.GetBody != nil
}

func requestForReplica(request *http.Request, target *url.URL, retry bool) (*http.Request, error) {
	attempt := request.Clone(request.Context())
	attempt.URL.Scheme = target.Scheme
	attempt.URL.Host = target.Host
	if retry && request.Body != nil && request.Body != http.NoBody {
		body, err := request.GetBody()
		if err != nil {
			return nil, err
		}
		attempt.Body = body
	}
	return attempt, nil
}

func (up *upstream) pickHealthy(excluded []bool) (*replica, bool) {
	up.mu.Lock()
	defer up.mu.Unlock()
	count := len(up.replicas)
	for offset := range count {
		index := (up.next + offset) % count
		if excluded[index] || !up.replicas[index].healthy {
			continue
		}
		up.next = (index + 1) % count
		excluded[index] = true
		return up.replicas[index], true
	}
	return nil, false
}

func (up *upstream) hasHealthyReplica() bool {
	up.mu.Lock()
	defer up.mu.Unlock()
	for _, replica := range up.replicas {
		if replica.healthy {
			return true
		}
	}
	return false
}
