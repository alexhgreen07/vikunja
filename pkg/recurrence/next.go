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

import (
	"time"

	"code.vikunja.io/api/pkg/log"

	rr "github.com/kentonium3/rrule-go"
)

// maxNextIterations caps the occurrence walk in NextAfter (design 4.1 DoS
// guard, precedent GHSA-r4fg-73rc-hhh7). With FREQ >= DAILY every step
// advances at least one day, so the cap only trips for anchors more than
// ~274 years in the past; on cap hit NextAfter falls back to one rule
// interval past now instead of walking forever.
const maxNextIterations = 100000

// NextAfter computes the next occurrence of rule strictly after now,
// anchored at the task's reference date (design 4.1 completion contract):
//
//   - The rule is validated first (validateAndParse); an invalid rule
//     returns its ErrInvalidRRule unchanged.
//   - The anchor becomes DTSTART in UTC (design 4.3): occurrences are
//     computed on the anchor's UTC wall clock, deterministic across servers
//     regardless of the offset a client sent. Vikunja stores and serves due
//     dates as UTC instants, so the returned time is UTC.
//   - The walk always advances at least one occurrence past the anchor,
//     even when the task is marked done before its due date, mirroring the
//     legacy addRepeatIntervalToTime contract. Occurrences at or before the
//     anchor are skipped; the first occurrence strictly after now is
//     returned.
//   - A task marked done late re-opens at the next future occurrence, not
//     at every missed past occurrence (catch-up).
//   - When COUNT/UNTIL is exhausted (or the rule can never match), the zero
//     time is returned with exhausted=true: the rule ran out, the task is
//     finally done and must not re-open.
//   - If the walk hits maxNextIterations without passing now, the result is
//     now advanced by the rule's first full interval (design 4.1 fallback)
//     and the condition is logged.
//
// The walk is a single pass over the rule's iterator, skipping occurrences
// at or before the anchor. That is semantically identical to repeatedly
// calling rule.After(current, false) from the anchor (verified case-by-case
// in next_test.go) but costs O(occurrences) instead of O(occurrences^2):
// After builds a fresh iterator from DTSTART per call, so a repeated-After
// walk could never bound its own work and would defeat the DoS guard the
// iteration cap exists for.
//
// Month-end rules SKIP short months per RFC 5545 (a 31st due date lands on
// March 31 after January 31); the legacy repeat_mode=1 path CLAMPS instead
// (addOneMonthToDate). Both behaviors are intentional in their own path
// (design 4.2).
func NextAfter(rule string, anchor, now time.Time) (next time.Time, exhausted bool, err error) {
	parsed, _, err := validateAndParse(rule)
	if err != nil {
		return time.Time{}, false, err
	}

	anchorUTC := anchor.UTC()
	parsed.DTStart(anchorUTC)

	iterator := parsed.Iterator()
	for steps := 0; ; steps++ {
		if steps >= maxNextIterations {
			fallback := firstIntervalAfter(now, parsed.OrigOptions)
			// The logger is not initialized in every context (unit tests,
			// early bootstrap); log when there is one, per pkg/mail's guard.
			if log.IsInitialized() {
				log.Errorf("[RECURRENCE] occurrence walk hit the %d-iteration cap for rule %q anchored at %s; falling back to %s", maxNextIterations, rule, anchorUTC.Format(time.RFC3339), fallback.Format(time.RFC3339))
			}
			return fallback, false, nil
		}

		occurrence, ok := iterator()
		if !ok {
			// COUNT/UNTIL exhausted or the rule can never match: the zero
			// time means "the rule ran out" (design 4.1).
			return time.Time{}, true, nil
		}

		if !occurrence.After(anchorUTC) {
			// At or before the anchor: mirror the After(anchor, false)
			// start so a task done early still advances one full
			// occurrence past its due date.
			continue
		}

		if occurrence.After(now) {
			return occurrence, false, nil
		}
		// At or before now: catch up to the next future occurrence.
	}
}

// firstIntervalAfter advances now by the rule's first full interval
// (INTERVAL x the FREQ unit, minimum 1). It is the NextAfter fallback for
// when the iteration cap trips (design 4.1). Month and year steps clamp the
// day of month to the target month's last day (Jan 31 + 1 month -> Feb 28/29,
// the legacy addOneMonthToDate convention) instead of normalizing into the
// following month (time.AddDate would give Mar 3); the wall clock survives.
func firstIntervalAfter(now time.Time, options rr.ROption) time.Time {
	interval := options.Interval
	if interval < 1 {
		interval = 1
	}

	switch options.Freq {
	case rr.YEARLY:
		return addCalendarMonths(now, 12*interval)
	case rr.MONTHLY:
		return addCalendarMonths(now, interval)
	case rr.WEEKLY:
		return now.AddDate(0, 0, 7*interval)
	case rr.DAILY:
		return now.AddDate(0, 0, interval)
	case rr.HOURLY, rr.MINUTELY, rr.SECONDLY:
		// Unreachable: Validate rejects sub-daily rules (design 3.4.3).
		// The day step keeps the fallback total should the allowed set
		// ever grow.
		return now.AddDate(0, 0, interval)
	default:
		return now.AddDate(0, 0, interval)
	}
}

// addCalendarMonths advances t by the given number of calendar months,
// clamping the day of month to the target month's last day (Jan 31 + 1 ->
// Feb 28/29) rather than letting time.AddDate normalize into the following
// month. Same convention as the legacy addOneMonthToDate, generalized to n
// months and honoring t's location and clock.
func addCalendarMonths(t time.Time, months int) time.Time {
	y, m, d := t.Date()
	targetMonth := m + time.Month(months)
	// Day 0 of the month after the target month is its last day.
	if lastDay := time.Date(y, targetMonth+1, 0, 0, 0, 0, 0, t.Location()).Day(); d > lastDay {
		d = lastDay
	}
	return time.Date(y, targetMonth, d, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
}
