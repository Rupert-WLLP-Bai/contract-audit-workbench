// File metadata (manifest mirror):
// Purpose: 注册并处理 `TestContractSourceCredentialsAreActionSpecific`, `TestContractSourceObservationAuthAndBodyStrictness` 等 Core HTTP 路由或会话命令，完成请求解析、服务端授权与响应映射。
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-01
// Updated: 2026-11-01
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"contractaudit/internal/clmsource"
	"contractaudit/internal/store"
)

func signedSourceFixture(preamble, secret, tenantID, sourceID, keyID, stamp string, body []byte) string {
	key := sourceSigningKey{tenantID: tenantID, sourceID: sourceID, keyID: keyID, secret: secret}
	return hex.EncodeToString(key.mac(preamble, stamp, body))
}

func TestSignedSourceWireBytes(t *testing.T) {
	body := []byte("{\n  \"event_id\": \"wire-fixture\"\n}\n")
	for _, tc := range []struct {
		name, preamble, want string
	}{
		{"payment", "", "36ec5f3699257d5b95d47dffb1e2fdd35a21fd7311ae4589f6cb68969a944341"},
		{"asset", assetReceiptPreamble, "8bf360f8268d4d8e0504d4c6b7f8a35c3bfeb784ad4f7bea3eb89f3f5044aaba"},
		{"contract observation", contractSourceObservationPreamble, "71b77827a46a50f025a3d21af43e144f5aaf46af9674f07c153b5fd94917405e"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := signedSourceFixture(tc.preamble, "fixture-signing-key-for-byte-checks", "tenant-a", "source-a", "key-a", "1795836000", body); got != tc.want {
				t.Fatalf("signature=%s, want %s", got, tc.want)
			}
		})
	}
}

func TestContractSourceCredentialsAreActionSpecific(t *testing.T) {
	source := ContractSourceCredential{
		TenantID: "tenant-a", SourceID: "erp-a", KeyID: "source-key-a", Secret: strings.Repeat("s", 32),
		Kind: clmsource.SourceReal, ReadOnly: true, VersionOrdering: clmsource.VersionOpaque,
		AllowedCases: []store.ContractSourceCaseScope{{OrgID: "org-a", CaseID: "case-a"}},
	}
	opt := Options{ContractSourceCredentials: []ContractSourceCredential{source}}
	if err := validateContractSources("core", strings.Repeat("g", 32), &opt); err != nil {
		t.Fatalf("valid source credentials rejected: %v", err)
	}
	opt.PaymentReceiptSources = []PaymentReceiptSourceCredential{{TenantID: "tenant-a", SourceID: "pay-a", KeyID: source.KeyID, Secret: strings.Repeat("p", 32)}}
	if err := validateContractSources("core", strings.Repeat("g", 32), &opt); err == nil {
		t.Fatal("source credential reused another action's key ID")
	}
	opt.PaymentReceiptSources[0].KeyID = "payment-key-a"
	opt.PaymentReceiptSources[0].Secret = source.Secret
	if err := validateContractSources("core", strings.Repeat("g", 32), &opt); err == nil {
		t.Fatal("source secret reused another action's credential")
	}
}

func TestContractSourceObservationAuthAndBodyStrictness(t *testing.T) {
	configured := []ContractSourceCredential{{
		TenantID: "tenant-a", SourceID: "erp-a", KeyID: "source-key-a", Secret: strings.Repeat("s", 32),
		Kind: clmsource.SourceReal, ReadOnly: true, VersionOrdering: clmsource.VersionOpaque,
		AllowedCases: []store.ContractSourceCaseScope{{OrgID: "org-a", CaseID: "case-a"}},
	}}
	handler := contractSourceObservationHandler(nil, configured)
	stamp := strconv.FormatInt(time.Now().UTC().Unix(), 10)
	body := []byte(`{"authenticated":true}`)
	request := func(signature string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, contractSourceObservationPath, strings.NewReader(string(body)))
		req.Header.Set("X-CLM-Source-Key-ID", configured[0].KeyID)
		req.Header.Set("X-CLM-Source-Timestamp", stamp)
		req.Header.Set("X-CLM-Source-Signature", signature)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)
		return recorder
	}
	if got := request(strings.Repeat("0", 64)).Code; got != http.StatusUnauthorized {
		t.Fatalf("invalid HMAC status %d", got)
	}
	valid := signedSourceFixture(contractSourceObservationPreamble, configured[0].Secret, configured[0].TenantID, configured[0].SourceID, configured[0].KeyID, stamp, body)
	if got := request(valid).Code; got != http.StatusBadRequest {
		t.Fatalf("body auth claim should fail strict decoding before store access, got %d", got)
	}
}
