package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/api/mw"
)

const (
	// HomeBaseOpenPath is the route HomeBase calls to get a one-time sign-in link.
	HomeBaseOpenPath = "/homebase/open"

	codeHomeBaseUnauthenticated = "homebase_unauthenticated"
	homeBaseMaxBody             = 1 << 10
	homeBaseMaxSkew             = 5 * time.Minute
	homeBaseTimestampHeader     = "X-HomeBase-Timestamp"
	homeBaseSignatureHeader     = "X-HomeBase-Signature"
	homeBaseSignaturePrefix     = "sha256="
	// At most homeBaseBurst links at once, then one every homeBaseEvery.
	homeBaseBurst = 5
	homeBaseEvery = 12 * time.Second
)

// homeBaseOpen answers POST /homebase/open: it hands HomeBase a one-time sign-in link when the
// request is signed with the per-run hub token. It is not a browser endpoint, so it sits outside
// the session and CSRF checks (the middleware only guard the Protected surface) and refuses any
// request a browser would have marked with Origin or Sec-Fetch-Site. The host allowlist still
// applies, as it wraps the whole mux.
type homeBaseOpen struct {
	h       *handlers
	secret  []byte
	limiter *rate.Limiter
}

func newHomeBaseOpen(h *handlers, secret string) *homeBaseOpen {
	return &homeBaseOpen{h: h, secret: []byte(secret), limiter: rate.NewLimiter(rate.Every(homeBaseEvery), homeBaseBurst)}
}

func (o *homeBaseOpen) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		mw.WriteProblem(w, http.StatusMethodNotAllowed, "method_not_allowed", "")
		return
	}
	if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" {
		mw.WriteProblem(w, http.StatusForbidden, "not_a_browser_endpoint", "")
		return
	}
	if mt := strings.ToLower(strings.TrimSpace(strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0])); mt != "application/json" {
		mw.WriteProblem(w, http.StatusUnsupportedMediaType, mw.CodeUnsupportedMedia, "")
		return
	}
	if r.ContentLength > homeBaseMaxBody {
		mw.WriteProblem(w, http.StatusRequestEntityTooLarge, mw.CodeBodyTooLarge, "")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, homeBaseMaxBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			mw.WriteProblem(w, http.StatusRequestEntityTooLarge, mw.CodeBodyTooLarge, "")
		} else {
			mw.WriteProblem(w, http.StatusBadRequest, mw.CodeInvalidBody, "")
		}
		return
	}
	if !o.authentic(r, body) {
		mw.WriteProblem(w, http.StatusUnauthorized, codeHomeBaseUnauthenticated, "")
		return
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(body, &obj) != nil || obj == nil {
		mw.WriteProblem(w, http.StatusBadRequest, mw.CodeInvalidBody, "body must be a JSON object")
		return
	}
	// Only signed requests spend a token, so a process without the secret cannot use up the budget.
	if !o.limiter.AllowN(o.h.cfg.Clock(), 1) {
		w.Header().Set("Retry-After", strconv.Itoa(int(homeBaseEvery.Seconds())))
		mw.WriteProblem(w, http.StatusTooManyRequests, mw.CodeRateLimited, "")
		return
	}
	token, err := o.h.cfg.Launcher.Issue()
	if err != nil {
		o.h.cfg.Log.ErrorContext(r.Context(), "issue launch token for HomeBase", "err", err)
		mw.WriteProblem(w, http.StatusInternalServerError, mw.CodeInternal, "")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		Path string `json:"path"`
	}{Path: "/auth/launch#t=" + token})
}

// authentic checks the timestamp window and the HMAC-SHA256 of "<timestamp>.<raw body>".
func (o *homeBaseOpen) authentic(r *http.Request, body []byte) bool {
	ts := r.Header.Get(homeBaseTimestampHeader)
	sig, ok := strings.CutPrefix(r.Header.Get(homeBaseSignatureHeader), homeBaseSignaturePrefix)
	if ts == "" || !ok {
		return false
	}
	got, err := hex.DecodeString(sig)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, o.secret)
	mac.Write([]byte(ts))
	mac.Write([]byte("."))
	mac.Write(body)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return false
	}
	secs, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return false
	}
	skew := o.h.cfg.Clock().Sub(time.Unix(secs, 0))
	return skew <= homeBaseMaxSkew && skew >= -homeBaseMaxSkew
}
