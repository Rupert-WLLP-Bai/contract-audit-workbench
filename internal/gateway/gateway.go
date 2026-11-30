// File metadata (manifest mirror):
// Purpose: implements the edge reverse proxy in front of the independently deployed services. The gateway is deliberately thin: it is not an authorization authority and it repeats no business logic. It chooses an owning service… Related `gateway` operations include FromEnv, loadGatewayEnv, loadPositiveUploadLimit, loadPositiveInts.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-26
// Revision: r3
// Copyright: See LICENSE
// End file metadata.

// Package gateway implements the edge reverse proxy in front of the
// independently deployed services.
//
// The gateway is deliberately thin: it is not an authorization authority and it
// repeats no business logic. It chooses an owning service from the shared
// routing table (httpapi.OperationOwnedBy), removes every internal or
// forwarded header a caller could have forged, and presents exactly the
// per-service credential that service is configured to require. The user's
// session cookie and Authorization header pass through untouched, and every
// downstream service still performs its own session, audience, and case
// authorization.
package gateway

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultMaxUploadBytes    = 33 << 20
	defaultMaxInflight       = 128
	defaultMaxUploads        = 16
	defaultRequestTimeout    = 3 * time.Minute
	defaultUploadTimeout     = 10 * time.Minute
	defaultHealthInterval    = time.Second
	defaultHealthTimeout     = 500 * time.Millisecond
	defaultFailureThreshold  = 2
	defaultRecoveryThreshold = 2
	maxReplicasPerService    = 16
	minHealthInterval        = 100 * time.Millisecond
	maxHealthInterval        = 30 * time.Second
	minHealthTimeout         = 50 * time.Millisecond
	maxHealthTimeout         = 5 * time.Second
	maxHealthThreshold       = 10
	upstreamHeaderTimeout    = 60 * time.Second
	streamHeaderTimeout      = 15 * time.Second
)

var errNoHealthyReplica = errors.New("no healthy upstream replica")

// Config is the complete edge configuration. Every upstream URL and every
// per-service credential is required: the gateway has no fallback that could
// silently route a request to a service it cannot authenticate to.
type Config struct {
	CoreURLs       []string
	DocumentURL    string
	ExecutionURL   string
	ToolURLs       []string
	CoreToken      string
	DocumentToken  string
	ExecutionToken string
	ToolToken      string

	MaxUploadBytes int64
	MaxInflight    int
	MaxUploads     int
	RequestTimeout time.Duration
	UploadTimeout  time.Duration

	HealthInterval          time.Duration
	HealthTimeout           time.Duration
	HealthFailureThreshold  int
	HealthRecoveryThreshold int
}

// FromEnv reads the edge configuration. Lists accept comma-separated base URLs;
// the gateway rotates across replicas that its readiness monitor marks healthy.
func FromEnv() (Config, error) {
	config := Config{
		CoreURLs:       splitList(os.Getenv("CORE_URLS")),
		ToolURLs:       splitList(os.Getenv("TOOL_URLS")),
		DocumentURL:    strings.TrimSpace(os.Getenv("DOCUMENT_URL")),
		ExecutionURL:   strings.TrimSpace(os.Getenv("EXECUTION_URL")),
		CoreToken:      strings.TrimSpace(os.Getenv("GATEWAY_CORE_TOKEN")),
		DocumentToken:  strings.TrimSpace(os.Getenv("GATEWAY_DOCUMENT_TOKEN")),
		ExecutionToken: strings.TrimSpace(os.Getenv("GATEWAY_EXECUTION_TOKEN")),
		ToolToken:      strings.TrimSpace(os.Getenv("GATEWAY_TOOL_TOKEN")),

		MaxUploadBytes:          defaultMaxUploadBytes,
		MaxInflight:             defaultMaxInflight,
		MaxUploads:              defaultMaxUploads,
		RequestTimeout:          defaultRequestTimeout,
		UploadTimeout:           defaultUploadTimeout,
		HealthInterval:          defaultHealthInterval,
		HealthTimeout:           defaultHealthTimeout,
		HealthFailureThreshold:  defaultFailureThreshold,
		HealthRecoveryThreshold: defaultRecoveryThreshold,
	}
	if err := loadGatewayEnv(&config); err != nil {
		return Config{}, err
	}
	if err := normalizeHealthConfig(&config); err != nil {
		return Config{}, err
	}
	return config, nil
}

func loadGatewayEnv(config *Config) error {
	if err := loadPositiveUploadLimit(&config.MaxUploadBytes); err != nil {
		return err
	}
	if err := loadPositiveInts([]struct {
		name   string
		target *int
	}{
		{"GATEWAY_MAX_INFLIGHT", &config.MaxInflight}, {"GATEWAY_MAX_UPLOADS", &config.MaxUploads},
		{"GATEWAY_HEALTH_FAILURE_THRESHOLD", &config.HealthFailureThreshold}, {"GATEWAY_HEALTH_RECOVERY_THRESHOLD", &config.HealthRecoveryThreshold},
	}); err != nil {
		return err
	}
	return loadPositiveDurations([]struct {
		name   string
		target *time.Duration
	}{
		{"GATEWAY_REQUEST_TIMEOUT", &config.RequestTimeout}, {"GATEWAY_UPLOAD_TIMEOUT", &config.UploadTimeout},
		{"GATEWAY_HEALTH_INTERVAL", &config.HealthInterval}, {"GATEWAY_HEALTH_TIMEOUT", &config.HealthTimeout},
	})
}

func loadPositiveUploadLimit(target *int64) error {
	raw := strings.TrimSpace(os.Getenv("GATEWAY_MAX_UPLOAD_BYTES"))
	if raw == "" {
		return nil
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < 1 {
		return errors.New("GATEWAY_MAX_UPLOAD_BYTES must be a positive integer")
	}
	*target = value
	return nil
}

func loadPositiveInts(items []struct {
	name   string
	target *int
}) error {
	for _, item := range items {
		raw := strings.TrimSpace(os.Getenv(item.name))
		if raw == "" {
			continue
		}
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 {
			return fmt.Errorf("%s must be a positive integer", item.name)
		}
		*item.target = value
	}
	return nil
}

func loadPositiveDurations(items []struct {
	name   string
	target *time.Duration
}) error {
	for _, item := range items {
		raw := strings.TrimSpace(os.Getenv(item.name))
		if raw == "" {
			continue
		}
		value, err := time.ParseDuration(raw)
		if err != nil || value <= 0 {
			return fmt.Errorf("%s must be a positive Go duration", item.name)
		}
		*item.target = value
	}
	return nil
}

func normalizeHealthConfig(config *Config) error {
	if config.HealthInterval == 0 {
		config.HealthInterval = defaultHealthInterval
	}
	if config.HealthTimeout == 0 {
		config.HealthTimeout = defaultHealthTimeout
	}
	if config.HealthFailureThreshold == 0 {
		config.HealthFailureThreshold = defaultFailureThreshold
	}
	if config.HealthRecoveryThreshold == 0 {
		config.HealthRecoveryThreshold = defaultRecoveryThreshold
	}
	return validateHealthConfig(*config)
}

func validateHealthConfig(config Config) error {
	if config.HealthInterval < minHealthInterval || config.HealthInterval > maxHealthInterval {
		return errors.New("GATEWAY_HEALTH_INTERVAL must be between 100ms and 30s")
	}
	if config.HealthTimeout < minHealthTimeout || config.HealthTimeout > maxHealthTimeout || config.HealthTimeout > config.HealthInterval {
		return errors.New("GATEWAY_HEALTH_TIMEOUT must be between 50ms and 5s and no greater than the health interval")
	}
	return validateHealthThresholds(config)
}

func validateHealthThresholds(config Config) error {
	if config.HealthFailureThreshold < 1 || config.HealthFailureThreshold > maxHealthThreshold {
		return errors.New("GATEWAY_HEALTH_FAILURE_THRESHOLD must be between 1 and 10")
	}
	if config.HealthRecoveryThreshold < 1 || config.HealthRecoveryThreshold > maxHealthThreshold {
		return errors.New("GATEWAY_HEALTH_RECOVERY_THRESHOLD must be between 1 and 10")
	}
	return nil
}

func splitList(value string) []string {
	var items []string
	for item := range strings.SplitSeq(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}

type class int

const (
	classRequest class = iota
	classStream
	classUpload
)

// Gateway routes one operation to the single service that owns it.
type Gateway struct {
	upstreams []*upstream

	inflight chan struct{}
	uploads  chan struct{}

	maxUploadBytes int64
	requestTimeout time.Duration
	uploadTimeout  time.Duration

	healthInterval time.Duration
	healthTimeout  time.Duration
	probe          *http.Client

	lifecycleMu    sync.Mutex
	healthStarted  bool
	healthClosed   bool
	healthCancel   context.CancelFunc
	healthDone     chan struct{}
	healthInitial  chan struct{}
	transportClose sync.Once
}

type upstreamRoleConfig struct {
	role      string
	urls      []string
	token     string
	tokenName string
}

// New validates the configuration and builds one reverse proxy per service.
func New(config Config) (*Gateway, error) {
	roles := []upstreamRoleConfig{
		{"core", config.CoreURLs, config.CoreToken, "GATEWAY_CORE_TOKEN"},
		{"document", oneURL(config.DocumentURL), config.DocumentToken, "GATEWAY_DOCUMENT_TOKEN"},
		{"execution", oneURL(config.ExecutionURL), config.ExecutionToken, "GATEWAY_EXECUTION_TOKEN"},
		{"tool", config.ToolURLs, config.ToolToken, "GATEWAY_TOOL_TOKEN"},
	}
	if err := normalizeHealthConfig(&config); err != nil {
		return nil, err
	}
	if config.MaxUploadBytes < 1 || config.MaxInflight < 1 || config.MaxUploads < 1 ||
		config.RequestTimeout <= 0 || config.UploadTimeout <= 0 {
		return nil, errors.New("edge limits and timeouts must be positive")
	}
	seenTokens := map[string]string{}
	gateway := &Gateway{
		upstreams:      make([]*upstream, 0, len(roles)),
		inflight:       make(chan struct{}, config.MaxInflight),
		uploads:        make(chan struct{}, config.MaxUploads),
		maxUploadBytes: config.MaxUploadBytes,
		requestTimeout: config.RequestTimeout,
		uploadTimeout:  config.UploadTimeout,
		healthInterval: config.HealthInterval,
		healthTimeout:  config.HealthTimeout,
	}
	for _, role := range roles {
		targets, err := validateUpstreamRole(role, seenTokens)
		if err != nil {
			return nil, err
		}
		gateway.upstreams = append(gateway.upstreams, newUpstream(role.role, targets, role.token, config.HealthFailureThreshold, config.HealthRecoveryThreshold))
	}
	gateway.probe = &http.Client{Transport: upstreamTransport(config.HealthTimeout, true)}
	return gateway, nil
}

func validateUpstreamRole(role upstreamRoleConfig, seenTokens map[string]string) ([]*url.URL, error) {
	if len(role.urls) == 0 {
		return nil, fmt.Errorf("no %s upstream URL is configured", role.role)
	}
	if len(role.urls) > maxReplicasPerService {
		return nil, fmt.Errorf("%s supports at most %d upstream replicas", role.role, maxReplicasPerService)
	}
	if len(role.token) < 32 {
		return nil, fmt.Errorf("%s must hold a private credential of at least 32 bytes", role.tokenName)
	}
	if other, duplicate := seenTokens[role.token]; duplicate {
		return nil, fmt.Errorf("%s must differ from %s", role.tokenName, other)
	}
	seenTokens[role.token] = role.tokenName

	targets := make([]*url.URL, 0, len(role.urls))
	for _, raw := range role.urls {
		target, err := baseURL(raw)
		if err != nil {
			// The message never repeats the configured value: a base URL can
			// carry credentials, and a startup error is logged.
			return nil, fmt.Errorf("the %s upstream URL is not an HTTP(S) base URL without credentials, query, or path prefix", role.role)
		}
		targets = append(targets, target)
	}
	return targets, nil
}

func oneURL(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return []string{value}
}

func baseURL(raw string) (*url.URL, error) {
	target, err := url.Parse(raw)
	if err != nil {
		return nil, errors.New("upstream URL is not a plain HTTP(S) base URL")
	}
	if err := validateBaseURLAuthority(target); err != nil {
		return nil, err
	}
	if err := validateBaseURLPath(target); err != nil {
		return nil, err
	}
	return target, nil
}

func validateBaseURLAuthority(target *url.URL) error {
	if target.Host == "" || (target.Scheme != "http" && target.Scheme != "https") ||
		target.User != nil || target.RawQuery != "" || target.Fragment != "" {
		return errors.New("upstream URL is not a plain HTTP(S) base URL")
	}
	return nil
}

func validateBaseURLPath(target *url.URL) error {
	if target.Path != "" && target.Path != "/" {
		return errors.New("upstream URL must not carry a path prefix")
	}
	return nil
}

// Start launches the bounded readiness monitor and waits for its first probe pass.
func (g *Gateway) Start(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	g.lifecycleMu.Lock()
	if g.healthClosed {
		g.lifecycleMu.Unlock()
		return errors.New("gateway is closed")
	}
	if g.healthStarted {
		initial := g.healthInitial
		g.lifecycleMu.Unlock()
		<-initial
		g.lifecycleMu.Lock()
		closed := g.healthClosed
		g.lifecycleMu.Unlock()
		if closed {
			return errors.New("gateway is closed")
		}
		return nil
	}
	healthCtx, cancel := context.WithCancel(ctx)
	initial := make(chan struct{})
	done := make(chan struct{})
	g.healthStarted = true
	g.healthCancel = cancel
	g.healthInitial = initial
	g.healthDone = done
	g.lifecycleMu.Unlock()
	go g.healthLoop(healthCtx, initial, done)
	<-initial
	g.lifecycleMu.Lock()
	closed := g.healthClosed
	g.lifecycleMu.Unlock()
	if closed {
		return errors.New("gateway is closed")
	}
	return nil
}

// Close stops the probe loop and releases idle proxy connections.
func (g *Gateway) Close() {
	g.lifecycleMu.Lock()
	g.healthClosed = true
	cancel := g.healthCancel
	done := g.healthDone
	started := g.healthStarted
	g.lifecycleMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if started && done != nil {
		<-done
	}
	g.transportClose.Do(func() {
		if g.probe != nil {
			g.probe.CloseIdleConnections()
		}
		for _, upstream := range g.upstreams {
			upstream.close()
		}
	})
}

func (g *Gateway) healthLoop(ctx context.Context, initial, done chan struct{}) {
	defer close(done)
	g.probeAll(ctx)
	close(initial)
	ticker := time.NewTicker(g.healthInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			g.probeAll(ctx)
		}
	}
}

func (g *Gateway) probeAll(ctx context.Context) {
	var wait sync.WaitGroup
	for _, service := range g.upstreams {
		for _, backend := range service.replicas {
			wait.Add(1)
			go func(service *upstream, backend *replica) {
				defer wait.Done()
				probeStarted := time.Now()
				probeCtx, cancel := context.WithTimeout(ctx, g.healthTimeout)
				err := probeReady(probeCtx, g.probe, backend.target.String())
				cancel()
				if ctx.Err() == nil {
					service.observeProbe(backend, probeStarted, err == nil)
				}
			}(service, backend)
		}
	}
	wait.Wait()
}

// Ready reads the authoritative replica state maintained by the health loop.
// The same state gates pickHealthy, so readiness cannot claim a replica that
// request routing still treats as unavailable.
func (g *Gateway) Ready(ctx context.Context) error {
	g.lifecycleMu.Lock()
	started := g.healthStarted
	closed := g.healthClosed
	g.lifecycleMu.Unlock()
	if closed {
		return errors.New("gateway is closed")
	}
	if !started {
		return errors.New("gateway health monitor is not started")
	}
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	for _, upstream := range g.upstreams {
		if !upstream.hasHealthyReplica() {
			return fmt.Errorf("the %s service has no ready replica", upstream.role)
		}
	}
	return nil
}

func probeReady(ctx context.Context, client *http.Client, baseURL string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/health/ready", nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
	if response.StatusCode != http.StatusOK {
		return errors.New("replica is not ready")
	}
	return nil
}

func (up *upstream) observeProbe(replica *replica, probeStarted time.Time, healthy bool) {
	up.mu.Lock()
	defer up.mu.Unlock()
	if !probeStarted.After(replica.lastRequestFailure) {
		return
	}
	wasChecked, wasHealthy := replica.checked, replica.healthy
	if healthy {
		up.applySuccessfulProbe(replica)
	} else {
		up.applyFailedProbe(replica, probeStarted)
	}
	replica.checked = true
	if !wasChecked || wasHealthy != replica.healthy {
		up.logProbeTransition(replica, wasChecked, wasHealthy, probeStarted)
	}
}

func (up *upstream) applySuccessfulProbe(replica *replica) {
	replica.failures = 0
	replica.failureSince = time.Time{}
	if !replica.checked || replica.healthy {
		replica.healthy = true
		replica.successes = 0
		return
	}
	replica.successes++
	if replica.successes >= up.recoveryThreshold {
		replica.healthy = true
		replica.successes = 0
	}
}

func (up *upstream) applyFailedProbe(replica *replica, probeStarted time.Time) {
	replica.successes = 0
	if replica.failures == 0 {
		replica.failureSince = probeStarted
	}
	if replica.failures < up.failureThreshold {
		replica.failures++
	}
	if replica.failures >= up.failureThreshold {
		replica.healthy = false
	}
}

func (up *upstream) logProbeTransition(replica *replica, wasChecked, wasHealthy bool, probeStarted time.Time) {
	previous, state := "unknown", "unhealthy"
	if wasChecked {
		previous = "unhealthy"
		if wasHealthy {
			previous = "healthy"
		}
	}
	if replica.healthy {
		state = "healthy"
	}
	transitionMS := int64(0)
	if state == "healthy" && !replica.unhealthySince.IsZero() {
		transitionMS = time.Since(replica.unhealthySince).Milliseconds()
		replica.unhealthySince = time.Time{}
		replica.failureSince = time.Time{}
	} else if state == "unhealthy" {
		if replica.failureSince.IsZero() {
			replica.failureSince = probeStarted
		}
		replica.unhealthySince = replica.failureSince
		transitionMS = time.Since(replica.failureSince).Milliseconds()
	}
	log.Printf("gateway_upstream_health role=%s replica=%s previous=%s state=%s source=probe transition_ms=%d probe_ms=%d", up.role, replica.identity, previous, state, transitionMS, time.Since(probeStarted).Milliseconds())
}

func (up *upstream) observeRequestFailure(replica *replica) {
	up.mu.Lock()
	wasHealthy := replica.healthy
	now := time.Now()
	replica.checked = true
	replica.healthy = false
	replica.failures = up.failureThreshold
	replica.successes = 0
	replica.failureSince = now
	replica.lastRequestFailure = now
	if wasHealthy {
		replica.unhealthySince = now
		log.Printf("gateway_upstream_health role=%s replica=%s previous=healthy state=unhealthy source=request transition_ms=0", up.role, replica.identity)
	}
	up.mu.Unlock()
}
