package mediaplayer

import "testing"

func TestNativeFormatsBypassRegularConversionButKeepAnnouncements(t *testing.T) {
	base := Formats(48000, 2)
	if got := formats(48000, 2, false); len(got) != len(base) {
		t.Fatal(got)
	}
	if got := formats(16000, 1, true); len(got) != 2 {
		t.Fatal(got)
	}
	got := formats(48000, 2, true)
	if len(got) != 1 || got[0] != base[1] || !got[0].Announcement {
		t.Fatal(
			"native playback must have no default transcoding target, while preserving WAV announcements",
			got,
		)
	}
}
