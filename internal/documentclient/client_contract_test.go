// File metadata (manifest mirror):
// Purpose: Exercises the `documentclient` package behavior through TestNewRejectsNonOriginEndpointsCredentialsAndTimeouts, TestNewAcceptsCredentialAtExactMinimumLength, TestNewAcceptsPositiveNanosecondTimeout, TestPrepareAttemptDocumentRejectsUntrustedErrorAndMalformedResponses, TestPrepareAttemptDocumentPropagatesCallerCancellation; these checks pin observable state, error handling, or wire/database compatibility for this module.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-28
// Revision: r2
// Copyright: See LICENSE
// End file metadata.

package documentclient

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"contractaudit/internal/documentcontract"
	executionmodel "contractaudit/internal/execution/model"
)

const documentClientCredential = "document-client-test-private-key-0001"

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func TestNewRejectsNonOriginEndpointsCredentialsAndTimeouts(t *testing.T) {
	for _, test := range []struct {
		name, endpoint, credential string
		timeout                    time.Duration
	}{
		{"missing scheme", "localhost:8080", documentClientCredential, time.Second},
		{"unsupported scheme", "ftp://document.example", documentClientCredential, time.Second},
		{"invalid path escape", "http://document.example/%zz", documentClientCredential, time.Second},
		{"endpoint credentials", "http://user:password@document.example", documentClientCredential, time.Second},
		{"endpoint query", "http://document.example?target=internal", documentClientCredential, time.Second},
		{"endpoint fragment", "http://document.example#prepare", documentClientCredential, time.Second},
		{"short service credential", "http://document.example", "short", time.Second},
		{"zero timeout", "http://document.example", documentClientCredential, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := New(test.endpoint, test.credential, test.timeout); err == nil {
				t.Fatal("invalid document client configuration was accepted")
			}
		})
	}
}

func TestNewAcceptsCredentialAtExactMinimumLength(t *testing.T) {
	client, err := New("http://document.example/base", strings.Repeat("k", 32), time.Second)
	if err != nil {
		t.Fatalf("New rejected a 32-byte credential: %v", err)
	}
	if client.endpoint != "http://document.example/base/internal/v1/prepare" {
		t.Fatalf("endpoint = %q", client.endpoint)
	}
}

func TestNewAcceptsPositiveNanosecondTimeout(t *testing.T) {
	if _, err := New("http://document.example", documentClientCredential, time.Nanosecond); err != nil {
		t.Fatalf("New rejected a positive nanosecond timeout: %v", err)
	}
}

func TestPrepareAttemptDocumentRejectsUntrustedErrorAndMalformedResponses(t *testing.T) {
	for _, test := range []struct {
		name, body string
		status     int
	}{
		{"authorization refusal", `{"error":"database password=secret"}`, http.StatusForbidden},
		{"malformed JSON", `{"ready":`, http.StatusOK},
		{"unknown response field", `{"ready":true,"admin":true}`, http.StatusOK},
		{"trailing response object", `{"ready":true} {}`, http.StatusOK},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			}))
			defer server.Close()
			client, err := New(server.URL, documentClientCredential, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			frozen, err := client.PrepareAttemptDocument(context.Background(), documentcontract.PrepareDocumentRequest{})
			if err == nil || frozen.Ready || frozen.Text != "" {
				t.Fatalf("untrusted response produced a prepared document: ready=%v text=%q err=%v", frozen.Ready, frozen.Text, err)
			}
			if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "database password") {
				t.Fatalf("service response exposed secret material: %v", err)
			}
		})
	}
}

func TestPrepareAttemptDocumentPropagatesCallerCancellation(t *testing.T) {
	entered := make(chan struct{}, 1)
	cancelled := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		entered <- struct{}{}
		select {
		case <-r.Context().Done():
			close(cancelled)
		case <-release:
		}
	}))
	defer server.Close()
	defer close(release)
	client, err := New(server.URL, documentClientCredential, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := client.PrepareAttemptDocument(ctx, documentcontract.PrepareDocumentRequest{})
		done <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		cancel()
		t.Fatal("client request did not reach document service")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled preparation returned %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("client did not stop after caller cancellation")
	}
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("caller cancellation did not cancel the service request")
	}
}

func TestDocumentClientNormalizesEndpointAndReturnsFrozenSuccess(t *testing.T) {
	const credential = documentClientCredential
	const requestJSON = `{"tenant_id":"tenant-a","org_id":"sales","job_id":"job-1","worker_id":"worker-1","generation":2,` +
		`"run_id":"run-1","attempt_id":"attempt-1","document_id":"doc-1","selection":{"attempt_id":"attempt-1",` +
		`"run_id":"run-1","document_id":"doc-1","original_digest":"original","parsed_document_id":"parse-1",` +
		`"selection_order":3,"parser_id":"ocr","parser_version":"v1","config_hash":"config",` +
		`"normalization_version":"normalization-v1","artifact_digest":""}}`
	const responseJSON = `{"template":{"id":"template-1","version":"v1","digest":"template-digest"},` +
		`"document":{"id":"doc-1","tenant_id":"tenant-a","org_id":"sales","case_id":"case-1","role":"draft_contract",` +
		`"filename":"冻结合同.pdf","media_type":"application/pdf","digest":"original","size":120,"origin":"generated",` +
		`"created_at":"2026-11-14T00:00:00Z"},"material":{"material_id":"material-1","role":"draft_contract",` +
		`"purpose":"primary_contract","version":1},"ready":false,"from_ocr":true,"parse_error":"定位失败","text":"",` +
		`"ir":{"CoordinateSpace":"","NormalizedText":"","NormalizedDigest":"","ExtractionVersion":"",` +
		`"Pages":null,"Blocks":null,"Cells":null,"Clauses":null},"original_hash":"original","normalized_hash":null,` +
		`"parser_ref":"ocr:v1","parsed_document_id":"parse-1","selection_order":3,"parsed_artifact_digest":"artifact",` +
		`"config_hash":"config","parser_id":"ocr","parser_version":"v1","normalization_version":"normalization-v1",` +
		`"parsed_created_at":"2026-11-14T01:00:00Z","parsed_status":"failed"}`
	request := documentcontract.PrepareDocumentRequest{
		TenantID: "tenant-a", OrgID: "sales", JobID: "job-1", WorkerID: "worker-1", Generation: 2,
		RunID: "run-1", AttemptID: "attempt-1", DocumentID: "doc-1",
		Selection: executionmodel.AttemptParseSelection{
			AttemptID: "attempt-1", RunID: "run-1", DocumentID: "doc-1", OriginalDigest: "original", ParsedDocumentID: "parse-1",
			SelectionOrder: 3, ParserID: "ocr", ParserVersion: "v1", ConfigHash: "config", NormalizationVersion: "normalization-v1",
		},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/internal/v1/prepare" {
			t.Errorf("request = %s %s, want POST /api/internal/v1/prepare", r.Method, r.URL.Path)
		}
		if r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Accept") != "application/json" ||
			r.Header.Get("X-Contract-Service-Key") != credential {
			t.Errorf("request headers = %#v", r.Header)
		}
		trace := sha256.Sum256([]byte("attempt-1"))
		if r.Header.Get("X-Request-Id") == "" || !strings.HasPrefix(r.Header.Get("Traceparent"), fmt.Sprintf("00-%x-", trace[:16])) {
			t.Errorf("attempt tracing headers missing or mismatched: %#v", r.Header)
		}
		got, err := io.ReadAll(r.Body)
		if err != nil || string(got) != requestJSON {
			t.Errorf("request body = %s, want %s (err=%v)", got, requestJSON, err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, responseJSON)
	}))
	defer server.Close()
	client, err := New(" "+server.URL+"/api/// ", credential, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	frozen, err := client.PrepareAttemptDocument(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	wantProof := executionmodel.OriginalDocumentProof{
		ID: "doc-1", Digest: "original", TenantID: "tenant-a", OrgID: "sales",
		CaseID: "case-1", Role: "draft_contract", CreatedAt: "2026-11-14T00:00:00Z",
	}
	if proof := frozen.Document.OriginalProof(); proof != wantProof {
		t.Fatalf("original proof = %+v, want %+v", proof, wantProof)
	}
	frozen.Document.StorageBackend = "remote"
	got, err := json.Marshal(frozen)
	if err != nil || string(got) != responseJSON {
		t.Fatalf("frozen document JSON = %s, want %s (err=%v)", got, responseJSON, err)
	}
}

func TestPrepareAttemptDocumentRejectsOversizedAndNonSuccessResponses(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"non-success status", http.StatusConflict, `{}`, "HTTP 409"},
		{"oversized body", http.StatusOK, strings.Repeat("x", maxPreparedDocumentBytes+1), "exceeds the size limit"},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			}))
			defer server.Close()
			client, err := New(server.URL, documentClientCredential, 10*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.PrepareAttemptDocument(context.Background(), documentcontract.PrepareDocumentRequest{}); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("PrepareAttemptDocument error = %v, want %q", err, test.want)
			}
		})
	}
}

type repeatedByteReader struct {
	value     byte
	remaining int64
}

func (r *repeatedByteReader) Read(p []byte) (int, error) {
	if r.remaining == 0 {
		return 0, io.EOF
	}
	n := len(p)
	if int64(n) > r.remaining {
		n = int(r.remaining)
	}
	for i := 0; i < n; i++ {
		p[i] = r.value
	}
	r.remaining -= int64(n)
	return n, nil
}

func TestPrepareAttemptDocumentAcceptsResponseAtExactSizeLimit(t *testing.T) {
	prefix := `{"ready":true}`
	padding := int64(maxPreparedDocumentBytes - len(prefix))
	client, err := New("http://document.example", documentClientCredential, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	client.http.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		body := io.NopCloser(io.MultiReader(strings.NewReader(prefix), &repeatedByteReader{value: ' ', remaining: padding}))
		return &http.Response{StatusCode: http.StatusOK, Body: body, Header: make(http.Header)}, nil
	})
	frozen, err := client.PrepareAttemptDocument(context.Background(), documentcontract.PrepareDocumentRequest{})
	if err != nil || !frozen.Ready {
		t.Fatalf("exact-size response: ready=%v err=%v", frozen.Ready, err)
	}
}
