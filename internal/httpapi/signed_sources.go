// File metadata (manifest mirror):
// Purpose: Verifies exact HTTP bodies for independent payment, asset, and contract observation sources, then decodes inputs and writes the common replay receipt.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-28
// Updated: 2026-11-28
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type sourceSigningKey struct {
	tenantID, sourceID, keyID, secret string
}

func (key sourceSigningKey) mac(preamble, stamp string, body []byte) []byte {
	mac := hmac.New(sha256.New, []byte(key.secret))
	_, _ = io.WriteString(mac, preamble+key.tenantID+"\n"+key.sourceID+"\n"+key.keyID+"\n"+stamp+"\n")
	_, _ = mac.Write(body)
	return mac.Sum(nil)
}

type signedSourceCredential interface {
	signingKey() sourceSigningKey
}

type signedSourceProtocol struct {
	path, headerPrefix, preamble string
	unauthenticatedMessage       string
	unauthenticatedCode          string
	invalidPayload               string
	forbidQuery                  bool
	requireConfigured            bool
}

func (protocol signedSourceProtocol) reject(w http.ResponseWriter) {
	writeJSON(w, http.StatusUnauthorized, map[string]string{
		"error": protocol.unauthenticatedMessage, "code": protocol.unauthenticatedCode,
	})
}

// readSignedSourceRequest verifies the exact wire bytes before decoding. It
// returns the original body for sources that also seal it in their domain.
func readSignedSourceRequest[C signedSourceCredential](w http.ResponseWriter, r *http.Request, protocol signedSourceProtocol, sources []C, dst any) (C, []byte, bool) {
	var selected C
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return selected, nil, false
	}
	if r.URL.Path != protocol.path || (protocol.forbidQuery && r.URL.RawQuery != "") {
		http.NotFound(w, r)
		return selected, nil, false
	}
	keyIDs := r.Header.Values(protocol.headerPrefix + "Key-ID")
	stamps := r.Header.Values(protocol.headerPrefix + "Timestamp")
	signatures := r.Header.Values(protocol.headerPrefix + "Signature")
	if (protocol.requireConfigured && len(sources) == 0) || len(keyIDs) != 1 || len(stamps) != 1 || len(signatures) != 1 {
		protocol.reject(w)
		return selected, nil, false
	}
	stamp := stamps[0]
	seconds, err := strconv.ParseInt(stamp, 10, 64)
	now := time.Now().Unix()
	if err != nil || seconds < now-300 || seconds > now+300 {
		protocol.reject(w)
		return selected, nil, false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeSignedSourceBadRequest(w, protocol.invalidPayload)
		return selected, nil, false
	}
	provided, err := hex.DecodeString(signatures[0])
	if err != nil || len(provided) != sha256.Size {
		protocol.reject(w)
		return selected, nil, false
	}
	matched := false
	for _, source := range sources {
		key := source.signingKey()
		if key.keyID == keyIDs[0] && hmac.Equal(key.mac(protocol.preamble, stamp, body), provided) {
			selected, matched = source, true
		}
	}
	if !matched {
		protocol.reject(w)
		return selected, nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if decoder.Decode(dst) != nil || decoder.Decode(new(any)) != io.EOF {
		writeSignedSourceBadRequest(w, protocol.invalidPayload)
		return selected, nil, false
	}
	return selected, body, true
}

func validSignedSourceID(value string) bool {
	if value == "" || len(value) > 200 || strings.TrimSpace(value) != value {
		return false
	}
	for _, r := range value {
		if r < 32 || r == 127 {
			return false
		}
	}
	return true
}

func writeSignedSourceBadRequest(w http.ResponseWriter, message string) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": message, "code": "invalid_request"})
}

func writeSignedSourceCreated(w http.ResponseWriter, body any, replayed bool) {
	if replayed {
		w.Header().Set("Idempotent-Replay", "true")
	}
	writeJSON(w, http.StatusCreated, body)
}
