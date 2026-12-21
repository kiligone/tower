package webauth

import (
	"net"
	"sync"
	"time"
)

// Login throttling. A guessable default password is only safe to ship if
// guessing it is slow, so repeated failures lock a client out briefly.
const (
	maxFailures   = 5
	failureWindow = 10 * time.Minute
	lockoutPeriod = 30 * time.Second
)

type attempt struct {
	failures  int
	firstSeen time.Time
	lockedTil time.Time
}

// Limiter throttles failed logins per client address.
type Limiter struct {
	mu    sync.Mutex
	items map[string]*attempt
}

// NewLimiter creates an empty limiter.
func NewLimiter() *Limiter {
	return &Limiter{items: make(map[string]*attempt)}
}

// Allow reports whether an attempt may proceed and how long to wait when it may
// not.
func (l *Limiter) Allow(addr string) (time.Duration, bool) {
	now := time.Now()

	l.mu.Lock()
	defer l.mu.Unlock()
	l.prune(now)

	entry, ok := l.items[addr]
	if !ok {
		return 0, true
	}
	if now.Before(entry.lockedTil) {
		return time.Until(entry.lockedTil), false
	}
	return 0, true
}

// Fail records a failed attempt and locks the address out once the budget is
// exhausted.
func (l *Limiter) Fail(addr string) {
	now := time.Now()

	l.mu.Lock()
	defer l.mu.Unlock()

	entry, ok := l.items[addr]
	if !ok || now.Sub(entry.firstSeen) > failureWindow {
		l.items[addr] = &attempt{failures: 1, firstSeen: now}
		return
	}
	entry.failures++
	if entry.failures > maxFailures {
		entry.lockedTil = now.Add(lockoutPeriod)
		// Restart the count so the window after a lockout begins clean.
		entry.failures = 0
		entry.firstSeen = now
	}
}

// Reset clears the record for an address after a successful login.
func (l *Limiter) Reset(addr string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.items, addr)
}

func (l *Limiter) prune(now time.Time) {
	for addr, entry := range l.items {
		if now.After(entry.lockedTil) && now.Sub(entry.firstSeen) > failureWindow {
			delete(l.items, addr)
		}
	}
}

// ClientAddr reduces a RemoteAddr to its host part.
//
// Forwarded headers are deliberately ignored: trusting them would let a client
// dodge the lockout by inventing a new address on every attempt.
func ClientAddr(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}
	return host
}
