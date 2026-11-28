// File metadata (manifest mirror):
// Purpose: 实现 `ReadJurisdictionOperations`, `JurisdictionOperationsView`, `JurisdictionOperationsSummary`, `TenantOperationsSummary` 等 Store 数据结构与事务操作，按租户和组织范围读写或校验持久状态。
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-02
// Updated: 2026-11-28
// Revision: r2
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
	"contractaudit/internal/platform/administration"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func (s *Store) ReadJurisdictionOperations(ctx context.Context, user accounts.User, fromDate, toDate string) (administration.JurisdictionOperationsView, error) {
	from, err1 := time.Parse("2006-01-02", fromDate)
	to, err2 := time.Parse("2006-01-02", toDate)
	if err1 != nil || err2 != nil || to.Before(from) || to.Sub(from) > 30*24*time.Hour {
		return administration.JurisdictionOperationsView{}, fault.Invalid("统计日期范围必须是最多31天的完整UTC日期")
	}
	current, err := trustedUser(user)
	if err != nil {
		return administration.JurisdictionOperationsView{}, err
	}
	if current.Role != "admin" || current.PrincipalID == "" || current.MembershipID == "" {
		return administration.JurisdictionOperationsView{}, fault.Forbidden("当前身份未获辖区统计授权")
	}
	ctx = commandContext(ctx, current)
	// Rebuilding the replacement projection is part of this request, so this
	// narrowly scoped aggregate read needs a writable transaction.
	tx, err := s.beginContextTx(ctx, pgx.TxOptions{})
	if err != nil {
		return administration.JurisdictionOperationsView{}, err
	}
	defer tx.Rollback(ctx)
	if err := setLocalScope(ctx, tx, userScope(current)); err != nil {
		return administration.JurisdictionOperationsView{}, err
	}
	var raw []byte
	if err := tx.QueryRow(ctx, `SELECT tenant_jurisdiction_operations($1,$2,$3,$4::date,$5::date)`, current.ID, current.PrincipalID, current.MembershipID, fromDate, toDate).Scan(&raw); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "42501" {
			return administration.JurisdictionOperationsView{}, fault.Forbidden("当前身份未获辖区统计授权")
		}
		return administration.JurisdictionOperationsView{}, err
	}
	var out administration.JurisdictionOperationsView
	if err := json.Unmarshal(raw, &out); err != nil || out.SchemaVersion != "jurisdiction-operations/v1" {
		return administration.JurisdictionOperationsView{}, fmt.Errorf("jurisdiction operations response is invalid")
	}
	if err := tx.Commit(ctx); err != nil {
		return administration.JurisdictionOperationsView{}, err
	}
	return out, nil
}
