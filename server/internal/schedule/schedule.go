// Package schedule is the messages people leave written for later: to be sent
// once, or on some days of the week. Each is a message of that person, and it
// is sent only while they may write in the room.
package schedule

import (
	"slices"
	"strconv"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
)

const (
	clockLayout = "15:04"
	dayLayout   = "2006-01-02"
)

// Schedule is a message left for later.
type Schedule struct {
	ID     identity.ScheduleID
	Tenant identity.TenantID // of the room
	Room   identity.RoomID
	User   identity.UserID // its author
	Body   string
	When   When
	NextAt time.Time
	// ClaimedUntil is set while one replica sends it. If that one never says how
	// it went, another sends it afterwards, with the same client key.
	ClaimedUntil *time.Time
	// StoppedAt is when its author turned out not to be able to write there.
	StoppedAt *time.Time
	CreatedAt time.Time
}

// ClientKey names the message of its next time, so that it is posted once.
func (s Schedule) ClientKey() string {
	return "schedule-" + s.ID.String() + "-" + strconv.FormatInt(s.NextAt.Unix(), 36)
}

// Ready reports whether someone has to send it.
func (s Schedule) Ready(now time.Time) bool {
	return s.StoppedAt == nil && !s.NextAt.After(now) && (s.ClaimedUntil == nil || !s.ClaimedUntil.After(now))
}

// When says at what time, by the clocks of a place: on one day or, every week,
// on some.
type When struct {
	Zone  string         // an IANA name, like America/Lima
	Clock string         // 09:30
	Day   string         // 2026-01-31; empty when it repeats
	Days  []time.Weekday // empty when it does not repeat
}

// Repeats reports whether it is sent more than once.
func (w When) Repeats() bool { return len(w.Days) > 0 }

// Validate checks the input.
func (w When) Validate() error {
	// "Local" is the zone of the server, whichever that is.
	if _, err := time.LoadLocation(w.Zone); err != nil || w.Zone == "" || w.Zone == "Local" {
		return errx.Validation("timezone must be a name like America/Lima").WithDetail("field", "timezone")
	}
	if _, err := time.Parse(clockLayout, w.Clock); err != nil || len(w.Clock) != len(clockLayout) {
		return errx.Validation("time must be like 09:30").WithDetail("field", "time")
	}
	if w.Repeats() == (w.Day != "") {
		return errx.Validation("send either a day or the days of the week").WithDetail("field", "day")
	}
	if _, err := time.Parse(dayLayout, w.Day); w.Day != "" && err != nil {
		return errx.Validation("day must be like 2026-01-31").WithDetail("field", "day")
	}
	for i, d := range w.Days {
		if d < time.Sunday || d > time.Saturday || slices.Contains(w.Days[:i], d) {
			return errx.Validation("weekdays must be numbers from 0, Sunday, to 6, each once").WithDetail("field", "weekdays")
		}
	}
	return nil
}

// Next returns the first time after another; false when there is none. When
// must be valid.
func (w When) Next(after time.Time) (time.Time, bool) {
	zone, err := time.LoadLocation(w.Zone)
	if err != nil {
		return time.Time{}, false
	}
	clock, err := time.Parse(clockLayout, w.Clock)
	if err != nil {
		return time.Time{}, false
	}
	on := func(day time.Time) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), clock.Hour(), clock.Minute(), 0, 0, zone).UTC()
	}
	if !w.Repeats() {
		day, err := time.Parse(dayLayout, w.Day)
		at := on(day)
		return at, err == nil && at.After(after)
	}
	local := after.In(zone)
	for i := range 8 {
		day := time.Date(local.Year(), local.Month(), local.Day()+i, 12, 0, 0, 0, time.UTC)
		if at := on(day); slices.Contains(w.Days, day.Weekday()) && at.After(after) {
			return at, true
		}
	}
	return time.Time{}, false
}

// Create is the input to leave a message for later.
type Create struct {
	Body string
	When When
}

// Validate checks the input.
func (c Create) Validate() error {
	if message.Clean(c.Body) == "" {
		return errx.Validation("write what to send").WithDetail("field", "body")
	}
	if err := message.ValidateBody(c.Body); err != nil {
		return err
	}
	return c.When.Validate()
}

// Due says which schedule has to be sent, and in what team.
type Due struct {
	Tenant identity.TenantID
	ID     identity.ScheduleID
}
