package output

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/mahdi/DiffScribe/internal/llm"
)

type Discord struct {
	WebhookURL string
	Client     *http.Client
}

func (d Discord) Send(ctx context.Context, r llm.Result) error {
	if d.WebhookURL == "" {
		return fmt.Errorf("discord.webhook_url is required; configure it with: gmd config discord.webhook_url <url>")
	}
	commitLines := strings.SplitN(r.Commit, "\n", 2)
	title := truncateRunes(strings.TrimSpace(commitLines[0]), 256)
	commit := truncateRunes(r.Commit, 1000)
	fields := []any{
		map[string]any{"name": "Commit", "value": "```\n" + commit + "\n```", "inline": false},
		map[string]any{"name": "Changes", "value": fmt.Sprintf("+%d/-%d across %d files", r.Added, r.Removed, len(r.Files)), "inline": true},
	}
	payload := map[string]any{"embeds": []any{map[string]any{"title": title, "description": truncateRunes(r.Summary, 4000), "fields": fields}}}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.WebhookURL, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	c := d.Client
	if c == nil {
		c = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1200))
		snippet := truncateRunes(strings.TrimSpace(string(body)), 300)
		if snippet != "" {
			return fmt.Errorf("Discord webhook returned HTTP %d: %s", resp.StatusCode, snippet)
		}
		return fmt.Errorf("Discord webhook returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func truncateRunes(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	if limit <= 3 {
		return string(runes[:limit])
	}
	return string(runes[:limit-3]) + "..."
}
