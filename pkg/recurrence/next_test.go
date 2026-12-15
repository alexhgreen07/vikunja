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
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	rr "github.com/kentonium3/rrule-go"
)

// ts parses an RFC 3339 UTC timestamp for the tables below; a malformed
// literal is a test bug and fails loudly at table construction.
func ts(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(fmt.Sprintf("bad test timestamp %q: %v", s, err))
	}
	return t
}

// nextAfterCase is one row of the NextAfter table. An empty want means the
// zero time is expected together with exhausted=true (the rule ran out).
// Chained rows (same rule, now set to the previous occurrence) pin the
// strictly-after contract at every boundary.
type nextAfterCase struct {
	name   string
	rule   string
	anchor string
	now    string
	want   string
}

// nextAfterCases is the P1 design 4.2 corpus (probe-verified identical on
// both candidate libraries, devbox 2026-12-10) plus the design's catch-up,
// early-completion, delta and truncation rows. Every #1369 wishlist item is
// covered: quarterly (MONTHLY;INTERVAL=3), semi-annual (MONTHLY;INTERVAL=6),
// annual (YEARLY), every-X-months (MONTHLY;INTERVAL=2) and fixed
// day-of-month (BYMONTHDAY=1/15/31/-1).
//
// Month-end semantics note (design 4.2): the rule path SKIPS short months
// per RFC 5545 (a 31st due date lands on March 31 after January 31, and
// plain MONTHLY from the 31st behaves the same). The legacy repeat_mode=1
// path CLAMPS instead (pkg/models addOneMonthToDate, pinned by its own
// tests); both behaviors are intentional in their own path.
var nextAfterCases = []nextAfterCase{
	// Quarterly from 2027-01-15 (wishlist item 1).
	{"quarterly/1", "FREQ=MONTHLY;INTERVAL=3", "2027-01-15T09:00:00Z", "2027-01-15T09:00:00Z", "2027-04-15T09:00:00Z"},
	{"quarterly/2", "FREQ=MONTHLY;INTERVAL=3", "2027-01-15T09:00:00Z", "2027-04-15T09:00:00Z", "2027-07-15T09:00:00Z"},
	{"quarterly/3", "FREQ=MONTHLY;INTERVAL=3", "2027-01-15T09:00:00Z", "2027-07-15T09:00:00Z", "2027-10-15T09:00:00Z"},
	{"quarterly/4", "FREQ=MONTHLY;INTERVAL=3", "2027-01-15T09:00:00Z", "2027-10-15T09:00:00Z", "2028-01-15T09:00:00Z"},
	// Semi-annual from 2027-01-15 (wishlist item 2).
	{"semiannual/1", "FREQ=MONTHLY;INTERVAL=6", "2027-01-15T09:00:00Z", "2027-01-15T09:00:00Z", "2027-07-15T09:00:00Z"},
	{"semiannual/2", "FREQ=MONTHLY;INTERVAL=6", "2027-01-15T09:00:00Z", "2027-07-15T09:00:00Z", "2028-01-15T09:00:00Z"},
	{"semiannual/3", "FREQ=MONTHLY;INTERVAL=6", "2027-01-15T09:00:00Z", "2028-01-15T09:00:00Z", "2028-07-15T09:00:00Z"},
	{"semiannual/4", "FREQ=MONTHLY;INTERVAL=6", "2027-01-15T09:00:00Z", "2028-07-15T09:00:00Z", "2029-01-15T09:00:00Z"},
	// Annual (wishlist item 3).
	{"annual/1", "FREQ=YEARLY", "2027-01-15T09:00:00Z", "2027-01-15T09:00:00Z", "2028-01-15T09:00:00Z"},
	{"annual/2", "FREQ=YEARLY", "2027-01-15T09:00:00Z", "2028-01-15T09:00:00Z", "2029-01-15T09:00:00Z"},
	{"annual/3", "FREQ=YEARLY", "2027-01-15T09:00:00Z", "2029-01-15T09:00:00Z", "2030-01-15T09:00:00Z"},
	// Every 2 months (wishlist item 4).
	{"every-2-months/1", "FREQ=MONTHLY;INTERVAL=2", "2027-01-15T09:00:00Z", "2027-01-15T09:00:00Z", "2027-03-15T09:00:00Z"},
	{"every-2-months/2", "FREQ=MONTHLY;INTERVAL=2", "2027-01-15T09:00:00Z", "2027-03-15T09:00:00Z", "2027-05-15T09:00:00Z"},
	{"every-2-months/3", "FREQ=MONTHLY;INTERVAL=2", "2027-01-15T09:00:00Z", "2027-05-15T09:00:00Z", "2027-07-15T09:00:00Z"},
	{"every-2-months/4", "FREQ=MONTHLY;INTERVAL=2", "2027-01-15T09:00:00Z", "2027-07-15T09:00:00Z", "2027-09-15T09:00:00Z"},
	// Fixed day 1st, anchor mid-month so the anchor is not an occurrence
	// (wishlist item 5, DTSTART anchoring).
	{"fixed-day-1st/1", "FREQ=MONTHLY;BYMONTHDAY=1", "2027-01-15T09:00:00Z", "2027-01-15T09:00:00Z", "2027-02-01T09:00:00Z"},
	{"fixed-day-1st/2", "FREQ=MONTHLY;BYMONTHDAY=1", "2027-01-15T09:00:00Z", "2027-02-01T09:00:00Z", "2027-03-01T09:00:00Z"},
	{"fixed-day-1st/3", "FREQ=MONTHLY;BYMONTHDAY=1", "2027-01-15T09:00:00Z", "2027-03-01T09:00:00Z", "2027-04-01T09:00:00Z"},
	{"fixed-day-1st/4", "FREQ=MONTHLY;BYMONTHDAY=1", "2027-01-15T09:00:00Z", "2027-04-01T09:00:00Z", "2027-05-01T09:00:00Z"},
	// Fixed day 15th with a late anchor (past the 15th): next month wins.
	{"fixed-day-15th-late-anchor/1", "FREQ=MONTHLY;BYMONTHDAY=15", "2027-01-20T09:00:00Z", "2027-01-20T09:00:00Z", "2027-02-15T09:00:00Z"},
	{"fixed-day-15th-late-anchor/2", "FREQ=MONTHLY;BYMONTHDAY=15", "2027-01-20T09:00:00Z", "2027-02-15T09:00:00Z", "2027-03-15T09:00:00Z"},
	{"fixed-day-15th-late-anchor/3", "FREQ=MONTHLY;BYMONTHDAY=15", "2027-01-20T09:00:00Z", "2027-03-15T09:00:00Z", "2027-04-15T09:00:00Z"},
	// Month-end 31st: short months are SKIPPED, not clamped (RFC 5545;
	// design 4.2 semantics note - the legacy monthly mode clamps instead).
	{"month-end-31st/1", "FREQ=MONTHLY;BYMONTHDAY=31", "2027-01-31T09:00:00Z", "2027-01-31T09:00:00Z", "2027-03-31T09:00:00Z"},
	{"month-end-31st/2", "FREQ=MONTHLY;BYMONTHDAY=31", "2027-01-31T09:00:00Z", "2027-03-31T09:00:00Z", "2027-05-31T09:00:00Z"},
	{"month-end-31st/3", "FREQ=MONTHLY;BYMONTHDAY=31", "2027-01-31T09:00:00Z", "2027-05-31T09:00:00Z", "2027-07-31T09:00:00Z"},
	{"month-end-31st/4", "FREQ=MONTHLY;BYMONTHDAY=31", "2027-01-31T09:00:00Z", "2027-07-31T09:00:00Z", "2027-08-31T09:00:00Z"},
	{"month-end-31st/5", "FREQ=MONTHLY;BYMONTHDAY=31", "2027-01-31T09:00:00Z", "2027-08-31T09:00:00Z", "2027-10-31T09:00:00Z"},
	// Plain MONTHLY carries DTSTART's day-of-month: same skip behavior.
	{"plain-monthly-from-jan-31/1", "FREQ=MONTHLY", "2027-01-31T09:00:00Z", "2027-01-31T09:00:00Z", "2027-03-31T09:00:00Z"},
	{"plain-monthly-from-jan-31/2", "FREQ=MONTHLY", "2027-01-31T09:00:00Z", "2027-03-31T09:00:00Z", "2027-05-31T09:00:00Z"},
	// Last day of month (BYMONTHDAY=-1, wishlist item 5 negative form).
	{"last-day/1", "FREQ=MONTHLY;BYMONTHDAY=-1", "2027-01-15T09:00:00Z", "2027-01-15T09:00:00Z", "2027-01-31T09:00:00Z"},
	{"last-day/2", "FREQ=MONTHLY;BYMONTHDAY=-1", "2027-01-15T09:00:00Z", "2027-01-31T09:00:00Z", "2027-02-28T09:00:00Z"},
	{"last-day/3", "FREQ=MONTHLY;BYMONTHDAY=-1", "2027-01-15T09:00:00Z", "2027-02-28T09:00:00Z", "2027-03-31T09:00:00Z"},
	{"last-day/4", "FREQ=MONTHLY;BYMONTHDAY=-1", "2027-01-15T09:00:00Z", "2027-03-31T09:00:00Z", "2027-04-30T09:00:00Z"},
	// Last day across a leap year: February 2028 ends on the 29th.
	{"last-day-leap/1", "FREQ=MONTHLY;BYMONTHDAY=-1", "2028-01-15T09:00:00Z", "2028-01-15T09:00:00Z", "2028-01-31T09:00:00Z"},
	{"last-day-leap/2", "FREQ=MONTHLY;BYMONTHDAY=-1", "2028-01-15T09:00:00Z", "2028-01-31T09:00:00Z", "2028-02-29T09:00:00Z"},
	{"last-day-leap/3", "FREQ=MONTHLY;BYMONTHDAY=-1", "2028-01-15T09:00:00Z", "2028-02-29T09:00:00Z", "2028-03-31T09:00:00Z"},
	// Leap Feb 29 YEARLY: non-leap years are skipped entirely.
	{"leap-feb-29-yearly/1", "FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29", "2027-03-01T09:00:00Z", "2027-03-01T09:00:00Z", "2028-02-29T09:00:00Z"},
	{"leap-feb-29-yearly/2", "FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29", "2027-03-01T09:00:00Z", "2028-02-29T09:00:00Z", "2032-02-29T09:00:00Z"},
	{"leap-feb-29-yearly/3", "FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29", "2027-03-01T09:00:00Z", "2032-02-29T09:00:00Z", "2036-02-29T09:00:00Z"},
	// Plain YEARLY anchored on Feb 29: non-leap years skipped (no clamp).
	{"yearly-from-leap-day/1", "FREQ=YEARLY", "2028-02-29T09:00:00Z", "2028-02-29T09:00:00Z", "2032-02-29T09:00:00Z"},
	{"yearly-from-leap-day/2", "FREQ=YEARLY", "2028-02-29T09:00:00Z", "2032-02-29T09:00:00Z", "2036-02-29T09:00:00Z"},
	// Plain YEARLY anchored on Feb 28: stays on the 28th, leap years too.
	{"yearly-from-feb-28/1", "FREQ=YEARLY", "2028-02-28T09:00:00Z", "2028-02-28T09:00:00Z", "2029-02-28T09:00:00Z"},
	{"yearly-from-feb-28/2", "FREQ=YEARLY", "2028-02-28T09:00:00Z", "2029-02-28T09:00:00Z", "2030-02-28T09:00:00Z"},
	{"yearly-from-feb-28/3", "FREQ=YEARLY", "2028-02-28T09:00:00Z", "2031-06-01T00:00:00Z", "2032-02-28T09:00:00Z"},
	// Weekly MO,WE,FR from a Monday anchor.
	{"weekly-mo-we-fr/1", "FREQ=WEEKLY;BYDAY=MO,WE,FR", "2027-01-04T09:00:00Z", "2027-01-04T09:00:00Z", "2027-01-06T09:00:00Z"},
	{"weekly-mo-we-fr/2", "FREQ=WEEKLY;BYDAY=MO,WE,FR", "2027-01-04T09:00:00Z", "2027-01-06T09:00:00Z", "2027-01-08T09:00:00Z"},
	{"weekly-mo-we-fr/3", "FREQ=WEEKLY;BYDAY=MO,WE,FR", "2027-01-04T09:00:00Z", "2027-01-08T09:00:00Z", "2027-01-11T09:00:00Z"},
	{"weekly-mo-we-fr/4", "FREQ=WEEKLY;BYDAY=MO,WE,FR", "2027-01-04T09:00:00Z", "2027-01-11T09:00:00Z", "2027-01-13T09:00:00Z"},
	// Weekly across a year boundary (2027-12-30 is a Thursday).
	{"weekly-year-boundary/1", "FREQ=WEEKLY;BYDAY=MO", "2027-12-30T09:00:00Z", "2027-12-30T09:00:00Z", "2028-01-03T09:00:00Z"},
	{"weekly-year-boundary/2", "FREQ=WEEKLY;BYDAY=MO", "2027-12-30T09:00:00Z", "2028-01-03T09:00:00Z", "2028-01-10T09:00:00Z"},
	// Monthly 2nd Monday.
	{"monthly-2nd-monday/1", "FREQ=MONTHLY;BYDAY=2MO", "2027-01-01T09:00:00Z", "2027-01-01T09:00:00Z", "2027-01-11T09:00:00Z"},
	{"monthly-2nd-monday/2", "FREQ=MONTHLY;BYDAY=2MO", "2027-01-01T09:00:00Z", "2027-01-11T09:00:00Z", "2027-02-08T09:00:00Z"},
	{"monthly-2nd-monday/3", "FREQ=MONTHLY;BYDAY=2MO", "2027-01-01T09:00:00Z", "2027-02-08T09:00:00Z", "2027-03-08T09:00:00Z"},
	// Monthly first Monday, anchor after January's first Monday: January
	// drops out, February wins (DTSTART anchoring).
	{"monthly-1st-monday/1", "FREQ=MONTHLY;BYDAY=+1MO", "2027-01-15T09:00:00Z", "2027-01-15T09:00:00Z", "2027-02-01T09:00:00Z"},
	{"monthly-1st-monday/2", "FREQ=MONTHLY;BYDAY=+1MO", "2027-01-15T09:00:00Z", "2027-02-01T09:00:00Z", "2027-03-01T09:00:00Z"},
	{"monthly-1st-monday/3", "FREQ=MONTHLY;BYDAY=+1MO", "2027-01-15T09:00:00Z", "2027-03-01T09:00:00Z", "2027-04-05T09:00:00Z"},
	// Last Sunday of March YEARLY.
	{"last-sunday-of-march/1", "FREQ=YEARLY;BYMONTH=3;BYDAY=-1SU", "2027-04-01T09:00:00Z", "2027-04-01T09:00:00Z", "2028-03-26T09:00:00Z"},
	{"last-sunday-of-march/2", "FREQ=YEARLY;BYMONTH=3;BYDAY=-1SU", "2027-04-01T09:00:00Z", "2028-03-26T09:00:00Z", "2029-03-25T09:00:00Z"},
	{"last-sunday-of-march/3", "FREQ=YEARLY;BYMONTH=3;BYDAY=-1SU", "2027-04-01T09:00:00Z", "2029-03-25T09:00:00Z", "2030-03-31T09:00:00Z"},
	// Last Friday monthly (BYSETPOS); the anchor is not the occurrence.
	{"last-friday-monthly/1", "FREQ=MONTHLY;BYDAY=FR;BYSETPOS=-1", "2027-01-01T09:00:00Z", "2027-01-01T09:00:00Z", "2027-01-29T09:00:00Z"},
	{"last-friday-monthly/2", "FREQ=MONTHLY;BYDAY=FR;BYSETPOS=-1", "2027-01-01T09:00:00Z", "2027-01-29T09:00:00Z", "2027-02-26T09:00:00Z"},
	{"last-friday-monthly/3", "FREQ=MONTHLY;BYDAY=FR;BYSETPOS=-1", "2027-01-01T09:00:00Z", "2027-02-26T09:00:00Z", "2027-03-26T09:00:00Z"},
	// YEARLY INTERVAL=2.
	{"yearly-interval-2/1", "FREQ=YEARLY;INTERVAL=2", "2027-01-01T09:00:00Z", "2027-01-01T09:00:00Z", "2029-01-01T09:00:00Z"},
	{"yearly-interval-2/2", "FREQ=YEARLY;INTERVAL=2", "2027-01-01T09:00:00Z", "2029-01-01T09:00:00Z", "2031-01-01T09:00:00Z"},
	{"yearly-interval-2/3", "FREQ=YEARLY;INTERVAL=2", "2027-01-01T09:00:00Z", "2031-01-01T09:00:00Z", "2033-01-01T09:00:00Z"},
	// YEARLY INTERVAL=4 anchored on a leap day: quadrennial leap years.
	{"yearly-interval-4-leap/1", "FREQ=YEARLY;INTERVAL=4", "2028-02-29T09:00:00Z", "2028-02-29T09:00:00Z", "2032-02-29T09:00:00Z"},
	{"yearly-interval-4-leap/2", "FREQ=YEARLY;INTERVAL=4", "2028-02-29T09:00:00Z", "2032-02-29T09:00:00Z", "2036-02-29T09:00:00Z"},
	// DAILY INTERVAL=2.
	{"daily-interval-2/1", "FREQ=DAILY;INTERVAL=2", "2027-01-01T09:00:00Z", "2027-01-01T09:00:00Z", "2027-01-03T09:00:00Z"},
	{"daily-interval-2/2", "FREQ=DAILY;INTERVAL=2", "2027-01-01T09:00:00Z", "2027-01-03T09:00:00Z", "2027-01-05T09:00:00Z"},
	{"daily-interval-2/3", "FREQ=DAILY;INTERVAL=2", "2027-01-01T09:00:00Z", "2027-01-05T09:00:00Z", "2027-01-07T09:00:00Z"},
	// DAILY BYHOUR=8,12 from a 09:00 anchor: the clock moves to the BY value.
	{"daily-byhour/1", "FREQ=DAILY;BYHOUR=8,12", "2027-01-01T09:00:00Z", "2027-01-01T09:00:00Z", "2027-01-01T12:00:00Z"},
	{"daily-byhour/2", "FREQ=DAILY;BYHOUR=8,12", "2027-01-01T09:00:00Z", "2027-01-01T12:00:00Z", "2027-01-02T08:00:00Z"},
	{"daily-byhour/3", "FREQ=DAILY;BYHOUR=8,12", "2027-01-01T09:00:00Z", "2027-01-02T08:00:00Z", "2027-01-02T12:00:00Z"},
	// BYMONTHDAY=30,31: February drops out, both days fire when they exist.
	{"bymonthday-30-31/1", "FREQ=MONTHLY;BYMONTHDAY=30,31", "2027-01-01T09:00:00Z", "2027-01-01T09:00:00Z", "2027-01-30T09:00:00Z"},
	{"bymonthday-30-31/2", "FREQ=MONTHLY;BYMONTHDAY=30,31", "2027-01-01T09:00:00Z", "2027-01-30T09:00:00Z", "2027-01-31T09:00:00Z"},
	{"bymonthday-30-31/3", "FREQ=MONTHLY;BYMONTHDAY=30,31", "2027-01-01T09:00:00Z", "2027-01-31T09:00:00Z", "2027-03-30T09:00:00Z"},
	// MONTHLY INTERVAL=2 from Jan 31: interval steps from the anchor month,
	// September and November 2027 have no 31st and drop out.
	{"every-2-months-from-jan-31/1", "FREQ=MONTHLY;INTERVAL=2", "2027-01-31T09:00:00Z", "2027-01-31T09:00:00Z", "2027-03-31T09:00:00Z"},
	{"every-2-months-from-jan-31/2", "FREQ=MONTHLY;INTERVAL=2", "2027-01-31T09:00:00Z", "2027-03-31T09:00:00Z", "2027-05-31T09:00:00Z"},
	{"every-2-months-from-jan-31/3", "FREQ=MONTHLY;INTERVAL=2", "2027-01-31T09:00:00Z", "2027-05-31T09:00:00Z", "2027-07-31T09:00:00Z"},
	{"every-2-months-from-jan-31/4", "FREQ=MONTHLY;INTERVAL=2", "2027-01-31T09:00:00Z", "2027-07-31T09:00:00Z", "2028-01-31T09:00:00Z"},
	// Catch-up (design P3.2): anchor three intervals in the past, the task
	// re-opens at the first future occurrence, not at every missed one.
	{"catch-up-three-intervals-past", "FREQ=MONTHLY", "2026-09-15T09:00:00Z", "2026-12-10T12:00:00Z", "2026-12-15T09:00:00Z"},
	// Early completion: now before the anchor still advances at least one
	// full occurrence past it (legacy addRepeatIntervalToTime contract).
	{"early-completion-advances-one-occurrence", "FREQ=MONTHLY;INTERVAL=3", "2027-01-15T09:00:00Z", "2027-01-10T09:00:00Z", "2027-04-15T09:00:00Z"},
	// Delta case for P4 reminders: the anchor's clock (hour, minute, second)
	// is preserved, so the completion path's newDue.Sub(oldDue) delta-shift
	// keeps every reminder at its exact offset from the new due date.
	{"delta-clock-preserved", "FREQ=MONTHLY;INTERVAL=3", "2027-01-15T09:30:45Z", "2027-01-15T09:30:45Z", "2027-04-15T09:30:45Z"},
	// Sub-second anchors truncate to second precision (DTStart contract).
	{"sub-second-anchor-truncated", "FREQ=MONTHLY", "2027-01-15T09:30:45.123456789Z", "2027-01-15T09:30:45.123456789Z", "2027-02-15T09:30:45Z"},
	// Zero now: every occurrence after the anchor qualifies.
	{"zero-now", "FREQ=MONTHLY;INTERVAL=3", "2027-01-15T09:00:00Z", "0001-01-01T00:00:00Z", "2027-04-15T09:00:00Z"},
}

// nextAfterExhaustionCases pins the "the rule ran out" contract (design
// 4.1): COUNT/UNTIL bounds, the date-only UNTIL normalization (design 6.4)
// and the rules that can never produce an occurrence.
var nextAfterExhaustionCases = []nextAfterCase{
	// DAILY COUNT=3 from 2027-01-01: two occurrences, then exhausted.
	{"daily-count-3/1", "FREQ=DAILY;COUNT=3", "2027-01-01T09:00:00Z", "2027-01-01T09:00:00Z", "2027-01-02T09:00:00Z"},
	{"daily-count-3/2", "FREQ=DAILY;COUNT=3", "2027-01-01T09:00:00Z", "2027-01-02T09:00:00Z", "2027-01-03T09:00:00Z"},
	{"daily-count-3/3", "FREQ=DAILY;COUNT=3", "2027-01-01T09:00:00Z", "2027-01-03T09:00:00Z", ""},
	// COUNT=1: the anchor is the only occurrence.
	{"daily-count-1", "FREQ=DAILY;COUNT=1", "2027-01-01T09:00:00Z", "2027-01-01T09:00:00Z", ""},
	// UNTIL entirely before the anchor: no occurrence at all.
	{"daily-until-past", "FREQ=DAILY;UNTIL=20270102T000000Z", "2027-01-02T09:00:00Z", "2027-01-02T09:00:00Z", ""},
	{"daily-until-before-anchor", "FREQ=DAILY;UNTIL=20261231T000000Z", "2027-01-01T09:00:00Z", "2027-01-01T09:00:00Z", ""},
	// Date-only UNTIL (design 6.4 pin): normalized to UTC midnight and
	// INCLUSIVE - the 2027-01-02T00:00:00Z occurrence still fires, the next
	// day does not.
	{"date-only-until-inclusive/1", "FREQ=DAILY;UNTIL=20270102", "2027-01-01T00:00:00Z", "2027-01-01T12:00:00Z", "2027-01-02T00:00:00Z"},
	{"date-only-until-inclusive/2", "FREQ=DAILY;UNTIL=20270102", "2027-01-01T00:00:00Z", "2027-01-02T00:00:00Z", ""},
	// Huge INTERVAL overflows the occurrence space: exhausted, not a hang.
	{"huge-interval", "FREQ=MONTHLY;INTERVAL=999999999", "2027-01-01T09:00:00Z", "2027-01-01T09:00:00Z", ""},
	// A rule that can never match: exhausted after the scan, not a hang.
	{"never-matches", "FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=30", "2027-01-01T09:00:00Z", "2027-01-01T09:00:00Z", ""},
}

func runNextAfterCases(t *testing.T, cases []nextAfterCase) {
	t.Helper()
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			anchor := ts(tt.anchor)
			now := ts(tt.now)

			next, exhausted, err := NextAfter(tt.rule, anchor, now)
			require.NoError(t, err)

			if tt.want == "" {
				assert.True(t, next.IsZero(), "exhausted rule must return the zero time, got %v", next)
				assert.True(t, exhausted, "exhausted rule must report exhausted=true")
				return
			}

			want := ts(tt.want)
			assert.True(t, next.Equal(want), "want %s, got %s", want.Format(time.RFC3339Nano), next.Format(time.RFC3339Nano))
			assert.False(t, exhausted, "a returned occurrence must not report exhausted")
			assert.True(t, next.After(now), "next occurrence must be strictly after now")
		})
	}
}

func TestNextAfter_Corpus(t *testing.T) {
	runNextAfterCases(t, nextAfterCases)
}

func TestNextAfter_Exhaustion(t *testing.T) {
	runNextAfterCases(t, nextAfterExhaustionCases)
}

func TestNextAfter_CrashClasses(t *testing.T) {
	// teambition/rrule-go#72 crash classes and the v1.11.1 fix classes:
	// none of these may panic or hang (design 4.2). The assertion is the
	// call plus the documented result.
	t.Run("byday-ordinal-out-of-range-is-rejected-before-expansion", func(t *testing.T) {
		// -6MO crashed teambition v1.8.2 with index out of range; P2's
		// ordinal pre-check rejects it, so the engine never expands it.
		next, exhausted, err := NextAfter("FREQ=MONTHLY;BYDAY=-6MO", ts("2027-01-01T09:00:00Z"), ts("2027-01-01T09:00:00Z"))
		require.Error(t, err)
		assert.True(t, IsErrInvalidRRule(err), "error must be ErrInvalidRRule, got %T", err)
		assert.True(t, next.IsZero())
		assert.False(t, exhausted)
	})
	t.Run("byday-fifth-weekday-finds-first-real-hit", func(t *testing.T) {
		// Jan/Feb 2027 have no 5th Monday; the first hit is 2027-03-29.
		// teambition v1.8.2 panicked here; the fork returns the hit.
		next, exhausted, err := NextAfter("FREQ=MONTHLY;BYDAY=5MO", ts("2027-01-01T09:00:00Z"), ts("2027-01-01T09:00:00Z"))
		require.NoError(t, err)
		assert.False(t, exhausted)
		assert.True(t, next.Equal(ts("2027-03-29T09:00:00Z")), "want 2027-03-29T09:00:00Z, got %v", next)
	})
	t.Run("huge-interval-terminates", func(t *testing.T) {
		next, exhausted, err := NextAfter("FREQ=MONTHLY;INTERVAL=999999999", ts("2027-01-01T09:00:00Z"), ts("2027-01-01T09:00:00Z"))
		require.NoError(t, err)
		assert.True(t, next.IsZero())
		assert.True(t, exhausted)
	})
	t.Run("never-matching-rule-terminates", func(t *testing.T) {
		next, exhausted, err := NextAfter("FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=30", ts("2027-01-01T09:00:00Z"), ts("2027-01-01T09:00:00Z"))
		require.NoError(t, err)
		assert.True(t, next.IsZero())
		assert.True(t, exhausted)
	})
	t.Run("sub-daily-crash-class-fork-behavior", func(t *testing.T) {
		// teambition#72 class 2 (unreachable BYSECOND with an odd-second
		// DTSTART returned a pre-anchor time). The sub-daily validator lift
		// (R2) makes this rule reachable; the pinned fork fixes class 2,
		// and the engine walk (skip at-or-before anchor) neutralizes any
		// residual quirk (R2 Part C: zero panics/hangs/pre-anchor leaks
		// across all 16 BY+sub-daily combinations). Odd anchor 09:01:01
		// with MINUTELY;INTERVAL=2;BYSECOND=30: the minute lattice is
		// 01,03,05,... and the first occurrence after the anchor is
		// 09:01:30 - no pre-anchor result, no panic, no hang.
		next, exhausted, err := NextAfter("FREQ=MINUTELY;INTERVAL=2;BYSECOND=30", ts("2027-01-01T09:01:01Z"), ts("2027-01-01T09:01:01Z"))
		require.NoError(t, err)
		assert.False(t, exhausted)
		assert.True(t, next.Equal(ts("2027-01-01T09:01:30Z")), "want 09:01:30Z, got %v", next)
		// Even anchor: the anchor occurrence itself is at-or-before the
		// anchor, so the walk advances to the next lattice point (R2's
		// documented 09:30:30 -> 09:32:30 behavior).
		next, exhausted, err = NextAfter("FREQ=MINUTELY;INTERVAL=2;BYSECOND=30", ts("2027-01-01T09:30:30Z"), ts("2027-01-01T09:30:30Z"))
		require.NoError(t, err)
		assert.False(t, exhausted)
		assert.True(t, next.Equal(ts("2027-01-01T09:32:30Z")), "want 09:32:30Z, got %v", next)
	})
	t.Run("zero-anchor-reanchors-to-now-without-panicking", func(t *testing.T) {
		// A zero anchor is a caller bug (P4 maps a missing due date to
		// now itself), but the library's DTSTART re-anchor keeps it safe:
		// the result lands within two days of now, never a panic or a hang.
		now := ts("2027-01-01T09:00:00Z")
		next, exhausted, err := NextAfter("FREQ=DAILY", time.Time{}, now)
		require.NoError(t, err)
		assert.False(t, exhausted)
		assert.True(t, next.After(now), "next %v must be after now %v", next.Format(time.RFC3339), now.Format(time.RFC3339))
		assert.True(t, next.Before(now.Add(48*time.Hour)), "next %v must be within 48h of now", next.Format(time.RFC3339))
	})
}

func TestNextAfter_InvalidRulePropagates(t *testing.T) {
	// Errors from the shared validation must surface unchanged (design 4.3).
	anchor := ts("2027-01-15T09:00:00Z")
	invalid := []struct{ name, rule string }{
		{"empty", ""},
		{"unknown-freq", "FREQ=BIWEEKLY"},
		{"missing-freq", "INTERVAL=2"},
		{"bymonthday-out-of-range", "FREQ=MONTHLY;BYMONTHDAY=45"},
		{"bymonthday-with-weekly", "FREQ=WEEKLY;BYMONTHDAY=15"},
		{"dtstart-line", "DTSTART:20270101T000000Z\nRRULE:FREQ=DAILY"},
		{"byday-ordinal-out-of-range", "FREQ=MONTHLY;BYDAY=-6MO"},
		{"over-length-cap", oversizedRule()},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			next, exhausted, err := NextAfter(tt.rule, anchor, anchor)
			require.Error(t, err)
			assert.True(t, IsErrInvalidRRule(err), "error must be ErrInvalidRRule, got %T", err)
			assert.True(t, next.IsZero())
			assert.False(t, exhausted)
		})
	}
}

// oversizedRule builds a rule over the length cap without a huge inline
// literal.
func oversizedRule() string {
	var b []byte
	for len(b) <= MaxRuleLength {
		b = append(b, "FREQ=DAILY;"...)
	}
	return string(b)
}

func TestNextAfter_RoundTripFixedPoint(t *testing.T) {
	// Design P3.3: for every rule, expanding the raw string and its
	// normalized (Validate) form yields the same next occurrence - the
	// canonical stored form is semantically lossless.
	seen := map[string]bool{}
	all := append(append([]nextAfterCase{}, nextAfterCases...), nextAfterExhaustionCases...)
	for _, tt := range all {
		if seen[tt.rule] {
			continue
		}
		seen[tt.rule] = true

		t.Run(tt.rule, func(t *testing.T) {
			anchor := ts(tt.anchor)
			now := ts(tt.now)

			rawNext, rawExhausted, err := NextAfter(tt.rule, anchor, now)
			require.NoError(t, err)

			normalized, err := Validate(tt.rule)
			require.NoError(t, err)

			normNext, normExhausted, err := NextAfter(normalized, anchor, now)
			require.NoError(t, err)

			assert.Equal(t, rawExhausted, normExhausted)
			assert.True(t, rawNext.Equal(normNext), "raw %v vs normalized %v (rule %q)", rawNext, normNext, normalized)
		})
	}
}

func TestNextAfter_IterationCapFallback(t *testing.T) {
	// Design 4.1 DoS guard: a DAILY rule anchored more than ~274 years in
	// the past cannot reach now within maxNextIterations; the result falls
	// back to now + the rule's first interval instead of walking forever.
	now := ts("2026-12-10T09:00:00Z")
	next, exhausted, err := NextAfter("FREQ=DAILY", ts("1700-01-01T09:00:00Z"), now)
	require.NoError(t, err)
	assert.False(t, exhausted)
	assert.True(t, next.Equal(now.AddDate(0, 0, 1)), "want %s, got %s", now.AddDate(0, 0, 1).Format(time.RFC3339), next.Format(time.RFC3339))
}

func TestFirstIntervalAfter(t *testing.T) {
	// The cap fallback uses calendar arithmetic: the wall clock survives,
	// month/year lengths are honored.
	now := ts("2026-12-10T09:00:00Z")
	options := func(freq rr.Frequency, interval int) rr.ROption {
		return rr.ROption{Freq: freq, Interval: interval}
	}

	assert.True(t, firstIntervalAfter(now, options(rr.DAILY, 0)).Equal(now.AddDate(0, 0, 1)), "missing INTERVAL defaults to 1")
	assert.True(t, firstIntervalAfter(now, options(rr.DAILY, 3)).Equal(now.AddDate(0, 0, 3)))
	assert.True(t, firstIntervalAfter(now, options(rr.WEEKLY, 2)).Equal(now.AddDate(0, 0, 14)))
	assert.True(t, firstIntervalAfter(now, options(rr.MONTHLY, 1)).Equal(now.AddDate(0, 1, 0)))
	assert.True(t, firstIntervalAfter(now, options(rr.MONTHLY, 6)).Equal(now.AddDate(0, 6, 0)))
	assert.True(t, firstIntervalAfter(now, options(rr.YEARLY, 1)).Equal(now.AddDate(1, 0, 0)))
	// Sub-daily fallback steps by the true interval (R2 item 3 / R1 D8:
	// the frozen day-step was demonstrably wrong when reachable - a 1s
	// rule jumping +1 day on cap trip).
	assert.True(t, firstIntervalAfter(now, options(rr.HOURLY, 0)).Equal(now.Add(time.Hour)), "missing INTERVAL defaults to 1")
	assert.True(t, firstIntervalAfter(now, options(rr.HOURLY, 2)).Equal(now.Add(2*time.Hour)))
	assert.True(t, firstIntervalAfter(now, options(rr.MINUTELY, 90)).Equal(now.Add(90*time.Minute)))
	assert.True(t, firstIntervalAfter(now, options(rr.SECONDLY, 1)).Equal(now.Add(time.Second)))
	assert.True(t, firstIntervalAfter(now, options(rr.SECONDLY, 45)).Equal(now.Add(45*time.Second)))
	// Month-end fallback clamps like the legacy addOneMonthToDate: Jan 31 +
	// 1 month -> Feb 28 (2026) / Feb 29 (2028), never Mar 3.
	assert.True(t, firstIntervalAfter(ts("2026-01-31T09:00:00Z"), options(rr.MONTHLY, 1)).Equal(ts("2026-02-28T09:00:00Z")))
	assert.True(t, firstIntervalAfter(ts("2028-01-31T09:00:00Z"), options(rr.MONTHLY, 1)).Equal(ts("2028-02-29T09:00:00Z")))
	// Yearly clamps too: Feb 29 + 1 year -> Feb 28 of the next (non-leap) year.
	assert.True(t, firstIntervalAfter(ts("2028-02-29T09:00:00Z"), options(rr.YEARLY, 1)).Equal(ts("2029-02-28T09:00:00Z")))
	// Clock and location survive the fallback.
	clockPreserved := time.Date(2026, 12, 10, 23, 59, 58, 0, time.UTC)
	assert.True(t, firstIntervalAfter(clockPreserved, options(rr.DAILY, 1)).Equal(clockPreserved.AddDate(0, 0, 1)))
	assert.True(t, firstIntervalAfter(clockPreserved, options(rr.MINUTELY, 30)).Equal(clockPreserved.Add(30*time.Minute)))
	assert.True(t, firstIntervalAfter(clockPreserved, options(rr.SECONDLY, 90)).Equal(clockPreserved.Add(90*time.Second)))
}

func BenchmarkNextAfter_QuarterlyTenYearAnchor(b *testing.B) {
	// Design P3.4: the DoS story with numbers - a quarterly rule from a
	// 10-year-old anchor (a ~40-occurrence catch-up walk) per completion.
	anchor := ts("2016-12-10T09:00:00Z")
	now := ts("2026-12-10T09:00:00Z")

	next, exhausted, err := NextAfter("FREQ=MONTHLY;INTERVAL=3", anchor, now)
	if err != nil || exhausted || !next.Equal(ts("2027-03-10T09:00:00Z")) {
		b.Fatalf("unexpected: next=%v exhausted=%v err=%v", next, exhausted, err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, err := NextAfter("FREQ=MONTHLY;INTERVAL=3", anchor, now); err != nil {
			b.Fatal(err)
		}
	}
}
