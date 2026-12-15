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

// tasksBackfillRepeatRule20261214234916 is the row shape the backfill
// reads and writes: the legacy recurrence columns plus the rule column
// added by 20261210055540.
type tasksBackfillRepeatRule20261214234916 struct {
	ID          int64     `xorm:"bigint autoincr not null unique pk"`
	RepeatAfter int64     `xorm:"bigint null"`
	RepeatMode  int       `xorm:"not null default 0"`
	DueDate     time.Time `xorm:"DATETIME null 'due_date'"`
}

func (tasksBackfillRepeatRule20261214234916) TableName() string {
	return "tasks"
}

// legacyRepeatRule20261214234916 maps one legacy recurrence state to its
// repeat_rule (R1 §1 mapping table, R3 §2):
//
//   - mode 1 (models.TaskRepeatModeMonth, the literal 1 here keeps the
//     migration package free of a models dependency): FREQ=MONTHLY
//     anchored on the stored due day, canonical UNPADDED BYMONTHDAY
//     (R1 D9 - the library canonicalizes BYMONTHDAY=01 to 1, so the
//     stored form is the fixed point; the pre-migration CalDAV export
//     path keeps its padded representation and its days 01-09 export
//     byte-diff is the one documented fixed-point exception). Zero due
//     date -> plain FREQ=MONTHLY (deliberate deviation from the export's
//     zero-time BYMONTHDAY=01 quirk; exotic shape, zero prod instances).
//     repeat_after is ignored, exactly like the legacy engine.
//   - modes 0/2: recurrence.LegacyIntervalToRRule, the shared mapping
//     lifted from the CalDAV export, so the backfilled string equals the
//     export string (R3 §2 single source of truth).
//
// Returns "" for states carrying no recurrence; the selection predicate
// excludes those rows anyway.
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
			// Selection predicate (R3 §2): mode 1 is repeating regardless
			// of repeat_after (the legacy switch checks mode first); modes
			// 0/2 with repeat_after > 0 repeat on the interval; mode 0/2
			// with repeat_after = 0 are not repeating and stay untouched.
			// The repeat_rule guard gives idempotency, crash-resume safety
			// and dump/restore safety (a restored dump may already carry
			// rules). Portable across postgres/mysql/sqlite: no string
			// arithmetic, only comparisons.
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

				// Defense in depth (R3 §2): every computed rule passes
				// through Validate before it is written. A rule that
				// fails is NOT written - the task stays legacy and is
				// retried on the next re-run (the guard makes the retry
				// safe). Unreachable for the shapes the R1 audit proved
				// total, but cheap insurance against a future mapping
				// change.
				normalized, err := recurrence.Validate(rule)
				if err != nil {
					log.Errorf("[MIGRATION] task %d: computed repeat_rule %q failed validation, skipping: %v", rows[i].ID, rule, err)
					skipped++
					continue
				}

				// Per-row single-column update (the 20200515172220
				// data-migration precedent: find-all + per-row update), raw
				// and parameterized so no ORM timestamp magic can touch
				// anything else: a migration is not a user edit - no
				// updated-timestamp bump, no view-sort churn, no
				// notification-like side effects. The guard on the UPDATE
				// keeps a concurrent rule-setting race (API write between
				// the SELECT and the UPDATE) from being overwritten.
				_, err = tx.Exec(
					"UPDATE tasks SET repeat_rule = ? WHERE id = ? AND (repeat_rule IS NULL OR repeat_rule = '')",
					normalized, rows[i].ID,
				)
				if err != nil {
					return err
				}
				updated++
			}

			// Operator visibility (R3 §2 optional progress line): repeating
			// tasks are a small minority in practice, so one summary line
			// suffices; the logger is not initialized in every context.
			if log.IsInitialized() && len(rows) > 0 {
				log.Infof("[MIGRATION] repeat_rule backfill: %d rule(s) written, %d row(s) skipped of %d candidate(s)", updated, skipped, len(rows))
			}
			return nil
		},
		Rollback: func(tx *xorm.Engine) error {
			// No-op (R3 §2, same precedent as 20261210055540): a blanket
			// "clear all rules" rollback would erase user-edited rules
			// coexisting with the legacy fields under dual-write - data
			// loss. The operational rollback path is lossless and per
			// task: clear that task's repeat_rule and the untouched
			// legacy fields immediately resume driving recurrence (the
			// engine falls back when the rule is empty).
			return nil
		},
	})
}
