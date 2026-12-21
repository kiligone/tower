package webauth

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Session parameters. Sessions live in memory only, so restarting the console
// logs the operator out. For a single-user LAN tool that is the right trade:
// nothing has to be persisted, and a restart is a cheap way to revoke access.
const (
	sessionTTL  = 12 * time.Hour
	sessionSize = 32 // bytes
	maxSessions = 8
)

type session struct {
	created time.Time
	expires time.Time
}

// Sessions issues and validates console session tokens.
//
// The password is only ever presented once, at login. Everything afterwards
// carries an opaque token, so the account password never sits in browser
// storage and never travels on every request.
type Sessions struct {
	mu    sync.Mutex
	items map[string]session
}

// NewSessions creates an empty session store.
func NewSessions() *Sessions {
	return &Sessions{items: make(map[string]session)}
}

// Create returns a new session token and its expiry.
func (s *Sessions) Create() (string, time.Time, error) {
	raw := make([]byte, sessionSize)
	if _, err := rand.Read(raw); err != nil {
		return "", time.Time{}, fmt.Errorf("generate session token: %w", err)
	}
	token := hex.EncodeToString(raw)

	now := time.Now()
	expires := now.Add(sessionTTL)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune(now)
	// One user does not need many sessions. Dropping the oldest keeps the map
	// bounded when a browser reopens tabs, instead of growing without limit.
	if len(s.items) >= maxSessions {
		s.evictOldest()
	}
	s.items[token] = session{created: now, expires: expires}
	return token, expires, nil
}

// Valid reports whether a token names a live session.
//
// The token is 256 bits of entropy, so a plain map lookup leaks nothing worth
// timing; the constant-time dance would be theatre here.
func (s *Sessions) Valid(token string) bool {
	if len(token) != sessionSize*2 {
		return false
	}
	now := time.Now()

	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.items[token]
	if !ok {
		return false
	}
	if !now.Before(entry.expires) {
		delete(s.items, token)
		return false
	}
	return true
}

// Revoke drops one session. An unknown token is ignored.
func (s *Sessions) Revoke(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.items, token)
}

func (s *Sessions) prune(now time.Time) {
	for token, entry := range s.items {
		if !now.Before(entry.expires) {
			delete(s.items, token)
		}
	}
}

func (s *Sessions) evictOldest() {
	var oldestToken string
	var oldest time.Time
	for token, entry := range s.items {
		if oldestToken == "" || entry.created.Before(oldest) {
			oldestToken, oldest = token, entry.created
		}
	}
	if oldestToken != "" {
		delete(s.items, oldestToken)
	}
}

// BearerToken extracts the credential from an Authorization header.
func BearerToken(header string) string {
	const prefix = "bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return ""
	}
	return strings.TrimSpace(header[len(prefix):])
}
