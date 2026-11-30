// File metadata (manifest mirror):
// Purpose: Defines the Document service preparation and intake contracts, immutable original-file proof, and upload receipt.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-28
// Updated: 2026-11-28
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

// Package documentcontract defines the values exchanged with the Document service.
package documentcontract

import (
	"context"

	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	executionmodel "contractaudit/internal/execution/model"
)

// Document is the immutable original-file snapshot.
type Document struct {
	ID             string `json:"id"`
	TenantID       string `json:"tenant_id"`
	OrgID          string `json:"org_id"`
	CaseID         string `json:"case_id"`
	Role           string `json:"role"`
	Filename       string `json:"filename"`
	MediaType      string `json:"media_type"`
	Digest         string `json:"digest"`
	Size           int64  `json:"size"`
	Origin         string `json:"origin"`
	StorageBackend string `json:"-"`
	CreatedAt      string `json:"created_at"`
}

// OriginalProof returns the immutable original-file facts used by execution.
func (d Document) OriginalProof() executionmodel.OriginalDocumentProof {
	return executionmodel.OriginalDocumentProof{
		ID: d.ID, Digest: d.Digest, TenantID: d.TenantID, OrgID: d.OrgID,
		CaseID: d.CaseID, Role: d.Role, CreatedAt: d.CreatedAt,
	}
}

// FrozenDocument binds a Document original to its pinned parse result.
type FrozenDocument = executionmodel.FrozenDocument[Document]

// PrepareDocumentRequest binds preparation to the exact durable job claim and immutable parse selection.
type PrepareDocumentRequest struct {
	// TenantID and OrgID scope the row-level-security read. Authority must still
	// match the tenant, organization, job, worker, generation and selection.
	TenantID   string                               `json:"tenant_id"`
	OrgID      string                               `json:"org_id"`
	JobID      string                               `json:"job_id"`
	WorkerID   string                               `json:"worker_id"`
	Generation int64                                `json:"generation"`
	RunID      string                               `json:"run_id"`
	AttemptID  string                               `json:"attempt_id"`
	DocumentID string                               `json:"document_id"`
	Selection  executionmodel.AttemptParseSelection `json:"selection"`
}

// DocumentPreparer delegates worker-side parsing to the document owner.
type DocumentPreparer interface {
	PrepareAttemptDocument(context.Context, PrepareDocumentRequest) (FrozenDocument, error)
}

// PrimaryContractUploadRequest is Core's request to add the initial primary contract.
// The embedded adapter uses the local identity and key. The HTTP adapter sends
// the authority ticket and file, and Document resolves the current authority.
type PrimaryContractUploadRequest struct {
	ActorID         string
	TenantID        string
	OrgID           string
	AuthorityTicket string
	User            accounts.User
	Filename        string
	MediaType       string
	Body            []byte
	IdempotencyKey  string
}

// DocumentUploadResult is the receipt for a stored material version.
type DocumentUploadResult struct {
	DocumentID string `json:"id"`
	MaterialID string `json:"material_id"`
	Version    int    `json:"version"`
	Replayed   bool   `json:"replayed"`
}

// CaseIntakeUploader delegates the initial primary-contract upload to Document.
type CaseIntakeUploader interface {
	UploadPrimaryContract(context.Context, string, PrimaryContractUploadRequest) (DocumentUploadResult, error)
}

// DocumentIntakeAuthority is the minimal Core projection Document needs after
// redeeming a short-lived, opaque intake ticket over its authenticated Core
// connection. It is never constructed from request fields.
type DocumentIntakeAuthority struct {
	ActorID      string         `json:"actor_id"`
	TenantID     string         `json:"tenant_id"`
	OrgID        string         `json:"org_id"`
	Role         string         `json:"role"`
	Issuer       string         `json:"issuer,omitempty"`
	Subject      string         `json:"subject,omitempty"`
	PrincipalID  string         `json:"principal_id,omitempty"`
	MembershipID string         `json:"membership_id,omitempty"`
	Grants       []access.Grant `json:"grants"`
	CaseID       string         `json:"case_id"`
	OperationID  string         `json:"operation_id"`
	UploadKey    string         `json:"upload_key"`
	Filename     string         `json:"filename"`
	MediaType    string         `json:"media_type"`
	BodySHA256   string         `json:"body_sha256"`
	Action       string         `json:"action"`
}

// MaterialUploadOptions is the explicit command for adding or replacing one
// material. Empty Intent is normalized to add at the API boundary.
type MaterialUploadOptions struct {
	Intent             string
	MaterialID         string
	ReplacesDocumentID string
	Purpose            string
	IdempotencyKey     string
}

type operationTicketContextKey struct{}

func WithOperationTicket(ctx context.Context, ticket string) context.Context {
	return context.WithValue(ctx, operationTicketContextKey{}, ticket)
}

func OperationTicket(ctx context.Context) string {
	v, _ := ctx.Value(operationTicketContextKey{}).(string)
	return v
}
