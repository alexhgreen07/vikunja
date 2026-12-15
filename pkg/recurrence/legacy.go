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

// LegacyIntervalToRRule maps a legacy repeat_after interval (seconds) to the
// equivalent RRULE string. Single source of truth shared by the CalDAV legacy
// export and the repeat_rule backfill migration (R3 §2), keeping
// export -> import -> export a fixed point. Precedence mirrors the historical
// caldav getRruleFromInterval (week, day, hour, minute, second): every value
// in 1..MaxTaskRepeatAfterSeconds maps to an exactly-equivalent INTERVAL-only
// rule (R1 totality: 27 boundary + 20000 random samples, 0 mismatches);
// sub-minute/non-divisible values land on SECONDLY (R2 validator lift) for
// 100% legacy coverage. Non-positive -> "" (migration predicate excludes).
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
