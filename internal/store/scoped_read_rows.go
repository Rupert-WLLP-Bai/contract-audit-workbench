// File metadata (manifest mirror):
// Purpose: Scoped read query adapters: append a fixed parameterized predicate or a timeline filter to canonical decoder SQL.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
)

// scopedReadRows reuses the canonical row decoders with a fixed, parameterized
// predicate. These decoders issue unparameterized SELECTs ending in ORDER BY;
// fail closed if their SQL contract changes.
type scopedReadRows struct {
	tx        pgx.Tx
	predicate string
	args      []any
}

func (q scopedReadRows) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	order := strings.LastIndex(sql, " ORDER BY ")
	if len(args) != 0 || order < 0 || strings.Contains(sql, " UNION ") || strings.Contains(sql[:order], " WHERE ") {
		return nil, errors.New("unsupported scoped read query")
	}
	return q.tx.Query(ctx, sql[:order]+" WHERE "+q.predicate+sql[order:], q.args...)
}

func readRows(tx pgx.Tx, predicate string, args ...any) queryer {
	return scopedReadRows{tx: tx, predicate: predicate, args: args}
}

// unionReadRows filters the already-merged service timelines without changing
// their ordering or excluding either service's historical records.
type unionReadRows struct {
	tx        pgx.Tx
	predicate string
	order     string
	args      []any
}

func (q unionReadRows) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if len(args) != 0 || !strings.Contains(sql, " UNION ALL ") {
		return nil, errors.New("unsupported scoped timeline query")
	}
	return q.tx.Query(ctx, "SELECT * FROM ("+sql+") AS timeline WHERE "+q.predicate+" ORDER BY "+q.order, q.args...)
}
