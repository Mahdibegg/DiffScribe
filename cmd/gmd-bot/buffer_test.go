package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

func TestParseRelayMessage(t *testing.T) {
	kind, id, sender, payload := parseRelayMessage("<<<GMD_PING:deadbeef>>>")
	if kind != kindPing || id != "deadbeef" || sender != "" || payload != "" {
		t.Fatalf("parsed ping = %v %q %q %q", kind, id, sender, payload)
	}
	for _, invalid := range []string{"<<<GMD_PING:>>>", "<<<GMD_PING:a:b>>>", "<<<GMD_PING:a\nb>>>"} {
		if kind, _, _, _ := parseRelayMessage(invalid); kind != kindIgnore {
			t.Errorf("invalid ping %q parsed as %v", invalid, kind)
		}
	}
	kind, id, sender, payload = parseRelayMessage("<<<GMD_CHUNK:s1:alice>>>\nfirst\n")
	if kind != kindChunk || id != "s1" || sender != "alice" || payload != "first\n" {
		t.Fatalf("parsed chunk = %v %q %q %q", kind, id, sender, payload)
	}
	kind, id, sender, payload = parseRelayMessage("<<<GMD_END_OF_DIFF:s1>>>")
	if kind != kindEnd || id != "s1" || sender != "" || payload != "" {
		t.Fatalf("parsed end = %v %q %q %q", kind, id, sender, payload)
	}
	if kind, _, _, _ := parseRelayMessage("ordinary chat"); kind != kindIgnore {
		t.Fatalf("ordinary message kind = %v", kind)
	}
}

func TestSessionManagerPingIsDeletedWithoutBufferOrFlush(t *testing.T) {
	flushed := false
	m := NewSessionManager(time.Hour, func(_, _, _ string) { flushed = true })
	if !m.Handle("channel", "<<<GMD_PING:deadbeef>>>") {
		t.Fatal("ping was not accepted for deletion")
	}
	if len(m.buffers) != 0 || flushed {
		t.Fatalf("ping created state or flushed diff: buffers=%d flushed=%v", len(m.buffers), flushed)
	}
}

func TestWebhookMessageEligibility(t *testing.T) {
	m := &discordgo.MessageCreate{Message: &discordgo.Message{ChannelID: "c", WebhookID: "w", Author: &discordgo.User{ID: "webhook", Bot: true}}}
	if !acceptWebhookMessage(nil, m, "c") {
		t.Fatal("webhook authored by a bot should be accepted")
	}
	m.WebhookID = ""
	if acceptWebhookMessage(nil, m, "c") {
		t.Fatal("message without webhook ID should be rejected")
	}
}

func TestSessionManagerEndMarkerFlushesReassembledDiff(t *testing.T) {
	type flushed struct{ channel, sender, diff string }
	var got []flushed
	m := NewSessionManager(time.Hour, func(channel, sender, diff string) { got = append(got, flushed{channel, sender, diff}) })
	m.Handle("channel", "<<<GMD_CHUNK:s1:alice>>>\npart one")
	m.Handle("channel", "<<<GMD_CHUNK:s1:alice>>>\npart two")
	m.Handle("channel", "<<<GMD_END_OF_DIFF:s1>>>")
	want := []flushed{{"channel", "alice", "part one\npart two"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("flushes = %#v, want %#v", got, want)
	}
}

func TestSessionManagerIdleFlush(t *testing.T) {
	flushed := make(chan string, 1)
	m := NewSessionManager(10*time.Millisecond, func(_, _, diff string) { flushed <- diff })
	m.Handle("channel", "<<<GMD_CHUNK:s1:alice>>>\nidle diff")
	select {
	case got := <-flushed:
		if got != "idle diff" {
			t.Fatalf("diff = %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("idle buffer was not flushed")
	}
}

func TestSessionManagerIsolatesInterleavedSenders(t *testing.T) {
	flushed := make(chan string, 2)
	m := NewSessionManager(time.Hour, func(_, sender, diff string) { flushed <- sender + ":" + diff })
	m.Handle("shared", "<<<GMD_CHUNK:a:alice>>>\nalice one")
	m.Handle("shared", "<<<GMD_CHUNK:b:bob>>>\nbob one")
	m.Handle("shared", "<<<GMD_CHUNK:a:alice>>>\nalice two")
	m.Handle("shared", "<<<GMD_CHUNK:b:bob>>>\nbob two")
	m.Handle("shared", "<<<GMD_END_OF_DIFF:a>>>")
	m.Handle("shared", "<<<GMD_END_OF_DIFF:b>>>")
	got := map[string]bool{<-flushed: true, <-flushed: true}
	if !got["alice:alice one\nalice two"] || !got["bob:bob one\nbob two"] {
		t.Fatalf("interleaved flushes = %#v", got)
	}
}

func TestSessionManagerIgnoresNonProtocolAndEmbedContent(t *testing.T) {
	flushed := make(chan string, 1)
	m := NewSessionManager(10*time.Millisecond, func(_, _, diff string) { flushed <- diff })
	if m.Handle("channel", "chat text") || m.Handle("channel", "") {
		t.Fatal("non-protocol content was accepted")
	}
	select {
	case got := <-flushed:
		t.Fatalf("unexpected flush: %q", got)
	case <-time.After(30 * time.Millisecond):
	}
}
