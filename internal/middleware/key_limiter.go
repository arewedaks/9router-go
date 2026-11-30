package middleware

import (
	"sync"
	"time"
)

// keyBucket tracks per-key request timestamps for sliding-window RPM and
// UTC-day RPD enforcement.
type keyBucket struct {
	minuteHits []time.Time
	dayKey     string
	dayCount   int
}

// KeyRateLimiter enforces optional per-key RPM (requests per minute) and
// RPD (requests per UTC day) limits in memory.
type KeyRateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*keyBucket
}

// NewKeyRateLimiter creates a new per-key rate limiter.
func NewKeyRateLimiter() *KeyRateLimiter {
	return &KeyRateLimiter{
		buckets: make(map[string]*keyBucket),
	}
}

// Allow checks whether keyID may issue another request at now under maxRpm and
// maxRpd (<= 0 disables the respective limit). When rejected, it returns
// allowed=false, a human-readable reason, and a Retry-After duration in seconds.
func (l *KeyRateLimiter) Allow(keyID string, maxRpm, maxRpd int, now time.Time) (allowed bool, reason string, retryAfterSec int) {
	if maxRpm <= 0 && maxRpd <= 0 {
		return true, "", 0
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	b, ok := l.buckets[keyID]
	if !ok {
		b = &keyBucket{}
		l.buckets[keyID] = b
	}

	// Prune timestamps older than 60s.
	cutoff := now.Add(-time.Minute)
	if len(b.minuteHits) > 0 {
		keep := 0
		for _, ts := range b.minuteHits {
			if ts.After(cutoff) {
				b.minuteHits[keep] = ts
				keep++
			}
		}
		b.minuteHits = b.minuteHits[:keep]
	}

	// Reset daily counter on UTC day rollover.
	today := now.UTC().Format("2006-01-02")
	if b.dayKey != today {
		b.dayKey = today
		b.dayCount = 0
	}

	if maxRpm > 0 && len(b.minuteHits) >= maxRpm {
		oldest := b.minuteHits[0]
		wait := int(time.Until(oldest.Add(time.Minute)).Seconds())
		if wait < 1 {
			wait = int(oldest.Add(time.Minute).Sub(now).Seconds())
		}
		if wait < 1 {
			wait = 1
		}
		return false, "API key rate limit exceeded (requests per minute).", wait
	}

	if maxRpd > 0 && b.dayCount >= maxRpd {
		nextDay := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day()+1, 0, 0, 0, 0, time.UTC)
		wait := int(nextDay.Sub(now.UTC()).Seconds())
		if wait < 1 {
			wait = 1
		}
		return false, "API key daily request limit exceeded.", wait
	}

	if maxRpm > 0 {
		b.minuteHits = append(b.minuteHits, now)
	}
	if maxRpd > 0 {
		b.dayCount++
	}
	return true, "", 0
}
