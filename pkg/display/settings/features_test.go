package settings

import (
	"slices"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/bluetooth/proxy"
	"github.com/ygelfand/libcountertop/pkg/display/menu"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func TestTheProxyPageHasItsSwitchAndScanShare(t *testing.T) {
	at := schema.DefaultBluetooth()
	page := ServicePage("Bluetooth proxy", &setting.Controls[schema.Bluetooth]{
		Table: proxy.NewTable(),
		Read:  func() schema.Bluetooth { return at },
		Save:  func(s setting.Setting[schema.Bluetooth], v string) error { return s.Write(&at, v) },
	})

	rows, taps := page.Build()
	if len(rows) != 2 || rows[0].Kind != menu.Toggle || rows[0].On {
		t.Fatalf("rows are %+v", rows)
	}
	if want := []string{"9%", "5%", "2%", "1%"}; !slices.Equal(rows[1].Options, want) {
		t.Errorf("scan choices are %v, want %v", rows[1].Options, want)
	}
	taps[0](0)
	taps[1](2)
	if !at.Proxy || at.Scan != schema.ScanShare2 {
		t.Errorf("saved %+v", at)
	}
}
