// File metadata (manifest mirror):
// Purpose: scopedReadRows reuses the canonical row decoders with a fixed, parameterized predicate. These decoders issue unparameterized SELECTs ending in ORDER BY; fail closed if their SQL… Related `store` operations include Query, readRows, beginCaseRead, loadCaseSummaries.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-31
// Updated: 2026-11-27
// Revision: r4
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// interpretLoaded uses the canonical artifact already checked against its
// stored columns and document by loadParsedDocuments in the same transaction.
func interpretLoaded(st state, docs []Document) []Interpreted {
	out := make([]Interpreted, len(docs))
	for i, doc := range docs {
		parsed, ok := st.latestParsed(doc.ID, "")
		if !ok {
			out[i] = Interpreted{Document: doc, ParsePending: true}
		} else if err := verifyParsed(parsed, doc); err != nil {
			out[i] = Interpreted{Document: doc, ParseError: "已保存解析产物完整性校验失败：" + err.Error()}
		} else {
			out[i] = parsedInterpreted(doc, parsed)
		}
	}
	return out
}

// loadReadinessCaseState retains the newest parse for every parser
// configuration so readiness can distinguish a current artifact from a stale
// one without loading unrelated cases or older versions of the same parser.
func loadReadinessCaseState(ctx context.Context, tx pgx.Tx, item Case) (state, error) {
	st := state{Cases: []Case{item}}
	var err error
	if st.Documents, err = loadDocuments(ctx, readRows(tx, "case_id=$1", item.ID)); err != nil {
		return state{}, err
	}
	if st.Materials, st.MaterialVersions, st.MaterialChains, err = loadMaterialState(ctx, readRows(tx, "case_id=$1", item.ID)); err != nil {
		return state{}, err
	}
	docIDs := make([]string, 0, len(st.Documents))
	for _, doc := range st.Documents {
		docIDs = append(docIDs, doc.ID)
	}
	if len(docIDs) != 0 {
		st.ParsedDocuments, err = loadParsedDocuments(ctx, readRows(tx, `id IN (SELECT DISTINCT ON (document_id,config_hash) id FROM parsed_documents WHERE document_id=ANY($1) ORDER BY document_id,config_hash,selection_order DESC,seq ASC)`, docIDs), st.Documents, false)
		if err != nil {
			return state{}, err
		}
	}
	return st, nil
}
