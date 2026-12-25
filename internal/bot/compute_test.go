package bot

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

type statusFixture struct{ calls int }

func (s *statusFixture) Status(context.Context) string {
	s.calls++
	return "Compute: 0 available workers; 0 active jobs; 0 queued tiles; 0 running tiles. Observed 2026-12-20T12:00:00Z."
}

type computeTransport func(*http.Request) (*http.Response, error)

func (f computeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func computeInteraction(sub string) *discordgo.Interaction {
	return &discordgo.Interaction{ID: "fixture-interaction", AppID: "fixture-app", Token: "fixture-token", GuildID: "fixture-guild", Type: discordgo.InteractionApplicationCommand,
		Member: &discordgo.Member{User: &discordgo.User{ID: "fixture-member"}},
		Data:   discordgo.ApplicationCommandInteractionData{Name: "compute", Options: []*discordgo.ApplicationCommandInteractionDataOption{{Name: sub, Type: discordgo.ApplicationCommandOptionSubCommand}}},
	}
}
func TestComputeCommandIsOptInAndHasNoPrivilegedSubcommands(t *testing.T) {
	disabled := New(nil, "fixture-guild", time.UTC, nil, nil)
	for _, command := range disabled.commands() {
		if command.Name == "compute" {
			t.Fatal("compute enabled by default")
		}
	}
	source := &statusFixture{}
	enabled := New(nil, "fixture-guild", time.UTC, nil, nil, WithComputeStatus(source))
	for _, sub := range []string{"nodes", "jobs", "enroll", "revoke", "cancel"} {
		if _, err := enabled.command(t.Context(), computeInteraction(sub)); err != nil {
			t.Fatal(err)
		}
	}
	if source.calls != 0 {
		t.Fatal("privileged commands reached source")
	}
	reply, err := enabled.command(t.Context(), computeInteraction("status"))
	if err != nil || !strings.HasPrefix(reply, "Compute: 0 available workers") || source.calls != 1 {
		t.Fatalf("reply=%q err=%v calls=%d", reply, err, source.calls)
	}
}
func TestComputeStatusUsesPrivateReply(t *testing.T) {
	source := &statusFixture{}
	service := New(nil, "fixture-guild", time.UTC, nil, nil, WithComputeStatus(source))
	session, err := discordgo.New("Bot synthetic-token")
	if err != nil {
		t.Fatal(err)
	}
	ack, edit := false, false
	session.Client = &http.Client{Transport: computeTransport(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/callback") {
			var response discordgo.InteractionResponse
			if err := json.NewDecoder(r.Body).Decode(&response); err != nil {
				t.Error(err)
			}
			if response.Data == nil || response.Data.Flags&discordgo.MessageFlagsEphemeral == 0 {
				t.Error("compute reply was public")
			}
			ack = true
		} else if strings.HasSuffix(r.URL.Path, "/messages/@original") {
			var response discordgo.WebhookEdit
			if err := json.NewDecoder(r.Body).Decode(&response); err != nil {
				t.Error(err)
			}
			if response.Content == nil || !strings.HasPrefix(*response.Content, "Compute: 0 available workers") {
				t.Error("unexpected aggregate response")
			}
			edit = true
		} else {
			t.Errorf("unexpected route: %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})}
	service.Handle(t.Context(), session, &discordgo.InteractionCreate{Interaction: computeInteraction("status")})
	if !ack || !edit {
		t.Fatal("missing private reply")
	}
}
