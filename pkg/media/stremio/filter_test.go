package stremio

import (
	"strings"
	"testing"
)

var (
	m10     = Limits{Tallest: 1080, TenBit: true}
	english = []string{"en", "en"}
)

func TestReadJudgesWhatTheM10Plays(t *testing.T) {
	cases := []struct {
		name  string
		s     Stream
		limit Limits
		why   Why
		codec string
		h     int
	}{
		{"x264 1080p", Stream{Name: "Addon\n1080p", Title: "Movie.2024.1080p.WEB-DL.x264.AAC",
			URL: "https://cdn.example/a.mp4"}, m10, Kept, CodecAVC, 1080},
		{"x265 10bit", Stream{Title: "Movie 2024 1080p BluRay x265 10bit DDP5.1",
			URL: "https://cdn.example/a.mkv"}, m10, Kept, CodecHEVC, 1080},
		{"10bit off", Stream{Title: "Movie 1080p HEVC 10-bit",
			URL: "https://cdn.example/a.mkv"}, Limits{Tallest: 1080}, TenBitOff, CodecHEVC, 1080},
		{"4k", Stream{Name: "4K", Title: "Movie.2160p.WEB.H265",
			URL: "https://cdn.example/a.mkv"}, m10, TooTall, CodecHEVC, 2160},
		{"hdr", Stream{Title: "Movie.1080p.HDR.x265",
			URL: "https://cdn.example/a.mkv"}, m10, HDR, CodecHEVC, 1080},
		{"dolby vision", Stream{Title: "Movie 1080p DV HEVC",
			URL: "https://cdn.example/a.mkv"}, m10, HDR, CodecHEVC, 1080},
		{"dts", Stream{Title: "Movie.1080p.BluRay.x264.DTS-HD.MA.5.1",
			URL: "https://cdn.example/a.mkv"}, m10, NoSound, CodecAVC, 1080},
		{"truehd", Stream{Title: "Movie 1080p Remux AVC TrueHD Atmos",
			URL: "https://cdn.example/a.mkv"}, m10, NoSound, CodecAVC, 1080},
		{"av1", Stream{Title: "Movie.1080p.AV1.Opus",
			URL: "https://cdn.example/a.mkv"}, m10, NoCodec, CodecAV1, 1080},
		{
			"torrent",
			Stream{Title: "Movie 1080p x264", InfoHash: "abc"},
			m10,
			Torrent,
			CodecAVC,
			1080,
		},
		{"youtube", Stream{YouTube: "dQw4w9WgXcQ"}, m10, YouTube, "", 0},
		{"another service", Stream{Name: "Hulu", ExternalURL: "https://hulu.example/1"},
			m10, Elsewhere, "", 0},
		{"iso", Stream{Title: "Movie 1080p", URL: "https://cdn.example/Movie.iso"},
			m10, NoPlayable, "", 1080},
		{"hdrip is not hdr", Stream{Title: "Movie.720p.HDRip.XviD",
			URL: "https://cdn.example/a.avi"}, m10, Kept, CodecMPEG4, 720},
		{"no clue", Stream{Name: "Direct", URL: "https://cdn.example/play"}, m10, Kept, "", 0},
	}
	for _, c := range cases {
		got := Read(c.s, c.limit, english)
		if got.Why != c.why || got.Codec != c.codec || got.Height != c.h {
			t.Errorf("%s: why %q codec %q height %d; want %q %q %d",
				c.name, got.Why, got.Codec, got.Height, c.why, c.codec, c.h)
		}
	}
}

func TestOnlyVideosInOtherFormatsAreUnplayable(t *testing.T) {
	link := Stream{Name: "Hulu", ExternalURL: "https://hulu.example/1"}
	torrent := Stream{Title: "Movie 2160p", InfoHash: "abc"}
	tall := Stream{Title: "Movie 2160p", URL: "https://a.example/4k.mkv"}
	good := Stream{Title: "Movie 1080p x264", URL: "https://a.example/hd.mkv"}
	for _, c := range []struct {
		name    string
		streams []Stream
		want    bool
	}{
		{"nothing", nil, false},
		{"links and torrents", []Stream{link, torrent}, false},
		{"a 4K video", []Stream{link, tall}, true},
		{"a playable video too", []Stream{tall, good}, false},
	} {
		var p Picked
		p.Kept, p.Left = Pick([]Found{{Streams: c.streams}}, m10, english)
		if got := p.Unplayable(); got != c.want {
			t.Errorf("%s: unplayable %v, want %v", c.name, got, c.want)
		}
	}
}

func TestPickPutsTheSurestStreamFirst(t *testing.T) {
	found := []Found{
		{Addon: Addon{Manifest: Manifest{Name: "A"}}, Streams: []Stream{
			{Title: "Movie 720p x264", URL: "https://a.example/720.mp4"},
			{Title: "Movie 2160p HDR x265", URL: "https://a.example/4k.mkv"},
			{Title: "Movie 1080p x265 10bit 2.1 GB", URL: "https://a.example/hevc.mkv"},
		}},
		{Addon: Addon{Manifest: Manifest{Name: "B"}}, Streams: []Stream{
			{Title: "Movie 1080p BluRay Remux AVC AC3 38.4 GB", URL: "https://b.example/remux.mkv"},
			{Title: "Movie 1080p WEB-DL x264 AAC 3.2 GB", URL: "https://b.example/web.mp4"},
		}},
	}
	kept, left := Pick(found, m10, english)
	if len(left) != 1 || left[0].Why != TooTall {
		t.Fatalf("left %+v, want the 4K stream only", left)
	}
	want := []string{
		"https://b.example/web.mp4",
		"https://a.example/hevc.mkv",
		"https://b.example/remux.mkv",
		"https://a.example/720.mp4",
	}
	for i, w := range want {
		if kept[i].Stream.URL != w {
			for _, k := range kept {
				t.Logf("%d %s", k.Score, k.Stream.URL)
			}
			t.Fatalf("place %d is %s, want %s", i, kept[i].Stream.URL, w)
		}
	}
	if kept[0].Addon != "B" || kept[0].Size != 3435973836 {
		t.Errorf("first choice %+v", kept[0])
	}
}

func TestPickPutsThreeDLast(t *testing.T) {
	found := []Found{{Addon: Addon{Manifest: Manifest{Name: "Torrentio TB"}}, Streams: []Stream{
		{Title: "Dune 2021 3D BluRay 1080p HSBS x264 3.0 GB", URL: "https://a.example/hsbs.mp4"},
		{Title: "Dune.2021.1080p.3D.Half-OU.x264", URL: "https://a.example/hou.mkv"},
		{Title: "Dune 2021 720p WEB x264", URL: "https://a.example/720.mp4"},
		{Title: "Dune 2021 1080p BluRay x264 AAC 2.4 GB", URL: "https://a.example/flat.mp4"},
	}}}
	kept, _ := Pick(found, m10, english)
	if len(kept) != 4 {
		t.Fatalf("kept %d, want 4", len(kept))
	}
	if kept[0].Stream.URL != "https://a.example/flat.mp4" ||
		kept[1].Stream.URL != "https://a.example/720.mp4" {
		t.Fatalf("flat streams not first: %s, %s", kept[0].Stream.URL, kept[1].Stream.URL)
	}
	for _, k := range kept[2:] {
		if !k.ThreeD {
			t.Errorf("%s should read as 3D", k.Stream.URL)
		}
	}
	if Read(
		Stream{Title: "Dune 2021 1080p x264", URL: "https://a.example/x.mp4"},
		m10,
		english,
	).ThreeD {
		t.Error("a flat stream read as 3D")
	}
}

func TestPickPrefersCachedStreamsInThePanelsLanguage(t *testing.T) {
	found := []Found{{Addon: Addon{Manifest: Manifest{Name: "Torrentio TB"}}, Streams: []Stream{
		{
			Name:  "[TB+] Torrentio\n1080p",
			Title: "The.Hunting.Wives.S01.FRENCH.WEBRip.1080p.x264\n💾 1.2 GB",
			URL:   "https://a.example/fr",
		},
		{
			Name:  "[TB+] Torrentio\n1080p",
			Title: "Дюна / Dune [2021 BDRip 1080p]\n💾 9 GB\n🇷🇺 / 🇺🇦",
			URL:   "https://a.example/ru",
		},
		{
			Name:  "[TB download] Torrentio\n1080p",
			Title: "Show.S01E01.1080p.WEB.x264\n💾 1.4 GB",
			URL:   "https://a.example/uncached",
		},
		{
			Name:  "[TB+] Torrentio\n720p",
			Title: "Show.S01E01.720p.WEB.x264\n💾 0.9 GB",
			URL:   "https://a.example/720",
		},
		{
			Name:  "[TB+] Torrentio\n1080p",
			Title: "Show S01E01 1080p WEB x264 Vietsub\n💾 1.3 GB\n🇻🇳",
			URL:   "https://a.example/vi",
		},
		{
			Name:  "[TB+] Torrentio\n1080p",
			Title: "Show.S01E01.MULTi.1080p.WEB.x264\n💾 1.5 GB\nMulti Subs / 🇬🇧 / 🇫🇷",
			URL:   "https://a.example/multi",
		},
	}}}
	for panel, want := range map[string]string{
		"en":    "multi uncached 720 fr vi ru",
		"vi":    "vi multi uncached 720 fr ru",
		"fr":    "fr multi uncached 720 vi ru",
		"zh-TW": "multi uncached 720 fr vi ru",
	} {
		kept, _ := Pick(found, m10, []string{panel, "en"})
		var order []string
		for _, k := range kept {
			order = append(order, k.Stream.URL[len("https://a.example/"):])
		}
		if got := strings.Join(order, " "); got != want {
			for _, k := range kept {
				t.Logf("%d %s preferred=%v foreign=%v uncached=%v",
					k.Score, k.Stream.URL, k.Preferred, k.Foreign, k.Uncached)
			}
			t.Errorf("%s panel: order %s, want %s", panel, got, want)
		}
	}
}
