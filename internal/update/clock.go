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

// nextClock gives the next moment at which the local clock shows this time. A
// clock change can remove the time from one day, or give it two times. Thus we
// try the time with each offset from UTC near that day, the earlier one first. The
// clock can also go back into yesterday.
func nextClock(now time.Time, hour, minute int) time.Time {
	year, month, today := now.Date()
	for day := today - 1; ; day++ {
		for near := day - 1; near <= day+1; near++ {
			_, offset := time.Date(year, month, near, 12, 0, 0, 0, now.Location()).Zone()
			at := time.Date(year, month, day, hour, minute, 0, 0, time.FixedZone("", offset)).In(now.Location())
			if at.After(now) && at.Hour() == hour && at.Minute() == minute {
				return at
			}
		}
	}
}
