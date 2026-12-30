package captions

import (
	"testing"

	"github.com/ygelfand/libcountertop/pkg/say"
)

func TestLanguagesAreNamedInThePanelLanguage(t *testing.T) {
	say.Use("en")
	for code, want := range map[string]string{"vie": "Vietnamese", "eng": "English", "fra": "French", "": "Closed captions"} {
		if got := Language(code); got != want {
			t.Errorf("Language(%q) = %q, want %q", code, got, want)
		}
	}
	say.Use("de")
	defer say.Use("en")
	if got := Language("fra"); got != "Französisch" {
		t.Errorf("in German, French is %q", got)
	}
}

func TestLineIsNilWithoutText(t *testing.T) {
	if Line(nil, "", 1920, 840, false) != nil || Layer(1920, 840, nil) != nil {
		t.Error("empty subtitles drew something")
	}
}
