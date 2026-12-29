package llm

import (
	"errors"
	"strings"
	"testing"
)

func TestFormattedErrorAndRenderers(t *testing.T) {
	err := &FormattedError{Title: "Model not found", Details: "Missing model", Action: "Choose one", Models: []string{"alpha", "beta"}}
	want := "ERROR: Model not found\nDetails: Missing model\nAction: Choose one\nAvailable models: alpha, beta"
	if err.Error() != want {
		t.Fatalf("Error() = %q", err.Error())
	}
	if got := FormatCLIError(fmtWrap(err)); !strings.HasPrefix(got, "\x1b[31mERROR: Model not found\x1b[0m") || !strings.Contains(got, "Available models: alpha, beta") {
		t.Fatalf("CLI = %q", got)
	}
	title, description := FormatDiscordError(err)
	if title != "Model not found" || !strings.Contains(description, "Available models: alpha, beta") {
		t.Fatalf("Discord = %q / %q", title, description)
	}
}

func fmtWrap(err error) error { return errors.Join(errors.New("context"), err) }

func TestExtractProviderErrorMessage(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{`{"error":"bad key"}`, "bad key"},
		{`{"error":{"message":"model missing"}}`, "model missing"},
		{`{"message":"bad request"}`, "bad request"},
		{"plain\ntext", "plain text"},
		{`{"trace":"stack"}`, "The provider returned an unreadable error response."},
		{"Traceback (most recent call last):\n  at provider", "The provider returned an unreadable error response."},
	} {
		if got := ExtractProviderErrorMessage([]byte(tc.body)); got != tc.want {
			t.Errorf("Extract(%q) = %q, want %q", tc.body, got, tc.want)
		}
	}
	if got := ExtractProviderErrorMessage([]byte(strings.Repeat("x", 300))); len([]rune(got)) > 200 {
		t.Fatalf("snippet length = %d", len([]rune(got)))
	}
}

func TestFormatDiscordErrorCapsFields(t *testing.T) {
	title, description := FormatDiscordError(&FormattedError{Title: strings.Repeat("t", 300), Details: strings.Repeat("d", 5000)})
	if len([]rune(title)) > 256 || len([]rune(description)) > 4000 {
		t.Fatalf("field lengths = %d, %d", len([]rune(title)), len([]rune(description)))
	}
}
