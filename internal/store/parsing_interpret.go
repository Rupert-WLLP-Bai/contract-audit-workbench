// File metadata (manifest mirror):
// Purpose: Parse execution flow: ensuring parsed documents, unpersisted interpretation, and frozen document projection.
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
	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/docir"
	"contractaudit/internal/documentparse"
	"errors"
)

func (s *Store) ensureParsed(ctx context.Context, user accounts.User, doc Document, force bool) (ParsedDocument, error) {
	ctx = commandContext(ctx, user)
	return s.ensureParsedWithModels(ctx, user, doc, force, s.currentModels())
}

func (s *Store) ensureParsedWithModels(ctx context.Context, user accounts.User, doc Document, force bool, models Models) (ParsedDocument, error) {
	ctx = commandContext(ctx, user)
	if DocumentParseKind(doc.Filename, doc.MediaType) == "ocr" && s.localOCR == nil {
		if err := validateReviewModelConfiguration(models); err != nil {
			return ParsedDocument{}, err
		}
	}
	if err := s.acquireParseLock(ctx); err != nil {
		return ParsedDocument{}, err
	}
	parseLocked := true
	defer func() {
		if parseLocked {
			s.releaseParseLock()
		}
	}()
	_, _, configHash := s.parserConfigurationWithModels(doc, models)
	if !force {
		st, err := s.snapshotScoped(ctx, userScope(user))
		if err != nil {
			return ParsedDocument{}, err
		}
		if parsed, ok := st.latestParsed(doc.ID, configHash); ok {
			s.releaseParseLock()
			parseLocked = false
			if err := s.verifyParsedRecordContext(ctx, parsed, doc); err != nil {
				return ParsedDocument{}, err
			}
			return parsed, nil
		}
	}
	selection, err := s.newParseSelection(ctx, doc, models)
	s.releaseParseLock()
	parseLocked = false
	if err != nil {
		return ParsedDocument{}, err
	}

	interpreted := s.interpretUnpersistedWithModels(ctx, doc, models)
	if contextErr := ctx.Err(); contextErr != nil {
		interpreted = Interpreted{Document: doc, ParseError: contextErr.Error(), FromOCR: interpreted.FromOCR}
	}
	parsed, err := makeParsedWithSelection(doc, interpreted, selection)
	if err != nil {
		return ParsedDocument{}, err
	}
	persistCtx, persistCancel := parseFailurePersistenceContext(ctx)
	defer persistCancel()
	err = s.scopedCaseMutation(persistCtx, user, doc.CaseID, func(st *state) error {
		if _, err := s.writableCase(st, user, doc.CaseID, access.Manage); err != nil {
			return err
		}
		if !force {
			if winner, ok := st.latestParsed(doc.ID, configHash); ok && winner.SelectionOrder >= selection.SelectionOrder {
				if winner.SelectionOrder == selection.SelectionOrder && winner.ID != selection.ParsedDocumentID {
					return errors.New("parse selection generation has conflicting artifact identities")
				}
				parsed = winner
				return nil
			}
		}
		st.ParsedDocuments = append(st.ParsedDocuments, parsed)
		return nil
	})
	if err != nil {
		return ParsedDocument{}, err
	}
	if err := s.verifyParsedRecordContext(persistCtx, parsed, doc); err != nil {
		return ParsedDocument{}, err
	}
	return parsed, nil
}

func parsedInterpreted(doc Document, p ParsedDocument) Interpreted {
	return Interpreted{
		Document: doc, Ready: p.Status == "ready", FromOCR: p.FromOCR,
		ParseError: p.ParseError, Text: p.Text, IR: p.IR, ParsedDocument: &p,
	}
}

func (s *Store) interpretUnpersistedWithModels(ctx context.Context, doc Document, models Models) Interpreted {
	if err := ctx.Err(); err != nil {
		return Interpreted{Document: doc, ParseError: err.Error(), FromOCR: fileKind(doc.Filename, doc.MediaType) == kindImage}
	}
	body, err := s.getObject(ctx, doc)
	if err != nil {
		if contextErr := ctx.Err(); contextErr != nil {
			return Interpreted{Document: doc, ParseError: contextErr.Error(), FromOCR: fileKind(doc.Filename, doc.MediaType) == kindImage}
		}
		return Interpreted{Document: doc, ParseError: "原文没有找到，不能展示正文。"}
	}
	switch fileKind(doc.Filename, doc.MediaType) {
	case kindImage:
		interpreted := s.interpretImageWithModels(ctx, doc, body, models)
		if contextErr := ctx.Err(); contextErr != nil {
			return Interpreted{Document: doc, ParseError: contextErr.Error(), FromOCR: true}
		}
		return interpreted
	case kindPDF, kindDOCX:
		var ocr documentparse.OCR
		if callback, ok := ctx.Value(embeddedOCRCallbackKey{}).(documentparse.OCR); ok {
			ocr = callback
		} else if models != nil || s.localOCR != nil {
			ocr = func(ctx context.Context, media string, body []byte) (string, error) {
				return s.transcribe(ctx, models, Document{MediaType: media}, body)
			}
		}
		parse := documentparse.ParsePDF
		if fileKind(doc.Filename, doc.MediaType) == kindDOCX {
			parse = documentparse.ParseDOCX
		}
		result, err := parse(ctx, body, ocr)
		if err != nil {
			return Interpreted{Document: doc, ParseError: err.Error(), FromOCR: result.FromOCR}
		}
		if len(result.IR.Blocks) == 0 {
			return Interpreted{Document: doc, ParseError: "文件里没有可定位的正文。", FromOCR: result.FromOCR}
		}
		return Interpreted{Document: doc, Ready: true, Text: result.IR.NormalizedText, IR: result.IR, FromOCR: result.FromOCR}
	case kindBinary:
		return Interpreted{Document: doc, ParseError: binaryReason(doc.Filename)}
	}
	if !textual(doc.Filename, doc.MediaType, body) {
		return Interpreted{Document: doc, ParseError: binaryReason(doc.Filename)}
	}
	ir := docir.Build(string(body))
	if contextErr := ctx.Err(); contextErr != nil {
		return Interpreted{Document: doc, ParseError: contextErr.Error()}
	}
	if len(ir.Blocks) == 0 {
		return Interpreted{Document: doc, ParseError: "文件里没有可定位的正文。"}
	}
	return Interpreted{Document: doc, Ready: true, Text: ir.NormalizedText, IR: ir}
}

func frozenFromParsed(doc Document, parsed ParsedDocument) FrozenDocument {
	var normalizedHash *string
	if parsed.NormalizedDigest != "" {
		normalizedHash = &parsed.NormalizedDigest
	}
	return FrozenDocument{
		Document: doc, Ready: parsed.Status == "ready", FromOCR: parsed.FromOCR,
		ParseError: parsed.ParseError, Text: parsed.Text, IR: parsed.IR,
		OriginalHash: parsed.OriginalDigest, NormalizedHash: normalizedHash,
		ParserRef: parsed.ParserID + ":" + parsed.ParserVersion, ParsedDocumentID: parsed.ID,
		SelectionOrder: parsed.SelectionOrder, ParsedArtifactDigest: parsed.ArtifactDigest, ConfigHash: parsed.ConfigHash,
		ParserID: parsed.ParserID, ParserVersion: parsed.ParserVersion,
		NormalizationVersion: parsed.NormalizationVersion, IRDigest: parsed.IRDigest,
		ParsedCreatedAt: parsed.CreatedAt, ParsedStatus: parsed.Status,
	}
}

func frozenFromSelection(doc Document, selection AttemptParseSelection) FrozenDocument {
	return FrozenDocument{
		Document: doc, OriginalHash: doc.Digest, ParserRef: selection.ParserID + ":" + selection.ParserVersion,
		ParsedDocumentID: selection.ParsedDocumentID, SelectionOrder: selection.SelectionOrder,
		ParsedArtifactDigest: selection.ArtifactDigest, ConfigHash: selection.ConfigHash,
		ParserID: selection.ParserID, ParserVersion: selection.ParserVersion,
		NormalizationVersion: selection.NormalizationVersion,
	}
}

func parsedSelectionCurrent(st state, docs []FrozenDocument) bool {
	for _, frozen := range docs {
		if frozen.ParsedDocumentID == "" || frozen.SelectionOrder <= 0 {
			return false
		}
		latest, ok := st.latestParsed(frozen.Document.ID, frozen.ConfigHash)
		if ok && (latest.SelectionOrder > frozen.SelectionOrder ||
			(latest.SelectionOrder == frozen.SelectionOrder && latest.ID != frozen.ParsedDocumentID)) {
			return false
		}
	}
	return true
}
