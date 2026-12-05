package review

import (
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
