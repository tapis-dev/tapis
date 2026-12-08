package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const sessionCookieName = "tapis_session"
const sessionTTL = 7 * 24 * time.Hour

// UserAccount represents an optional self-hosted RBAC account (admin | manager | clerk).
type UserAccount struct {
	Username string
	Token    string
	Role     string // admin | manager | clerk
}

// Principal identifies the authenticated caller for audit trails and RBAC checks.
type Principal struct {
	Username      string
	Role          string // admin | manager | clerk
	Authenticated bool
}

// SetAuthToken enables single-token admin protection for self-hosted deployments.
func (s *Server) SetAuthToken(token string) {
	s.authToken = strings.TrimSpace(token)
}

// SetUsers configures multi-user RBAC accounts from a spec like:
// "alice:secret1:admin,bob:secret2:manager,claire:secret3:clerk".
func (s *Server) SetUsers(spec string) {
	users := make([]UserAccount, 0)
	for _, entry := range strings.Split(spec, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		parts := strings.SplitN(entry, ":", 3)
		if len(parts) < 2 {
			continue
		}
		uname := strings.TrimSpace(parts[0])
		tok := strings.TrimSpace(parts[1])
		role := "clerk"
		if len(parts) == 3 {
			r := strings.ToLower(strings.TrimSpace(parts[2]))
			if r == "admin" || r == "manager" || r == "clerk" {
				role = r
			}
		}
		if uname != "" && tok != "" {
			users = append(users, UserAccount{Username: uname, Token: tok, Role: role})
		}
	}
	s.users = users
}

func (s *Server) authEnabled() bool {
	return s.authToken != "" || len(s.users) > 0
}

func (s *Server) multiUserEnabled() bool {
	return len(s.users) > 0
}

func (s *Server) sessionSigningKey() []byte {
	seed := "tapis-session-v2:" + s.authToken
	for _, u := range s.users {
		seed += "|" + u.Username + ":" + u.Token + ":" + u.Role
	}
	sum := sha256.Sum256([]byte(seed))
	return sum[:]
}

func constantTimeEqual(a, b string) bool {
	ab := []byte(strings.TrimSpace(a))
	bb := []byte(strings.TrimSpace(b))
	if len(ab) != len(bb) || len(bb) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare(ab, bb) == 1
}

func (s *Server) matchCredentials(username, token string) (Principal, bool) {
	if !s.authEnabled() {
		return Principal{Username: "local", Role: "admin", Authenticated: true}, true
	}
	if s.authToken != "" && constantTimeEqual(token, s.authToken) {
		u := strings.TrimSpace(username)
		if u == "" {
			u = "admin"
		}
		return Principal{Username: u, Role: "admin", Authenticated: true}, true
	}
	for _, acc := range s.users {
		if username != "" && !strings.EqualFold(strings.TrimSpace(username), acc.Username) {
			continue
		}
		if constantTimeEqual(token, acc.Token) {
			return Principal{Username: acc.Username, Role: acc.Role, Authenticated: true}, true
		}
	}
	return Principal{}, false
}

func (s *Server) signSession(username, role string, exp time.Time) string {
	payload := base64.RawURLEncoding.EncodeToString([]byte(username + "|" + role + "|" + strconv.FormatInt(exp.Unix(), 16)))
	mac := hmac.New(sha256.New, s.sessionSigningKey())
	mac.Write([]byte(payload))
	return payload + "." + hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) verifySessionCookie(val string) (Principal, bool) {
	parts := strings.SplitN(val, ".", 2)
	if len(parts) != 2 {
		return Principal{}, false
	}
	mac := hmac.New(sha256.New, s.sessionSigningKey())
	mac.Write([]byte(parts[0]))
	want := hex.EncodeToString(mac.Sum(nil))
	if !constantTimeEqual(parts[1], want) {
		return Principal{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Principal{}, false
	}
	fields := strings.SplitN(string(raw), "|", 3)
	if len(fields) != 3 {
		return Principal{}, false
	}
	expUnix, err := strconv.ParseInt(fields[2], 16, 64)
	if err != nil || time.Now().Unix() > expUnix {
		return Principal{}, false
	}
	return Principal{Username: fields[0], Role: fields[1], Authenticated: true}, true
}

func (s *Server) resolvePrincipal(r *http.Request) Principal {
	if !s.authEnabled() {
		return Principal{Username: "local", Role: "admin", Authenticated: true}
	}
	// 1. Authorization: Bearer <token> or Basic <user:token>
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); auth != "" {
		if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
			if p, ok := s.matchCredentials("", auth[7:]); ok {
				return p
			}
		}
		if u, pass, ok := r.BasicAuth(); ok {
			if p, ok := s.matchCredentials(u, pass); ok {
				return p
			}
		}
	}
	// 2. X-Tapis-Token header (optional X-Tapis-User)
	if tok := r.Header.Get("X-Tapis-Token"); tok != "" {
		if p, ok := s.matchCredentials(r.Header.Get("X-Tapis-User"), tok); ok {
			return p
		}
	}
	// 3. Signed HttpOnly session cookie
	if c, err := r.Cookie(sessionCookieName); err == nil {
		if p, ok := s.verifySessionCookie(c.Value); ok {
			return p
		}
	}
	return Principal{}
}

func (s *Server) isAuthenticated(r *http.Request) bool {
	return s.resolvePrincipal(r).Authenticated
}

func (s *Server) requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	if !s.authEnabled() {
		return true
	}
	p := s.resolvePrincipal(r)
	if p.Role != "admin" {
		writeError(w, http.StatusForbidden, "admin role required for this operation")
		return false
	}
	return true
}

func (s *Server) requireManagerOrAdmin(w http.ResponseWriter, r *http.Request) bool {
	if !s.authEnabled() {
		return true
	}
	p := s.resolvePrincipal(r)
	if p.Role != "admin" && p.Role != "manager" {
		writeError(w, http.StatusForbidden, "manager or admin role required for this operation")
		return false
	}
	return true
}

func (s *Server) isAdminCaller(r *http.Request) bool {
	if !s.authEnabled() {
		return true
	}
	return s.resolvePrincipal(r).Role == "admin"
}

func isPublicAPIPath(path string) bool {
	return path == "/api/v1/health" ||
		path == "/api/v1/readyz" ||
		path == "/api/v1/openapi.json" ||
		path == "/api/v1/openapi.yaml" ||
		path == "/api/v1/auth/status" ||
		path == "/api/v1/auth/login" ||
		path == "/api/v1/auth/logout" ||
		isInboundWebhookPath(path)
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	// Only inspect session cookie on public /auth/status so it cannot be abused
	// as an unthrottled Bearer/token spraying oracle.
	if !s.authEnabled() {
		writeJSON(w, http.StatusOK, map[string]any{
			"auth_required": false,
			"multi_user":    false,
			"authenticated": true,
			"username":      "local",
			"role":          "admin",
		})
		return
	}
	var p Principal
	if c, err := r.Cookie(sessionCookieName); err == nil {
		if verified, ok := s.verifySessionCookie(c.Value); ok {
			p = verified
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"auth_required": true,
		"multi_user":    s.multiUserEnabled(),
		"authenticated": p.Authenticated,
		"username":      p.Username,
		"role":          p.Role,
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	if !s.authEnabled() {
		writeJSON(w, http.StatusOK, map[string]any{
			"auth_required": false,
			"multi_user":    false,
			"authenticated": true,
			"username":      "local",
			"role":          "admin",
		})
		return
	}
	now := time.Now()
	if s.loginLimiter != nil && !s.loginLimiter.allowIP(clientIP(r), now) {
		writeError(w, http.StatusTooManyRequests, "too many login attempts; please wait a minute")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var body struct {
		Username string `json:"username"`
		Token    string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	lockKey := body.Username
	if strings.TrimSpace(lockKey) == "" {
		lockKey = clientIP(r)
	}
	if s.loginLimiter != nil && s.loginLimiter.isLocked(lockKey, now) {
		writeError(w, http.StatusTooManyRequests, "account temporarily locked after repeated failed attempts")
		return
	}
	p, ok := s.matchCredentials(body.Username, body.Token)
	if !ok {
		if s.loginLimiter != nil {
			s.loginLimiter.recordFailure(lockKey, now)
		}
		s.recordAPIAudit(r, "", "", "auth_login_failed", strings.TrimSpace(body.Username), "api_token", map[string]any{
			"ip": clientIP(r),
		})
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	if s.loginLimiter != nil {
		s.loginLimiter.clearFailures(lockKey)
	}
	s.recordAPIAudit(r, "", "", "auth_login_succeeded", p.Username, "human", map[string]any{
		"role": p.Role,
		"ip":   clientIP(r),
	})
	exp := time.Now().Add(sessionTTL)
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    s.signSession(p.Username, p.Role, exp),
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionTTL.Seconds()),
		Expires:  exp,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"auth_required": true,
		"multi_user":    s.multiUserEnabled(),
		"authenticated": true,
		"username":      p.Username,
		"role":          p.Role,
	})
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
	writeJSON(w, http.StatusOK, map[string]any{
		"auth_required": s.authEnabled(),
		"multi_user":    s.multiUserEnabled(),
		"authenticated": !s.authEnabled(),
	})
}
