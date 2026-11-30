// File metadata (manifest mirror):
// Purpose: JevConfig is the gateway's provider identity. APIKey is never returned by a health or status surface and is never forwarded as an audit header. Related `modelgateway` operations include jevConfigFromEnv, configuredJevFeatures, applyJevTimingOverrides, normalizeJev.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-28
// Updated: 2026-11-28
// Revision: r4
// Copyright: See LICENSE
// End file metadata.

package modelgateway

import (
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"contractaudit/internal/advisorycontract"
	"contractaudit/internal/jev"
	"contractaudit/internal/platform/modelbudget"
)

const (
	jevMaxConcurrency  = 4
	jevQueueCapacity   = 16
	maxJevRequestBytes = 64 << 10
)

var pinnedJevModelPattern = regexp.MustCompile(`^jev-[0-9]+\.[0-9]+\.[0-9]+$`)

// JevConfig is the gateway's provider identity. APIKey is never returned by a
// health or status surface and is never forwarded as an audit header.
type JevConfig struct {
	Mode            string
	BaseURL         string
	APIKey          string
	Model           string
	Features        []string
	Egress          string
	Timeout         time.Duration
	MaxOutputTokens int64
	Problem         string
}

func jevConfigFromEnv() JevConfig {
	config := JevConfig{
		Mode:    strings.ToLower(strings.TrimSpace(os.Getenv("TYPESAFE_JEV_MODE"))),
		BaseURL: strings.TrimRight(strings.TrimSpace(os.Getenv("TYPESAFE_JEV_BASE_URL")), "/"),
		APIKey:  strings.TrimSpace(os.Getenv("TYPESAFE_API_KEY")),
		Model:   strings.TrimSpace(os.Getenv("TYPESAFE_JEV_MODEL")),
		Egress:  strings.ToLower(strings.TrimSpace(os.Getenv("TYPESAFE_JEV_EGRESS"))),
		Timeout: advisorycontract.DefaultTimeout, MaxOutputTokens: 2048,
	}
	if config.Mode == "" {
		config.Mode = advisorycontract.ModeOff
	}
	if config.BaseURL == "" {
		config.BaseURL = jev.DefaultBaseURL
	}
	if config.Egress == "" {
		config.Egress = advisorycontract.EgressMinimized
	}
	if config.Egress != advisorycontract.EgressMinimized {
		config.Problem = "unsupported_egress"
	}
	config.Features, config.Problem = configuredJevFeatures(os.Getenv("TYPESAFE_JEV_FEATURES"), config.Problem)
	applyJevTimingOverrides(&config)
	return config
}

func configuredJevFeatures(rawValue, problem string) ([]string, string) {
	rawValue = strings.TrimSpace(rawValue)
	if rawValue == "" {
		return []string{advisorycontract.FeatureKnowledgeRerank}, problem
	}
	seen := map[string]bool{}
	features := make([]string, 0)
	for raw := range strings.SplitSeq(rawValue, ",") {
		feature := strings.ToLower(strings.TrimSpace(raw))
		if feature == "" {
			continue
		}
		if feature != advisorycontract.FeatureKnowledgeRerank {
			problem = "unsupported_feature"
			continue
		}
		if !seen[feature] {
			seen[feature] = true
			features = append(features, feature)
		}
	}
	sort.Strings(features)
	if len(features) == 0 {
		problem = "unsupported_feature"
	}
	return features, problem
}

func applyJevTimingOverrides(config *JevConfig) {
	if raw := strings.TrimSpace(os.Getenv("TYPESAFE_JEV_TIMEOUT")); raw != "" {
		value, err := time.ParseDuration(raw)
		if err != nil || value < advisorycontract.MinTimeout || value > advisorycontract.MaxTimeout {
			config.Problem = "invalid_timeout"
		} else {
			config.Timeout = value
		}
	}
	if raw := strings.TrimSpace(os.Getenv("TYPESAFE_JEV_MAX_OUTPUT_TOKENS")); raw != "" {
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value < 1 || value > 8192 {
			config.Problem = "invalid_max_output_tokens"
		} else {
			config.MaxOutputTokens = value
		}
	}
}

// normalizeJev keeps an advisory misconfiguration local to the Jev route. It
// never blocks chat/OCR readiness and never makes the gateway fail to start.
func normalizeJev(config *JevConfig, budget modelbudget.Limits) (status, reason string, client *jev.Client) {
	if config.Mode == advisorycontract.ModeOff {
		return "off", "disabled", nil
	}
	if config.Problem != "" {
		return "unavailable", config.Problem, nil
	}
	if reason := jevConfigurationProblem(config, budget); reason != "" {
		return "unavailable", reason, nil
	}
	switch config.Mode {
	case advisorycontract.ModeFixture:
		return normalizeFixtureJev(config)
	case advisorycontract.ModeAdvisory:
		return normalizeRemoteJev(config)
	}
	return "unavailable", "invalid_mode", nil
}

func jevConfigurationProblem(config *JevConfig, budget modelbudget.Limits) string {
	if config.Mode != advisorycontract.ModeAdvisory && config.Mode != advisorycontract.ModeFixture {
		return "invalid_mode"
	}
	if config.Egress != advisorycontract.EgressMinimized {
		return "unsupported_egress"
	}
	if !supportsConfiguredFeatures(config.Features) {
		return "unsupported_feature"
	}
	if config.Timeout < advisorycontract.MinTimeout || config.Timeout > advisorycontract.MaxTimeout {
		return "invalid_timeout"
	}
	if config.MaxOutputTokens < 1 || config.MaxOutputTokens > budget.MaxOutputTokenReservation {
		return "invalid_max_output_tokens"
	}
	return ""
}

func supportsConfiguredFeatures(features []string) bool {
	if len(features) == 0 {
		return false
	}
	for _, feature := range features {
		if feature != advisorycontract.FeatureKnowledgeRerank {
			return false
		}
	}
	return true
}

func normalizeFixtureJev(config *JevConfig) (string, string, *jev.Client) {
	if config.Model == "" {
		config.Model = advisorycontract.FixtureModel
	}
	if config.Model != advisorycontract.FixtureModel {
		return "unavailable", "fixture_model_mismatch", nil
	}
	environment := strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	if environment != "development" && environment != "dev" && environment != "test" {
		return "unavailable", "fixture_not_allowed", nil
	}
	return "fixture", "", nil
}

func normalizeRemoteJev(config *JevConfig) (string, string, *jev.Client) {
	if !pinnedJevModelPattern.MatchString(config.Model) {
		if config.Model == "" {
			return "unavailable", "model_required", nil
		}
		return "unavailable", "model_alias_not_allowed", nil
	}
	if config.APIKey == "" {
		return "unconfigured", "api_key_missing", nil
	}
	if len(config.APIKey) < 20 {
		return "unavailable", "api_key_invalid", nil
	}
	client, err := jev.New(jev.Config{BaseURL: config.BaseURL, APIKey: config.APIKey, Model: config.Model, Timeout: config.Timeout})
	if err != nil {
		return "unavailable", "endpoint_or_model_invalid", nil
	}
	return "configured", "", client
}
