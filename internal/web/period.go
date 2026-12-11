package web

import "time"

const (
	periodToday = "today"
	periodWeek  = "week"
	periodMonth = "month"
)

// periodStart maps a requested period to a rolling window of whole days ending today,
// falling back to today for unknown values.
func periodStart(requested string, now time.Time) (string, time.Time) {
	period, days := periodToday, 1
	switch requested {
	case periodWeek:
		period, days = periodWeek, 7
	case periodMonth:
		period, days = periodMonth, 30
	}
	y, m, d := now.Date()
	return period, time.Date(y, m, d-(days-1), 0, 0, 0, 0, now.Location())
}
