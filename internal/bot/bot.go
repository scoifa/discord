package bot

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/scoifa/discord/internal/directory"
	"github.com/scoifa/discord/internal/events"
	"github.com/scoifa/discord/internal/githubfeed"
	"github.com/scoifa/discord/internal/opportunities"
)

type ComputeStatus interface{ Status(context.Context) string }

type Option func(*Bot)

// WithComputeStatus enables the aggregate-only command when a source is supplied.
func WithComputeStatus(source ComputeStatus) Option { return func(b *Bot) { b.compute = source } }

type Bot struct {
	compute       ComputeStatus
	store         *events.Store
	guild         string
	zone          *time.Location
	github        *githubfeed.Feed
	directory     *directory.Directory
	opportunities *opportunities.Catalog
	now           func() time.Time
	mu            sync.Mutex
	closing       bool
	running       sync.WaitGroup
}

func New(store *events.Store, guild string, zone *time.Location, github *githubfeed.Feed, dir *directory.Directory, options ...Option) *Bot {
	b := &Bot{store: store, guild: guild, zone: zone, github: github, directory: dir}
	for _, option := range options {
		option(b)
	}
	return b
}

func (b *Bot) WithOpportunities(catalog *opportunities.Catalog) *Bot {
	b.opportunities = catalog
	return b
}

func (b *Bot) Register(ctx context.Context, s *discordgo.Session) error {
	who, err := s.User("@me", discordgo.WithContext(ctx))
	if err != nil {
		return err
	}
	for _, cmd := range b.commands() {
		if _, err := s.ApplicationCommandCreate(who.ID, b.guild, cmd, discordgo.WithContext(ctx)); err != nil {
			return err
		}
	}
	return nil
}

func (b *Bot) Stop() {
	b.mu.Lock()
	b.closing = true
	b.mu.Unlock()
	b.running.Wait()
}

func (b *Bot) Handle(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i.Type != discordgo.InteractionApplicationCommand || i.GuildID != b.guild || i.Member == nil || i.Member.User == nil {
		return
	}
	b.mu.Lock()
	if b.closing {
		b.mu.Unlock()
		return
	}
	b.running.Add(1)
	b.mu.Unlock()
	defer b.running.Done()
	ack, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral},
	}, discordgo.WithContext(ack))
	cancel()
	if err != nil {
		slog.Warn("could not acknowledge Discord interaction")
		return
	}
	call, done := context.WithTimeout(ctx, 12*time.Second)
	defer done()
	msg, err := b.command(call, i.Interaction)
	if err != nil {
		if userError(err) {
			msg = err.Error()
		} else {
			slog.Error("community command failed", "command", i.ApplicationCommandData().Name)
			msg = "The request could not be completed. Try again later."
		}
	}
	mentions := &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}}
	if _, err := s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{
		Content: &msg, AllowedMentions: mentions,
	}, discordgo.WithContext(call)); err != nil {
		slog.Warn("could not update Discord interaction")
	}
}

func (b *Bot) Reminders(ctx context.Context, s *discordgo.Session) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		for n := 0; n < 15 && ctx.Err() == nil; n++ {
			r, found, err := b.store.ClaimReminder(ctx, time.Now())
			if err != nil {
				slog.Warn("could not claim an event reminder")
				break
			}
			if !found {
				break
			}
			b.sendReminder(ctx, s, r)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (b *Bot) sendReminder(ctx context.Context, s *discordgo.Session, r events.Reminder) {
	call, done := context.WithTimeout(ctx, 8*time.Second)
	defer done()
	ch, err := s.UserChannelCreate(r.User, discordgo.WithContext(call))
	if err == nil {
		msg := fmt.Sprintf("Reminder: %s starts at <t:%d:f>.", r.Title, r.Start.Unix())
		_, err = s.ChannelMessageSendComplex(ch.ID, &discordgo.MessageSend{
			Content: msg, AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
		}, discordgo.WithContext(call))
	}
	if err != nil {
		slog.Info("opt-in event reminder could not be delivered")
	}
}
