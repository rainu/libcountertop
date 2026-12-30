package lovelaceview

import (
	"log/slog"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/menu"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/say"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
)

type pick struct {
	name  string
	glyph string
}

func (f *Feature) Rows(home, saver bool) ([]menu.Row, []func(int)) {
	if !home && !saver {
		return nil, nil
	}
	picks := []pick{{"user", gogui.IconUser}}
	if home {
		picks = append(picks,
			pick{"dashboard", gogui.IconLayout},
			pick{"view", gogui.IconPictureSquare},
		)
	}
	if saver {
		picks = append(picks,
			pick{"saver_dashboard", gogui.IconMoon},
			pick{"saver_view", gogui.IconPicture},
		)
	}
	picks = append(picks, pick{"theme", gogui.IconPalette})
	rows := make([]menu.Row, 0, len(picks)+1)
	taps := make([]func(int), 0, len(picks)+1)
	for _, p := range picks {
		if p.name == "theme" {
			c := f.o.Settings.Read()
			for _, t := range []struct {
				name  string
				glyph string
				hint  string
				on    bool
				shown bool
			}{
				{"header", gogui.IconBrowser, say.T("lovelace.setting.header.help"), c.Header, home},
				{"sidebar", gogui.IconLayout, say.T("lovelace.setting.sidebar.help"), c.Sidebar, home},
				{"saver_kept", gogui.IconMoon, "", c.SaverKept, saver},
			} {
				if !t.shown {
					continue
				}
				row, tap := f.toggle(t.name, t.glyph, t.hint, t.on)
				rows, taps = append(rows, row), append(taps, tap)
			}
		}
		value, _ := f.knobs.Value(p.name)
		rows = append(rows, menu.Row{
			Glyph: p.glyph,
			Label: say.T("lovelace.setting." + p.name),
			Kind:  menu.Chevron,
			Value: value,
			Open:  func() shell.View { return f.page(p.name) },
		})
		taps = append(taps, nil)
	}
	return rows, taps
}

func (f *Feature) toggle(name, glyph, hint string, on bool) (menu.Row, func(int)) {
	row := menu.Row{
		Glyph: glyph,
		Label: say.T("lovelace.setting." + name),
		Hint:  hint,
		Kind:  menu.Toggle,
		On:    on,
	}
	tap := func(int) {
		if err := f.knobs.Change(name, setting.OnOff(!on)); err != nil {
			slog.Warn("the dashboard setting could not be saved", "setting", name, "err", err)
		}
	}
	return row, tap
}

func (f *Feature) page(name string) *shell.Page {
	return &shell.Page{
		Title: say.T("lovelace.setting." + name),
		Build: func() ([]menu.Row, []func(int)) {
			s, ok := f.knobs.Table.Find(name)
			if !ok {
				return nil, nil
			}
			now := s.Read(new(f.o.Settings.Read()))
			choices := s.Choices()
			rows := make([]menu.Row, 0, len(choices))
			taps := make([]func(int), 0, len(choices))
			for _, o := range choices {
				rows = append(rows, menu.Row{Label: s.Label(o), Chosen: o.Value == now})
				taps = append(taps, func(int) {
					if err := f.knobs.Change(name, o.Value); err != nil {
						slog.Warn(
							"the dashboard setting could not be saved",
							"setting",
							name,
							"err",
							err,
						)
					}
				})
			}
			return rows, taps
		},
	}
}
