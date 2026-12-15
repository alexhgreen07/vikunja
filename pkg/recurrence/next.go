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
	"math"
	"time"

	"code.vikunja.io/api/pkg/log"

	rr "github.com/kentonium3/rrule-go"
)

// maxNextIterations caps the occurrence walk in NextAfter (design 4.1 DoS
// guard, precedent GHSA-r4fg-73rc-hhh7). With FREQ >= DAILY every step
// advances at least one day, so the cap only trips for anchors more than
// ~274 years in the past. Sub-daily frequencies step finer (a SECONDLY;1
// walk covers ~27.8h, MINUTELY;1 ~69.4d, HOURLY;1 ~11.4y of anchor age),
// but the closed-form fast path in NextAfter makes the cap unreachable for
// INTERVAL-only sub-daily rules - every shape the legacy migration writes.
// On cap hit NextAfter falls back to one rule interval past now instead of
// walking forever.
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
//   - Plain INTERVAL-only sub-daily rules (FREQ=HOURLY/MINUTELY/SECONDLY
//     with no BY, COUNT or UNTIL part) short-circuit to the closed-form
//     absolute-elapsed computation the legacy engine performs (O(1), exact
//     legacy parity, iteration cap unreachable); every other rule takes the
//     walk below.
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

	// Closed-form fast path (R2 design item 4, R1 D8): a plain
	// INTERVAL-only sub-daily rule is pure absolute-elapsed arithmetic -
	// the same computation the legacy addRepeatIntervalToTime performs -
	// so the answer is O(1) and the iteration cap is unreachable for every
	// shape the legacy migration writes. R2 Part A proved the walk and the
	// legacy computation agree on 980 cases across both Toronto DST
	// transitions; next_subdaily_test.go pins fast-path == walk == legacy
	// on the compressed grid. Rules carrying BY/COUNT/UNTIL parts, and all
	// FREQ >= DAILY rules, keep the walk below.
	if d, ok := intervalOnlySubDailyDuration(parsed.OrigOptions); ok {
		// The library truncates DTSTART to whole seconds; mirror that so
		// the fast path and the walk agree bit-for-bit.
		return legacyIntervalNext(now, anchorUTC.Truncate(time.Second), d), false, nil
	}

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
		// Per-unit stepping (R2 item 3 / R1 D8 - mandatory fix): the
		// fallback advances now by the rule's actual sub-daily interval,
		// absolute-elapsed per the DST contract. The frozen day-step here
		// was demonstrably wrong when reachable (a 1s rule jumping +1 day
		// on cap trip). The closed-form fast path in NextAfter makes this
		// unreachable for INTERVAL-only sub-daily rules, but BY-carrying
		// sub-daily rules can still trip the cap and must step by their
		// true interval.
		return now.Add(subDailyIntervalDuration(options))
	default:
		return now.AddDate(0, 0, interval)
	}
}

// legacyIntervalNext computes the first occurrence of an absolute-elapsed
// lattice (anchor + k*interval, k >= 1) strictly after now - the exact
// computation the legacy addRepeatIntervalToTime performs (pkg/models),
// which is why migrated shapes keep bit-identical completion arithmetic
// (R1 P1/P4, R2 Part A). The DST contract is absolute-elapsed (R2
// decision 2): with a UTC anchor the lattice is pure UTC-civil arithmetic,
// so DST transitions in any display timezone cannot distort it - the
// repeated wall hour yields two occurrences one absolute interval apart,
// a skipped wall hour simply does not appear.
func legacyIntervalNext(now, anchor time.Time, interval time.Duration) time.Time {
	// Always advance at least one interval, even when the anchor is at or
	// after now (early completion), mirroring the legacy contract.
	if !anchor.Before(now) {
		return anchor.Add(interval)
	}

	// time.Time.Sub saturates at math.MaxInt64 nanoseconds (~292 years);
	// for pathologically old anchors fall back to one interval past now,
	// exactly like the legacy helper.
	diff := now.Sub(anchor)
	if diff == math.MaxInt64 {
		return now.Add(interval)
	}

	intervals := int64(diff/interval) + 1

	// Guard against int64 overflow when multiplying intervals by the
	// interval; the saturated fallback bounds the result.
	if intervals > math.MaxInt64/int64(interval) {
		return now.Add(interval)
	}

	return anchor.Add(time.Duration(intervals) * interval)
}

// intervalOnlySubDailyDuration reports the absolute duration of a plain
// sub-daily rule: FREQ=HOURLY/MINUTELY/SECONDLY with no BY, COUNT or UNTIL
// part. Those rules are exactly the shapes the legacy migration writes
// (R1 mapping table rows 1-5) and their occurrence lattice is
// anchor + k*(INTERVAL x unit), computable in closed form. Any additional
// part - or any FREQ >= DAILY - returns false and keeps the iterator walk.
func intervalOnlySubDailyDuration(options rr.ROption) (time.Duration, bool) {
	if options.Freq < rr.HOURLY {
		return 0, false
	}
	if !intervalOnlyParts(options) {
		return 0, false
	}

	d := subDailyIntervalDuration(options)
	if d == time.Duration(math.MaxInt64) {
		// A gigantic INTERVAL would saturate the duration product; such
		// rules keep the walk (they exhaust the library's year space or
		// trip the cap with the per-unit fallback).
		return 0, false
	}
	return d, true
}

// intervalOnlyParts reports whether a rule carries nothing beyond FREQ and
// INTERVAL: no BY part, no COUNT, no UNTIL.
func intervalOnlyParts(options rr.ROption) bool {
	return len(options.Bysetpos) == 0 &&
		len(options.Bymonth) == 0 &&
		len(options.Bymonthday) == 0 &&
		len(options.Byyearday) == 0 &&
		len(options.Byweekno) == 0 &&
		len(options.Byweekday) == 0 &&
		len(options.Byhour) == 0 &&
		len(options.Byminute) == 0 &&
		len(options.Bysecond) == 0 &&
		len(options.Byeaster) == 0 &&
		options.Count == 0 &&
		options.Until.IsZero()
}

// intervalOnlyLatticeStep returns the lattice step (INTERVAL x FREQ unit)
// of an INTERVAL-only rule for the fixed-length frequencies (SECONDLY
// through WEEKLY), and false for calendar-stepped frequencies
// (MONTHLY/YEARLY), rules carrying extra parts, or steps that would
// overflow. The migration only ever writes SECONDLY..WEEKLY shapes; the
// helper is total so the test oracles can use it for every lattice rule.
func intervalOnlyLatticeStep(options rr.ROption) (time.Duration, bool) {
	if !intervalOnlyParts(options) {
		return 0, false
	}

	interval := options.Interval
	if interval < 1 {
		interval = 1
	}

	var unit time.Duration
	switch options.Freq {
	case rr.HOURLY:
		unit = time.Hour
	case rr.MINUTELY:
		unit = time.Minute
	case rr.SECONDLY:
		unit = time.Second
	case rr.WEEKLY:
		unit = 7 * 24 * time.Hour
	case rr.DAILY:
		unit = 24 * time.Hour
	case rr.MONTHLY, rr.YEARLY:
		// Calendar steps, not a fixed duration.
		return 0, false
	default:
		return 0, false
	}

	if interval > int(math.MaxInt64/int64(unit)) {
		return 0, false
	}
	return time.Duration(interval) * unit, true
}

// subDailyIntervalDuration returns INTERVAL x the FREQ unit for a sub-daily
// frequency (absolute-elapsed per the R2 DST contract), saturating at
// math.MaxInt64 nanoseconds instead of wrapping on overflow. The sentinel
// is unambiguous: the guard below keeps every in-range product strictly
// below math.MaxInt64.
func subDailyIntervalDuration(options rr.ROption) time.Duration {
	interval := options.Interval
	if interval < 1 {
		interval = 1
	}

	var unit time.Duration
	switch options.Freq {
	case rr.HOURLY:
		unit = time.Hour
	case rr.MINUTELY:
		unit = time.Minute
	case rr.SECONDLY:
		unit = time.Second
	case rr.YEARLY, rr.MONTHLY, rr.WEEKLY, rr.DAILY:
		// Unreachable: callers gate on Freq >= HOURLY (the sub-daily
		// set). Saturating keeps the function total should that ever
		// change; a calendar step has no fixed unit here.
		return time.Duration(math.MaxInt64)
	default:
		return time.Duration(math.MaxInt64)
	}

	if interval > int(math.MaxInt64/int64(unit)) {
		return time.Duration(math.MaxInt64)
	}
	return time.Duration(interval) * unit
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
