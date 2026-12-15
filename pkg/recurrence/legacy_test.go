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
	"testing"
	"time"

	rr "github.com/kentonium3/rrule-go"
)

// TestLegacyIntervalToRRule pins the legacy repeat_after -> RRULE mapping
// (R1 §1 rows 1-5, totality proof). The table absorbs the former
// pkg/caldav getRruleFromInterval unit test; every mapped rule must also
// parse and be a canonical fixed point, which is what makes the backfill
// string == CalDAV export string == migrate-on-edit string (R3 §2).
func TestLegacyIntervalToRRule(t *testing.T) {
	tests := []struct {
		name    string
		seconds int64
		want    string
	}{
		{"zero is no rule", 0, ""},
		{"negative is no rule", -1, ""},
		{"one second", 1, "FREQ=SECONDLY;INTERVAL=1"},
		{"sub-minute", 45, "FREQ=SECONDLY;INTERVAL=45"},
		{"non-divisible by minute", 435, "FREQ=SECONDLY;INTERVAL=435"},
		{"second-exact remainder", 3661, "FREQ=SECONDLY;INTERVAL=3661"},
		{"day minus one second", 86399, "FREQ=SECONDLY;INTERVAL=86399"},
		{"minutes", 120, "FREQ=MINUTELY;INTERVAL=2"},
		{"90 minutes", 5400, "FREQ=MINUTELY;INTERVAL=90"},
		{"exact hour lands on HOURLY", 3600, "FREQ=HOURLY;INTERVAL=1"},
		{"hours", 7200, "FREQ=HOURLY;INTERVAL=2"},
		{"daily", 86400, "FREQ=DAILY;INTERVAL=1"},
		{"daily x2", 172800, "FREQ=DAILY;INTERVAL=2"},
		{"weekly", 604800, "FREQ=WEEKLY;INTERVAL=1"},
		{"weekly x2", 1209600, "FREQ=WEEKLY;INTERVAL=2"},
		{"weekly x3", 1814400, "FREQ=WEEKLY;INTERVAL=3"},
		// Alex's three prod shapes (R3 §5): 3199 weekly, 3274/3275 daily.
		{"prod 3199 shape", 604800, "FREQ=WEEKLY;INTERVAL=1"},
		{"prod 3274 shape", 86400, "FREQ=DAILY;INTERVAL=1"},
		// The legacy 10-year cap (MaxTaskRepeatAfterSeconds): 3650 days.
		{"ten-year cap", 315360000, "FREQ=DAILY;INTERVAL=3650"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := LegacyIntervalToRRule(tt.seconds)
			if got != tt.want {
				t.Errorf("LegacyIntervalToRRule(%d) = %q; want %q", tt.seconds, got, tt.want)
			}
			if tt.want == "" {
				return
			}
			normalized, err := Validate(got)
			if err != nil {
				t.Fatalf("mapped rule %q fails Validate: %v", got, err)
			}
			if normalized != got {
				t.Errorf("mapped rule %q is not canonical: %q", got, normalized)
			}
		})
	}
}

// TestLegacyIntervalToRRuleLatticeSeconds is the compressed totality spot
// check (R1 Part A: 27 boundary values + 20000 random samples, 0
// mismatches): the rule's lattice step in seconds must equal the input
// repeat_after exactly, so the migrated engine reproduces legacy
// completion arithmetic bit-for-bit.
func TestLegacyIntervalToRRuleLatticeSeconds(t *testing.T) {
	boundaries := []int64{
		1, 2, 30, 45, 59, 60, 61, 90, 3600, 3601, 3661, 5400, 7200, 21600,
		86399, 86400, 86401, 172800, 604799, 604800, 604801, 1209600,
		2592000, 31536000, 315360000,
	}
	for _, seconds := range boundaries {
		rule := LegacyIntervalToRRule(seconds)
		if rule == "" {
			t.Fatalf("boundary %d mapped to no rule", seconds)
		}
		parsed, _, err := validateAndParse(rule)
		if err != nil {
			t.Fatalf("boundary %d: rule %q does not parse: %v", seconds, rule, err)
		}
		options := parsed.OrigOptions
		d, ok := intervalOnlySubDailyDuration(options)
		if !ok {
			// INTERVAL-only rules of any FREQ are lattice-computable;
			// >= DAILY rules use the same interval x unit math.
			interval := options.Interval
			if interval < 1 {
				interval = 1
			}
			switch options.Freq {
			case rr.YEARLY, rr.MONTHLY:
				// Not producible by the mapping (max is DAILY;3650).
				t.Fatalf("boundary %d unexpectedly mapped to %v", seconds, options.Freq)
			case rr.WEEKLY:
				d = time.Duration(interval) * 7 * 24 * time.Hour
			case rr.DAILY:
				d = time.Duration(interval) * 24 * time.Hour
			case rr.HOURLY, rr.MINUTELY, rr.SECONDLY:
				// Already computed above by intervalOnlyLatticeStep.
			}
		}
		if int64(d/time.Second) != seconds {
			t.Errorf("boundary %d: rule %q lattice step %ds != %ds", seconds, rule, int64(d/time.Second), seconds)
		}
	}
}
