package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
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

func TestHomeBaseOpenKey(t *testing.T) {
	cases := []struct {
		name  string
		e     env
		hubOn bool
		want  string
	}{
		{"hub on", hubEnv("http://127.0.0.1:4300/hub/v1", testHubToken), true, testHubToken},
		{"hub off", hubEnv("http://127.0.0.1:4300/hub/v1", testHubToken), false, ""},
		{"no getenv", env{}, true, ""},
		{"short token", hubEnv("http://127.0.0.1:4300/hub/v1", "short"), true, ""},
		{"not base64url", hubEnv("http://127.0.0.1:4300/hub/v1", testHubToken[:40]+"+/="), true, ""},
	}
	for _, c := range cases {
		if got := homeBaseOpenKey(c.e, c.hubOn); got != c.want {
			t.Errorf("%s: got %q", c.name, got)
		}
	}
}

func homeBaseEnv(errOut *syncBuffer, out *syncBuffer) env {
	e := testEnv(out, errOut, make(chan string, 4))
	e.getenv = func(k string) string {
		switch k {
		case envHomeBase:
			return "1"
		case envHubURL:
			return "http://127.0.0.1:1/hub/v1"
		case envHubToken:
			return testHubToken
		}
		return ""
	}
	return e
}

func TestHomeBaseStartKeepsTheLaunchURLQuietAndServesOpen(t *testing.T) {
	dir := newDataDir(t)
	port := freePort(t)
	out, errOut := &syncBuffer{}, &syncBuffer{}
	e := homeBaseEnv(errOut, out)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, options{port: port, dataDir: dir, noBrowser: true}, e) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	waitFor(t, "server to listen", func() bool { return strings.Contains(out.String(), `"msg":"listening"`) })
	if strings.Contains(errOut.String(), "#t=") || strings.Contains(errOut.String(), "/auth/launch") {
		t.Fatalf("launch URL printed under HomeBase: %q", errOut.String())
	}
	if !strings.Contains(errOut.String(), "started by HomeBase") {
		t.Fatalf("neutral line missing: %q", errOut.String())
	}

	body := "{}"
	ts := strconv.FormatInt(e.clock().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(testHubToken))
	mac.Write([]byte(ts + "." + body))
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/homebase/open", port), strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-HomeBase-Timestamp", ts)
	req.Header.Set("X-HomeBase-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	resp, err := testClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got struct{ Path string }
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil || resp.StatusCode != http.StatusOK || !strings.HasPrefix(got.Path, "/auth/launch#t=") {
		t.Fatalf("%d %q %v", resp.StatusCode, got.Path, err)
	}
	if strings.Contains(out.String(), testHubToken) || strings.Contains(out.String(), got.Path[len("/auth/launch#t="):]) {
		t.Fatalf("secret in the log: %s", out.String())
	}

	// a second start under HomeBase prints no URL either
	second := &syncBuffer{}
	e2 := homeBaseEnv(second, &syncBuffer{})
	if err := run(context.Background(), options{port: port, dataDir: dir, noBrowser: true}, e2); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(second.String(), "#t=") || !strings.Contains(second.String(), "started by HomeBase") {
		t.Fatalf("second start printed %q", second.String())
	}
}

func TestNoHubNoOpenRoute(t *testing.T) {
	dir := newDataDir(t)
	port := freePort(t)
	in := start(t, dir, port, true)
	resp, err := testClient.Post(fmt.Sprintf("http://127.0.0.1:%d/homebase/open", port), "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusUnauthorized {
		t.Fatalf("route served without a hub: %d", resp.StatusCode)
	}
	if !strings.Contains(in.errOut.String(), "/auth/launch#t=") {
		t.Fatal("outside HomeBase the URL is still printed")
	}
}
