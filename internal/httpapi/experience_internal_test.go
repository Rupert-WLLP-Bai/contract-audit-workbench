// File metadata (manifest mirror):
// Purpose: Exercises the `httpapi` package behavior through TestExperienceResultEndpointHasIndependentWorkerCredential; these checks pin observable state, error handling, or wire/database compatibility for this module.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-28
// Updated: 2026-11-28
// Revision: r2
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	knowledgeApp "contractaudit/internal/knowledge/app"
)

func TestExperienceResultEndpointHasIndependentWorkerCredential(t *testing.T) {
	gateway := strings.Repeat("g", 40)
	worker := strings.Repeat("w", 40)
	if _, err := ServiceHandler(nil, Options{Durable: true, ExperienceWorkerCredential: gateway}, "core", gateway); err == nil {
		t.Fatal("gateway and worker credentials must be distinct")
	}
	h, err := ServiceHandler(nil, Options{Durable: true, ExperienceWorkerCredential: worker}, "core", gateway)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, method, credential, body string
		status                         int
	}{
		{"missing", http.MethodPost, "", `{}`, http.StatusUnauthorized},
		{"gateway cannot deliver", http.MethodPost, gateway, `{}`, http.StatusUnauthorized},
		{"authenticated invalid payload", http.MethodPost, worker, `[]`, http.StatusUnprocessableEntity},
		{"method rejected", http.MethodGet, worker, "", http.StatusMethodNotAllowed},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest(test.method, "/internal/v1/experience-results", strings.NewReader(test.body))
			if test.credential != "" {
				req.Header.Set("X-Contract-Service-Key", test.credential)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != test.status {
				t.Fatalf("status=%d want=%d body=%s", rec.Code, test.status, rec.Body.String())
			}
		})
	}
}

type experienceResultRecorder struct {
	delivery knowledgeApp.ExperienceResultDelivery
}

func (r *experienceResultRecorder) AcceptExperienceResult(_ context.Context, delivery knowledgeApp.ExperienceResultDelivery) error {
	r.delivery = delivery
	return nil
}

func TestExperienceResultEndpointPassesExactIdentityToAcceptor(t *testing.T) {
	worker := strings.Repeat("w", 40)
	acceptor := &experienceResultRecorder{}
	body := `{"tenant_id":"t-1","job_id":"job-2","generation":3,"input_sha256":"input","result_sha256":"result"}`
	req := httptest.NewRequest(http.MethodPost, "/internal/v1/experience-results", strings.NewReader(body))
	req.Header.Set("X-Contract-Service-Key", worker)
	rec := httptest.NewRecorder()

	experienceResultHandler(acceptor, worker).ServeHTTP(rec, req)

	want := knowledgeApp.ExperienceResultDelivery{
		TenantID: "t-1", JobID: "job-2", Generation: 3, InputSHA256: "input", ResultSHA256: "result",
	}
	if rec.Code != http.StatusNoContent || acceptor.delivery != want {
		t.Fatalf("status=%d delivery=%+v, want status=%d delivery=%+v", rec.Code, acceptor.delivery, http.StatusNoContent, want)
	}
}
