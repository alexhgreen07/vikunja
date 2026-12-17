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
	"strings"
	"testing"

	"code.vikunja.io/api/pkg/caldav"
	"code.vikunja.io/api/pkg/db"
	"code.vikunja.io/api/pkg/models"

	"github.com/stretchr/testify/require"
)

// TestBackfillRepeatRule20261214234916_CaldavExportFixedPoint executes the R3
// §4.7 verification: the CalDAV export of every corpus task is byte-identical
// before and after the backfill migration. The "before" export renders the
// legacy fields through the real ParseTodos path (mode 1 -> padded BYMONTHDAY,
// everything else -> the shared interval mapping); the "after" export renders
// the rule the REAL migration wrote (verbatim). The two documented exceptions
// are asserted, not waved through:
//
//   - mode-1 due days 01-09: the legacy export pads (BYMONTHDAY=05), the
//     migration writes the canonical unpadded form (BYMONTHDAY=5, R1 D9) -
//     both import to the same rule, the padding is presentation-only (R3 §4.7);
//   - mode-1 zero due: the legacy export carries its BYMONTHDAY=01 quirk, the
//     migration writes a plain FREQ=MONTHLY (R3 §2 deliberate deviation).
//
// Every other shape - including all sub-daily intervals, which only round-trip
// since the R2 validator lift - must be byte-identical, and the negative
// controls must export no RRULE line at all.
func TestBackfillRepeatRule20261214234916_CaldavExportFixedPoint(t *testing.T) {
	x, err := db.CreateTestEngine()
	require.NoError(t, err)

	fixture := tasksBackfillFixture20261214234916{}
	t.Cleanup(func() { require.NoError(t, x.DropTables(fixture)) })
	require.NoError(t, x.DropTables(fixture))
	require.NoError(t, x.Sync2(fixture))

	// Seed the full R3 §4.2 corpus (same rows the portable contract test uses).
	for i := range backfillCorpus20261214234916 {
		_, err := x.Insert(&backfillCorpus20261214234916[i].row)
		require.NoError(t, err)
	}

	// Pre-migration snapshot straight from the database so both sides of the
	// comparison get identical timezone round-trip treatment.
	var before []tasksBackfillFixture20261214234916
	require.NoError(t, x.Asc("id").Find(&before))
	require.Len(t, before, len(backfillCorpus20261214234916))

	// Run the REAL migration.
	require.NoError(t, backfill20261214234916(t).Migrate(x))

	var after []tasksBackfillFixture20261214234916
	require.NoError(t, x.Asc("id").Find(&after))
	require.Len(t, after, len(before))

	config := &caldav.Config{}
	for i := range before {
		b, a := before[i], after[i]
		require.Equal(t, b.ID, a.ID)
		literal := backfillCorpus20261214234916[i].row
		require.Equal(t, literal.ID, b.ID, "corpus/snapshot order drifted")

		rruleBefore, hadBefore := exportRRule(t, config, b)
		rruleAfter, hadAfter := exportRRule(t, config, a)

		if !hadBefore && !hadAfter {
			// Negative controls: no recurrence, no RRULE line on either side.
			continue
		}
		require.True(t, hadBefore && hadAfter,
			"row %d (%q): RRULE presence changed across the migration", b.ID, b.Title)

		// The documented exceptions, classified from the corpus literals
		// (timezone-round-trip-safe) rather than the DB-loaded dates.
		wantsException := literal.RepeatMode == 1 && literal.RepeatRule == "" &&
			(literal.DueDate.IsZero() ||
				(literal.DueDate.Day() >= 1 && literal.DueDate.Day() <= 9))

		if wantsException {
			require.NotEqual(t, rruleBefore, rruleAfter,
				"row %d (%q): the documented padding exception must actually show", b.ID, b.Title)
			continue
		}
		require.Equal(t, rruleBefore, rruleAfter,
			"row %d (%q): CalDAV export RRULE is not a fixed point across the migration", b.ID, b.Title)
	}

	// The exception rows must be exactly the documented set: mode-1 days 1-9
	// (corpus IDs 16, 17) and the mode-1 zero-due row (ID 24). Guarding the
	// set keeps a future corpus edit from silently widening the exception.
	exceptionIDs := []int64{}
	for i := range before {
		literal := backfillCorpus20261214234916[i].row
		if literal.RepeatMode == 1 && literal.RepeatRule == "" &&
			(literal.DueDate.IsZero() || (literal.DueDate.Day() >= 1 && literal.DueDate.Day() <= 9)) {
			exceptionIDs = append(exceptionIDs, literal.ID)
		}
	}
	require.ElementsMatch(t, []int64{16, 17, 24}, exceptionIDs)
}

// exportRRule renders one corpus row through the real ParseTodos path and
// returns its RRULE line ("" + false when the task does not repeat).
func exportRRule(t *testing.T, config *caldav.Config, row tasksBackfillFixture20261214234916) (string, bool) {
	t.Helper()
	todo := &caldav.Todo{
		UID:         row.Title,
		Summary:     row.Title,
		DueDate:     row.DueDate,
		Start:       row.StartDate,
		End:         row.EndDate,
		RepeatAfter: row.RepeatAfter,
		RepeatMode:  models.TaskRepeatMode(row.RepeatMode),
		RepeatRule:  row.RepeatRule,
	}
	out := caldav.ParseTodos(config, []*caldav.Todo{todo})
	for line := range strings.SplitSeq(out, "\n") {
		if strings.HasPrefix(line, "RRULE:") {
			return strings.TrimPrefix(line, "RRULE:"), true
		}
	}
	return "", false
}
