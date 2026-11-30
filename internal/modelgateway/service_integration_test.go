// File metadata (manifest mirror):
// Purpose: Exercises the `modelgateway` package behavior through TestGatewayWorkerAndDocumentFixtureConsumersSettleUnknownUsage, TestExplicitImageReparseUsesAuthorizedDocumentScopeBeforeReview, TestGatewayRejectsCredentialsModelsAndCrossCaseDocumentScopes, TestGatewayFencesStaleWorkerClaimsAndRejectsCrossCaseClaims, TestGatewayConcurrentQuotaSettlesUnknownUsageAndReleasesReservations; these checks pin observable state, error handling, or wire/database compatibility for this module.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-27
// Revision: r5
// Copyright: See LICENSE
// End file metadata.

package modelgateway

import (
	"context"
	"contractaudit/internal/accounts"
	"contractaudit/internal/model"
	"contractaudit/internal/store"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const gatewayProviderToken = "private-gateway-upstream-token-0123456789"

type gatewayUsageRow struct {
	LeaseID        string
	Caller         string
	Model          string
	Attempt        int
	Status         string
	ErrorCode      string
	UsageSource    pgtype.Text
	InputTokens    pgtype.Int8
	OutputTokens   pgtype.Int8
	TotalTokens    pgtype.Int8
	ReservedInput  pgtype.Int8
	ReservedOutput pgtype.Int8
	ChargedTokens  int64
	BudgetReleased bool
}

func openGatewayTestStore(t *testing.T) (*store.Store, accounts.User) {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required for model gateway PostgreSQL scenarios")
	}
	t.Setenv("APP_ENV", "test")
	st, err := store.OpenTest(t.TempDir(), dsn)
	if err != nil {
		t.Fatalf("open isolated model gateway schema: %v", err)
	}
	t.Setenv("DATABASE_SCHEMA", st.SchemaName())
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("close isolated model gateway schema: %v", err)
		}
	})
	admin, ok := accounts.ByID("demo-admin")
	if !ok {
		t.Fatal("demo admin is unavailable")
	}
	return st, admin
}

func gatewayTestConfig(mode, upstream string) Config {
	return Config{
		Mode: mode, UpstreamBaseURL: upstream, UpstreamAPIKey: gatewayProviderToken,
		ChatModel: "fixture-chat", OCRModel: "fixture-ocr",
		WorkerCredential: tokenFor("worker"), DocumentCredential: tokenFor("document"),
		MaxConcurrency: 4, QueueCapacity: 8, RequestTimeout: 3 * time.Second,
		CircuitFailureThreshold: 10, CircuitCooldown: time.Minute,
		Budget: store.ModelBudgetLimits{
			GlobalMaxInFlight: 8, TenantMaxInFlight: 8,
			GlobalCallsPerMinute: 100, TenantCallsPerMinute: 100,
			GlobalTokensPerMinute: 4_000_000, TenantTokensPerMinute: 4_000_000,
			MaxInputTokenReservation: 1 << 20, MaxOutputTokenReservation: 4096,
			LeaseDuration: time.Minute,
		},
	}
}

func startGatewayServer(t *testing.T, st *store.Store, config Config) (*Service, *httptest.Server) {
	t.Helper()
	service, err := New(st, config)
	if err != nil {
		t.Fatalf("construct model gateway: %v", err)
	}
	server := httptest.NewServer(service.Handler())
	t.Cleanup(server.Close)
	return service, server
}

func createGatewayCase(t *testing.T, st *store.Store, user accounts.User, title string) (string, []string) {
	t.Helper()
	caseID, err := st.CreateCase(user, title, "procurement_ict")
	if err != nil {
		t.Fatalf("create gateway authorization case: %v", err)
	}
	documents := make([]string, 0, 2)
	for _, item := range []struct {
		role string
		text string
	}{
		{role: "procurement", text: "采购文件要求质保36个月。合同总价为100万元。"},
		{role: "draft_contract", text: "拟签合同约定质保24个月。合同总价为120万元。"},
	} {
		documentID, err := st.AddDocument(context.Background(), user, caseID, item.role, item.role+".txt", "text/plain", []byte(item.text))
		if err != nil {
			t.Fatalf("add gateway authorization document: %v", err)
		}
		documents = append(documents, documentID)
	}
	return caseID, documents
}

func documentGatewayScope(user accounts.User, caseID, documentID string) model.DelegatedScope {
	return model.DelegatedScope{
		Kind: "document", TenantID: user.TenantID, OrgID: user.OrgID,
		CaseID: caseID, ActorID: user.ID, DocumentID: documentID,
	}
}

func executionGatewayScope(claim store.JobClaim) model.DelegatedScope {
	return model.DelegatedScope{
		Kind: "execution", TenantID: claim.TenantID, OrgID: claim.OrgID,
		CaseID: claim.CaseID, ActorID: claim.ActorID, JobID: claim.JobID,
		RunID: claim.RunID, AttemptID: claim.AttemptID, WorkerID: claim.WorkerID,
		Generation: claim.Generation,
	}
}

func gatewayChatRequest(ctx context.Context, client *http.Client, endpoint string, serviceKeys []string, rawScope, modelID string, maxTokens int) (*http.Response, []byte, error) {
	payload, err := json.Marshal(map[string]any{
		"model": modelID, "max_tokens": maxTokens,
		"messages": []map[string]string{{"role": "user", "content": "gateway integration request"}},
	})
	if err != nil {
		return nil, nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(payload)))
	if err != nil {
		return nil, nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	for _, key := range serviceKeys {
		request.Header.Add("X-Contract-Service-Key", key)
	}
	if rawScope != "" {
		request.Header.Set("X-Audit-Execution-Scope", rawScope)
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, nil, err
	}
	body, readErr := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	if readErr != nil {
		return response, nil, readErr
	}
	if closeErr != nil {
		return response, nil, closeErr
	}
	return response, body, nil
}

func encodedGatewayScope(t *testing.T, scope model.DelegatedScope) string {
	t.Helper()
	encoded, err := json.Marshal(scope)
	if err != nil {
		t.Fatalf("encode delegated model scope: %v", err)
	}
	return string(encoded)
}

func gatewayErrorCode(t *testing.T, body []byte) string {
	t.Helper()
	var response struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		t.Fatalf("gateway error was not JSON: %v; body=%q", err, body)
	}
	return response.Code
}

func readGatewayAccounting(t *testing.T, caseID string) ([]gatewayUsageRow, int) {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	schema := os.Getenv("DATABASE_SCHEMA")
	if dsn == "" || !strings.HasPrefix(schema, "it_") {
		t.Fatal("gateway accounting requires its fixture's isolated test schema")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect to isolated PostgreSQL test database: %v", err)
	}
	defer pool.Close()
	qualified := pgx.Identifier{schema}.Sanitize()
	query := `SELECT lease_id,caller_identity,model_ref,attempt_number,call_status,error_code,usage_source,
		input_tokens,output_tokens,total_tokens,reserved_input_tokens,reserved_output_tokens,charged_tokens,budget_released
		FROM ` + qualified + `.model_usage WHERE case_id=$1 ORDER BY attempt_number,call_id`
	rows, err := pool.Query(ctx, query, caseID)
	if err != nil {
		t.Fatalf("read settled model calls: %v", err)
	}
	defer rows.Close()
	var result []gatewayUsageRow
	for rows.Next() {
		var row gatewayUsageRow
		if err := rows.Scan(&row.LeaseID, &row.Caller, &row.Model, &row.Attempt, &row.Status, &row.ErrorCode,
			&row.UsageSource, &row.InputTokens, &row.OutputTokens, &row.TotalTokens,
			&row.ReservedInput, &row.ReservedOutput, &row.ChargedTokens, &row.BudgetReleased); err != nil {
			t.Fatalf("scan settled model call: %v", err)
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate settled model calls: %v", err)
	}
	var activeLeases int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM `+qualified+`.model_call_leases WHERE case_id=$1`, caseID).Scan(&activeLeases); err != nil {
		t.Fatalf("count unsettled model reservations: %v", err)
	}
	return result, activeLeases
}

func assertUnknownUsageConservativelyCharged(t *testing.T, row gatewayUsageRow) {
	t.Helper()
	if row.UsageSource.Valid || row.InputTokens.Valid || row.OutputTokens.Valid || row.TotalTokens.Valid {
		t.Fatalf("unknown provider usage was converted into reported usage: %+v", row)
	}
	if !row.ReservedInput.Valid || !row.ReservedOutput.Valid || row.ChargedTokens != row.ReservedInput.Int64+row.ReservedOutput.Int64 {
		t.Fatalf("unknown usage was not charged at the reserved upper bound: %+v", row)
	}
	if row.BudgetReleased {
		t.Fatalf("dispatched model call released its token budget: %+v", row)
	}
}

func assertNoActiveGatewayLeases(t *testing.T, active int) {
	t.Helper()
	if active != 0 {
		t.Fatalf("model reservations remain after request settlement: %d", active)
	}
}

func expireGatewayJobClaim(t *testing.T, claim store.JobClaim) {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	schema := os.Getenv("DATABASE_SCHEMA")
	if dsn == "" || !strings.HasPrefix(schema, "it_") {
		t.Fatal("gateway claim expiry requires its fixture's isolated test schema")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect to isolated PostgreSQL test database: %v", err)
	}
	defer pool.Close()
	// Other packages create and drop it_* schemas in the same database. A catalog
	// scan can observe one of those schemas after it has already been removed.
	qualified := pgx.Identifier{schema}.Sanitize()
	tag, err := pool.Exec(ctx, `UPDATE `+qualified+`.worker_jobs
		SET lease_until=clock_timestamp()-interval '1 second', ready_at=clock_timestamp()-interval '1 second', updated_at=clock_timestamp()::text
		WHERE id=$1 AND tenant_id=$2 AND org_id=$3 AND case_id=$4 AND run_id=$5 AND attempt_id=$6
			AND worker_id=$7 AND generation=$8 AND state='running'`,
		claim.JobID, claim.TenantID, claim.OrgID, claim.CaseID, claim.RunID, claim.AttemptID, claim.WorkerID, claim.Generation)
	if err != nil {
		t.Fatalf("expire isolated worker job %q in schema %s: %v", claim.JobID, schema, err)
	}
	if tag.RowsAffected() != 1 {
		t.Fatalf("expired %d isolated worker jobs for claim %q in schema %s, want one", tag.RowsAffected(), claim.JobID, schema)
	}
}
