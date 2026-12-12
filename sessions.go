package main

import (
	"context"
	"errors"
	"fmt"
	"time"
)

type session struct {
	server    *MCPServer
	inFlight  int
	expiresAt time.Time
}

func (s *session) expired(now time.Time) bool {
	return s.inFlight == 0 && !now.Before(s.expiresAt)
}

func (h *HTTPHandler) reapIdleSessions() {
	ticker := time.NewTicker(max(time.Second, min(h.idleTimeout, time.Minute)))
	defer ticker.Stop()
	for range ticker.C {
		h.mu.Lock()
		h.removeExpiredLocked(h.now())
		h.mu.Unlock()
	}
}

func (h *HTTPHandler) removeExpiredLocked(now time.Time) {
	for id, s := range h.sessions {
		if s.expired(now) {
			delete(h.sessions, id)
		}
	}
}

func (h *HTTPHandler) reserveSession() bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	// Reclaim expired slots immediately even between cleanup ticks.
	if len(h.sessions)+h.pending >= h.maxSessions {
		h.removeExpiredLocked(h.now())
		if len(h.sessions)+h.pending >= h.maxSessions {
			return false
		}
	}
	h.pending++
	return true
}

func (h *HTTPHandler) openSession(ctx context.Context, client *UmamiClient) (string, *session, error) {
	if !h.reserveSession() {
		return "", nil, errors.New("Maximum sessions reached")
	}
	err := client.authenticate(ctx)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pending--
	if err != nil {
		return "", nil, fmt.Errorf("Authentication failed: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	id := generateSessionID()
	s := &session{server: NewMCPServer(client), inFlight: 1}
	h.sessions[id] = s
	return id, s, nil
}

func (h *HTTPHandler) acquireSession(id string) *session {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.sessions[id]
	if s == nil {
		return nil
	}
	if s.expired(h.now()) {
		delete(h.sessions, id)
		return nil
	}
	s.inFlight++
	return s
}

func (h *HTTPHandler) releaseSession(s *session) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s.inFlight--
	if s.inFlight == 0 {
		s.expiresAt = h.now().Add(h.idleTimeout)
	}
}

func (h *HTTPHandler) deleteSession(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.sessions[id]
	delete(h.sessions, id)
	return s != nil && !s.expired(h.now())
}
