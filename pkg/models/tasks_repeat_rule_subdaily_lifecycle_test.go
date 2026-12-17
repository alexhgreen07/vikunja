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
// sub-daily lifecycle/exhaustion tests (relocated here from the deleted
// tasks_repeat_rule_lifecycle_test.go per S1 option O1, Alex ruling
// 2026-12-16).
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

// TestTaskRepeatRule_SubDailyDSTLifecycle pins the R2 sub-daily contract one
// layer up from the pure engine: a sub-daily rule task completed through the
// model layer (the updateTasks path the API uses for {"done": true} PATCHes)
// re-opens with exact absolute-elapsed lattice arithmetic across both Toronto
// 2026 DST transitions. Engine-level goldens (pkg/recurrence) pin the exact
// instants; these rows pin the DB round trip + updateDone bookkeeping. The
// transition anchors are past, so the first completion catches up to the
// first future lattice point (asserted as a one-step millisecond-drift
// window); every later completion sees a future anchor and advances exactly
// one occurrence (the early-completion contract), asserted exactly.
func TestTaskRepeatRule_SubDailyDSTLifecycle(t *testing.T) {
	u := &user.User{ID: 1, Username: "user1"}

	// firstLatticeAfter returns the first `due + k*step` (k >= 1) strictly
	// after `now` - the literal catch-up target, plain integer arithmetic.
	firstLatticeAfter := func(due time.Time, step time.Duration, now time.Time) time.Time {
		diff := now.Sub(due)
		require.Positive(t, diff, "test anchors must be in the past")
		return due.Add((diff/step + 1) * step)
	}

	// assertCatchUpCycle completes the task once and pins the R2 contract for
	// the first (catch-up) completion: exact absolute elapsed (the DST
	// contract - UTC arithmetic, no wall-clock adjustment) plus the first-
	// future lattice point within the one-step millisecond-drift window.
	assertCatchUpCycle := func(t *testing.T, s *xorm.Session, id int64, due time.Time, rule string, step time.Duration) *Task {
		t.Helper()
		markRepeatRuleTaskDone(t, s, u, id)
		task := loadRepeatRuleTask(t, s, u, id)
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

	// Hourly across each Toronto 2026 transition: the catch-up walk crosses
	// the gap/fold and the lattice stays pure UTC arithmetic.
	dstCases := []struct {
		name   string
		due    time.Time
		cycles int
	}{
		// 06:30 UTC 2026-03-08 = 01:30 EST, 30 min before the 07:00 UTC
		// spring-forward transition (02:00 EST -> 03:00 EDT).
		{"hourly across the spring-forward transition keeps exact absolute elapsed", time.Date(2026, 3, 8, 6, 30, 0, 0, time.UTC), 3},
		// 05:30 UTC 2026-11-01 = 01:30 EDT, 30 min before the 06:00 UTC
		// fall-back fold (02:00 EDT -> 01:00 EST); the repeated wall hour
		// yields two occurrences one absolute hour apart.
		{"hourly across the fall-back fold keeps exact absolute elapsed", time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC), 2},
	}
	for _, tc := range dstCases {
		t.Run(tc.name, func(t *testing.T) {
			db.LoadAndAssertFixtures(t)
			s := db.NewSession()
			defer s.Close()

			id := createRepeatRuleTask(t, s, u, "sub-daily DST lifecycle", "FREQ=HOURLY", tc.due, TaskRepeatModeDefault)
			task := assertCatchUpCycle(t, s, id, tc.due, "FREQ=HOURLY", time.Hour)

			// Later completions see a future anchor: exactly one occurrence each.
			for cycle := 2; cycle <= tc.cycles; cycle++ {
				markRepeatRuleTaskDone(t, s, u, id)
				next := loadRepeatRuleTask(t, s, u, id)
				assert.False(t, next.Done)
				assert.True(t, next.DueDate.Equal(task.DueDate.Add(time.Hour)),
					"cycle %d advanced exactly one hour, got %v", cycle, next.DueDate)
				task = next
			}
		})
	}
}

// TestTaskRepeatRule_SubDailyExhaustion pins the COUNT/UNTIL exhaustion
// contract for sub-daily intervals through the model layer (R5.3 step 1):
// a sub-daily rule that runs out leaves the task finally done with no date
// mutation, and COUNT re-windows from the current due date on every
// completion (a future COUNT task therefore never exhausts while it stays
// in the future); UNTIL is absolute (the bound does not move with the task).
// Whole-window-past and past-COUNT exhaustion are pinned at the engine layer
// (pkg/recurrence golden rows) and by TestUpdateDone_RepeatRule
// (exhausted-stays-done), per the S1 coverage map.
func TestTaskRepeatRule_SubDailyExhaustion(t *testing.T) {
	u := &user.User{ID: 1, Username: "user1"}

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
		id := createRepeatRuleTask(t, s, u, "sub-daily exhaustion", rule, due, TaskRepeatModeDefault)

		for _, want := range []time.Duration{15 * time.Minute, 30 * time.Minute} {
			markRepeatRuleTaskDone(t, s, u, id)
			task := loadRepeatRuleTask(t, s, u, id)
			assert.False(t, task.Done, "due+%v is still ahead and within UNTIL", want)
			assert.True(t, task.DueDate.Equal(due.Add(want)), "re-opened at due+%v, got %v", want, task.DueDate)
		}

		markRepeatRuleTaskDone(t, s, u, id)
		task := loadRepeatRuleTask(t, s, u, id)
		assert.True(t, task.Done, "an exhausted sub-daily rule finally completes the task")
		assert.NotEqual(t, time.Time{}, task.DoneAt)
		assert.True(t, task.DueDate.Equal(due.Add(30*time.Minute)), "no date mutation when exhausted, got %v", task.DueDate)
		assert.Equal(t, rule, task.RepeatRule, "the exhausted rule is preserved verbatim")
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
		id := createRepeatRuleTask(t, s, u, "sub-daily exhaustion", rule, due, TaskRepeatModeDefault)

		for cycle := 1; cycle <= 3; cycle++ {
			markRepeatRuleTaskDone(t, s, u, id)
			task := loadRepeatRuleTask(t, s, u, id)
			assert.False(t, task.Done, "cycle %d: the re-windowed COUNT still has occurrences ahead", cycle)
			assert.True(t, task.DueDate.Equal(due.Add(time.Duration(cycle)*15*time.Minute)),
				"cycle %d re-opened at due+%v, got %v", cycle, time.Duration(cycle)*15*time.Minute, task.DueDate)
			assert.Equal(t, rule, task.RepeatRule)
		}
	})
}
