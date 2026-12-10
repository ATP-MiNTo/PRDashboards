package auth

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"
	"sync"
	"time"
)

const (
	// LaunchTokenTTL is how long a launch token stays valid.
	LaunchTokenTTL = 2 * time.Minute
	// LaunchRotateEvery is how often the token file is refreshed.
	LaunchRotateEvery = time.Minute

	tokenBytes = 32
	maxLive    = 2
	// maxIssued caps the tokens handed out through Issue. They live apart from the rotating pair so
	// issuing one never pushes out the token the start script just opened.
	maxIssued = 8
)

type launchToken struct {
	value   string
	expires time.Time
}

// LaunchFile is the content of launch.token: the port of the running instance and its newest
// token, so a second start opens the browser on the right port.
type LaunchFile struct {
	Port  int    `json:"port"`
	Token string `json:"token"`
}

var launchTokenShape = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// ReadLaunchFile reads and validates the launch file at path.
func ReadLaunchFile(path string) (LaunchFile, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // path is built from the data dir
	if err != nil {
		return LaunchFile{}, err
	}
	var f LaunchFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return LaunchFile{}, fmt.Errorf("launch file is not valid: %w", err)
	}
	if f.Port < 1 || f.Port > 65535 || !launchTokenShape.MatchString(f.Token) {
		return LaunchFile{}, errors.New("launch file has an invalid port or token")
	}
	return f, nil
}

// Launcher issues one-time launch tokens and keeps the newest one, with the listening port, in a
// 0600 file so a second start of the binary can open the browser on the running instance.
type Launcher struct {
	path  string
	port  int
	clock func() time.Time
	rand  io.Reader
	log   *slog.Logger
	every time.Duration

	mu   sync.Mutex
	live []launchToken
	// issued holds the tokens minted on request (for HomeBase). They are never written to the token
	// file and do not count against maxLive.
	issued []launchToken
}

// NewLauncher creates a launcher and writes the first token to path.
func NewLauncher(path string, port int, clock func() time.Time, rnd io.Reader, log *slog.Logger) (*Launcher, error) {
	l := &Launcher{path: path, port: port, clock: clock, rand: rnd, log: log, every: LaunchRotateEvery}
	if err := l.Rotate(); err != nil {
		return nil, err
	}
	return l, nil
}

// Current returns the newest token.
func (l *Launcher) Current() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.live[len(l.live)-1].value
}

// Rotate issues a new token and writes it to the token file. The previous token stays valid until
// it expires.
func (l *Launcher) Rotate() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.rotateLocked()
}

func (l *Launcher) rotateLocked() error {
	buf := make([]byte, tokenBytes)
	if _, err := io.ReadFull(l.rand, buf); err != nil {
		return err
	}
	now := l.clock()
	l.prune(now)
	t := launchToken{value: base64.RawURLEncoding.EncodeToString(buf), expires: now.Add(LaunchTokenTTL)}
	l.live = append(l.live, t)
	if len(l.live) > maxLive {
		l.live = l.live[len(l.live)-maxLive:]
	}
	content, err := json.Marshal(LaunchFile{Port: l.port, Token: t.value})
	if err != nil {
		return err
	}
	return WriteFileAtomic(l.path, content)
}

func (l *Launcher) prune(now time.Time) {
	l.live = keepLive(l.live, now)
	l.issued = keepLive(l.issued, now)
}

func keepLive(ts []launchToken, now time.Time) []launchToken {
	kept := ts[:0]
	for _, t := range ts {
		if now.Before(t.expires) {
			kept = append(kept, t)
		}
	}
	return kept
}

// Issue mints a fresh one-time launch token on request. It has the same lifetime and single use as
// the rotating tokens, but it is kept in its own set and is not written to the token file: the
// token the start script just opened stays valid, and the file keeps naming the rotating token.
// At most maxIssued issued tokens are live; the oldest is dropped beyond that.
func (l *Launcher) Issue() (string, error) {
	buf := make([]byte, tokenBytes)
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, err := io.ReadFull(l.rand, buf); err != nil {
		return "", err
	}
	now := l.clock()
	l.prune(now)
	t := launchToken{value: base64.RawURLEncoding.EncodeToString(buf), expires: now.Add(LaunchTokenTTL)}
	l.issued = append(l.issued, t)
	if len(l.issued) > maxIssued {
		l.issued = l.issued[len(l.issued)-maxIssued:]
	}
	return t.value, nil
}

// Consume reports whether candidate is a live launch token. A matching rotating token is spent and a
// new one is issued; a token from Issue is spent and nothing else changes.
func (l *Launcher) Consume(candidate string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.prune(l.clock())
	for i, t := range l.issued {
		if subtle.ConstantTimeCompare([]byte(t.value), []byte(candidate)) == 1 {
			l.issued = append(l.issued[:i], l.issued[i+1:]...)
			return true
		}
	}
	match := -1
	for i, t := range l.live {
		if subtle.ConstantTimeCompare([]byte(t.value), []byte(candidate)) == 1 {
			match = i
		}
	}
	if match < 0 {
		return false
	}
	l.live = append(l.live[:match], l.live[match+1:]...)
	if err := l.rotateLocked(); err != nil {
		l.log.Error("rotate launch token", "err", err)
	}
	return true
}

// Run rotates the token on a fixed interval until ctx is done.
func (l *Launcher) Run(ctx context.Context) {
	t := time.NewTicker(l.every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := l.Rotate(); err != nil {
				l.log.Error("rotate launch token", "err", err)
			}
		}
	}
}

// Close removes the token file.
func (l *Launcher) Close() error {
	if err := os.Remove(l.path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// SetInterval changes the rotation interval used by Run.
func (l *Launcher) SetInterval(d time.Duration) { l.every = d }
