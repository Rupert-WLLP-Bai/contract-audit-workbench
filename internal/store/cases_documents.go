// File metadata (manifest mirror):
// Purpose: Handles case materials: upload, re-parsing, original document reads, and file-name and media-type sanitization helpers.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"time"

	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/docversion"
	"contractaudit/internal/fault"
	"contractaudit/internal/labels"
	"contractaudit/internal/model"
)

// AddDocument stores an upload and carries the caller deadline through
// object access and initial deterministic parsing.
func (s *Store) AddDocument(ctx context.Context, user accounts.User, caseID, role, filename, media string, body []byte) (string, error) {
	ctx = commandContext(ctx, user)
	result, err := s.UploadMaterial(ctx, user, caseID, role, filename, media, body, MaterialUploadOptions{})
	return result.DocumentID, err
}

func (s *Store) AddDocumentWithOptions(ctx context.Context, user accounts.User, caseID, role, filename, media string, body []byte, options MaterialUploadOptions) (string, error) {
	ctx = commandContext(ctx, user)
	result, err := s.UploadMaterial(ctx, user, caseID, role, filename, media, body, options)
	return result.DocumentID, err
}

func (s *Store) UploadMaterial(ctx context.Context, user accounts.User, caseID, role, filename, media string, body []byte, options MaterialUploadOptions) (DocumentUploadResult, error) {
	ctx = commandContext(ctx, user)
	currentUser, caseItem, err := s.documentWriteCase(ctx, user, caseID, access.Manage)
	if err != nil {
		return DocumentUploadResult{}, err
	}
	if len(body) > 32<<20 {
		return DocumentUploadResult{}, fault.TooLarge("文件超过 32 MiB")
	}
	switch role {
	case "procurement", "award", "draft_contract", "attachment":
	default:
		return DocumentUploadResult{}, fault.Invalid("材料角色不在本版范围内")
	}
	if err := validateMaterialUploadOptions(options); err != nil {
		return DocumentUploadResult{}, fault.Invalid(err.Error())
	}
	purpose, err := resolveMaterialPurpose(role, options.Purpose)
	if err != nil {
		return DocumentUploadResult{}, fault.Invalid(err.Error())
	}
	filename = cleanName(filename)
	media = cleanMedia(media)
	options.IdempotencyKey = strings.TrimSpace(options.IdempotencyKey)
	if len(options.IdempotencyKey) > 200 || strings.ContainsAny(options.IdempotencyKey, "\r\n\x00") {
		return DocumentUploadResult{}, fault.Invalid("Idempotency-Key无效")
	}
	requestHash := uploadRequestHash("upload", currentUser.ID, caseID, role, purpose, filename, media, body, options)
	if options.IdempotencyKey != "" {
		result, found, err := s.readUploadReceipt(ctx, currentUser, caseID, options.IdempotencyKey, requestHash)
		if err != nil {
			return DocumentUploadResult{}, err
		}
		if found {
			return result, nil
		}
	}
	id, err := newID("doc_")
	if err != nil {
		return DocumentUploadResult{}, err
	}
	version, err := docversion.New(id, docversion.Source{Origin: "upload", Filename: filename, MediaType: media}, body)
	if err != nil {
		return DocumentUploadResult{}, err
	}
	digest := version.Digest().String()
	if err := s.putObject(ctx, caseItem.TenantID, caseID, digest, body); err != nil {
		return DocumentUploadResult{}, err
	}
	now := stamp()
	materialNow := time.Now().UTC()
	document := Document{
		ID: id, TenantID: caseItem.TenantID, OrgID: caseItem.OwnerOrgID, CaseID: caseID,
		Role: role, Filename: filename, MediaType: media,
		Digest: digest, Size: version.Size(), Origin: "upload", StorageBackend: s.objectBackend(), CreatedAt: now,
	}
	if ticket := operationTicket(ctx); ticket != "" {
		admitted, resolveErr := s.operationUser(ctx, model.DelegatedScope{Kind: "document", Action: "intake_parse", TenantID: document.TenantID, OrgID: document.OrgID, CaseID: document.CaseID, ActorID: currentUser.ID, DocumentID: document.ID, InputSHA256: document.Digest, OperationTicket: ticket})
		if resolveErr != nil {
			return DocumentUploadResult{}, resolveErr
		}
		currentUser = admitted
		ctx = commandContext(ctx, admitted)
	}
	var initialParse *ParsedDocument
	if DocumentParseKind(filename, media) != "ocr" {
		models := s.currentModels()
		selection, err := s.reserveParseSelection(ctx, document, models)
		if err != nil {
			return DocumentUploadResult{}, err
		}
		parseCtx := ctx
		ticket := operationTicket(ctx)
		action := "intake_parse"
		scope := model.DelegatedScope{Kind: "document", TenantID: document.TenantID, OrgID: document.OrgID, CaseID: document.CaseID, ActorID: currentUser.ID, DocumentID: document.ID, InputSHA256: document.Digest}
		if ticket == "" {
			action = "upload_parse"
			scope.Action = action
			var ticketErr error
			ticket, ticketErr = s.issueOperationTicket(ctx, currentUser, scope)
			if ticketErr != nil {
				return DocumentUploadResult{}, ticketErr
			}
		}
		scope.Action = action
		scope.OperationTicket = ticket
		parseCtx = model.WithDelegatedScope(ctx, modelScope(scope, models))
		interpreted := s.interpretUnpersistedWithModels(parseCtx, document, models)
		if contextErr := ctx.Err(); contextErr != nil {
			interpreted = Interpreted{Document: document, ParseError: contextErr.Error(), FromOCR: interpreted.FromOCR}
		}
		parsed, parseErr := makeParsedWithSelection(document, interpreted, selection)
		if parseErr != nil {
			return DocumentUploadResult{}, parseErr
		}
		initialParse = &parsed
	}
	persistCtx := ctx
	persistCancel := func() {}
	if initialParse != nil && ctx.Err() != nil {
		persistCtx, persistCancel = parseFailurePersistenceContext(ctx)
	}
	defer persistCancel()
	var uploadResult DocumentUploadResult
	err = s.scopedCaseMutation(persistCtx, currentUser, caseID, func(st *state) error {
		currentUser, err = trustedUser(currentUser)
		if err != nil {
			return err
		}
		if !accounts.CanUpload(currentUser.Role) {
			return fault.Forbidden("当前角色不能执行文档操作")
		}
		if _, err := s.writableCase(st, currentUser, caseID, access.Manage); err != nil {
			return err
		}
		if options.IdempotencyKey != "" {
			for _, prior := range st.UploadIdempotency {
				if prior.CaseID == caseID && prior.ActorID == currentUser.ID && prior.Key == options.IdempotencyKey {
					if !bytes.Equal(prior.RequestHash, requestHash[:]) {
						return fault.Conflict("Idempotency-Key已用于不同上传内容")
					}
					for _, priorVersion := range st.MaterialVersions {
						if priorVersion.CaseID == caseID && priorVersion.MaterialID == prior.MaterialID && priorVersion.DocumentID == prior.DocumentID {
							uploadResult = DocumentUploadResult{DocumentID: prior.DocumentID, MaterialID: prior.MaterialID, Version: priorVersion.Version, Replayed: true}
							return nil
						}
					}
					return errors.New("upload idempotency record has no material version")
				}
			}
		}
		intent := options.Intent
		if intent == "" {
			intent = "add"
		}
		var material *MaterialEntity
		if intent == "replace" {
			for i := range st.Materials {
				if st.Materials[i].ID == options.MaterialID {
					material = &st.Materials[i]
					break
				}
			}
			if material == nil {
				return fault.NotFound("没有找到对应材料")
			}
			if material.CurrentDocumentID != options.ReplacesDocumentID {
				return fault.Conflict("材料当前版本已变化，请刷新后重试")
			}
			if material.Role != role || material.Purpose != purpose {
				return fault.Invalid("替换不能改变材料角色或用途")
			}
			if purpose == "primary_contract" {
				if err := validatePrimaryMaterialMutation(st, caseID, intent, material); err != nil {
					return err
				}
			}
		} else {
			if len(st.Materials) >= maxMaterialsPerCase {
				return fault.TooLarge("案件材料数量达到上限")
			}
			if purpose == "primary_contract" {
				if err := validatePrimaryMaterialMutation(st, caseID, intent, nil); err != nil {
					return err
				}
			}
			materialID, err := newID("mat_")
			if err != nil {
				return err
			}
			material = &MaterialEntity{TenantID: caseItem.TenantID, OrgID: caseItem.OwnerOrgID, CaseID: caseID, ID: materialID, Role: role, Purpose: purpose, LegacyStatus: "native", CurrentVersion: 0, CreatedBy: currentUser.ID, CreatedAt: materialNow}
			st.Materials = append(st.Materials, *material)
			material = &st.Materials[len(st.Materials)-1]
		}
		st.Documents = append(st.Documents, document)
		previousDocument := ""
		if intent == "replace" {
			previousDocument = material.CurrentDocumentID
		}
		material.CurrentVersion++
		material.CurrentDocumentID = document.ID
		st.MaterialVersions = append(st.MaterialVersions, MaterialVersion{TenantID: caseItem.TenantID, OrgID: caseItem.OwnerOrgID, CaseID: caseID, MaterialID: material.ID, Version: material.CurrentVersion, DocumentID: document.ID, PreviousDocument: previousDocument, CreatedBy: currentUser.ID, CreatedAt: materialNow})
		if options.IdempotencyKey != "" {
			st.UploadIdempotency = append(st.UploadIdempotency, UploadIdempotencyRecord{TenantID: caseItem.TenantID, OrgID: caseItem.OwnerOrgID, CaseID: caseID, ActorID: currentUser.ID, Key: options.IdempotencyKey, RequestHash: append([]byte(nil), requestHash[:]...), DocumentID: document.ID, MaterialID: material.ID, CreatedAt: materialNow})
		}
		uploadResult = DocumentUploadResult{DocumentID: document.ID, MaterialID: material.ID, Version: material.CurrentVersion}
		var chain *CaseMaterialChain
		for i := range st.MaterialChains {
			if st.MaterialChains[i].TenantID == caseItem.TenantID && st.MaterialChains[i].OrgID == caseItem.OwnerOrgID && st.MaterialChains[i].CaseID == caseID {
				chain = &st.MaterialChains[i]
				break
			}
		}
		if chain == nil {
			status := "confirmed"
			st.MaterialChains = append(st.MaterialChains, CaseMaterialChain{TenantID: caseItem.TenantID, OrgID: caseItem.OwnerOrgID, CaseID: caseID, LegacySelectionStatus: status, SelectionVersion: 1, CreatedAt: materialNow, UpdatedAt: materialNow})
			chain = &st.MaterialChains[len(st.MaterialChains)-1]
		}
		if intent == "replace" {
			filtered := chain.SelectedDocumentIDs[:0]
			for _, selectedID := range chain.SelectedDocumentIDs {
				if selectedID != previousDocument {
					filtered = append(filtered, selectedID)
				}
			}
			chain.SelectedDocumentIDs = filtered
		}
		chain.SelectedDocumentIDs = append(chain.SelectedDocumentIDs, document.ID)
		chain.SelectionVersion++
		chain.UpdatedAt = materialNow
		if purpose == "primary_contract" {
			chain.PrimaryMaterialID = &material.ID
			if material.LegacySelected {
				chain.LegacySelectionStatus = "confirmed"
				material.LegacyStatus = "confirmed"
			} else if chain.LegacySelectionStatus == "not_applicable" {
				chain.LegacySelectionStatus = "confirmed"
			}
		}
		if initialParse != nil {
			st.ParsedDocuments = append(st.ParsedDocuments, *initialParse)
		}
		// Case.UpdatedAt is derived on read by applyReadProjections; writing the
		// core case row from the document service would be a cross-owner write.
		act, err := newID("act_")
		if err != nil {
			return err
		}
		st.Activity = append(st.Activity, Activity{
			ID: act, CaseID: caseID, At: now,
			Summary: "登记了" + labels.Role(role) + " " + filename,
		})
		return nil
	})
	if err != nil && options.IdempotencyKey != "" && strings.HasPrefix(options.IdempotencyKey, "intake-upload-") {
		// A different session may have committed the exact Document fact after
		// our first receipt read but before this case lock. Recheck only this
		// intake key, under the same current authorization and content hash.
		if replay, found, replayErr := s.readUploadReceipt(ctx, currentUser, caseID, options.IdempotencyKey, requestHash); replayErr == nil && found {
			return replay, nil
		}
	}
	return uploadResult, err
}

// Reparse appends a new parse selection and makes cancellation visible
// to the actual parser while retaining failed parser output as history.
func (s *Store) Reparse(ctx context.Context, user accounts.User, caseID, docID string) error {
	ctx = commandContext(ctx, user)
	currentUser, _, err := s.documentWriteCase(ctx, user, caseID, access.Manage)
	if err != nil {
		return err
	}
	st, err := s.snapshotScoped(ctx, userScope(currentUser))
	if err != nil {
		return err
	}
	if _, err := s.writableCase(&st, currentUser, caseID, access.Manage); err != nil {
		return err
	}
	for _, doc := range st.documents(caseID) {
		if doc.ID != docID {
			continue
		}
		scope := model.DelegatedScope{Kind: "document", Action: "reparse", TenantID: doc.TenantID, OrgID: doc.OrgID, CaseID: doc.CaseID, ActorID: currentUser.ID, DocumentID: doc.ID, InputSHA256: doc.Digest}
		ticket, err := s.issueOperationTicket(ctx, currentUser, scope)
		if err != nil {
			return err
		}
		scope.OperationTicket = ticket
		parseCtx := model.WithDelegatedScope(ctx, modelScope(scope, s.currentModels()))
		parsed, err := s.ensureParsed(parseCtx, currentUser, doc, true)
		if err != nil {
			return err
		}
		if contextErr := ctx.Err(); contextErr != nil && parsed.Status == "failed" {
			if errors.Is(contextErr, context.DeadlineExceeded) {
				return fault.New(504, "document_timeout", "材料解析超时；失败状态已保存")
			}
			return contextErr
		}
		return nil
	}
	return fault.NotFound("没有找到对应记录")
}

func (s *Store) Original(user accounts.User, caseID, docID string) (Document, []byte, error) {
	return s.OriginalContext(context.Background(), user, caseID, docID)
}

// OriginalContext preserves current case authorization while allowing a
// disconnected export to cancel an in-flight object read.
func (s *Store) OriginalContext(ctx context.Context, user accounts.User, caseID, docID string) (Document, []byte, error) {
	ctx = commandContext(ctx, user)
	st, err := s.snapshotCaseOriginal(ctx, user, caseID, docID)
	if err != nil {
		return Document{}, nil, err
	}
	if _, err := s.visibleCase(&st, user, caseID); err != nil {
		return Document{}, nil, err
	}
	for _, doc := range st.documents(caseID) {
		if doc.ID != docID {
			continue
		}
		body, err := s.getObject(ctx, doc)
		if err != nil {
			if ctx.Err() != nil {
				return Document{}, nil, ctx.Err()
			}
			if err == errObjectIntegrity {
				return Document{}, nil, fault.New(409, "digest_mismatch", "原件摘要与保存的字节不一致")
			}
			if doc.StorageBackend == "remote" {
				return Document{}, nil, fault.New(503, "object_store_unavailable", "原件存储暂不可用")
			}
			return Document{}, nil, fault.NotFound("原文没有找到")
		}
		return doc, body, nil
	}
	return Document{}, nil, fault.NotFound("没有找到对应记录")
}

func cleanName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = strings.TrimSpace(filepathBase(name))
	if name == "" || name == "." || name == ".." {
		return "upload.txt"
	}
	return name
}

func filepathBase(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 {
		return name[i+1:]
	}
	return name
}

func cleanMedia(media string) string {
	media = strings.TrimSpace(media)
	if i := strings.Index(media, ";"); i >= 0 {
		media = strings.TrimSpace(media[:i])
	}
	if media == "" {
		return "application/octet-stream"
	}
	return media
}
