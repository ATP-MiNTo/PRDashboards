// Package homebase talks to the HomeBase notification hub: it lists the apps that can receive
// messages and sends messages to them, and routes this app's events (a merge, a new pull request, a
// failed check, a ticket move) to the apps the person chose. The hub address and token come from the
// environment HomeBase sets; the token lives in memory only and is never logged, stored or returned.
// Every call goes through netguard.
package homebase

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

const maxResponse = 1 << 20

var codePattern = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)

// Error is a hub answer that is not a success. Code is the hub's problem code ("" when it sent
// none or one that is not a plain code). The hub's text is never kept, so nothing it echoes can
// reach a log or a response.
type Error struct {
	Status     int
	Code       string
	RetryAfter time.Duration
}

func (e *Error) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("homebase hub answered %d %s", e.Status, e.Code)
	}
	return fmt.Sprintf("homebase hub answered %d", e.Status)
}

// Client calls the hub with the bearer token of this run.
type Client struct {
	http  *http.Client
	base  string
	token string
}

// NewClient returns a client over c, which must be the netguard client. The token is only ever
// put in the Authorization header.
func NewClient(c *http.Client, base, token string) *Client {
	hc := *c
	// The hub never redirects; following one would send the token somewhere else.
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{http: &hc, base: base, token: token}
}

func (c *Client) do(ctx context.Context, method, path string, body []byte, out any) error {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return errors.New("homebase request could not be built")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// url.Error carries the URL, which holds no secret; context errors stay matchable.
		return fmt.Errorf("homebase hub unreachable: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return fmt.Errorf("homebase hub answer unreadable: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return hubError(resp, raw)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return errors.New("homebase hub sent an answer this app cannot read")
	}
	return nil
}

func hubError(resp *http.Response, raw []byte) *Error {
	e := &Error{Status: resp.StatusCode}
	var p struct {
		Code string `json:"code"`
	}
	if json.Unmarshal(raw, &p) == nil && codePattern.MatchString(p.Code) {
		e.Code = p.Code
	}
	if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
		e.RetryAfter = time.Duration(s) * time.Second
	}
	return e
}

// ListReceivers makes one unfiltered GET /receivers. The caller filters by accepts.
func (c *Client) ListReceivers(ctx context.Context) ([]Receiver, error) {
	var out struct {
		Receivers []Receiver `json:"receivers"`
	}
	if err := c.do(ctx, http.MethodGet, "/receivers", nil, &out); err != nil {
		return nil, err
	}
	if out.Receivers == nil {
		out.Receivers = []Receiver{}
	}
	for i := range out.Receivers {
		if out.Receivers[i].Accepts == nil {
			out.Receivers[i].Accepts = []string{}
		}
	}
	return out.Receivers, nil
}

// Send posts one message. Any answer other than 202 is an *Error.
func (c *Client) Send(ctx context.Context, m Message) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, "/messages", b, nil)
}
