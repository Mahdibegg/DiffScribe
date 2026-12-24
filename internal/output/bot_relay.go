package output

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const EndOfDiffMarker = "<<<GMD_END_OF_DIFF:"

const (
	botChunkLimit = 1980
	botChunkDelay = time.Second
)

type BotRelay struct {
	WebhookURL string
	Sender     string
	SessionID  func() string
	Client     *http.Client
	Sleep      func(context.Context, time.Duration) error
}

func (b BotRelay) Send(ctx context.Context, diff string) error {
	if b.WebhookURL == "" {
		return fmt.Errorf("discord.webhook_url is required")
	}
	sender := strings.TrimSpace(b.Sender)
	if sender == "" {
		sender = "anonymous"
	}
	sender = strings.NewReplacer("\r", " ", "\n", " ").Replace(sender)
	sessionID := ""
	if b.SessionID != nil {
		sessionID = b.SessionID()
	}
	if sessionID == "" {
		var nonce [4]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return fmt.Errorf("create bot relay session ID: %w", err)
		}
		sessionID = fmt.Sprintf("%x", nonce)
	}
	header := fmt.Sprintf("<<<GMD_CHUNK:%s:%s>>>\n", sessionID, sender)
	chunks := chunk(diff, botChunkLimit-utf8.RuneCountInString(header))
	for i := range chunks {
		chunks[i] = header + chunks[i]
	}
	chunks = append(chunks, EndOfDiffMarker+sessionID+">>>")
	client := b.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	sleep := b.Sleep
	if sleep == nil {
		sleep = func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-t.C:
				return nil
			}
		}
	}
	for i, s := range chunks {
		if i > 0 {
			if err := sleep(ctx, botChunkDelay); err != nil {
				return err
			}
		}
		if err := b.sendChunk(ctx, client, s); err != nil {
			return err
		}
	}
	return nil
}
func chunk(s string, n int) []string {
	var out []string
	for utf8.RuneCountInString(s) > n {
		cut := 0
		for i := 0; i < n; i++ {
			_, size := utf8.DecodeRuneInString(s[cut:])
			cut += size
		}
		out = append(out, s[:cut])
		s = s[cut:]
	}
	if s != "" {
		out = append(out, s)
	}
	return out
}
func (b BotRelay) sendChunk(ctx context.Context, c *http.Client, s string) error {
	body, _ := json.Marshal(map[string]string{"content": s})
	for attempt := 0; attempt < 6; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.WebhookURL, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.Do(req)
		if err != nil {
			return err
		}
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return nil
		}
		if resp.StatusCode != 429 {
			return fmt.Errorf("bot webhook returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
		}
		var rate struct {
			RetryAfter float64 `json:"retry_after"`
		}
		_ = json.Unmarshal(data, &rate)
		if rate.RetryAfter <= 0 {
			rate.RetryAfter, _ = strconv.ParseFloat(resp.Header.Get("Retry-After"), 64)
		}
		if rate.RetryAfter <= 0 {
			rate.RetryAfter = 1
		}
		if err := b.SleepOrDefault(ctx, time.Duration(rate.RetryAfter*float64(time.Second))); err != nil {
			return err
		}
	}
	return fmt.Errorf("bot webhook rate limited too many times")
}
func (b BotRelay) SleepOrDefault(ctx context.Context, d time.Duration) error {
	if b.Sleep != nil {
		return b.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
