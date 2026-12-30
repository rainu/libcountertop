package widgets

import (
	gogui "github.com/go-gui-org/go-gui/gui"
)

type SearchList struct {
	ID          string
	Placeholder string
	Query       string
	SetQuery    func(string)
}

func (u *UI) SearchList(s SearchList, rows ...gogui.View) gogui.View {
	field := u.Input(gogui.InputCfg{
		ID:          s.ID,
		Text:        s.Query,
		Placeholder: s.Placeholder,
		Sizing:      gogui.FillFit,
		OnTextChanged: func(q string, e gogui.EventCtx) {
			s.SetQuery(q)
			e.Window.InvalidateLayout()
		},
	}, nil)
	return gogui.Column(gogui.ContainerCfg{
		Sizing:  gogui.FillFit,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingTight,
		Content: append([]gogui.View{field}, rows...),
	})
}
