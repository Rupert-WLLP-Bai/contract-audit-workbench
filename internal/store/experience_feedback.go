// File metadata (manifest mirror):
// Purpose: Maintains authorized append-only experience feedback and exact frozen citation validation using the shared execution evidence value.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-28
// Updated: 2026-11-27
// Revision: r4
// Copyright: See LICENSE
// End file metadata.

package store

// ExperienceFeedbackSchemaSQL is registered by the migrator after the existing
// review tables and forbid_append_only function. Core owns both new tables;
// registration must also configure their forced RLS and service grants.
const ExperienceFeedbackSchemaSQL = `
CREATE UNIQUE INDEX IF NOT EXISTS experience_run_scope_identity ON review_runs (tenant_id,org_id,case_id,id);
CREATE UNIQUE INDEX IF NOT EXISTS experience_attempt_scope_identity ON review_attempts (tenant_id,org_id,run_id,id);
CREATE UNIQUE INDEX IF NOT EXISTS experience_finding_scope_identity ON findings (tenant_id,org_id,case_id,run_id,attempt_id,id);
CREATE UNIQUE INDEX IF NOT EXISTS experience_decision_scope_identity ON decisions (tenant_id,org_id,case_id,run_id,finding_id,id);
CREATE TABLE IF NOT EXISTS experience_feedback (
    tenant_id text NOT NULL,
    org_id text NOT NULL,
    case_id text NOT NULL,
    feedback_id text NOT NULL,
    run_id text NOT NULL,
    attempt_id text NOT NULL,
    finding_id text NOT NULL,
    decision_id text NOT NULL,
    decision_action text NOT NULL,
    decision_disposition text NOT NULL,
    reason text NOT NULL,
    evidence_refs jsonb NOT NULL,
    applicant_id text NOT NULL,
    idempotency_key text NOT NULL,
    request_sha256 text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (tenant_id,feedback_id),
    UNIQUE (tenant_id,org_id,case_id,feedback_id),
    UNIQUE (tenant_id,applicant_id,idempotency_key),
    FOREIGN KEY (tenant_id,org_id,case_id) REFERENCES cases (tenant_id,org_id,id),
    FOREIGN KEY (tenant_id,org_id,case_id,run_id) REFERENCES review_runs (tenant_id,org_id,case_id,id),
    FOREIGN KEY (tenant_id,org_id,run_id,attempt_id) REFERENCES review_attempts (tenant_id,org_id,run_id,id),
    FOREIGN KEY (tenant_id,org_id,case_id,run_id,attempt_id,finding_id) REFERENCES findings (tenant_id,org_id,case_id,run_id,attempt_id,id),
    FOREIGN KEY (tenant_id,org_id,case_id,run_id,finding_id,decision_id) REFERENCES decisions (tenant_id,org_id,case_id,run_id,finding_id,id)
);
CREATE INDEX IF NOT EXISTS experience_feedback_case ON experience_feedback (tenant_id,org_id,case_id,created_at,feedback_id);
DROP TRIGGER IF EXISTS experience_feedback_append_only ON experience_feedback;
CREATE TRIGGER experience_feedback_append_only BEFORE UPDATE OR DELETE ON experience_feedback FOR EACH ROW EXECUTE FUNCTION forbid_append_only();
CREATE TABLE IF NOT EXISTS experience_candidate_versions (
    tenant_id text NOT NULL,
    org_id text NOT NULL,
    case_id text NOT NULL,
    feedback_id text NOT NULL,
    candidate_id text NOT NULL,
    version_id text NOT NULL,
    base_version_id text,
    content_sha256 text NOT NULL,
    job_id text NOT NULL,
    generation bigint NOT NULL CHECK (generation > 0),
    input_sha256 text NOT NULL,
    result_sha256 text NOT NULL,
    model_ref text NOT NULL,
    template_ref text NOT NULL,
    content_bytes bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (tenant_id,candidate_id,version_id),
    UNIQUE (tenant_id,job_id,generation),
    UNIQUE (tenant_id,candidate_id,version_id,content_sha256),
    FOREIGN KEY (tenant_id,org_id,case_id,feedback_id) REFERENCES experience_feedback (tenant_id,org_id,case_id,feedback_id),
    FOREIGN KEY (tenant_id,candidate_id,base_version_id) REFERENCES experience_candidate_versions (tenant_id,candidate_id,version_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS experience_candidate_first_revision ON experience_candidate_versions (tenant_id,candidate_id) WHERE base_version_id IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS experience_candidate_successor ON experience_candidate_versions (tenant_id,candidate_id,base_version_id) WHERE base_version_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS experience_candidate_source ON experience_candidate_versions (tenant_id,org_id,case_id,feedback_id,created_at);
DROP TRIGGER IF EXISTS experience_candidate_append_only ON experience_candidate_versions;
CREATE TRIGGER experience_candidate_append_only BEFORE UPDATE OR DELETE ON experience_candidate_versions FOR EACH ROW EXECUTE FUNCTION forbid_append_only();
`
