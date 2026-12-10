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

func TestErrInvalidTaskRepeatRule(t *testing.T) {
	err := ErrInvalidTaskRepeatRule{Rule: "FREQ=HOURLY", Reason: "sub-daily rules are not supported"}
	assert.True(t, IsErrInvalidTaskRepeatRule(err))
	assert.False(t, IsErrInvalidTaskRepeatRule(ErrTaskCannotBeEmpty{}))
	httpErr := err.HTTPError()
	assert.Equal(t, 400, httpErr.HTTPCode)
	assert.Equal(t, ErrCodeInvalidTaskRepeatRule, httpErr.Code)
	assert.Contains(t, httpErr.Message, "sub-daily rules are not supported")
}
