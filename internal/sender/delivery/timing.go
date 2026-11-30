package delivery

import (
	"math/rand/v2"
	"strconv"
	"strings"
	"time"
)

// Backoff is the wait before retry number attempt (1-based): exponential from base, capped at max,
// with full random spread so retries from many workers don't line up.
func Backoff(attempt int, base, maxWait time.Duration, rnd func(n int64) int64) time.Duration {
	d := base
	for i := 1; i < attempt && d < maxWait; i++ {
		d *= 2
	}
	d = min(d, maxWait)
	if d <= 0 {
		return 0
	}
	return time.Duration(rnd(int64(d)) + 1)
}

// RandN is the default spread source.
func RandN(n int64) int64 { return rand.Int64N(n) } //nolint:gosec // jitter, not security

// QuietWait returns how long until quiet hours end at the recipient's local time, or 0 outside
// quiet hours. start and end are "HH:MM"; a window may cross midnight (22:00–09:00).
func QuietWait(start, end, timezone string, now time.Time) time.Duration {
	s, ok1 := minutes(start)
	e, ok2 := minutes(end)
	if !ok1 || !ok2 || s == e {
		return 0
	}
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		loc = time.UTC
	}
	local := now.In(loc)
	cur := local.Hour()*60 + local.Minute()
	inside := (s < e && cur >= s && cur < e) || (s > e && (cur >= s || cur < e))
	if !inside {
		return 0
	}
	endToday := time.Date(local.Year(), local.Month(), local.Day(), e/60, e%60, 0, 0, loc)
	if !endToday.After(local) {
		endToday = endToday.AddDate(0, 0, 1)
	}
	return endToday.Sub(local)
}

func minutes(hhmm string) (int, bool) {
	h, m, ok := strings.Cut(hhmm, ":")
	if !ok {
		return 0, false
	}
	hi, err1 := strconv.Atoi(h)
	mi, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || hi < 0 || hi > 23 || mi < 0 || mi > 59 {
		return 0, false
	}
	return hi*60 + mi, true
}
