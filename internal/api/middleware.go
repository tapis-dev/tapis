package api

import (
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Flush() {
	if fl, ok := r.ResponseWriter.(http.Flusher); ok {
		fl.Flush()
	}
}

func generateRequestID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	// Only honor X-Forwarded-For when explicitly opted in via TAPIS_TRUST_PROXY=true,
	// and use the rightmost hop appended by the trusted reverse proxy (never the
	// attacker-spoofable leftmost client value).
	trustProxy := strings.EqualFold(strings.TrimSpace(os.Getenv("TAPIS_TRUST_PROXY")), "true")
	if trustProxy {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				candidate := strings.TrimSpace(parts[i])
				if candidate != "" {
					return candidate
				}
			}
		}
	}
	return host
}

func isInboundWebhookPath(path string) bool {
	if path == "/api/v1/route/inbound-telegram" || path == "/api/v1/route/inbound-whatsapp" {
		return true
	}
	const prefix = "/api/v1/pipelines/"
	if !strings.HasPrefix(path, prefix) {
		return false
	}
	rest := strings.TrimPrefix(path, prefix)
	slash := strings.IndexByte(rest, '/')
	if slash <= 0 {
		return false
	}
	tail := rest[slash+1:]
	return tail == "inbound-email" || tail == "inbound-telegram" || tail == "inbound-whatsapp"
}

// checkBrowserCSRF validates Origin and Sec-Fetch-Site headers on mutating browser requests
// as defense-in-depth alongside HttpOnly SameSite=Lax session cookies.
func checkBrowserCSRF(r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
		return true
	}
	// Non-browser API tokens and exact inbound webhook endpoints are not vulnerable to cookie CSRF.
	if r.Header.Get("Authorization") != "" || r.Header.Get("X-Tapis-Token") != "" {
		return true
	}
	if isInboundWebhookPath(r.URL.Path) {
		return true
	}
	if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs != "" {
		if sfs != "same-origin" && sfs != "same-site" && sfs != "none" {
			return false
		}
	}
	if origin := strings.ToLower(strings.TrimSpace(r.Header.Get("Origin"))); origin != "" {
		host := strings.ToLower(strings.TrimSpace(r.Host))
		if host != "" && origin != "http://"+host && origin != "https://"+host {
			return false
		}
	}
	return true
}

func logAPIRequest(reqID string, r *http.Request, status int, dur time.Duration) {
	if !strings.HasPrefix(r.URL.Path, "/api/v1/") || r.URL.Path == "/api/v1/events" {
		return
	}
	slog.Info("api_request",
		"request_id", reqID,
		"method", r.Method,
		"path", r.URL.Path,
		"status", status,
		"duration_ms", float64(dur.Microseconds())/1000.0,
		"ip", clientIP(r),
	)
}

// loginRateLimiter defends /api/v1/auth/login against brute-force token/password guessing.
type loginRateLimiter struct {
	mu           sync.Mutex
	ipHits       map[string][]time.Time
	userFails    map[string][]time.Time
	ipMaxPerMin  int
	userMaxFails int
	lockWindow   time.Duration
}

func newLoginRateLimiter() *loginRateLimiter {
	return &loginRateLimiter{
		ipHits:       make(map[string][]time.Time),
		userFails:    make(map[string][]time.Time),
		ipMaxPerMin:  20,
		userMaxFails: 5,
		lockWindow:   5 * time.Minute,
	}
}

func (l *loginRateLimiter) allowIP(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-1 * time.Minute)
	hits := l.ipHits[ip]
	kept := hits[:0]
	for _, t := range hits {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.ipMaxPerMin {
		l.ipHits[ip] = kept
		return false
	}
	if len(l.ipHits) >= 4096 {
		if _, exists := l.ipHits[ip]; !exists {
			pruneRateMapLocked(l.ipHits, cutoff, 4096)
		}
	}
	l.ipHits[ip] = append(kept, now)
	return true
}

func (l *loginRateLimiter) isLocked(key string, now time.Time) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "" {
		k = "default"
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-l.lockWindow)
	fails := l.userFails[k]
	kept := fails[:0]
	for _, t := range fails {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(l.userFails, k)
		return false
	}
	l.userFails[k] = kept
	return len(kept) >= l.userMaxFails
}

func (l *loginRateLimiter) recordFailure(key string, now time.Time) {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "" {
		k = "default"
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-l.lockWindow)
	if len(l.userFails) >= 4096 {
		if _, exists := l.userFails[k]; !exists {
			pruneRateMapLocked(l.userFails, cutoff, 4096)
		}
	}
	l.userFails[k] = append(l.userFails[k], now)
}

func pruneRateMapLocked(m map[string][]time.Time, cutoff time.Time, maxSize int) {
	for k, v := range m {
		if len(v) == 0 || !v[len(v)-1].After(cutoff) {
			delete(m, k)
		}
	}
	// Hard-cap map cardinality under active-key flood by evicting the oldest entries.
	for len(m) >= maxSize {
		var oldestKey string
		var oldestTime time.Time
		first := true
		for k, v := range m {
			var last time.Time
			if len(v) > 0 {
				last = v[len(v)-1]
			}
			if first || last.Before(oldestTime) {
				oldestKey = k
				oldestTime = last
				first = false
			}
		}
		if oldestKey == "" {
			break
		}
		delete(m, oldestKey)
	}
}

func (l *loginRateLimiter) clearFailures(key string) {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "" {
		k = "default"
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.userFails, k)
}
