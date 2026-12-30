package schema

type Dial struct {
	Enabled     bool `json:"enabled"`
	KeepPlaying bool `json:"keep_playing,omitempty"`

	Device      string `json:"device,omitempty"`
	Music       string `json:"music,omitempty"`
	MusicSecret string `json:"music_secret,omitempty"`
	Video       string `json:"video,omitempty"`
	VideoSecret string `json:"video_secret,omitempty"`
	TV          string `json:"tv,omitempty"`
	TVSecret    string `json:"tv_secret,omitempty"`
}
