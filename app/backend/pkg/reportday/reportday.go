// Package reportday is the calendar the daily reports share
// (docs/12-accounting.md): a report day is a date in the report timezone,
// stored in a DATE column, which reads back as midnight UTC of that date.
// platform and payment rebuild their days, close them and catch up the
// ones they missed the same way.
package reportday

import (
	"slices"
	"strconv"
	"time"

	"github.com/thor0155/go-framework/errorx"
)

// Calendar maps instants to report days in a timezone.
type Calendar struct{ Loc *time.Location }

// DayOf is the report day of t: its date in the timezone, as midnight UTC.
func (c Calendar) DayOf(t time.Time) time.Time {
	t = t.In(c.Loc)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// Bounds is when day starts and ends, as instants: [start, end).
func (c Calendar) Bounds(day time.Time) (start, end time.Time) {
	start = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, c.Loc)
	return start.UTC(), start.AddDate(0, 0, 1).UTC()
}

// Midnight is a DATE read back from MySQL: midnight UTC of its date.
func Midnight(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// Closes reports whether a day that ends at end is closed at now: closeAfter
// has passed since, so every change written in the day has committed and a
// rebuild after now is final.
func Closes(end, now time.Time, closeAfter time.Duration) bool {
	return !now.Before(end.Add(closeAfter))
}

// Due is the days a rebuild pass covers, oldest first: today and
// yesterday; every earlier day still open (a stop before it closed); and
// every day missing since last, the last day built (a stop of days). With
// no day built yet (last nil), it starts at first, the day of the first
// record, or today without one.
func Due(today time.Time, open []time.Time, last, first *time.Time) []time.Time {
	yesterday := today.AddDate(0, 0, -1)
	set := map[time.Time]bool{today: true}
	for _, d := range open {
		if d = Midnight(d); d.Before(yesterday) {
			set[d] = true
		}
	}
	from := today
	if last != nil {
		from = Midnight(*last).AddDate(0, 0, 1)
	} else if first != nil {
		from = *first
	}
	if last != nil || from.Before(today) {
		set[yesterday] = true
	}
	for d := from; d.Before(today); d = d.AddDate(0, 0, 1) {
		set[d] = true
	}
	out := make([]time.Time, 0, len(set))
	for d := range set {
		if !d.After(today) {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b time.Time) int { return a.Compare(b) })
	return out
}

// Groups of a summary.
const (
	GroupDay   = "day"
	GroupMonth = "month"
	GroupYear  = "year"
)

// How long a range may be: 400 days by day (and for the reports that are
// not grouped), 36 months by month, 10 years by year.
const (
	MaxDays   = 400
	MaxMonths = 36
	MaxYears  = 10
)

func invalid(msg string) error { return errorx.Errorf(errorx.ErrorCodeInvalidRequest, msg) }

// Range is a span of report days, From and To included.
type Range struct{ From, To time.Time }

// Days is every day of r, oldest first.
func (r Range) Days() []time.Time {
	var out []time.Time
	for d := r.From; !d.After(r.To); d = d.AddDate(0, 0, 1) {
		out = append(out, d)
	}
	return out
}

// ParseRange reads from and to (YYYY-MM-DD) and checks the range for group
// ("" for the reports that are not grouped: the limit by day).
func ParseRange(from, to, group string) (Range, error) {
	f, err1 := time.Parse(time.DateOnly, from)
	t, err2 := time.Parse(time.DateOnly, to)
	if err1 != nil || err2 != nil {
		return Range{}, invalid("from and to: YYYY-MM-DD")
	}
	if t.Before(f) {
		return Range{}, invalid("to is before from")
	}
	switch group {
	case GroupMonth:
		if months := (t.Year()-f.Year())*12 + int(t.Month()-f.Month()) + 1; months > MaxMonths {
			return Range{}, invalid("at most " + strconv.Itoa(MaxMonths) + " months")
		}
	case GroupYear:
		if t.Year()-f.Year()+1 > MaxYears {
			return Range{}, invalid("at most " + strconv.Itoa(MaxYears) + " years")
		}
	default:
		if int(t.Sub(f).Hours()/24)+1 > MaxDays {
			return Range{}, invalid("at most " + strconv.Itoa(MaxDays) + " days")
		}
	}
	return Range{From: f, To: t}, nil
}

// PeriodFormat is the MySQL DATE_FORMAT and the Go layout of a group's
// period keys: 2026-12-14, 2026-12 or 2026.
func PeriodFormat(group string) (sqlFmt, goFmt string) {
	switch group {
	case GroupMonth:
		return "%Y-%m", "2006-01"
	case GroupYear:
		return "%Y", "2006"
	default:
		return "%Y-%m-%d", time.DateOnly
	}
}
