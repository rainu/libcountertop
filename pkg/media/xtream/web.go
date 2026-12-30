package xtream

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const (
	FoundMost = 200
	bodyMost  = 64 << 10
)

type webNode struct {
	Path     string    `json:"path"`
	Label    string    `json:"label"`
	State    string    `json:"state"`
	On       int       `json:"on"`
	Of       int       `json:"of"`
	Children []webNode `json:"children,omitempty"`
}

var stateNames = [...]string{AllOff: "off", SomeOn: "some", AllOn: "on"}

func webTree(n *Node, p schema.IPTVPick) webNode {
	st, on, of := n.State(p)
	out := webNode{Path: n.Path, Label: n.Label, State: stateNames[st], On: on, Of: of}
	for _, c := range n.Children {
		out.Children = append(out.Children, webTree(c, p))
	}
	return out
}

type webChannel struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Favorite bool   `json:"favorite"`
}

func (s *Service) Handler() http.Handler {
	r := chi.NewRouter()
	r.Get("/", s.webCategories)
	r.Put("/flip", s.webFlip)
	r.Get("/channels", s.webChannels)
	r.Put("/favorites", s.webArrangeFavorites)
	r.Put("/favorites/{id}", s.webSetFavorite)
	return r
}

func (s *Service) webCategories(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), callTime)
	defer cancel()
	c, err := s.signIn()
	if err != nil {
		unavailable(w, err)
		return
	}
	cats, err := s.liveCategories(ctx, c)
	if err != nil {
		unavailable(w, err)
		return
	}
	reply(w, webTree(Tree(cats), s.Pick()))
}

func (s *Service) webFlip(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path *string `json:"path"`
		On   *bool   `json:"on"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, bodyMost)).Decode(&body); err != nil ||
		body.Path == nil || body.On == nil {
		http.Error(w, "send path and on", http.StatusBadRequest)
		return
	}
	if err := s.Flip(*body.Path, *body.On); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.webCategories(w, r)
}

func (s *Service) webChannels(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), callTime)
	defer cancel()
	c, err := s.signIn()
	if err != nil {
		unavailable(w, err)
		return
	}
	all, err := s.allChannels(ctx, c)
	if err != nil {
		unavailable(w, err)
		return
	}
	offered := s.offered(ctx, c, all)
	starred := s.Favorites()
	listed := StarredFirst(offered, starred)
	if want := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q"))); want != "" {
		listed = slices.DeleteFunc(listed, func(ch Channel) bool {
			return !strings.Contains(strings.ToLower(ch.Name), want)
		})
	}
	more := max(len(listed)-FoundMost, 0)
	listed = listed[:len(listed)-more]
	at := make(map[string]bool, len(starred))
	for _, id := range starred {
		at[id] = true
	}
	out := make([]webChannel, len(listed))
	for i, ch := range listed {
		out[i] = webChannel{ID: ch.ID, Name: ch.Name, Favorite: at[strconv.FormatInt(ch.ID, 10)]}
	}
	reply(w, map[string]any{"channels": out, "more": more})
}

func (s *Service) webSetFavorite(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.Error(w, "send a channel id", http.StatusBadRequest)
		return
	}
	var body struct {
		On *bool `json:"on"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, bodyMost)).Decode(&body); err != nil ||
		body.On == nil {
		http.Error(w, "send on", http.StatusBadRequest)
		return
	}
	if err := s.SetFavorite(id, *body.On); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) webArrangeFavorites(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []int64 `json:"ids"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, bodyMost)).Decode(&body); err != nil ||
		len(body.IDs) == 0 {
		http.Error(w, "send ids", http.StatusBadRequest)
		return
	}
	if err := s.ArrangeFavorites(body.IDs); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func unavailable(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway
	if errors.Is(err, ErrNoAccount) {
		status = http.StatusConflict
	}
	http.Error(w, err.Error(), status)
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Debug("writing an IPTV reply failed", "err", err)
	}
}
