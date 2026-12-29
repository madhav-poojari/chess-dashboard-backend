package v1

// Staff login for Outdoor Classroom: email and password → a short-lived access token,
// plus a refresh cookie so staff stay logged in.

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/madhava-poojari/dashboard-api/internal/auth"
	"github.com/madhava-poojari/dashboard-api/internal/models"
	"github.com/madhava-poojari/dashboard-api/internal/utils"
)

const (
	ocCookie      = "oc_refresh"
	ocCookiePath  = "/api/v1/outdoor/auth"
	ocMaxFailures = 5
	ocLockTime    = 15 * time.Minute
)

// loginLimiter blocks password guessing: 5 wrong tries lock that email for 15 minutes.
// shortcut: kept in memory (resets on restart, one server only); move to the database if the API runs on several servers.
type loginLimiter struct {
	mu       sync.Mutex
	failures map[string]int
	since    map[string]time.Time
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{failures: map[string]int{}, since: map[string]time.Time{}}
}

// attempt counts one try and reports whether it is allowed. Counting before the password
// check means many tries sent at once cannot slip past the limit.
func (l *loginLimiter) attempt(email string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for key, start := range l.since {
		if now.Sub(start) > ocLockTime {
			delete(l.since, key)
			delete(l.failures, key)
		}
	}
	if _, ok := l.since[email]; !ok {
		l.since[email] = now
	}
	l.failures[email]++
	return l.failures[email] <= ocMaxFailures
}

func (l *loginLimiter) reset(email string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.since, email)
	delete(l.failures, email)
}

func (h *OutdoorHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginReq
	if !ocDecode(w, r, &req) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || req.Password == "" || len(email) > 200 || len(req.Password) > 200 {
		ocError(w, http.StatusBadRequest, "email and password are required")
		return
	}
	if !h.limiter.attempt(email, time.Now()) {
		ocError(w, http.StatusTooManyRequests, "too many tries, wait 15 minutes")
		return
	}
	admin, err := h.store.OCAdminByEmail(r.Context(), email)
	if err != nil {
		ocError(w, http.StatusUnauthorized, "wrong email or password")
		return
	}
	if ok, err := utils.ComparePasswordAndHash(req.Password, admin.PasswordHash); err != nil || !ok {
		ocError(w, http.StatusUnauthorized, "wrong email or password")
		return
	}
	h.limiter.reset(email)
	h.startSession(w, r, admin)
}

func (h *OutdoorHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(ocCookie)
	if err != nil {
		ocError(w, http.StatusUnauthorized, "please log in")
		return
	}
	adminID, err := h.store.OCUseRefreshToken(r.Context(), cookie.Value)
	if err != nil {
		ocError(w, http.StatusUnauthorized, "please log in")
		return
	}
	admin, err := h.store.OCAdminByID(r.Context(), adminID)
	if err != nil {
		ocError(w, http.StatusUnauthorized, "please log in")
		return
	}
	h.startSession(w, r, admin)
}

func (h *OutdoorHandler) Logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(ocCookie); err == nil {
		_, _ = h.store.OCUseRefreshToken(r.Context(), cookie.Value)
	}
	setOCCookie(w, r, "", time.Unix(0, 0))
	ocOK(w, http.StatusOK, nil)
}

func (h *OutdoorHandler) startSession(w http.ResponseWriter, r *http.Request, admin *models.OCAdmin) {
	access, err := auth.GenerateAccessToken(h.cfg, admin.ID, models.OCRoleAdmin)
	if err != nil {
		ocFail(w, err)
		return
	}
	refresh := utils.RandomToken()
	expires := time.Now().Add(h.cfg.RefreshTokenTTL)
	if err := h.store.OCSaveRefreshToken(r.Context(), admin.ID, refresh, expires); err != nil {
		ocFail(w, err)
		return
	}
	setOCCookie(w, r, refresh, expires)
	ocOK(w, http.StatusOK, map[string]any{"access_token": access, "email": admin.Email})
}

// The website reaches the API through its own address (a proxy), so the cookie needs no Domain
// and can be SameSite=Strict. "Secure" is left off only for local development over http.
func setOCCookie(w http.ResponseWriter, r *http.Request, value string, expires time.Time) {
	origin := r.Header.Get("Origin")
	local := strings.HasPrefix(origin, "http://localhost") || strings.HasPrefix(origin, "http://127.0.0.1")
	http.SetCookie(w, &http.Cookie{
		Name:     ocCookie,
		Value:    value,
		Path:     ocCookiePath,
		Expires:  expires,
		HttpOnly: true,
		Secure:   !local,
		SameSite: http.SameSiteStrictMode,
	})
}
