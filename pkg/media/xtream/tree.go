package xtream

import (
	"slices"
	"strings"
	"unicode"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const Separator = "|"

const joiner = " " + Separator + " "

type Node struct {
	Path     string
	Label    string
	Category *Category
	Children []*Node
}

func (n *Node) Leaf() bool { return n.Category != nil }

func trim(s string) string { return strings.TrimFunc(s, unicode.IsSpace) }

func parts(name string) []string {
	var out []string
	for _, p := range strings.Split(name, Separator) {
		if p = trim(p); p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		out = []string{trim(name)}
	}
	return out
}

func Tree(cats []Category) *Node {
	root := &Node{}
	groups := map[string]*Node{"": root}
	for _, c := range cats {
		ps := parts(c.Name)
		parent := root
		for i := range len(ps) - 1 {
			path := strings.Join(ps[:i+1], joiner)
			g, ok := groups[path]
			if !ok {
				g = &Node{Path: path, Label: ps[i]}
				groups[path] = g
				parent.Children = append(parent.Children, g)
			}
			parent = g
		}
		parent.Children = append(parent.Children, &Node{
			Path:     strings.Join(ps, joiner),
			Label:    ps[len(ps)-1],
			Category: &c,
		})
	}
	for len(root.Children) == 1 && !root.Children[0].Leaf() {
		root.Children = root.Children[0].Children
	}
	return root
}

func (n *Node) Leaves() []*Node {
	if n.Leaf() {
		return []*Node{n}
	}
	var out []*Node
	for _, c := range n.Children {
		out = append(out, c.Leaves()...)
	}
	return out
}

func (n *Node) Trail(path string) []*Node {
	if n.Path == path {
		return []*Node{n}
	}
	for _, c := range n.Children {
		if c.Path != "" && Under(path, c.Path) {
			if found := c.Trail(path); found != nil {
				return append([]*Node{n}, found...)
			}
		}
	}
	return nil
}

func ancestry(path string) []string {
	out := []string{path}
	for path != "" {
		at := strings.LastIndex(path, joiner)
		if at < 0 {
			path = ""
		} else {
			path = path[:at]
		}
		out = append(out, path)
	}
	return out
}

func Shows(p schema.IPTVPick, path string) bool {
	for _, at := range ancestry(path) {
		switch {
		case slices.Contains(p.Off, at):
			return false
		case slices.Contains(p.On, at):
			return true
		}
	}
	return true
}

func Under(path, parent string) bool {
	return parent == "" || path == parent || strings.HasPrefix(path, parent+joiner)
}

func Flip(p schema.IPTVPick, path string, on bool) schema.IPTVPick {
	keep := func(list []string) []string {
		return slices.DeleteFunc(
			slices.Clone(list),
			func(at string) bool { return Under(at, path) },
		)
	}
	out := schema.IPTVPick{On: keep(p.On), Off: keep(p.Off)}
	inherited := true
	if path != "" {
		inherited = Shows(out, ancestry(path)[1])
	}
	switch {
	case on == inherited:
	case on:
		out.On = append(out.On, path)
	default:
		out.Off = append(out.Off, path)
	}
	return out
}

type State int

const (
	AllOff State = iota
	SomeOn
	AllOn
)

func (n *Node) State(p schema.IPTVPick) (State, int, int) {
	leaves := n.Leaves()
	on := 0
	for _, l := range leaves {
		if Shows(p, l.Path) {
			on++
		}
	}
	switch {
	case on == 0:
		return AllOff, on, len(leaves)
	case on == len(leaves):
		return AllOn, on, len(leaves)
	}
	return SomeOn, on, len(leaves)
}

func (n *Node) Picked(p schema.IPTVPick) *Node {
	if n.Leaf() {
		if Shows(p, n.Path) {
			return n
		}
		return nil
	}
	out := &Node{Path: n.Path, Label: n.Label}
	for _, c := range n.Children {
		if kept := c.Picked(p); kept != nil {
			out.Children = append(out.Children, kept)
		}
	}
	if len(out.Children) == 0 && n.Path != "" {
		return nil
	}
	return out
}

func (n *Node) Matching(query string) *Node {
	want := strings.ToLower(trim(query))
	if want == "" || strings.Contains(strings.ToLower(n.Label), want) {
		return n
	}
	if n.Leaf() {
		return nil
	}
	out := &Node{Path: n.Path, Label: n.Label}
	for _, c := range n.Children {
		if kept := c.Matching(query); kept != nil {
			out.Children = append(out.Children, kept)
		}
	}
	if len(out.Children) == 0 {
		return nil
	}
	return out
}

func LeafPaths(root *Node) map[string]string {
	out := map[string]string{}
	for _, l := range root.Leaves() {
		out[l.Category.ID] = l.Path
	}
	return out
}

func SharedPrefix(names []string) string {
	if len(names) < 2 {
		return ""
	}
	first := names[0]
	for i := len(first) - 1; i >= 0; i-- {
		if first[i] != '|' && first[i] != ':' {
			continue
		}
		prefix := first[:i+1]
		if !slices.ContainsFunc(names, func(n string) bool {
			return !strings.HasPrefix(n, prefix) || trim(n[len(prefix):]) == ""
		}) {
			return prefix
		}
	}
	return ""
}

func Shown(name, shared string) string { return trim(strings.TrimPrefix(name, shared)) }

func flip(list []string, item string) []string {
	if i := slices.Index(list, item); i >= 0 {
		return slices.Delete(slices.Clone(list), i, i+1)
	}
	return append(slices.Clone(list), item)
}
