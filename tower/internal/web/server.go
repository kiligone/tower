// Package web serves the tower management console over HTTPS for LAN use.
//
// The daemon in cmd/tower keeps its loopback guarantee and stays read-only.
// This package is a separate, explicitly opt-in listener that exposes the same
// operations the LuCI rpcd backend drives, behind a username/password login
// that is exchanged for an in-memory session token.
package web

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/kenzok8/tower/internal/service"
	"github.com/kenzok8/tower/internal/webauth"
)

// maxRequestBytes bounds one management request body. Node and rule imports
// travel through here, so the limit is generous but not unbounded.
const maxRequestBytes = 16 << 20

// Config describes one console listener.
type Config struct {
	// DataDir is the tower data directory; the token and TLS material live here.
	DataDir string
	// Listen is the address to bind. Unlike the daemon this may be non-loopback.
	Listen string
	// CertFile and KeyFile override the self-signed pair in DataDir.
	CertFile string
	KeyFile  string
}

// Server is the management console HTTP handler.
type Server struct {
	svc      *service.Service
	creds    webauth.Credentials
	sessions *webauth.Sessions
	limiter  *webauth.Limiter
	assets   fs.FS
	mux      *http.ServeMux
}

// New builds a console server. It returns the account alongside the server so
// the caller can report which username is active and warn when the shipped
// password is still in place.
func New(svc *service.Service, cfg Config) (*Server, webauth.Credentials, error) {
	creds, err := webauth.LoadCredentials(cfg.DataDir)
	if err != nil {
		return nil, webauth.Credentials{}, err
	}

	assets, err := fs.Sub(embeddedAssets, "static")
	if err != nil {
		return nil, webauth.Credentials{}, fmt.Errorf("embedded assets: %w", err)
	}

	s := &Server{
		svc:      svc,
		creds:    creds,
		sessions: webauth.NewSessions(),
		limiter:  webauth.NewLimiter(),
		assets:   assets,
		mux:      http.NewServeMux(),
	}
	s.routes()
	return s, creds, nil
}

// Handler returns the root handler with security headers applied.
func (s *Server) Handler() http.Handler {
	return s.withSecurityHeaders(s.mux)
}

func (s *Server) routes() {
	// Console pages. Each serves the same shell; the shim routes client-side.
	for _, page := range []string{"/", "/subscriptions", "/nodes", "/rules", "/export"} {
		s.mux.HandleFunc(page, s.handlePage)
	}
	s.mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.FS(s.assets))))

	s.mux.HandleFunc("/api/v1/auth", s.handleAuth)
	s.mux.Handle("/api/v1/", s.withAuth(http.HandlerFunc(s.handleAPI)))

	// Capability endpoints keep their own path tokens: dae and honk fetch these
	// without any way to present an Authorization header.
	s.mux.HandleFunc("/share/v1/", s.handleLocalShare)
	s.mux.HandleFunc("/daesub/v1/", s.handleDAESubscription)
}

// withSecurityHeaders applies headers that cost nothing and close off the
// obvious browser-side attacks on a LAN console.
func (s *Server) withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// withAuth enforces a live session and rejects cross-origin writes.
//
// The Origin check matters even with a session: a browser attaches an
// Authorization header only on same-origin requests, but a plain form POST from
// another page would otherwise reach the console with the operator's cookies
// or with no credential at all.
func (s *Server) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !sameOrigin(r) {
			writeError(w, http.StatusForbidden, "cross-origin request rejected")
			return
		}
		token := webauth.BearerToken(r.Header.Get("Authorization"))
		if !s.sessions.Valid(token) {
			// No Basic challenge on purpose: a native browser dialog would cache
			// the credentials and make logging out impossible.
			writeError(w, http.StatusUnauthorized, "登录已失效，请重新登录")
			return
		}
		// Logout revokes the very session this request authenticated with.
		if strings.TrimPrefix(r.URL.Path, "/api/v1/") == "logout" {
			s.sessions.Revoke(token)
			writeJSON(w, http.StatusOK, map[string]any{"success": true})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// sameOrigin reports whether a state-changing request came from this console.
// A request without an Origin header is not from a browser form post, so it is
// allowed; the token check still applies.
func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	data, err := fs.ReadFile(s.assets, "index.html")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "console assets missing")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method == http.MethodGet {
		_, _ = w.Write(data)
	}
}

// handleAuth exchanges the account password for a session token.
//
// This is the only place the password travels. Everything afterwards carries
// the opaque token, so it never sits in browser storage and never repeats on
// every request. Repeated failures are throttled, which is what makes the
// guessable default password survivable on a LAN.
func (s *Server) handleAuth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !sameOrigin(r) {
		writeError(w, http.StatusForbidden, "cross-origin request rejected")
		return
	}

	addr := webauth.ClientAddr(r.RemoteAddr)
	if wait, allowed := s.limiter.Allow(addr); !allowed {
		seconds := int(wait.Seconds()) + 1
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeError(w, http.StatusTooManyRequests,
			fmt.Sprintf("登录失败次数过多，请 %d 秒后重试", seconds))
		return
	}

	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if !webauth.Verify(s.creds, strings.TrimSpace(body.Username), body.Password) {
		s.limiter.Fail(addr)
		// One message for both failures, so a wrong username is not
		// distinguishable from a wrong password.
		writeError(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	s.limiter.Reset(addr)

	token, expires, err := s.sessions.Create()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
		"token":      token,
		"username":   s.creds.Username,
		"expires_at": expires.Format(time.RFC3339),
	}})
}

// handleLocalShare mirrors the daemon endpoint so a console-only deployment can
// still publish a subscription to dae or honk.
func (s *Server) handleLocalShare(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	token := strings.TrimPrefix(r.URL.Path, "/share/v1/")
	content, contentType, ok := s.svc.LocalShare(token)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentType)
	if r.Method == http.MethodGet {
		_, _ = w.Write([]byte(content))
	}
}

func (s *Server) handleDAESubscription(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	tag := strings.TrimPrefix(r.URL.Path, "/daesub/v1/")
	content, ok := s.svc.DAESubscriptionFile(tag)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if r.Method == http.MethodGet {
		_, _ = w.Write([]byte(content))
	}
}

// Serve runs the console until the listener fails.
func Serve(svc *service.Service, cfg Config) error {
	// The credentials and TLS material are written into the data directory, so
	// it has to exist with the right permissions before anything else happens.
	if err := svc.Store.Prepare(); err != nil {
		return err
	}

	server, creds, err := New(svc, cfg)
	if err != nil {
		return err
	}

	certFile, keyFile := cfg.CertFile, cfg.KeyFile
	if certFile == "" || keyFile == "" {
		certFile, keyFile, err = webauth.EnsureSelfSigned(cfg.DataDir)
		if err != nil {
			return fmt.Errorf("prepare TLS material: %w", err)
		}
	}

	httpServer := &http.Server{
		Handler:           server.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		// Exports may download rule sets for minutes, so the write timeout has
		// to stay out of the way; the per-request rule budget bounds them.
		ReadTimeout: 5 * time.Minute,
		IdleTimeout: 2 * time.Minute,
		TLSConfig:   &tls.Config{MinVersion: tls.VersionTLS12},
	}

	listener, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.Listen, err)
	}

	log.Printf("tower console listening on https://%s (data: %s)", cfg.Listen, cfg.DataDir)
	log.Printf("console account: %s", creds.Username)
	log.Printf("credential file: %s", filepath.Join(cfg.DataDir, webauth.CredentialsFile))
	if creds.UsesDefaultPassword() {
		log.Printf("WARNING: the default password is still in use; change it in %s or set %s",
			webauth.CredentialsFile, webauth.EnvPassword)
	}

	return httpServer.ServeTLS(listener, certFile, keyFile)
}

// decodeBody parses a request body that must not carry unknown fields.
func decodeBody(r *http.Request, target any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxRequestBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return fmt.Errorf("invalid request body: %w", err)
	}
	return nil
}

// decodeAPIBody parses a management request. Unknown fields are tolerated so a
// frontend that gains a parameter does not break against an older backend.
func decodeAPIBody(r *http.Request, target any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxRequestBytes))
	if err := dec.Decode(target); err != nil {
		return fmt.Errorf("invalid request body: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(payload)
}

// writeError uses the same envelope the rpcd backend does, so the LuCI-derived
// frontend can surface the message unchanged.
func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
