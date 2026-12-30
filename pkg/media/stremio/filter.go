package stremio

import (
	"cmp"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ygelfand/libcountertop/pkg/media/subtitles"
	"github.com/ygelfand/libcountertop/pkg/say"
)

type Limits struct {
	Tallest int
	TenBit  bool
}

type Why string

const (
	Kept       Why = ""
	NoLink     Why = "nolink"
	Elsewhere  Why = "link"
	Torrent    Why = "torrent"
	YouTube    Why = "youtube"
	TooTall    Why = "tootall"
	NoCodec    Why = "nocodec"
	HDR        Why = "hdr"
	TenBitOff  Why = "tenbit"
	NoSound    Why = "nosound"
	NoPlayable Why = "noplayable"
)

const (
	CodecAVC   = "h264"
	CodecHEVC  = "hevc"
	CodecMPEG4 = "mpeg4"
	CodecAV1   = "av1"
	CodecVP9   = "vp9"
)

type Choice struct {
	Stream    Stream
	Addon     string
	Height    int
	Codec     string
	TenBit    bool
	HDR       bool
	ThreeD    bool
	Preferred bool
	Foreign   bool
	Uncached  bool
	Audio     string
	Size      int64
	Score     int
	Why       Why
}

var (
	heights = []struct {
		re *regexp.Regexp
		h  int
	}{
		{regexp.MustCompile(`\b(2160p|4k|uhd)\b`), 2160},
		{regexp.MustCompile(`\b1440p\b`), 1440},
		{regexp.MustCompile(`\b(1080p|1080i|fhd)\b`), 1080},
		{regexp.MustCompile(`\b720p\b`), 720},
		{regexp.MustCompile(`\b576p\b`), 576},
		{regexp.MustCompile(`\b(480p|sd)\b`), 480},
		{regexp.MustCompile(`\b360p\b`), 360},
	}
	reHEVC       = regexp.MustCompile(`\b(hevc|[xh]\.?265)\b`)
	reAVC        = regexp.MustCompile(`\b([xh]\.?264|avc)\b`)
	reMPEG4      = regexp.MustCompile(`\b(xvid|divx)\b`)
	reAV1        = regexp.MustCompile(`\bav1\b`)
	reVP9        = regexp.MustCompile(`\bvp9\b`)
	reTenBit     = regexp.MustCompile(`\b(10[ .-]?bit|hi10p?|main ?10)\b`)
	reHDR        = regexp.MustCompile(`\b(hdr|hdr10\+?|dv|dovi|dolby[ .]?vision)\b`)
	reDTS        = regexp.MustCompile(`\b(dts(-?hd|-?x|-?ma)?|truehd)\b`)
	reDolby      = regexp.MustCompile(`\b(e-?ac-?3|ac-?3|ddp?\+?|dd(p)?[ .]?[257]\.[01])\b`)
	reAAC        = regexp.MustCompile(`\baac\b`)
	releaseWords = []struct {
		lang string
		re   *regexp.Regexp
	}{
		{"cs", regexp.MustCompile(`\b(czech|dabing)\b|🇨🇿`)},
		{"de", regexp.MustCompile(`\b(german|deutsch)\b|🇩🇪`)},
		{"en", regexp.MustCompile(`\b(eng|english)\b|🇬🇧|🇺🇸`)},
		{"es", regexp.MustCompile(`\b(latino|castellano|spanish|español|dual-lat)\b|🇪🇸|🇲🇽`)},
		{"fr", regexp.MustCompile(`\b(truefrench|french|vff|vfq|vf2|vostfr)\b|🇫🇷`)},
		{"hi", regexp.MustCompile(`\bhindi\b`)},
		{"it", regexp.MustCompile(`\b(ita|italian)\b|🇮🇹`)},
		{"nl", regexp.MustCompile(`\b(dutch|nederlands)\b|🇳🇱`)},
		{"pl", regexp.MustCompile(`\bpolish\b|🇵🇱`)},
		{"ru", regexp.MustCompile(`\b(rus|russian)\b|🇷🇺|\p{Cyrillic}{3,}`)},
		{"ta", regexp.MustCompile(`\btamil\b`)},
		{"te", regexp.MustCompile(`\btelugu\b`)},
		{"tr", regexp.MustCompile(`\bturkish\b|🇹🇷`)},
		{"uk", regexp.MustCompile(`\b(ukr|ukrainian)\b|🇺🇦`)},
		{"vi", regexp.MustCompile(`\b(vie|viet|vietsub|vietnamese|thuyết minh|lồng tiếng)\b|🇻🇳`)},
		{"zh", regexp.MustCompile(`\b(chinese|mandarin|cantonese)\b|🇨🇳|🇹🇼|🇭🇰|中文|國語|国语|粵語|粤语`)},
	}
	reMulti    = regexp.MustCompile(`\b(multi|multi-subs|dual)\b`)
	reFlag     = regexp.MustCompile(`[\x{1F1E6}-\x{1F1FF}]{2}`)
	reUncached = regexp.MustCompile(`\bdownload\b|⬇|⏳`)
	re3D       = regexp.MustCompile(`\b(3d|h-?sbs|half-?sbs|sbs|h-?ou|half-?ou|h-?tab|mvc)\b`)
	reSize     = regexp.MustCompile(`(\d+(?:[.,]\d+)?)\s?(gb|gib|mb|mib)\b`)
	reDisc     = regexp.MustCompile(`\.(iso|img|rar|zip|7z|exe)\b`)
)

func Pick(found []Found, l Limits, wanted []string) (kept, left []Choice) {
	for _, f := range found {
		for _, s := range f.Streams {
			c := Read(s, l, wanted)
			c.Addon = f.Addon.Name()
			if c.Why == Kept {
				kept = append(kept, c)
			} else {
				left = append(left, c)
			}
		}
	}
	slices.SortStableFunc(kept, func(a, b Choice) int { return cmp.Compare(b.Score, a.Score) })
	return kept, left
}

func Read(s Stream, l Limits, wanted []string) Choice {
	words := strings.ToLower(strings.Join(
		[]string{s.Name, s.Title, s.Description, s.BehaviorHints.Filename}, " "))
	words = strings.NewReplacer("_", " ", "[", " ", "]", " ", "(", " ", ")", " ").Replace(words)
	c := Choice{Stream: s, Size: s.BehaviorHints.VideoSize}
	for _, h := range heights {
		if h.re.MatchString(words) {
			c.Height = h.h
			break
		}
	}
	switch {
	case reAV1.MatchString(words):
		c.Codec = CodecAV1
	case reVP9.MatchString(words):
		c.Codec = CodecVP9
	case reHEVC.MatchString(words):
		c.Codec = CodecHEVC
	case reAVC.MatchString(words):
		c.Codec = CodecAVC
	case reMPEG4.MatchString(words):
		c.Codec = CodecMPEG4
	}
	c.TenBit = reTenBit.MatchString(words)
	c.HDR = reHDR.MatchString(words)
	c.ThreeD = re3D.MatchString(words)
	c.Preferred, c.Foreign = spoken(words, wanted)
	c.Uncached = reUncached.MatchString(strings.ToLower(s.Name))
	switch {
	case reDTS.MatchString(words):
		c.Audio = "dts"
	case reDolby.MatchString(words):
		c.Audio = "dolby"
	case reAAC.MatchString(words):
		c.Audio = "aac"
	}
	if c.Size == 0 {
		c.Size = size(words)
	}
	c.Why = c.judge(l)
	if c.Why == Kept {
		c.Score = c.score(l)
	}
	return c
}

func spoken(words string, wanted []string) (preferred, foreign bool) {
	var named []string
	for _, r := range releaseWords {
		if r.re.MatchString(words) {
			named = append(named, r.lang)
		}
	}
	understood := reMulti.MatchString(words)
	for i, w := range wanted {
		lang := subtitles.Language(w)
		if !slices.Contains(named, lang) {
			continue
		}
		understood = true
		if i == 0 && lang != say.English.String() {
			preferred = true
		}
	}
	return preferred, !understood && (len(named) > 0 || reFlag.MatchString(words))
}

func (s Stream) withoutVideo() Why {
	switch {
	case s.InfoHash != "":
		return Torrent
	case s.YouTube != "":
		return YouTube
	case s.ExternalURL != "":
		return Elsewhere
	}
	return NoLink
}

func (p Picked) Unplayable() bool {
	return len(p.Kept) == 0 && slices.ContainsFunc(p.Left, func(c Choice) bool {
		return !slices.Contains([]Why{NoLink, Elsewhere, Torrent, YouTube}, c.Why)
	})
}

func (c Choice) judge(l Limits) Why {
	u, err := url.Parse(c.Stream.URL)
	if c.Stream.URL == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return c.Stream.withoutVideo()
	}
	if reDisc.MatchString(strings.ToLower(u.Path + " " + c.Stream.BehaviorHints.Filename)) {
		return NoPlayable
	}
	switch {
	case l.Tallest > 0 && c.Height > l.Tallest:
		return TooTall
	case c.Codec == CodecAV1 || c.Codec == CodecVP9:
		return NoCodec
	case c.HDR:
		return HDR
	case c.TenBit && !l.TenBit:
		return TenBitOff
	case c.Audio == "dts":
		return NoSound
	}
	return Kept
}

func (c Choice) score(l Limits) int {
	n := 0
	switch {
	case c.Height == 0:
		n += 40
	case l.Tallest > 0 && c.Height == l.Tallest:
		n += 100
	default:
		n += c.Height * 90 / max(l.Tallest, 1080)
	}
	switch c.Codec {
	case CodecAVC:
		n += 20
	case CodecHEVC:
		n += 12
	case CodecMPEG4:
		n += 2
	default:
		n += 5
	}
	if c.TenBit {
		n -= 8
	}
	if c.Audio == "aac" {
		n += 3
	}
	if c.Preferred {
		n += 15
	}
	if c.Foreign {
		n -= 60
	}
	if c.Uncached {
		n -= 40
	}
	if c.ThreeD {
		n -= 200
	}
	if c.Size > 0 && c.Height > 0 {
		if c.Size > int64(c.Height)*20<<30/1080 {
			n -= 25
		}
	}
	return n
}

func size(words string) int64 {
	var most int64
	for _, m := range reSize.FindAllStringSubmatch(words, -1) {
		f, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
		if err != nil {
			continue
		}
		unit := float64(1 << 20)
		if strings.HasPrefix(m[2], "g") {
			unit = 1 << 30
		}
		most = max(most, int64(f*unit))
	}
	return most
}
