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

// TestTaskRepeatRule_SubDailyDSTLifecycle pins the R2 sub-daily contract one
// layer up from the pure engine: a sub-daily rule task completed through the
// model layer (the same updateTasks path the API uses for a {"done": true}
// PATCH) re-opens with the exact absolute-elapsed lattice arithmetic the R2
// design proved for both Toronto 2026 DST transitions. The engine-level goldens
// (pkg/recurrence next_subdaily_test.go) pin the exact instants; these rows pin
// the DB round trip + updateDone bookkeeping on top of them.
//
// Wall-clock robustness: the transition anchors are in the past (both Toronto
// 2026 transitions: spring-forward 2026-03-08T07:00:00Z, fall-back
// 2026-11-01T06:00:00Z), so the first completion catches up to the first
// lattice point strictly after the helper's now. The helper's now and the
// engine's now differ by milliseconds, so the first-completion expectation is
// asserted as a one-step window around the literal first-future lattice point;
// every later completion sees a future anchor and advances exactly one
// occurrence (the early-completion contract), which is asserted exactly.
// INTERVAL-only sub-daily rules take the O(1) closed-form fast path, so the
// multi-month catch-up is exact and cheap (the iteration cap is unreachable).
func TestTaskRepeatRule_SubDailyDSTLifecycle(t *testing.T) {
	u := &user.User{ID: 1, Username: "user1"}

	createRuleTask := func(t *testing.T, s *xorm.Session, rule string, due time.Time, mode TaskRepeatMode) int64 {
		t.Helper()
		task := &Task{
			Title:      "sub-daily DST lifecycle",
			ProjectID:  1,
			RepeatRule: rule,
			DueDate:    due,
			RepeatMode: mode,
		}
		require.NoError(t, task.Create(s, u))
		require.NoError(t, s.Commit())
		return task.ID
	}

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

	// firstLatticeAfter returns the first `due + k*step` (k >= 1) strictly
	// after `now` - the literal catch-up target, plain integer arithmetic.
	firstLatticeAfter := func(due time.Time, step time.Duration, now time.Time) time.Time {
		diff := now.Sub(due)
		require.Positive(t, diff, "test anchors must be in the past")
		steps := diff/step + 1
		return due.Add(steps * step)
	}

	// assertCatchUpCycle completes the task once and pins the R2 contract for
	// the first (catch-up) completion: exact absolute elapsed (the DST
	// contract - UTC arithmetic, no wall-clock adjustment) plus the first-
	// future lattice point within the one-step millisecond-drift window.
	assertCatchUpCycle := func(t *testing.T, s *xorm.Session, id int64, due time.Time, rule string, step time.Duration) *Task {
		t.Helper()
		markDone(t, s, id)
		task := loadTask(t, s, id)
		assert.False(t, task.Done, "a live sub-daily rule re-opens the task")
		assert.NotEqual(t, time.Time{}, task.DoneAt, "the completion is recorded")
		assert.Equal(t, rule, task.RepeatRule, "the rule survives the completion round trip")

		now := time.Now()
		elapsed := task.DueDate.Sub(due)
		assert.Equal(t, time.Duration(0), elapsed%step,
			"absolute-elapsed contract: the due date moved by an exact multiple of the interval across the DST transition, got %v", elapsed)
		want := firstLatticeAfter(due, step, now)
		assert.True(t, !task.DueDate.Before(want) && task.DueDate.Before(want.Add(step)),
			"catch-up landed on the first future lattice point: want [%v, %v), got %v", want, want.Add(step), task.DueDate)
		return task
	}

	t.Run("hourly across the spring-forward transition keeps exact absolute elapsed", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		// 06:30 UTC on 2026-03-08 = 01:30 EST, 30 minutes before the
		// 07:00 UTC transition (02:00 EST -> 03:00 EDT). The catch-up walk
		// crosses the gap; the lattice stays pure UTC arithmetic.
		due := time.Date(2026, 3, 8, 6, 30, 0, 0, time.UTC)
		id := createRuleTask(t, s, "FREQ=HOURLY", due, TaskRepeatModeDefault)

		task := assertCatchUpCycle(t, s, id, due, "FREQ=HOURLY", time.Hour)

		// Later completions see a future anchor: exactly one occurrence each.
		for cycle := 2; cycle <= 3; cycle++ {
			markDone(t, s, id)
			next := loadTask(t, s, id)
			assert.False(t, next.Done)
			assert.True(t, next.DueDate.Equal(task.DueDate.Add(time.Hour)),
				"cycle %d advanced exactly one hour, got %v", cycle, next.DueDate)
			task = next
		}
	})

	t.Run("minutely across the spring-forward gap edge keeps exact absolute elapsed", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		// 30 seconds before the 07:00 UTC gap: the 07:00:00-07:59:59 wall
		// hours do not exist in Toronto, but the UTC lattice does not care.
		due := time.Date(2026, 3, 8, 6, 59, 30, 0, time.UTC)
		id := createRuleTask(t, s, "FREQ=MINUTELY", due, TaskRepeatModeDefault)

		task := assertCatchUpCycle(t, s, id, due, "FREQ=MINUTELY", time.Minute)
		markDone(t, s, id)
		next := loadTask(t, s, id)
		assert.True(t, next.DueDate.Equal(task.DueDate.Add(time.Minute)),
			"cycle 2 advanced exactly one minute, got %v", next.DueDate)
	})

	t.Run("hourly across the fall-back fold keeps exact absolute elapsed", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		// 05:30 UTC on 2026-11-01 = 01:30 EDT, 30 minutes before the
		// 06:00 UTC transition (02:00 EDT -> 01:00 EST). The 01:00-01:59
		// wall hour happens twice; the UTC lattice steps through it once,
		// at exact absolute elapsed.
		due := time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC)
		id := createRuleTask(t, s, "FREQ=HOURLY", due, TaskRepeatModeDefault)

		task := assertCatchUpCycle(t, s, id, due, "FREQ=HOURLY", time.Hour)
		markDone(t, s, id)
		next := loadTask(t, s, id)
		assert.True(t, next.DueDate.Equal(task.DueDate.Add(time.Hour)),
			"cycle 2 advanced exactly one hour, got %v", next.DueDate)
	})

	t.Run("a sub-daily mode 2 task re-anchors at completion time", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		// Mode 2 ignores the stale due date and anchors at the completion
		// moment (R1 D7): re-opens at ~now+1h instead of chaining from 30
		// days ago. Minute of slack for the helper-vs-test now difference,
		// same pattern as the daily mode-2 row in the RRULE lifecycle test.
		due := time.Now().Truncate(time.Second).Add(-30 * 24 * time.Hour)
		before := time.Now()
		id := createRuleTask(t, s, "FREQ=HOURLY", due, TaskRepeatModeFromCurrentDate)

		markDone(t, s, id)
		task := loadTask(t, s, id)
		assert.False(t, task.Done)
		assert.True(t, task.DueDate.After(before.Add(time.Hour-time.Minute)), "got %v", task.DueDate)
		assert.True(t, task.DueDate.Before(before.Add(time.Hour+time.Minute)), "got %v", task.DueDate)
	})
}

// TestTaskRepeatRule_SubDailyExhaustion pins the COUNT/UNTIL exhaustion
// contract for sub-daily intervals through the model layer (R5.3 step 1): a
// sub-daily rule that runs out leaves the task finally done with no date
// mutation, and the two documented re-anchor behaviors hold - UNTIL is
// absolute (the bound does not move with the task), COUNT re-windows from the
// current due date on every completion (a future COUNT task therefore never
// exhausts while it stays in the future).
func TestTaskRepeatRule_SubDailyExhaustion(t *testing.T) {
	u := &user.User{ID: 1, Username: "user1"}

	createRuleTask := func(t *testing.T, s *xorm.Session, rule string, due time.Time, mode TaskRepeatMode) int64 {
		t.Helper()
		task := &Task{
			Title:      "sub-daily exhaustion",
			ProjectID:  1,
			RepeatRule: rule,
			DueDate:    due,
			RepeatMode: mode,
		}
		require.NoError(t, task.Create(s, u))
		require.NoError(t, s.Commit())
		return task.ID
	}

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

	t.Run("a minutely UNTIL-bounded task re-opens to the bound and then finally completes", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		// Due 1h ahead, 15-minute steps, UNTIL 91 minutes ahead of the test
		// start (one minute past the last occurrence so no expectation sits
		// on the inclusive-UNTIL boundary). Occurrence set from the anchor:
		// {due, due+15m, due+30m}; completions 1 and 2 re-open at due+15m
		// and due+30m, completion 3 finds the rule ran out.
		start := time.Now().Truncate(time.Second)
		due := start.Add(time.Hour)
		until := start.Add(91 * time.Minute).UTC().Format("20060102T150405Z")
		rule := "FREQ=MINUTELY;INTERVAL=15;UNTIL=" + until
		id := createRuleTask(t, s, rule, due, TaskRepeatModeDefault)

		for _, want := range []time.Duration{15 * time.Minute, 30 * time.Minute} {
			markDone(t, s, id)
			task := loadTask(t, s, id)
			assert.False(t, task.Done, "due+%v is still ahead and within UNTIL", want)
			assert.True(t, task.DueDate.Equal(due.Add(want)), "re-opened at due+%v, got %v", want, task.DueDate)
		}

		markDone(t, s, id)
		task := loadTask(t, s, id)
		assert.True(t, task.Done, "an exhausted sub-daily rule finally completes the task")
		assert.NotEqual(t, time.Time{}, task.DoneAt)
		assert.True(t, task.DueDate.Equal(due.Add(30*time.Minute)), "no date mutation when exhausted, got %v", task.DueDate)
		assert.Equal(t, rule, task.RepeatRule, "the exhausted rule is preserved verbatim")
	})

	t.Run("a minutely task whose whole UNTIL window is past exhausts on the first completion", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		// Due 2h ago, UNTIL 1h ago: every occurrence is in the past, so the
		// catch-up walk finds no future occurrence and the rule runs out
		// immediately.
		start := time.Now().Truncate(time.Second)
		due := start.Add(-2 * time.Hour)
		until := start.Add(-time.Hour).UTC().Format("20060102T150405Z")
		rule := "FREQ=MINUTELY;INTERVAL=15;UNTIL=" + until
		id := createRuleTask(t, s, rule, due, TaskRepeatModeDefault)

		markDone(t, s, id)
		task := loadTask(t, s, id)
		assert.True(t, task.Done, "a fully past sub-daily UNTIL window exhausts at once")
		assert.True(t, task.DueDate.Equal(due), "no date mutation when exhausted, got %v", task.DueDate)
		assert.Equal(t, rule, task.RepeatRule)
	})

	t.Run("a sub-daily COUNT window entirely in the past exhausts on the first completion", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		// Due 2h ago with four 30-minute steps (COUNT counts the DTSTART
		// occurrence): the last one, due+90m, is still 30 minutes in the
		// past, so every occurrence is at or before now.
		due := time.Now().Truncate(time.Second).Add(-2 * time.Hour)
		rule := "FREQ=MINUTELY;INTERVAL=30;COUNT=4"
		id := createRuleTask(t, s, rule, due, TaskRepeatModeDefault)

		markDone(t, s, id)
		task := loadTask(t, s, id)
		assert.True(t, task.Done, "an exhausted sub-daily COUNT window finally completes the task")
		assert.True(t, task.DueDate.Equal(due), "no date mutation when exhausted, got %v", task.DueDate)
		assert.Equal(t, rule, task.RepeatRule)
	})

	t.Run("a future sub-daily COUNT task re-windows on every completion and never exhausts", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		s := db.NewSession()
		defer s.Close()

		// The documented COUNT contract (pinned at the engine layer): COUNT
		// re-anchors DTSTART on every completion, so a future-anchored
		// sub-daily COUNT task steps one interval per completion for as long
		// as it stays in the future.
		due := time.Now().Truncate(time.Second).Add(30 * time.Minute)
		rule := "FREQ=MINUTELY;INTERVAL=15;COUNT=100"
		id := createRuleTask(t, s, rule, due, TaskRepeatModeDefault)

		for cycle := 1; cycle <= 3; cycle++ {
			markDone(t, s, id)
			task := loadTask(t, s, id)
			assert.False(t, task.Done, "cycle %d: the re-windowed COUNT still has occurrences ahead", cycle)
			assert.True(t, task.DueDate.Equal(due.Add(time.Duration(cycle)*15*time.Minute)),
				"cycle %d re-opened at due+%v, got %v", cycle, time.Duration(cycle)*15*time.Minute, task.DueDate)
			assert.Equal(t, rule, task.RepeatRule)
		}
	})
}
