package bot

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/scoifa/discord/internal/events"
)

type waitlistTransport func(*http.Request) (*http.Response, error)

func (f waitlistTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWaitlistStatusIsPrivateAndUsesInvokingMember(t *testing.T) {
	s, err := events.Open(t.Context(), filepath.Join(t.TempDir(), "events.db"), "fixture-guild")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now()
	id, err := s.Create(t.Context(), events.Event{Title: "Private fixture", Starts: now.Add(time.Hour), Capacity: 1}, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"seat-owner", "other-waiter", "invoking-member"} {
		if _, err := s.Register(t.Context(), id, user, now); err != nil {
			t.Fatal(err)
		}
	}
	session, err := discordgo.New("Bot synthetic-token")
	if err != nil {
		t.Fatal(err)
	}
	acknowledged, edited := false, false
	session.Client = &http.Client{Transport: waitlistTransport(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/callback") {
			var response discordgo.InteractionResponse
			if err := json.NewDecoder(r.Body).Decode(&response); err != nil {
				t.Error(err)
			}
			if response.Data == nil || response.Data.Flags&discordgo.MessageFlagsEphemeral == 0 {
				t.Error("status was not private")
			}
			acknowledged = true
		} else if strings.HasSuffix(r.URL.Path, "/messages/@original") {
			var edit discordgo.WebhookEdit
			if err := json.NewDecoder(r.Body).Decode(&edit); err != nil {
				t.Error(err)
			}
			if edit.Content == nil || *edit.Content != "You are on the waitlist. Your current position is 2." {
				t.Errorf("unexpected reply: %+v", edit.Content)
			}
			edited = true
		} else {
			t.Errorf("unexpected Discord route: %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})}
	interaction := &discordgo.Interaction{ID: "fixture-interaction", AppID: "fixture-app", Token: "synthetic-token", GuildID: "fixture-guild", Type: discordgo.InteractionApplicationCommand,
		Member: &discordgo.Member{User: &discordgo.User{ID: "invoking-member"}},
		Data: discordgo.ApplicationCommandInteractionData{Name: "event", Options: []*discordgo.ApplicationCommandInteractionDataOption{
			{Name: "status", Type: discordgo.ApplicationCommandOptionSubCommand, Options: []*discordgo.ApplicationCommandInteractionDataOption{{Name: "id", Type: discordgo.ApplicationCommandOptionInteger, Value: float64(id)}}},
		}},
	}
	New(s, "fixture-guild", time.UTC, nil, nil).Handle(t.Context(), session, &discordgo.InteractionCreate{Interaction: interaction})
	if !acknowledged || !edited {
		t.Fatal("missing private status response")
	}
}
