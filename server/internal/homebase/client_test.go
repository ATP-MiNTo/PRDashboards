package homebase

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testToken = "tok_0123456789abcdefghijklmnopqrstuvwxyzABC"

func hubServer(t *testing.T, h http.HandlerFunc) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return NewClient(srv.Client(), srv.URL+"/hub/v1", testToken), srv
}

func problem(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "x", "title": "echoed secret " + testToken, "status": status, "code": code})
}

func TestListReceiversSendsBearerAndNoBrowserHeaders(t *testing.T) {
	var got *http.Request
	c, _ := hubServer(t, func(w http.ResponseWriter, r *http.Request) {
		got = r
		_, _ = w.Write([]byte(`{"receivers":[{"id":"illusion","name":"Project Illusion","accepts":["pr.merged"],"running":true},{"id":"b","name":"B","accepts":null,"running":false}]}`))
	})
	list, err := c.ListReceivers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Method != http.MethodGet || got.URL.Path != "/hub/v1/receivers" || got.URL.RawQuery != "" {
		t.Fatalf("request = %s %s", got.Method, got.URL)
	}
	if got.Header.Get("Authorization") != "Bearer "+testToken {
		t.Fatalf("authorization = %q", got.Header.Get("Authorization"))
	}
	for _, h := range []string{"Origin", "Sec-Fetch-Site", "Cookie", "Referer"} {
		if v := got.Header.Get(h); v != "" {
			t.Fatalf("%s header sent: %q", h, v)
		}
	}
	if len(list) != 2 || list[0].ID != "illusion" || !list[0].Running || list[1].Accepts == nil {
		t.Fatalf("list = %+v", list)
	}
}

func TestSend(t *testing.T) {
	var got *http.Request
	var body map[string]any
	c, _ := hubServer(t, func(w http.ResponseWriter, r *http.Request) {
		got = r
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"id":"1","deliveries":[]}`))
	})
	err := c.Send(context.Background(), Message{To: "illusion", Type: TypePRNew, Title: "T", Data: map[string]any{"n": 1}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Method != http.MethodPost || got.URL.Path != "/hub/v1/messages" || got.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("request = %s %s %q", got.Method, got.URL.Path, got.Header.Get("Content-Type"))
	}
	if got.Header.Get("Origin") != "" || got.Header.Get("Sec-Fetch-Site") != "" {
		t.Fatal("browser headers sent")
	}
	if got.Header.Get("Authorization") != "Bearer "+testToken {
		t.Fatal("no bearer")
	}
	if len(body) != 4 || body["to"] != "illusion" || body["type"] != TypePRNew || body["title"] != "T" {
		t.Fatalf("body = %v (empty priority and body must be left out)", body)
	}
}

func TestSendErrors(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		code       string
		retryAfter string
		want       Error
	}{
		{"unauthenticated", 401, "unauthenticated", "", Error{Status: 401, Code: "unauthenticated"}},
		{"not accepted", 422, "hub_type_not_accepted", "", Error{Status: 422, Code: "hub_type_not_accepted"}},
		{"rate limited", 429, "rate_limited", "3", Error{Status: 429, Code: "rate_limited", RetryAfter: 3 * time.Second}},
		{"odd code is dropped", 500, "Not A Code!", "", Error{Status: 500}},
		{"bad retry after", 429, "rate_limited", "soon", Error{Status: 429, Code: "rate_limited"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cl, _ := hubServer(t, func(w http.ResponseWriter, _ *http.Request) {
				if c.retryAfter != "" {
					w.Header().Set("Retry-After", c.retryAfter)
				}
				problem(w, c.status, c.code)
			})
			err := cl.Send(context.Background(), Message{To: "a", Type: "t", Title: "x"})
			var he *Error
			if !errors.As(err, &he) || *he != c.want {
				t.Fatalf("err = %#v, want %+v", err, c.want)
			}
			if strings.Contains(err.Error(), testToken) {
				t.Fatalf("error text leaks what the hub echoed: %v", err)
			}
		})
	}
}

func TestNoRedirectIsFollowed(t *testing.T) {
	hit := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
	defer other.Close()
	c, _ := hubServer(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, http.StatusFound) })
	err := c.Send(context.Background(), Message{To: "a", Type: "t", Title: "x"})
	var he *Error
	if !errors.As(err, &he) || he.Status != http.StatusFound || hit {
		t.Fatalf("err = %v, redirect target hit = %v", err, hit)
	}
}

func TestUnreachableAndUnreadable(t *testing.T) {
	c, srv := hubServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("not json")) })
	if _, err := c.ListReceivers(context.Background()); err == nil || strings.Contains(err.Error(), "not json") {
		t.Fatalf("unreadable answer: %v", err)
	}
	srv.Close()
	err := c.Send(context.Background(), Message{To: "a", Type: "t", Title: "x"})
	var he *Error
	if err == nil || errors.As(err, &he) || strings.Contains(err.Error(), testToken) {
		t.Fatalf("unreachable: %v", err)
	}
}
