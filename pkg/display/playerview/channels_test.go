package playerview

import "testing"

type source struct{ name string }

type wrapped struct{ inner any }

func TestAPopupBelongsOnlyToTheSourceItWasOpenedFor(t *testing.T) {
	a, b := &source{"a"}, &source{"b"}
	cases := []struct {
		name       string
		opened, at any
		want       bool
	}{
		{"same pointer", a, a, true},
		{"another source", a, b, false},
		{"nothing playing", a, nil, false},
		{"same wrapped source", wrapped{a}, wrapped{a}, true},
		{"other wrapped source", wrapped{a}, wrapped{b}, false},
		{"a wrapper holding something uncomparable", wrapped{[]int{1}}, wrapped{[]int{1}}, false},
	}
	for _, c := range cases {
		if got := same(c.opened, c.at); got != c.want {
			t.Errorf("%s: same = %v, want %v", c.name, got, c.want)
		}
	}
}
