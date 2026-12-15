// Vikunja is a to-do list application to facilitate your life.
// Copyright 2018-present Vikunja and contributors. All rights reserved.
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package migration

import (
	"testing"
	"time"

	"code.vikunja.io/api/pkg/db"
	"code.vikunja.io/api/pkg/events"
	"code.vikunja.io/api/pkg/files"
	"code.vikunja.io/api/pkg/models"
	"code.vikunja.io/api/pkg/modules/keyvalue"
	"code.vikunja.io/api/pkg/notifications"
	"code.vikunja.io/api/pkg/user"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBackfillRepeatRule20261214234916_CompletionParityChain executes the R3
// §4 verification lifecycle end to end (R5.3 step 1): every R1 legacy shape is
// created through the model layer, the REAL backfill migration runs once over
// the table, and each migrated task is then completed through the model layer
// (the same Task.Update path the API uses for a full-object PATCH with
// done=true) and compared against a never-migrated legacy twin completed under
// the legacy engine - the §4.8 engine parity matrix one layer up from the
// pure-engine grids, where the DB round trip and updateDone bookkeeping are
// part of the contract.
//
// Per shape the test pins:
//   - the migration wrote the expected rule (hardcoded, R1 §1 mapping),
//   - completion re-opens the task at the next occurrence for multiple cycles,
//   - rule-engine and legacy-engine trajectories agree (mode 0 and mode 2),
//   - the registered mode-1 divergences hold exactly (month-end clamp-drift
//     vs BYMONTHDAY skip, R1 register),
//   - the operational rollback (§4.6 ii): clearing repeat_rule resumes legacy
//     completion, byte-identical to the twin's trajectory,
//   - the negative control: repeat_after=0 stays rule-less and simply done.
//
// Wall-clock robustness: every due anchor is computed from time.Now() and lies
// in the future, so each completion advances exactly one occurrence (the
// early-completion contract pinned by pkg/recurrence) and the expectations are
// literal calendar arithmetic that hold whenever the suite runs. The one
// now-anchored shape (mode 1 without a due date, delta-shift Fix B) compares
// against the legacy twin within a 2-second completion-clock drift window.
// Start/end/reminder delta-shift parity is pinned one layer down in
// pkg/models (TestUpdateDone_RepeatRule); this matrix focuses on due/start.
func TestBackfillRepeatRule20261214234916_CompletionParityChain(t *testing.T) {
	x, err := db.CreateTestEngine()
	require.NoError(t, err)
	// Module bootstrap the pkg/models TestMain provides: the keyvalue store
	// (license/permission checks read through it) and a fake event dispatcher.
	keyvalue.InitStorage()
	events.Fake()
	// Sync the same table set the pkg/models TestMain ends up with:
	// models + notifications + user + files tables.
	tables := append(append([]interface{}{}, models.GetTables()...), notifications.GetTables()...)
	tables = append(tables, user.GetTables()...)
	tables = append(tables, files.GetTables()...)
	require.NoError(t, x.Sync2(tables...))
	// Same fixture table set as pkg/models SetupTests, so the model-layer
	// create/complete paths see exactly the tables they expect.
	require.NoError(t, db.InitTestFixtures(
		"files",
		"label_tasks",
		"labels",
		"link_shares",
		"projects",
		"project_ancestors",
		"project_task_counters",
		"task_index_aliases",
		"task_assignees",
		"task_attachments",
		"task_comments",
		"task_relations",
		"task_reminders",
		"tasks",
		"time_entries",
		"team_projects",
		"team_members",
		"teams",
		"users",
		"user_tokens",
		"user_invite_links",
		"user_invite_link_teams",
		"users_projects",
		"buckets",
		"saved_filters",
		"subscriptions",
		"favorites",
		"api_tokens",
		"reactions",
		"project_views",
		"task_positions",
		"task_buckets",
		"sessions",
		"webhooks",
		"totp",
		"oauth_codes",
		"user_identities",
		"notifications",
	))
	db.LoadAndAssertFixtures(t)

	u := &user.User{ID: 1, Username: "user1"}
	s := db.NewSession()
	defer s.Close()

	// Future anchors, second-exact UTC. A future anchor makes every
	// completion advance exactly one occurrence, so the expected dates are
	// plain arithmetic on the anchor.
	anchor := time.Now().Truncate(time.Second).Add(72 * time.Hour)

	// monthDay15: the 15th of the month 30+ days out (the 15th exists in
	// every month, so +1 month never clamps).
	future := time.Now().AddDate(0, 0, 30).UTC()
	anchor15 := time.Date(future.Year(), future.Month(), 15, 12, 0, 0, 0, time.UTC)
	// monthDay31: the first 31st at least 25 days out.
	anchor31 := chainNextMonthDay31(time.Now().AddDate(0, 0, 25))
	// monthNoDue: an hour ago, mid-month only (see the subtest guard).
	startNoDue := time.Now().Truncate(time.Second).Add(-time.Hour)

	type chainShape struct {
		title       string
		repeatAfter int64
		repeatMode  models.TaskRepeatMode
		due         time.Time
		start       time.Time
		wantRule    string
		kind        string // interval | mode2 | monthDay15 | monthDay31 | monthNoDue | negative
		interval    time.Duration
	}

	shapes := []chainShape{
		{title: "chain-secondly-1", repeatAfter: 1, wantRule: "FREQ=SECONDLY;INTERVAL=1", kind: "interval", interval: time.Second},
		{title: "chain-secondly-90", repeatAfter: 90, wantRule: "FREQ=SECONDLY;INTERVAL=90", kind: "interval", interval: 90 * time.Second},
		{title: "chain-minutely-30", repeatAfter: 1800, wantRule: "FREQ=MINUTELY;INTERVAL=30", kind: "interval", interval: 30 * time.Minute},
		{title: "chain-hourly-2", repeatAfter: 7200, wantRule: "FREQ=HOURLY;INTERVAL=2", kind: "interval", interval: 2 * time.Hour},
		{title: "chain-daily-1", repeatAfter: 86400, wantRule: "FREQ=DAILY;INTERVAL=1", kind: "interval", interval: 24 * time.Hour},
		{title: "chain-daily-2", repeatAfter: 172800, wantRule: "FREQ=DAILY;INTERVAL=2", kind: "interval", interval: 48 * time.Hour},
		{title: "chain-weekly-1", repeatAfter: 604800, wantRule: "FREQ=WEEKLY;INTERVAL=1", kind: "interval", interval: 7 * 24 * time.Hour},
		{title: "chain-daily-30", repeatAfter: 2592000, wantRule: "FREQ=DAILY;INTERVAL=30", kind: "interval", interval: 30 * 24 * time.Hour},
		{title: "chain-daily-3650-10y", repeatAfter: 315360000, wantRule: "FREQ=DAILY;INTERVAL=3650", kind: "interval", interval: 3650 * 24 * time.Hour},
		{title: "chain-mode2-daily", repeatAfter: 86400, repeatMode: models.TaskRepeatModeFromCurrentDate, due: anchor, wantRule: "FREQ=DAILY;INTERVAL=1", kind: "mode2"},
		{title: "chain-monthly-day15", repeatMode: models.TaskRepeatModeMonth, due: anchor15, wantRule: "FREQ=MONTHLY;BYMONTHDAY=15", kind: "monthDay15"},
		{title: "chain-monthly-day31", repeatMode: models.TaskRepeatModeMonth, due: anchor31, wantRule: "FREQ=MONTHLY;BYMONTHDAY=31", kind: "monthDay31"},
		{title: "chain-monthly-nodue", repeatMode: models.TaskRepeatModeMonth, start: startNoDue, wantRule: "FREQ=MONTHLY", kind: "monthNoDue"},
		{title: "chain-negative-ra0", kind: "negative"},
	}

	// Phase 1: create the migrated tasks (legacy fields only, no rule)
	// BEFORE the migration runs.
	migrated := map[string]int64{}
	for _, sh := range shapes {
		due, start := sh.due, sh.start
		if sh.kind == "interval" {
			due = anchor
		}
		task := &models.Task{
			Title:       sh.title,
			ProjectID:   1,
			RepeatAfter: sh.repeatAfter,
			RepeatMode:  sh.repeatMode,
			DueDate:     due,
			StartDate:   start,
		}
		require.NoError(t, task.Create(s, u), "create %q", sh.title)
		require.NoError(t, s.Commit())
		migrated[sh.title] = task.ID
	}

	// Phase 2: run the REAL migration once over the whole table.
	migration := backfill20261214234916(t)
	require.NoError(t, migration.Migrate(x))

	// complete marks the task done through the model layer (loaded bean +
	// Done + Update = the API's full-object done PATCH) and returns the
	// reloaded post-completion state.
	complete := func(t *testing.T, taskID int64) *models.Task {
		t.Helper()
		task := &models.Task{ID: taskID}
		require.NoError(t, task.ReadOne(s, u))
		task.Done = true
		require.NoError(t, task.Update(s, u))
		require.NoError(t, s.Commit())
		out := &models.Task{ID: taskID}
		require.NoError(t, out.ReadOne(s, u))
		return out
	}

	load := func(t *testing.T, taskID int64) *models.Task {
		t.Helper()
		task := &models.Task{ID: taskID}
		require.NoError(t, task.ReadOne(s, u))
		return task
	}

	// Phase 3 + 4: per-shape rule assertion, legacy twin, completion cycles.
	for _, sh := range shapes {
		t.Run(sh.title, func(t *testing.T) {
			mID := migrated[sh.title]

			// The migration wrote the expected rule (hardcoded expectation).
			m := load(t, mID)
			require.Equal(t, sh.wantRule, m.RepeatRule, "migration rule for %q", sh.title)

			if sh.kind == "negative" {
				// repeat_after=0, mode 0: not repeating - no rule, and
				// completion simply closes the task with no date mutation.
				require.Empty(t, m.RepeatRule)
				done := complete(t, mID)
				assert.True(t, done.Done, "a non-repeating task stays done")
				assert.True(t, done.DueDate.Equal(m.DueDate), "no date mutation")
				return
			}

			// Legacy twin: created AFTER the migration ran, so it keeps the
			// legacy fields rule-less and completes under the legacy engine
			// exactly like a pre-migration (or rollled-back) task would.
			twinDue, twinStart := sh.due, sh.start
			if sh.kind == "interval" {
				twinDue = anchor
			}
			twin := &models.Task{
				Title:       sh.title + "-twin",
				ProjectID:   1,
				RepeatAfter: sh.repeatAfter,
				RepeatMode:  sh.repeatMode,
				DueDate:     twinDue,
				StartDate:   twinStart,
			}
			require.NoError(t, twin.Create(s, u))
			require.NoError(t, s.Commit())
			require.Empty(t, load(t, twin.ID).RepeatRule, "the twin must stay legacy")

			switch sh.kind {
			case "interval":
				// Mode 0, future anchor: every completion advances exactly
				// one interval on BOTH engines - parity + literal values.
				for cycle := 1; cycle <= 3; cycle++ {
					mDone := complete(t, mID)
					tDone := complete(t, twin.ID)
					assert.False(t, mDone.Done, "the rule re-opens the task")
					assert.False(t, tDone.Done, "the legacy path re-opens the task")
					assert.Equal(t, sh.wantRule, mDone.RepeatRule, "the rule survives the completion round trip")
					want := anchor.Add(time.Duration(cycle) * sh.interval)
					assert.True(t, mDone.DueDate.Equal(want), "rule cycle %d: want %v, got %v", cycle, want, mDone.DueDate)
					assert.True(t, tDone.DueDate.Equal(want), "legacy cycle %d: want %v, got %v", cycle, want, tDone.DueDate)
					assert.True(t, mDone.DueDate.Equal(tDone.DueDate), "cycle %d: rule and legacy engines disagree", cycle)
				}

				// Operational rollback (§4.6 ii) on the daily shape: clear
				// the rule and complete again - legacy arithmetic resumes,
				// byte-identical to the twin's next completion.
				if sh.title == "chain-daily-1" {
					_, err := s.Exec("UPDATE tasks SET repeat_rule = NULL WHERE id = ?", mID)
					require.NoError(t, err)
					require.NoError(t, s.Commit())
					mRoll := complete(t, mID)
					tRoll := complete(t, twin.ID)
					want := anchor.Add(4 * 24 * time.Hour)
					assert.True(t, mRoll.DueDate.Equal(want), "post-rollback completion: want %v, got %v", want, mRoll.DueDate)
					assert.True(t, mRoll.DueDate.Equal(tRoll.DueDate), "post-rollback matches the legacy twin exactly")
					still := load(t, mID)
					assert.Empty(t, still.RepeatRule, "the rollback sticks: no re-backfill without a migration run")
				}

			case "mode2":
				// Mode 2 re-anchors at the completion moment on both
				// engines (R1 D7): minute of slack for the helper-vs-engine
				// now difference, same pattern as pkg/models.
				for cycle := 1; cycle <= 2; cycle++ {
					before := time.Now()
					mDone := complete(t, mID)
					tDone := complete(t, twin.ID)
					assert.False(t, mDone.Done)
					assert.False(t, tDone.Done)
					assert.Equal(t, sh.wantRule, mDone.RepeatRule)
					assert.True(t, mDone.DueDate.After(before.Add(24*time.Hour-time.Minute)), "rule cycle %d: got %v", cycle, mDone.DueDate)
					assert.True(t, mDone.DueDate.Before(before.Add(24*time.Hour+time.Minute)), "rule cycle %d: got %v", cycle, mDone.DueDate)
					assert.True(t, tDone.DueDate.After(before.Add(24*time.Hour-2*time.Minute)), "legacy cycle %d: got %v", cycle, tDone.DueDate)
					assert.True(t, tDone.DueDate.Before(before.Add(24*time.Hour+2*time.Minute)), "legacy cycle %d: got %v", cycle, tDone.DueDate)
				}

			case "monthDay15":
				// Monthly fixed day: +1 month per completion on both
				// engines (the 15th never clamps) - parity + literals.
				for cycle := 1; cycle <= 3; cycle++ {
					mDone := complete(t, mID)
					tDone := complete(t, twin.ID)
					assert.False(t, mDone.Done)
					assert.False(t, tDone.Done)
					assert.Equal(t, sh.wantRule, mDone.RepeatRule)
					want := anchor15.AddDate(0, cycle, 0)
					assert.True(t, mDone.DueDate.Equal(want), "rule cycle %d: want %v, got %v", cycle, want, mDone.DueDate)
					assert.True(t, tDone.DueDate.Equal(want), "legacy cycle %d: want %v, got %v", cycle, want, tDone.DueDate)
				}

			case "monthDay31":
				// The registered clamp-vs-skip divergence (R1 register):
				// the rule SKIPS short months (Jan 31 -> Mar 31), the legacy
				// engine CLAMPS and then DRIFTS (Jan 31 -> Feb 28 -> Mar 28).
				// Both behaviors are pinned; the divergence is the contract.
				mDone := complete(t, mID)
				tDone := complete(t, twin.ID)
				assert.False(t, mDone.Done)
				assert.False(t, tDone.Done)
				assert.Equal(t, sh.wantRule, mDone.RepeatRule)
				wantSkip := chainNextMonthWithDay(anchor31, 31)
				wantClamp := chainAddOneMonthClamp(anchor31)
				assert.True(t, mDone.DueDate.Equal(wantSkip), "rule skips short months: want %v, got %v", wantSkip, mDone.DueDate)
				assert.True(t, tDone.DueDate.Equal(wantClamp), "legacy clamps month-end: want %v, got %v", wantClamp, tDone.DueDate)
				assert.False(t, mDone.DueDate.Equal(tDone.DueDate), "the registered divergence must hold")

				// Drift pin: the legacy engine walks Feb 28 -> Mar 28 (not
				// Mar 31), the exact drift R1's register documents.
				tDone2 := complete(t, twin.ID)
				wantDrift := chainAddOneMonthClamp(wantClamp)
				assert.True(t, tDone2.DueDate.Equal(wantDrift), "legacy clamp-drift: want %v, got %v", wantDrift, tDone2.DueDate)

				// Operational rollback on the migrated task: clearing the
				// rule resumes legacy clamping from its current (skipped)
				// date.
				_, err := s.Exec("UPDATE tasks SET repeat_rule = NULL WHERE id = ?", mID)
				require.NoError(t, err)
				require.NoError(t, s.Commit())
				mRoll := complete(t, mID)
				wantRoll := chainAddOneMonthClamp(wantSkip)
				assert.True(t, mRoll.DueDate.Equal(wantRoll), "post-rollback legacy clamp: want %v, got %v", wantRoll, mRoll.DueDate)

			case "monthNoDue":
				// Mode 1 without a due date (the executor cycle-clock shape):
				// the rule task delta-shifts start by next-now (Fix B), the
				// legacy engine clamps start forward one month. Mid-month
				// runs agree within the completion-clock drift window.
				if startNoDue.Day() >= 27 || time.Now().Day() >= 27 {
					t.Skip("run date within 4 days of a month end: the MONTHLY no-BY clamp-vs-skip corner is not pinned here; parity is asserted for mid-month runs")
				}
				wantLegacy := chainAddOneMonthClamp(startNoDue)
				assert.Equal(t, startNoDue.Day(), wantLegacy.Day(), "sanity: mid-month start keeps its day")
				for cycle := 1; cycle <= 2; cycle++ {
					mDone := complete(t, mID)
					tDone := complete(t, twin.ID)
					assert.False(t, mDone.Done, "the rule re-opens the task")
					assert.False(t, tDone.Done)
					assert.Equal(t, sh.wantRule, mDone.RepeatRule)
					assert.True(t, mDone.DueDate.IsZero(), "no due date appears out of nowhere")
					assert.WithinDuration(t, tDone.StartDate, mDone.StartDate, 2*time.Second,
						"cycle %d: rule delta-shift and legacy clamp disagree beyond completion drift", cycle)
					assert.True(t, mDone.StartDate.After(startNoDue), "start advanced forward")
				}
			}
		})
	}
}

// chainNextMonthDay31 returns the first 31st strictly after `from`, 12:00 UTC.
func chainNextMonthDay31(from time.Time) time.Time {
	y, m := from.Year(), int(from.Month())
	for i := 0; i <= 14; i++ {
		total := (m - 1) + i
		year, month := y+total/12, time.Month(total%12+1)
		if chainDaysInMonth(year, int(month)) == 31 {
			candidate := time.Date(year, month, 31, 12, 0, 0, 0, time.UTC)
			if candidate.After(from) {
				return candidate
			}
		}
	}
	panic("unreachable: any 15-month window contains a 31st")
}

// chainNextMonthWithDay returns the first `day` of a month strictly after
// `from`'s month that actually has that many days (RFC 5545 skip semantics,
// independent of any recurrence library).
func chainNextMonthWithDay(from time.Time, day int) time.Time {
	y, m := from.Year(), int(from.Month())
	for i := 1; i <= 14; i++ {
		total := (m - 1) + i
		year, month := y+total/12, time.Month(total%12+1)
		if chainDaysInMonth(year, int(month)) >= day {
			return time.Date(year, month, day, from.Hour(), from.Minute(), 0, 0, time.UTC)
		}
	}
	panic("unreachable: any 14-month window contains the day")
}

// chainAddOneMonthClamp is the test-side replica of the legacy
// addOneMonthToDate: +1 month with month-end CLAMPING (Jan 31 -> Feb 28, then
// Feb 28 -> Mar 28 drift), wall clock preserved.
func chainAddOneMonthClamp(t time.Time) time.Time {
	y, m, d := t.Date()
	next := time.Date(y, m+1, 1, t.Hour(), t.Minute(), t.Second(), 0, t.Location())
	day := d
	if maxDays := chainDaysInMonth(next.Year(), int(next.Month())); day > maxDays {
		day = maxDays
	}
	return time.Date(next.Year(), next.Month(), day, t.Hour(), t.Minute(), t.Second(), 0, t.Location())
}

func chainDaysInMonth(year, month int) int {
	return time.Date(year, time.Month(month+1), 0, 0, 0, 0, 0, time.UTC).Day()
}
