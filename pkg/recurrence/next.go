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

const maxNextIterations = 100000

func NextAfter(rule string, anchor, now time.Time) (next time.Time, exhausted bool, err error) {
	parsed, _, err := validateAndParse(rule)
	if err != nil {
		return time.Time{}, false, err
	}

	anchorUTC := anchor.UTC()

	if d, ok := intervalOnlySubDailyDuration(parsed.OrigOptions); ok {
		// Mirror the library's whole-second DTSTART truncation so the fast path and the walk agree.
		return legacyIntervalNext(now, anchorUTC.Truncate(time.Second), d), false, nil
	}

	parsed.DTStart(anchorUTC)

	iterator := parsed.Iterator()
	for steps := 0; ; steps++ {
		if steps >= maxNextIterations {
			fallback := firstIntervalAfter(now, parsed.OrigOptions)
			if log.IsInitialized() {
				log.Errorf("[RECURRENCE] occurrence walk hit the %d-iteration cap for rule %q anchored at %s; falling back to %s", maxNextIterations, rule, anchorUTC.Format(time.RFC3339), fallback.Format(time.RFC3339))
			}
			return fallback, false, nil
		}

		occurrence, ok := iterator()
		if !ok {
			return time.Time{}, true, nil
		}

		if !occurrence.After(anchorUTC) {
			continue
		}

		if occurrence.After(now) {
			return occurrence, false, nil
		}
	}
}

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
		return now.Add(subDailyIntervalDuration(options))
	default:
		return now.AddDate(0, 0, interval)
	}
}

func legacyIntervalNext(now, anchor time.Time, interval time.Duration) time.Time {
	if !anchor.Before(now) {
		return anchor.Add(interval)
	}

	// time.Time.Sub saturates at MaxInt64 ns (~292 years); treat that as a pathologically old anchor.
	diff := now.Sub(anchor)
	if diff == math.MaxInt64 {
		return now.Add(interval)
	}

	intervals := int64(diff/interval) + 1

	if intervals > math.MaxInt64/int64(interval) {
		return now.Add(interval)
	}

	return anchor.Add(time.Duration(intervals) * interval)
}

func intervalOnlySubDailyDuration(options rr.ROption) (time.Duration, bool) {
	if options.Freq < rr.HOURLY {
		return 0, false
	}
	if !intervalOnlyParts(options) {
		return 0, false
	}

	d := subDailyIntervalDuration(options)
	if d == time.Duration(math.MaxInt64) {
		// A saturated product means a gigantic interval: keep the walk.
		return 0, false
	}
	return d, true
}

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
		return 0, false
	default:
		return 0, false
	}

	if interval > int(math.MaxInt64/int64(unit)) {
		return 0, false
	}
	return time.Duration(interval) * unit, true
}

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
		return time.Duration(math.MaxInt64)
	default:
		return time.Duration(math.MaxInt64)
	}

	if interval > int(math.MaxInt64/int64(unit)) {
		return time.Duration(math.MaxInt64)
	}
	return time.Duration(interval) * unit
}

func addCalendarMonths(t time.Time, months int) time.Time {
	y, m, d := t.Date()
	targetMonth := m + time.Month(months)
	// Day 0 of the month after the target month is its last day.
	if lastDay := time.Date(y, targetMonth+1, 0, 0, 0, 0, 0, t.Location()).Day(); d > lastDay {
		d = lastDay
	}
	return time.Date(y, targetMonth, d, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
}
