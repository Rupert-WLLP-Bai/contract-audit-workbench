// File metadata (manifest mirror):
// Purpose: Parser configuration derivation and frozen parse-selection reservation for document inspection.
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
	"contractaudit/internal/docir"
	"contractaudit/internal/documentparse"
)

func (s *Store) parserConfiguration(doc Document) (string, string, string) {
	return s.parserConfigurationWithModels(doc, s.currentModels())
}

func (s *Store) parserConfigurationWithModels(doc Document, models Models) (string, string, string) {
	id, version, hash := parserConfigurationFor(doc, models)
	if s.localOCR != nil && DocumentParseKind(doc.Filename, doc.MediaType) == "ocr" {
		profile := s.localOCR.ProfileID()
		if fileKind(doc.Filename, doc.MediaType) == kindImage {
			version = profile
		} else {
			version += "+" + profile
		}
		hash = ocrConfigurationHash(id, version, docir.NormalizationVersion, profile)
	}
	return id, version, hash
}

// DocumentParseKind returns the parser capacity class derived from the
// filename and server-recorded media type used by the parser.
func DocumentParseKind(filename, media string) string {
	switch fileKind(filename, media) {
	case kindImage, kindPDF, kindDOCX:
		return "ocr"
	}
	return "cpu"
}

func parserConfigurationFor(doc Document, models Models) (parserID, parserVersion, configHash string) {
	parserID = "document-inspection"
	parserVersion = docir.ExtractionVersion
	configuration := []string{"parsed-configuration/v1", parserID, parserVersion, docir.NormalizationVersion}
	kind := fileKind(doc.Filename, doc.MediaType)
	if kind == kindImage || kind == kindPDF || kind == kindDOCX {
		parserID, parserVersion = "ocr", "unconfigured"
		modelConfig := "ocr-disabled/v1"
		if models != nil {
			if identity := frozenConfigurationID(models); identity != "" {
				modelConfig = identity
			}
			if named, ok := models.(interface{ OCRName() string }); ok {
				parserVersion = named.OCRName()
			} else {
				parserVersion = models.Name()
			}
		}
		switch kind {
		case kindPDF:
			parserID, parserVersion = "pdf", documentparse.PDFVersion
		case kindDOCX:
			parserID, parserVersion = "docx", documentparse.DOCXVersion
		}
		configHash = ocrConfigurationHash(parserID, parserVersion, docir.NormalizationVersion, modelConfig)
		return parserID, parserVersion, configHash
	} else if kind == kindBinary {
		parserVersion = "document-inspection-v1"
		configuration = []string{"parsed-configuration/v1", parserID, parserVersion, docir.ExtractionVersion, docir.NormalizationVersion}
	}
	hash, _ := canonicalDigest(configuration)
	return parserID, parserVersion, hash
}

func ocrConfigurationHash(parserID, parserVersion, normalizationVersion, modelIdentity string) string {
	hash, _ := canonicalDigest([]string{"parsed-configuration/v1", parserID, parserVersion, docir.ExtractionVersion, normalizationVersion, modelIdentity})
	return hash
}

func (s *Store) reserveSelectionOrder(ctx context.Context) (int64, error) {
	var order int64
	err := s.pool.QueryRow(ctx, `SELECT nextval('parsed_selection_order_seq')`).Scan(&order)
	if err != nil && ctx.Err() != nil {
		return 0, ctx.Err()
	}
	return order, err
}

func (s *Store) newParseSelection(ctx context.Context, doc Document, models Models) (AttemptParseSelection, error) {
	if DocumentParseKind(doc.Filename, doc.MediaType) == "ocr" && s.localOCR == nil {
		if err := validateReviewModelConfiguration(models); err != nil {
			return AttemptParseSelection{}, err
		}
	}
	id, err := newID("parsed_")
	if err != nil {
		return AttemptParseSelection{}, err
	}
	order, err := s.reserveSelectionOrder(ctx)
	if err != nil {
		return AttemptParseSelection{}, err
	}
	parserID, parserVersion, configHash := s.parserConfigurationWithModels(doc, models)
	return AttemptParseSelection{
		DocumentID: doc.ID, OriginalDigest: doc.Digest, ParsedDocumentID: id, SelectionOrder: order,
		ParserID: parserID, ParserVersion: parserVersion, ConfigHash: configHash,
		NormalizationVersion: docir.NormalizationVersion,
	}, nil
}

func (s *Store) reserveParseSelection(ctx context.Context, doc Document, models Models) (AttemptParseSelection, error) {
	if err := s.acquireParseLock(ctx); err != nil {
		return AttemptParseSelection{}, err
	}
	defer s.releaseParseLock()
	return s.newParseSelection(ctx, doc, models)
}
