package main

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/netguard"
)

const testHubToken = "k3J9xQ2mZpV8nLw0RtYb4HsD7cFgA1eUoIiX5MaNqPz"

func hubEnv(url, token string) env {
	return env{getenv: func(k string) string {
		switch k {
		case envHubURL:
			return url
		case envHubToken:
			return token
		}
		return ""
	}}
}

func TestHubFromEnv(t *testing.T) {
	cases := []struct {
		name, url, token string
		on               bool
		warn             bool
	}{
		{"neither set", "", "", false, false},
		{"both set", "http://127.0.0.1:4300/hub/v1", testHubToken, true, false},
		{"token only", "", testHubToken, false, true},
		{"url only", "http://127.0.0.1:4300/hub/v1", "", false, true},
		{"remote host", "http://example.com:4300/hub/v1", testHubToken, false, true},
		{"https", "https://127.0.0.1:4300/hub/v1", testHubToken, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var logs bytes.Buffer
			guard := netguard.New()
			got := hubFromEnv(hubEnv(c.url, c.token), guard, guard.Client(), slog.New(slog.NewTextHandler(&logs, nil)))
			if (got != nil) != c.on {
				t.Fatalf("enabled = %v, want %v", got != nil, c.on)
			}
			if c.warn != strings.Contains(logs.String(), "level=WARN") {
				t.Fatalf("log = %q", logs.String())
			}
			if strings.Contains(logs.String(), testHubToken) {
				t.Fatalf("the token is in the log: %s", logs.String())
			}
		})
	}
	if hubFromEnv(env{}, netguard.New(), http.DefaultClient, slog.New(slog.DiscardHandler)) != nil {
		t.Fatal("no getenv must mean off")
	}
}

func TestHubClientReachesOnlyTheHubAddress(t *testing.T) {
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testHubToken || r.Header.Get("Origin") != "" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"receivers":[{"id":"a","name":"A","accepts":["pr.new"],"running":true}]}`))
	}))
	defer hub.Close()
	guard := netguard.New()
	api := hubFromEnv(hubEnv(hub.URL+"/hub/v1", testHubToken), guard, guard.Client(), slog.New(slog.DiscardHandler))
	if api == nil {
		t.Fatal("hub off")
	}
	list, err := api.ListReceivers(context.Background())
	if err != nil || len(list) != 1 || list[0].ID != "a" {
		t.Fatalf("%v %v", list, err)
	}
	// the guard stays closed to every other loopback address
	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, other.URL, nil)
	if _, err := guard.Client().Do(req); err == nil {
		t.Fatal("another loopback server was reachable")
	}
}
