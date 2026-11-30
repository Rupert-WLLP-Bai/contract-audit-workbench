// File metadata (manifest mirror):
// Purpose: 注册并处理 `AssetReceiptSourceCredential`, `registerContractAssetRoutes`, `listContractAssets`, `createContractAssetHandover` 等 Core HTTP 路由或会话命令，完成请求解析、服务端授权与响应映射。
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-01
// Updated: 2026-11-28
// Revision: r2
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"net/http"
	"strings"

	"contractaudit/internal/accounts"
	"contractaudit/internal/store"
)

const (
	assetReceiptPath     = "/internal/v1/asset-receipts"
	assetReceiptPreamble = "asset_receipt\n" + assetReceiptPath + "\n"
)

// AssetReceiptSourceCredential is action-specific and must never be reused as
// a payment-source or ordinary service credential.
type AssetReceiptSourceCredential struct {
	TenantID string `json:"tenant_id"`
	SourceID string `json:"source_id"`
	KeyID    string `json:"key_id"`
	Secret   string `json:"secret"`
}

func registerContractAssetRoutes(mux *http.ServeMux, h *handler) {
	mountRoutes(mux,
		routeBinding{"GET /api/contracts/{contractID}/assets", h.listContractAssets},
		routeBinding{"POST /api/contracts/{contractID}/asset-handovers", h.createContractAssetHandover},
	)
}

func (h *handler) listContractAssets(w http.ResponseWriter, r *http.Request) {
	serveClientJSONLookup(h, w, r, func(user accounts.User, req *http.Request) (any, error) {
		return h.store.ListContractAssets(req.Context(), user, req.PathValue("contractID"))
	})
}

func (h *handler) createContractAssetHandover(w http.ResponseWriter, r *http.Request) {
	serveClientIdempotentJSONCommand(h, w, r, http.StatusCreated, func(user accounts.User, req *http.Request, body store.ContractAssetHandoverInput, key string) (any, error) {
		body.ContractID = req.PathValue("contractID")
		body.IdempotencyKey = key
		return h.store.CreateContractAssetHandover(req.Context(), user, body)
	})
}

func (credential AssetReceiptSourceCredential) signingKey() sourceSigningKey {
	return sourceSigningKey{tenantID: credential.TenantID, sourceID: credential.SourceID, keyID: credential.KeyID, secret: credential.Secret}
}

func assetReceiptHandler(st *store.Store, configured []AssetReceiptSourceCredential) http.Handler {
	protocol := signedSourceProtocol{
		path: assetReceiptPath, headerPrefix: "X-Asset-Source-", preamble: assetReceiptPreamble,
		unauthenticatedMessage: "asset source authentication required", unauthenticatedCode: "asset_source_unauthenticated",
		invalidPayload: "invalid asset receipt payload", requireConfigured: true,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input store.ContractAssetReceiptInput
		selected, _, ok := readSignedSourceRequest(w, r, protocol, configured, &input)
		if !ok {
			return
		}
		if strings.TrimSpace(input.ContractID) == "" || strings.TrimSpace(input.HandoverID) == "" {
			writeSignedSourceBadRequest(w, "contract_id and handover_id are required")
			return
		}
		result, replayed, err := st.RecordTrustedContractAssetReceipt(r.Context(), store.ContractAssetSource{TenantID: selected.TenantID, SourceID: selected.SourceID, KeyID: selected.KeyID}, input)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeSignedSourceCreated(w, result, replayed)
	})
}

func validateAssetReceiptSourceCredentials(configured []AssetReceiptSourceCredential) error {
	keys, secrets, mappings := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, source := range configured {
		if !validSignedSourceID(source.TenantID) || !validSignedSourceID(source.SourceID) || !validSignedSourceID(source.KeyID) || len(source.Secret) < 32 {
			return errInvalidAssetSourceConfiguration
		}
		mapping := source.TenantID + "\x00" + source.SourceID + "\x00" + source.KeyID
		if keys[source.KeyID] || secrets[source.Secret] || mappings[mapping] {
			return errInvalidAssetSourceConfiguration
		}
		keys[source.KeyID], secrets[source.Secret], mappings[mapping] = true, true, true
	}
	return nil
}

var errInvalidAssetSourceConfiguration = &assetSourceConfigError{}

type assetSourceConfigError struct{}

func (*assetSourceConfigError) Error() string {
	return "invalid action-specific asset receipt source configuration"
}
