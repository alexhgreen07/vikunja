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

	t.Run("create accepts a valid rule and stores it normalized", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		task := &Task{
			Title:      "quarterly review",
			ProjectID:  1,
			RepeatRule: "FREQ=MONTHLY;BYDAY=2MO",
		}
		require.NoError(t, task.Create(s, u))
		require.NoError(t, s.Commit())

		got := &Task{ID: task.ID}
		require.NoError(t, got.ReadOne(s, u))
		assert.Equal(t, "FREQ=MONTHLY;BYDAY=+2MO", got.RepeatRule)
	})

	t.Run("create accepts a rule with repeat_mode 0", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		task := &Task{
			Title:      "anchored at due date",
			ProjectID:  1,
			RepeatRule: "FREQ=WEEKLY;BYDAY=MO",
			RepeatMode: TaskRepeatModeDefault,
		}
		require.NoError(t, task.Create(s, u))
		require.NoError(t, s.Commit())

		got := &Task{ID: task.ID}
		require.NoError(t, got.ReadOne(s, u))
		assert.Equal(t, "FREQ=WEEKLY;BYDAY=MO", got.RepeatRule)
	})

	t.Run("create accepts a rule with repeat_mode 2", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		task := &Task{
			Title:      "anchored at now",
			ProjectID:  1,
			RepeatRule: "FREQ=WEEKLY;BYDAY=MO",
			RepeatMode: TaskRepeatModeFromCurrentDate,
		}
		require.NoError(t, task.Create(s, u))
		require.NoError(t, s.Commit())

		got := &Task{ID: task.ID}
		require.NoError(t, got.ReadOne(s, u))
		assert.Equal(t, "FREQ=WEEKLY;BYDAY=MO", got.RepeatRule)
	})

	t.Run("create rejects repeat_mode 1 combined with a rule", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		task := &Task{
			Title:      "conflict",
			ProjectID:  1,
			RepeatRule: "FREQ=MONTHLY",
			RepeatMode: TaskRepeatModeMonth,
		}
		err := task.Create(s, u)
		require.Error(t, err)
		assert.True(t, IsErrInvalidTaskRepeatRule(err))
	})

	t.Run("create rejects an invalid rule", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		task := &Task{
			Title:      "bad rule",
			ProjectID:  1,
			RepeatRule: "FREQ=HOURLY",
		}
		err := task.Create(s, u)
		require.Error(t, err)
		assert.True(t, IsErrInvalidTaskRepeatRule(err))
	})

	t.Run("create rejects an oversized rule", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		task := &Task{
			Title:      "too long",
			ProjectID:  1,
			RepeatRule: strings.Repeat("FREQ=DAILY;", 100),
		}
		err := task.Create(s, u)
		require.Error(t, err)
		assert.True(t, IsErrInvalidTaskRepeatRule(err))
	})

	t.Run("create leaves legacy tasks on the empty rule", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		task := &Task{
			Title:       "legacy repeating",
			ProjectID:   1,
			RepeatAfter: 3600,
		}
		require.NoError(t, task.Create(s, u))
		require.NoError(t, s.Commit())

		got := &Task{ID: task.ID}
		require.NoError(t, got.ReadOne(s, u))
		assert.Empty(t, got.RepeatRule)
		assert.Equal(t, int64(3600), got.RepeatAfter)
	})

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

	t.Run("update rejects switching a rule task to repeat_mode 1", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		task := &Task{Title: "monthly conflict", ProjectID: 1, RepeatRule: "FREQ=MONTHLY"}
		require.NoError(t, task.Create(s, u))
		require.NoError(t, s.Commit())

		full := &Task{ID: task.ID}
		require.NoError(t, full.ReadOne(s, u))
		full.RepeatMode = TaskRepeatModeMonth
		err := full.Update(s, u)
		require.Error(t, err)
		assert.True(t, IsErrInvalidTaskRepeatRule(err))
	})

	t.Run("bulk update sets repeat_rule through the fields allowlist", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		bt := &BulkTask{
			TaskIDs: []int64{1},
			Fields:  []string{"repeat_rule"},
			Values:  &Task{RepeatRule: "FREQ=WEEKLY;BYDAY=MO"},
		}
		require.NoError(t, bt.Update(s, u))
		require.NoError(t, s.Commit())

		got := &Task{ID: 1}
		require.NoError(t, got.ReadOne(s, u))
		assert.Equal(t, "FREQ=WEEKLY;BYDAY=MO", got.RepeatRule)
	})

	t.Run("bulk update rejects an unknown recurrence field combination", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		// Task 1 fixture has no rule; setting mode 1 together with a rule in
		// one bulk update must be rejected by the combination check.
		bt := &BulkTask{
			TaskIDs: []int64{1},
			Fields:  []string{"repeat_rule", "repeat_mode"},
			Values:  &Task{RepeatRule: "FREQ=MONTHLY", RepeatMode: TaskRepeatModeMonth},
		}
		err := bt.Update(s, u)
		require.Error(t, err)
		assert.True(t, IsErrInvalidTaskRepeatRule(err))
	})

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
// updateDone selects the RRULE engine when repeat_rule is set, and the rule
// supersedes the legacy interval fields. The engine itself is pinned by
// pkg/recurrence/next_test.go; these tests pin anchor choice, catch-up,
// exhaustion, delta-shifts, precedence and the defensive paths. Every
// expectation is whole-day arithmetic relative to time.Now(), so the cases
// hold at any wall-clock second.
func TestUpdateDone_RepeatRule(t *testing.T) {
	t.Run("mode 0 advances the due date per the rule, catching up over a stale due date", func(t *testing.T) {
		// Due 48h ago with a daily rule: occurrences at -24h, now and +24h
		// relative to the due date. The walk skips at-or-before now and
		// lands on the first future one, +72h past the due date. The anchor
		// is truncated to whole seconds: the engine truncates sub-second
		// occurrence times (pinned by pkg/recurrence), so a fractioned
		// anchor would put every exact expectation off by the fraction.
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
		// Anchor = the helper's now; the first daily occurrence strictly
		// after it is now + 24h on that wall clock. The test's now is a hair
		// earlier, so allow a minute of slack on both sides.
		assert.True(t, newTask.DueDate.After(before.Add(24*time.Hour-time.Minute)), "got %v", newTask.DueDate)
		assert.True(t, newTask.DueDate.Before(before.Add(24*time.Hour+time.Minute)), "got %v", newTask.DueDate)
	})

	t.Run("an exhausted rule keeps the task done", func(t *testing.T) {
		// Due 72h ago with three dailies (COUNT counts the DTSTART
		// occurrence): the last one, due+48h, is still 24h in the past, so
		// every occurrence is at or before now and the rule runs out.
		// "The rule ran out, so the task is finally done."
		due := time.Now().Truncate(time.Second).Add(-72 * time.Hour)
		oldTask := &Task{Done: false, RepeatRule: "FREQ=DAILY;COUNT=3", DueDate: due}
		newTask := &Task{Done: true, DueDate: due}
		updateDone(oldTask, newTask)

		assert.True(t, newTask.Done, "an exhausted rule finally completes the task")
		assert.NotEqual(t, time.Time{}, newTask.DoneAt)
		assert.True(t, newTask.DueDate.Equal(due), "no date mutation when exhausted")
	})

	t.Run("the rule supersedes a leftover legacy interval", func(t *testing.T) {
		// Design 3.2: repeat_after + rule is allowed but the rule wins for
		// recurrence. A daily rule lands +72h out; the legacy 1h interval
		// would land ~+49h out.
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
		oldTask := &Task{Done: false, RepeatRule: "FREQ=HOURLY", DueDate: due}
		newTask := &Task{Done: true, DueDate: due}
		updateDone(oldTask, newTask)

		assert.True(t, newTask.Done)
		assert.True(t, newTask.DueDate.Equal(due))
	})

	t.Run("a rule task without a due date re-opens with its dates untouched", func(t *testing.T) {
		reminder := time.Now().Add(-time.Hour)
		oldTask := &Task{
			Done:       false,
			RepeatRule: "FREQ=DAILY",
			Reminders:  []*TaskReminder{{Reminder: reminder}},
		}
		newTask := &Task{Done: true}
		updateDone(oldTask, newTask)

		assert.False(t, newTask.Done)
		assert.True(t, newTask.DueDate.IsZero())
		require.Len(t, newTask.Reminders, 1)
		assert.True(t, newTask.Reminders[0].Reminder.Equal(reminder), "no delta reference, no shift")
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
	err := ErrInvalidTaskRepeatRule{Rule: "FREQ=HOURLY", Reason: "sub-daily rules are not supported"}
	assert.True(t, IsErrInvalidTaskRepeatRule(err))
	assert.False(t, IsErrInvalidTaskRepeatRule(ErrTaskCannotBeEmpty{}))
	httpErr := err.HTTPError()
	assert.Equal(t, 400, httpErr.HTTPCode)
	assert.Equal(t, ErrCodeInvalidTaskRepeatRule, httpErr.Code)
	assert.Contains(t, httpErr.Message, "sub-daily rules are not supported")
}
