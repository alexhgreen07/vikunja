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

package models

import (
	"strings"
	"testing"
	"time"

	"code.vikunja.io/api/pkg/db"
	"code.vikunja.io/api/pkg/user"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTask_RepeatRule(t *testing.T) {
	u := &user.User{ID: 1, Username: "user1"}

	// createCases: the create/normalize/assert harness rows. wantRule is the
	// stored canonical string; checkMode pins the stored repeat_mode; the two
	// wantErr rows assert IsErrInvalidTaskRepeatRule at the model level.
	createCases := []struct {
		name      string
		task      Task
		wantRule  string
		wantMode  TaskRepeatMode
		checkMode bool
		wantErr   bool
	}{
		// Bare BYDAY ordinals gain an explicit + sign on normalize.
		{"create accepts a valid rule and stores it normalized", Task{Title: "quarterly review", ProjectID: 1, RepeatRule: "FREQ=MONTHLY;BYDAY=2MO"}, "FREQ=MONTHLY;BYDAY=+2MO", 0, false, false},
		{"create accepts a rule with repeat_mode 0", Task{Title: "anchored at due date", ProjectID: 1, RepeatRule: "FREQ=WEEKLY;BYDAY=MO", RepeatMode: TaskRepeatModeDefault}, "FREQ=WEEKLY;BYDAY=MO", 0, false, false},
		{"create accepts a rule with repeat_mode 2", Task{Title: "anchored at now", ProjectID: 1, RepeatRule: "FREQ=WEEKLY;BYDAY=MO", RepeatMode: TaskRepeatModeFromCurrentDate}, "FREQ=WEEKLY;BYDAY=MO", 0, false, false},
		// R3 Fix A: the automatic migration dual-writes monthly tasks
		// (mode 1 + rule); the combination must be legal so migrated tasks
		// stay editable. The rule supersedes the legacy mode everywhere.
		{"create accepts repeat_mode 1 combined with a rule (migration dual-write shape)", Task{Title: "migrated monthly", ProjectID: 1, RepeatRule: "FREQ=MONTHLY;BYMONTHDAY=15", RepeatMode: TaskRepeatModeMonth}, "FREQ=MONTHLY;BYMONTHDAY=15", TaskRepeatModeMonth, true, false},
		// R2 decision 1: SECONDLY makes every legacy repeat_after value expressible.
		{"create accepts a sub-daily rule (validator lift)", Task{Title: "every 90 seconds", ProjectID: 1, RepeatRule: "FREQ=SECONDLY;INTERVAL=90"}, "FREQ=SECONDLY;INTERVAL=90", 0, false, false},
		// Legacy tasks keep their repeat_after and stay rule-less.
		{"create leaves legacy tasks on the empty rule", Task{Title: "legacy repeating", ProjectID: 1, RepeatAfter: 3600}, "", 0, false, false},
		// RFC 5545 3.3.10 combination reject (parser-enforced, pinned at the
		// model level too): BYMONTHDAY cannot combine with WEEKLY.
		{"create rejects an invalid rule", Task{Title: "bad rule", ProjectID: 1, RepeatRule: "FREQ=WEEKLY;BYMONTHDAY=15"}, "", 0, false, true},
		{"create rejects an oversized rule", Task{Title: "too long", ProjectID: 1, RepeatRule: strings.Repeat("FREQ=DAILY;", 100)}, "", 0, false, true},
	}
	for _, tt := range createCases {
		t.Run(tt.name, func(t *testing.T) {
			db.LoadAndAssertFixtures(t)
			s := db.NewSession()
			defer s.Close()

			task := tt.task
			err := task.Create(s, u)
			if tt.wantErr {
				require.Error(t, err)
				assert.True(t, IsErrInvalidTaskRepeatRule(err))
				return
			}
			require.NoError(t, err)
			require.NoError(t, s.Commit())

			got := &Task{ID: task.ID}
			require.NoError(t, got.ReadOne(s, u))
			assert.Equal(t, tt.wantRule, got.RepeatRule)
			if tt.checkMode {
				assert.Equal(t, tt.wantMode, got.RepeatMode)
			}
			if tt.task.RepeatAfter > 0 {
				assert.Equal(t, int64(3600), got.RepeatAfter)
			}
		})
	}

	t.Run("update round-trips set, change and clear", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		task := &Task{Title: "round trip", ProjectID: 1, RepeatRule: "FREQ=DAILY"}
		require.NoError(t, task.Create(s, u))
		require.NoError(t, s.Commit())

		// Change the rule.
		full := &Task{ID: task.ID}
		require.NoError(t, full.ReadOne(s, u))
		full.RepeatRule = "FREQ=YEARLY;INTERVAL=2"
		require.NoError(t, full.Update(s, u))
		require.NoError(t, s.Commit())

		got := &Task{ID: task.ID}
		require.NoError(t, got.ReadOne(s, u))
		assert.Equal(t, "FREQ=YEARLY;INTERVAL=2", got.RepeatRule)

		// Clear the rule with the empty string.
		full = &Task{ID: task.ID}
		require.NoError(t, full.ReadOne(s, u))
		full.RepeatRule = ""
		require.NoError(t, full.Update(s, u))
		require.NoError(t, s.Commit())

		got = &Task{ID: task.ID}
		require.NoError(t, got.ReadOne(s, u))
		assert.Empty(t, got.RepeatRule)
	})

	t.Run("update rejects an invalid rule", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		task := &Task{ID: 1, RepeatRule: "FREQ=BIWEEKLY"}
		err := task.Update(s, u)
		require.Error(t, err)
		assert.True(t, IsErrInvalidTaskRepeatRule(err))
	})

	t.Run("update accepts switching a rule task to repeat_mode 1 (rule supersedes)", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		// R3 Fix A: the combination is legal (the migration creates it); the
		// update flow validates the merged state, pinned by the explicit mode
		// switch here.
		task := &Task{Title: "monthly with rule", ProjectID: 1, RepeatRule: "FREQ=MONTHLY;BYMONTHDAY=15"}
		require.NoError(t, task.Create(s, u))
		require.NoError(t, s.Commit())

		full := &Task{ID: task.ID}
		require.NoError(t, full.ReadOne(s, u))
		full.RepeatMode = TaskRepeatModeMonth
		require.NoError(t, full.Update(s, u))
		require.NoError(t, s.Commit())

		got := &Task{ID: task.ID}
		require.NoError(t, got.ReadOne(s, u))
		assert.Equal(t, TaskRepeatModeMonth, got.RepeatMode)
		assert.Equal(t, "FREQ=MONTHLY;BYMONTHDAY=15", got.RepeatRule)
	})

	// bulkCases: the fields-allowlist rows (R3 Fix A: mode 1 + rule is a legal
	// combination, so the bulk allowlist accepts both fields together).
	bulkCases := []struct {
		name      string
		fields    []string
		values    Task
		wantRule  string
		wantMode  TaskRepeatMode
		checkMode bool
	}{
		{"bulk update sets repeat_rule through the fields allowlist", []string{"repeat_rule"}, Task{RepeatRule: "FREQ=WEEKLY;BYDAY=MO"}, "FREQ=WEEKLY;BYDAY=MO", 0, false},
		{"bulk update sets repeat_mode together with repeat_rule", []string{"repeat_rule", "repeat_mode"}, Task{RepeatRule: "FREQ=MONTHLY;BYMONTHDAY=15", RepeatMode: TaskRepeatModeMonth}, "FREQ=MONTHLY;BYMONTHDAY=15", TaskRepeatModeMonth, true},
	}
	for _, tt := range bulkCases {
		t.Run(tt.name, func(t *testing.T) {
			db.LoadAndAssertFixtures(t)
			s := db.NewSession()
			defer s.Close()

			bt := &BulkTask{TaskIDs: []int64{1}, Fields: tt.fields, Values: &tt.values}
			require.NoError(t, bt.Update(s, u))
			require.NoError(t, s.Commit())

			got := &Task{ID: 1}
			require.NoError(t, got.ReadOne(s, u))
			assert.Equal(t, tt.wantRule, got.RepeatRule)
			if tt.checkMode {
				assert.Equal(t, tt.wantMode, got.RepeatMode)
			}
		})
	}

	t.Run("duplicate carries the rule over", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		task := &Task{Title: "dup source", ProjectID: 1, RepeatRule: "FREQ=DAILY;COUNT=3"}
		require.NoError(t, task.Create(s, u))
		require.NoError(t, s.Commit())

		td := &TaskDuplicate{TaskID: task.ID}
		require.NoError(t, td.Create(s, u))
		require.NoError(t, s.Commit())
		require.NotNil(t, td.Task)
		assert.Equal(t, "FREQ=DAILY;COUNT=3", td.Task.RepeatRule)
	})
}

func TestTask_isRepeating_RepeatRule(t *testing.T) {
	assert.True(t, (&Task{RepeatRule: "FREQ=DAILY"}).isRepeating())
	assert.True(t, (&Task{RepeatAfter: 3600}).isRepeating())
	assert.True(t, (&Task{RepeatMode: TaskRepeatModeMonth}).isRepeating())
	assert.False(t, (&Task{}).isRepeating())
}

// TestUpdateDone_RepeatRule pins the completion wiring (P4, design 4.1):
// updateDone selects the RRULE engine when repeat_rule is set; the rule
// supersedes the legacy fields. The engine is pinned by pkg/recurrence;
// these tests pin anchor choice, catch-up, exhaustion, delta-shifts,
// precedence and the defensive paths (whole-second anchors, any wall clock).
func TestUpdateDone_RepeatRule(t *testing.T) {
	t.Run("mode 0 advances the due date per the rule, catching up over a stale due date", func(t *testing.T) {
		// Due 48h ago with a daily rule: the walk skips at-or-before now and
		// lands on the first future one, +72h past the due date. Whole-second
		// anchor: the engine truncates sub-second occurrences (pinned by
		// pkg/recurrence), so a fractioned anchor would shift every expectation.
		due := time.Now().Truncate(time.Second).Add(-48 * time.Hour)
		oldTask := &Task{Done: false, RepeatRule: "FREQ=DAILY", DueDate: due}
		newTask := &Task{Done: true, DueDate: due}
		updateDone(oldTask, newTask)

		assert.False(t, newTask.Done, "a live rule re-opens the task")
		assert.NotEqual(t, time.Time{}, newTask.DoneAt)
		assert.True(t, newTask.DueDate.Equal(due.Add(72*time.Hour)), "next occurrence = due + 3 days, got %v", newTask.DueDate)
	})

	t.Run("delta-shifts reminders and start/end by the due date delta", func(t *testing.T) {
		// Whole-second anchor: the engine truncates sub-second occurrences.
		due := time.Now().Truncate(time.Second).Add(-48 * time.Hour)
		oldTask := &Task{
			Done:       false,
			RepeatRule: "FREQ=DAILY",
			DueDate:    due,
			StartDate:  due.Add(-24 * time.Hour),
			EndDate:    due.Add(12 * time.Hour),
			Reminders: []*TaskReminder{
				{Reminder: due.Add(-1 * time.Hour)},
				{Reminder: due.Add(2 * time.Hour)},
			},
		}
		newTask := &Task{Done: true, DueDate: due}
		updateDone(oldTask, newTask)

		require.True(t, newTask.DueDate.Equal(due.Add(72*time.Hour)), "got %v", newTask.DueDate)
		require.Len(t, newTask.Reminders, 2)
		// Reminders keep their offset from the due date: -1h and +2h around
		// the new due date (due + 72h).
		assert.True(t, newTask.Reminders[0].Reminder.Equal(due.Add(71*time.Hour)), "got %v", newTask.Reminders[0].Reminder)
		assert.True(t, newTask.Reminders[1].Reminder.Equal(due.Add(74*time.Hour)), "got %v", newTask.Reminders[1].Reminder)
		// Start/end keep their span (36h), shifted by the same delta.
		assert.True(t, newTask.StartDate.Equal(due.Add(48*time.Hour)), "got %v", newTask.StartDate)
		assert.True(t, newTask.EndDate.Equal(due.Add(84*time.Hour)), "got %v", newTask.EndDate)
	})

	t.Run("mode 2 anchors at now instead of the due date", func(t *testing.T) {
		before := time.Now()
		oldTask := &Task{
			Done:       false,
			RepeatRule: "FREQ=DAILY",
			RepeatMode: TaskRepeatModeFromCurrentDate,
			DueDate:    before.Add(-30 * 24 * time.Hour), // irrelevant: mode 2 anchors at now
		}
		newTask := &Task{Done: true}
		updateDone(oldTask, newTask)

		assert.False(t, newTask.Done)
		// Anchor = the helper's now: first daily occurrence after it is
		// now+24h; a minute of slack covers the helper-vs-test now difference.
		assert.True(t, newTask.DueDate.After(before.Add(24*time.Hour-time.Minute)), "got %v", newTask.DueDate)
		assert.True(t, newTask.DueDate.Before(before.Add(24*time.Hour+time.Minute)), "got %v", newTask.DueDate)
	})

	t.Run("an exhausted rule keeps the task done", func(t *testing.T) {
		// Due 72h ago with three dailies (COUNT counts the DTSTART occurrence):
		// every occurrence is at or before now, the rule runs out - the task
		// stays done, no date mutation.
		due := time.Now().Truncate(time.Second).Add(-72 * time.Hour)
		oldTask := &Task{Done: false, RepeatRule: "FREQ=DAILY;COUNT=3", DueDate: due}
		newTask := &Task{Done: true, DueDate: due}
		updateDone(oldTask, newTask)

		assert.True(t, newTask.Done, "an exhausted rule finally completes the task")
		assert.NotEqual(t, time.Time{}, newTask.DoneAt)
		assert.True(t, newTask.DueDate.Equal(due), "no date mutation when exhausted")
	})

	t.Run("the rule supersedes a leftover legacy interval", func(t *testing.T) {
		// Design 3.2: repeat_after + rule is allowed but the rule wins: the
		// daily rule lands +72h out; the legacy 1h interval would land ~+49h.
		due := time.Now().Truncate(time.Second).Add(-48 * time.Hour)
		oldTask := &Task{Done: false, RepeatRule: "FREQ=DAILY", RepeatAfter: 3600, DueDate: due}
		newTask := &Task{Done: true, DueDate: due}
		updateDone(oldTask, newTask)

		assert.True(t, newTask.DueDate.Equal(due.Add(72*time.Hour)), "daily rule wins over the 1h legacy interval, got %v", newTask.DueDate)
	})

	t.Run("an invalid stored rule keeps the task done", func(t *testing.T) {
		// Write-time validation rejects this rule; only a direct database
		// edit could store it. The wiring logs and declines to guess.
		due := time.Now().Truncate(time.Second).Add(-48 * time.Hour)
		oldTask := &Task{Done: false, RepeatRule: "FREQ=BIWEEKLY", DueDate: due}
		newTask := &Task{Done: true, DueDate: due}
		updateDone(oldTask, newTask)

		assert.True(t, newTask.Done)
		assert.True(t, newTask.DueDate.Equal(due))
	})

	t.Run("a due-date-less mode-0 rule task advances its travelling dates (Fix B)", func(t *testing.T) {
		// Alex's prod shapes: mode 0, no due date, start_date set (the
		// executor cycle clock). Completing minutes after the start advances
		// start_date exactly one full interval, strictly future (R3 Fix B, R1 D7).
		now := time.Now()
		start := now.Add(-10 * time.Minute)
		oldTask := &Task{
			Done:       false,
			RepeatRule: "FREQ=DAILY",
			StartDate:  start,
			EndDate:    start.Add(2 * time.Hour),
			Reminders:  []*TaskReminder{{Reminder: start.Add(-1 * time.Hour)}},
		}
		newTask := &Task{Done: true}
		updateDone(oldTask, newTask)

		assert.False(t, newTask.Done)
		assert.True(t, newTask.DueDate.IsZero(), "no due date appears from nowhere")
		// delta = next-now with next = trunc(now)+24h -> delta in
		// (24h-1s, 24h]; the shifted dates land within that bound.
		assert.True(t, newTask.StartDate.After(start.Add(24*time.Hour-time.Second)), "got %v", newTask.StartDate)
		assert.False(t, newTask.StartDate.After(start.Add(24*time.Hour)), "got %v", newTask.StartDate)
		assert.True(t, newTask.StartDate.After(now), "the cycle clock must advance strictly future, got %v", newTask.StartDate)
		// End keeps its span (2h after start); the reminder keeps its
		// offset, shifted by the same delta.
		assert.Equal(t, 2*time.Hour, newTask.EndDate.Sub(newTask.StartDate), "got %v", newTask.EndDate)
		assert.True(t, newTask.Reminders[0].Reminder.After(start.Add(-1*time.Hour).Add(24*time.Hour-time.Second)), "got %v", newTask.Reminders[0].Reminder)
		assert.False(t, newTask.Reminders[0].Reminder.After(start.Add(-1*time.Hour).Add(24*time.Hour)), "got %v", newTask.Reminders[0].Reminder)
	})

	t.Run("a due-date-less mode-2 rule task re-anchors start absolutely (D7 refinement)", func(t *testing.T) {
		// Legacy setTaskDatesFromCurrentDateRepeat no-due re-anchors start
		// to now+interval absolutely (exact parity: start := next, end keeps
		// its offset from start; R1 D7).
		start := time.Now().Add(-3 * 24 * time.Hour) // far past: mode 0 would delta-shift, mode 2 re-anchors
		end := start.Add(2 * time.Hour)
		oldTask := &Task{
			Done:       false,
			RepeatRule: "FREQ=DAILY",
			RepeatMode: TaskRepeatModeFromCurrentDate,
			StartDate:  start,
			EndDate:    end,
		}
		newTask := &Task{Done: true}
		updateDone(oldTask, newTask)

		assert.False(t, newTask.Done)
		before := time.Now()
		// start := next = trunc(now')+24h for the helper's now' (a hair
		// after the test's now): within a minute of now+24h.
		assert.True(t, newTask.StartDate.After(before.Add(24*time.Hour-time.Minute)), "got %v", newTask.StartDate)
		assert.False(t, newTask.StartDate.After(before.Add(24*time.Hour+time.Minute)), "got %v", newTask.StartDate)
		// End keeps its 2h offset from the new start (shiftTime semantics).
		assert.Equal(t, newTask.EndDate.Sub(newTask.StartDate), end.Sub(start), "got %v", newTask.EndDate)
	})

	t.Run("a due-date-less rule task with no travelling dates still re-opens", func(t *testing.T) {
		oldTask := &Task{Done: false, RepeatRule: "FREQ=DAILY"}
		newTask := &Task{Done: true}
		updateDone(oldTask, newTask)

		assert.False(t, newTask.Done)
		assert.True(t, newTask.DueDate.IsZero())
		assert.True(t, newTask.StartDate.IsZero())
		assert.True(t, newTask.EndDate.IsZero())
	})

	t.Run("a re-opened rule task starts with a fresh checklist", func(t *testing.T) {
		due := time.Now().Truncate(time.Second).Add(-48 * time.Hour)
		description := `<p data-checked="true">done item</p>`
		oldTask := &Task{Done: false, RepeatRule: "FREQ=DAILY", DueDate: due, Description: description}
		newTask := &Task{Done: true, DueDate: due, Description: description}
		updateDone(oldTask, newTask)

		assert.False(t, newTask.Done)
		assert.NotContains(t, newTask.Description, `data-checked="true"`)
	})
}

func TestErrInvalidTaskRepeatRule(t *testing.T) {
	err := ErrInvalidTaskRepeatRule{Rule: "FREQ=WEEKLY;BYMONTHDAY=15", Reason: "BYMONTHDAY=15 cannot be used with FREQ=WEEKLY"}
	assert.True(t, IsErrInvalidTaskRepeatRule(err))
	assert.False(t, IsErrInvalidTaskRepeatRule(ErrTaskCannotBeEmpty{}))
	httpErr := err.HTTPError()
	assert.Equal(t, 400, httpErr.HTTPCode)
	assert.Equal(t, ErrCodeInvalidTaskRepeatRule, httpErr.Code)
	assert.Contains(t, httpErr.Message, "BYMONTHDAY=15 cannot be used with FREQ=WEEKLY")
}
