package schedule_test

import (
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/schedule"
)

func TestNext(t *testing.T) {
	at := func(s string) time.Time {
		t.Helper()
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	workdays := []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday}
	for name, tc := range map[string]struct {
		when        schedule.When
		after, want string // want is empty for none
	}{
		"later today":          {schedule.When{Zone: "America/Lima", Clock: "09:30", Days: workdays}, "2026-01-02T08:00:00-05:00", "2026-01-02T09:30:00-05:00"},
		"not again now":        {schedule.When{Zone: "America/Lima", Clock: "09:30", Days: workdays}, "2026-01-02T09:30:00-05:00", "2026-01-05T09:30:00-05:00"},
		"a week later":         {schedule.When{Zone: "America/Lima", Clock: "09:30", Days: []time.Weekday{time.Friday}}, "2026-01-02T10:00:00-05:00", "2026-01-09T09:30:00-05:00"},
		"its own day":          {schedule.When{Zone: "Asia/Tokyo", Clock: "00:30", Days: []time.Weekday{time.Saturday}}, "2026-01-02T12:00:00Z", "2026-01-02T15:30:00Z"},
		"summer time":          {schedule.When{Zone: "Europe/Madrid", Clock: "09:00", Days: []time.Weekday{time.Sunday}}, "2026-03-28T12:00:00Z", "2026-03-29T07:00:00Z"},
		"once":                 {schedule.When{Zone: "Europe/Madrid", Clock: "09:00", Day: "2026-01-31"}, "2026-01-02T00:00:00Z", "2026-01-31T08:00:00Z"},
		"once, but it is late": {schedule.When{Zone: "Europe/Madrid", Clock: "09:00", Day: "2026-01-31"}, "2026-01-31T08:00:00Z", ""},
	} {
		if err := tc.when.Validate(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		got, ok := tc.when.Next(at(tc.after))
		if ok != (tc.want != "") || ok && !got.Equal(at(tc.want)) {
			t.Errorf("%s: got %v %v, want %v", name, got, ok, tc.want)
		}
	}
}

func TestValidate(t *testing.T) {
	good := schedule.When{Zone: "America/Lima", Clock: "09:30", Day: "2026-01-31"}
	for name, change := range map[string]func(*schedule.When){
		"no zone": func(w *schedule.When) { w.Zone = "" }, "the server's zone": func(w *schedule.When) { w.Zone = "Local" },
		"unknown zone": func(w *schedule.When) { w.Zone = "Mars/Base" }, "short time": func(w *schedule.When) { w.Clock = "9:30" },
		"no such time": func(w *schedule.When) { w.Clock = "25:00" }, "no such day": func(w *schedule.When) { w.Day = "2026-02-30" },
		"no day":          func(w *schedule.When) { w.Day = "" },
		"both":            func(w *schedule.When) { w.Days = []time.Weekday{1} },
		"no such weekday": func(w *schedule.When) { w.Day, w.Days = "", []time.Weekday{7} },
		"twice":           func(w *schedule.When) { w.Day, w.Days = "", []time.Weekday{1, 1} },
	} {
		w := good
		change(&w)
		if (schedule.Create{Body: "hi", When: w}).Validate() == nil {
			t.Errorf("%s was taken", name)
		}
	}
	if (schedule.Create{Body: " ", When: good}).Validate() == nil || (schedule.Create{Body: "hi", When: good}).Validate() != nil {
		t.Error("the text")
	}
}
