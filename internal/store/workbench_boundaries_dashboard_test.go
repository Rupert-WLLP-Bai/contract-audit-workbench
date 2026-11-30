// File metadata (manifest mirror):
// Purpose: Workbench boundary tests for calendar windows, persisted dashboard aggregates and empty snapshots: Shanghai midnight and Monday period starts, latest-attempt duration and risk metrics, and unknown metrics kept explicit with period validation.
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
	"fmt"
	"reflect"
	"testing"
	"time"

	"contractaudit/internal/accounts"
)

func TestWorkbenchCalendarWindowsUseShanghaiMidnightAndMonday(t *testing.T) {
	for _, tc := range []struct{ period, now, want string }{
		{"day", "2026-04-14T15:59:59Z", "2026-04-13T16:00:00Z"},
		{"day", "2026-04-14T16:00:00Z", "2026-04-14T16:00:00Z"},
		{"week", "2026-04-12T15:59:59Z", "2026-04-05T16:00:00Z"},
		{"week", "2026-04-12T16:00:00Z", "2026-04-12T16:00:00Z"},
		{"month", "2026-04-30T15:59:59Z", "2026-03-31T16:00:00Z"},
		{"month", "2026-04-30T16:00:00Z", "2026-04-30T16:00:00Z"},
	} {
		t.Run(tc.period+"/"+tc.now, func(t *testing.T) {
			now, err := time.Parse(time.RFC3339, tc.now)
			if err != nil {
				t.Fatal(err)
			}
			if got := workbenchPeriodStart(now, tc.period).UTC().Format(time.RFC3339); got != tc.want {
				t.Fatalf("period begins at %s, want %s", got, tc.want)
			}
		})
	}
}

func TestWorkbenchDashboardUsesPersistedLatestAttemptsAndTimeWindows(t *testing.T) {
	st, owner := openExecutionStore(t)
	clerk, ok := accounts.ByID("demo-clerk")
	if !ok {
		t.Fatal("demo clerk missing")
	}
	reviewer, ok := accounts.ByID("demo-reviewer")
	if !ok {
		t.Fatal("demo reviewer missing")
	}
	now := time.Date(2026, 4, 15, 4, 0, 0, 0, time.UTC)
	fixtures := []struct {
		name, runState, attemptState string
		started, finished            *string
	}{
		{"day", "completed", "completed", new("2026-04-14T15:59:58Z"), new("2026-04-14T16:00:00Z")},
		{"week", "completed", "completed", new("2026-04-12T15:59:56Z"), new("2026-04-12T16:00:00Z")},
		{"month", "completed", "completed", new("2026-03-31T15:59:54Z"), new("2026-03-31T16:00:00Z")},
		{"before-month", "completed", "completed", new("2026-03-31T15:59:51Z"), new("2026-03-31T15:59:59Z")},
		{"no-start", "completed", "completed", nil, new("2026-04-15T00:00:00Z")},
		{"backwards", "completed", "completed", new("2026-04-15T00:00:02Z"), new("2026-04-15T00:00:00Z")},
		{"bad-start", "completed", "completed", new("legacy-unknown"), new("2026-04-15T00:00:00Z")},
		{"bad-finish", "completed", "completed", new("2026-04-15T00:00:00Z"), new("legacy-unknown")},
		{"no-finish", "completed", "completed", nil, nil},
		{"future", "completed", "completed", new("2026-04-15T04:00:00Z"), new("2026-04-15T04:00:01Z")},
		{"at-now", "completed", "completed", new("2026-04-15T03:59:58Z"), new("2026-04-15T04:00:00Z")},
		{"accepted", "accepted", "accepted", nil, nil},
		{"running", "running", "running", new("2026-04-15T00:00:00Z"), nil},
		{"human", "awaiting_human", "", nil, nil},
		{"empty", "", "", nil, nil},
	}
	caseIDs := make(map[string]string, len(fixtures))
	for _, fixture := range fixtures {
		caseIDs[fixture.name] = workbenchBoundaryCase(t, st, owner, "统计案件 "+fixture.name)
	}
	hidden := workbenchBoundaryCase(t, st, clerk, "统计不可见案件")
	if err := st.AddMember(owner, caseIDs["day"], reviewer.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.AddMember(owner, caseIDs["month"], reviewer.ID); err != nil {
		t.Fatal(err)
	}
	for _, task := range []struct {
		caseID, assignee, status string
		dueAt                    *string
	}{
		{caseIDs["day"], owner.ID, "open", new("2026-04-15T03:59:59Z")},
		{caseIDs["day"], owner.ID, "in_progress", nil},
		{caseIDs["day"], reviewer.ID, "open", new("2026-04-15T04:00:00Z")},
		{caseIDs["day"], owner.ID, "completed", new("2026-04-14T00:00:00Z")},
		{caseIDs["month"], reviewer.ID, "open", new("2026-04-16T00:00:00Z")},
		{hidden, clerk.ID, "open", new("2026-04-14T00:00:00Z")},
	} {
		actor := owner
		if task.caseID == hidden {
			actor = clerk
		}
		if _, err := st.CreateWorkbenchTask(actor, task.caseID, WorkbenchTaskInput{
			Title: "统计任务", Kind: "general", AssigneeID: task.assignee, Status: task.status, Priority: "medium", DueAt: task.dueAt,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.UpdateCaseProfile(owner, caseIDs["day"], CaseProfileInput{
		Number: "WB-DASHBOARD", Customer: "采购方", Supplier: "服务商", ContractCategory: "服务", OwnerID: owner.ID,
	}); err != nil {
		t.Fatal(err)
	}
	// SQL fixtures retain legacy missing timestamps and old attempts exactly as a
	// persisted dashboard consumer can encounter them, without running a worker.
	workbenchBoundaryRun(t, st, owner, caseIDs["day"], "dashboard-old-run", "completed", "2026-02-01T00:00:00Z",
		Attempt{ID: "dashboard-old-attempt", Ordinal: 1, State: "completed", StartedAt: new("2026-04-15T00:00:00Z"), FinishedAt: new("2026-04-15T00:01:30Z")})
	workbenchBoundaryFinding(t, st, owner, caseIDs["day"], "dashboard-old-run", "dashboard-old-attempt", "old-run-risk", new("high"))
	for _, fixture := range fixtures {
		if fixture.runState == "" {
			continue
		}
		attempts := []Attempt{}
		if fixture.attemptState != "" {
			attempts = append(attempts, Attempt{ID: "dashboard-" + fixture.name + "-attempt", Ordinal: 1,
				State: fixture.attemptState, StartedAt: fixture.started, FinishedAt: fixture.finished})
		}
		if fixture.name == "accepted" {
			attempts[0].Ordinal = 2
			attempts = append(attempts, Attempt{ID: "dashboard-obsolete-attempt", Ordinal: 1, State: "completed",
				StartedAt: new("2026-04-15T00:00:00Z"), FinishedAt: new("2026-04-15T00:02:00Z")})
		}
		workbenchBoundaryRun(t, st, owner, caseIDs[fixture.name], "dashboard-"+fixture.name+"-run", fixture.runState, "2026-03-01T00:00:00Z", attempts...)
	}
	workbenchBoundaryRun(t, st, clerk, hidden, "dashboard-hidden-run", "completed", "2026-03-01T00:00:00Z",
		Attempt{ID: "dashboard-hidden-attempt", Ordinal: 1, State: "completed", StartedAt: new("2026-04-15T00:00:00Z"), FinishedAt: new("2026-04-15T00:10:00Z")})
	for i, severity := range []string{"high", "low", "info"} {
		workbenchBoundaryFinding(t, st, owner, caseIDs["day"], "dashboard-day-run", "dashboard-day-attempt", fmt.Sprintf("day-risk-%d", i), new(severity))
	}
	workbenchBoundaryFinding(t, st, owner, caseIDs["accepted"], "dashboard-accepted-run", "dashboard-obsolete-attempt", "old-attempt-risk", new("high"))
	for i, severity := range []*string{new("medium"), nil, new("legacy-unrated")} {
		workbenchBoundaryFinding(t, st, owner, caseIDs["accepted"], "dashboard-accepted-run", "dashboard-accepted-attempt", fmt.Sprintf("current-risk-%d", i), severity)
	}
	workbenchBoundaryFinding(t, st, owner, caseIDs["no-start"], "dashboard-no-start-run", "dashboard-no-start-attempt", "unrated-risk", nil)
	workbenchBoundaryFinding(t, st, clerk, hidden, "dashboard-hidden-run", "dashboard-hidden-attempt", "hidden-risk", new("high"))
	workbenchBoundaryRemediation(t, st, owner, caseIDs["day"], "dashboard-day-run", "dashboard-day-attempt", "open-one", "open")
	workbenchBoundaryRemediation(t, st, owner, caseIDs["day"], "dashboard-day-run", "dashboard-day-attempt", "open-two", "open")
	workbenchBoundaryRemediation(t, st, owner, caseIDs["month"], "dashboard-month-run", "dashboard-month-attempt", "closed-one", "closed")
	workbenchBoundaryRemediation(t, st, clerk, hidden, "dashboard-hidden-run", "dashboard-hidden-attempt", "hidden-open", "open")

	loaded := workbenchBoundaryState(t, st, owner)
	visible := make([]Case, 0, len(fixtures))
	for _, item := range loaded.Cases {
		if caseReadAllowed(item, owner) {
			visible = append(visible, item)
		}
	}
	if len(loaded.Cases) != 16 || len(loaded.Tasks) != 6 || len(loaded.Remediations) != 4 || len(visible) != 15 {
		t.Fatalf("persisted aggregate fixtures missing: cases=%d tasks=%d remediations=%d visible=%d", len(loaded.Cases), len(loaded.Tasks), len(loaded.Remediations), len(visible))
	}
	for _, tc := range []struct {
		period string
		count  int
		meanMS int64
	}{
		{"day", 4, 2000}, {"week", 5, 3000}, {"month", 6, 4000},
	} {
		t.Run(tc.period, func(t *testing.T) {
			dashboard := buildWorkbenchDashboard(loaded, visible, owner.ID, now, workbenchPeriodStart(now, tc.period), tc.period)
			if dashboard.VisibleCases != 15 || dashboard.MyPendingTasks != 2 || dashboard.OverdueTasks != 1 ||
				dashboard.PendingReviewCases != 3 || dashboard.RemediationCases != 1 || dashboard.CompletedReviews != tc.count ||
				dashboard.AverageDurationMS == nil || *dashboard.AverageDurationMS != tc.meanMS {
				t.Fatalf("dashboard counted hidden, obsolete, out-of-window, or missing-duration data: %+v", dashboard)
			}
			if !reflect.DeepEqual(dashboard.Progress, []WorkbenchCount{{Status: "active", Count: 15}}) ||
				!reflect.DeepEqual(dashboard.Risks, []WorkbenchCount{
					{Severity: "high", Count: 1}, {Severity: "medium", Count: 1}, {Severity: "low", Count: 1},
					{Severity: "info", Count: 1}, {Severity: "unrated", Count: 3},
				}) {
				t.Fatalf("dashboard status or latest-attempt risk buckets incorrect: progress=%+v risks=%+v", dashboard.Progress, dashboard.Risks)
			}
		})
	}
	snapshot, err := st.WorkbenchSnapshot(context.Background(), owner, "month", WorkbenchModel{Name: " review-model ", OCRName: " ocr-model "})
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Cases) != 15 || len(snapshot.Tasks) != 5 || len(snapshot.Remediations) != 3 || len(snapshot.Runs) != 15 ||
		snapshot.Model.Name != "review-model" || snapshot.Model.OCRName != "ocr-model" || snapshot.Model.Status != "configured" {
		t.Fatalf("workbench projection omitted visible data or exposed hidden rows: %+v", snapshot)
	}
	byCase := make(map[string]WorkbenchCase, len(snapshot.Cases))
	for _, item := range snapshot.Cases {
		byCase[item.ID] = item
	}
	if item := byCase[caseIDs["day"]]; item.Severity == nil || *item.Severity != "high" || item.Progress == nil || *item.Progress != 25 ||
		item.Profile == nil || item.Profile.Number != "WB-DASHBOARD" || item.LatestRun == nil {
		t.Fatalf("case summary lost latest severity, completion percentage, or profile: %+v", item)
	}
	if item := byCase[caseIDs["month"]]; item.Progress == nil || *item.Progress != 0 {
		t.Fatalf("existing unfinished tasks must show zero rather than unknown progress: %+v", item)
	}
	if item := byCase[caseIDs["accepted"]]; item.Severity == nil || *item.Severity != "medium" {
		t.Fatalf("superseded attempt severity leaked into current case: %+v", item)
	}
	if item := byCase[caseIDs["no-start"]]; item.Severity == nil || *item.Severity != "unrated" {
		t.Fatalf("a finding without severity must remain explicitly unrated: %+v", item)
	}
	if item := byCase[caseIDs["human"]]; item.Severity != nil {
		t.Fatalf("a run without an attempt fabricated a severity: %+v", item)
	}
	if item := byCase[caseIDs["empty"]]; item.Profile != nil || item.Severity != nil || item.Progress != nil || item.LatestRun != nil {
		t.Fatalf("missing business data must remain null: %+v", item)
	}
	for _, run := range snapshot.Runs {
		if run.CaseID == hidden {
			t.Fatalf("hidden run leaked: %+v", run)
		}
		if run.ID == "dashboard-human-run" && (run.AttemptID != nil || run.StartedAt != nil || run.FinishedAt != nil || run.Usage != nil) {
			t.Fatalf("run without an attempt fabricated execution metadata: %+v", run)
		}
		if run.ID == "dashboard-accepted-run" && (run.AttemptID == nil || *run.AttemptID != "dashboard-accepted-attempt" || run.FinishedAt != nil) {
			t.Fatalf("run projection selected an obsolete attempt: %+v", run)
		}
	}
	for _, audit := range snapshot.Audit {
		if audit.CaseID != nil && *audit.CaseID == hidden {
			t.Fatalf("hidden case activity leaked through audit projection: %+v", audit)
		}
	}
}

func TestWorkbenchEmptySnapshotKeepsUnknownMetricsAndValidatesPeriod(t *testing.T) {
	st, owner := openExecutionStore(t)
	before := workbenchBoundaryState(t, st, owner)
	for _, period := range []string{"", "year", " Week "} {
		_, err := st.WorkbenchSnapshot(context.Background(), owner, period, WorkbenchModel{})
		workbenchBoundaryFault(t, err, 422, "invalid")
	}
	_, err := st.WorkbenchSnapshot(context.Background(), accounts.User{ID: "unregistered-actor"}, "day", WorkbenchModel{})
	workbenchBoundaryFault(t, err, 401, "unauthenticated")
	for _, period := range []string{"day", "week", "month"} {
		snapshot, err := st.WorkbenchSnapshot(context.Background(), owner, period, WorkbenchModel{})
		if err != nil {
			t.Fatal(err)
		}
		if snapshot.Dashboard.VisibleCases != 0 || snapshot.Dashboard.CompletedReviews != 0 || snapshot.Dashboard.AverageDurationMS != nil ||
			snapshot.Dashboard.MyPendingTasks != 0 || snapshot.Dashboard.OverdueTasks != 0 || snapshot.Dashboard.PendingReviewCases != 0 ||
			snapshot.Dashboard.RemediationCases != 0 || len(snapshot.Dashboard.Progress) != 0 || len(snapshot.Dashboard.Risks) != 5 ||
			snapshot.Cases == nil || len(snapshot.Cases) != 0 || snapshot.Tasks == nil || len(snapshot.Tasks) != 0 || snapshot.Tools == nil || len(snapshot.Tools) != 0 ||
			snapshot.Model.Status != "unconfigured" {
			t.Fatalf("empty workbench fabricated measurements or omitted empty collections: %+v", snapshot)
		}
		for _, risk := range snapshot.Dashboard.Risks {
			if risk.Count != 0 {
				t.Fatalf("empty workbench fabricated risk count: %+v", risk)
			}
		}
	}
	workbenchBoundaryUnchanged(t, st, owner, before)
}
