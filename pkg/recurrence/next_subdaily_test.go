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

// R2 sub-daily corpus (design items 3-8, R1 D8). Three oracles pin the
// engine from every side:
//
//   - legacyAddRepeatInterval replicates pkg/models addRepeatIntervalToTime
//     (the frozen-branch legacy computation the migration must preserve).
//     R2 Part A proved walk == legacy on 980 cases across both Toronto DST
//     transitions; engine == oracle here proves the fast path equals the
//     legacy computation, which is the migration's non-corruption guarantee.
//   - walkReplica re-runs the NextAfter iterator walk WITHOUT the
//     closed-form fast path. engine == walkReplica proves the fast path
//     never misfires (e.g. on BY/COUNT/UNTIL-carrying sub-daily rules that
//     must keep the walk) and agrees with the walk everywhere the walk
//     completes.
//   - The golden tables pin exact instants from the R2 probe log (DST
//     edges, lattice preservation, exhaustion, chained completions).

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	rr "github.com/kentonium3/rrule-go"
)

// legacyAddRepeatInterval replicates pkg/models addRepeatIntervalToTime
// exactly (frozen branch e3cea6cc08): advance t by whole multiples of the
// duration until strictly after now, always at least one interval, with the
// saturating fallbacks for ancient t.
func legacyAddRepeatInterval(now, t time.Time, duration time.Duration) time.Time {
	if duration <= 0 {
		return t
	}
	if !t.Before(now) {
		return t.Add(duration)
	}
	diff := now.Sub(t)
	if diff == math.MaxInt64 {
		return now.Add(duration)
	}
	intervals := int64(diff/duration) + 1
	if intervals > math.MaxInt64/int64(duration) {
		return now.Add(duration)
	}
	return t.Add(time.Duration(intervals) * duration)
}

// walkReplica re-runs the NextAfter iterator walk exactly as the engine
// does, minus the closed-form fast path (same package: shared
// validateAndParse, library iterator, cap and fallback). Used to prove the
// fast path agrees with the walk bit-for-bit wherever the walk completes.
func walkReplica(t *testing.T, rule string, anchor, now time.Time) (time.Time, bool) {
	t.Helper()
	parsed, _, err := validateAndParse(rule)
	require.NoError(t, err)

	anchorUTC := anchor.UTC()
	parsed.DTStart(anchorUTC)

	iterator := parsed.Iterator()
	for steps := 0; ; steps++ {
		if steps >= maxNextIterations {
			return firstIntervalAfter(now, parsed.OrigOptions), false
		}
		occurrence, ok := iterator()
		if !ok {
			return time.Time{}, true
		}
		if !occurrence.After(anchorUTC) {
			continue
		}
		if occurrence.After(now) {
			return occurrence, false
		}
	}
}

// subDailyIntervalOnlyRules are the plain INTERVAL-only shapes (fast-path
// eligible): every legacy repeat_after mapping plus boundaries. Each row is
// checked against BOTH oracles: engine == walkReplica and engine == the
// legacy lattice computation.
var subDailyIntervalOnlyRules = []string{
	"FREQ=SECONDLY;INTERVAL=1",
	"FREQ=SECONDLY;INTERVAL=45",
	"FREQ=SECONDLY;INTERVAL=90",
	"FREQ=SECONDLY;INTERVAL=3661",
	"FREQ=SECONDLY;INTERVAL=315360000",
	"FREQ=MINUTELY;INTERVAL=5",
	"FREQ=MINUTELY;INTERVAL=90",
	"FREQ=HOURLY;INTERVAL=1",
	"FREQ=HOURLY;INTERVAL=2",
	"FREQ=HOURLY;INTERVAL=6",
	"FREQ=DAILY;INTERVAL=1",
	"FREQ=DAILY;INTERVAL=2",
	"FREQ=DAILY;INTERVAL=3650",
	"FREQ=WEEKLY;INTERVAL=1",
}

// subDailyWalkRules carry BY/COUNT/UNTIL parts, so the fast path must NOT
// fire and the engine must equal the walk exactly.
var subDailyWalkRules = []string{
	"FREQ=MINUTELY;INTERVAL=2;BYSECOND=30",
	"FREQ=HOURLY;BYMINUTE=0,30",
	"FREQ=MINUTELY;BYHOUR=9,17",
	"FREQ=SECONDLY;BYSECOND=0",
	"FREQ=HOURLY;BYDAY=MO,WE,FR",
	"FREQ=SECONDLY;INTERVAL=90;COUNT=5",
	"FREQ=SECONDLY;INTERVAL=90;UNTIL=20270601T000000Z",
	"FREQ=MINUTELY;INTERVAL=5;COUNT=3",
}

// parityAnchors and parityNowOffsets build the compressed R2 Part A grid:
// odd minute/second anchors, a leap-day anchor, both Toronto transition
// days, a month-end anchor, and now-offsets spanning before-anchor /
// on-lattice / between-lattice / after-anchor.
var parityAnchors = []time.Time{
	ts("2027-01-15T09:30:45Z"), // odd minute/second (R2 shape)
	ts("2024-02-29T23:45:10Z"), // leap day
	ts("2026-11-01T04:00:00Z"), // Toronto fall-back day
	ts("2026-03-08T05:00:00Z"), // Toronto spring-forward day
	ts("2027-06-30T23:30:00Z"), // month-end
}

var parityNowOffsets = []time.Duration{
	-48 * time.Hour,
	-1 * time.Hour,
	0,
	1 * time.Second,
	59 * time.Second,
	60 * time.Second,
	61 * time.Second,
	90 * time.Second,
	3599 * time.Second,
	3600 * time.Second,
	3601 * time.Second,
	2 * time.Hour,
	26 * time.Hour, // crosses a transition for the DST anchors
}

// walkCompletes reports whether the iterator walk for rule from anchor to
// now stays under maxNextIterations; rows that would trip the cap live in
// TestNextAfter_SubDailyCapBehavior instead (the fast path changes the
// answer there, by design: exact instead of fallback).
func walkCompletes(t *testing.T, rule string, anchor, now time.Time) bool {
	t.Helper()
	parsed, _, err := validateAndParse(rule)
	require.NoError(t, err)
	options := parsed.OrigOptions

	// BY/COUNT/UNTIL-carrying rules: estimate from the FREQ unit (a
	// conservative lower bound on the step size); the cap rows in this
	// suite are all INTERVAL-only, so this only guards the grid.
	d, ok := intervalOnlyLatticeStep(options)
	if !ok {
		interval := options.Interval
		if interval < 1 {
			interval = 1
		}
		switch options.Freq {
		case rr.SECONDLY:
			d = time.Duration(interval) * time.Second
		case rr.MINUTELY:
			d = time.Duration(interval) * time.Minute
		case rr.HOURLY:
			d = time.Duration(interval) * time.Hour
		case rr.WEEKLY:
			d = time.Duration(interval) * 7 * 24 * time.Hour
		case rr.DAILY, rr.MONTHLY, rr.YEARLY:
			// Calendar-stepped frequencies land in the 24h bucket: their
			// real steps are >= 24h, so the estimate over-counts steps
			// and stays conservative.
			d = time.Duration(interval) * 24 * time.Hour
		}
	}
	if !now.After(anchor) {
		// Early completion: the first occurrence past the anchor is
		// returned immediately, one step.
		return true
	}
	return int64(now.Sub(anchor)/d) <= maxNextIterations
}

// TestNextAfter_SubDailyFastPathEqualsWalk pins that NextAfter (with its
// closed-form fast path) agrees with the pure iterator walk on the whole
// grid: fast-path-eligible rules where the walk completes, and BY/COUNT/
// UNTIL-carrying rules everywhere (the fast path must never misfire there).
func TestNextAfter_SubDailyFastPathEqualsWalk(t *testing.T) {
	for _, rule := range append(append([]string{}, subDailyIntervalOnlyRules...), subDailyWalkRules...) {
		for _, anchor := range parityAnchors {
			for _, off := range parityNowOffsets {
				now := anchor.Add(off)
				if !walkCompletes(t, rule, anchor, now) {
					continue // cap-era row: TestNextAfter_SubDailyCapBehavior
				}

				t.Run(rule+"/"+anchor.Format("20060102T150405Z")+"/"+off.String(), func(t *testing.T) {
					engineNext, engineExhausted, err := NextAfter(rule, anchor, now)
					require.NoError(t, err)

					walkNext, walkExhausted := walkReplica(t, rule, anchor, now)
					assert.Equal(t, walkExhausted, engineExhausted, "exhaustion must match the walk")
					assert.True(t, engineNext.Equal(walkNext), "fast path/walk mismatch: engine %v vs walk %v", engineNext, walkNext)

					if !engineExhausted {
						assert.True(t, engineNext.After(now), "next must be strictly after now")
					}
				})
			}
		}
	}
}

// TestNextAfter_SubDailyEqualsLegacy checks the migration guarantee: for
// every INTERVAL-only shape (exactly what the backfill writes), the engine
// returns the legacy addRepeatIntervalToTime answer - the lattice the
// pre-migration engine would have produced.
func TestNextAfter_SubDailyEqualsLegacy(t *testing.T) {
	for _, rule := range subDailyIntervalOnlyRules {
		parsed, _, err := validateAndParse(rule)
		require.NoError(t, err)
		options := parsed.OrigOptions
		d, ok := intervalOnlyLatticeStep(options)
		require.True(t, ok, "rule %q must be a plain lattice", rule)
		if strings.Contains(rule, "SECONDLY") || strings.Contains(rule, "MINUTELY") || strings.Contains(rule, "HOURLY") {
			_, fastOK := intervalOnlySubDailyDuration(options)
			require.True(t, fastOK, "sub-daily rule %q must be fast-path eligible", rule)
		}

		for _, anchor := range parityAnchors {
			for _, off := range parityNowOffsets {
				now := anchor.Add(off)
				// The fast path is O(1): no cap concern, every row runs.
				t.Run(rule+"/"+anchor.Format("20060102T150405Z")+"/"+off.String(), func(t *testing.T) {
					next, exhausted, err := NextAfter(rule, anchor, now)
					require.NoError(t, err)
					require.False(t, exhausted)

					want := legacyAddRepeatInterval(now, anchor.Truncate(time.Second), d)
					assert.True(t, next.Equal(want), "engine %v != legacy %v", next, want)
				})
			}
		}
	}
}

// TestNextAfter_SubDailyGoldenRows pins the exact instants from the R2
// probe log: lattice boundaries, minute/second preservation, DST edges
// across both Toronto 2026 transitions, exhaustion, and the chained-
// completion contract.
func TestNextAfter_SubDailyGoldenRows(t *testing.T) {
	cases := []nextAfterCase{
		// Boundary lattice walk, SECONDLY;90 (R2 item 3): before anchor,
		// on anchor, on lattice point, one second past it, between points.
		{"boundary/before-anchor", "FREQ=SECONDLY;INTERVAL=90", "2027-01-01T09:30:45Z", "2027-01-01T08:30:45Z", "2027-01-01T09:32:15Z"},
		{"boundary/on-anchor", "FREQ=SECONDLY;INTERVAL=90", "2027-01-01T09:30:45Z", "2027-01-01T09:30:45Z", "2027-01-01T09:32:15Z"},
		{"boundary/on-lattice-point", "FREQ=SECONDLY;INTERVAL=90", "2027-01-01T09:30:45Z", "2027-01-01T09:32:15Z", "2027-01-01T09:33:45Z"},
		{"boundary/one-second-past-lattice", "FREQ=SECONDLY;INTERVAL=90", "2027-01-01T09:30:45Z", "2027-01-01T09:32:16Z", "2027-01-01T09:33:45Z"},
		{"boundary/between-lattice-points", "FREQ=SECONDLY;INTERVAL=90", "2027-01-01T09:30:45Z", "2027-01-01T09:31:30Z", "2027-01-01T09:32:15Z"},
		// Minute/second preservation (R2 item 5): sub-daily lattices keep
		// the anchor's clock - the library fills byminute/bysecond from
		// the anchor for sub-daily FREQ.
		{"preserve/hourly-2-from-odd-clock/1", "FREQ=HOURLY;INTERVAL=2", "2027-01-01T09:30:45Z", "2027-01-01T09:30:45Z", "2027-01-01T11:30:45Z"},
		{"preserve/hourly-2-from-odd-clock/2", "FREQ=HOURLY;INTERVAL=2", "2027-01-01T09:30:45Z", "2027-01-01T11:30:45Z", "2027-01-01T13:30:45Z"},
		{"preserve/minutely-90-from-odd-clock/1", "FREQ=MINUTELY;INTERVAL=90", "2027-01-01T09:30:45Z", "2027-01-01T09:30:45Z", "2027-01-01T11:00:45Z"},
		{"preserve/minutely-90-from-odd-clock/2", "FREQ=MINUTELY;INTERVAL=90", "2027-01-01T09:30:45Z", "2027-01-01T11:00:45Z", "2027-01-01T12:30:45Z"},
		// Leap-day anchor, SECONDLY;45 (R2 Part A anchor set).
		{"leap-day/1", "FREQ=SECONDLY;INTERVAL=45", "2024-02-29T23:45:10Z", "2024-02-29T23:45:10Z", "2024-02-29T23:45:55Z"},
		// 23:45:10 + k*45s crosses midnight at k=20 (+900s = 00:00:10).
		{"leap-day/2", "FREQ=SECONDLY;INTERVAL=45", "2024-02-29T23:45:10Z", "2024-03-01T00:00:00Z", "2024-03-01T00:00:10Z"},
		// DST fall-back (2026-11-01 06:00Z, R2 Part B1): the repeated wall
		// hour yields two occurrences one absolute hour apart (01:00 EDT
		// then 01:00 EST) - exactly what legacy t.Add(1h) does.
		{"dst-fallback/hourly/1", "FREQ=HOURLY;INTERVAL=1", "2026-11-01T04:00:00Z", "2026-11-01T04:00:00Z", "2026-11-01T05:00:00Z"},
		{"dst-fallback/hourly/2", "FREQ=HOURLY;INTERVAL=1", "2026-11-01T04:00:00Z", "2026-11-01T05:30:00Z", "2026-11-01T06:00:00Z"},
		{"dst-fallback/hourly/3", "FREQ=HOURLY;INTERVAL=1", "2026-11-01T04:00:00Z", "2026-11-01T06:00:00Z", "2026-11-01T07:00:00Z"},
		{"dst-fallback/secondly-90/1", "FREQ=SECONDLY;INTERVAL=90", "2026-11-01T05:58:30Z", "2026-11-01T05:58:30Z", "2026-11-01T06:00:00Z"},
		{"dst-fallback/secondly-90/2", "FREQ=SECONDLY;INTERVAL=90", "2026-11-01T05:58:30Z", "2026-11-01T06:00:00Z", "2026-11-01T06:01:30Z"},
		// DST spring-forward (2026-03-08 07:00Z): wall 02:00-02:59 never
		// appears; the lattice continues 01:00 EST -> 03:00 EDT unbroken.
		{"dst-springforward/hourly/1", "FREQ=HOURLY;INTERVAL=1", "2026-03-08T05:00:00Z", "2026-03-08T05:00:00Z", "2026-03-08T06:00:00Z"},
		{"dst-springforward/hourly/2", "FREQ=HOURLY;INTERVAL=1", "2026-03-08T05:00:00Z", "2026-03-08T06:30:00Z", "2026-03-08T07:00:00Z"},
		{"dst-springforward/hourly/3", "FREQ=HOURLY;INTERVAL=1", "2026-03-08T05:00:00Z", "2026-03-08T07:00:00Z", "2026-03-08T08:00:00Z"},
		{"dst-springforward/secondly-90/1", "FREQ=SECONDLY;INTERVAL=90", "2026-03-08T06:58:30Z", "2026-03-08T06:58:30Z", "2026-03-08T07:00:00Z"},
		{"dst-springforward/secondly-90/2", "FREQ=SECONDLY;INTERVAL=90", "2026-03-08T06:58:30Z", "2026-03-08T07:00:00Z", "2026-03-08T07:01:30Z"},
		// Exhaustion (R2 item 6): COUNT counts the DTSTART occurrence, but
		// the walk skips at-or-before the anchor, so SECONDLY;90;COUNT=5
		// from the anchor has four post-anchor occurrences.
		{"exhaustion/count-before-last", "FREQ=SECONDLY;INTERVAL=90;COUNT=5", "2027-01-01T09:00:00Z", "2027-01-01T09:05:00Z", "2027-01-01T09:06:00Z"},
		{"exhaustion/count-past-last", "FREQ=SECONDLY;INTERVAL=90;COUNT=5", "2027-01-01T09:00:00Z", "2027-01-01T09:06:00Z", ""},
		{"exhaustion/until-past", "FREQ=MINUTELY;INTERVAL=5;UNTIL=20200101T000000Z", "2027-01-01T09:00:00Z", "2027-01-01T09:00:00Z", ""},
		// Chained completions (R2 Part A): now = previous occurrence keeps
		// the loop on the lattice.
		{"chain/secondly-45/1", "FREQ=SECONDLY;INTERVAL=45", "2027-01-01T09:00:00Z", "2027-01-01T09:00:00Z", "2027-01-01T09:00:45Z"},
		{"chain/secondly-45/2", "FREQ=SECONDLY;INTERVAL=45", "2027-01-01T09:00:00Z", "2027-01-01T09:00:45Z", "2027-01-01T09:01:30Z"},
		{"chain/secondly-45/3", "FREQ=SECONDLY;INTERVAL=45", "2027-01-01T09:00:00Z", "2027-01-01T09:01:30Z", "2027-01-01T09:02:15Z"},
		{"chain/minutely-5/1", "FREQ=MINUTELY;INTERVAL=5", "2027-01-01T09:00:00Z", "2027-01-01T09:00:00Z", "2027-01-01T09:05:00Z"},
		{"chain/hourly-1/1", "FREQ=HOURLY;INTERVAL=1", "2027-01-01T09:00:00Z", "2027-01-01T09:00:00Z", "2027-01-01T10:00:00Z"},
		// getRruleFromInterval-derived shapes (R2 item 3): non-divisible
		// second counts and the minute/hour boundaries.
		{"mapping/3661s", "FREQ=SECONDLY;INTERVAL=3661", "2027-01-01T09:00:00Z", "2027-01-01T09:00:00Z", "2027-01-01T10:01:01Z"},
		{"mapping/5400s-minutely-90", "FREQ=MINUTELY;INTERVAL=90", "2027-01-01T09:00:00Z", "2027-01-01T09:00:00Z", "2027-01-01T10:30:00Z"},
		{"mapping/7200s-hourly-2", "FREQ=HOURLY;INTERVAL=2", "2027-01-01T09:00:00Z", "2027-01-01T09:00:00Z", "2027-01-01T11:00:00Z"},
	}

	runNextAfterCases(t, cases)

	// Engine == legacy at the golden rows too (the probe's parity claim,
	// compressed): INTERVAL-only rows compare against the legacy lattice;
	// COUNT/UNTIL rows keep the walk and are pinned by the grid tests.
	for _, tt := range cases {
		if tt.want == "" {
			continue
		}
		t.Run("legacy-parity/"+tt.name, func(t *testing.T) {
			parsed, _, err := validateAndParse(tt.rule)
			require.NoError(t, err)
			d, ok := intervalOnlySubDailyDuration(parsed.OrigOptions)
			if !ok {
				t.Skipf("rule %q is not a plain lattice; walk parity is pinned by the grid tests", tt.rule)
			}
			next, exhausted, err := NextAfter(tt.rule, ts(tt.anchor), ts(tt.now))
			require.NoError(t, err)
			require.False(t, exhausted)
			want := legacyAddRepeatInterval(ts(tt.now), ts(tt.anchor).Truncate(time.Second), d)
			assert.True(t, next.Equal(want), "engine %v != legacy %v", next, want)
		})
	}
}

// TestNextAfter_SubDailyHugeInterval pins the enormous-INTERVAL corner (R2
// Part E): FREQ=SECONDLY;INTERVAL=999999999 (~31.7 years) parses, the
// library generates the occurrence inside its year space, and the fast
// path returns exactly the first lattice point - the same answer the walk
// gives. (INTERVALs past the library's MAXYEAR exhaust instead; those stay
// walk-only and are covered by the exhaustion corpus.)
func TestNextAfter_SubDailyHugeInterval(t *testing.T) {
	anchor := ts("2027-01-01T09:00:00Z")
	now := anchor
	rule := "FREQ=SECONDLY;INTERVAL=999999999"

	next, exhausted, err := NextAfter(rule, anchor, now)
	require.NoError(t, err)
	require.False(t, exhausted, "the occurrence is inside the library's year space")

	want := anchor.Add(999999999 * time.Second)
	assert.True(t, next.Equal(want), "fast path %v != first lattice point %v", next, want)

	walkNext, walkExhausted := walkReplica(t, rule, anchor, now)
	assert.Equal(t, walkExhausted, exhausted)
	assert.True(t, walkNext.Equal(next), "fast path %v != walk %v", next, walkNext)
}

// TestNextAfter_SubDailyCapBehavior pins the iteration-cap story (R2 item
// 7, R1 D8): INTERVAL-only sub-daily rules never reach the cap (the fast
// path answers exactly, even far past the cap horizon), while BY-carrying
// sub-daily rules fall back to the per-unit step - bounded by less than
// one interval, never the frozen day-step.
func TestNextAfter_SubDailyCapBehavior(t *testing.T) {
	now := ts("2026-12-10T09:00:00Z")

	t.Run("secondly-1-ancient-anchor-fast-path-exact", func(t *testing.T) {
		// Anchor 48h past: the walk would need 172801 steps (> cap). The
		// fast path answers now+1s - the exact lattice answer, which also
		// equals the per-unit fallback for INTERVAL=1 (R2/D8: |error| 0s).
		anchor := now.Add(-48 * time.Hour)
		next, exhausted, err := NextAfter("FREQ=SECONDLY;INTERVAL=1", anchor, now)
		require.NoError(t, err)
		require.False(t, exhausted)
		assert.True(t, next.Equal(now.Add(time.Second)), "want %s, got %s", now.Add(time.Second), next)

		want := legacyAddRepeatInterval(now, anchor, time.Second)
		assert.True(t, next.Equal(want), "fast path %v != legacy %v", next, want)
	})

	t.Run("secondly-90-beyond-cap-horizon-fast-path-exact", func(t *testing.T) {
		// Anchor 200d+45s past: far beyond the SECONDLY;90 cap horizon
		// (~104d). The cap-tripped walk would fall back to now+90s; the
		// fast path returns the exact lattice answer now+45s (|error| 0s,
		// strictly better than the < one-interval bound).
		anchor := now.Add(-200*24*time.Hour - 45*time.Second)
		next, exhausted, err := NextAfter("FREQ=SECONDLY;INTERVAL=90", anchor, now)
		require.NoError(t, err)
		require.False(t, exhausted)
		assert.True(t, next.Equal(now.Add(45*time.Second)), "want %s, got %s", now.Add(45*time.Second), next)

		want := legacyAddRepeatInterval(now, anchor, 90*time.Second)
		assert.True(t, next.Equal(want), "fast path %v != legacy %v", next, want)
	})

	t.Run("by-carrying-sub-daily-cap-fallback-per-unit", func(t *testing.T) {
		// MINUTELY;1;BYSECOND=0 from 100 days past: 144000 lattice steps
		// to reach now, over the 100k cap. The fallback steps by the true
		// interval (now+1min), never the frozen day-step; the bound
		// |fallback - exact| < one interval holds (the exact next
		// :00-second boundary is at most 60s ahead).
		anchor := now.Add(-100 * 24 * time.Hour)
		next, exhausted, err := NextAfter("FREQ=MINUTELY;INTERVAL=1;BYSECOND=0", anchor, now)
		require.NoError(t, err)
		require.False(t, exhausted)
		assert.True(t, next.Equal(now.Add(time.Minute)), "per-unit fallback want %s, got %s", now.Add(time.Minute), next)
		assert.True(t, next.After(now) && next.Sub(now) <= time.Minute, "fallback must stay within one interval of now")
	})

	t.Run("hourly-byminute-cap-fallback-per-unit", func(t *testing.T) {
		// HOURLY;BYMINUTE=0 from 5000 days past: 120000 filtered steps,
		// over the cap. Per-unit fallback: now+1h.
		anchor := now.Add(-5000 * 24 * time.Hour)
		next, exhausted, err := NextAfter("FREQ=HOURLY;BYMINUTE=0", anchor, now)
		require.NoError(t, err)
		require.False(t, exhausted)
		assert.True(t, next.Equal(now.Add(time.Hour)), "per-unit fallback want %s, got %s", now.Add(time.Hour), next)
	})
}

// TestNextAfter_SubDailyPropertyGrid is the compressed property test (R2
// item 11): deterministic pseudo-random (anchor, interval, now) triples
// for INTERVAL-only shapes, asserting engine == legacy oracle. Seeded LCG,
// identical across runs.
func TestNextAfter_SubDailyPropertyGrid(t *testing.T) {
	shapes := []struct {
		rule string
		d    time.Duration
	}{
		{"FREQ=SECONDLY;INTERVAL=7", 7 * time.Second},
		{"FREQ=SECONDLY;INTERVAL=3600", time.Hour},
		{"FREQ=MINUTELY;INTERVAL=17", 17 * time.Minute},
		{"FREQ=HOURLY;INTERVAL=5", 5 * time.Hour},
		{"FREQ=DAILY;INTERVAL=3", 72 * time.Hour},
		{"FREQ=WEEKLY;INTERVAL=2", 336 * time.Hour},
	}

	seed := int64(20261214)
	lcg := func() int64 {
		seed = seed*6364136223846793005 + 1442695040888963407
		return seed
	}
	base := ts("2020-01-01T00:00:00Z").Unix()

	for i := 0; i < 300; i++ {
		shape := shapes[int((lcg()&0x7fffffff)%int64(len(shapes)))]
		anchor := time.Unix(base+(lcg()&0x7fffffff)%int64(700*24*3600), 0).UTC()
		// now anywhere from 72h before to 168h after the anchor: lattice
		// steps stay far under the cap for every shape.
		offsetSeconds := int64((lcg()&0x7fffffff)%int64(240*3600)) - 72*3600
		now := anchor.Add(time.Duration(offsetSeconds) * time.Second)

		next, exhausted, err := NextAfter(shape.rule, anchor, now)
		require.NoError(t, err)
		require.False(t, exhausted, "an INTERVAL-only rule never exhausts")

		want := legacyAddRepeatInterval(now, anchor.Truncate(time.Second), shape.d)
		assert.True(t, next.Equal(want), "triple %d: rule %q anchor %v now %v: engine %v != legacy %v", i, shape.rule, anchor, now, next, want)
	}
}

// TestSubDailyOrdinalAssumption pins the library's frequency ordering the
// fast-path gate relies on (R2 Part 0): FREQ >= HOURLY iff the frequency is
// sub-daily, i.e. DAILY < HOURLY < MINUTELY < SECONDLY.
func TestSubDailyOrdinalAssumption(t *testing.T) {
	assert.Less(t, rr.DAILY, rr.HOURLY, "DAILY must order below HOURLY")
	assert.Less(t, rr.HOURLY, rr.MINUTELY, "HOURLY must order below MINUTELY")
	assert.Less(t, rr.MINUTELY, rr.SECONDLY, "MINUTELY must order below SECONDLY")
	assert.True(t, rr.YEARLY < rr.MONTHLY && rr.MONTHLY < rr.WEEKLY && rr.WEEKLY < rr.DAILY, "coarse frequencies must order below DAILY")
}
