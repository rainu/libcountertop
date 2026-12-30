package schema

import "slices"

type IPTV struct {
	Playlist  string `json:"playlist,omitempty"`
	Server    string `json:"server,omitempty"`
	Username  string `json:"username,omitempty"`
	Password  string `json:"password,omitempty"`
	UserAgent string `json:"user_agent,omitempty"`

	Live      IPTVPick `json:"live,omitzero"`
	Favorites []string `json:"favorites,omitempty"`
}

type IPTVPick struct {
	On  []string `json:"on,omitempty"`
	Off []string `json:"off,omitempty"`
}

const DefaultIPTVUserAgent = "VLC/3.0.20 LibVLC/3.0.20"

func DefaultIPTV() IPTV { return IPTV{UserAgent: DefaultIPTVUserAgent} }

func (i IPTV) Complete() bool {
	return i.Playlist != "" || i.Server != "" && i.Username != "" && i.Password != ""
}

func (i IPTV) SameAccount(o IPTV) bool {
	return i.Playlist == o.Playlist && i.Server == o.Server && i.Username == o.Username &&
		i.Password == o.Password && i.UserAgent == o.UserAgent
}

func (i IPTV) Clone() IPTV {
	i.Live = i.Live.Clone()
	i.Favorites = slices.Clone(i.Favorites)
	return i
}

func (p IPTVPick) Clone() IPTVPick {
	p.On = slices.Clone(p.On)
	p.Off = slices.Clone(p.Off)
	return p
}
