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
}

type ProviderSpec struct {
	Name     string
	Validate func(ProviderConfig) string
	Build    func(ProviderConfig) (Provider, error)
}

var providerRegistry = []ProviderSpec{
	{Name: "groq", Validate: func(ProviderConfig) string {
		if strings.TrimSpace(os.Getenv("GROQ_API_KEY")) == "" {
			return "GROQ_API_KEY is not set. Export GROQ_API_KEY or switch to the local provider (`gmd config llm.provider local`)."
		}
		return ""
	}, Build: func(cfg ProviderConfig) (Provider, error) { return NewGroq(cfg.Model), nil }},
	{Name: "local", Validate: func(cfg ProviderConfig) string {
		model := strings.TrimSpace(cfg.Model)
		if model == "" || strings.EqualFold(model, "none") {
			return "no local LLM model is set. Configure one with `gmd config llm.model <model>` or pass `--model <model>`."
		}
		return ""
	}, Build: func(cfg ProviderConfig) (Provider, error) {
		return &Local{BaseURL: cfg.LocalURL, Model: cfg.Model}, nil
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
