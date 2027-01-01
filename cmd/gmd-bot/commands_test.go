package main

import (
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestNewSafeEmbedMessageDisablesMentions(t *testing.T) {
	embed := &discordgo.MessageEmbed{Title: "result"}
	message := newSafeEmbedMessage(embed)
	if message == nil {
		t.Fatal("safe embed message is nil")
	}
	if len(message.Embeds) != 1 || message.Embeds[0] != embed {
		t.Fatalf("embeds = %#v, want the supplied embed", message.Embeds)
	}
	if message.AllowedMentions == nil {
		t.Fatal("AllowedMentions is nil")
	}
	if len(message.AllowedMentions.Parse) != 0 || len(message.AllowedMentions.Roles) != 0 || len(message.AllowedMentions.Users) != 0 {
		t.Fatalf("AllowedMentions is not empty: %#v", message.AllowedMentions)
	}
}
