package llm

import (
	"reflect"
	"testing"
)

func TestSupportedProviders(t *testing.T) {
	got := SupportedProviders()
	want := []string{"groq", "local"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SupportedProviders() = %v, want %v", got, want)
	}
}

func TestValidateProvider(t *testing.T) {
	t.Setenv("GROQ_API_KEY", "")
	if got := ValidateProvider(ProviderConfig{Provider: "local", Model: "None"}); got == "" {
		t.Fatal("local without model should warn")
	}
	if got := ValidateProvider(ProviderConfig{Provider: "local", Model: "llama3"}); got != "" {
		t.Fatalf("valid local config warning = %q", got)
	}
	if got := ValidateProvider(ProviderConfig{Provider: "groq"}); got == "" {
		t.Fatal("groq without API key should warn")
	}
	t.Setenv("GROQ_API_KEY", "test")
	if got := ValidateProvider(ProviderConfig{Provider: "groq"}); got != "" {
		t.Fatalf("valid groq config warning = %q", got)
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
	t.Setenv("GROQ_API_KEY", "test")
	groq, err := NewProvider(ProviderConfig{Provider: "groq", Model: "model"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := groq.(*Groq); !ok {
		t.Fatalf("groq provider type = %T", groq)
	}
	if _, err := NewProvider(ProviderConfig{Provider: "invalid"}); err == nil {
		t.Fatal("unsupported provider should fail")
	}
}
