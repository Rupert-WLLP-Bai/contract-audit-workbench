// File metadata (manifest mirror):
// Purpose: Parses and validates evidence tool arguments: toolArguments against capabilities, identifiers, and duration limits.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package toolgateway

import (
	"contractaudit/internal/toolcontract"
	toolwire "contractaudit/internal/toolcontract/wire"
	"encoding/json"
	"net/http"
	"time"
)

type toolArguments struct {
	caseID     string
	runID      string
	attemptID  string
	capability toolcontract.EvidenceCapability
	deadline   time.Time
}

func parseToolArguments(raw json.RawMessage) (toolArguments, *rpcFailure) {
	fields, failure := decodeToolArgumentFields(raw)
	if failure != nil {
		return toolArguments{}, failure
	}
	args, failure := parseToolSelection(fields)
	if failure != nil {
		return toolArguments{}, failure
	}
	deadline, failure := parseToolDeadline(fields)
	if failure != nil {
		return toolArguments{}, failure
	}
	args.deadline = deadline
	return args, nil
}

func decodeToolArgumentFields(raw json.RawMessage) (map[string]json.RawMessage, *rpcFailure) {
	fields, err := decodeJSONObject(raw)
	if err != nil {
		return nil, invalidParams("arguments must be one JSON object.")
	}
	for key := range fields {
		switch key {
		case "case_id", "run_id", "attempt_id", "capability_id", "deadline":
		default:
			return nil, invalidParams("arguments contain an unsupported field.")
		}
	}
	return fields, nil
}

func parseToolSelection(fields map[string]json.RawMessage) (toolArguments, *rpcFailure) {
	var args toolArguments
	var ok bool
	args.caseID, ok = requiredToolArgument(fields, "case_id")
	if !ok {
		return toolArguments{}, invalidParams("All evidence selection fields are required strings.")
	}
	args.runID, ok = requiredToolArgument(fields, "run_id")
	if !ok {
		return toolArguments{}, invalidParams("All evidence selection fields are required strings.")
	}
	args.attemptID, ok = requiredToolArgument(fields, "attempt_id")
	if !ok {
		return toolArguments{}, invalidParams("All evidence selection fields are required strings.")
	}
	capabilityID, ok := requiredToolArgument(fields, "capability_id")
	if !ok {
		return toolArguments{}, invalidParams("All evidence selection fields are required strings.")
	}
	if !toolwire.ValidEvidenceIdentifier(args.caseID) || !toolwire.ValidEvidenceIdentifier(args.runID) || !toolwire.ValidEvidenceIdentifier(args.attemptID) {
		return toolArguments{}, invalidParams("Case, run, and attempt identities must be bounded identifiers.")
	}
	args.capability, ok = toolcontract.LookupEvidenceCapability(capabilityID)
	if !ok {
		return toolArguments{}, invalidParams("Capability is not supported by this tool version.")
	}
	return args, nil
}

func requiredToolArgument(fields map[string]json.RawMessage, key string) (string, bool) {
	value, err := stringField(fields, key)
	return value, err == nil && value != ""
}

func parseToolDeadline(fields map[string]json.RawMessage) (time.Time, *rpcFailure) {
	deadlineText, err := stringField(fields, "deadline")
	if err != nil || len(deadlineText) > 64 {
		return time.Time{}, invalidParams("A bounded RFC3339 deadline is required.")
	}
	deadline, err := time.Parse(time.RFC3339Nano, deadlineText)
	now := time.Now()
	if err != nil || !deadline.After(now) || deadline.After(now.Add(toolwire.EvidenceMaxDeadline)) {
		return time.Time{}, &rpcFailure{status: http.StatusBadRequest, code: codeInvalidParams, message: "Deadline must be in the future and no more than 60 seconds away.", data: map[string]string{"code": "invalid_deadline"}}
	}
	return deadline, nil
}
