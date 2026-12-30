package stremioapp

import (
	"errors"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/stremio"
	"github.com/ygelfand/libcountertop/pkg/say"
)

var stremioPurple = gogui.RGB(0x7b, 0x5b, 0xf5)

func mark() gogui.View {
	st := gogui.CurrentTheme().TextStyleIconMedium
	st.Family, st.Size, st.Color = icons.Family, style.Reach()*1.6, stremioPurple
	return gogui.Label(icons.Glyph(icons.Named("mdi:movie-roll")), st)
}

func (a *App) signing(w *gogui.Window) gogui.View {
	s := a.o.Stremio
	code, asking, problem := s.Code()
	page := widgets.SignIn{Mark: mark(), Title: say.T("stremio.account.title")}
	switch {
	case asking:
		page.Note = say.T("stremio.account.asking")
	case problem != nil:
		page.Note = say.T("stremio.account.failed")
		if errors.Is(problem, stremio.ErrExpired) {
			page.Note = say.T("stremio.account.expired")
		}
		page.Actions = append(page.Actions, widgets.SignInAction{
			ID: "stremio-signin-again", Label: say.T("stremio.account.again"), Primary: true,
			Do: s.SignIn,
		})
	default:
		page.Go, page.Site, page.Enter = say.T("stremio.account.go"), code.Site,
			say.T("stremio.account.enter")
		page.Code, page.Waiting, page.Link = code.Code, say.T("stremio.account.waiting"), code.Link
	}
	page.Actions = append(page.Actions, widgets.SignInAction{
		ID: "stremio-signin-cancel", Label: say.T("common.actions.cancel"), Do: s.CancelSignIn,
	})
	return a.o.UI.SignIn(w, page)
}
