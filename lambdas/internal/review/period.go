package review

import "time"

// sgt is Singapore time. A fixed +08:00 zone (Singapore has no daylight saving), not
// time.LoadLocation("Asia/Singapore"): provided.al2023 may not ship tzdata, and a fixed
// zone needs none.
var sgt = time.FixedZone("SGT", 8*60*60)

// Period is a half-open UTC range [Start, End), ready for the start_at and end_at query
// arguments. Label is for the bot's reply, e.g. "November 2026".
type Period struct {
	Start, End time.Time // UTC
	Label      string
}

// monthPeriod is the SGT calendar month offset months from now's (0 this month, -1 last
// month). time.Date normalizes the month, so January - 1 is December of the year before.
func monthPeriod(now time.Time, offset int) Period {
	sgtNow := now.In(sgt) // 30 Nov 17:00 UTC is already 1 Dec in Singapore
	start := time.Date(sgtNow.Year(), sgtNow.Month()+time.Month(offset), 1, 0, 0, 0, 0, sgt)
	end := start.AddDate(0, 1, 0) // safe: start is always the 1st

	return Period{
		Start: start.UTC(),
		End:   end.UTC(),
		Label: start.Format("January 2006"), // start is still in SGT here
	}
}

// ThisMonth is now's SGT calendar month.
func ThisMonth(now time.Time) Period {
	return monthPeriod(now, 0)
}

// LastMonth is the SGT calendar month before now's.
func LastMonth(now time.Time) Period {
	return monthPeriod(now, -1)
}

// TODO R20d-P3 (later, stage 2): DayPeriod, WeekPeriod, or a Period from two SGT dates
//   for the query spec's start/end. Add when row 23 needs them, not now.
