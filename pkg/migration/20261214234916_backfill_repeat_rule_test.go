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
	"slices"
	"strings"
	"testing"
	"time"

	"code.vikunja.io/api/pkg/db"

	"github.com/stretchr/testify/require"
	"src.techknowlogick.com/xormigrate"
	"xorm.io/xorm"
)

// tasksBackfillFixture20261214234916 is the tasks table as it exists after
// 20261210055540: the legacy recurrence columns, the travelling dates, the
// new rule column and the updated timestamp the backfill must not bump.
type tasksBackfillFixture20261214234916 struct {
	ID          int64     `xorm:"bigint autoincr not null unique pk"`
	Title       string    `xorm:"TEXT not null"`
	ProjectID   int64     `xorm:"bigint INDEX not null"`
	Done        bool      `xorm:"INDEX null"`
	DueDate     time.Time `xorm:"DATETIME INDEX null 'due_date'"`
	StartDate   time.Time `xorm:"DATETIME INDEX null 'start_date'"`
	EndDate     time.Time `xorm:"DATETIME INDEX null 'end_date'"`
	RepeatAfter int64     `xorm:"bigint INDEX null"`
	RepeatMode  int       `xorm:"not null default 0"`
	RepeatRule  string    `xorm:"TEXT null"`
	Updated     time.Time `xorm:"updated not null"`
}

func (tasksBackfillFixture20261214234916) TableName() string { return "tasks" }

// backfill20261214234916 returns the backfill migration from the global
// registry; a missing entry is a test bug and fails loudly.
func backfill20261214234916(t *testing.T) *xormigrate.Migration {
	t.Helper()
	idx := slices.IndexFunc(migrations, func(m *xormigrate.Migration) bool { return m.ID == "20261214234916" })
	require.NotEqual(t, -1, idx, "backfill migration not registered")
	return migrations[idx]
}

// backfillCorpus20261214234916 is the R3 §4.2 seeded corpus, one task per
// legacy shape, with the expected repeat_rule the backfill must write
// (R1 §1 mapping table; "" = no rule written). Expectations are hardcoded
// per row - independent of the migration implementation.
var backfillCorpus20261214234916 = []struct {
	row  tasksBackfillFixture20261214234916
	want string
}{
	// mode 0: interval shapes (repeat_after seconds).
	{tasksBackfillFixture20261214234916{ID: 1, Title: "m0-secondly-1", ProjectID: 1, RepeatAfter: 1}, "FREQ=SECONDLY;INTERVAL=1"},
	{tasksBackfillFixture20261214234916{ID: 2, Title: "m0-secondly-45", ProjectID: 1, RepeatAfter: 45}, "FREQ=SECONDLY;INTERVAL=45"},
	{tasksBackfillFixture20261214234916{ID: 3, Title: "m0-secondly-90", ProjectID: 1, RepeatAfter: 90}, "FREQ=SECONDLY;INTERVAL=90"},
	{tasksBackfillFixture20261214234916{ID: 4, Title: "m0-3661s", ProjectID: 1, RepeatAfter: 3661}, "FREQ=SECONDLY;INTERVAL=3661"},
	{tasksBackfillFixture20261214234916{ID: 5, Title: "m0-minutely-30", ProjectID: 1, RepeatAfter: 1800}, "FREQ=MINUTELY;INTERVAL=30"},
	{tasksBackfillFixture20261214234916{ID: 6, Title: "m0-hourly-1", ProjectID: 1, RepeatAfter: 3600}, "FREQ=HOURLY;INTERVAL=1"},
	{tasksBackfillFixture20261214234916{ID: 7, Title: "m0-hourly-2", ProjectID: 1, RepeatAfter: 7200}, "FREQ=HOURLY;INTERVAL=2"},
	{tasksBackfillFixture20261214234916{ID: 8, Title: "m0-daily-1", ProjectID: 1, RepeatAfter: 86400}, "FREQ=DAILY;INTERVAL=1"},
	{tasksBackfillFixture20261214234916{ID: 9, Title: "m0-daily-2", ProjectID: 1, RepeatAfter: 172800}, "FREQ=DAILY;INTERVAL=2"},
	{tasksBackfillFixture20261214234916{ID: 10, Title: "m0-weekly-1", ProjectID: 1, RepeatAfter: 604800}, "FREQ=WEEKLY;INTERVAL=1"},
	{tasksBackfillFixture20261214234916{ID: 11, Title: "m0-weekly-2", ProjectID: 1, RepeatAfter: 1209600}, "FREQ=WEEKLY;INTERVAL=2"},
	{tasksBackfillFixture20261214234916{ID: 12, Title: "m0-daily-30", ProjectID: 1, RepeatAfter: 2592000}, "FREQ=DAILY;INTERVAL=30"},
	// The legacy 10-year cap.
	{tasksBackfillFixture20261214234916{ID: 13, Title: "m0-daily-3650-10y", ProjectID: 1, RepeatAfter: 315360000}, "FREQ=DAILY;INTERVAL=3650"},
	// mode 2: from-current-date (the mode itself is preserved; the engine
	// anchors rule tasks at now when RepeatMode == FromCurrentDate).
	{tasksBackfillFixture20261214234916{ID: 14, Title: "m2-daily-1", ProjectID: 1, RepeatAfter: 86400, RepeatMode: 2, DueDate: time.Date(2026, 12, 15, 9, 30, 45, 0, time.UTC)}, "FREQ=DAILY;INTERVAL=1"},
	{tasksBackfillFixture20261214234916{ID: 15, Title: "m2-weekly-1-nodue", ProjectID: 1, RepeatAfter: 604800, RepeatMode: 2, StartDate: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)}, "FREQ=WEEKLY;INTERVAL=1"},
	// mode 1: monthly, canonical UNPADDED BYMONTHDAY (R1 D9: days 1-9
	// would drift through the library's canonicalization if stored padded).
	{tasksBackfillFixture20261214234916{ID: 16, Title: "m1-day1", ProjectID: 1, RepeatMode: 1, DueDate: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}, "FREQ=MONTHLY;BYMONTHDAY=1"},
	{tasksBackfillFixture20261214234916{ID: 17, Title: "m1-day5", ProjectID: 1, RepeatMode: 1, DueDate: time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC)}, "FREQ=MONTHLY;BYMONTHDAY=5"},
	{tasksBackfillFixture20261214234916{ID: 18, Title: "m1-day15", ProjectID: 1, RepeatMode: 1, DueDate: time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)}, "FREQ=MONTHLY;BYMONTHDAY=15"},
	{tasksBackfillFixture20261214234916{ID: 19, Title: "m1-day28", ProjectID: 1, RepeatMode: 1, DueDate: time.Date(2026, 1, 28, 12, 0, 0, 0, time.UTC)}, "FREQ=MONTHLY;BYMONTHDAY=28"},
	{tasksBackfillFixture20261214234916{ID: 20, Title: "m1-day29", ProjectID: 1, RepeatMode: 1, DueDate: time.Date(2026, 1, 29, 12, 0, 0, 0, time.UTC)}, "FREQ=MONTHLY;BYMONTHDAY=29"},
	{tasksBackfillFixture20261214234916{ID: 21, Title: "m1-day30", ProjectID: 1, RepeatMode: 1, DueDate: time.Date(2026, 1, 30, 12, 0, 0, 0, time.UTC)}, "FREQ=MONTHLY;BYMONTHDAY=30"},
	{tasksBackfillFixture20261214234916{ID: 22, Title: "m1-day31", ProjectID: 1, RepeatMode: 1, DueDate: time.Date(2026, 1, 31, 12, 0, 0, 0, time.UTC)}, "FREQ=MONTHLY;BYMONTHDAY=31"},
	{tasksBackfillFixture20261214234916{ID: 23, Title: "m1-day31-leap", ProjectID: 1, RepeatMode: 1, DueDate: time.Date(2028, 1, 31, 12, 0, 0, 0, time.UTC)}, "FREQ=MONTHLY;BYMONTHDAY=31"},
	// mode 1, zero due: plain FREQ=MONTHLY (deliberate deviation from the
	// export's zero-time BYMONTHDAY=01 quirk; R3 §2).
	{tasksBackfillFixture20261214234916{ID: 24, Title: "m1-nodue", ProjectID: 1, RepeatMode: 1, StartDate: time.Date(2026, 1, 31, 12, 0, 0, 0, time.UTC)}, "FREQ=MONTHLY"},
	// mode 1 + repeat_after > 0: the monthly mapping wins, repeat_after
	// ignored (same precedence as the legacy engine).
	{tasksBackfillFixture20261214234916{ID: 25, Title: "m1-day31-withra", ProjectID: 1, RepeatAfter: 86400, RepeatMode: 1, DueDate: time.Date(2026, 1, 31, 12, 0, 0, 0, time.UTC)}, "FREQ=MONTHLY;BYMONTHDAY=31"},
	// mode 1, repeat_after = 0: still repeating (mode first), migrated.
	{tasksBackfillFixture20261214234916{ID: 26, Title: "m1-day20-ra0", ProjectID: 1, RepeatMode: 1, DueDate: time.Date(2026, 1, 20, 12, 0, 0, 0, time.UTC)}, "FREQ=MONTHLY;BYMONTHDAY=20"},
	// Negative controls: not repeating, predicate excludes.
	{tasksBackfillFixture20261214234916{ID: 27, Title: "neg-m0-ra0", ProjectID: 1}, ""},
	{tasksBackfillFixture20261214234916{ID: 28, Title: "neg-m2-ra0", ProjectID: 1, RepeatMode: 2}, ""},
	// Non-repeating with travelling dates: untouched.
	{tasksBackfillFixture20261214234916{ID: 29, Title: "neg-plain-with-dates", ProjectID: 1, DueDate: time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC), StartDate: time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC), EndDate: time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)}, ""},
	// Guard controls: a task already carrying a rule keeps it (idempotency
	// + dump/restore safety), even when legacy fields also match.
	{tasksBackfillFixture20261214234916{ID: 30, Title: "guard-m0-with-rule", ProjectID: 1, RepeatAfter: 86400, RepeatRule: "FREQ=WEEKLY;BYDAY=MO"}, "FREQ=WEEKLY;BYDAY=MO"},
	{tasksBackfillFixture20261214234916{ID: 31, Title: "guard-m1-with-rule", ProjectID: 1, RepeatMode: 1, DueDate: time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC), RepeatRule: "FREQ=MONTHLY;BYMONTHDAY=20"}, "FREQ=MONTHLY;BYMONTHDAY=20"},
	// Alex's three prod shapes verbatim (R3 §5 survey: mode 0, no due,
	// future start_date = the executor cycle clock).
	{tasksBackfillFixture20261214234916{ID: 32, Title: "prod-3199-weekly", ProjectID: 1, RepeatAfter: 604800, StartDate: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)}, "FREQ=WEEKLY;INTERVAL=1"},
	{tasksBackfillFixture20261214234916{ID: 33, Title: "prod-3274-daily", ProjectID: 1, RepeatAfter: 86400, StartDate: time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)}, "FREQ=DAILY;INTERVAL=1"},
	{tasksBackfillFixture20261214234916{ID: 34, Title: "prod-3275-daily", ProjectID: 1, RepeatAfter: 86400, StartDate: time.Date(2026, 12, 15, 11, 30, 0, 0, time.UTC)}, "FREQ=DAILY;INTERVAL=1"},
}

// TestBackfillRepeatRule20261214234916 runs the full R3 §4 verification
// contract on a portable fixture corpus (sqlite by default, postgres via
// VIKUNJA_TESTS_USE_CONFIG=1): fresh-DB no-op, every legacy shape, byte-
// level column preservation, run-twice idempotency, crash-resume, and the
// no-op rollback path.
func TestBackfillRepeatRule20261214234916(t *testing.T) {
	x, err := db.CreateTestEngine()
	require.NoError(t, err)

	fixture := tasksBackfillFixture20261214234916{}
	t.Cleanup(func() { require.NoError(t, x.DropTables(fixture)) })
	require.NoError(t, x.DropTables(fixture))
	require.NoError(t, x.Sync2(fixture))

	migration := backfill20261214234916(t)

	// Fresh DB: the migration on an empty table is a no-op success (R3
	// §4.1) - e.g. a new install whose tasks start empty.
	require.NoError(t, migration.Migrate(x))

	// Seed the corpus (per-row insert: xorm's Insert takes beans, not a
	// spread slice).
	seed := make([]tasksBackfillFixture20261214234916, 0, len(backfillCorpus20261214234916))
	for _, tt := range backfillCorpus20261214234916 {
		row := tt.row
		seed = append(seed, row)
	}
	for i := range seed {
		_, err = x.Insert(&seed[i])
		require.NoError(t, err)
	}
	require.NoError(t, err)

	before := snapshotBackfill20261214234916(t, x)
	require.Len(t, before, len(seed))

	// Run the backfill.
	require.NoError(t, migration.Migrate(x))
	after := snapshotBackfill20261214234916(t, x)
	require.Len(t, after, len(seed), "row count must not change")

	// Per-row expectations + byte-level preservation of every other
	// column (R3 §4.3): only repeat_rule may change, and only on rows the
	// predicate selects without an existing rule.
	for i, tt := range backfillCorpus20261214234916 {
		b, a := before[i], after[i]
		require.Equal(t, tt.row.ID, a.ID)
		require.Equal(t, tt.want, a.RepeatRule, "task %q (id %d)", tt.row.Title, tt.row.ID)

		// Everything except repeat_rule byte-identical.
		require.Equal(t, b.Title, a.Title)
		require.Equal(t, b.ProjectID, a.ProjectID)
		require.Equal(t, b.Done, a.Done)
		require.True(t, b.DueDate.Equal(a.DueDate), "due_date changed on %d", b.ID)
		require.True(t, b.StartDate.Equal(a.StartDate), "start_date changed on %d", b.ID)
		require.True(t, b.EndDate.Equal(a.EndDate), "end_date changed on %d", b.ID)
		require.Equal(t, b.RepeatAfter, a.RepeatAfter, "repeat_after changed on %d", b.ID)
		require.Equal(t, b.RepeatMode, a.RepeatMode, "repeat_mode changed on %d", b.ID)
		require.True(t, b.Updated.Equal(a.Updated), "updated bumped on %d", b.ID)
	}

	// Idempotency (R3 §4.4, first half): a second run changes nothing.
	require.NoError(t, migration.Migrate(x))
	second := snapshotBackfill20261214234916(t, x)
	for i := range after {
		require.Equal(t, after[i].RepeatRule, second[i].RepeatRule, "second run altered task %d", after[i].ID)
		require.True(t, after[i].Updated.Equal(second[i].Updated), "second run bumped updated on %d", after[i].ID)
	}

	// Crash-resume (R3 §4.4, second half): clear the rules of half the
	// migrated rows (simulating a crash before the migration record was
	// inserted) and re-run; only the cleared rows are refilled.
	cleared := []int64{1, 2, 3, 4, 5, 6, 7}
	for _, id := range cleared {
		_, err := x.Exec("UPDATE tasks SET repeat_rule = NULL WHERE id = ?", id)
		require.NoError(t, err)
	}
	require.NoError(t, migration.Migrate(x))
	resumed := snapshotBackfill20261214234916(t, x)
	clearedSet := map[int64]bool{}
	for _, id := range cleared {
		clearedSet[id] = true
	}
	for i, tt := range backfillCorpus20261214234916 {
		row := resumed[i]
		require.Equal(t, tt.row.ID, row.ID)
		if clearedSet[row.ID] {
			require.Equal(t, tt.want, row.RepeatRule, "crash-resume refilled %q", tt.row.Title)
		} else {
			require.Equal(t, after[i].RepeatRule, row.RepeatRule, "crash-resume altered untouched %q", tt.row.Title)
		}
	}

	// Rollback (R3 §4.6 i): the no-op returns nil and leaves the data
	// untouched (a blanket clear would erase user-edited rules under
	// dual-write - rejected by design).
	require.NoError(t, migration.Rollback(x))
	rolledBack := snapshotBackfill20261214234916(t, x)
	for i := range resumed {
		require.Equal(t, resumed[i].RepeatRule, rolledBack[i].RepeatRule, "rollback altered task %d", resumed[i].ID)
	}
}

func snapshotBackfill20261214234916(t *testing.T, x *xorm.Engine) []tasksBackfillFixture20261214234916 {
	t.Helper()
	var rows []tasksBackfillFixture20261214234916
	require.NoError(t, x.Asc("id").Find(&rows))
	return rows
}

// TestBackfillRepeatRule20261214234916_SeededSandboxPostgres runs the
// backfill against the R1-seeded sandbox postgres corpus (probes/
// r1probe/seed.sql, 29 R1SEED rows) when VIKUNJA_MIGRATION_SEED_DB=1 and
// VIKUNJA_TESTS_USE_CONFIG=1 point the test engine at the shared sandbox
// postgres. It reads and updates LIVE rows without creating or dropping
// tables, asserts the exact expected rule per R1SEED title (hardcoded,
// independent of the implementation) plus byte-level preservation of every
// other column, and restores every changed row to its pre-run state so the
// corpus stays pristine for R5.3. Run it in isolation:
//
//	VIKUNJA_MIGRATION_SEED_DB=1 go test ./pkg/migration/ -run SeededSandboxPostgres
//
// (the portable test above drops and rebuilds the tasks table, so the two
// must not share a run against the shared database).
func TestBackfillRepeatRule20261214234916_SeededSandboxPostgres(t *testing.T) {
	if os.Getenv("VIKUNJA_MIGRATION_SEED_DB") != "1" {
		t.Skip("set VIKUNJA_MIGRATION_SEED_DB=1 (with VIKUNJA_TESTS_USE_CONFIG=1) to run the backfill against the seeded sandbox postgres")
	}

	x, err := db.CreateTestEngine()
	require.NoError(t, err)

	type seedRow struct {
		ID          int64     `xorm:"bigint autoincr not null unique pk"`
		Title       string    `xorm:"TEXT not null"`
		RepeatAfter int64     `xorm:"bigint null"`
		RepeatMode  int       `xorm:"not null default 0"`
		DueDate     time.Time `xorm:"DATETIME null 'due_date'"`
		StartDate   time.Time `xorm:"DATETIME null 'start_date'"`
		EndDate     time.Time `xorm:"DATETIME null 'end_date'"`
		RepeatRule  string    `xorm:"TEXT null"`
		Updated     time.Time `xorm:"'updated'"`
	}

	var before []seedRow
	require.NoError(t, x.Asc("id").Table("tasks").Find(&before))
	require.NotEmpty(t, before, "sandbox postgres tasks table is empty")

	seeded := 0
	for _, r := range before {
		if strings.HasPrefix(r.Title, "R1SEED ") {
			seeded++
		}
	}
	require.GreaterOrEqual(t, seeded, 29, "load probes/r1probe/seed.sql into the sandbox postgres first")

	// Hardcoded expectations per R1SEED title (R1 §1 mapping table);
	// "" = the predicate must exclude the row.
	want := map[string]string{
		"R1SEED m0-secondly-1":       "FREQ=SECONDLY;INTERVAL=1",
		"R1SEED m0-secondly-90":      "FREQ=SECONDLY;INTERVAL=90",
		"R1SEED m0-3661s":            "FREQ=SECONDLY;INTERVAL=3661",
		"R1SEED m0-minutely-30":      "FREQ=MINUTELY;INTERVAL=30",
		"R1SEED m0-hourly-1":         "FREQ=HOURLY;INTERVAL=1",
		"R1SEED m0-hourly-2":         "FREQ=HOURLY;INTERVAL=2",
		"R1SEED m0-daily-1-multiday": "FREQ=DAILY;INTERVAL=1",
		"R1SEED m0-daily-2-leap":     "FREQ=DAILY;INTERVAL=2",
		"R1SEED m0-weekly-1-fold":    "FREQ=WEEKLY;INTERVAL=1",
		"R1SEED m0-weekly-2":         "FREQ=WEEKLY;INTERVAL=2",
		"R1SEED m0-daily-30":         "FREQ=DAILY;INTERVAL=30",
		"R1SEED m0-daily-31":         "FREQ=DAILY;INTERVAL=31",
		"R1SEED m0-daily-365":        "FREQ=DAILY;INTERVAL=365",
		"R1SEED m0-daily-3650-10y":   "FREQ=DAILY;INTERVAL=3650",
		"R1SEED m2-daily-1":          "FREQ=DAILY;INTERVAL=1",
		"R1SEED m2-weekly-1-nodue":   "FREQ=WEEKLY;INTERVAL=1",
		"R1SEED m1-day15":            "FREQ=MONTHLY;BYMONTHDAY=15",
		"R1SEED m1-day28":            "FREQ=MONTHLY;BYMONTHDAY=28",
		"R1SEED m1-day29":            "FREQ=MONTHLY;BYMONTHDAY=29",
		"R1SEED m1-day30":            "FREQ=MONTHLY;BYMONTHDAY=30",
		"R1SEED m1-day31":            "FREQ=MONTHLY;BYMONTHDAY=31",
		"R1SEED m1-day31-leap":       "FREQ=MONTHLY;BYMONTHDAY=31",
		"R1SEED m1-nodue":            "FREQ=MONTHLY",
		"R1SEED m1-day31-withra":     "FREQ=MONTHLY;BYMONTHDAY=31",
		"R1SEED neg-m0-ra0":          "",
		"R1SEED neg-m2-ra0":          "",
		"R1SEED prod-3199-weekly":    "FREQ=WEEKLY;INTERVAL=1",
		"R1SEED prod-3274-daily":     "FREQ=DAILY;INTERVAL=1",
		"R1SEED prod-3275-daily":     "FREQ=DAILY;INTERVAL=1",
	}

	migration := backfill20261214234916(t)
	require.NoError(t, migration.Migrate(x))

	var after []seedRow
	require.NoError(t, x.Asc("id").Table("tasks").Find(&after))
	require.Len(t, after, len(before), "row count must not change")

	changed := []int64{}
	afterByTitle := map[string]seedRow{}
	for i := range before {
		b, a := before[i], after[i]
		require.Equal(t, b.ID, a.ID)
		afterByTitle[a.Title] = a

		// Every column except repeat_rule byte-identical (R3 §4.3).
		require.Equal(t, b.Title, a.Title)
		require.Equal(t, b.RepeatAfter, a.RepeatAfter, "repeat_after changed on %d", b.ID)
		require.Equal(t, b.RepeatMode, a.RepeatMode, "repeat_mode changed on %d", b.ID)
		require.True(t, b.DueDate.Equal(a.DueDate), "due_date changed on %d", b.ID)
		require.True(t, b.StartDate.Equal(a.StartDate), "start_date changed on %d", b.ID)
		require.True(t, b.EndDate.Equal(a.EndDate), "end_date changed on %d", b.ID)
		require.True(t, b.Updated.Equal(a.Updated), "updated bumped on %d", b.ID)

		if b.RepeatRule != a.RepeatRule {
			changed = append(changed, b.ID)
			if strings.HasPrefix(b.Title, "R1SEED ") {
				require.Equal(t, want[b.Title], a.RepeatRule, "R1SEED row %q (id %d)", b.Title, b.ID)
			} else {
				// Non-corpus row (test debris from prior suite runs):
				// legitimate only if it matched the predicate with an
				// empty rule; the restore below puts it back.
				require.Empty(t, b.RepeatRule, "non-corpus row %q had a rule before the run", b.Title)
				require.NotEmpty(t, a.RepeatRule)
			}
		}
	}

	// Every R1SEED expectation fully applied, negatives included.
	for title, expected := range want {
		row, ok := afterByTitle[title]
		require.True(t, ok, "R1SEED corpus row %q missing", title)
		require.Equal(t, expected, row.RepeatRule, "R1SEED row %q", title)
	}

	// Restore: put every changed row back to its pre-run state so the
	// corpus stays pristine for R5.3.
	for _, id := range changed {
		_, err := x.Exec("UPDATE tasks SET repeat_rule = NULL WHERE id = ?", id)
		require.NoError(t, err)
	}
	var restored []seedRow
	require.NoError(t, x.Asc("id").Table("tasks").Find(&restored))
	require.Len(t, restored, len(before))
	for i := range before {
		require.Equal(t, before[i].RepeatRule, restored[i].RepeatRule, "restore failed on %d", before[i].ID)
	}
}
