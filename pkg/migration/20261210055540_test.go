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
	"slices"
	"testing"
	"time"

	"code.vikunja.io/api/pkg/db"

	"github.com/stretchr/testify/require"
	"src.techknowlogick.com/xormigrate"
	"xorm.io/xorm"
	"xorm.io/xorm/schemas"
)

// tasksBefore20261210055540 is a fixture subset of the tasks table as it
// exists before the repeat_rule migration: legacy recurrence columns plus
// indexed and unique constraints whose preservation the migration must not
// break (the v2.4.0 partialSync regression, issue #3244).
type tasksBefore20261210055540 struct {
	ID          int64     `xorm:"bigint autoincr not null unique pk"`
	Title       string    `xorm:"TEXT not null"`
	ProjectID   int64     `xorm:"bigint INDEX not null"`
	Done        bool      `xorm:"INDEX null"`
	DueDate     time.Time `xorm:"DATETIME INDEX null 'due_date'"`
	RepeatAfter int64     `xorm:"bigint INDEX null"`
	RepeatMode  int       `xorm:"not null default 0"`
}

func (tasksBefore20261210055540) TableName() string { return "tasks" }

// tasksAfter20261210055540 is the full-row struct the migrated table is read
// back with; it declares every column, the migration bean only the new one.
type tasksAfter20261210055540 struct {
	ID          int64     `xorm:"bigint autoincr not null unique pk"`
	Title       string    `xorm:"TEXT not null"`
	ProjectID   int64     `xorm:"bigint INDEX not null"`
	Done        bool      `xorm:"INDEX null"`
	DueDate     time.Time `xorm:"DATETIME INDEX null 'due_date'"`
	RepeatAfter int64     `xorm:"bigint INDEX null"`
	RepeatMode  int       `xorm:"not null default 0"`
	RepeatRule  string    `xorm:"TEXT null"`
}

func (tasksAfter20261210055540) TableName() string { return "tasks" }

func TestTasksRepeatRule20261210055540(t *testing.T) {
	x, err := db.CreateTestEngine()
	require.NoError(t, err)

	before := tasksBefore20261210055540{}
	t.Cleanup(func() { require.NoError(t, x.DropTables(before)) })
	require.NoError(t, x.DropTables(before))
	require.NoError(t, x.Sync2(before))

	// A legacy repeating row and a plain row; the migration must not backfill.
	_, err = x.Insert(
		&tasksBefore20261210055540{ID: 1, Title: "legacy repeating", ProjectID: 1, RepeatAfter: 3600},
		&tasksBefore20261210055540{ID: 2, Title: "plain", ProjectID: 1},
	)
	require.NoError(t, err)

	beforeMeta := tableMeta20261210055540(t, x, "tasks")

	idx := slices.IndexFunc(migrations, func(m *xormigrate.Migration) bool { return m.ID == "20261210055540" })
	require.NotEqual(t, -1, idx)
	require.NoError(t, migrations[idx].Migrate(x))

	afterMeta := tableMeta20261210055540(t, x, "tasks")

	// Nothing dropped: every pre-existing column and index survives, unique
	// ones especially.
	for _, column := range beforeMeta.ColumnsSeq() {
		require.NotNilf(t, afterMeta.GetColumn(column), "migration dropped column tasks.%s", column)
	}
	for indexName, index := range beforeMeta.Indexes {
		preserved, found := afterMeta.Indexes[indexName]
		require.Truef(t, found, "migration dropped index %s on tasks", indexName)
		require.Equal(t, index.Type, preserved.Type)
		require.Equal(t, index.Cols, preserved.Cols)
	}

	// The new column exists.
	require.NotNilf(t, afterMeta.GetColumn("repeat_rule"), "migration did not add column tasks.repeat_rule")

	// Existing rows read back with the empty default; no backfill.
	got := &tasksAfter20261210055540{}
	found, err := x.ID(1).Get(got)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "legacy repeating", got.Title)
	require.Equal(t, int64(3600), got.RepeatAfter)
	require.Empty(t, got.RepeatRule)
}

func tableMeta20261210055540(t *testing.T, x *xorm.Engine, table string) *schemas.Table {
	t.Helper()
	metas, err := x.DBMetas()
	require.NoError(t, err)
	for _, meta := range metas {
		if meta.Name == table {
			return meta
		}
	}
	require.FailNowf(t, "table not found", "%s table not found", table)
	return nil
}
