package stremioapp

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/ygelfand/libcountertop/pkg/display/menu"
	"github.com/ygelfand/libcountertop/pkg/display/settings"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/media/stremio"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func (a *App) Page() *shell.Page { return SettingsPage(a.o.Stremio, a.o.Shell) }

func SettingsPage(s *stremio.Service, sh *shell.Shell) *shell.Page {
	page := settings.ServicePage(say.T("features.stremio"), s.Settings())
	rows := page.Build
	page.Build = func() ([]menu.Row, []func(int)) {
		fields, taps := rows()
		head := []menu.Row{{Label: say.T("stremio.status"), Value: Says(s.Status())}}
		headTaps := []func(int){nil}
		account, accountTaps := accountRows(s, sh)
		head, headTaps = append(head, account...), append(headTaps, accountTaps...)
		var tail []menu.Row
		for _, a := range s.Addons() {
			tail = append(tail, menu.Row{Label: a.Name(), Value: a.Manifest.Version})
		}
		if broken := s.Broken(); len(broken) > 0 {
			tail = append(tail, menu.Row{
				Label: say.F("stremio.broken", map[string]any{"N": len(broken)}),
				Value: strings.Join(broken, ", "),
			})
		}
		if len(tail) > 0 {
			head = append(head, menu.Row{
				Label: say.T("stremio.addons"), Value: strconv.Itoa(len(s.Addons())),
			})
			headTaps = append(headTaps, nil)
		}
		return slices.Concat(head, fields, tail),
			slices.Concat(headTaps, taps, make([]func(int), len(tail)))
	}
	return page
}

func accountRows(s *stremio.Service, sh *shell.Shell) ([]menu.Row, []func(int)) {
	back := func() {
		if sh != nil {
			sh.Pop()
		}
	}
	if !s.SignedIn() {
		return []menu.Row{{
			Glyph: "mdi:account-arrow-right", Label: say.T("stremio.account.signin"),
			Hint: say.T("stremio.account.hint"), Kind: menu.Chevron,
		}}, []func(int){func(int) {
			s.SignIn()
			back()
		}}
	}
	who := s.Email()
	if who == "" {
		who = say.T("stremio.account")
	}
	return []menu.Row{
		{Glyph: "mdi:account", Label: say.T("stremio.account"), Value: who,
			Hint: say.T("stremio.account.follows")},
		{Glyph: "mdi:sync", Label: say.T("stremio.account.sync"), Value: Synced(s),
			Kind: menu.Chevron},
		{Glyph: "mdi:logout", Label: say.T("stremio.account.signout"),
			Hint: say.T("stremio.account.keep"), Kind: menu.Chevron},
	}, []func(int){
		nil,
		func(int) { s.Sync() },
		func(int) { s.SignOut() },
	}
}

func Synced(s *stremio.Service) string {
	busy, at, n, problem := s.Synced()
	switch {
	case busy:
		return say.T("stremio.account.syncing")
	case errors.Is(problem, stremio.ErrSignedOut):
		return say.T("stremio.account.ended")
	case problem != nil:
		return say.T("stremio.account.syncfailed")
	case !at.IsZero():
		return say.F("stremio.account.synced",
			map[string]any{"N": n, "At": at.Local().Format("15:04")})
	}
	return ""
}

func Says(st stremio.Status) string {
	return say.T("stremio.status." + [...]string{
		"noaddons", "loading", "ready", "unreachable",
	}[st])
}
