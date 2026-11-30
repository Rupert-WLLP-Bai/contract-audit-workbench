// File metadata (manifest mirror):
// Purpose: Workbench snapshot projection: dashboard counts, period boundaries, per-case severity and task progress, documents, runs, audit events and the persistent tool-call ledger for the workbench view.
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
	"math"
	"sort"
	"strings"
	"time"

	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"

	"github.com/jackc/pgx/v5"
)

func (s *Store) WorkbenchSnapshot(ctx context.Context, user accounts.User, period string, model WorkbenchModel, taskCapabilities ...bool) (WorkbenchSnapshot, error) {
	ctx = commandContext(ctx, user)
	if period != "day" && period != "week" && period != "month" {
		return WorkbenchSnapshot{}, fault.Invalid("工作台周期只能是day、week或month")
	}
	current, err := trustedUser(user)
	if err != nil {
		return WorkbenchSnapshot{}, err
	}
	st, err := s.snapshotWorkbench(ctx, current)
	if err != nil {
		return WorkbenchSnapshot{}, err
	}
	now := time.Now().UTC()
	start := workbenchPeriodStart(now, period)
	visible := make(map[string]Case)
	orderedCases := make([]Case, 0, len(st.Cases))
	for i := len(st.Cases) - 1; i >= 0; i-- {
		item := st.Cases[i]
		if !caseReadAllowed(item, current) {
			continue
		}
		visible[item.ID] = item
		orderedCases = append(orderedCases, item)
	}
	out := WorkbenchSnapshot{
		SchemaVersion: "workbench/v1", GeneratedAt: now.Format(time.RFC3339Nano), Period: period,
		Cases: []WorkbenchCase{}, Profiles: []CaseProfile{}, Tasks: []WorkbenchSnapshotTask{}, Relations: []CaseRelation{},
		Knowledge: []KnowledgeView{}, Members: []Actor{}, Remediations: []WorkbenchRemediation{}, Reports: []WorkbenchReport{},
		Documents: []WorkbenchDocument{}, Runs: []WorkbenchRun{}, Audit: []WorkbenchAudit{}, Templates: s.Templates(),
		Model: model, Tools: []WorkbenchTool{},
	}
	out.Dashboard = buildWorkbenchDashboard(st, orderedCases, current.ID, now, start, period)
	profilesByCase := make(map[string]CaseProfile)
	for _, record := range st.Profiles {
		caseItem, ok := visible[record.Profile.CaseID]
		if !ok || record.TenantID != current.TenantID || record.OrgID != caseItem.OwnerOrgID {
			continue
		}
		out.Profiles = append(out.Profiles, record.Profile)
		profilesByCase[record.Profile.CaseID] = record.Profile
	}
	for _, task := range st.Tasks {
		if item, ok := visible[task.Task.CaseID]; ok && task.TenantID == current.TenantID && task.OrgID == item.OwnerOrgID {
			projected := WorkbenchSnapshotTask{WorkbenchTask: task.Task}
			if len(taskCapabilities) > 0 && taskCapabilities[0] {
				canComplete := task.Task.Status != "completed" && !s.ReadOnly() && businessWritable(item) == nil && authorizeCase(item, current, access.Manage) && validateTaskReferences(st, item, task.Task, current) == nil
				projected.CanComplete = &canComplete
			}
			out.Tasks = append(out.Tasks, projected)
		}
	}
	for _, relation := range st.Relations {
		if item, ok := visible[relation.Relation.CaseID]; ok && relation.TenantID == current.TenantID && relation.OrgID == item.OwnerOrgID {
			if _, relatedVisible := visible[relation.Relation.RelatedCaseID]; relatedVisible {
				out.Relations = append(out.Relations, relation.Relation)
			}
		}
	}
	for _, record := range st.Knowledge {
		if record.TenantID == current.TenantID {
			out.Knowledge = append(out.Knowledge, knowledgeView(record.TenantID, record.Item))
		}
	}
	for _, candidate := range accounts.List() {
		if candidate.Enabled && accounts.Tenant(candidate) == current.TenantID {
			out.Members = append(out.Members, Actor{ID: candidate.ID, DisplayName: candidate.DisplayName, Role: candidate.Role,
				TenantID: accounts.Tenant(candidate), OrgID: candidate.OrgID})
		}
	}
	for _, caseItem := range orderedCases {
		summary := s.summarize(&st, caseItem)
		var latest any
		if summary.Run != nil {
			latest = map[string]any{"id": summary.Run.ID, "state": summary.State, "updated_at": summary.Run.UpdatedAt}
		}
		severity := caseLatestSeverity(st, caseItem)
		progress := caseTaskProgress(out.Tasks, caseItem.ID)
		caseProjection := WorkbenchCase{
			ID: caseItem.ID, Title: caseItem.Title, ContractType: caseItem.ContractType, BusinessLine: caseItem.BusinessLine,
			Scenario: caseItem.Scenario, BusinessStatus: caseItem.BusinessStatus, ArchivedAt: caseItem.ArchivedAt,
			DocumentCount: summary.DocumentCount, PendingDecisions: summary.Pending, LatestRun: latest, UpdatedAt: caseItem.UpdatedAt,
			Profile: profilePointer(profilesByCase[caseItem.ID]), Severity: severity, Progress: progress,
		}
		if len(taskCapabilities) > 0 && taskCapabilities[0] {
			canCreate := !s.ReadOnly() && businessWritable(caseItem) == nil && authorizeCase(caseItem, current, access.Manage)
			caseProjection.CanCreateTask = &canCreate
		}
		out.Cases = append(out.Cases, caseProjection)
		out.Documents = append(out.Documents, workbenchDocumentsForCase(st, caseItem)...)
	}
	for _, remediation := range st.Remediations {
		item, ok := visible[remediation.Record.CaseID]
		if ok && remediation.TenantID == current.TenantID && remediation.OrgID == item.OwnerOrgID {
			out.Remediations = append(out.Remediations, WorkbenchRemediation{Remediation: remediation.Record, CaseTitle: item.Title})
		}
	}
	for _, report := range st.Reports {
		item, ok := visible[report.CaseID]
		if ok && report.TenantID == current.TenantID && report.OrgID == item.OwnerOrgID {
			out.Reports = append(out.Reports, WorkbenchReport{ReportRecord: report.Record, CaseID: report.CaseID, CaseTitle: item.Title})
		}
	}
	out.Runs = workbenchRuns(st, visible)
	out.Audit = workbenchAuditEvents(st, visible, current.TenantID)
	out.Tools, err = s.workbenchTools(ctx, current, visible)
	if err != nil {
		return WorkbenchSnapshot{}, err
	}
	model.Name, model.OCRName = strings.TrimSpace(model.Name), strings.TrimSpace(model.OCRName)
	if model.Name != "" {
		model.Status, model.Label = "configured", "审查模型已配置："+model.Name
	} else {
		model.Status, model.Label = "unconfigured", "未配置审查模型"
	}
	out.Model = model
	sort.Slice(out.Profiles, func(i, j int) bool { return out.Profiles[i].Number < out.Profiles[j].Number })
	sort.Slice(out.Tasks, func(i, j int) bool { return out.Tasks[i].UpdatedAt > out.Tasks[j].UpdatedAt })
	sort.Slice(out.Relations, func(i, j int) bool { return out.Relations[i].CreatedAt > out.Relations[j].CreatedAt })
	sort.Slice(out.Knowledge, func(i, j int) bool {
		if out.Knowledge[i].ID == out.Knowledge[j].ID {
			return out.Knowledge[i].CreatedAt > out.Knowledge[j].CreatedAt
		}
		return out.Knowledge[i].ID < out.Knowledge[j].ID
	})
	sort.Slice(out.Members, func(i, j int) bool { return out.Members[i].DisplayName < out.Members[j].DisplayName })
	sort.Slice(out.Remediations, func(i, j int) bool { return out.Remediations[i].UpdatedAt > out.Remediations[j].UpdatedAt })
	sort.Slice(out.Reports, func(i, j int) bool { return out.Reports[i].CreatedAt > out.Reports[j].CreatedAt })
	sort.Slice(out.Documents, func(i, j int) bool { return out.Documents[i].CreatedAt > out.Documents[j].CreatedAt })
	sort.Slice(out.Runs, func(i, j int) bool { return out.Runs[i].CreatedAt > out.Runs[j].CreatedAt })
	sort.Slice(out.Audit, func(i, j int) bool { return out.Audit[i].At > out.Audit[j].At })
	return out, nil
}

func workbenchPeriodStart(now time.Time, period string) time.Time {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		location = time.FixedZone("Asia/Shanghai", 8*60*60)
	}
	local := now.In(location)
	year, month, day := local.Date()
	switch period {
	case "day":
		return time.Date(year, month, day, 0, 0, 0, 0, location)
	case "week":
		daysSinceMonday := (int(local.Weekday()) + 6) % 7
		return time.Date(year, month, day-daysSinceMonday, 0, 0, 0, 0, location)
	default:
		return time.Date(year, month, 1, 0, 0, 0, 0, location)
	}
}

func buildWorkbenchDashboard(st state, cases []Case, actorID string, now, periodStart time.Time, period string) WorkbenchDashboard {
	dashboard := WorkbenchDashboard{VisibleCases: len(cases), Progress: []WorkbenchCount{}, Risks: []WorkbenchCount{
		{Severity: "high"}, {Severity: "medium"}, {Severity: "low"}, {Severity: "info"}, {Severity: "unrated"},
	}}
	visible := make(map[string]Case, len(cases))
	for _, item := range cases {
		visible[item.ID] = item
	}
	for _, task := range st.Tasks {
		if _, ok := visible[task.Task.CaseID]; !ok {
			continue
		}
		if task.Task.AssigneeID == actorID && task.Task.Status != "completed" {
			dashboard.MyPendingTasks++
		}
		if task.Task.Status != "completed" && task.Task.DueAt != nil {
			if dueAt, err := time.Parse(time.RFC3339Nano, *task.Task.DueAt); err == nil && dueAt.Before(now) {
				dashboard.OverdueTasks++
			}
		}
	}
	progressCounts := make(map[string]int)
	riskCounts := make(map[string]int)
	for _, category := range []string{"high", "medium", "low", "info", "unrated"} {
		riskCounts[category] = 0
	}
	remediationCases := make(map[string]bool)
	completedRuns := 0
	var durationTotal int64
	var durationCount int64
	for _, item := range cases {
		progressCounts[item.BusinessStatus]++
		if run, ok := st.latestRun(item.ID); ok {
			attempt, hasAttempt := latestAttemptForRun(st, run.ID)
			if hasAttempt && (attempt.State == "accepted" || attempt.State == "running") || run.State == "awaiting_human" {
				dashboard.PendingReviewCases++
			}
			if hasAttempt && attempt.State == "completed" && attempt.FinishedAt != nil {
				finishedAt, err := time.Parse(time.RFC3339Nano, *attempt.FinishedAt)
				if err == nil && !finishedAt.Before(periodStart) && finishedAt.Before(now) {
					completedRuns++
					if attempt.StartedAt != nil {
						startedAt, startErr := time.Parse(time.RFC3339Nano, *attempt.StartedAt)
						if startErr == nil && !finishedAt.Before(startedAt) {
							durationTotal += finishedAt.Sub(startedAt).Milliseconds()
							durationCount++
						}
					}
				}
			}
			if hasAttempt {
				for _, finding := range st.findingsForAttempt(run.ID, attempt.ID) {
					severity := "unrated"
					if finding.Severity != nil {
						severity = *finding.Severity
					}
					if _, exists := riskCounts[severity]; !exists {
						severity = "unrated"
					}
					riskCounts[severity]++
				}
			}
		}
	}
	for _, remediation := range st.Remediations {
		if _, ok := visible[remediation.Record.CaseID]; ok && remediation.Record.Status != "closed" {
			remediationCases[remediation.Record.CaseID] = true
		}
	}
	dashboard.RemediationCases = len(remediationCases)
	dashboard.CompletedReviews = completedRuns
	if durationCount > 0 {
		average := int64(math.Round(float64(durationTotal) / float64(durationCount)))
		dashboard.AverageDurationMS = &average
	}
	statuses := make([]string, 0, len(progressCounts))
	for status := range progressCounts {
		statuses = append(statuses, status)
	}
	sort.Strings(statuses)
	for _, status := range statuses {
		dashboard.Progress = append(dashboard.Progress, WorkbenchCount{Status: status, Count: progressCounts[status]})
	}
	for i := range dashboard.Risks {
		dashboard.Risks[i].Count = riskCounts[dashboard.Risks[i].Severity]
	}
	_ = period
	return dashboard
}

func latestAttemptForRun(st state, runID string) (Attempt, bool) {
	var latest Attempt
	found := false
	for _, attempt := range st.Attempts {
		if attempt.RunID == runID && (!found || attempt.Ordinal > latest.Ordinal) {
			latest, found = attempt, true
		}
	}
	return latest, found
}

func caseLatestSeverity(st state, item Case) *string {
	run, ok := st.latestRun(item.ID)
	if !ok {
		return nil
	}
	attempt, ok := latestAttemptForRun(st, run.ID)
	if !ok {
		return nil
	}
	findings := st.findingsForAttempt(run.ID, attempt.ID)
	if len(findings) == 0 {
		return nil
	}
	priority := map[string]int{"high": 4, "medium": 3, "low": 2, "info": 1}
	best := "unrated"
	for _, finding := range findings {
		if finding.Severity == nil {
			continue
		}
		if priority[*finding.Severity] > priority[best] {
			best = *finding.Severity
		}
	}
	return &best
}

func caseTaskProgress(tasks []WorkbenchSnapshotTask, caseID string) *float64 {
	total, completed := 0, 0
	for _, task := range tasks {
		if task.CaseID == caseID {
			total++
			if task.Status == "completed" {
				completed++
			}
		}
	}
	if total == 0 {
		return nil
	}
	progress := float64(completed) * 100 / float64(total)
	return &progress
}

func profilePointer(profile CaseProfile) *CaseProfile {
	if profile.CaseID == "" {
		return nil
	}
	return &profile
}

func workbenchDocumentsForCase(st state, item Case) []WorkbenchDocument {
	documents := st.documents(item.ID)
	replaced := make(map[string]bool)
	for _, version := range st.MaterialVersions {
		if version.CaseID == item.ID && version.PreviousDocument != "" {
			replaced[version.PreviousDocument] = true
		}
	}
	out := make([]WorkbenchDocument, 0, len(documents))
	for _, document := range documents {
		parsed, hasParsed := st.latestParsed(document.ID, "")
		entry := WorkbenchDocument{
			ID: document.ID, Role: document.Role, Filename: document.Filename, MediaType: document.MediaType,
			Digest: document.Digest, Size: document.Size, CaseID: item.ID, CaseTitle: item.Title,
			ParseStatus: "pending", Superseded: replaced[document.ID], CreatedAt: document.CreatedAt,
		}
		if hasParsed {
			normalizedDigest := new(parsed.NormalizedDigest)
			irDigest := new(parsed.IRDigest)
			if parsed.NormalizedDigest == "" {
				normalizedDigest = nil
			}
			if parsed.IRDigest == "" {
				irDigest = nil
			}
			entry.ParsedDocument = &WorkbenchParsedDocument{
				ID: parsed.ID, DocumentID: parsed.DocumentID, OriginalDigest: parsed.OriginalDigest,
				ParserID: parsed.ParserID, ParserVersion: parsed.ParserVersion, ConfigHash: parsed.ConfigHash,
				NormalizationVersion: parsed.NormalizationVersion, NormalizedDigest: normalizedDigest,
				IRDigest: irDigest, ArtifactDigest: parsed.ArtifactDigest, CreatedAt: parsed.CreatedAt, Status: parsed.Status,
			}
			if parsed.Status == "ready" {
				entry.ParseStatus = "ready"
			} else {
				entry.ParseStatus = "failed"
				entry.ParseError = new(parsed.ParseError)
			}
		}
		out = append(out, entry)
	}
	return out
}

func workbenchRuns(st state, visible map[string]Case) []WorkbenchRun {
	out := make([]WorkbenchRun, 0)
	for _, run := range st.Runs {
		item, ok := visible[run.CaseID]
		if !ok {
			continue
		}
		attempt, hasAttempt := latestAttemptForRun(st, run.ID)
		entry := WorkbenchRun{ID: run.ID, CaseID: run.CaseID, CaseTitle: item.Title, State: run.State, CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt}
		if hasAttempt {
			attemptID := attempt.ID
			entry.AttemptID, entry.StartedAt, entry.FinishedAt = &attemptID, attempt.StartedAt, attempt.FinishedAt
			if execution := selectedExecution(st, run.ID, attempt.ID); execution != nil {
				usage := execution.Usage
				entry.Usage = &usage
			}
		}
		out = append(out, entry)
	}
	return out
}

func workbenchAuditEvents(st state, visible map[string]Case, tenantID string) []WorkbenchAudit {
	out := make([]WorkbenchAudit, 0, len(st.WorkbenchAudit)+len(st.Decisions))
	for _, record := range st.WorkbenchAudit {
		if record.TenantID != tenantID {
			continue
		}
		item := record.Item
		if item.CaseID != nil {
			caseItem, ok := visible[*item.CaseID]
			if !ok {
				continue
			}
			title := caseItem.Title
			item.CaseTitle = &title
		}
		out = append(out, item)
	}
	for _, decision := range st.Decisions {
		caseItem, ok := visible[decision.CaseID]
		if !ok {
			continue
		}
		caseID, title := caseItem.ID, caseItem.Title
		out = append(out, WorkbenchAudit{ID: decision.ID, CaseID: &caseID, CaseTitle: &title, ActorID: decision.ActorID,
			ActorName: decision.ActorName, Action: "finding." + decision.Action, At: decision.CreatedAt, Summary: decision.Reason})
	}
	return out
}

func (s *Store) workbenchTools(ctx context.Context, user accounts.User, visible map[string]Case) ([]WorkbenchTool, error) {
	ctx = commandContext(ctx, user)
	caseIDs := make([]string, 0, len(visible))
	for id := range visible {
		caseIDs = append(caseIDs, id)
	}
	if len(caseIDs) == 0 {
		return []WorkbenchTool{}, nil
	}
	tx, err := s.beginContextTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := setLocalScope(ctx, tx, userScope(user)); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT capability_id, count(*), (array_agg(status ORDER BY reserved_at DESC))[1]
		FROM tool_call_ledger WHERE tenant_id=$1 AND case_id=ANY($2::text[]) GROUP BY capability_id ORDER BY capability_id`, user.TenantID, caseIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WorkbenchTool{}
	for rows.Next() {
		var capability, status string
		var calls int
		if err := rows.Scan(&capability, &calls, &status); err != nil {
			return nil, err
		}
		lastStatus := status
		out = append(out, WorkbenchTool{ID: capability, Name: capability, Description: "持久工具调用账本中的实际能力", Capabilities: []string{capability}, Calls: calls, LastStatus: &lastStatus})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return out, nil
}
