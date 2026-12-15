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

// Package recurrence validates, normalizes and expands RFC 5545 RRULE
// recurrence strings for tasks.
//
// All contact with the RRULE parsing library lives in this package so the
// backend can be swapped without touching any call sites. The canonical
// string returned by Validate is what Vikunja stores and serves; feeding it
// back into Validate is a fixed point.
package recurrence

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	rr "github.com/kentonium3/rrule-go"
)

const (
	// MaxRuleLength caps the size of a stored rule in characters. Rules are
	// short in practice; the cap bounds parser work and storage.
	MaxRuleLength = 1024

	// MaxBydayOrdinal is the largest accepted |ordinal| in a BYDAY part.
	// RFC 5545 restricts ordinals to +1..+5 / -1..-5; the parser accepts
	// larger values, but ordinals beyond the fifth weekday can never occur
	// in a predictable way (and crashed older library versions), so they
	// are rejected up front.
	MaxBydayOrdinal = 5

	// MaxByeasterOffset is the largest accepted |offset| in a BYEASTER
	// part. The grammar leaves offsets unbounded; anything beyond a year in
	// either direction can never match an Easter date, so it is rejected.
	MaxByeasterOffset = 366
)

// ErrInvalidRRule represents an RRULE string Vikunja rejects. Reason carries
// a user-presentable explanation (parser messages included) safe to surface
// in an API error.
type ErrInvalidRRule struct {
	Rule   string
	Reason string
}

// IsErrInvalidRRule checks if an error is ErrInvalidRRule.
func IsErrInvalidRRule(err error) bool {
	var errInvalidRRule ErrInvalidRRule
	ok := errors.As(err, &errInvalidRRule)
	return ok
}

func (err ErrInvalidRRule) Error() string {
	return fmt.Sprintf("Invalid RRULE %q: %s", err.Rule, err.Reason)
}

// Validate checks a rule string against the RFC 5545 grammar plus the
// Vikunja-level restrictions for task recurrence, and returns the canonical
// normalized form to store.
//
// All seven RFC 5545 frequencies are allowed (DAILY, WEEKLY, MONTHLY,
// YEARLY plus HOURLY, MINUTELY, SECONDLY): the sub-daily frequencies are
// what every legacy repeat_after interval maps to (LegacyIntervalToRRule),
// so any repeating task is expressible as a rule (R2 decision 1).
//
// Restrictions beyond the grammar:
//   - the rule must not carry a DTSTART (the task's due date anchors the
//     recurrence) and must be a single line;
//   - BYDAY ordinals and BYEASTER offsets are range-checked so the value
//     stays safe under any RRULE backend.
//
// The RFC 5545 section 3.3.10 combination rules (a numbered BYDAY needs
// FREQ=MONTHLY or YEARLY, BYWEEKNO only with YEARLY, BYYEARDAY not with
// DAILY/WEEKLY/MONTHLY, BYMONTHDAY not with WEEKLY, BYSETPOS needs a
// companion BY part) are enforced by the strict parser inside Validate -
// the grammar authority stays single (design 4.3) - and are pinned as
// regressions by recurrence_test.go rather than duplicated here.
//
// An empty string is not a valid rule; callers treat it as "no rule" before
// reaching Validate.
func Validate(rule string) (string, error) {
	_, normalized, err := validateAndParse(rule)
	return normalized, err
}

// validateAndParse runs every Validate check and returns the parsed rule
// together with its canonical normalized form. Validate and NextAfter share
// it so the grammar authority stays single (design 4.3): every string the
// engine expands has passed exactly these checks.
func validateAndParse(rule string) (*rr.RRule, string, error) {
	if utf8.RuneCountInString(rule) > MaxRuleLength {
		return nil, "", ErrInvalidRRule{Rule: rule, Reason: fmt.Sprintf("a rule may be at most %d characters long", MaxRuleLength)}
	}

	if strings.ContainsRune(rule, '\n') || strings.ContainsRune(rule, '\r') {
		return nil, "", ErrInvalidRRule{Rule: rule, Reason: "a rule must be a single line without a DTSTART; the task's due date anchors the recurrence"}
	}

	parsed, err := rr.StrToRRule(rule)
	if err != nil {
		return nil, "", ErrInvalidRRule{Rule: rule, Reason: err.Error()}
	}

	options := parsed.OrigOptions

	if !options.Dtstart.IsZero() {
		return nil, "", ErrInvalidRRule{Rule: rule, Reason: "a rule must not carry a DTSTART; the task's due date anchors the recurrence"}
	}

	for _, weekday := range options.Byweekday {
		if n := weekday.N(); n > MaxBydayOrdinal || n < -MaxBydayOrdinal {
			return nil, "", ErrInvalidRRule{
				Rule:   rule,
				Reason: fmt.Sprintf("BYDAY ordinals must be between -%d and %d, got %d", MaxBydayOrdinal, MaxBydayOrdinal, n),
			}
		}
	}

	for _, offset := range options.Byeaster {
		if offset > MaxByeasterOffset || offset < -MaxByeasterOffset {
			return nil, "", ErrInvalidRRule{
				Rule:   rule,
				Reason: fmt.Sprintf("BYEASTER offsets must be between -%d and %d, got %d", MaxByeasterOffset, MaxByeasterOffset, offset),
			}
		}
	}

	// Canonical form: fixed part order, signed BYDAY ordinals, date-only
	// UNTIL normalized to UTC midnight, no "RRULE:" prefix, no DTSTART.
	return parsed, parsed.String(), nil
}
