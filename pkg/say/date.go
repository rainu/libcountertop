package say

import (
	"strings"
	"time"
)

type Layout string

const (
	LongDate         Layout = "long"
	MonthDay         Layout = "month_day"
	ShortDate        Layout = "short"
	ShortWeekdayDate Layout = "short_weekday"
	MonthYear        Layout = "month_year"
)

var (
	dayKeys   = [...]string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}
	monthKeys = [...]string{
		"jan",
		"feb",
		"mar",
		"apr",
		"may",
		"jun",
		"jul",
		"aug",
		"sep",
		"oct",
		"nov",
		"dec",
	}
)

func Date(at time.Time, layout Layout) string {
	return F("common.date."+string(layout), map[string]any{
		"Weekday":      DayName(at.Weekday()),
		"ShortWeekday": ShortDayName(at.Weekday()),
		"Day":          at.Day(),
		"Month":        MonthName(at.Month()),
		"ShortMonth":   ShortMonthName(at.Month()),
		"Year":         at.Year(),
	})
}

func DayName(d time.Weekday) string { return T("common.day." + dayKeys[d]) }

func ShortDayName(d time.Weekday) string { return T("common.day_short." + dayKeys[d]) }

func MonthName(m time.Month) string { return T("common.month." + monthKeys[m-1]) }

func ShortMonthName(m time.Month) string { return T("common.month_short." + monthKeys[m-1]) }

func ShortTime(at time.Time) string {
	key := "common.time.am"
	if at.Hour() >= 12 {
		key = "common.time.pm"
	}
	if at.Minute() != 0 {
		key += "_minute"
	}
	return F(key, map[string]any{"Hour": at.Format("3"), "Minute": at.Format("04")})
}

func Meridiem(at time.Time) string {
	if at.Hour() < 12 {
		return T("common.meridiem.am")
	}
	return T("common.meridiem.pm")
}

// DatePattern formats a Go reference-date layout using the selected language.
func DatePattern(at time.Time, layout string) string {
	var out strings.Builder
	for len(layout) > 0 {
		matched := false
		for _, token := range []string{"January", "Monday", "Jan", "Mon"} {
			if !strings.HasPrefix(layout, token) {
				continue
			}
			if len(token) == 3 && len(layout) > 3 && layout[3] >= 'a' && layout[3] <= 'z' {
				continue
			}
			var key string
			switch token {
			case "January":
				key = "date.month." + strings.ToLower(at.Month().String())
			case "Jan":
				key = "date.month_short." + strings.ToLower(at.Month().String())
			case "Monday":
				key = "date.weekday." + strings.ToLower(at.Weekday().String())
			case "Mon":
				key = "date.weekday_short." + strings.ToLower(at.Weekday().String())
			}
			out.WriteString(T(key))
			layout = layout[len(token):]
			matched = true
			break
		}
		if matched {
			continue
		}
		n := 1
		for n < len(layout) && !strings.HasPrefix(layout[n:], "Jan") && !strings.HasPrefix(layout[n:], "Mon") {
			n++
		}
		out.WriteString(at.Format(layout[:n]))
		layout = layout[n:]
	}
	return out.String()
}
