package main

import (
	"reflect"
	"strings"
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

func TestSessionManagerRejectsNewSessionAtLimit(t *testing.T) {
	type flushed struct{ sender, diff string }
	flushedSessions := make(chan flushed, 2)
	m := NewSessionManager(time.Hour, func(_, sender, diff string) {
		flushedSessions <- flushed{sender: sender, diff: diff}
	})
	m.maxSessions = 1

	m.Handle("channel", "<<<GMD_CHUNK:first:alice>>>\nfirst diff")
	m.Handle("channel", "<<<GMD_CHUNK:second:bob>>>\nrejected diff")
	if len(m.buffers) != 1 {
		t.Fatalf("active sessions = %d, want 1", len(m.buffers))
	}
	m.Handle("channel", "<<<GMD_CHUNK:first:alice>>>\ncontinued")
	m.Handle("channel", "<<<GMD_END_OF_DIFF:first>>>")

	select {
	case got := <-flushedSessions:
		if got.sender != "alice" || got.diff != "first diff\ncontinued" {
			t.Fatalf("flush = %#v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("existing session did not flush")
	}
	select {
	case got := <-flushedSessions:
		t.Fatalf("rejected session unexpectedly flushed: %#v", got)
	default:
	}
}

func TestSessionManagerEvictsSessionOverBufferLimit(t *testing.T) {
	flushed := make(chan string, 1)
	m := NewSessionManager(time.Hour, func(_, _, diff string) { flushed <- diff })
	m.maxBufferBytes = 8
	m.Handle("channel", "<<<GMD_CHUNK:large:alice>>>\n12345")
	m.Handle("channel", "<<<GMD_CHUNK:large:alice>>>\n6789")

	if len(m.buffers) != 0 {
		t.Fatalf("active sessions after oversized chunk = %d, want 0", len(m.buffers))
	}
	select {
	case got := <-flushed:
		t.Fatalf("evicted session unexpectedly flushed: %q", got)
	case <-time.After(20 * time.Millisecond):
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

func TestBuildModelConfigEmbedShowsConfigurationWithoutSecrets(t *testing.T) {
	embed := buildModelConfigEmbed("custom", "gpt-compatible", "https://alice:password@llm.example.test/v1?api_key=secret#token")
	if embed.Title == "" {
		t.Fatal("embed title is empty")
	}
	want := map[string]string{
		"Provider": "custom",
		"Model":    "gpt-compatible",
		"Endpoint": "https://llm.example.test",
	}
	for _, field := range embed.Fields {
		if expected, ok := want[field.Name]; ok {
			if field.Value != expected {
				t.Errorf("%s = %q, want %q", field.Name, field.Value, expected)
			}
			delete(want, field.Name)
		}
		if strings.Contains(field.Value, "alice") || strings.Contains(field.Value, "password") || strings.Contains(field.Value, "secret") || strings.Contains(field.Value, "token") {
			t.Errorf("%s leaked endpoint credentials: %q", field.Name, field.Value)
		}
	}
	if len(want) != 0 {
		t.Errorf("missing fields: %#v", want)
	}
}

func TestBuildModelConfigEmbedOmitsEndpointForHostedProvider(t *testing.T) {
	embed := buildModelConfigEmbed("openai", "gpt-example", "https://api.example.test/v1")
	for _, field := range embed.Fields {
		if field.Name == "Endpoint" {
			t.Fatal("hosted provider endpoint should not be shown")
		}
	}
}
