package preferences

import "github.com/ygelfand/libcountertop/pkg/settings/schema"

type YouTube struct {
	Device           string
	Music, Video, TV schema.LoungeScreen
	Skip             []string
	OnDemand         bool
	KeepPlaying      bool
}
type Settings struct {
	YouTube YouTube
}
type Provider struct {
	Read   func() Settings
	Save   func(device string, music, video, tv schema.LoungeScreen) error
	Prefix string
}

func (p Provider) Settings() Settings {
	if p.Read != nil {
		return p.Read()
	}
	return Settings{YouTube: YouTube{Skip: []string{"sponsor"}}}
}

func (p Provider) SaveScreens(device string, music, video, tv schema.LoungeScreen) error {
	if p.Save != nil {
		return p.Save(device, music, video, tv)
	}
	return nil
}

func (p Provider) RequestIDPrefix() string {
	if p.Prefix != "" {
		return p.Prefix
	}
	return "countertop"
}
