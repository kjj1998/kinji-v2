// Package daywindow says how far apart two records of one payment can be dated. The Add card and
// enrich's matching share it, so they agree on what a likely duplicate is.
package daywindow

import "time"

// sgt is Singapore time, fixed +08:00: no daylight saving, and no tzdata needed on Lambda.
var sgt = time.FixedZone("SGT", 8*60*60)

// Around returns the start of the Singapore day before t, and the end (exclusive) of the day after.
func Around(t time.Time) (start, end time.Time) {
	at := t.In(sgt)
	day := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, sgt)
	return day.AddDate(0, 0, -1), day.AddDate(0, 0, 2)
}
