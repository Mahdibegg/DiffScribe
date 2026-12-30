package main

import (
	"log"
	"strings"
	"sync"
	"time"
)

const (
	defaultMaxSessions    = 50
	defaultMaxBufferBytes = 65536
)

type messageKind uint8

const (
	kindIgnore messageKind = iota
	kindChunk
	kindEnd
	kindPing
)

func parseRelayMessage(content string) (messageKind, string, string, string) {
	if strings.HasPrefix(content, "<<<GMD_PING:") && strings.HasSuffix(content, ">>>") {
		id := strings.TrimSuffix(strings.TrimPrefix(content, "<<<GMD_PING:"), ">>>")
		if id != "" && !strings.ContainsAny(id, ":\r\n") {
			return kindPing, id, "", ""
		}
		return kindIgnore, "", "", ""
	}
	if strings.HasPrefix(content, "<<<GMD_END_OF_DIFF:") && strings.HasSuffix(content, ">>>") {
		id := strings.TrimSuffix(strings.TrimPrefix(content, "<<<GMD_END_OF_DIFF:"), ">>>")
		if id != "" && !strings.ContainsAny(id, ":\r\n") {
			return kindEnd, id, "", ""
		}
		return kindIgnore, "", "", ""
	}
	if strings.HasPrefix(content, "<<<GMD_END_OF_DIFF_") && strings.HasSuffix(content, ">>>") {
		return kindEnd, "legacy", "anonymous", ""
	}
	if !strings.HasPrefix(content, "<<<GMD_CHUNK:") {
		return kindIgnore, "", "", ""
	}
	header, payload, ok := strings.Cut(content, "\n")
	if !ok || !strings.HasSuffix(header, ">>>") {
		return kindIgnore, "", "", ""
	}
	id, sender, ok := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(header, "<<<GMD_CHUNK:"), ">>>"), ":")
	if !ok || id == "" || strings.TrimSpace(sender) == "" {
		return kindIgnore, "", "", ""
	}
	return kindChunk, id, strings.TrimSpace(sender), payload
}

type sessionBuffer struct {
	sender    string
	channelID string
	text      strings.Builder
	timer     *time.Timer
}

// SessionManager keeps relay runs isolated by their protocol session ID.
type SessionManager struct {
	mu             sync.Mutex
	buffers        map[string]*sessionBuffer
	idleFlush      time.Duration
	maxSessions    int
	maxBufferBytes int
	onFlush        func(channelID, sender, rawDiff string)
}

func NewSessionManager(idleFlush time.Duration, onFlush func(channelID, sender, rawDiff string)) *SessionManager {
	return &SessionManager{
		buffers: make(map[string]*sessionBuffer), idleFlush: idleFlush,
		maxSessions: defaultMaxSessions, maxBufferBytes: defaultMaxBufferBytes,
		onFlush: onFlush,
	}
}

func (m *SessionManager) Handle(channelID, content string) bool {
	kind, id, sender, payload := parseRelayMessage(content)
	if kind == kindIgnore {
		return false
	}
	if kind == kindEnd {
		m.flush(id, nil)
		return true
	}
	if kind == kindPing {
		return true
	}
	m.mu.Lock()
	buf := m.buffers[id]
	if buf == nil {
		if len(m.buffers) >= m.maxSessions {
			m.mu.Unlock()
			log.Printf("WARNING: dropping diff chunk: maximum active sessions reached (%d)", m.maxSessions)
			return true
		}
		buf = &sessionBuffer{sender: sender, channelID: channelID}
		m.buffers[id] = buf
	}
	if buf.channelID != channelID || buf.sender != sender {
		m.mu.Unlock()
		return true
	}
	appendBytes := len(payload)
	if buf.text.Len() > 0 {
		appendBytes++
	}
	if buf.text.Len()+appendBytes > m.maxBufferBytes {
		delete(m.buffers, id)
		if buf.timer != nil {
			buf.timer.Stop()
		}
		m.mu.Unlock()
		log.Printf("WARNING: evicting diff session: maximum buffer size exceeded (%d bytes)", m.maxBufferBytes)
		return true
	}
	if buf.text.Len() > 0 {
		buf.text.WriteByte('\n')
	}
	buf.text.WriteString(payload)
	if buf.timer != nil {
		buf.timer.Stop()
	}
	buf.timer = time.AfterFunc(m.idleFlush, func() { m.flush(id, buf) })
	m.mu.Unlock()
	return true
}

func (m *SessionManager) flush(id string, expected *sessionBuffer) {
	m.mu.Lock()
	buf := m.buffers[id]
	if buf == nil || (expected != nil && expected != buf) {
		m.mu.Unlock()
		return
	}
	delete(m.buffers, id)
	if buf.timer != nil {
		buf.timer.Stop()
	}
	m.mu.Unlock()
	if m.onFlush != nil {
		m.onFlush(buf.channelID, buf.sender, buf.text.String())
	}
}
