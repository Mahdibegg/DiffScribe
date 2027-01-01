// gmd-bot receives diff chunks sent by `gmd --mode bot`, analyzes the complete
// diff, and posts the result back to the configured Discord channel.
package main

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Mahdibegg/go-mode-diffsum/internal/config"
	gitdiff "github.com/Mahdibegg/go-mode-diffsum/internal/git"
	"github.com/Mahdibegg/go-mode-diffsum/internal/llm"
	"github.com/bwmarrin/discordgo"
)

const idleFlush = 15 * time.Second

type bot struct {
	channel      string
	providerName string
	modelName    string
	endpoint     string
	analyze      llm.Analyzer
	sessions     *SessionManager
}

func main() {
	cfg, err := config.NewStore().Load()
	if err != nil {
		log.Fatal(err)
	}
	channelID := strings.TrimSpace(os.Getenv("DISCORD_CHANNEL_ID"))
	if channelID == "" {
		log.Fatal("DISCORD_CHANNEL_ID is required")
	}
	token := os.Getenv("DISCORD_TOKEN")
	if token == "" {
		log.Fatal("DISCORD_TOKEN is required")
	}
	provider, err := llm.NewProvider(llm.ProviderConfig{Provider: cfg.LLM.Provider, Model: cfg.LLM.Model, LocalURL: cfg.LLM.LocalURL, APIURL: cfg.LLM.APIURL})
	if err != nil {
		log.Fatal(err)
	}
	endpoint := ""
	if cfg.LLM.Provider == "local" {
		endpoint = cfg.LLM.LocalURL
	} else if cfg.LLM.Provider == "custom" {
		endpoint = cfg.LLM.APIURL
	}
	b := &bot{
		channel: channelID, providerName: cfg.LLM.Provider, modelName: cfg.LLM.Model,
		endpoint: safeEndpoint(endpoint), analyze: llm.Analyzer{Provider: provider},
	}
	session, err := discordgo.New("Bot " + token)
	if err != nil {
		log.Fatal(err)
	}
	b.sessions = NewSessionManager(idleFlush, func(channelID, sender, rawDiff string) {
		go b.finalize(session, channelID, sender, rawDiff)
	})
	session.Identify.Intents = discordgo.IntentsGuildMessages | discordgo.IntentsMessageContent
	session.AddHandler(b.onMessage)
	session.AddHandler(b.onReady)
	session.AddHandler(b.onInteraction)
	if err := session.Open(); err != nil {
		log.Fatal(err)
	}
	defer session.Close()
	log.Printf("Monitoring Discord channel %s", channelID)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
}

func (b *bot) onReady(s *discordgo.Session, _ *discordgo.Ready) {
	if s.State == nil || s.State.User == nil {
		log.Printf("register /model-config: Discord application user is unavailable")
		return
	}
	_, err := s.ApplicationCommandCreate(s.State.User.ID, "", &discordgo.ApplicationCommand{
		Name:        "model-config",
		Description: "Show the active LLM provider and model configured for gmd-bot",
	})
	if err != nil {
		log.Printf("register /model-config: %v", err)
	}
}

func (b *bot) onInteraction(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i == nil || i.Type != discordgo.InteractionApplicationCommand || i.ApplicationCommandData().Name != "model-config" {
		return
	}
	response := &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{
				buildModelConfigEmbed(b.providerName, b.modelName, b.endpoint),
			},
			AllowedMentions: emptyAllowedMentions(),
		},
	}
	if err := s.InteractionRespond(i.Interaction, response); err != nil {
		log.Printf("respond to /model-config: %v", err)
	}
}

func buildModelConfigEmbed(provider, model, endpoint string) *discordgo.MessageEmbed {
	fields := []*discordgo.MessageEmbedField{
		{Name: "Provider", Value: safe(provider, 256), Inline: true},
		{Name: "Model", Value: safe(model, 256), Inline: true},
	}
	if strings.TrimSpace(endpoint) != "" && (provider == "local" || provider == "custom") {
		fields = append(fields, &discordgo.MessageEmbedField{Name: "Endpoint", Value: safeEndpoint(endpoint), Inline: false})
	}
	return &discordgo.MessageEmbed{Title: "Active model configuration", Color: 0x3498db, Fields: fields}
}

func safeEndpoint(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "configured"
	}
	return safe(u.Scheme+"://"+u.Host, 1024)
}

func (b *bot) onMessage(s *discordgo.Session, m *discordgo.MessageCreate) {
	if !acceptWebhookMessage(s, m, b.channel) {
		return
	}
	if len(m.Embeds) > 0 && strings.TrimSpace(m.Content) == "" {
		return
	}
	if b.sessions != nil && b.sessions.Handle(m.ChannelID, m.Content) {
		_ = s.ChannelMessageDelete(m.ChannelID, m.ID)
	}
}

func acceptWebhookMessage(s *discordgo.Session, m *discordgo.MessageCreate, channelID string) bool {
	if m == nil || m.Author == nil || m.ChannelID != channelID || m.WebhookID == "" {
		return false
	}
	return s == nil || s.State == nil || s.State.User == nil || m.Author.ID != s.State.User.ID
}

func (b *bot) finalize(s *discordgo.Session, channelID, sender, rawDiff string) {
	diff, err := gitdiff.Parse(rawDiff)
	if err != nil {
		postAnalysisError(s, channelID, err)
		return
	}
	result, err := b.analyze.Analyze(context.Background(), diff)
	if err != nil {
		postAnalysisError(s, channelID, err)
		return
	}
	embed := &discordgo.MessageEmbed{
		Color: 0x3498db,
		Fields: []*discordgo.MessageEmbedField{
			{Name: "Lines added/removed", Value: fmt.Sprintf("+%d/-%d", result.Added, result.Removed), Inline: false},
			{Name: "Commit message", Value: "```\n" + safe(result.Commit, 1000) + "\n```", Inline: false},
			{Name: "Summary", Value: safe(result.Summary, 1000), Inline: false},
		},
	}
	sender = strings.TrimSpace(sender)
	if sender == "" {
		sender = "anonymous"
	}
	embed.Footer = &discordgo.MessageEmbedFooter{Text: "Requested by " + sender}
	if _, err := s.ChannelMessageSendComplex(channelID, newSafeEmbedMessage(embed)); err != nil {
		log.Printf("send analysis result: %v", err)
	}
}

func postAnalysisError(s *discordgo.Session, channelID string, err error) {
	title, description := llm.FormatDiscordError(err)
	embed := &discordgo.MessageEmbed{Title: title, Description: description, Color: 0xED4245}
	if _, sendErr := s.ChannelMessageSendComplex(channelID, newSafeEmbedMessage(embed)); sendErr != nil {
		log.Printf("send analysis error: %v", sendErr)
	}
}

func newSafeEmbedMessage(embed *discordgo.MessageEmbed) *discordgo.MessageSend {
	return &discordgo.MessageSend{
		Embeds:          []*discordgo.MessageEmbed{embed},
		AllowedMentions: emptyAllowedMentions(),
	}
}

func emptyAllowedMentions() *discordgo.MessageAllowedMentions {
	return &discordgo.MessageAllowedMentions{
		Parse: []discordgo.AllowedMentionType{},
		Roles: []string{},
		Users: []string{},
	}
}

func stripFence(s string) string {
	s = strings.TrimPrefix(s, "```diff\n")
	s = strings.TrimPrefix(s, "```diff\r\n")
	s = strings.TrimSuffix(s, "\n```")
	return strings.TrimSpace(s)
}

func safe(s string, limit int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "N/A"
	}
	runes := []rune(s)
	if len(runes) > limit {
		return string(runes[:limit-3]) + "..."
	}
	return s
}
