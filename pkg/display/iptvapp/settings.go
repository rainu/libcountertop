package iptvapp

import (
	"slices"
	"strconv"

	"github.com/ygelfand/libcountertop/pkg/display/menu"
	"github.com/ygelfand/libcountertop/pkg/display/settings"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/media/xtream"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func (a *App) Page() *shell.Page { return SettingsPage(a.o.IPTV) }

func SettingsPage(s *xtream.Service) *shell.Page {
	page := settings.ServicePage(say.T("features.iptv"), s.Settings())
	rows := page.Build
	page.Build = func() ([]menu.Row, []func(int)) {
		fields, taps := rows()
		head := []menu.Row{{Label: say.T("iptv.status"), Value: Says(s.Status())}}
		if acc := s.Account(); s.Status() == xtream.Ready && !acc.Expires.IsZero() {
			head = append(head, menu.Row{
				Label: say.T("iptv.expires"), Value: acc.Expires.Format("2006-01-02"),
			})
		}
		tail := []menu.Row{
			{
				Label: say.T("iptv.picks.live"),
				Value: summary(s),
				Open:  func() menu.View { return NewPicks(s) },
			},
			{
				Label: say.T("iptv.favorites"),
				Value: strconv.Itoa(len(s.Favorites())),
				Open:  func() menu.View { return NewFavorites(s) },
			},
		}
		return slices.Concat(head, fields, tail),
			slices.Concat(make([]func(int), len(head)), taps, make([]func(int), len(tail)))
	}
	return page
}

func summary(s *xtream.Service) string {
	pick := s.Pick()
	if len(pick.Off) == 0 {
		return say.T("iptv.picks.all")
	}
	root, loaded, _ := s.Tree()
	if !loaded {
		return ""
	}
	switch st, on, of := root.State(pick); st {
	case xtream.AllOn:
		return say.T("iptv.picks.all")
	case xtream.AllOff:
		return say.T("iptv.picks.none")
	default:
		return say.F("iptv.picks.count", map[string]any{"N": on, "Of": of})
	}
}

func Says(st xtream.Status) string {
	return say.T("iptv.status." + [...]string{
		"noaccount", "connecting", "ready", "refused", "unreachable",
	}[st])
}
