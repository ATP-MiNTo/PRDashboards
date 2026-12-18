package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/update"
)

type desktopRun struct {
	out, errOut *syncBuffer
	stdin       *io.PipeWriter
	done        chan error
	cancel      context.CancelFunc
	port        int
	dir         string
}

func startDesktop(t *testing.T, dir string, mod ...func(*env)) *desktopRun {
	t.Helper()
	pr, pw := io.Pipe()
	d := &desktopRun{out: &syncBuffer{}, errOut: &syncBuffer{}, stdin: pw, done: make(chan error, 1), port: freePort(t), dir: dir}
	e := testEnv(d.out, d.errOut, make(chan string, 4))
	e.stdin = pr
	for _, m := range mod {
		m(&e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	go func() { d.done <- run(ctx, options{port: d.port, dataDir: dir, desktop: true}, e) }()
	t.Cleanup(func() {
		cancel()
		_ = pw.Close()
		select {
		case <-d.done:
		case <-time.After(5 * time.Second):
		}
	})
	return d
}

func (d *desktopRun) lines() []string {
	s := strings.TrimSuffix(d.out.String(), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func (d *desktopRun) waitLines(t *testing.T, n int) []string {
	t.Helper()
	waitFor(t, fmt.Sprintf("%d protocol lines", n), func() bool { return len(d.lines()) >= n })
	return d.lines()
}

func (d *desktopRun) send(t *testing.T, line string) {
	t.Helper()
	if _, err := io.WriteString(d.stdin, line+"\n"); err != nil {
		t.Fatal(err)
	}
}

func (d *desktopRun) get(t *testing.T, cookie string) update.Snapshot {
	t.Helper()
	resp := httpDo(t, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/api/update", d.port), "", cookie, "")
	var s update.Snapshot
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&s) != nil {
		t.Fatalf("GET /api/update: %d", resp.StatusCode)
	}
	return s
}

func TestDesktopFlag(t *testing.T) {
	if o, err := parseFlags(nil, io.Discard); err != nil || o.desktop {
		t.Fatalf("default: %+v %v", o, err)
	}
	if o, err := parseFlags([]string{"--desktop"}, io.Discard); err != nil || !o.desktop {
		t.Fatalf("flag: %+v %v", o, err)
	}
}

func TestDesktopWritesOnlyProtocolLinesToStdoutAndStopsWhenStdinCloses(t *testing.T) {
	dir := newDataDir(t)
	d := startDesktop(t, dir)
	lines := d.waitLines(t, 1)
	waitFor(t, "listening log", func() bool { return strings.Contains(d.errOut.String(), `"msg":"listening"`) })
	if len(lines) != 1 {
		t.Fatalf("stdout = %q", d.out.String())
	}
	var msg struct{ Type, URL string }
	if err := json.Unmarshal([]byte(lines[0]), &msg); err != nil || msg.Type != "ready" {
		t.Fatalf("ready line %q: %v", lines[0], err)
	}
	if !strings.HasPrefix(msg.URL, fmt.Sprintf("http://127.0.0.1:%d/auth/launch#t=", d.port)) {
		t.Fatalf("url %q", msg.URL)
	}
	if want := `{"type":"ready","url":"` + msg.URL + `"}`; lines[0] != want {
		t.Fatalf("line %q, want %q", lines[0], want)
	}
	// the token goes to the shell only, never to the log
	token := msg.URL[strings.Index(msg.URL, "#t=")+3:]
	if strings.Contains(d.errOut.String(), token) {
		t.Fatal("the launch token is in the log")
	}
	if o := d.out.String(); strings.Contains(o, `"level"`) {
		t.Fatalf("a log line reached stdout: %q", o)
	}
	// the launch token works
	resp := httpDo(t, http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/api/session", d.port), `{"launchToken":"`+token+`"}`, "", "")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("launch exchange %d", resp.StatusCode)
	}

	_ = d.stdin.Close() // EOF
	select {
	case err := <-d.done:
		if err != nil {
			t.Fatalf("shutdown: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not stop at EOF")
	}
	if len(d.lines()) != 1 {
		t.Fatalf("stdout after shutdown = %q", d.out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "launch.token")); !os.IsNotExist(err) {
		t.Fatal("launch.token left behind")
	}
}

func TestDesktopOpensNoBrowser(t *testing.T) {
	opened := make(chan string, 1)
	d := startDesktop(t, newDataDir(t), func(e *env) {
		e.open = func(u string) error { opened <- u; return nil }
	})
	d.waitLines(t, 1)
	_ = d.stdin.Close()
	<-d.done
	select {
	case u := <-opened:
		t.Fatalf("opened %s", u)
	default:
	}
	if strings.Contains(d.errOut.String(), "Open http") {
		t.Fatalf("announced the URL: %s", d.errOut.String())
	}
}

func TestDesktopUpdateProtocolEndToEnd(t *testing.T) {
	dir := newDataDir(t)
	d := startDesktop(t, dir)
	ready := d.waitLines(t, 1)[0]
	token := ready[strings.Index(ready, "#t=")+3 : len(ready)-2]
	base := fmt.Sprintf("http://127.0.0.1:%d", d.port)
	resp := httpDo(t, http.MethodPost, base+"/api/session", `{"launchToken":"`+token+`"}`, "", "")
	cookie := resp.Cookies()[0].Value
	sess := httpDo(t, http.MethodGet, base+"/api/session", "", cookie, "")
	var sb struct{ CsrfToken string }
	_ = json.NewDecoder(sess.Body).Decode(&sb)

	st := d.get(t, cookie)
	if !st.Supported || !st.Installable || st.State != update.Idle || st.Current != "test" {
		t.Fatalf("%+v", st)
	}

	// a manual check goes to the shell as one line
	if r := httpDo(t, http.MethodPost, base+"/api/update/check", "", cookie, sb.CsrfToken); r.StatusCode != http.StatusAccepted {
		t.Fatalf("check %d", r.StatusCode)
	}
	if got := d.waitLines(t, 2)[1]; got != `{"type":"check"}` {
		t.Fatalf("command %q", got)
	}

	// lines that must be ignored, then a good one
	d.send(t, `not json`)
	d.send(t, `{"type":"surprise","secret":"hunter2"}`)
	d.send(t, `{"type":"update-state","state":"bogus"}`)
	d.send(t, ``)
	d.send(t, `{"type":"update-state","state":"available","version":"9.0.0","date":"2026-12-20","notes":"## [9.0.0] - 2026-12-20\n### Added\n- Big thing\n"}`)
	waitFor(t, "available", func() bool { return d.get(t, cookie).State == update.Available })
	st = d.get(t, cookie)
	if st.Latest == nil || *st.Latest != "9.0.0" {
		t.Fatalf("%+v", st)
	}
	// "test" is not a version, so there are no entries to show
	if len(st.Entries) != 0 {
		t.Fatalf("entries for a dev build: %+v", st.Entries)
	}
	logs := d.errOut.String()
	if strings.Contains(logs, "hunter2") || strings.Contains(logs, "not json") || strings.Contains(logs, "surprise") {
		t.Fatalf("shell content in the log: %s", logs)
	}
	if !strings.Contains(logs, "malformed") {
		t.Fatalf("no warning for the malformed line: %s", logs)
	}

	// the first refresh may still be running: update_busy until it ends
	waitFor(t, "install accepted", func() bool {
		r := httpDo(t, http.MethodPost, base+"/api/update/install", "", cookie, sb.CsrfToken)
		if r.StatusCode != http.StatusAccepted && r.StatusCode != http.StatusConflict {
			t.Fatalf("install %d", r.StatusCode)
		}
		return r.StatusCode == http.StatusAccepted
	})
	if got := d.waitLines(t, 3)[2]; got != `{"type":"install"}` {
		t.Fatalf("command %q", got)
	}
	if n := len(d.lines()); n != 3 {
		t.Fatalf("stdout has %d lines: %q", n, d.out.String())
	}
}

func TestDesktopSecondInstanceWritesRunningAndExits75(t *testing.T) {
	dir := newDataDir(t)
	first := startDesktop(t, dir)
	first.waitLines(t, 1)

	second := startDesktop(t, dir)
	select {
	case err := <-second.done:
		if !errors.Is(err, errAlreadyRunning) {
			t.Fatalf("err %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("second instance did not return")
	}
	if got := second.out.String(); got != `{"type":"running"}`+"\n" {
		t.Fatalf("stdout = %q", got)
	}
	if exitAlreadyRunning != 75 {
		t.Fatal("exit code")
	}
}

func TestDesktopNeverPromptsForAPassphrase(t *testing.T) {
	dir := newDataDir(t)
	keyring.MockInitWithError(errors.New("no secret service"))
	t.Cleanup(keyring.MockInit)
	prompted := false
	d := startDesktop(t, dir, func(e *env) {
		e.prompt = func(bool) ([]byte, error) { prompted = true; return []byte("correct horse battery"), nil }
	})
	select {
	case err := <-d.done:
		if err == nil || !strings.Contains(err.Error(), "desktop app needs the OS keychain") {
			t.Fatalf("err %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no exit")
	}
	if prompted || d.out.String() != "" {
		t.Fatalf("prompted %v, stdout %q", prompted, d.out.String())
	}
}

func TestNonDesktopRunIsUnchanged(t *testing.T) {
	in := start(t, newDataDir(t), freePort(t), true)
	if strings.Contains(in.out.String(), `"type":"ready"`) {
		t.Fatal("protocol line outside desktop mode")
	}
	if !strings.Contains(in.errOut.String(), "Open http://127.0.0.1:") {
		t.Fatalf("stderr = %q", in.errOut.String())
	}
	if !strings.Contains(in.out.String(), `"msg":"listening"`) {
		t.Fatal("logs moved from stdout")
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestLineWriterAndShellLink(t *testing.T) {
	var buf bytes.Buffer
	lw := newLineWriter(&buf)
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = shellLink{out: lw}.Send("check")
			_ = lw.Write(readyMsg{Type: "ready", URL: "http://x/#t=a"})
		}()
	}
	wg.Wait()
	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	if len(lines) != 100 {
		t.Fatalf("%d lines", len(lines))
	}
	for _, l := range lines {
		if l != `{"type":"check"}` && l != `{"type":"ready","url":"http://x/#t=a"}` {
			t.Fatalf("torn line %q", l)
		}
	}
	if err := (shellLink{out: newLineWriter(failWriter{})}).Send("check"); err == nil {
		t.Fatal("write error swallowed")
	}
	if err := lw.Write(make(chan int)); err == nil {
		t.Fatal("unencodable value accepted")
	}
}

func TestReadShellLimits(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	svc := update.New(update.Options{Supported: true, Current: "1.0.0"})
	big := `{"type":"update-state","state":"none","notes":"` + strings.Repeat("a", maxShellLine) + `"}`
	// An oversize line is discarded and the next one is still read.
	good1 := `{"type":"update-state","state":"available","version":"1.2.0"}`
	if err := readShell(strings.NewReader(big+"\n"+good1+"\n"), svc, log); err != nil {
		t.Fatalf("an oversize line ended the loop: %v", err)
	}
	if svc.Snapshot().State != update.Available || svc.Snapshot().Latest == nil || *svc.Snapshot().Latest != "1.2.0" {
		t.Fatalf("line after the oversize one not applied: %+v", svc.Snapshot())
	}
	svc = update.New(update.Options{Supported: true, Current: "1.0.0"})
	// An oversize last line without a newline ends at EOF without an error.
	if err := readShell(strings.NewReader(big), svc, log); err != nil {
		t.Fatal(err)
	}
	ok := `{"type":"update-state","state":"available","version":"1.1.0","notes":"` + strings.Repeat("a", 600<<10) + `"}`
	if err := readShell(strings.NewReader(ok+"\n"), svc, log); err != nil {
		t.Fatal(err)
	}
	// 600 KiB of notes is over the service limit: rejected, state unchanged
	if svc.Snapshot().State != update.Idle {
		t.Fatalf("state %s", svc.Snapshot().State)
	}
	good := `{"type":"update-state","state":"available","version":"1.1.0"}`
	if err := readShell(strings.NewReader(good), svc, log); err != nil || svc.Snapshot().State != update.Available {
		t.Fatalf("last line without a newline: %v %s", err, svc.Snapshot().State)
	}
}
