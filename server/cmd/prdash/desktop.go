package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/update"
)

// Desktop mode (--desktop): the Tauri shell runs this binary as a sidecar. The shell and the app
// talk JSON lines, one object per line, over the sidecar's stdout (app to shell) and stdin (shell to
// app). Everything else the app logs goes to stderr. The protocol is in docs/features/updates.md.

// exitAlreadyRunning is the exit code of a desktop start that found the data dir locked.
const exitAlreadyRunning = 75

// errAlreadyRunning is returned by run when another instance holds the lock in desktop mode. main
// maps it to exitAlreadyRunning.
var errAlreadyRunning = errors.New("another instance is running")

// maxShellLine is the longest line the app reads from the shell.
const maxShellLine = 1 << 20

// errDesktopNoKeychain is the failure of the secrets backend in desktop mode: stdin is the protocol
// pipe, so the passphrase prompt of the encrypted file is never offered.
var errDesktopNoKeychain = errors.New("the desktop app needs the OS keychain, and none is available on this system")

// Message types of the protocol.
const (
	msgReady       = "ready"
	msgRunning     = "running"
	msgUpdateState = "update-state"
)

// lineWriter writes one JSON object per line to w. It is safe for concurrent use: the start-up
// code and the update service both write to the same pipe.
type lineWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func newLineWriter(w io.Writer) *lineWriter { return &lineWriter{w: w} }

// Write encodes v as one line.
func (l *lineWriter) Write(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	l.mu.Lock()
	defer l.mu.Unlock()
	_, err = l.w.Write(b)
	return err
}

// readyMsg is `{"type":"ready","url":"..."}`. The URL holds the launch token and goes only to the
// parent process.
type readyMsg struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

type typeMsg struct {
	Type string `json:"type"`
}

// shellLink sends the commands of the update service to the shell.
type shellLink struct{ out *lineWriter }

// Send writes `{"type":"check"}` or `{"type":"install"}`.
func (s shellLink) Send(cmd string) error { return s.out.Write(typeMsg{Type: cmd}) }

// shellMsg is a line from the shell. Fields that are not set stay empty.
type shellMsg struct {
	Type    string `json:"type"`
	State   string `json:"state"`
	Version string `json:"version"`
	Date    string `json:"date"`
	Notes   string `json:"notes"`
	Message string `json:"message"`
}

// readShell reads JSON lines from r until EOF or a read error, handing each to the update service.
// It returns nil at EOF and the error otherwise. A line over maxShellLine is discarded with a
// warning and reading continues. Nothing of a line is logged.
func readShell(r io.Reader, svc *update.Service, log *slog.Logger) error {
	br := bufio.NewReaderSize(r, 64<<10)
	var line []byte
	oversize := false
	for {
		part, isPrefix, err := br.ReadLine()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if !oversize {
			if len(line)+len(part) > maxShellLine {
				oversize = true
				line = line[:0]
			} else {
				line = append(line, part...)
			}
		}
		if isPrefix {
			continue
		}
		if oversize {
			log.Warn("discarded a line from the shell that is over the size limit")
		} else if len(line) > 0 {
			handleShellLine(line, svc, log)
		}
		line = line[:0]
		oversize = false
	}
}

func handleShellLine(line []byte, svc *update.Service, log *slog.Logger) {
	var m shellMsg
	if err := json.Unmarshal(line, &m); err != nil {
		log.Warn("ignored a malformed line from the shell")
		return
	}
	switch m.Type {
	case msgUpdateState:
		if err := svc.Apply(update.Input{State: m.State, Version: m.Version, Date: m.Date, Notes: m.Notes, Message: m.Message}); err != nil {
			log.Warn("ignored an update state from the shell", "reason", err.Error())
		}
	default:
		log.Debug("ignored a line of an unknown type from the shell")
	}
}
