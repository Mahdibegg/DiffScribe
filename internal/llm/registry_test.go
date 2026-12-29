package llm

import (
	"reflect"
	"testing"
)

func TestSupportedProviders(t *testing.T) {
	got := SupportedProviders()
	want := []string{"anthropic", "custom", "local", "openai", "openrouter"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SupportedProviders() = %v, want %v", got, want)
	}
}

func TestValidateProvider(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("OPENROUTER_API_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("GMD_API_KEY", "")
	if got := ValidateProvider(ProviderConfig{Provider: "local", Model: "None"}); got == "" {
		t.Fatal("local without model should warn")
	}
	if got := ValidateProvider(ProviderConfig{Provider: "local", Model: "llama3"}); got != "" {
		t.Fatalf("valid local config warning = %q", got)
	}
	if got := ValidateProvider(ProviderConfig{Provider: "openai"}); got == "" {
		t.Fatal("openai without API key should warn")
	}
	t.Setenv("OPENAI_API_KEY", "test")
	if got := ValidateProvider(ProviderConfig{Provider: "openai"}); got != "" {
		t.Fatalf("valid openai config warning = %q", got)
	}
	if got := ValidateProvider(ProviderConfig{Provider: "openrouter", Model: "model"}); got == "" {
		t.Fatal("openrouter without API key should warn")
	}
	t.Setenv("OPENROUTER_API_KEY", "test")
	if got := ValidateProvider(ProviderConfig{Provider: "openrouter", Model: "model"}); got != "" {
		t.Fatalf("valid openrouter config warning = %q", got)
	}
	if got := ValidateProvider(ProviderConfig{Provider: "anthropic"}); got == "" {
		t.Fatal("anthropic without API key should warn")
	}
	t.Setenv("ANTHROPIC_API_KEY", "test")
	if got := ValidateProvider(ProviderConfig{Provider: "anthropic"}); got != "" {
		t.Fatalf("valid anthropic config warning = %q", got)
	}
	if got := ValidateProvider(ProviderConfig{Provider: "custom", Model: "m", APIURL: "https://example.invalid/v1/chat/completions"}); got == "" {
		t.Fatal("custom without key should warn")
	}
	t.Setenv("GMD_API_KEY", "test")
	if got := ValidateProvider(ProviderConfig{Provider: "custom", Model: "m", APIURL: "https://example.invalid/v1/chat/completions"}); got != "" {
		t.Fatalf("custom warning = %q", got)
	}
}

func TestNewProvider(t *testing.T) {
	local, err := NewProvider(ProviderConfig{Provider: "local", Model: "llama3", LocalURL: "http://localhost:11434"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := local.(*Local); !ok {
		t.Fatalf("local provider type = %T", local)
	}
	t.Setenv("OPENAI_API_KEY", "test")
	openai, err := NewProvider(ProviderConfig{Provider: "openai", Model: "model"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := openai.(*OpenAICompat); !ok {
		t.Fatalf("openai provider type = %T", openai)
	}
	if _, err := NewProvider(ProviderConfig{Provider: "invalid"}); err == nil {
		t.Fatal("unsupported provider should fail")
	}
}
