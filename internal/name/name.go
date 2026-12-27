// Package name corrects the names that writers send (SPEC.md section 4). It
// is pure text work: it knows nothing about groups or about stored data.
package name

import (
	"fmt"
	"strings"
)

// MaxLength is the maximum number of characters in a name.
const MaxLength = 64

// maxQuoted limits how much of a writer's text a message repeats.
const maxQuoted = 80

// EmptyError reports a name that has no permitted character.
type EmptyError struct {
	kind    string
	raw     string
	allowed string
}

func (e *EmptyError) Error() string {
	return fmt.Sprintf("The %s name %s is empty after correction; send a name that contains %s.",
		e.kind, quote(e.raw), e.allowed)
}

// Tab corrects a tab name. The warnings say what changed; there are none if
// the name was correct. The error is an *EmptyError.
func Tab(raw string) (string, []string, error) {
	return correct("tab", raw, true)
}

// Register corrects a register name, in the same way as Tab but without dots.
func Register(raw string) (string, []string, error) {
	return correct("register", raw, false)
}

// Source corrects a source name, in the same way as Register.
func Source(raw string) (string, []string, error) {
	return correct("source", raw, false)
}

func correct(kind, raw string, dots bool) (string, []string, error) {
	allowed := "lowercase letters, digits and hyphens"
	if dots {
		allowed = "lowercase letters, digits, hyphens and dots"
	}
	fixed := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '.' && dots:
			return r
		case r >= 'A' && r <= 'Z':
			return r - 'A' + 'a'
		case r == ' ', r == '_':
			return '-'
		default:
			return -1
		}
	}, raw)
	// Only ASCII is left, so bytes are characters.
	long := len(fixed) > MaxLength
	if long {
		fixed = strings.Clone(fixed[:MaxLength])
	}
	fixed = strings.Trim(fixed, ".-")

	if fixed == "" {
		return "", nil, &EmptyError{kind: kind, raw: raw, allowed: allowed}
	}
	if fixed == raw {
		return fixed, nil, nil
	}
	rule := "contains only " + allowed + " and starts and ends with a letter or a digit"
	if long {
		rule = fmt.Sprintf("has a maximum of %d characters and %s", MaxLength, rule)
	}
	return fixed, []string{fmt.Sprintf("The %s name %s was changed to %q because a name %s; send %q next time.",
		kind, quote(raw), fixed, rule, fixed)}, nil
}

func quote(raw string) string {
	n := 0
	for i := range raw {
		if n == maxQuoted {
			return fmt.Sprintf("%q...", raw[:i])
		}
		n++
	}
	return fmt.Sprintf("%q", raw)
}
