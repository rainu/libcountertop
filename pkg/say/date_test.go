package say

import (
	"testing"
	"time"
)

func TestEveryDateLayoutReadsInTheChosenLanguage(t *testing.T) {
	defer Use("en")
	at := time.Date(2026, time.September, 19, 9, 5, 0, 0, time.UTC)
	for _, c := range []struct {
		lang   string
		layout Layout
		want   string
	}{
		{"en", LongDate, "Saturday, September 19"},
		{"en", MonthDay, "September 19"},
		{"en", ShortDate, "Sep 19"},
		{"en", ShortWeekdayDate, "Sat, Sep 19"},
		{"en", MonthYear, "September 2026"},
		{"de", ShortWeekdayDate, "Sa, 19. Sept."},
		{"it", MonthYear, "settembre 2026"},
		{"nl", ShortDate, "19 sep"},
		{"vi", MonthYear, "tháng 9 năm 2026"},
		{"zh-TW", LongDate, "9月19日 星期六"},
		{"zh-TW", MonthYear, "2026年9月"},
	} {
		Use(c.lang)
		if got := Date(at, c.layout); got != c.want {
			t.Errorf("%s %s = %q, want %q", c.lang, c.layout, got, c.want)
		}
	}
}

func TestShortTimeKeepsEachLanguagesOrder(t *testing.T) {
	defer Use("en")
	three := time.Date(2026, 1, 1, 15, 0, 0, 0, time.UTC)
	half := time.Date(2026, 1, 1, 9, 30, 0, 0, time.UTC)
	for _, c := range []struct {
		lang, three, half string
	}{
		{"en", "3pm", "9:30am"},
		{"zh-TW", "下午3點", "上午9:30"},
		{"nl", "3 p.m.", "9:30 a.m."},
	} {
		Use(c.lang)
		if got := ShortTime(three); got != c.three {
			t.Errorf("%s 15:00 = %q, want %q", c.lang, got, c.three)
		}
		if got := ShortTime(half); got != c.half {
			t.Errorf("%s 09:30 = %q, want %q", c.lang, got, c.half)
		}
	}
}

func TestShortNamesAndMeridiemFollowTheLanguage(t *testing.T) {
	defer Use("en")
	Use("zh-TW")
	if got := ShortDayName(time.Monday); got != "週一" {
		t.Errorf("short Monday = %q", got)
	}
	if got := Meridiem(time.Date(2026, 1, 1, 15, 0, 0, 0, time.UTC)); got != "下午" {
		t.Errorf("afternoon = %q", got)
	}
	Use("en")
	if got := ShortMonthName(time.March); got != "Mar" {
		t.Errorf("short March = %q", got)
	}
}

func TestCustomDate(t *testing.T) {
	old := Chosen()
	t.Cleanup(func() { Use(old) })
	at := time.Date(2026, time.March, 3, 15, 4, 5, 0, time.UTC)
	for _, tt := range []struct{ lang, layout, want string }{
		{"de", "Monday, 2. January", "Dienstag, 3. März"},
		{"de-DE", "Mon, 02 Jan 2006 15:04 MST", "Di., 03 März 2026 15:04 UTC"},
		{"en", "Monday, 2 January", "Tuesday, 3 March"},
		{"it", "Monday, 2 January", "martedì, 3 marzo"},
		{"vi", "Monday, 2 January", "Thứ ba, 3 tháng 3"},
		{"unknown", "Monday, 2 January", "Tuesday, 3 March"},
		{"de", "2006-01-02 / 02.01.2006 / 3:04PM", "2026-03-03 / 03.03.2026 / 3:04PM"},
		{"de", "Month January Janitor Mondayish", "Month März Janitor Dienstagish"},
	} {
		Use(tt.lang)
		if got := DatePattern(at, tt.layout); got != tt.want {
			t.Errorf("%s %q: got %q, want %q", tt.lang, tt.layout, got, tt.want)
		}
	}
	Use("de")
	if got := DatePattern(
		time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC),
		T("date.layout"),
	); got != "Dienstag, 17. November" {
		t.Fatal(got)
	}
	// Language changes must affect subsequent readings without restarting.
	Use("en")
	if got := DatePattern(at, T("date.layout")); got != "Tuesday, 3 March" {
		t.Fatal(got)
	}
}
