package screencmd

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/ygelfand/libcountertop/pkg/media/cast/engine"
)

const (
	infoWait   = 5 * time.Second
	dumpWait   = time.Minute
	longestRun = 10 * time.Minute
)

func Engine(host func() *engine.Host) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "engine",
		Short: "Reach into the pages the cast engine holds",
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "pages",
			Short: "Every page the engine holds: its name, address and title",
			Args:  cobra.NoArgs,
			RunE: func(c *cobra.Command, _ []string) error {
				pages := host().Pages()
				if len(pages) == 0 {
					c.Println("no pages")
					return nil
				}
				for _, p := range pages {
					ctx, cancel := context.WithTimeout(c.Context(), infoWait)
					info, err := p.Info(ctx)
					cancel()
					if err != nil {
						c.Printf("%-10s %v\n", p.Name(), err)
						continue
					}
					c.Printf("%-10s %s  %q\n", p.Name(), info.URL, info.Title)
				}
				return nil
			},
		},
		&cobra.Command{
			Use:   "call PAGE METHOD [PARAMS_JSON]",
			Short: "Send one DevTools method to a page and print the reply",
			Args:  cobra.RangeArgs(2, 3),
			RunE: func(c *cobra.Command, args []string) error {
				p, err := page(host(), args[0])
				if err != nil {
					return err
				}
				var params any
				if len(args) == 3 {
					if !json.Valid([]byte(args[2])) {
						return fmt.Errorf("params are not JSON: %s", args[2])
					}
					params = json.RawMessage(args[2])
				}
				reply, err := p.Request(c.Context(), args[1], params)
				if err != nil {
					return err
				}
				c.Println(string(reply))
				return nil
			},
		},
		&cobra.Command{
			Use:   "watch PAGE SECONDS PATH DOMAIN...",
			Short: "Enable DevTools domains on a page and write their events to PATH as JSON lines",
			Args:  cobra.MinimumNArgs(4),
			RunE: func(c *cobra.Command, args []string) error {
				p, err := page(host(), args[0])
				if err != nil {
					return err
				}
				seconds, err := strconv.Atoi(args[1])
				if err != nil || seconds < 1 || time.Duration(seconds)*time.Second > longestRun {
					return fmt.Errorf("seconds: 1 to %d", int(longestRun.Seconds()))
				}
				n, err := watch(
					c.Context(),
					p,
					time.Duration(seconds)*time.Second,
					args[2],
					args[3:],
				)
				if err != nil {
					return err
				}
				c.Printf("%d events in %s\n", n, args[2])
				return nil
			},
		},
		&cobra.Command{
			Use:   "eval PAGE EXPRESSION",
			Short: "Run a JavaScript expression in a page and print its value",
			Args:  cobra.MinimumNArgs(2),
			RunE: func(c *cobra.Command, args []string) error {
				p, err := page(host(), args[0])
				if err != nil {
					return err
				}
				value, err := p.Eval(c.Context(), strings.Join(args[1:], " "))
				if err != nil {
					return err
				}
				c.Println(value)
				return nil
			},
		},
		&cobra.Command{
			Use:   "memory PAGE PATH",
			Short: "Take one detailed memory dump, write its trace to PATH and print each process's allocators",
			Args:  cobra.ExactArgs(2),
			RunE: func(c *cobra.Command, args []string) error {
				p, err := page(host(), args[0])
				if err != nil {
					return err
				}
				ctx, cancel := context.WithTimeout(c.Context(), dumpWait)
				defer cancel()
				events, err := p.MemoryDump(ctx)
				if err != nil {
					return err
				}
				trace, err := json.Marshal(map[string]any{"traceEvents": events})
				if err != nil {
					return err
				}
				if err := os.WriteFile(args[1], trace, 0o644); err != nil {
					return err
				}
				c.Print(allocators(events))
				return nil
			},
		},
	)
	return cmd
}

func page(host *engine.Host, name string) (*engine.Page, error) {
	var found []*engine.Page
	var names []string
	for _, p := range host.Pages() {
		names = append(names, p.Name())
		if p.Name() == name {
			found = append(found, p)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return nil, fmt.Errorf("no page named %q; pages: %s", name, strings.Join(names, ", "))
	}
	return nil, fmt.Errorf("%d pages named %q", len(found), name)
}

func watch(
	ctx context.Context,
	p *engine.Page,
	d time.Duration,
	path string,
	domains []string,
) (int, error) {
	f, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	w := bufio.NewWriter(f)

	var (
		mu     sync.Mutex
		n      int
		failed error
		over   bool
	)
	started := time.Now()
	stop := p.Events.Listen(func(e engine.Event) {
		domain, _, _ := strings.Cut(e.Method, ".")
		if !contains(domains, domain) {
			return
		}
		line, err := json.Marshal(struct {
			At     float64         `json:"at"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params,omitempty"`
		}{time.Since(started).Seconds(), e.Method, e.Params})
		mu.Lock()
		defer mu.Unlock()
		if over || failed != nil {
			return
		}
		if err == nil {
			_, err = w.Write(append(line, '\n'))
		}
		failed = err
		n++
	})
	for _, domain := range domains {
		if _, err := p.Request(ctx, domain+".enable", nil); err != nil {
			stop()
			return 0, err
		}
	}
	select {
	case <-time.After(d):
	case <-ctx.Done():
	}
	stop()
	mu.Lock()
	defer mu.Unlock()
	over = true
	if failed != nil {
		return n, failed
	}
	return n, w.Flush()
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
