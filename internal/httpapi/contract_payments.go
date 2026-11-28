// File metadata (manifest mirror):
// Purpose: 注册并处理 `PaymentReceiptSourceCredential`, `registerContractPaymentRoutes`, `listContractPayments`, `checkContractPaymentEligibility` 等 Core HTTP 路由或会话命令，完成请求解析、服务端授权与响应映射。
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

const paymentReceiptPath = "/internal/v1/payment-receipts"

// PaymentReceiptSourceCredential is provisioned from deployment secrets and
// binds one machine key to one source and tenant. It is never accepted in a
// request body and is not the ordinary gateway/service credential.
type PaymentReceiptSourceCredential struct {
	TenantID string `json:"tenant_id"`
	SourceID string `json:"source_id"`
	KeyID    string `json:"key_id"`
	Secret   string `json:"secret"`
}

func registerContractPaymentRoutes(mux *http.ServeMux, h *handler) {
	mountRoutes(mux,
		routeBinding{"GET /api/contracts/{contractID}/payments", h.listContractPayments},
		routeBinding{"POST /api/contracts/{contractID}/payment-eligibility-checks", h.checkContractPaymentEligibility},
	)
}

func (h *handler) listContractPayments(w http.ResponseWriter, r *http.Request) {
	serveClientJSONLookup(h, w, r, func(user accounts.User, req *http.Request) (any, error) {
		return h.store.ListContractPayments(req.Context(), user, req.PathValue("contractID"))
	})
}

func (h *handler) checkContractPaymentEligibility(w http.ResponseWriter, r *http.Request) {
	serveClientIdempotentJSONCommand(h, w, r, http.StatusCreated, func(user accounts.User, req *http.Request, body store.ContractPaymentEligibilityInput, key string) (any, error) {
		body.ContractID = req.PathValue("contractID")
		body.IdempotencyKey = key
		return h.store.CheckContractPaymentEligibility(req.Context(), user, body)
	})
}

func (credential PaymentReceiptSourceCredential) signingKey() sourceSigningKey {
	return sourceSigningKey{tenantID: credential.TenantID, sourceID: credential.SourceID, keyID: credential.KeyID, secret: credential.Secret}
}

func paymentReceiptHandler(st *store.Store, configured []PaymentReceiptSourceCredential) http.Handler {
	protocol := signedSourceProtocol{
		path: paymentReceiptPath, headerPrefix: "X-Payment-Source-",
		unauthenticatedMessage: "payment source authentication required", unauthenticatedCode: "payment_source_unauthenticated",
		invalidPayload: "invalid receipt payload",
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input store.ContractPaymentReceiptInput
		selected, _, ok := readSignedSourceRequest(w, r, protocol, configured, &input)
		if !ok {
			return
		}
		if strings.TrimSpace(input.ContractID) == "" {
			writeSignedSourceBadRequest(w, "contract_id is required")
			return
		}
		result, replayed, err := st.RecordTrustedContractPaymentReceipt(r.Context(), store.TrustedPaymentSource{TenantID: selected.TenantID, SourceID: selected.SourceID, KeyID: selected.KeyID}, input)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeSignedSourceCreated(w, result, replayed)
	})
}
