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

package recurrence

import "strconv"

// LegacyIntervalToRRule maps a legacy repeat_after interval (seconds) to
// the equivalent RRULE string. It is the single source of truth shared by
// the CalDAV legacy export and the automatic repeat_rule backfill
// migration (R3 §2): backfill string == export string == migrate-on-edit
// mapping, which is what keeps export -> import -> export a fixed point.
//
// The precedence mirrors the historical caldav getRruleFromInterval
// exactly - week, day, hour, minute, then second - so every legacy
// repeat_after value in 1..MaxTaskRepeatAfterSeconds maps to an
// exactly-equivalent INTERVAL-only rule (R1 totality proof: lattice-seconds
// == repeat_after on 27 boundary values + 20000 random samples, 0
// mismatches). Sub-minute and non-divisible values land on SECONDLY, which
// the sub-daily validator lift (R2) made expressible; that is what lets
// the migration cover 100% of legacy states.
//
// A non-positive interval is not a repeating state and maps to the empty
// string ("no rule"); the migration predicate excludes those rows anyway.
func LegacyIntervalToRRule(seconds int64) string {
	const (
		minute = 60
		hour   = minute * 60
		day    = hour * 24
		week   = day * 7
	)

	if seconds <= 0 {
		return ""
	}

	switch {
	case seconds%week == 0:
		return "FREQ=WEEKLY;INTERVAL=" + strconv.FormatInt(seconds/week, 10)
	case seconds%day == 0:
		return "FREQ=DAILY;INTERVAL=" + strconv.FormatInt(seconds/day, 10)
	case seconds%hour == 0:
		return "FREQ=HOURLY;INTERVAL=" + strconv.FormatInt(seconds/hour, 10)
	case seconds%minute == 0:
		return "FREQ=MINUTELY;INTERVAL=" + strconv.FormatInt(seconds/minute, 10)
	default:
		return "FREQ=SECONDLY;INTERVAL=" + strconv.FormatInt(seconds, 10)
	}
}
