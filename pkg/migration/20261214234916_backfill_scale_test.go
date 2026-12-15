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
	"os"
	"testing"
	"time"

	"code.vikunja.io/api/pkg/db"

	"github.com/stretchr/testify/require"
)

// TestBackfillRepeatRule20261214234916_Scale10k measures the backfill at the
// realistic scale R3 §4.5 asked R5.3 to size: a 10k-row seeded corpus on the
// sandbox postgres, a timed migration run, and the `updated` fingerprint +
// scaled crash-resume core. Per the S1 slim plan the env-gated shape checks
// (per-shape spot rules, negative-control counts) are dropped here - the
// portable corpus test re-asserts idempotency/crash-resume/completeness at
// small scale on both dialects - and the full R5.3 evidence (1.57s timing,
// spot rules, fingerprints) stays recorded in the R5.3 doc.
//
// Gated: VIKUNJA_MIGRATION_SCALE_DB=1 with VIKUNJA_TESTS_USE_CONFIG=1 against
// the sandbox postgres (the corpus is built with postgres generate_series).
// Run it in isolation after the seeded-corpus test and BEFORE anything that
// drops the tasks table; the cleanup deletes only the SCALE- rows, leaving
// the R1SEED corpus pristine:
//
//	VIKUNJA_MIGRATION_SCALE_DB=1 go test ./pkg/migration/ -run Scale10k -v
func TestBackfillRepeatRule20261214234916_Scale10k(t *testing.T) {
	if os.Getenv("VIKUNJA_MIGRATION_SCALE_DB") != "1" {
		t.Skip("set VIKUNJA_MIGRATION_SCALE_DB=1 (with VIKUNJA_TESTS_USE_CONFIG=1) to run the 10k-row scale measurement")
	}

	x, err := db.CreateTestEngine()
	require.NoError(t, err)

	// Dialect check AFTER engine creation: CreateTestEngine runs
	// config.InitConfig() under VIKUNJA_TESTS_USE_CONFIG=1, so the dialect
	// reflects the sandbox postgres env, not the TestMain's default config.
	if db.GetDialect() != "postgres" {
		t.Skip("the scale corpus is built with postgres generate_series; sandbox postgres only")
	}

	// The tasks table must exist in its real (models) schema - bootstrap or
	// seed.sql first, per the R5.1 environment notes.
	exists, err := x.IsTableExist(new(tasksBackfillFixture20261214234916))
	require.NoError(t, err)
	require.True(t, exists, "tasks table missing: run the schema bootstrap + probes/r1probe/seed.sql first")

	// Wipe any debris from an aborted earlier run, then seed 10k rows with the
	// same column set seed.sql proves against the real schema: 8000 mode-0
	// across the five sub-daily-to-weekly legacy intervals, 1000 mode-1 with
	// due days 1-28, 1000 negative controls (repeat_after=0).
	_, err = x.Exec("DELETE FROM tasks WHERE title LIKE 'SCALE-%'")
	require.NoError(t, err)
	_, err = x.Exec(`
		INSERT INTO tasks (title, project_id, done, index, created, updated, created_by_id, repeat_after, repeat_mode, due_date, start_date, end_date)
		SELECT 'SCALE-m0-' || g, 1, false, 910000 + g, now(), now(), 1,
		       (ARRAY[86400, 604800, 7200, 1800, 90])[1 + g % 5],
		       0, NULL, NULL, NULL
		FROM generate_series(1, 8000) g`)
	require.NoError(t, err)
	_, err = x.Exec(`
		INSERT INTO tasks (title, project_id, done, index, created, updated, created_by_id, repeat_after, repeat_mode, due_date, start_date, end_date)
		SELECT 'SCALE-m1-' || g, 1, false, 920000 + g, now(), now(), 1, 0, 1,
		       timestamp '2026-01-01 12:00:00' + ((g % 28) * interval '1 day'), NULL, NULL
		FROM generate_series(1, 1000) g`)
	require.NoError(t, err)
	_, err = x.Exec(`
		INSERT INTO tasks (title, project_id, done, index, created, updated, created_by_id, repeat_after, repeat_mode, due_date, start_date, end_date)
		SELECT 'SCALE-neg-' || g, 1, false, 930000 + g, now(), now(), 1, 0, 0, NULL, NULL, NULL
		FROM generate_series(1, 1000) g`)
	require.NoError(t, err)

	var totalRow struct{ Total int64 }
	_, err = x.SQL("SELECT count(*) AS total FROM tasks WHERE title LIKE 'SCALE-%'").Get(&totalRow)
	require.NoError(t, err)
	require.Equal(t, int64(10000), totalRow.Total)

	// The `updated` fingerprint before any run: the migration must not touch it.
	type fpRow struct {
		MinUpdated    time.Time `xorm:"min_updated"`
		MaxUpdated    time.Time `xorm:"max_updated"`
		DistinctCount int64     `xorm:"distinct_count"`
	}
	readFP := func() fpRow {
		var f fpRow
		found, err := x.SQL(
			"SELECT min(updated) AS min_updated, max(updated) AS max_updated, count(DISTINCT updated) AS distinct_count FROM tasks WHERE title LIKE 'SCALE-%'",
		).Get(&f)
		require.NoError(t, err)
		require.True(t, found)
		return f
	}
	fpBefore := readFP()

	// Run 1: the timed full backfill.
	migration := backfill20261214234916(t)
	start := time.Now()
	require.NoError(t, migration.Migrate(x))
	t.Logf("10k-row backfill completed in %v", time.Since(start))

	// Run 2: idempotency at scale - nothing changes, `updated` untouched. The
	// 9000-rule count also pins run-1 completeness and rule-less negatives
	// (10000 seeded - 1000 negative controls).
	require.NoError(t, migration.Migrate(x))
	var rulesRow struct{ Total int64 }
	_, err = x.SQL("SELECT count(*) AS total FROM tasks WHERE title LIKE 'SCALE-%' AND repeat_rule IS NOT NULL AND repeat_rule != ''").Get(&rulesRow)
	require.NoError(t, err)
	require.Equal(t, int64(9000), rulesRow.Total, "run 2 changed the rule set")
	require.Equal(t, fpBefore, readFP(), "run 2 bumped `updated` or changed the timestamp spread")

	// Scaled crash-resume: clear half the rules (simulating a crash before the
	// record was inserted) and re-run; only the cleared rows refill.
	_, err = x.Exec("UPDATE tasks SET repeat_rule = NULL WHERE title LIKE 'SCALE-%' AND id % 2 = 0")
	require.NoError(t, err)
	require.NoError(t, migration.Migrate(x))
	_, err = x.SQL("SELECT count(*) AS total FROM tasks WHERE title LIKE 'SCALE-%' AND repeat_rule IS NOT NULL AND repeat_rule != ''").Get(&rulesRow)
	require.NoError(t, err)
	require.Equal(t, int64(9000), rulesRow.Total, "crash-resume did not refill every cleared row")

	// Cleanup: delete the scale rows only; the R1SEED corpus stays pristine.
	_, err = x.Exec("DELETE FROM tasks WHERE title LIKE 'SCALE-%'")
	require.NoError(t, err)
}
