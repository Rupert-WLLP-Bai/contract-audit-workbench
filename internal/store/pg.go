// File metadata (manifest mirror):
// Purpose: Loads and persists authoritative PostgreSQL state with original transaction fences, delegating Subject-owned rows to their bound adapter.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-30
// Revision: r6
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"contractaudit/internal/accounts"
	"contractaudit/internal/approval"
	"contractaudit/internal/audit"
	"contractaudit/internal/config"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var identRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

// OpenTest opens an isolated schema in the test database.
// A DSN whose database name is the development or production database is refused
// before any connection is made.
func OpenTest(dir, testDSN string) (*Store, error) {
	env := config.Environ{
		AppEnv:          config.ModeTest,
		DevDatabaseURL:  os.Getenv("DEV_DATABASE_URL"),
		TestDatabaseURL: strings.TrimSpace(testDSN),
		ProdDatabaseURL: os.Getenv("PROD_DATABASE_URL"),
	}
	if env.TestDatabaseURL == "" {
		env.TestDatabaseURL = os.Getenv("TEST_DATABASE_URL")
	}
	sel, err := config.Select(env)
	if err != nil {
		return nil, err
	}
	id, err := newID("")
	if err != nil {
		return nil, err
	}
	return openStore(dir, sel, "it_"+id, true)
}

// Reopen loads the same schema into a new store. It does not drop that schema.
func (s *Store) Reopen() (*Store, error) {
	reopened, err := openStore(s.dir, s.sel, s.schema, false)
	if err != nil {
		return nil, err
	}
	reopened.readOnly.Store(s.ReadOnly())
	return reopened, nil
}

func (s *Store) Close() error {
	if s == nil || s.pool == nil {
		return nil
	}
	s.executionMu.Lock()
	s.closing = true
	s.executionMu.Unlock()
	s.executionWG.Wait()
	if closer, ok := s.operationAuthority.(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
	s.claimMu.Lock()
	s.operationContexts = nil
	s.claimMu.Unlock()
	s.closeTelemetry()
	var err error
	if s.dropSchema && s.schema != "" && s.schema != "public" {
		quoted, qerr := quoteIdent(s.schema)
		if qerr != nil {
			err = qerr
		} else if _, derr := s.pool.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+quoted+" CASCADE"); derr != nil {
			err = derr
		}
	}
	s.pool.Close()
	return err
}

// RewriteAudit attempts to change a stored audit row. The database rejects it.
func (s *Store) RewriteAudit(runID, eventID, actor string) error {
	_, err := s.pool.Exec(context.Background(),
		`UPDATE audit_events SET actor = $1 WHERE run_id = $2 AND event_id = $3`,
		actor, runID, eventID)
	if err == nil {
		return errors.New("audit update was accepted")
	}
	if strings.Contains(err.Error(), "append-only") {
		return audit.ErrBrokenChain
	}
	return err
}

func openStore(dir string, sel config.Selection, schema string, drop bool) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "blobs"), 0o700); err != nil {
		return nil, err
	}
	ctx := context.Background()
	if err := ensureDatabase(ctx, sel); err != nil {
		return nil, err
	}
	if err := createSchema(ctx, sel.DSN, schema); err != nil {
		return nil, err
	}
	migrationPool, err := newStorePool(ctx, sel.DSN, schema, false)
	if err != nil {
		return nil, err
	}
	err = migrate(ctx, migrationPool, schema)
	migrationPool.Close()
	if err != nil {
		return nil, err
	}
	pool, err := newPool(ctx, sel.DSN, schema)
	if err != nil {
		return nil, err
	}
	s := &Store{
		dir: dir, sel: sel, schema: schema, dropSchema: drop, pool: pool,
		executionSlots: make(chan struct{}, maxConcurrentReviews), running: make(map[string]func()), claims: make(map[string]JobClaim),
	}
	keyring, err := approval.KeyringFromEnv()
	if err != nil {
		pool.Close()
		return nil, err
	}
	s.approvalKeyring = keyring
	if err := configureSubjectSourceFromEnvironment(s); err != nil {
		pool.Close()
		return nil, err
	}
	if err := s.initializeKnownTenants(ctx, true); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

func ensureDatabase(ctx context.Context, sel config.Selection) error {
	name := sel.Database.Name
	if sel.Mode == config.ModeProduction || name == config.ProdDatabaseName {
		return nil
	}
	if sel.Mode == config.ModeTest && (name == config.DevDatabaseName || name == config.ProdDatabaseName) {
		return config.ErrRefusedDatabase
	}
	if sel.Mode == config.ModeDevelopment && (name == config.TestDatabaseName || name == config.ProdDatabaseName) {
		return config.ErrRefusedDatabase
	}
	quoted, err := quoteIdent(name)
	if err != nil {
		return err
	}
	admin, err := withDatabase(sel.DSN, "postgres")
	if err != nil {
		return err
	}
	conn, err := connectPoolDSN(ctx, admin)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	var exists bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	if _, createErr := conn.Exec(ctx, "CREATE DATABASE "+quoted); createErr != nil {
		if !duplicateDatabase(createErr) {
			return createErr
		}
		// Concurrent package tests can race on pg_database's unique index before
		// PostgreSQL emits duplicate_database. Accept neither code blindly.
		if err := conn.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return createErr
		}
	}
	return nil
}

func createSchema(ctx context.Context, dsn, schema string) error {
	if schema == "public" {
		return nil
	}
	quoted, err := quoteIdent(schema)
	if err != nil {
		return err
	}
	conn, err := connectPoolDSN(ctx, dsn)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	var exists bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_namespace WHERE nspname=$1)`, schema).Scan(&exists); err != nil {
		return fmt.Errorf("inspect database schema: %w", err)
	}
	if exists {
		return nil
	}
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		return fmt.Errorf("create database schema: %w", err)
	}
	return nil
}

const (
	defaultStorePoolMaxConns    int32 = 4
	defaultMigratorPoolMaxConns int32 = 2
)

// parsePoolConfig preserves pgx's explicit pool options while keeping the
// unconfigured maximum independent of the host's CPU count.
func parsePoolConfig(dsn string, defaultMaxConns int32) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	// pgxpool removes pool options from RuntimeParams, so use pgx's parser to
	// distinguish an explicit maximum from its CPU-dependent default. This also
	// handles keyword DSNs, escaping and pgx service-file settings.
	connConfig, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	if _, explicit := connConfig.RuntimeParams["pool_max_conns"]; !explicit {
		// Explicit minimums also express a connection requirement; do not leave
		// them unattainable just because no maximum was supplied.
		cfg.MaxConns = max(cfg.MinConns, cfg.MinIdleConns, defaultMaxConns)
	}
	return cfg, nil
}

// connectPoolDSN removes pgxpool-only settings before opening a direct
// connection for database or schema initialization.
func connectPoolDSN(ctx context.Context, dsn string) (*pgx.Conn, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	return pgx.ConnectConfig(ctx, cfg.ConnConfig)
}

func newPool(ctx context.Context, dsn, schema string) (*pgxpool.Pool, error) {
	return newStorePool(ctx, dsn, schema, true)
}

func newStorePool(ctx context.Context, dsn, schema string, application bool) (*pgxpool.Pool, error) {
	cfg, err := parsePoolConfig(dsn, defaultStorePoolMaxConns)
	if err != nil {
		return nil, err
	}
	if application {
		applyRuntimeTimeoutDefaults(cfg.ConnConfig.RuntimeParams)
	}
	// Application connections start without business authority in every mode.
	// Only the dedicated offline migration connection keeps the frozen legacy
	// bootstrap defaults; token and queue entrypoints install their own scope.
	tenant, org, actor, role := "", "", "", "unscoped"
	if !application {
		tenant, org, actor, role = accounts.LocalDemoTenant, "demo-org", "system", "api"
	}
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, `SELECT
			set_config('search_path', $1, false),
			set_config('app.tenant_id', $2, false),
			set_config('app.org_id', $3, false),
			set_config('app.actor_id', $4, false),
			set_config('app.actor_role', $5, false),
            set_config('app.session_token','',false),set_config('app.worker_id','',false),set_config('app.job_id','',false),set_config('app.job_generation','',false),
            set_config('app.command_digest','',false),set_config('app.command_version','',false)`, schema, tenant, org, actor, role)
		return err
	}
	return pgxpool.NewWithConfig(ctx, cfg)
}

// Defaults go first in PostgreSQL's options parameter so explicit -c/-- options
// win. Direct startup parameters are left alone and receive no competing default.
func applyRuntimeTimeoutDefaults(params map[string]string) {
	var defaults strings.Builder
	for _, setting := range [...]struct{ name, option string }{
		{"statement_timeout", "-c statement_timeout=60s"},
		{"lock_timeout", "-c lock_timeout=10s"},
		{"idle_in_transaction_session_timeout", "-c idle_in_transaction_session_timeout=5min"},
	} {
		explicit := false
		for name := range params {
			if strings.EqualFold(name, setting.name) {
				explicit = true
				break
			}
		}
		if explicit {
			continue
		}
		if defaults.Len() > 0 {
			defaults.WriteByte(' ')
		}
		defaults.WriteString(setting.option)
	}
	if defaults.Len() == 0 {
		return
	}
	if options := params["options"]; options != "" {
		defaults.WriteByte(' ')
		defaults.WriteString(options)
	}
	params["options"] = defaults.String()
}

// Migrate applies the schema using MIGRATOR_DATABASE_URL. The URL must select
// the same database as the APP_ENV-selected application URL.
func Migrate(ctx context.Context) error {
	if ctx == nil {
		return errors.New("migration context is required")
	}
	selection, err := config.FromProcess()
	if err != nil {
		return err
	}
	schema, err := applicationSchema()
	if err != nil {
		return err
	}
	migratorDSN := strings.TrimSpace(os.Getenv("MIGRATOR_DATABASE_URL"))
	if migratorDSN == "" {
		return errors.New("MIGRATOR_DATABASE_URL is required for migrations")
	}
	identity, err := config.ParseDSN(migratorDSN)
	if err != nil || identity != selection.Database {
		return errors.New("MIGRATOR_DATABASE_URL must select the APP_ENV database")
	}
	if err := createSchema(ctx, migratorDSN, schema); err != nil {
		return err
	}
	cfg, err := parsePoolConfig(migratorDSN, defaultMigratorPoolMaxConns)
	if err != nil {
		return err
	}
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, `SELECT set_config('search_path', $1, false)`, schema)
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	return migrate(ctx, pool, schema)
}

func applicationSchema() (string, error) {
	schema := strings.TrimSpace(os.Getenv("DATABASE_SCHEMA"))
	if schema == "" {
		schema = "public"
	}
	if _, err := quoteIdent(schema); err != nil {
		return "", err
	}
	return schema, nil
}

func openApplicationStore(dir string, sel config.Selection, schema string) (*Store, error) {
	if _, err := quoteIdent(schema); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(dir, "blobs"), 0o700); err != nil {
		return nil, err
	}
	ctx := context.Background()
	pool, err := newPool(ctx, sel.DSN, schema)
	if err != nil {
		return nil, err
	}
	if err := rejectPrivilegedApplicationRole(ctx, pool, schema); err != nil {
		pool.Close()
		return nil, err
	}
	if err := checkSchemaCompatibility(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	if err := checkTableIsolationCatalog(ctx, pool, schema); err != nil {
		pool.Close()
		return nil, err
	}
	s := &Store{
		dir: dir, sel: sel, schema: schema, pool: pool,
		executionSlots: make(chan struct{}, maxConcurrentReviews), running: make(map[string]func()), claims: make(map[string]JobClaim),
	}
	keyring, err := approval.KeyringFromEnv()
	if err != nil {
		pool.Close()
		return nil, err
	}
	s.approvalKeyring = keyring
	if err := configureSubjectSourceFromEnvironment(s); err != nil {
		pool.Close()
		return nil, err
	}
	if err := s.initializeKnownTenants(ctx, false); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

func rejectPrivilegedApplicationRole(ctx context.Context, pool *pgxpool.Pool, schema string) error {
	var privileged bool
	err := pool.QueryRow(ctx, `SELECT r.rolsuper OR r.rolbypassrls OR EXISTS (
		SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
		WHERE n.nspname=$1 AND c.relname='cases' AND c.relowner=r.oid
	) FROM pg_roles r WHERE r.rolname=current_user`, schema).Scan(&privileged)
	if err != nil {
		return err
	}
	if privileged {
		return errors.New("application database role must not own tables, be superuser, or bypass row-level security")
	}
	return nil
}

// Startup only inspects tenants present in the trusted directory. Each read and
// legacy restart recovery uses that tenant's own RLS scope.
func (s *Store) initializeKnownTenants(ctx context.Context, recoverAttempts bool) error {
	s.st.normalize()
	seen := make(map[string]struct{})
	for _, user := range accounts.List() {
		if !user.Enabled {
			continue
		}
		if strings.TrimSpace(user.TenantID) == "" {
			return errors.New("trusted directory user has no tenant")
		}
		if _, ok := seen[user.TenantID]; ok {
			continue
		}
		seen[user.TenantID] = struct{}{}
		scope := dbScope{ActorID: "startup", TenantID: user.TenantID, OrgID: user.OrgID, Role: "api"}
		if err := s.load(ctx, scope); err != nil {
			return err
		}
		if err := s.validateLoadedParseHistory(s.st); err != nil {
			return err
		}
		if recoverAttempts {
			if err := s.markUnfinishedInterrupted(s.st); err != nil {
				return err
			}
		}
	}
	return nil
}
