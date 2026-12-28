package update

import (
	"errors"
	"strings"
	"time"
)

func (c *Command) timer(words []string) error {
	if len(words) > 0 {
		switch strings.ToLower(words[0]) {
		case "start", "stop", "reset":
			c.Action = words[0]
			return noMore(words[1:])
		}
	}
	return errors.New("send one of start, stop or reset")
}

func (c *Command) countdown(now time.Time, words []string) error {
	const advice = "send a positive duration such as 90s, an RFC 3339 time such as 2027-01-01T14:30:00Z, or a local time such as 14:30"
	if len(words) == 0 {
		return errors.New(advice)
	}
	if err := noMore(words[1:]); err != nil {
		return err
	}
	raw := words[0]
	if duration, err := time.ParseDuration(raw); err == nil && duration > 0 {
		c.Seconds = duration.Seconds()
		return nil
	}
	deadline, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		const clock = "15:04"
		local, err := time.Parse(clock, raw)
		if err != nil || len(raw) != len(clock) {
			return errors.New(advice)
		}
		deadline = nextClock(now, local.Hour(), local.Minute())
	}
	c.Deadline = deadline.UTC()
	if c.Deadline.Year() < 0 || c.Deadline.Year() > 9999 {
		return errors.New("send a deadline with a four-digit UTC year")
	}
	return nil
}

func nextClock(now time.Time, hour, minute int) time.Time {
	// Check each interval with a fixed UTC offset. A change of offset can
	// skip this time of day or make it occur twice.
	for at := now; ; {
		_, offset := at.Zone()
		wall := time.Date(at.Year(), at.Month(), at.Day(), hour, minute, 0, 0, time.UTC)
		candidate := wall.Add(-time.Duration(offset) * time.Second)
		if candidate.Before(at) || !candidate.After(now) {
			candidate = candidate.AddDate(0, 0, 1)
		}
		_, end := at.ZoneBounds()
		if end.IsZero() {
			return candidate
		}
		if !end.After(at) {
			// The extrapolated bound in a leap year can end a day early.
			end = time.Date(at.UTC().Year()+1, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		if candidate.Before(end) {
			return candidate
		}
		at = end.In(now.Location())
	}
}
