package setting

import "testing"

func TestOptionalGuidanceUsesTableMessages(t *testing.T) {
	type value struct{ Path string }
	at := value{}
	messages := map[string]string{
		"avatar.help.path":    "Device path, not browser computer",
		"avatar.reset.path":   "Use default",
		"avatar.example.path": "/custom.vrm",
	}
	table := NewTable(
		"avatar",
		[]Group{"model"},
		[]Setting[value]{
			Words(
				Setting[value]{Name: "path", Group: "model"},
				255,
				func(v *value) *string { return &v.Path },
			),
		},
		Messages{
			Text:    func(k string) string { return messages[k] },
			Missing: func(k string) bool { _, ok := messages[k]; return !ok },
		},
	)
	c := Controls[value]{
		Table: table,
		Read:  func() value { return at },
		Save:  func(s Setting[value], v string) error { return s.Write(&at, v) },
	}
	f := c.Fields()[0]
	m, _ := c.Metadata("path")
	if f.Help != messages["avatar.help.path"] || f.ResetLabel != messages["avatar.reset.path"] ||
		f.Help != m.Help ||
		f.ResetLabel != m.ResetLabel ||
		f.Example != "/custom.vrm" {
		t.Fatal(f, m)
	}
	if err := c.ChangeRaw("path", "/custom.vrm"); err != nil {
		t.Errorf("fixture operation failed: %v", err)
	}
	if err := c.ChangeRaw("path", ""); err != nil || at.Path != "" {
		t.Fatal(at, err)
	}
}

func TestUpstreamGuidanceAndForkResetShareMetadata(t *testing.T) {
	type value struct{ Path string }
	messages := map[string]string{
		"avatar.setting.path.help": "Upstream guidance",
		"avatar.help.path":         "Legacy guidance",
		"avatar.reset.path":        "Use default",
		"avatar.example.path":      "/custom.vrm",
	}
	table := NewTable(
		"avatar",
		[]Group{"model"},
		[]Setting[value]{
			Words(
				Setting[value]{Name: "path", Group: "model"},
				255,
				func(v *value) *string { return &v.Path },
			),
		},
		Messages{
			Text:    func(k string) string { return messages[k] },
			Missing: func(k string) bool { _, ok := messages[k]; return !ok },
		},
	)
	c := Controls[value]{Table: table, Read: func() value { return value{} }}
	f := c.Fields()[0]
	m, _ := c.Metadata("path")
	if f.Help != "Upstream guidance" || m.Help != f.Help || f.ResetLabel != "Use default" ||
		m.ResetLabel != f.ResetLabel {
		t.Fatalf("guidance/reset mismatch: %+v %+v", f, m)
	}
}
