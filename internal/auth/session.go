package auth

import (
	"crypto/rand"
	"encoding/base64"
	"sync"
	"time"
)

type Session struct {
	Username string
	Revision int64
	Expires  time.Time
}

type Sessions struct {
	mu     sync.RWMutex
	values map[string]Session
	ttl    time.Duration
}

func NewSessions(ttl time.Duration) *Sessions {
	return &Sessions{values: map[string]Session{}, ttl: ttl}
}
func (s *Sessions) Create(username string, revision int64) (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	now := time.Now()
	s.mu.Lock()
	s.pruneExpiredLocked(now)
	s.values[token] = Session{Username: username, Revision: revision, Expires: now.Add(s.ttl)}
	s.mu.Unlock()
	return token, nil
}
func (s *Sessions) Get(token string) (Session, bool) {
	s.mu.RLock()
	v, ok := s.values[token]
	s.mu.RUnlock()
	if !ok || !time.Now().Before(v.Expires) {
		if ok {
			s.Delete(token)
		}
		return Session{}, false
	}
	return v, true
}
func (s *Sessions) Clear() {
	s.mu.Lock()
	s.values = map[string]Session{}
	s.mu.Unlock()
}
func (s *Sessions) pruneExpiredLocked(now time.Time) {
	for token, session := range s.values {
		if !now.Before(session.Expires) {
			delete(s.values, token)
		}
	}
}
func (s *Sessions) Delete(token string) { s.mu.Lock(); delete(s.values, token); s.mu.Unlock() }
