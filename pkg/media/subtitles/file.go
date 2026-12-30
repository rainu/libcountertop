package subtitles

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/asticode/go-astisub"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/language"

	"github.com/ygelfand/libcountertop/pkg/fetch"
)

const (
	Most        = 4 << 20
	readTimeout = 15 * time.Second
)

var overrides = regexp.MustCompile(`\{\\[^}]*\}`)

func Parse(b []byte, lang string) ([]Cue, error) {
	b = utf8Text(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), lang)
	head := strings.TrimSpace(string(b[:min(len(b), 512)]))
	var (
		subs *astisub.Subtitles
		err  error
	)
	switch {
	case strings.HasPrefix(head, "WEBVTT"):
		subs, err = astisub.ReadFromWebVTT(bytes.NewReader(b))
	case strings.Contains(head, "[Script Info]"):
		subs, err = astisub.ReadFromSSA(bytes.NewReader(b))
	default:
		subs, err = astisub.ReadFromSRT(bytes.NewReader(b))
	}
	if err != nil {
		return nil, fmt.Errorf("subtitles: %w", err)
	}
	var cues []Cue
	for _, it := range subs.Items {
		lines := make([]string, 0, len(it.Lines))
		for _, l := range it.Lines {
			if t := strings.TrimSpace(overrides.ReplaceAllString(l.String(), "")); t != "" {
				lines = append(lines, t)
			}
		}
		if len(lines) > 0 && it.EndAt > it.StartAt {
			cues = append(
				cues,
				Cue{Start: it.StartAt, End: it.EndAt, Text: strings.Join(lines, "\n")},
			)
		}
	}
	if len(cues) == 0 {
		return nil, ErrNoCues
	}
	sortCues(cues)
	return cues, nil
}

func utf8Text(b []byte, lang string) []byte {
	if utf8.Valid(b) {
		return b
	}
	if d, err := codePage(lang).NewDecoder().Bytes(b); err == nil {
		return d
	}
	return b
}

func codePage(lang string) encoding.Encoding {
	tag, err := language.Parse(strings.TrimSpace(lang))
	if err != nil {
		return charmap.Windows1252
	}
	base, _ := tag.Base()
	switch base.String() {
	case "ru", "uk", "be", "bg", "mk", "sr":
		return charmap.Windows1251
	case "pl", "cs", "sk", "hu", "ro", "hr", "sl", "bs", "sq":
		return charmap.Windows1250
	case "el":
		return charmap.Windows1253
	case "tr", "az":
		return charmap.Windows1254
	case "he", "yi":
		return charmap.Windows1255
	case "ar", "fa", "ur":
		return charmap.Windows1256
	case "et", "lv", "lt":
		return charmap.Windows1257
	case "vi":
		return charmap.Windows1258
	case "th":
		return charmap.Windows874
	case "ja":
		return japanese.ShiftJIS
	case "ko":
		return korean.EUCKR
	case "zh":
		if script, _ := tag.Script(); script.String() == "Hant" {
			return traditionalchinese.Big5
		}
		return simplifiedchinese.GBK
	}
	return charmap.Windows1252
}

func Read(ctx context.Context, client *http.Client, t Track) ([]Cue, error) {
	if client == nil {
		client = fetch.Client(readTimeout)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.URL, nil)
	if err != nil {
		return nil, errors.New("subtitles: bad address")
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("subtitles: %w", hide(err))
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return nil, fmt.Errorf("subtitles: HTTP %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, Most))
	if err != nil {
		return nil, fmt.Errorf("subtitles: %w", hide(err))
	}
	if len(b) > 2 && b[0] == 0x1f && b[1] == 0x8b {
		z, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, fmt.Errorf("subtitles: %w", err)
		}
		if b, err = io.ReadAll(io.LimitReader(z, Most)); err != nil {
			return nil, fmt.Errorf("subtitles: %w", err)
		}
	}
	return Parse(b, t.Lang)
}

func hide(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}
