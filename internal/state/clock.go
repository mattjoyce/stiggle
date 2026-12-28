package state

import (
	"math"
	"strings"
	"time"
)

// TimerAction starts, stops or resets a timer.
type TimerAction struct {
	Action string
}

// SetCountdown sets a deadline. If Seconds is present, the deadline is
// calculated from the time of the update.
type SetCountdown struct {
	Deadline time.Time
	Seconds  *float64
}

func (in TimerAction) next(now time.Time, old Value) (Value, []string, error) {
	timer, _ := old.(Timer)
	action := strings.ToLower(in.Action)
	switch action {
	case "start":
		if !timer.Running {
			timer.Running, timer.Started = true, stamp(now)
		}
	case "stop":
		if timer.Running {
			timer = timer.stop(now)
		}
	case "reset":
		timer = Timer{}
	default:
		return nil, nil, reject("The action %s is not known; send one of start, stop or reset.", quote(in.Action))
	}
	var warnings []string
	if action != in.Action {
		warnings = append(warnings, lowered("action", in.Action, action))
	}
	return timer, warnings, nil
}

// stop gives a running timer as it is after it stops at the time now.
func (timer Timer) stop(now time.Time) Timer {
	// Use the same wall time that survives a restart. A clock that went back
	// before the start must not subtract elapsed time.
	ms := max(0, now.UnixMilli()-timer.Started.UnixMilli())
	return Timer{ElapsedMS: timer.ElapsedMS + min(ms, math.MaxInt64-timer.ElapsedMS)}
}

func (in SetCountdown) next(now time.Time, _ Value) (Value, []string, error) {
	deadline := in.Deadline.UTC()
	if in.Seconds != nil {
		seconds := *in.Seconds
		end := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
		if !finite(seconds) || seconds < 1e-9 || seconds > float64(end.Unix()-now.Unix()) {
			return nil, nil, invalidSeconds()
		}
		// Split the seconds before conversion so that large spans do not
		// overflow a time.Duration.
		whole, fraction := math.Modf(seconds)
		deadline = time.Unix(now.Unix()+int64(whole), int64(now.Nanosecond())+int64(math.Round(fraction*1e9))).UTC()
		if !deadline.Before(end) {
			return nil, nil, invalidSeconds()
		}
	}
	if deadline.Year() < 0 || deadline.Year() > 9999 {
		return nil, nil, reject("The deadline is outside the range of RFC 3339 in UTC; send a deadline with a four-digit UTC year.")
	}
	return Countdown{Deadline: deadline}, nil, nil
}

func invalidSeconds() error {
	return reject("The countdown seconds are out of range; send a number of at least 0.000000001 with a deadline before the year 10000 UTC.")
}
