package output

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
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
	payload := map[string]any{"embeds": []any{map[string]any{"title": r.Commit, "description": r.Summary, "fields": []any{map[string]any{"name": "Changes", "value": fmt.Sprintf("+%d/-%d across %d files", r.Added, r.Removed, len(r.Files)), "inline": true}}}}}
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
		return fmt.Errorf("Discord webhook returned HTTP %d", resp.StatusCode)
	}
	return nil
}
