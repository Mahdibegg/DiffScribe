// gmd-bot receives diff chunks sent by `gmd --mode bot`, analyzes the complete
// diff, and posts the result back to the configured Discord channel.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/mahdi/DiffScribe/internal/config"
	gitdiff "github.com/mahdi/DiffScribe/internal/git"
	"github.com/mahdi/DiffScribe/internal/llm"
)

const idleFlush = 15 * time.Second

type bot struct {
	channel  string
	analyze  llm.Analyzer
	sessions *SessionManager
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
	b := &bot{channel: channelID, analyze: llm.Analyzer{Provider: provider}}
	session, err := discordgo.New("Bot " + token)
	if err != nil {
		log.Fatal(err)
	}
	b.sessions = NewSessionManager(idleFlush, func(channelID, sender, rawDiff string) {
		go b.finalize(session, channelID, sender, rawDiff)
	})
	session.Identify.Intents = discordgo.IntentsGuildMessages | discordgo.IntentsMessageContent
	session.AddHandler(b.onMessage)
	if err := session.Open(); err != nil {
		log.Fatal(err)
	}
	defer session.Close()
	log.Printf("Monitoring Discord channel %s", channelID)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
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
	if _, err := s.ChannelMessageSendEmbed(channelID, embed); err != nil {
		log.Printf("send analysis result: %v", err)
	}
}

func postAnalysisError(s *discordgo.Session, channelID string, err error) {
	title, description := llm.FormatDiscordError(err)
	embed := &discordgo.MessageEmbed{Title: title, Description: description, Color: 0xED4245}
	if _, sendErr := s.ChannelMessageSendEmbed(channelID, embed); sendErr != nil {
		log.Printf("send analysis error: %v", sendErr)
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
