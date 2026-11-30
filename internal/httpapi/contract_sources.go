// File metadata (manifest mirror):
// Purpose: 注册并处理 `ContractSourceCredential`, `registerContractSourceRoutes`, `getContractSourceCapability`, `contractSourceObservationRequest` 等 Core HTTP 路由或会话命令，完成请求解析、服务端授权与响应映射。
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-01
// Updated: 2026-11-28
// Revision: r2
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"contractaudit/internal/accounts"
	"contractaudit/internal/clmsource"
	"contractaudit/internal/fault"
	"contractaudit/internal/store"
)

const (
	contractSourceObservationPath     = "/internal/v1/contract-source-observations"
	contractSourceObservationPreamble = "clm_contract_source_observation/v1\nPOST\n" + contractSourceObservationPath + "\n"
)

// ContractSourceCredential is server-owned source authentication and exact
// case scope. Credentials and scopes are never accepted from an event body.
type ContractSourceCredential struct {
	TenantID        string                          `json:"tenant_id"`
	SourceID        string                          `json:"source_id"`
	KeyID           string                          `json:"key_id"`
	Secret          string                          `json:"secret"`
	Kind            clmsource.SourceKind            `json:"kind"`
	ReadOnly        bool                            `json:"read_only"`
	VersionOrdering clmsource.VersionOrdering       `json:"version_ordering"`
	AllowedCases    []store.ContractSourceCaseScope `json:"allowed_cases"`
}

func registerContractSourceRoutes(mux *http.ServeMux, h *handler) {
	mountRoutes(mux,
		routeBinding{"GET /api/contracts/{contractID}/source-capability", h.getContractSourceCapability},
	)
}

func (h *handler) getContractSourceCapability(w http.ResponseWriter, r *http.Request) {
	serveClientJSONLookup(h, w, r, func(user accounts.User, req *http.Request) (any, error) {
		detail, err := h.store.LoadContractDetail(req.Context(), user, req.PathValue("contractID"))
		if err != nil {
			return nil, err
		}
		if detail.Summary.AuthorityMode != string(clmsource.AuthorityExternal) || detail.SourceID == "" {
			return nil, fault.NotFound("没有找到对应记录")
		}
		result := store.ContractSourceCapability{
			ContractID: detail.Summary.ContractID, SourceID: detail.SourceID,
			SourceKind: "unconfigured", AuthorityMode: string(clmsource.AuthorityExternal),
			ReadOnly: true, CanReadContract: false, VersionOrdering: "unknown",
			ConnectionStatus: "not_probed",
		}
		for _, configured := range h.contractSources {
			if configured.TenantID != accounts.Tenant(user) || configured.SourceID != detail.SourceID {
				continue
			}
			result.SourceKind = string(configured.Kind)
			result.CanReadContract = true
			result.VersionOrdering = string(configured.VersionOrdering)
			break
		}
		return result, nil
	})
}

type contractSourceObservationRequest struct {
	EventID            string             `json:"event_id"`
	ExternalContractID string             `json:"external_contract_id"`
	SourceVersion      string             `json:"source_version"`
	SourceSequence     *uint64            `json:"source_sequence"`
	SourceState        string             `json:"source_state"`
	OccurredAt         time.Time          `json:"occurred_at"`
	CaseOrgID          string             `json:"case_org_id"`
	CaseID             string             `json:"case_id"`
	Snapshot           store.DraftContent `json:"snapshot"`
}

func (credential ContractSourceCredential) signingKey() sourceSigningKey {
	return sourceSigningKey{tenantID: credential.TenantID, sourceID: credential.SourceID, keyID: credential.KeyID, secret: credential.Secret}
}

func contractSourceObservationHandler(st *store.Store, configured []ContractSourceCredential) http.Handler {
	protocol := signedSourceProtocol{
		path: contractSourceObservationPath, headerPrefix: "X-CLM-Source-", preamble: contractSourceObservationPreamble,
		unauthenticatedMessage: "contract source authentication required", unauthenticatedCode: "contract_source_unauthenticated",
		invalidPayload: "invalid contract source payload", forbidQuery: true, requireConfigured: true,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input contractSourceObservationRequest
		selected, body, ok := readSignedSourceRequest(w, r, protocol, configured, &input)
		if !ok {
			return
		}
		if input.SourceSequence != nil && *input.SourceSequence > math.MaxInt64 {
			writeSignedSourceBadRequest(w, "source_sequence is out of range")
			return
		}
		result, err := st.RecordExternalContractObservation(r.Context(), store.ContractSourceAuthority{
			TenantID: selected.TenantID, SourceID: selected.SourceID, KeyID: selected.KeyID,
			Kind: string(selected.Kind), Ordering: selected.VersionOrdering,
			AllowedCases: append([]store.ContractSourceCaseScope(nil), selected.AllowedCases...),
		}, store.ContractSourceObservationInput{
			EventID: input.EventID, ExternalContractID: input.ExternalContractID,
			SourceVersion: input.SourceVersion, SourceSequence: input.SourceSequence,
			SourceState: input.SourceState, OccurredAt: input.OccurredAt,
			CaseOrgID: input.CaseOrgID, CaseID: input.CaseID, Snapshot: input.Snapshot,
			RawBody: body,
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		writeSignedSourceCreated(w, result, result.Replayed)
	})
}

func validateContractSourceCredentials(configured []ContractSourceCredential) error {
	seenKeyID, seenSecret := map[string]bool{}, map[string]bool{}
	type sourceConfig struct {
		kind     clmsource.SourceKind
		ordering clmsource.VersionOrdering
		scopes   string
	}
	bySource := map[string]sourceConfig{}
	for _, source := range configured {
		if !validSignedSourceID(source.TenantID) || !validSignedSourceID(source.SourceID) ||
			!validSignedSourceID(source.KeyID) || len(source.Secret) < 32 || strings.TrimSpace(source.Secret) != source.Secret || !source.ReadOnly ||
			source.VersionOrdering == "" || len(source.AllowedCases) == 0 {
			return errors.New("contract source configuration is invalid")
		}
		authProfile := clmsource.AuthHMACSHA256
		if source.Kind == clmsource.SourceMock {
			authProfile = clmsource.AuthFixture
		}
		if err := (clmsource.Capability{SourceID: source.SourceID, Kind: source.Kind,
			Authority: clmsource.AuthorityExternal, ReadOnly: true, Authentication: authProfile,
			CanReadContract: true, VersionOrdering: source.VersionOrdering}).Validate(); err != nil {
			return errors.New("contract source capability is invalid")
		}
		if seenKeyID[source.KeyID] || seenSecret[source.Secret] {
			return errors.New("contract source credential mapping is ambiguous")
		}
		seenKeyID[source.KeyID], seenSecret[source.Secret] = true, true
		scopes := append([]store.ContractSourceCaseScope(nil), source.AllowedCases...)
		sort.Slice(scopes, func(i, j int) bool {
			if scopes[i].OrgID != scopes[j].OrgID {
				return scopes[i].OrgID < scopes[j].OrgID
			}
			return scopes[i].CaseID < scopes[j].CaseID
		})
		for i, scope := range scopes {
			if !validSignedSourceID(scope.OrgID) || !validSignedSourceID(scope.CaseID) || (i > 0 && scopes[i-1] == scope) {
				return errors.New("contract source case scope is invalid")
			}
		}
		scopeJSON, _ := json.Marshal(scopes)
		mapKey := source.TenantID + "\x00" + source.SourceID
		config := sourceConfig{kind: source.Kind, ordering: source.VersionOrdering, scopes: string(scopeJSON)}
		if prior, ok := bySource[mapKey]; ok && prior != config {
			return errors.New("rotated contract source keys must preserve one source scope and capability")
		}
		bySource[mapKey] = config
	}
	return nil
}
