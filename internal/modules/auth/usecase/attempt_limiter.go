package usecase

import (
	"sync"
	"time"
)

const (
	// One device guessing one account: a few free tries, then growing pauses.
	freeAttempts = 5
	firstPause   = time.Minute
	maxPause     = 15 * time.Minute

	// All unknown devices together, against guessing from many addresses. Devices
	// that signed in before are exempt, so somebody who only knows the phone
	// number cannot lock its owner out.
	freeAccountAttempts = 20

	// Attempts are forgotten after this long without a new one.
	attemptsTTL = 30 * time.Minute

	pruneAbove = 10000
)

type attempts struct {
	count        int
	blockedUntil time.Time
	lastAt       time.Time
}

type limitRule struct {
	key      string
	free     int
	maxPause time.Duration
}

// attemptLimiter slows down password guessing. It lives in memory: the API runs
// as a single instance, and a restart only resets the counters.
type attemptLimiter struct {
	mu      sync.Mutex
	entries map[string]*attempts
	known   map[string]bool // phone and address pairs that signed in before
	now     func() time.Time
}

func newAttemptLimiter() *attemptLimiter {
	return &attemptLimiter{entries: make(map[string]*attempts), known: make(map[string]bool), now: time.Now}
}

func (l *attemptLimiter) loginRules(phone, clientIP string) []limitRule {
	device := limitRule{key: "login:" + phone + "|" + clientIP, free: freeAttempts, maxPause: maxPause}

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.known[device.key] {
		return []limitRule{device}
	}
	return []limitRule{device, {key: "login:" + phone, free: freeAccountAttempts, maxPause: firstPause}}
}

func changePasswordRules(userID string) []limitRule {
	return []limitRule{{key: "change:" + userID, free: freeAttempts, maxPause: maxPause}}
}

// take counts an attempt before the password is checked, so parallel requests
// cannot slip through. It returns how long to wait, or 0 if the attempt may go on.
// A blocked attempt is not counted. Call reset after a correct password.
func (l *attemptLimiter) take(rules []limitRule) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	if len(l.entries) > pruneAbove {
		for key, e := range l.entries {
			if now.Sub(e.lastAt) > attemptsTTL {
				delete(l.entries, key)
			}
		}
	}

	var wait time.Duration
	for _, rule := range rules {
		if e, ok := l.entries[rule.key]; ok && e.blockedUntil.After(now) {
			wait = max(wait, e.blockedUntil.Sub(now))
		}
	}
	if wait > 0 {
		return wait
	}

	for _, rule := range rules {
		e, ok := l.entries[rule.key]
		if !ok || now.Sub(e.lastAt) > attemptsTTL {
			e = &attempts{}
			l.entries[rule.key] = e
		}
		e.count++
		e.lastAt = now
		if over := e.count - rule.free; over >= 0 {
			pause := firstPause << min(over, 10)
			e.blockedUntil = now.Add(min(pause, rule.maxPause))
		}
	}
	return 0
}

// reset forgets failed attempts and remembers the device (the first rule).
func (l *attemptLimiter) reset(rules []limitRule) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.known) > pruneAbove {
		clear(l.known)
	}
	l.known[rules[0].key] = true
	for _, rule := range rules {
		delete(l.entries, rule.key)
	}
}
