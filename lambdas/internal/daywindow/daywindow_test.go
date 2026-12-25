package daywindow

import (
	"testing"
	"time"
)

func TestAround(t *testing.T) {
	utc := func(y int, m time.Month, d, h, min, s int) time.Time {
		return time.Date(y, m, d, h, min, s, 0, time.UTC)
	}
	for _, tc := range []struct{ at, start, end time.Time }{
		// 31 Dec 23:59:59 SGT, then 1 Jan 00:00 SGT.
		{utc(2026, 12, 31, 15, 59, 59), utc(2026, 12, 29, 16, 0, 0), utc(2027, 1, 1, 16, 0, 0)},
		{utc(2026, 12, 31, 16, 0, 0), utc(2026, 12, 30, 16, 0, 0), utc(2027, 1, 2, 16, 0, 0)},
	} {
		if start, end := Around(tc.at); !start.Equal(tc.start) || !end.Equal(tc.end) {
			t.Errorf("Around(%v) = %v to %v, want %v to %v", tc.at, start.UTC(), end.UTC(), tc.start, tc.end)
		}
	}
}
