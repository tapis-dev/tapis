package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const sessionCookieName = "tapis_session"
const sessionTTL = 7 * 24 * time.Hour

// SetAuthToken enables optional single-token protection for self-hosted deployments.
// When empty, Tapis runs in zero-auth local dev mode.
func (s *Server) SetAuthToken(token string) {
	s.authToken = strings.TrimSpace(token)
}

func (s *Server) authEnabled() bool {
	return s.authToken != ""
}

func (s *Server) sessionSigningKey() []byte {
	sum := sha256.Sum256([]byte("tapis-session-v1:" + s.authToken))
	return sum[:]
}

func (s *Server) constantTimeTokenMatch(candidate string) bool {
	if !s.authEnabled() {
		return true
	}
	cand := []byte(strings.TrimSpace(candidate))
	want := []byte(s.authToken)
	if len(cand) != len(want) {
		return false
	}
	return subtle.ConstantTimeCompare(cand, want) == 1
}

func (s *Server) signSession(exp time.Time) string {
	expHex := strconv.FormatInt(exp.Unix(), 16)
	mac := hmac.New(sha256.New, s.sessionSigningKey())
	mac.Write([]byte(expHex))
	return expHex + "." + hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) verifySessionCookie(val string) bool {
	parts := strings.SplitN(val, ".", 2)
	if len(parts) != 2 {
		return false
	}
	expUnix, err := strconv.ParseInt(parts[0], 16, 64)
	if err != nil || time.Now().Unix() > expUnix {
		return false
	}
	mac := hmac.New(sha256.New, s.sessionSigningKey())
	mac.Write([]byte(parts[0]))
	want := hex.EncodeToString(mac.Sum(nil))
	got := parts[1]
	if len(got) != len(want) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func (s *Server) isAuthenticated(r *http.Request) bool {
	if !s.authEnabled() {
		return true
	}
	// 1. Authorization: Bearer <token>
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); auth != "" {
		if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
			if s.constantTimeTokenMatch(auth[7:]) {
				return true
			}
		}
		if _, pass, ok := r.BasicAuth(); ok && s.constantTimeTokenMatch(pass) {
			return true
		}
	}
	// 2. X-Tapis-Token header
	if tok := r.Header.Get("X-Tapis-Token"); tok != "" && s.constantTimeTokenMatch(tok) {
		return true
	}
	// 3. Signed HttpOnly session cookie
	if c, err := r.Cookie(sessionCookieName); err == nil && s.verifySessionCookie(c.Value) {
		return true
	}
	return false
}

func isPublicAPIPath(path string) bool {
	return path == "/api/v1/health" ||
		path == "/api/v1/auth/status" ||
		path == "/api/v1/auth/login" ||
		path == "/api/v1/auth/logout"
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"auth_required": s.authEnabled(),
		"authenticated": s.isAuthenticated(r),
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	if !s.authEnabled() {
		writeJSON(w, http.StatusOK, map[string]any{"auth_required": false, "authenticated": true})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var body struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if !s.constantTimeTokenMatch(body.Token) {
		writeError(w, http.StatusUnauthorized, "invalid access token")
		return
	}
	exp := time.Now().Add(sessionTTL)
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    s.signSession(exp),
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionTTL.Seconds()),
		Expires:  exp,
	})
	writeJSON(w, http.StatusOK, map[string]any{"auth_required": true, "authenticated": true})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	})
	writeJSON(w, http.StatusOK, map[string]any{"auth_required": s.authEnabled(), "authenticated": !s.authEnabled()})
}
