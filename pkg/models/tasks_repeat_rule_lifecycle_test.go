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

// createRepeatRuleTask creates a task carrying rule with the given due date
// and repeat mode, committed to the fixture database. Shared harness for the
// repeat-rule lifecycle and sub-daily lifecycle/exhaustion tests.
func createRepeatRuleTask(t *testing.T, s *xorm.Session, u *user.User, title, rule string, due time.Time, mode TaskRepeatMode) int64 {
	t.Helper()
	task := &Task{Title: title, ProjectID: 1, RepeatRule: rule, DueDate: due, RepeatMode: mode}
	require.NoError(t, task.Create(s, u))
	require.NoError(t, s.Commit())
	return task.ID
}

// markRepeatRuleTaskDone flips exactly the done field, mirroring the API's
// PATCH {"done": true}: updateDone re-schedules the task and the re-add block
// in updateSingleTaskInViews persists the rewritten dates.
func markRepeatRuleTaskDone(t *testing.T, s *xorm.Session, u *user.User, taskID int64) {
	t.Helper()
	updates := &Task{ID: taskID, Done: true}
	_, err := updateTasks(s, u, updates, []int64{taskID}, []string{"done"})
	require.NoError(t, err)
	require.NoError(t, s.Commit())
}

// loadRepeatRuleTask reloads the task from storage.
func loadRepeatRuleTask(t *testing.T, s *xorm.Session, u *user.User, taskID int64) *Task {
	t.Helper()
	task := &Task{ID: taskID}
	require.NoError(t, task.ReadOne(s, u))
	return task
}

// TestTaskRepeatRule_Lifecycle runs the full RRULE recurrence lifecycle through
// the model layer and the database: create a task carrying repeat_rule, mark it
// done through the same updateTasks path the API handler uses for a
// {"done": true} PATCH, reload, and assert the task re-opened at the next
// occurrence. The shape rows mirror the pkg/recurrence P3 corpus (month-end
// skip, last day across a leap year, quarterly, weekly MO/WE/FR, fixed-day
// anchoring) one layer up, where the rule survives the DB round trip and
// updateDone's date bookkeeping. Wall-clock robustness: every due date is
// computed from time.Now() at test time (second-exact - the engine truncates
// anchors and occurrences), so the expectations are literal calendar
// arithmetic that hold whenever the suite runs.
func TestTaskRepeatRule_Lifecycle(t *testing.T) {
	u := &user.User{ID: 1, Username: "user1"}

	// futureMonthAnchor: the 15th of a month at least 30 days out, 12:00 UTC.
	futureMonthAnchor := func() time.Time {
		future := time.Now().AddDate(0, 0, 30).UTC()
		return time.Date(future.Year(), future.Month(), 15, 12, 0, 0, 0, time.UTC)
	}

	// lifecycleCases: shape-cycle rows; want(anchor, cycle) is the due date
	// after `cycle` completions. Every anchor is future-anchored except the
	// daily catch-up row.
	lifecycleCases := []struct {
		name   string
		rule   string
		anchor func() time.Time
		want   func(anchor time.Time, cycle int) time.Time
	}{
		// Due 48h ago: the first completion walks past every at-or-before-now
		// occurrence and re-opens at due+72h; later completions step one day.
		{"a daily task cycles through three completions, catching up on the first", "FREQ=DAILY",
			func() time.Time { return time.Now().Truncate(time.Second).Add(-48 * time.Hour) },
			func(due time.Time, cycle int) time.Time { return due.Add(time.Duration(48+24*cycle) * time.Hour) },
		},
		// First Monday 09:00 UTC at least 25h out, so every completion sees a
		// future anchor. P3 chain weekly-mo-we-fr: Mon -> Wed -> Fri -> Mon.
		{"a weekly MO,WE,FR task walks the P3 corpus chain through completions", "FREQ=WEEKLY;BYDAY=MO,WE,FR",
			func() time.Time { return nextUTCWeekday(time.Now().Add(25*time.Hour), time.Monday, 9) },
			func(a time.Time, cycle int) time.Time {
				return a.Add(time.Duration([]int{48, 96, 168}[cycle-1]) * time.Hour)
			},
		},
		// The 15th exists in every month: each completion steps exactly one month.
		{"a monthly fixed-day rule anchors on the stored day like the P3 corpus", "FREQ=MONTHLY;BYMONTHDAY=15",
			futureMonthAnchor,
			func(a time.Time, cycle int) time.Time { return a.AddDate(0, cycle, 0) },
		},
		// The next 31st at least 25 days out: short months drop out of the
		// chain entirely (RFC 5545 skip semantics, P3 month-end-31st rows).
		{"a month-end 31st rule skips short months like the P3 corpus", "FREQ=MONTHLY;BYMONTHDAY=31",
			func() time.Time { return nextMonthDay31(time.Now().AddDate(0, 0, 25)) },
			func(a time.Time, cycle int) time.Time {
				for i := 0; i < cycle; i++ {
					a = nextMonthWithDay(a, 31)
				}
				return a
			},
		},
		// Dec 31 of the year before the first leap Feb 29 (at least 60 days
		// out): BYMONTHDAY=-1 chain Dec 31 -> Jan 31 -> Feb 29 -> Mar 31.
		{"a last-day rule lands on Feb 29 across a leap year like the P3 corpus", "FREQ=MONTHLY;BYMONTHDAY=-1",
			func() time.Time {
				return lastDayOfMonth(nextLeapFeb29(time.Now().AddDate(0, 0, 60)).Year()-1, time.December)
			},
			func(a time.Time, cycle int) time.Time {
				y := a.Year() + 1
				switch cycle {
				case 1:
					return lastDayOfMonth(y, time.January)
				case 2:
					return time.Date(y, time.February, 29, 12, 0, 0, 0, time.UTC)
				default:
					return lastDayOfMonth(y, time.March)
				}
			},
		},
		// Chains +3 months per occurrence, including across a year boundary.
		{"a quarterly rule chains month-plus-three steps", "FREQ=MONTHLY;INTERVAL=3",
			futureMonthAnchor,
			func(a time.Time, cycle int) time.Time { return a.AddDate(0, 3*cycle, 0) },
		},
	}
	for _, tc := range lifecycleCases {
		t.Run(tc.name, func(t *testing.T) {
			db.LoadAndAssertFixtures(t)
			s := db.NewSession()
			defer s.Close()

			anchor := tc.anchor()
			id := createRepeatRuleTask(t, s, u, "rrule lifecycle", tc.rule, anchor, TaskRepeatModeDefault)

			for cycle := 1; cycle <= 3; cycle++ {
				markRepeatRuleTaskDone(t, s, u, id)
				task := loadRepeatRuleTask(t, s, u, id)
				assert.False(t, task.Done, "a live rule re-opens the task")
				assert.NotEqual(t, time.Time{}, task.DoneAt, "the completion is recorded")
				assert.Equal(t, tc.rule, task.RepeatRule, "the rule survives the completion round trip")
				want := tc.want(anchor, cycle)
				assert.True(t, task.DueDate.Equal(want), "cycle %d landed on %v, got %v", cycle, want, task.DueDate)
			}
		})
	}

	t.Run("a UNTIL-bounded rule re-opens once and then finally completes", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		// Due 12h ago, daily bounded by an absolute UNTIL 42h past the due
		// date: occurrences {due, due+24h} (due+48h passes UNTIL). The first
		// completion re-opens at due+24h; the second finds the rule ran out
		// (the anchor occurrence is at-or-before the anchor, the next passes
		// UNTIL): done with no date mutation.
		due := time.Now().Truncate(time.Second).Add(-12 * time.Hour)
		until := due.Add(42 * time.Hour).UTC().Format("20060102T150405Z")
		rule := "FREQ=DAILY;UNTIL=" + until
		id := createRepeatRuleTask(t, s, u, "rrule lifecycle", rule, due, TaskRepeatModeDefault)

		markRepeatRuleTaskDone(t, s, u, id)
		task := loadRepeatRuleTask(t, s, u, id)
		assert.False(t, task.Done, "due+24h is still ahead and within UNTIL")
		assert.True(t, task.DueDate.Equal(due.Add(24*time.Hour)), "re-opened at due+24h, got %v", task.DueDate)

		markRepeatRuleTaskDone(t, s, u, id)
		task = loadRepeatRuleTask(t, s, u, id)
		assert.True(t, task.Done, "an exhausted rule finally completes the task")
		assert.NotEqual(t, time.Time{}, task.DoneAt)
		assert.True(t, task.DueDate.Equal(due.Add(24*time.Hour)), "no date mutation when exhausted, got %v", task.DueDate)
		assert.Equal(t, rule, task.RepeatRule)
	})

	t.Run("a mode 2 rule anchors at completion time, not at the stale due date", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		// Due 30 days ago, mode 2: the anchor is the completion moment, so
		// the task re-opens at ~now+24h instead of chaining from the stale
		// due date (P4 pins the same contract at the pure-helper layer; the
		// minute of slack covers the helper-vs-test now difference).
		due := time.Now().Truncate(time.Second).Add(-30 * 24 * time.Hour)
		before := time.Now()
		id := createRepeatRuleTask(t, s, u, "rrule lifecycle", "FREQ=DAILY", due, TaskRepeatModeFromCurrentDate)

		markRepeatRuleTaskDone(t, s, u, id)
		task := loadRepeatRuleTask(t, s, u, id)
		assert.False(t, task.Done)
		assert.True(t, task.DueDate.After(before.Add(24*time.Hour-time.Minute)), "got %v", task.DueDate)
		assert.True(t, task.DueDate.Before(before.Add(24*time.Hour+time.Minute)), "got %v", task.DueDate)
	})
}

// nextUTCWeekday returns the first day at or after `from` whose UTC weekday is
// target, at `hour`:00 UTC (future-anchored due dates stay literal calendar arithmetic).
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
// `from`'s hour and minute UTC - plain calendar arithmetic, independent of any
// recurrence library, pinning the P3 month-end SKIP semantics without circularity.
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
