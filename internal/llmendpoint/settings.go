// File metadata (manifest mirror):
// Purpose: Defines active endpoint settings and their validation, including selected models, revision and sealed credential state.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-28
// Updated: 2026-11-28
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package llmendpoint

import (
	"slices"
	"strings"
)

// Settings is the single platform-level model endpoint configured
// by the admin surface. The provider credential stays sealed in
// SecretCiphertext and is never part of the HTTP view.
type Settings struct {
	Name             string
	Protocol         string
	BaseURL          string
	Models           []string
	ReviewModel      string
	OCRModel         string
	SecretCiphertext []byte
	Revision         int64
	UpdatedAt        string
	UpdatedBy        string
}

// HasAPIKey reports whether a sealed credential is stored.
func (s Settings) HasAPIKey() bool { return len(s.SecretCiphertext) > 0 }

// Active reports whether this row carries every identity the runtime needs.
func (s Settings) Active() bool {
	return s.Protocol == ProtocolOpenAICompatible && strings.TrimSpace(s.BaseURL) != "" &&
		strings.TrimSpace(s.ReviewModel) != "" && strings.TrimSpace(s.OCRModel) != "" &&
		slices.Contains(s.Models, s.ReviewModel) && slices.Contains(s.Models, s.OCRModel)
}
