package output

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Mahdibegg/go-mode-diffsum/internal/llm"
)

const EndOfDiffMarker = "<<<GMD_END_OF_DIFF:"
const PingMarker = "<<<GMD_PING:"

const (
	botChunkLimit = 1980
	botChunkDelay = time.Second
	botPingWait   = 1500 * time.Millisecond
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
	if err := b.verifyBotAlive(ctx, client, sessionID); err != nil {
		return err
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

func (b BotRelay) verifyBotAlive(ctx context.Context, c *http.Client, sessionID string) error {
	parsed, err := url.Parse(b.WebhookURL)
	if err != nil {
		return fmt.Errorf("parse bot webhook URL: %w", err)
	}
	baseURL := *parsed
	baseURL.RawQuery = ""
	baseURL.ForceQuery = false
	baseURL.Fragment = ""
	postURL := *parsed
	query := postURL.Query()
	query.Set("wait", "true")
	postURL.RawQuery = query.Encode()
	body, _ := json.Marshal(map[string]string{"content": PingMarker + sessionID + ">>>"})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, postURL.String(), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("send gmd-bot ping: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return &llm.FormattedError{Title: "gmd-bot is not responding", Details: "The bot handshake could not reach the configured Discord channel.", Action: "Start gmd-bot or use '--output discord' with a webhook."}
	}
	data, readErr := io.ReadAll(resp.Body)
	resp.Body.Close()
	if readErr != nil {
		return fmt.Errorf("read gmd-bot ping response: %w", readErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &llm.FormattedError{Title: fmt.Sprintf("Discord webhook failed (HTTP %d)", resp.StatusCode), Details: llm.ExtractProviderErrorMessage(data), Action: "Check the Discord webhook configuration and retry."}
	}
	var message struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(data, &message); err != nil || strings.TrimSpace(message.ID) == "" {
		if err == nil {
			err = fmt.Errorf("response did not include a message ID")
		}
		return fmt.Errorf("decode gmd-bot ping response: %w", err)
	}
	if err := b.SleepOrDefault(ctx, botPingWait); err != nil {
		b.cleanupPing(ctx, c, baseURL.String(), message.ID)
		return fmt.Errorf("wait for gmd-bot ping: %w", err)
	}
	messageURL := strings.TrimRight(baseURL.String(), "/") + "/messages/" + url.PathEscape(message.ID)
	getReq, err := http.NewRequestWithContext(ctx, http.MethodGet, messageURL, nil)
	if err != nil {
		b.cleanupPing(ctx, c, baseURL.String(), message.ID)
		return fmt.Errorf("check gmd-bot ping: %w", err)
	}
	getResp, err := c.Do(getReq)
	if err != nil {
		b.cleanupPing(ctx, c, baseURL.String(), message.ID)
		return fmt.Errorf("check gmd-bot ping: %w", err)
	}
	getData, readErr := io.ReadAll(getResp.Body)
	getResp.Body.Close()
	if readErr != nil {
		b.cleanupPing(ctx, c, baseURL.String(), message.ID)
		return fmt.Errorf("read gmd-bot ping check: %w", readErr)
	}
	if getResp.StatusCode == http.StatusNotFound {
		return nil
	}
	if getResp.StatusCode >= 200 && getResp.StatusCode < 300 {
		b.cleanupPing(ctx, c, baseURL.String(), message.ID)
		return &llm.FormattedError{Title: "gmd-bot is not responding", Details: "The bot handshake was not received in the target channel.", Action: "Start gmd-bot or use '--output discord' with a webhook."}
	}
	b.cleanupPing(ctx, c, baseURL.String(), message.ID)
	return &llm.FormattedError{Title: fmt.Sprintf("Discord webhook failed (HTTP %d)", getResp.StatusCode), Details: llm.ExtractProviderErrorMessage(getData), Action: "Check the Discord webhook configuration and retry."}
}

func (b BotRelay) cleanupPing(ctx context.Context, c *http.Client, baseURL, messageID string) {
	messageURL := strings.TrimRight(baseURL, "/") + "/messages/" + url.PathEscape(messageID)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, messageURL, nil)
	if err != nil {
		return
	}
	resp, err := c.Do(req)
	if err == nil {
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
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
			return &llm.FormattedError{Title: fmt.Sprintf("Discord webhook failed (HTTP %d)", resp.StatusCode), Details: llm.ExtractProviderErrorMessage(data), Action: "Check the Discord webhook configuration and retry."}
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
