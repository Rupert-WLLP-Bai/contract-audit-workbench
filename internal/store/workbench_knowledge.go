// File metadata (manifest mirror):
// Purpose: Workbench knowledge family: create an institutional rule version, read latest or explicit version tenant-scoped, query the knowledge family projection, and compute its stable view hash.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-26
// Updated: 2026-11-26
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
	"reflect"
	"strings"

	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"

	"github.com/jackc/pgx/v5"
)

func (s *Store) CreateKnowledge(user accounts.User, input KnowledgeInput) (KnowledgeView, error) {
	if s.ReadOnly() {
		return KnowledgeView{}, fault.New(503, "read_only", "只读模式下不能保存制度")
	}
	current, err := trustedUser(user)
	if err != nil {
		return KnowledgeView{}, err
	}
	if !accounts.CanCreate(current.Role) {
		return KnowledgeView{}, fault.Forbidden("当前角色不能写入知识制度")
	}
	input.ID, input.Title, input.Version = strings.TrimSpace(input.ID), strings.TrimSpace(input.Title), strings.TrimSpace(input.Version)
	if input.ID == "" {
		input.ID, err = newID("knowledge_")
		if err != nil {
			return KnowledgeView{}, err
		}
	}
	if !validResourceID(input.ID) || !validBusinessText(input.Title, 200) || !validResourceID(input.Version) ||
		!validBusinessText(input.Body, 30000) || input.SourceType != "synthetic_policy" && input.SourceType != "reference" {
		return KnowledgeView{}, fault.Invalid("制度标识、标题、版本、来源或正文无效")
	}
	effectiveAt, err := normalizeNullableRFC3339(input.EffectiveAt)
	if err != nil {
		return KnowledgeView{}, fault.Invalid("生效时间必须是RFC3339时间")
	}
	st, err := s.snapshotAs(current)
	if err != nil {
		return KnowledgeView{}, err
	}
	for _, record := range st.Knowledge {
		if record.TenantID != current.TenantID || record.Item.ID != input.ID || record.Item.Version != input.Version {
			continue
		}
		candidate := Knowledge{ID: input.ID, Title: input.Title, Version: input.Version, Body: input.Body,
			SourceType: input.SourceType, EffectiveAt: effectiveAt, CreatedBy: current.ID}
		if sameKnowledgeContent(record.Item, candidate) {
			return knowledgeView(record.TenantID, record.Item), nil
		}
		return KnowledgeView{}, fault.Conflict("同一制度ID和版本已经保存了不同内容")
	}
	id := input.ID
	now := stamp()
	item := Knowledge{ID: id, Title: input.Title, Version: input.Version, Body: input.Body,
		SourceType: input.SourceType, EffectiveAt: effectiveAt, CreatedBy: current.ID, CreatedAt: now}
	record := knowledgeRecord{Item: item, TenantID: current.TenantID, OrgID: current.OrgID}
	var duplicate Knowledge
	if err := s.updateAs(current, func(next *state) error {
		for _, existing := range next.Knowledge {
			if existing.TenantID == current.TenantID && existing.Item.ID == item.ID && existing.Item.Version == item.Version {
				if sameKnowledgeContent(existing.Item, item) {
					duplicate = existing.Item
					return errKnowledgeDuplicate
				}
				return fault.Conflict("同一制度ID和版本已经保存了不同内容")
			}
		}
		next.Knowledge = append(next.Knowledge, record)
		return appendWorkbenchAudit(next, current, nil, "knowledge.created", "保存制度 "+item.Title+" v"+item.Version, now)
	}); err != nil {
		if errors.Is(err, errKnowledgeDuplicate) {
			return knowledgeView(current.TenantID, duplicate), nil
		}
		return KnowledgeView{}, err
	}
	return knowledgeView(current.TenantID, item), nil
}

var errKnowledgeDuplicate = errors.New("identical knowledge version already stored")

// GetKnowledge preserves the legacy endpoint's latest-by-creation-time behavior.
func (s *Store) GetKnowledge(user accounts.User, knowledgeID string) (KnowledgeView, error) {
	current, err := trustedUser(user)
	if err != nil {
		return KnowledgeView{}, err
	}
	knowledgeID = strings.TrimSpace(knowledgeID)
	if knowledgeID == "" {
		return KnowledgeView{}, fault.Invalid("制度编号不能为空")
	}
	items, err := s.knowledgeFamily(current, knowledgeID)
	if err != nil {
		return KnowledgeView{}, err
	}
	var latest *Knowledge
	for i := range items {
		item := &items[i]
		if latest == nil || item.CreatedAt > latest.CreatedAt {
			value := *item
			latest = &value
		}
	}
	if latest == nil {
		return KnowledgeView{}, fault.NotFound("没有找到对应制度")
	}
	return knowledgeView(current.TenantID, *latest), nil
}

// GetKnowledgeVersion resolves a version only within the trusted actor's tenant.
func (s *Store) GetKnowledgeVersion(user accounts.User, knowledgeID, versionID string) (KnowledgeView, error) {
	current, err := trustedUser(user)
	if err != nil {
		return KnowledgeView{}, err
	}
	knowledgeID = strings.TrimSpace(knowledgeID)
	if knowledgeID == "" {
		return KnowledgeView{}, fault.Invalid("制度编号不能为空")
	}
	items, err := s.knowledgeFamily(current, knowledgeID)
	if err != nil {
		return KnowledgeView{}, err
	}
	for _, item := range items {
		view := knowledgeView(current.TenantID, item)
		if view.VersionID == versionID {
			return view, nil
		}
	}
	return KnowledgeView{}, fault.NotFound("没有找到对应制度版本")
}

// knowledgeFamily reads only the requested tenant and knowledge family, while
// preserving the original sequence order used to break equal creation times.
func (s *Store) knowledgeFamily(user accounts.User, knowledgeID string) ([]Knowledge, error) {
	ctx := commandContext(context.Background(), user)
	tx, err := s.beginContextTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := setLocalScope(ctx, tx, userScope(user)); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT id,version,source_type,record_json FROM business_knowledge
		WHERE tenant_id=$1 AND id=$2 ORDER BY seq`, accounts.Tenant(user), knowledgeID)
	if err != nil {
		return nil, err
	}
	var items []Knowledge
	for rows.Next() {
		var id, version, sourceType string
		var raw []byte
		if err := rows.Scan(&id, &version, &sourceType, &raw); err != nil {
			rows.Close()
			return nil, err
		}
		var item Knowledge
		if err := json.Unmarshal(raw, &item); err != nil {
			rows.Close()
			return nil, err
		}
		if item.ID != id || item.Version != version || item.SourceType != sourceType {
			rows.Close()
			return nil, errors.New("stored knowledge identity does not match its row")
		}
		items = append(items, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return items, nil
}

func knowledgeView(tenantID string, item Knowledge) KnowledgeView {
	// A slice of strings always marshals successfully and preserves tuple boundaries.
	encoded, _ := json.Marshal([]string{tenantID, item.ID, item.Version})
	digest := sha256.Sum256(encoded)
	return KnowledgeView{Knowledge: item, VersionID: hex.EncodeToString(digest[:])}
}

func sameKnowledgeContent(left, right Knowledge) bool {
	left.CreatedBy, left.CreatedAt = "", ""
	right.CreatedBy, right.CreatedAt = "", ""
	return reflect.DeepEqual(left, right)
}
