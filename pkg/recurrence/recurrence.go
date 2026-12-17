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

// Package recurrence validates, normalizes and expands RFC 5545 RRULE recurrence strings for tasks.
package recurrence

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	rr "github.com/kentonium3/rrule-go"
)

const (
	MaxRuleLength     = 1024
	MaxBydayOrdinal   = 5
	MaxByeasterOffset = 366
)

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

func Validate(rule string) (string, error) {
	_, normalized, err := validateAndParse(rule)
	return normalized, err
}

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

	return parsed, parsed.String(), nil
}
