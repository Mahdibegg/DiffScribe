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
	"sync"
	"syscall"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/mahdi/DiffScribe/internal/config"
	gitdiff "github.com/mahdi/DiffScribe/internal/git"
	"github.com/mahdi/DiffScribe/internal/llm"
)

const idleFlush = 15 * time.Second

type buffer struct {
	text  strings.Builder
	timer *time.Timer
	msg   *discordgo.MessageCreate
}

type bot struct {
	channel string
	analyze llm.Analyzer
	mu      sync.Mutex
	buffers map[string]*buffer
}

func main() {
	cfg, err := config.NewStore().Load()
	if err != nil {
		log.Fatal(err)
	}
	if cfg.Discord.ChannelID == "" {
		log.Fatal("discord.channel_id is required")
	}
	token := os.Getenv("DISCORD_TOKEN")
	if token == "" {
		log.Fatal("DISCORD_TOKEN is required")
	}
	var provider llm.Provider
	if cfg.LLM.Provider == "local" {
		if model := strings.TrimSpace(cfg.LLM.Model); model == "" || strings.EqualFold(model, "none") {
			fmt.Fprintln(os.Stderr, "\x1b[31mWARNING: no local LLM model is set. Configure one with `gmd config llm.model <model>`.\x1b[0m")
		}
		provider = &llm.Local{BaseURL: cfg.LLM.LocalURL, Model: cfg.LLM.Model}
	} else {
		provider = llm.NewGroq(cfg.LLM.Model)
	}
	b := &bot{channel: cfg.Discord.ChannelID, analyze: llm.Analyzer{Provider: provider}, buffers: make(map[string]*buffer)}
	session, err := discordgo.New("Bot " + token)
	if err != nil {
		log.Fatal(err)
	}
	session.Identify.Intents = discordgo.IntentsGuildMessages | discordgo.IntentsMessageContent
	session.AddHandler(b.onMessage)
	if err := session.Open(); err != nil {
		log.Fatal(err)
	}
	defer session.Close()
	log.Printf("Monitoring Discord channel %s", cfg.Discord.ChannelID)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
}

func (b *bot) onMessage(s *discordgo.Session, m *discordgo.MessageCreate) {
	if m.Author == nil || m.Author.Bot || m.ChannelID != b.channel || m.WebhookID == "" {
		return
	}
	content := strings.TrimSpace(m.Content)
	if content == "" {
		return
	}
	if content == "<<<GMD_END_OF_DIFF_7f3a>>>" {
		b.mu.Lock()
		buf := b.buffers[m.Author.ID]
		delete(b.buffers, m.Author.ID)
		if buf != nil && buf.timer != nil {
			buf.timer.Stop()
		}
		b.mu.Unlock()
		_ = s.ChannelMessageDelete(m.ChannelID, m.ID)
		if buf != nil {
			go b.finalize(s, buf)
		}
		return
	}
	content = stripFence(content)
	_ = s.ChannelMessageDelete(m.ChannelID, m.ID)
	b.mu.Lock()
	buf := b.buffers[m.Author.ID]
	if buf == nil {
		buf = &buffer{msg: m}
		b.buffers[m.Author.ID] = buf
	}
	if buf.text.Len() > 0 {
		buf.text.WriteByte('\n')
	}
	buf.text.WriteString(content)
	if buf.timer != nil {
		buf.timer.Stop()
	}
	buf.timer = time.AfterFunc(idleFlush, func() { b.flush(s, m.Author.ID) })
	b.mu.Unlock()
}

func (b *bot) flush(s *discordgo.Session, id string) {
	b.mu.Lock()
	buf := b.buffers[id]
	delete(b.buffers, id)
	b.mu.Unlock()
	if buf != nil {
		b.finalize(s, buf)
	}
}

func (b *bot) finalize(s *discordgo.Session, buf *buffer) {
	diff, err := gitdiff.Parse(buf.text.String())
	if err != nil {
		_, _ = s.ChannelMessageSend(buf.msg.ChannelID, "Diff analysis failed: "+err.Error())
		return
	}
	result, err := b.analyze.Analyze(context.Background(), diff)
	if err != nil {
		_, _ = s.ChannelMessageSend(buf.msg.ChannelID, "Diff analysis failed: "+err.Error())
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
	if _, err := s.ChannelMessageSendEmbed(buf.msg.ChannelID, embed); err != nil {
		log.Printf("send analysis result: %v", err)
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
