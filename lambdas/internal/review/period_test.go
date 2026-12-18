package review

import (
	"strings"
	"testing"
	"time"
)

func utc(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, time.UTC)
}

func TestMonthPeriod(t *testing.T) {
	cases := []struct {
		name      string
		now       time.Time
		period    func(time.Time) Period
		wantStart time.Time // UTC
		wantEnd   time.Time // UTC
		wantLabel string
	}{
		{
			// SGT midnight on the 1st is 16:00 UTC the day before.
			name:      "this month, mid-month",
			now:       utc(2026, 11, 15, 4, 0),
			period:    ThisMonth,
			wantStart: utc(2026, 10, 31, 16, 0),
			wantEnd:   utc(2026, 11, 30, 16, 0),
			wantLabel: "November 2026",
		},
		{
			// 30 Nov 17:00 UTC is 1 Dec 01:00 SGT: already December in Singapore.
			name:      "this month, after SGT midnight",
			now:       utc(2026, 11, 30, 17, 0),
			period:    ThisMonth,
			wantStart: utc(2026, 11, 30, 16, 0),
			wantEnd:   utc(2026, 12, 31, 16, 0),
			wantLabel: "December 2026",
		},
		{
			// 30 Nov 15:59 UTC is 30 Nov 23:59 SGT: still November.
			name:      "this month, just before SGT midnight",
			now:       utc(2026, 11, 30, 15, 59),
			period:    ThisMonth,
			wantStart: utc(2026, 10, 31, 16, 0),
			wantEnd:   utc(2026, 11, 30, 16, 0),
			wantLabel: "November 2026",
		},
		{
			name:      "this month, exactly SGT midnight",
			now:       utc(2026, 11, 30, 16, 0),
			period:    ThisMonth,
			wantStart: utc(2026, 11, 30, 16, 0),
			wantEnd:   utc(2026, 12, 31, 16, 0),
			wantLabel: "December 2026",
		},
		{
			name:      "last month",
			now:       utc(2026, 11, 15, 4, 0),
			period:    LastMonth,
			wantStart: utc(2026, 9, 30, 16, 0),
			wantEnd:   utc(2026, 10, 31, 16, 0),
			wantLabel: "October 2026",
		},
		{
			// time.Date normalizes month 0 to December of the year before.
			name:      "last month, across the year",
			now:       utc(2026, 1, 10, 4, 0),
			period:    LastMonth,
			wantStart: utc(2025, 11, 30, 16, 0),
			wantEnd:   utc(2025, 12, 31, 16, 0),
			wantLabel: "December 2025",
		},
		{
			// 1 Jan 01:00 SGT: the UTC year is still 2025, the SGT year is 2026.
			name:      "this month, new year in SGT only",
			now:       utc(2025, 12, 31, 17, 0),
			period:    ThisMonth,
			wantStart: utc(2025, 12, 31, 16, 0),
			wantEnd:   utc(2026, 1, 31, 16, 0),
			wantLabel: "January 2026",
		},
		{
			// AddDate(0, -1, 0) on 31 March gives 3 March; building from the 1st avoids it.
			name:      "last month from the 31st",
			now:       utc(2026, 3, 31, 4, 0),
			period:    LastMonth,
			wantStart: utc(2026, 1, 31, 16, 0),
			wantEnd:   utc(2026, 2, 28, 16, 0),
			wantLabel: "February 2026",
		},
		{
			name:      "leap February",
			now:       utc(2028, 2, 10, 4, 0),
			period:    ThisMonth,
			wantStart: utc(2028, 1, 31, 16, 0),
			wantEnd:   utc(2028, 2, 29, 16, 0),
			wantLabel: "February 2028",
		},
		{
			// now's own location must not matter: the same instant given in SGT.
			name:      "now given in SGT",
			now:       time.Date(2026, 12, 1, 1, 0, 0, 0, sgt),
			period:    ThisMonth,
			wantStart: utc(2026, 11, 30, 16, 0),
			wantEnd:   utc(2026, 12, 31, 16, 0),
			wantLabel: "December 2026",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := tc.period(tc.now)

			// == on time.Time also compares the location, so this checks both the instant
			// and that Start and End are in UTC.
			if p.Start != tc.wantStart {
				t.Errorf("Start = %v, want %v", p.Start, tc.wantStart)
			}
			if p.End != tc.wantEnd {
				t.Errorf("End = %v, want %v", p.End, tc.wantEnd)
			}
			if p.Label != tc.wantLabel {
				t.Errorf("Label = %q, want %q", p.Label, tc.wantLabel)
			}
			if !p.Start.Before(p.End) {
				t.Errorf("Start %v is not before End %v", p.Start, p.End)
			}
		})
	}
}

// Consecutive months must meet exactly: no gap, no overlap. With half-open [Start, End)
// ranges, every instant lands in exactly one month.
func TestMonthPeriodsAreContiguous(t *testing.T) {
	now := utc(2026, 1, 15, 4, 0)
	for offset := -13; offset < 13; offset++ {
		p, next := monthPeriod(now, offset), monthPeriod(now, offset+1)
		if p.End != next.Start {
			t.Errorf("offset %d: End %v != next Start %v", offset, p.End, next.Start)
		}
	}
}

func TestPeriodFromDates(t *testing.T) {
	tests := []struct {
		name       string
		start, end string
		wantStart  time.Time
		wantEnd    time.Time
		wantLabel  string
	}{
		{
			// The end runs to midnight SGT after 30 Nov, so 30 Nov 23:30 SGT is inside.
			name: "whole month", start: "2026-11-01", end: "2026-11-30",
			wantStart: utc(2026, 10, 31, 16, 0), wantEnd: utc(2026, 11, 30, 16, 0),
			wantLabel: "1–30 Nov 2026",
		},
		{
			name: "one day", start: "2026-12-18", end: "2026-12-18",
			wantStart: utc(2026, 12, 17, 16, 0), wantEnd: utc(2026, 12, 18, 16, 0),
			wantLabel: "18 Dec 2026",
		},
		{
			name: "same year", start: "2026-10-01", end: "2026-12-18",
			wantStart: utc(2026, 9, 30, 16, 0), wantEnd: utc(2026, 12, 18, 16, 0),
			wantLabel: "1 Oct – 18 Dec 2026",
		},
		{
			name: "across years", start: "2025-12-15", end: "2026-01-18",
			wantStart: utc(2025, 12, 14, 16, 0), wantEnd: utc(2026, 1, 18, 16, 0),
			wantLabel: "15 Dec 2025 – 18 Jan 2026",
		},
		{
			// AddDate rolls 31 Dec over into the next year.
			name: "ends on 31 Dec", start: "2026-01-01", end: "2026-12-31",
			wantStart: utc(2025, 12, 31, 16, 0), wantEnd: utc(2026, 12, 31, 16, 0),
			wantLabel: "1 Jan – 31 Dec 2026",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := PeriodFromDates(tt.start, tt.end)
			if err != nil {
				t.Fatalf("PeriodFromDates(%q, %q): %v", tt.start, tt.end, err)
			}
			if !got.Start.Equal(tt.wantStart) || !got.End.Equal(tt.wantEnd) {
				t.Errorf("range = [%v, %v), want [%v, %v)", got.Start, got.End, tt.wantStart, tt.wantEnd)
			}
			if got.Start.Location() != time.UTC || got.End.Location() != time.UTC {
				t.Errorf("locations %v, %v; want UTC", got.Start.Location(), got.End.Location())
			}
			if got.Label != tt.wantLabel {
				t.Errorf("Label = %q, want %q", got.Label, tt.wantLabel)
			}
		})
	}
}

func TestPeriodFromDatesLastMinuteIncluded(t *testing.T) {
	p, err := PeriodFromDates("2026-11-01", "2026-11-30")
	if err != nil {
		t.Fatal(err)
	}
	lastMinute := time.Date(2026, 11, 30, 23, 59, 0, 0, sgt)
	nextDay := time.Date(2026, 12, 1, 0, 0, 0, 0, sgt)

	if lastMinute.Before(p.Start) || !lastMinute.Before(p.End) {
		t.Errorf("30 Nov 23:59 SGT is outside [%v, %v)", p.Start, p.End)
	}
	if nextDay.Before(p.End) {
		t.Errorf("1 Dec 00:00 SGT is inside [%v, %v)", p.Start, p.End)
	}
}

func TestPeriodFromDatesErrors(t *testing.T) {
	tests := []struct{ name, start, end string }{
		{"start after end", "2026-12-18", "2026-12-01"},
		{"month 13", "2026-13-01", "2026-13-02"},
		{"empty start", "", "2026-12-01"},
		{"empty end", "2026-12-01", ""},
		{"wrong layout", "18/12/2026", "2026-12-18"},
		{"day 31 in a 30-day month", "2026-11-31", "2026-12-01"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := PeriodFromDates(tt.start, tt.end)
			if err == nil {
				t.Fatalf("PeriodFromDates(%q, %q) = nil error, want one", tt.start, tt.end)
			}
			// The inputs come from the LLM and the error is logged: it must not echo them.
			for _, in := range []string{tt.start, tt.end} {
				if in != "" && strings.Contains(err.Error(), in) {
					t.Errorf("error %q contains the input %q", err, in)
				}
			}
		})
	}
}
