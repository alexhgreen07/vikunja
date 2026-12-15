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
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// happyCorpus is the P1 design 4.2 corpus (probe-verified identical on both
// candidate libraries) plus normalization-specific cases. want is the exact
// canonical string Validate must return.
var happyCorpus = []struct{ in, want string }{
	{"FREQ=MONTHLY;INTERVAL=3", "FREQ=MONTHLY;INTERVAL=3"},
	{"FREQ=MONTHLY;INTERVAL=6", "FREQ=MONTHLY;INTERVAL=6"},
	{"FREQ=YEARLY", "FREQ=YEARLY"},
	{"FREQ=MONTHLY;INTERVAL=2", "FREQ=MONTHLY;INTERVAL=2"},
	{"FREQ=MONTHLY;BYMONTHDAY=1", "FREQ=MONTHLY;BYMONTHDAY=1"},
	{"FREQ=MONTHLY;BYMONTHDAY=15", "FREQ=MONTHLY;BYMONTHDAY=15"},
	{"FREQ=MONTHLY;BYMONTHDAY=31", "FREQ=MONTHLY;BYMONTHDAY=31"},
	{"FREQ=MONTHLY;BYMONTHDAY=-1", "FREQ=MONTHLY;BYMONTHDAY=-1"},
	{"FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29", "FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29"},
	{"FREQ=WEEKLY;BYDAY=MO,WE,FR", "FREQ=WEEKLY;BYDAY=MO,WE,FR"},
	// bare ordinals gain an explicit + sign
	{"FREQ=MONTHLY;BYDAY=2MO", "FREQ=MONTHLY;BYDAY=+2MO"},
	{"FREQ=YEARLY;BYMONTH=3;BYDAY=-1SU", "FREQ=YEARLY;BYMONTH=3;BYDAY=-1SU"},
	// BYSETPOS serializes before BYDAY in the canonical part order
	{"FREQ=MONTHLY;BYDAY=FR;BYSETPOS=-1", "FREQ=MONTHLY;BYSETPOS=-1;BYDAY=FR"},
	{"FREQ=DAILY;COUNT=3", "FREQ=DAILY;COUNT=3"},
	{"FREQ=DAILY;UNTIL=20270102T000000Z", "FREQ=DAILY;UNTIL=20270102T000000Z"},
	{"FREQ=YEARLY;INTERVAL=2", "FREQ=YEARLY;INTERVAL=2"},
	{"FREQ=DAILY;BYHOUR=8,12", "FREQ=DAILY;BYHOUR=8,12"},
	// date-only and floating UNTIL normalize to the UTC datetime form (design 6.4)
	{"FREQ=DAILY;UNTIL=20270102", "FREQ=DAILY;UNTIL=20270102T000000Z"},
	{"FREQ=DAILY;UNTIL=20270102T000000", "FREQ=DAILY;UNTIL=20270102T000000Z"},
	// the RRULE: prefix is stripped on normalize; storage never carries it
	{"RRULE:FREQ=DAILY", "FREQ=DAILY"},
	// WKST survives; explicit INTERVAL=1 survives; absent INTERVAL stays absent
	{"FREQ=WEEKLY;WKST=SU;BYDAY=MO", "FREQ=WEEKLY;WKST=SU;BYDAY=MO"},
	{"FREQ=DAILY;INTERVAL=1", "FREQ=DAILY;INTERVAL=1"},
	{"FREQ=DAILY", "FREQ=DAILY"},
	// RFC-discouraged but parser-accepted combos are accepted (design 3.4.5)
	{"FREQ=DAILY;BYMONTHDAY=1;BYDAY=MO", "FREQ=DAILY;BYMONTHDAY=1;BYDAY=MO"},
	// ordinals at the pre-check boundary pass
	{"FREQ=MONTHLY;BYDAY=-5SU,+5MO", "FREQ=MONTHLY;BYDAY=-5SU,+5MO"},
	{"FREQ=YEARLY;BYEASTER=366", "FREQ=YEARLY;BYEASTER=366"},
	{"FREQ=YEARLY;BYEASTER=-366", "FREQ=YEARLY;BYEASTER=-366"},
	// Sub-daily frequencies (R2 decision 1: all seven RFC frequencies
	// allowed; SECONDLY is what makes every legacy repeat_after value
	// expressible). Canonical forms are identity fixed points (probe
	// 2026-12-14, r51probe); TestValidate_NormalizationIsStable below
	// re-verifies that for every row.
	{"FREQ=HOURLY", "FREQ=HOURLY"},
	{"FREQ=HOURLY;INTERVAL=1", "FREQ=HOURLY;INTERVAL=1"},
	{"FREQ=MINUTELY;INTERVAL=5", "FREQ=MINUTELY;INTERVAL=5"},
	{"FREQ=SECONDLY;INTERVAL=90", "FREQ=SECONDLY;INTERVAL=90"},
	// The legacy 10-year cap shape (R1 mapping table row 5).
	{"FREQ=SECONDLY;INTERVAL=315360000", "FREQ=SECONDLY;INTERVAL=315360000"},
	{"FREQ=SECONDLY;INTERVAL=90;COUNT=5", "FREQ=SECONDLY;INTERVAL=90;COUNT=5"},
	{"FREQ=SECONDLY;INTERVAL=90;UNTIL=20270102T000000Z", "FREQ=SECONDLY;INTERVAL=90;UNTIL=20270102T000000Z"},
	{"FREQ=SECONDLY;INTERVAL=90;UNTIL=20270102", "FREQ=SECONDLY;INTERVAL=90;UNTIL=20270102T000000Z"},
	// BY parts with sub-daily: RFC-faithful minimal relaxation (R2
	// decision 3); the 3.3.10 combination rules stay parser-enforced.
	{"FREQ=HOURLY;BYMINUTE=0,30", "FREQ=HOURLY;BYMINUTE=0,30"},
	{"FREQ=MINUTELY;BYHOUR=9,17", "FREQ=MINUTELY;BYHOUR=9,17"},
	{"FREQ=SECONDLY;BYSECOND=0", "FREQ=SECONDLY;BYSECOND=0"},
	{"FREQ=HOURLY;BYDAY=MO,WE,FR", "FREQ=HOURLY;BYDAY=MO,WE,FR"},
	// teambition#72 class-2 shape, stable on the pinned fork (R2 Part C).
	{"FREQ=MINUTELY;INTERVAL=2;BYSECOND=30", "FREQ=MINUTELY;INTERVAL=2;BYSECOND=30"},
}

func TestValidate_HappyCorpus(t *testing.T) {
	for _, tt := range happyCorpus {
		t.Run(tt.in, func(t *testing.T) {
			got, err := Validate(tt.in)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestValidate_Rejects(t *testing.T) {
	rejects := []struct {
		name   string
		rule   string
		reason string
	}{
		{"empty", "", "wrong format"},
		{"whitespace", "   ", "wrong format"},
		{"missing freq", "INTERVAL=2", "FREQ is required"},
		{"unknown freq", "FREQ=BIWEEKLY", "undefined frequency"},
		{"unknown property", "FREQ=DAILY;FOO=BAR", "unknown RRULE property"},
		{"lowercase property", "freq=daily", "unknown RRULE property"},
		{"bymonthday too high", "FREQ=MONTHLY;BYMONTHDAY=45", "bymonthday"},
		{"bymonthday zero", "FREQ=MONTHLY;BYMONTHDAY=0", "bymonthday"},
		{"bymonth out of range", "FREQ=MONTHLY;BYMONTH=13", "bymonth"},
		{"invalid weekday", "FREQ=MONTHLY;BYDAY=XU", "undefined weekday"},
		{"zero ordinal", "FREQ=MONTHLY;BYDAY=0MO", "BYDAY=0MO"},
		{"negative count", "FREQ=DAILY;COUNT=-1", "COUNT"},
		{"zero interval", "FREQ=DAILY;INTERVAL=0", "INTERVAL"},
		// RFC 5545 3.3.10 combination rejects (R2 sketch item 2). These
		// fire inside the strict parser (the fork's checkConformance runs
		// in rr.StrToRRule, the exact path Validate uses - verified
		// empirically 2026-12-14, r51probe), so they are pinned here as
		// validator-level regressions rather than duplicated as dead
		// validator code. Two close pre-existing gaps (numbered BYDAY and
		// BYMONTHDAY with WEEKLY) that the sub-daily lift also makes
		// reachable for sub-daily FREQ.
		{"numbered byday with hourly", "FREQ=HOURLY;BYDAY=2MO", "numbered weekday"},
		{"numbered byday with weekly", "FREQ=WEEKLY;BYDAY=2MO", "numbered weekday"},
		{"numbered byday with daily", "FREQ=DAILY;BYDAY=-1SU", "numbered weekday"},
		{"bymonthday with weekly", "FREQ=WEEKLY;BYMONTHDAY=15", "BYMONTHDAY"},
		{"byyearday with daily", "FREQ=DAILY;BYYEARDAY=100", "BYYEARDAY"},
		{"byyearday with weekly", "FREQ=WEEKLY;BYYEARDAY=100", "BYYEARDAY"},
		{"byweekno with monthly", "FREQ=MONTHLY;BYWEEKNO=20", "BYWEEKNO"},
		{"byweekno with daily", "FREQ=DAILY;BYWEEKNO=20", "BYWEEKNO"},
		{"bysetpos without companion part", "FREQ=SECONDLY;BYSETPOS=1", "BYSETPOS"},
		{"bysetpos without companion part daily", "FREQ=DAILY;BYSETPOS=-1", "BYSETPOS"},
		{"byday ordinal beyond 5 negative", "FREQ=MONTHLY;BYDAY=-6MO", "BYDAY ordinals"},
		{"byday ordinal beyond 5 positive", "FREQ=MONTHLY;BYDAY=6MO", "BYDAY ordinals"},
		{"byday ordinal 53", "FREQ=MONTHLY;BYDAY=53MO", "BYDAY ordinals"},
		{"byeaster beyond cap", "FREQ=YEARLY;BYEASTER=500", "BYEASTER offsets"},
		{"byeaster beyond cap negative", "FREQ=YEARLY;BYEASTER=-500", "BYEASTER offsets"},
		{"dtstart line", "DTSTART:20270101T000000Z\nRRULE:FREQ=DAILY", "single line"},
		{"trailing newline", "FREQ=DAILY\n", ""}, // parser-accepted input; newline check rejects first
		{"oversized", strings.Repeat("X", MaxRuleLength+1), "at most 1024 characters"},
	}
	for _, tt := range rejects {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Validate(tt.rule)
			require.Error(t, err)
			assert.Empty(t, got)
			assert.True(t, IsErrInvalidRRule(err), "error must be ErrInvalidRRule, got %T", err)
			var invalid ErrInvalidRRule
			require.ErrorAs(t, err, &invalid)
			if tt.reason != "" {
				assert.Contains(t, invalid.Reason, tt.reason)
			}
		})
	}
}

func TestValidate_LengthCapBeforeParse(t *testing.T) {
	// Garbage over the cap must be rejected by the length check, proving the
	// cap bounds parser work regardless of syntax.
	got, err := Validate(strings.Repeat("FREQ=DAILY;", MaxRuleLength))
	require.Error(t, err)
	assert.Empty(t, got)
	var invalid ErrInvalidRRule
	require.ErrorAs(t, err, &invalid)
	assert.Contains(t, invalid.Reason, "at most 1024 characters")
}

func TestValidate_NormalizationIsStable(t *testing.T) {
	// Validate(Validate(x)) == Validate(x): the stored canonical form is a
	// fixed point (export/import round-trips, design 6.3).
	for _, tt := range happyCorpus {
		t.Run(tt.in, func(t *testing.T) {
			once, err := Validate(tt.in)
			require.NoError(t, err)
			twice, err := Validate(once)
			require.NoError(t, err)
			assert.Equal(t, once, twice)
		})
	}
}

func TestValidate_CrashClassesDoNotPanic(t *testing.T) {
	// teambition/rrule-go#72 crash classes: validation parses only (no
	// occurrence expansion), so none of these may panic or hang. The
	// out-of-range ordinals are rejected by the pre-check; the rest must
	// validate cleanly because expansion safety is the engine's job (P3).
	for _, rule := range []string{
		"FREQ=MONTHLY;BYDAY=-6MO",
		"FREQ=MONTHLY;BYDAY=5MO",
		"FREQ=MONTHLY;INTERVAL=999999999",
		"FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=30",
		"FREQ=MINUTELY;INTERVAL=2;BYSECOND=30",
	} {
		t.Run(rule, func(_ *testing.T) {
			// The assertion is the call itself: a panic or hang fails the run.
			_, _ = Validate(rule)
		})
	}
}
