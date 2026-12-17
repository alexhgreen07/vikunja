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
	"strconv"
	"time"

	"code.vikunja.io/api/pkg/log"
	"code.vikunja.io/api/pkg/recurrence"

	"src.techknowlogick.com/xormigrate"
	"xorm.io/xorm"
)

type tasksBackfillRepeatRule20261214234916 struct {
	ID          int64     `xorm:"bigint autoincr not null unique pk"`
	RepeatAfter int64     `xorm:"bigint null"`
	RepeatMode  int       `xorm:"not null default 0"`
	DueDate     time.Time `xorm:"DATETIME null 'due_date'"`
}

func (tasksBackfillRepeatRule20261214234916) TableName() string {
	return "tasks"
}

func legacyRepeatRule20261214234916(repeatMode int, repeatAfter int64, dueDate time.Time) string {
	if repeatMode == 1 { // models.TaskRepeatModeMonth
		if !dueDate.IsZero() {
			return "FREQ=MONTHLY;BYMONTHDAY=" + strconv.Itoa(dueDate.Day())
		}
		return "FREQ=MONTHLY"
	}
	return recurrence.LegacyIntervalToRRule(repeatAfter)
}

func init() {
	migrations = append(migrations, &xormigrate.Migration{
		ID:          "20261214234916",
		Description: "Backfill repeat_rule from legacy recurrence fields",
		Migrate: func(tx *xorm.Engine) error {
			var rows []tasksBackfillRepeatRule20261214234916
			err := tx.
				Where("(repeat_mode = 1 OR repeat_after > 0) AND (repeat_rule IS NULL OR repeat_rule = '')").
				Asc("id").
				Find(&rows)
			if err != nil {
				return err
			}

			updated, skipped := 0, 0
			for i := range rows {
				rule := legacyRepeatRule20261214234916(rows[i].RepeatMode, rows[i].RepeatAfter, rows[i].DueDate)
				if rule == "" {
					skipped++
					continue
				}

				normalized, err := recurrence.Validate(rule)
				if err != nil {
					log.Errorf("[MIGRATION] task %d: computed repeat_rule %q failed validation, skipping: %v", rows[i].ID, rule, err)
					skipped++
					continue
				}

				// Re-check the guard in the UPDATE: never clobber a rule written between SELECT and here.
				_, err = tx.Exec(
					"UPDATE tasks SET repeat_rule = ? WHERE id = ? AND (repeat_rule IS NULL OR repeat_rule = '')",
					normalized, rows[i].ID,
				)
				if err != nil {
					return err
				}
				updated++
			}

			if log.IsInitialized() && len(rows) > 0 {
				log.Infof("[MIGRATION] repeat_rule backfill: %d rule(s) written, %d row(s) skipped of %d candidate(s)", updated, skipped, len(rows))
			}
			return nil
		},
		Rollback: func(tx *xorm.Engine) error {
			// No-op on purpose: a blanket "clear all rules" would erase user-edited rules; the untouched legacy fields still carry recurrence.
			return nil
		},
	})
}
