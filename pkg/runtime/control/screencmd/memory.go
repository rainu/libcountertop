package screencmd

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const smallestShown = 1 << 20

type traceEvent struct {
	Ph   string `json:"ph"`
	Pid  int    `json:"pid"`
	Name string `json:"name"`
	Args struct {
		Name   string `json:"name"`
		Labels string `json:"labels"`
		Dumps  struct {
			ProcessTotals map[string]json.RawMessage `json:"process_totals"`
			Allocators    map[string]struct {
				Attrs map[string]struct {
					Units string `json:"units"`
					Value string `json:"value"`
				} `json:"attrs"`
			} `json:"allocators"`
		} `json:"dumps"`
	} `json:"args"`
}

type allocator struct {
	name string
	size int64
}

type process struct {
	pid       int
	footprint int64
	peak      int64
	allocated []allocator
}

func allocators(events []json.RawMessage) string {
	names := map[int][]string{}
	dumped := map[int]*process{}
	for _, raw := range events {
		var e traceEvent
		if json.Unmarshal(raw, &e) != nil {
			continue
		}
		switch e.Ph {
		case "M":
			if e.Name == "process_name" || e.Name == "process_labels" {
				names[e.Pid] = append(names[e.Pid], cmp.Or(e.Args.Name, e.Args.Labels))
			}
		case "v":
			p := dumped[e.Pid]
			if p == nil {
				p = &process{pid: e.Pid}
				dumped[e.Pid] = p
			}
			totals := e.Args.Dumps.ProcessTotals
			p.footprint = max(p.footprint, hexSize(totals["private_footprint_bytes"]))
			p.peak = max(p.peak, hexSize(totals["peak_resident_set_size"]))
			for name, a := range e.Args.Dumps.Allocators {
				size, ok := a.Attrs["size"]
				if strings.Contains(name, "/") || !ok || size.Units != "bytes" {
					continue
				}
				n, err := strconv.ParseInt(size.Value, 16, 64)
				if err != nil || n < smallestShown {
					continue
				}
				p.allocated = append(p.allocated, allocator{name: name, size: n})
			}
		}
	}
	if len(dumped) == 0 {
		return "no memory dump in the trace\n"
	}
	list := make([]*process, 0, len(dumped))
	for _, p := range dumped {
		slices.SortFunc(p.allocated, func(a, b allocator) int {
			return cmp.Or(cmp.Compare(b.size, a.size), strings.Compare(a.name, b.name))
		})
		list = append(list, p)
	}
	slices.SortFunc(list, func(a, b *process) int {
		return cmp.Or(cmp.Compare(b.footprint, a.footprint), cmp.Compare(a.pid, b.pid))
	})

	var b strings.Builder
	for _, p := range list {
		fmt.Fprintf(
			&b,
			"pid %d %s  footprint %s  peak resident %s\n",
			p.pid,
			strings.Join(names[p.pid], " "),
			mb(p.footprint),
			mb(p.peak),
		)
		for _, a := range p.allocated {
			fmt.Fprintf(&b, "  %-22s %s\n", a.name, mb(a.size))
		}
	}
	return b.String()
}

func hexSize(raw json.RawMessage) int64 {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return 0
	}
	n, err := strconv.ParseInt(s, 16, 64)
	if err != nil {
		return 0
	}
	return n
}

func mb(n int64) string { return fmt.Sprintf("%.1f MB", float64(n)/(1<<20)) }
