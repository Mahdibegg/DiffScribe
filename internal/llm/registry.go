package llm

import (
	"fmt"
	"os"
	"sort"
	"strings"
)

type ProviderConfig struct {
	Provider string
	Model    string
	LocalURL string
	APIURL   string
}

type ProviderSpec struct {
	Name     string
	Validate func(ProviderConfig) string
	Build    func(ProviderConfig) (Provider, error)
}

func apiKeyMissing(env string) string {
	if strings.TrimSpace(os.Getenv(env)) == "" {
		return env + " is not set. Export " + env + " or configure another provider."
	}
	return ""
}

var providerRegistry = []ProviderSpec{
	{Name: "local", Validate: func(cfg ProviderConfig) string {
		model := strings.TrimSpace(cfg.Model)
		if model == "" || strings.EqualFold(model, "none") {
			return "no local LLM model is set. Configure one with `gmd config llm.model <model>` or pass `--model <model>`."
		}
		return ""
	}, Build: func(cfg ProviderConfig) (Provider, error) {
		return &Local{BaseURL: cfg.LocalURL, Model: cfg.Model}, nil
	}},
	{Name: "openai", Validate: func(cfg ProviderConfig) string {
		if message := apiKeyMissing("OPENAI_API_KEY"); message != "" {
			return message
		}
		return ""
	}, Build: func(cfg ProviderConfig) (Provider, error) {
		return &OpenAICompat{Name: "OpenAI", Endpoint: defaultOpenAIEndpoint, APIKeyEnv: "OPENAI_API_KEY", Model: cfg.Model, DefaultModel: "gpt-4o-mini"}, nil
	}},
	{Name: "openrouter", Validate: func(cfg ProviderConfig) string {
		if message := apiKeyMissing("OPENROUTER_API_KEY"); message != "" {
			return message
		}
		if strings.TrimSpace(cfg.Model) == "" || strings.EqualFold(strings.TrimSpace(cfg.Model), "none") {
			return "no OpenRouter model is set. Configure one with `gmd config llm.model <model>` or pass `--model <model>`."
		}
		return ""
	}, Build: func(cfg ProviderConfig) (Provider, error) {
		return &OpenAICompat{Name: "OpenRouter", Endpoint: "https://openrouter.ai/api/v1/chat/completions", APIKeyEnv: "OPENROUTER_API_KEY", Model: cfg.Model}, nil
	}},
	{Name: "anthropic", Validate: func(ProviderConfig) string {
		return apiKeyMissing("ANTHROPIC_API_KEY")
	}, Build: func(cfg ProviderConfig) (Provider, error) {
		model := strings.TrimSpace(cfg.Model)
		if model == "" || strings.EqualFold(model, "none") {
			model = "claude-3-5-sonnet-latest"
		}
		return &Anthropic{APIKey: os.Getenv("ANTHROPIC_API_KEY"), Model: model}, nil
	}},
	{Name: "custom", Validate: func(cfg ProviderConfig) string {
		if message := apiKeyMissing("GMD_API_KEY"); message != "" {
			return message
		}
		if strings.TrimSpace(cfg.APIURL) == "" {
			return "llm.api_url is not set. Configure it with `gmd config llm.api_url <url>`."
		}
		if strings.TrimSpace(cfg.Model) == "" || strings.EqualFold(strings.TrimSpace(cfg.Model), "none") {
			return "no custom API model is set. Configure one with `gmd config llm.model <model>` or pass `--model <model>`."
		}
		return ""
	}, Build: func(cfg ProviderConfig) (Provider, error) {
		return &OpenAICompat{Name: "Custom", Endpoint: cfg.APIURL, APIKeyEnv: "GMD_API_KEY", Model: cfg.Model}, nil
	}},
}

func SupportedProviders() []string {
	names := make([]string, 0, len(providerRegistry))
	for _, spec := range providerRegistry {
		names = append(names, spec.Name)
	}
	sort.Strings(names)
	return names
}

func providerSpec(name string) (ProviderSpec, bool) {
	for _, spec := range providerRegistry {
		if spec.Name == name {
			return spec, true
		}
	}
	return ProviderSpec{}, false
}

func ValidateProvider(cfg ProviderConfig) string {
	spec, ok := providerSpec(cfg.Provider)
	if !ok {
		return fmt.Sprintf("unsupported LLM provider %q", cfg.Provider)
	}
	return spec.Validate(cfg)
}

func NewProvider(cfg ProviderConfig) (Provider, error) {
	spec, ok := providerSpec(cfg.Provider)
	if !ok {
		return nil, fmt.Errorf("unsupported LLM provider %q", cfg.Provider)
	}
	if message := spec.Validate(cfg); message != "" {
		return nil, fmt.Errorf("%s", message)
	}
	return spec.Build(cfg)
}
