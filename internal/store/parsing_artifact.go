// File metadata (manifest mirror):
// Purpose: Parsed document artifact records, canonical payload codec, digests and record verification.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"contractaudit/internal/docir"
	"contractaudit/internal/docversion"
)

const parsedPayloadVersion = "parsed-document/v1"
const parseFailureCleanupTimeout = 2 * time.Second

func parseFailurePersistenceContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx.Err() == nil {
		return ctx, func() {}
	}
	return context.WithTimeout(context.Background(), parseFailureCleanupTimeout)
}

type ParsedDocument struct {
	ID                   string   `json:"id"`
	SelectionOrder       int64    `json:"selection_order"`
	DocumentID           string   `json:"document_id"`
	OriginalDigest       string   `json:"original_digest"`
	ParserID             string   `json:"parser_id"`
	ParserVersion        string   `json:"parser_version"`
	ConfigHash           string   `json:"config_hash"`
	NormalizationVersion string   `json:"normalization_version"`
	NormalizedDigest     string   `json:"normalized_digest,omitempty"`
	IRDigest             string   `json:"ir_digest,omitempty"`
	ArtifactDigest       string   `json:"artifact_digest"`
	CreatedAt            string   `json:"created_at"`
	Status               string   `json:"status"`
	Text                 string   `json:"text"`
	IR                   docir.IR `json:"ir"`
	ParseError           string   `json:"parse_error"`
	FromOCR              bool     `json:"from_ocr"`
}

type parsedPayload struct {
	Version              string   `json:"version"`
	ID                   string   `json:"id"`
	SelectionOrder       int64    `json:"selection_order"`
	DocumentID           string   `json:"document_id"`
	OriginalDigest       string   `json:"original_digest"`
	ParserID             string   `json:"parser_id"`
	ParserVersion        string   `json:"parser_version"`
	ConfigHash           string   `json:"config_hash"`
	NormalizationVersion string   `json:"normalization_version"`
	NormalizedDigest     *string  `json:"normalized_digest"`
	IRDigest             *string  `json:"ir_digest"`
	CreatedAt            string   `json:"created_at"`
	Status               string   `json:"status"`
	Text                 string   `json:"text"`
	IR                   docir.IR `json:"ir"`
	ParseError           string   `json:"parse_error"`
	FromOCR              bool     `json:"from_ocr"`
}

func makeParsedWithSelection(doc Document, interpreted Interpreted, selection AttemptParseSelection) (ParsedDocument, error) {
	if selection.DocumentID != doc.ID || selection.OriginalDigest != doc.Digest || selection.ParsedDocumentID == "" || selection.SelectionOrder <= 0 {
		return ParsedDocument{}, errors.New("parse selection identity is invalid")
	}
	status := "failed"
	text, ir := "", docir.IR{}
	var normalizedDigest, irDigest *string
	if interpreted.Ready && len(interpreted.IR.Blocks) > 0 {
		status = "ready"
		text, ir = interpreted.Text, interpreted.IR
		nd := ir.NormalizedDigest
		normalizedDigest = &nd
		irHash, err := canonicalDigest(ir)
		if err != nil {
			return ParsedDocument{}, err
		}
		irDigest = &irHash
	}
	parsed := ParsedDocument{
		ID: selection.ParsedDocumentID, SelectionOrder: selection.SelectionOrder, DocumentID: doc.ID, OriginalDigest: doc.Digest,
		ParserID: selection.ParserID, ParserVersion: selection.ParserVersion, ConfigHash: selection.ConfigHash,
		NormalizationVersion: selection.NormalizationVersion, CreatedAt: stamp(), Status: status, Text: text, IR: ir,
		FromOCR: interpreted.FromOCR,
	}
	if normalizedDigest != nil {
		parsed.NormalizedDigest = *normalizedDigest
	}
	if irDigest != nil {
		parsed.IRDigest = *irDigest
	}
	if status == "failed" {
		parsed.ParseError = interpreted.ParseError
		if parsed.ParseError == "" {
			parsed.ParseError = "文件不能解析成可定位正文。"
		}
	}
	payload, err := parsed.canonicalPayload()
	if err != nil {
		return ParsedDocument{}, err
	}
	parsed.ArtifactDigest = digestBytes(payload)
	return parsed, nil
}

func (p ParsedDocument) canonicalPayload() ([]byte, error) {
	var normalized, irDigest *string
	if p.Status == "ready" {
		normalized, irDigest = &p.NormalizedDigest, &p.IRDigest
	}
	return json.Marshal(parsedPayload{
		Version: parsedPayloadVersion, ID: p.ID, SelectionOrder: p.SelectionOrder, DocumentID: p.DocumentID, OriginalDigest: p.OriginalDigest,
		ParserID: p.ParserID, ParserVersion: p.ParserVersion, ConfigHash: p.ConfigHash,
		NormalizationVersion: p.NormalizationVersion, NormalizedDigest: normalized, IRDigest: irDigest,
		CreatedAt: p.CreatedAt, Status: p.Status, Text: p.Text, IR: p.IR,
		ParseError: p.ParseError, FromOCR: p.FromOCR,
	})
}

func (p ParsedDocument) canonicalJSON() (string, error) {
	payload, err := p.canonicalPayload()
	return string(payload), err
}

func verifyParsed(p ParsedDocument, doc Document) error {
	if p.ID == "" || p.DocumentID != doc.ID || p.OriginalDigest != doc.Digest || p.SelectionOrder <= 0 {
		return errors.New("parsed artifact original identity mismatch")
	}
	if _, err := docversion.ParseDigest(p.OriginalDigest); err != nil {
		return errors.New("parsed artifact original digest is invalid")
	}
	if _, err := docversion.ParseDigest(p.ConfigHash); err != nil || p.ParserID == "" || p.ParserVersion == "" || p.CreatedAt == "" {
		return errors.New("parsed artifact parser identity is invalid")
	}
	if p.Status != "ready" && p.Status != "failed" {
		return errors.New("parsed artifact status is invalid")
	}
	if !supportedNormalizationVersion(p.NormalizationVersion) {
		return errors.New("parsed artifact normalization version is unsupported")
	}
	if p.Status == "ready" {
		if p.Text == "" || len(p.IR.Blocks) == 0 || p.IR.NormalizedText != p.Text || p.IR.NormalizedDigest != p.NormalizedDigest || p.NormalizedDigest == "" || p.IRDigest == "" || p.ParseError != "" {
			return errors.New("parsed artifact ready payload is inconsistent")
		}
		if _, err := docversion.ParseDigest(p.NormalizedDigest); err != nil {
			return errors.New("parsed artifact normalized digest is invalid")
		}
		if _, err := docversion.ParseDigest(p.IRDigest); err != nil {
			return errors.New("parsed artifact IR digest is invalid")
		}
		if docversion.Hash([]byte(p.Text)).String() != p.NormalizedDigest {
			return errors.New("parsed artifact normalized digest mismatch")
		}
		nd, err := canonicalDigest(p.IR)
		if err != nil || nd != p.IRDigest {
			return errors.New("parsed artifact IR digest mismatch")
		}
	} else if p.Text != "" || p.NormalizedDigest != "" || p.IRDigest != "" || p.IR.NormalizedText != "" || p.IR.NormalizedDigest != "" || p.IR.CoordinateSpace != "" || p.IR.ExtractionVersion != "" || len(p.IR.Pages) != 0 || len(p.IR.Blocks) != 0 || p.ParseError == "" {
		return errors.New("failed parsed artifact contains fabricated text")
	}
	payload, err := p.canonicalPayload()
	if err != nil {
		return err
	}
	if digestBytes(payload) != p.ArtifactDigest {
		return errors.New("parsed artifact digest mismatch")
	}
	return nil
}

func supportedNormalizationVersion(version string) bool {
	switch version {
	case "text-normalization-v1":
		return true
	default:
		return false
	}
}

func (s *Store) verifyParsedRecordContext(ctx context.Context, p ParsedDocument, doc Document) (result error) {
	if ctx == nil {
		return errors.New("parse verification context is nil")
	}
	defer func() {
		if result != nil && ctx.Err() != nil {
			result = ctx.Err()
		}
	}()
	if err := verifyParsed(p, doc); err != nil {
		return err
	}
	tx, err := s.beginContextTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() {
		rollbackCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = tx.Rollback(rollbackCtx)
	}()
	if err := setLocalScope(ctx, tx, dbScope{ActorID: "document-verifier", Role: "api", TenantID: doc.TenantID, OrgID: doc.OrgID, CaseID: doc.CaseID}); err != nil {
		return err
	}
	var id, documentID, originalDigest, parserID, parserVersion, configHash, normalizationVersion string
	var normalizedDigest, irDigest *string
	var artifactDigest, createdAt, status, payload string
	var selectionOrder int64
	err = tx.QueryRow(ctx, `SELECT id, selection_order, document_id, original_digest, parser_id, parser_version, config_hash, normalization_version, normalized_digest, ir_digest, artifact_digest, created_at, status, payload
		FROM parsed_documents WHERE id=$1 AND document_id=$2 AND tenant_id=$3 AND org_id=$4`, p.ID, doc.ID, doc.TenantID, doc.OrgID).Scan(
		&id, &selectionOrder, &documentID, &originalDigest, &parserID, &parserVersion, &configHash, &normalizationVersion,
		&normalizedDigest, &irDigest, &artifactDigest, &createdAt, &status, &payload,
	)
	if err != nil {
		return fmt.Errorf("parsed artifact record is unavailable: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	stored, err := parsePayload(payload)
	if err != nil {
		return err
	}
	wantNormalized, wantIR := "", ""
	if normalizedDigest != nil {
		wantNormalized = *normalizedDigest
	}
	if irDigest != nil {
		wantIR = *irDigest
	}
	if stored.ID != id || stored.SelectionOrder != selectionOrder || stored.SelectionOrder != p.SelectionOrder || stored.DocumentID != documentID || stored.OriginalDigest != originalDigest ||
		stored.ParserID != parserID || stored.ParserVersion != parserVersion || stored.ConfigHash != configHash ||
		stored.NormalizationVersion != normalizationVersion || stored.NormalizedDigest != wantNormalized ||
		stored.IRDigest != wantIR || stored.ArtifactDigest != artifactDigest || stored.CreatedAt != createdAt || stored.Status != status ||
		stored.ArtifactDigest != p.ArtifactDigest {
		return errors.New("parsed artifact metadata does not match its canonical payload")
	}
	return verifyParsed(stored, doc)
}

func appendOnlyEqual[T any](before, after []T) bool {
	if len(after) < len(before) {
		return false
	}
	for i := range before {
		left, errLeft := json.Marshal(before[i])
		right, errRight := json.Marshal(after[i])
		if errLeft != nil || errRight != nil || string(left) != string(right) {
			return false
		}
	}
	return true
}

func parsePayload(payload string) (ParsedDocument, error) {
	var raw parsedPayload
	if err := json.Unmarshal([]byte(payload), &raw); err != nil {
		return ParsedDocument{}, err
	}
	if raw.Version != parsedPayloadVersion {
		return ParsedDocument{}, fmt.Errorf("unsupported parsed artifact payload version %q", raw.Version)
	}
	p := ParsedDocument{
		ID: raw.ID, SelectionOrder: raw.SelectionOrder, DocumentID: raw.DocumentID, OriginalDigest: raw.OriginalDigest, ParserID: raw.ParserID,
		ParserVersion: raw.ParserVersion, ConfigHash: raw.ConfigHash, NormalizationVersion: raw.NormalizationVersion,
		CreatedAt: raw.CreatedAt, Status: raw.Status, Text: raw.Text, IR: raw.IR, ParseError: raw.ParseError, FromOCR: raw.FromOCR,
	}
	if raw.NormalizedDigest != nil {
		p.NormalizedDigest = *raw.NormalizedDigest
	}
	if raw.IRDigest != nil {
		p.IRDigest = *raw.IRDigest
	}
	p.ArtifactDigest = digestBytes([]byte(payload))
	canonical, err := p.canonicalJSON()
	if err != nil {
		return ParsedDocument{}, err
	}
	if canonical != payload {
		return ParsedDocument{}, errors.New("parsed artifact payload is not canonical")
	}
	return p, nil
}

func canonicalDigest(value any) (string, error) {
	payload, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return digestBytes(payload), nil
}

func digestBytes(payload []byte) string {
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:])
}
