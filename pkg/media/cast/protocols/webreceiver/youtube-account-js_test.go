package webreceiver

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/dop251/goja"
)

func accountFixture(t *testing.T, setup string) *goja.Runtime {
	t.Helper()
	vm := goja.New()
	_, err := vm.RunString(`
 const location={hostname:"www.youtube.com",pathname:"/tv"};
 let account=null,entries=[],activation="",selected=0;
 const recommendation={__instance:{props:{title:"Synthetic channel"}}};
 const document={
  querySelector(s){
   if(s==="ytlr-guide-account-entry-renderer") return account;
   if(s==="ytlr-url-sign-in-renderer") return {innerText:activation};
   if(s==="ytlr-avatar-lockup") return recommendation;
   return null;
  },
  querySelectorAll(s){return s==="ytlr-guide-entry-renderer"?entries:[]},
 };
 const anonymous=()=>({__instance:{props:{data:{navigationEndpoint:{signalNavigationEndpoint:{signal:"ACCOUNT_SETTINGS"}}},onSelect(){selected++}}}});
 ` + setup)
	if err != nil {
		t.Fatal(err)
	}
	return vm
}
func probeFixture(t *testing.T, vm *goja.Runtime) youtubeAccountProbe {
	t.Helper()
	v, err := vm.RunString(youtubeAccountJS)
	if err != nil {
		t.Fatal(err)
	}
	var p youtubeAccountProbe
	if err = json.Unmarshal([]byte(v.String()), &p); err != nil {
		t.Fatal(err)
	}
	return p
}
func TestYouTubeAccountUsesGuideNotRecommendationAvatars(t *testing.T) {
	for _, setup := range []string{"", "entries=[anonymous()]", `entries=[anonymous()];recommendation.__instance.props.title={runs:[{text:"Synthetic member"}]}`} {
		vm := accountFixture(t, setup)
		p := probeFixture(t, vm)
		if p.SignedIn || p.Premium || p.Code != "" {
			t.Fatal("recommendation claimed authentication")
		}
	}
	vm := accountFixture(
		t,
		`account={__instance:{props:{data:{navigationEndpoint:{browseEndpoint:{}},hasUnlimitedEntitlement:true}}}};entries=[anonymous()]`,
	)
	p := probeFixture(t, vm)
	if !p.SignedIn || !p.Premium || p.SignIn {
		t.Fatal("authenticated guide not recognized")
	}
}
func TestYouTubeConnectSelectsOnlyAnonymousAccountAction(t *testing.T) {
	for _, tc := range []struct {
		setup string
		want  bool
	}{
		{"", false},
		{"entries=[anonymous()]", true},
		{`entries=[anonymous()];entries[0].__instance.props.onSelect=null`, false},
		{`entries=[anonymous()];account={__instance:{props:{data:{navigationEndpoint:{browseEndpoint:{}}}}}}`, false},
		{`entries=[anonymous()];location.hostname="example.com"`, false},
		{`entries=[anonymous()];location.pathname="/watch"`, false},
	} {
		vm := accountFixture(t, tc.setup)
		v, err := vm.RunString(youtubeConnectJS)
		if err != nil || v.ToBoolean() != tc.want {
			t.Fatalf("start=%v err=%v", v, err)
		}
		n, _ := vm.RunString("selected")
		if n.ToInteger() != map[bool]int64{true: 1, false: 0}[tc.want] {
			t.Fatal("wrong action selected")
		}
	}
}
func TestYouTubeCodeIsScopedToFirstPartyActivationRenderer(t *testing.T) {
	vm := accountFixture(
		t,
		`entries=[anonymous()];document.body={innerText:"yt.be/activate FAKE-RECO"}`,
	)
	if probeFixture(t, vm).Code != "" {
		t.Fatal("recommendation mistaken for activation")
	}
	_, _ = vm.RunString(`activation="yt.be/activate TEST-ONLY-1234"`)
	p := probeFixture(t, vm)
	if p.Code != "TEST-ONLY-1234" || p.SignedIn {
		t.Fatal("activation code not detected safely")
	}
	_, _ = vm.RunString(`location.hostname="example.com"`)
	if probeFixture(t, vm).Code != "" {
		t.Fatal("off-origin code accepted")
	}
}

func TestYouTubeBrowserErrorPageIsNotCodeTimeout(t *testing.T) {
	vm := accountFixture(t, `location.protocol="chrome-error:"`)
	p := probeFixture(t, vm)
	if !p.LoadFailed || p.SignedIn || p.Code != "" {
		t.Fatal("browser error page treated as pending activation")
	}
}

func TestYouTubeAuthenticatedSignalAccountSurvivesStatusRefresh(t *testing.T) {
	for _, premium := range []bool{false, true} {
		vm := accountFixture(
			t,
			fmt.Sprintf(
				`account={__instance:{props:{data:{navigationEndpoint:{signalNavigationEndpoint:{signal:"ACCOUNT_SETTINGS"}},hasUnlimitedEntitlement:%t}}}};entries=[anonymous()]`,
				premium,
			),
		)
		p := probeFixture(t, vm)
		if !p.SignedIn || p.SignIn || p.Premium != premium {
			t.Fatal("authenticated signal account classified as unknown")
		}
		v, err := vm.RunString(youtubeConnectJS)
		if err != nil || v.ToBoolean() {
			t.Fatal("authenticated account opened sign-in")
		}
		n, _ := vm.RunString("selected")
		if n.ToInteger() != 0 {
			t.Fatal("authenticated account action invoked")
		}
		s := checkedAccountState(p, false, time.Time{}, time.Unix(1, 0), time.Unix(100, 0))
		if s.State != "connected" || s.Error != "" {
			t.Fatal("refresh lost authenticated status")
		}
	}
}
