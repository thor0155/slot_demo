package reportday

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func date(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }

func TestCalendar(t *testing.T) {
	taipei, err := time.LoadLocation("Asia/Taipei")
	require.NoError(t, err)
	c := Calendar{Loc: taipei}
	// 16:00 UTC is midnight in Taipei: the next day
	assert.Equal(t, date(9), c.DayOf(time.Date(2026, 12, 9, 15, 59, 59, 0, time.UTC)), "before midnight")
	assert.Equal(t, date(10), c.DayOf(time.Date(2026, 12, 9, 16, 0, 0, 0, time.UTC)), "at midnight")
	start, end := c.Bounds(date(10))
	assert.Equal(t, time.Date(2026, 12, 9, 16, 0, 0, 0, time.UTC), start)
	assert.Equal(t, time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC), end)
	// a day closes an hour after it ends
	assert.False(t, Closes(end, end.Add(59*time.Minute), time.Hour))
	assert.True(t, Closes(end, end.Add(time.Hour), time.Hour))
}

func TestDue(t *testing.T) {
	p := func(d time.Time) *time.Time { return &d }
	for _, c := range []struct {
		name        string
		open        []time.Time
		last, first *time.Time
		want        []time.Time
	}{
		{"nothing yet", nil, nil, nil, []time.Time{date(10)}},
		{"first record today", nil, nil, p(date(10)), []time.Time{date(10)}},
		{"from the first record", nil, nil, p(date(7)), []time.Time{date(7), date(8), date(9), date(10)}},
		{"running", nil, p(date(10)), nil, []time.Time{date(9), date(10)}},
		{"stopped for days", nil, p(date(6)), nil, []time.Time{date(7), date(8), date(9), date(10)}},
		{"left open", []time.Time{date(3), date(9)}, p(date(10)), nil, []time.Time{date(3), date(9), date(10)}},
	} {
		assert.Equal(t, c.want, Due(date(10), c.open, c.last, c.first), c.name)
	}
}

func TestParseRange(t *testing.T) {
	for _, c := range []struct {
		from, to, group string
		ok              bool
	}{
		{"2026-01-01", "2027-02-04", GroupDay, true},
		{"2026-01-01", "2027-02-05", GroupDay, false}, // 401 days
		{"2024-01-01", "2026-12-31", GroupMonth, true},
		{"2024-01-01", "2027-01-01", GroupMonth, false},
		{"2017-01-01", "2026-12-31", GroupYear, true},
		{"2016-12-31", "2026-01-01", GroupYear, false},
		{"2026-12-02", "2026-12-01", GroupDay, false},
		{"2026-12-1", "2026-12-01", GroupDay, false},
	} {
		_, err := ParseRange(c.from, c.to, c.group)
		if c.ok {
			assert.NoError(t, err, "%s..%s by %s", c.from, c.to, c.group)
		} else {
			assert.Error(t, err, "%s..%s by %s", c.from, c.to, c.group)
		}
	}
	r, err := ParseRange("2026-12-30", "2027-01-01", "")
	require.NoError(t, err)
	assert.Equal(t, []time.Time{date(30), date(31), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}, r.Days())
}
