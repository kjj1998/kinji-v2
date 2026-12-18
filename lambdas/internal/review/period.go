package review

import (
	"errors"
	"time"
)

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

// PeriodFromDates is the SGT dates start to end, both included, e.g. ("2026-11-01",
// "2026-11-30") is [31 Oct 16:00 UTC, 30 Nov 16:00 UTC). For the bot's query spec (row 23).
// Errors never include the input strings: they came from the LLM.
func PeriodFromDates(start, end string) (Period, error) {
	startDate, err := time.ParseInLocation("2006-01-02", start, sgt)
	if err != nil {
		return Period{}, errors.New("bad start date")
	}
	endDate, err := time.ParseInLocation("2006-01-02", end, sgt)
	if err != nil {
		return Period{}, errors.New("bad end date")
	}

	if startDate.After(endDate) {
		return Period{}, errors.New("start after end")
	}
	exclusiveEnd := endDate.AddDate(0, 0, 1)

	return Period{Start: startDate.UTC(), End: exclusiveEnd.UTC(), Label: dateRangeLabel(startDate, endDate)}, nil
}

// dateRangeLabel renders an inclusive SGT date range for the bot's reply header.
func dateRangeLabel(start, end time.Time) string {
	if start.Day() == end.Day() && start.Month() == end.Month() && start.Year() == end.Year() {
		return start.Format("2 Jan 2006")
	}
	if start.Month() == end.Month() && start.Year() == end.Year() {
		return start.Format("2") + "–" + end.Format("2 Jan 2006") // "1–30 Nov 2026"
	}
	if start.Year() == end.Year() {
		return start.Format("2 Jan") + " – " + end.Format("2 Jan 2006")
	}

	return start.Format("2 Jan 2006") + " – " + end.Format("2 Jan 2006")
}
