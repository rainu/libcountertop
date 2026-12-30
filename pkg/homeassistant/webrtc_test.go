package homeassistant

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/ygelfand/go-esphome-device/api"
)

func TestStunServersReadsTheIntegrationsReply(t *testing.T) {
	want := []string{"stun:a.example:3478", "stun:b.example:80"}
	inner, _ := json.Marshal(map[string]any{"urls": want})
	outer, _ := json.Marshal(map[string]string{"response": string(inner)})
	var asked string
	h, f := connected(func(req *api.HomeassistantActionRequest) *api.HomeassistantActionResponse {
		asked = req.GetService()
		return &api.HomeassistantActionResponse{Success: true, ResponseData: outer}
	})
	h.links[f] = &link{access: Allowed, integration: IntegrationReady, protocol: Protocol}

	got, err := h.StunServers(context.Background())
	if err != nil || asked != "echolocal.stun_servers" || !slices.Equal(got, want) {
		t.Errorf("called %s, got %v, %v", asked, got, err)
	}
}
