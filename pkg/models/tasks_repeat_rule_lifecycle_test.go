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
	"testing"
	"time"

	"code.vikunja.io/api/pkg/db"
	"code.vikunja.io/api/pkg/user"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"xorm.io/xorm"
)

// TestTaskRepeatRule_Lifecycle runs the full RRULE recurrence lifecycle through
// the model layer and the database: create a task carrying repeat_rule, mark it
// done through the same updateTasks path the API handler uses for a
// {"done": true} PATCH (caller field list ["done"], everything else backfilled
// from storage), reload, and assert the task re-opened at the next occurrence.
// Several completions in a row pin the multi-cycle contract; the edge-date rows
// mirror the pkg/recurrence P3 corpus (month-end skip, last day across a leap
// year, quarterly, weekly MO/WE/FR, fixed-day anchoring) one layer up, where
// the rule survives the DB round trip and updateDone's date bookkeeping.
//
// Wall-clock robustness: every due date is computed from time.Now() at test
// time. A future-anchored task re-opens exactly one occurrence per completion
// (the early-completion contract pinned by pkg/recurrence), and a past-anchored
// one catches up to the first future occurrence, so the expectations below are
// literal calendar arithmetic that hold whenever the suite runs. The engine
// truncates anchors and occurrences to whole seconds (pinned by pkg/recurrence),
// so anchors here are second-exact.
func TestTaskRepeatRule_Lifecycle(t *testing.T) {
	u := &user.User{ID: 1, Username: "user1"}

	// createRuleTask creates a task carrying rule with the given due date and
	// repeat mode, committed to the fixture database.
	createRuleTask := func(t *testing.T, s *xorm.Session, rule string, due time.Time, mode TaskRepeatMode) int64 {
		t.Helper()
		task := &Task{
			Title:      "rrule lifecycle",
			ProjectID:  1,
			RepeatRule: rule,
			DueDate:    due,
			RepeatMode: mode,
		}
		require.NoError(t, task.Create(s, u))
		require.NoError(t, s.Commit())
		return task.ID
	}

	// markDone flips exactly the done field, mirroring the API's PATCH
	// {"done": true}: updateDone re-schedules the task and the re-add block in
	// updateSingleTaskInViews persists the rewritten dates.
	markDone := func(t *testing.T, s *xorm.Session, taskID int64) {
		t.Helper()
		updates := &Task{ID: taskID, Done: true}
		_, err := updateTasks(s, u, updates, []int64{taskID}, []string{"done"})
		require.NoError(t, err)
		require.NoError(t, s.Commit())
	}

	loadTask := func(t *testing.T, s *xorm.Session, taskID int64) *Task {
		t.Helper()
		task := &Task{ID: taskID}
		require.NoError(t, task.ReadOne(s, u))
		return task
	}

	t.Run("a daily task cycles through three completions, catching up on the first", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		// Due 48h ago: occurrences at -24h, now and +24h relative to the due
		// date. The first completion walks past every at-or-before-now
		// occurrence and re-opens at due+72h (24h ahead of now). Each later
		// completion sees a future anchor and advances exactly one occurrence.
		due := time.Now().Truncate(time.Second).Add(-48 * time.Hour)
		id := createRuleTask(t, s, "FREQ=DAILY", due, TaskRepeatModeDefault)

		markDone(t, s, id)
		task := loadTask(t, s, id)
		assert.False(t, task.Done, "a live rule re-opens the task")
		assert.NotEqual(t, time.Time{}, task.DoneAt, "the completion is recorded")
		assert.True(t, task.DueDate.Equal(due.Add(72*time.Hour)), "cycle 1 landed on due+72h, got %v", task.DueDate)
		assert.Equal(t, "FREQ=DAILY", task.RepeatRule, "the rule survives the completion round trip")

		markDone(t, s, id)
		task = loadTask(t, s, id)
		assert.False(t, task.Done)
		assert.True(t, task.DueDate.Equal(due.Add(96*time.Hour)), "cycle 2 landed on due+96h, got %v", task.DueDate)

		markDone(t, s, id)
		task = loadTask(t, s, id)
		assert.False(t, task.Done)
		assert.True(t, task.DueDate.Equal(due.Add(120*time.Hour)), "cycle 3 landed on due+120h, got %v", task.DueDate)
	})

	t.Run("a weekly MO,WE,FR task walks the P3 corpus chain through completions", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		// Anchor: the first Monday 09:00 UTC at least 25h out, so every
		// completion sees a future anchor and advances exactly one occurrence.
		// The P3 corpus chain weekly-mo-we-fr is Mon -> Wed -> Fri -> next Mon.
		anchor := nextUTCWeekday(time.Now().Add(25*time.Hour), time.Monday, 9)
		id := createRuleTask(t, s, "FREQ=WEEKLY;BYDAY=MO,WE,FR", anchor, TaskRepeatModeDefault)

		markDone(t, s, id)
		task := loadTask(t, s, id)
		assert.False(t, task.Done)
		assert.True(t, task.DueDate.Equal(anchor.AddDate(0, 0, 2)), "Mon -> Wed, got %v", task.DueDate)

		markDone(t, s, id)
		task = loadTask(t, s, id)
		assert.True(t, task.DueDate.Equal(anchor.AddDate(0, 0, 4)), "Wed -> Fri, got %v", task.DueDate)

		markDone(t, s, id)
		task = loadTask(t, s, id)
		assert.True(t, task.DueDate.Equal(anchor.AddDate(0, 0, 7)), "Fri -> next Mon, got %v", task.DueDate)
	})

	t.Run("a monthly fixed-day rule anchors on the stored day like the P3 corpus", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		// Anchor: the 15th of a month at least 30 days out, 12:00 UTC. The 15th
		// exists in every month, so each completion steps exactly one month
		// (AddDate never clamps here).
		future := time.Now().AddDate(0, 0, 30).UTC()
		anchor := time.Date(future.Year(), future.Month(), 15, 12, 0, 0, 0, time.UTC)
		id := createRuleTask(t, s, "FREQ=MONTHLY;BYMONTHDAY=15", anchor, TaskRepeatModeDefault)

		for cycle := 1; cycle <= 3; cycle++ {
			markDone(t, s, id)
			task := loadTask(t, s, id)
			assert.False(t, task.Done)
			want := anchor.AddDate(0, cycle, 0)
			assert.True(t, task.DueDate.Equal(want), "cycle %d landed on %v, got %v", cycle, want, task.DueDate)
		}
	})

	t.Run("a month-end 31st rule skips short months like the P3 corpus", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		// Anchor: the next 31st at least 25 days out, 12:00 UTC. RFC 5545 skip
		// semantics (design 4.2): February, April, June, September and November
		// drop out of the chain entirely - the P3 month-end-31st rows.
		anchor := nextMonthDay31(time.Now().AddDate(0, 0, 25))
		id := createRuleTask(t, s, "FREQ=MONTHLY;BYMONTHDAY=31", anchor, TaskRepeatModeDefault)

		want1 := nextMonthWithDay(anchor, 31)
		want2 := nextMonthWithDay(want1, 31)
		want3 := nextMonthWithDay(want2, 31)

		markDone(t, s, id)
		task := loadTask(t, s, id)
		assert.True(t, task.DueDate.Equal(want1), "cycle 1 landed on %v, got %v", want1, task.DueDate)

		markDone(t, s, id)
		task = loadTask(t, s, id)
		assert.True(t, task.DueDate.Equal(want2), "cycle 2 landed on %v, got %v", want2, task.DueDate)

		markDone(t, s, id)
		task = loadTask(t, s, id)
		assert.True(t, task.DueDate.Equal(want3), "cycle 3 landed on %v, got %v", want3, task.DueDate)
	})

	t.Run("a last-day rule lands on Feb 29 across a leap year like the P3 corpus", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		// Anchor: Dec 31 of the year before the first leap Feb 29 at least 60
		// days out, 12:00 UTC. BYMONTHDAY=-1 chain: Dec 31 -> Jan 31 -> Feb 29
		// -> Mar 31 (the P3 last-day-leap rows). anchor+60d == Feb 29 exactly,
		// so the anchor is never in the past no matter when the suite runs.
		feb29 := nextLeapFeb29(time.Now().AddDate(0, 0, 60))
		anchor := lastDayOfMonth(feb29.Year()-1, time.December)
		id := createRuleTask(t, s, "FREQ=MONTHLY;BYMONTHDAY=-1", anchor, TaskRepeatModeDefault)

		jan31 := lastDayOfMonth(feb29.Year(), time.January)
		mar31 := lastDayOfMonth(feb29.Year(), time.March)

		markDone(t, s, id)
		task := loadTask(t, s, id)
		assert.True(t, task.DueDate.Equal(jan31), "cycle 1 landed on Jan 31 (%v), got %v", jan31, task.DueDate)

		markDone(t, s, id)
		task = loadTask(t, s, id)
		assert.True(t, task.DueDate.Equal(feb29), "cycle 2 landed on Feb 29 (%v), got %v", feb29, task.DueDate)

		markDone(t, s, id)
		task = loadTask(t, s, id)
		assert.True(t, task.DueDate.Equal(mar31), "cycle 3 landed on Mar 31 (%v), got %v", mar31, task.DueDate)
	})

	t.Run("a quarterly rule chains month-plus-three steps", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		// Anchor: the 15th of a month at least 30 days out. The P3 quarterly
		// corpus chains +3 months per occurrence, including across a year
		// boundary; AddDate on a the 15th never clamps.
		future := time.Now().AddDate(0, 0, 30).UTC()
		anchor := time.Date(future.Year(), future.Month(), 15, 12, 0, 0, 0, time.UTC)
		id := createRuleTask(t, s, "FREQ=MONTHLY;INTERVAL=3", anchor, TaskRepeatModeDefault)

		for cycle := 1; cycle <= 3; cycle++ {
			markDone(t, s, id)
			task := loadTask(t, s, id)
			assert.False(t, task.Done)
			want := anchor.AddDate(0, 3*cycle, 0)
			assert.True(t, task.DueDate.Equal(want), "cycle %d landed on %v, got %v", cycle, want, task.DueDate)
		}
	})

	t.Run("a UNTIL-bounded rule re-opens once and then finally completes", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		// Due 12h ago with a daily rule bounded by an absolute UNTIL 30h ahead
		// of now: the occurrence set is {due, due+24h} (due+48h passes UNTIL).
		// UNTIL is absolute - unlike COUNT, which re-anchors with DTSTART on
		// every completion - so the first completion re-opens at due+24h (still
		// ahead) and the second finds the rule ran out (the anchor occurrence is
		// at-or-before the anchor, the next one passes UNTIL): the task stays
		// done with no date mutation.
		due := time.Now().Truncate(time.Second).Add(-12 * time.Hour)
		until := due.Add(42 * time.Hour).UTC().Format("20060102T150405Z")
		rule := "FREQ=DAILY;UNTIL=" + until
		id := createRuleTask(t, s, rule, due, TaskRepeatModeDefault)

		markDone(t, s, id)
		task := loadTask(t, s, id)
		assert.False(t, task.Done, "due+24h is still ahead and within UNTIL")
		assert.True(t, task.DueDate.Equal(due.Add(24*time.Hour)), "re-opened at due+24h, got %v", task.DueDate)

		markDone(t, s, id)
		task = loadTask(t, s, id)
		assert.True(t, task.Done, "an exhausted rule finally completes the task")
		assert.NotEqual(t, time.Time{}, task.DoneAt)
		assert.True(t, task.DueDate.Equal(due.Add(24*time.Hour)), "no date mutation when exhausted, got %v", task.DueDate)
		assert.Equal(t, rule, task.RepeatRule)
	})

	t.Run("a mode 2 rule anchors at completion time, not at the stale due date", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		// Due 30 days ago with a daily rule in mode 2: the anchor is the
		// completion moment, so the task re-opens at ~now+24h instead of
		// chaining from the stale due date. The test's now is a hair earlier
		// than the helper's, hence the minute of slack (P4 pins the same
		// contract at the pure-helper layer).
		due := time.Now().Truncate(time.Second).Add(-30 * 24 * time.Hour)
		before := time.Now()
		id := createRuleTask(t, s, "FREQ=DAILY", due, TaskRepeatModeFromCurrentDate)

		markDone(t, s, id)
		task := loadTask(t, s, id)
		assert.False(t, task.Done)
		assert.True(t, task.DueDate.After(before.Add(24*time.Hour-time.Minute)), "got %v", task.DueDate)
		assert.True(t, task.DueDate.Before(before.Add(24*time.Hour+time.Minute)), "got %v", task.DueDate)
	})
}

// nextUTCWeekday returns the first day at or after `from` whose UTC weekday is
// target, at `hour`:00 UTC. Building future-anchored due dates with it keeps
// the lifecycle expectations literal calendar arithmetic.
func nextUTCWeekday(from time.Time, target time.Weekday, hour int) time.Time {
	d := time.Date(from.UTC().Year(), from.UTC().Month(), from.UTC().Day(), hour, 0, 0, 0, time.UTC)
	for d.Weekday() != target || !d.After(from) {
		d = d.AddDate(0, 0, 1)
	}
	return d
}

// nextMonthDay31 returns the first 31st strictly after `from`, 12:00 UTC.
func nextMonthDay31(from time.Time) time.Time {
	y, m := from.Year(), int(from.Month())
	for i := 0; i <= 14; i++ {
		total := (m - 1) + i
		year, month := y+total/12, time.Month(total%12+1)
		if daysInMonth(year, int(month)) == 31 {
			candidate := time.Date(year, month, 31, 12, 0, 0, 0, time.UTC)
			if candidate.After(from) {
				return candidate
			}
		}
	}
	panic("unreachable: any 15-month window contains a 31st")
}

// nextMonthWithDay returns the first `day` of a month strictly after `from`'s
// month that actually has that many days (31 skips Feb/Apr/Jun/Sep/Nov), at
// `from`'s hour and minute UTC. Plain calendar arithmetic independent of any
// recurrence library, so it pins the P3 month-end SKIP semantics without being
// circular.
func nextMonthWithDay(from time.Time, day int) time.Time {
	y, m := from.Year(), int(from.Month())
	for i := 1; i <= 14; i++ {
		total := (m - 1) + i
		year, month := y+total/12, time.Month(total%12+1)
		if daysInMonth(year, int(month)) >= day {
			return time.Date(year, month, day, from.Hour(), from.Minute(), 0, 0, time.UTC)
		}
	}
	panic("unreachable: any 14-month window contains the day")
}

// nextLeapFeb29 returns the first Feb 29, 12:00 UTC, strictly after `from`.
func nextLeapFeb29(from time.Time) time.Time {
	for year := from.Year(); ; year++ {
		if !isLeapYear(year) {
			continue
		}
		candidate := time.Date(year, time.February, 29, 12, 0, 0, 0, time.UTC)
		if candidate.After(from) {
			return candidate
		}
	}
}

// lastDayOfMonth returns the last day of `month` in `year`, 12:00 UTC.
func lastDayOfMonth(year int, month time.Month) time.Time {
	return time.Date(year, month+1, 0, 12, 0, 0, 0, time.UTC)
}

func isLeapYear(year int) bool {
	return year%4 == 0 && (year%100 != 0 || year%400 == 0)
}

func daysInMonth(year, month int) int {
	return time.Date(year, time.Month(month+1), 0, 0, 0, 0, 0, time.UTC).Day()
}
