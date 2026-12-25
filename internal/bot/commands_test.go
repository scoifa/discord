package bot

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/bwmarrin/discordgo"
	"github.com/scoifa/discord/internal/directory"
	"github.com/scoifa/discord/internal/events"
	"github.com/scoifa/discord/internal/githubfeed"
	"github.com/scoifa/discord/internal/opportunities"
)

func TestAdminPermissionsEnforcedAtRuntime(t *testing.T) {
	i := &discordgo.Interaction{
		Type:   discordgo.InteractionApplicationCommand,
		Member: &discordgo.Member{User: &discordgo.User{ID: "1"}},
		Data: discordgo.ApplicationCommandInteractionData{Name: "event-admin", Options: []*discordgo.ApplicationCommandInteractionDataOption{
			{Name: "cancel", Type: discordgo.ApplicationCommandOptionSubCommand, Options: []*discordgo.ApplicationCommandInteractionDataOption{
				{Name: "id", Type: discordgo.ApplicationCommandOptionInteger, Value: float64(1)},
			}},
		}},
	}
	var b Bot
	reply, err := b.command(t.Context(), i)
	if reply != "Managing events requires the Manage Events permission." || err != nil {
		t.Fatalf("admin command reply: %q, %v", reply, err)
	}
}

func TestCompetitionScoringRequiresManageEvents(t *testing.T) {
	i := &discordgo.Interaction{
		Type:   discordgo.InteractionApplicationCommand,
		Member: &discordgo.Member{User: &discordgo.User{ID: "1"}},
		Data: discordgo.ApplicationCommandInteractionData{Name: "competition-admin", Options: []*discordgo.ApplicationCommandInteractionDataOption{
			{Name: "score", Type: discordgo.ApplicationCommandOptionSubCommand, Options: []*discordgo.ApplicationCommandInteractionDataOption{
				{Name: "id", Type: discordgo.ApplicationCommandOptionInteger, Value: float64(1)},
				{Name: "team", Type: discordgo.ApplicationCommandOptionInteger, Value: float64(2)},
				{Name: "points", Type: discordgo.ApplicationCommandOptionInteger, Value: float64(100)},
			}},
		}},
	}
	var b Bot
	reply, err := b.command(t.Context(), i)
	if reply != "Managing results requires the Manage Events permission." || err != nil {
		t.Fatalf("competition admin command reply: %q, %v", reply, err)
	}
}

func TestLocalTimeAndExplicitOffset(t *testing.T) {
	kolkata, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Fatal(err)
	}
	start, err := parseStart("2026-12-19 14:00", kolkata)
	if err != nil || start.UTC().Format(time.RFC3339) != "2026-12-19T08:30:00Z" {
		t.Fatalf("Kolkata start: %s, %v", start, err)
	}
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, date := range []string{"2026-03-08 02:30", "2026-11-01 01:30"} {
		if start, err := parseStart(date, zone); err == nil {
			t.Fatalf("accepted ambiguous or missing local time: %s", start)
		}
	}
	if _, err := parseStart("2026-11-01T01:30:00-04:00", zone); err != nil {
		t.Fatal(err)
	}
}

func commandMap(cmds []*discordgo.ApplicationCommand) map[string]*discordgo.ApplicationCommand {
	m := make(map[string]*discordgo.ApplicationCommand, len(cmds))
	for _, c := range cmds {
		m[c.Name] = c
	}
	return m
}

func subcommandOptionNames(cmd *discordgo.ApplicationCommand) map[string][]string {
	out := make(map[string][]string, len(cmd.Options))
	for _, sub := range cmd.Options {
		var names []string
		for _, opt := range sub.Options {
			names = append(names, opt.Name)
		}
		out[sub.Name] = names
	}
	return out
}

func TestCommandsByConfigurationOffline(t *testing.T) {
	requiredCore := []string{"event", "event-admin", "competition", "competition-admin", "privacy"}
	organizerCmds := []string{"event-admin", "competition-admin"}
	wantPerm := int64(discordgo.PermissionManageEvents)

	assertCoreAndPermissions := func(t *testing.T, cmds []*discordgo.ApplicationCommand) map[string]*discordgo.ApplicationCommand {
		t.Helper()
		byName := commandMap(cmds)
		for _, name := range requiredCore {
			if _, ok := byName[name]; !ok {
				t.Fatalf("expected core command %q to be present", name)
			}
		}
		for _, name := range organizerCmds {
			cmd := byName[name]
			if cmd.DefaultMemberPermissions == nil || *cmd.DefaultMemberPermissions != wantPerm {
				t.Fatalf("command %q DefaultMemberPermissions = %v, want %d", name, cmd.DefaultMemberPermissions, wantPerm)
			}
		}
		for _, name := range []string{"event", "competition", "privacy"} {
			if byName[name].DefaultMemberPermissions != nil {
				t.Fatalf("non-organizer command %q unexpectedly set DefaultMemberPermissions", name)
			}
		}
		return byName
	}

	t.Run("core commands only", func(t *testing.T) {
		b := New(nil, "guild-1", time.UTC, nil, nil)
		byName := assertCoreAndPermissions(t, b.commands())
		if _, ok := byName["open-source"]; ok {
			t.Fatal("unexpected /open-source command when github feed is nil")
		}
		if _, ok := byName["discover"]; ok {
			t.Fatal("unexpected /discover command when directory is nil")
		}
	})

	t.Run("open-source enabled separately", func(t *testing.T) {
		b := New(nil, "guild-1", time.UTC, &githubfeed.Feed{}, nil)
		byName := assertCoreAndPermissions(t, b.commands())
		if _, ok := byName["discover"]; ok {
			t.Fatal("unexpected /discover command when directory is nil")
		}
		osCmd, ok := byName["open-source"]
		if !ok {
			t.Fatal("expected /open-source command when github feed is configured")
		}
		got := subcommandOptionNames(osCmd)
		want := map[string][]string{
			"projects": nil,
			"issues":   nil,
			"pulls":    nil,
			"release":  {"repository"},
		}
		if len(got) != len(want) {
			t.Fatalf("/open-source subcommands = %v, want %v", got, want)
		}
		for subName, wantOpts := range want {
			gotOpts, exists := got[subName]
			if !exists || !slices.Equal(gotOpts, wantOpts) {
				t.Fatalf("/open-source %s options = %v, want %v", subName, gotOpts, wantOpts)
			}
		}
	})

	t.Run("discover enabled separately", func(t *testing.T) {
		b := New(nil, "guild-1", time.UTC, nil, &directory.Directory{})
		byName := assertCoreAndPermissions(t, b.commands())
		if _, ok := byName["open-source"]; ok {
			t.Fatal("unexpected /open-source command when github feed is nil")
		}
		discCmd, ok := byName["discover"]
		if !ok {
			t.Fatal("expected /discover command when directory is configured")
		}
		got := subcommandOptionNames(discCmd)
		want := map[string][]string{
			"projects":     {"topic"},
			"learning":     {"topic"},
			"competitions": {"topic"},
		}
		if len(got) != len(want) {
			t.Fatalf("/discover subcommands = %v, want %v", got, want)
		}
		for subName, wantOpts := range want {
			gotOpts, exists := got[subName]
			if !exists || !slices.Equal(gotOpts, wantOpts) {
				t.Fatalf("/discover %s options = %v, want %v", subName, gotOpts, wantOpts)
			}
		}
	})
}

func TestCompetitionLeaderboardZeroAndUnscoredTeams(t *testing.T) {
	ctx := t.Context()
	store, err := events.Open(ctx, filepath.Join(t.TempDir(), "teams.db"), "1")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	start := now.Add(time.Hour)
	eventID, err := store.Create(ctx, events.Event{
		Title:    "Autumn Cup",
		Starts:   start,
		Capacity: 5,
		Kind:     events.Competition,
	}, now)
	if err != nil {
		t.Fatal(err)
	}

	positiveID, err := store.RegisterTeam(ctx, eventID, "101", "Alpha", now)
	if err != nil {
		t.Fatal(err)
	}
	zeroID, err := store.RegisterTeam(ctx, eventID, "102", "Beta", now)
	if err != nil {
		t.Fatal(err)
	}
	unscoredID, err := store.RegisterTeam(ctx, eventID, "103", "Gamma", now)
	if err != nil {
		t.Fatal(err)
	}

	if err := store.RecordScore(ctx, eventID, positiveID, 42, start); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordScore(ctx, eventID, zeroID, 0, start); err != nil {
		t.Fatal(err)
	}

	b := Bot{store: store}
	i := &discordgo.Interaction{
		Type:   discordgo.InteractionApplicationCommand,
		Member: &discordgo.Member{User: &discordgo.User{ID: "200"}},
		Data: discordgo.ApplicationCommandInteractionData{
			Name: "competition",
			Options: []*discordgo.ApplicationCommandInteractionDataOption{
				{
					Name: "leaderboard",
					Type: discordgo.ApplicationCommandOptionSubCommand,
					Options: []*discordgo.ApplicationCommandInteractionDataOption{
						{Name: "id", Type: discordgo.ApplicationCommandOptionInteger, Value: float64(eventID)},
					},
				},
			},
		},
	}

	reply, err := b.command(ctx, i)
	if err != nil {
		t.Fatalf("leaderboard command failed: %v", err)
	}

	lines := strings.Split(reply, "\n")
	if len(lines) != 4 {
		t.Fatalf("expected header + 3 team lines, got %d lines:\n%s", len(lines), reply)
	}

	wantLines := []string{
		"Competition #1 · page 1",
		"Team #" + strconv.FormatInt(positiveID, 10) + " · Alpha · Rank 1 · 42 points",
		"Team #" + strconv.FormatInt(zeroID, 10) + " · Beta · Rank 2 · 0 points",
		"Team #" + strconv.FormatInt(unscoredID, 10) + " · Gamma · Awaiting score",
	}
	for idx, want := range wantLines {
		if lines[idx] != want {
			t.Errorf("line %d = %q, want %q", idx, lines[idx], want)
		}
	}
	// Unscored team must not be given a numeric rank or points label.
	if strings.Contains(lines[3], "Rank ") || strings.Contains(lines[3], "points") {
		t.Errorf("unscored team line unexpectedly showed a rank or points: %q", lines[3])
	}
}

func TestOpportunitiesCommandFiltersDeadlinesAndStaleNotice(t *testing.T) {
	cat, err := opportunities.Decode(strings.NewReader(`
updated_at: "2026-12-01"
max_age_days: 10
internships:
  - title: "Linux Kernel Intern"
    organizer: "Example Lab"
    location: "Bengaluru"
    remote: true
    deadline: "2027-01-10"
    url: "https://example.org/kernel"
    tags: ["linux"]
  - title: "Rolling Research Role"
    organizer: "Example Lab"
    remote: true
    url: "https://example.org/rolling"
    tags: ["linux"]
  - title: "Past Role"
    deadline: "2026-11-01"
    url: "https://example.org/past"
    tags: ["linux"]
hackathons:
  - title: "Open Infra Hack"
    organizer: "SCOIFA Sample"
    location: "Online"
    remote: true
    deadline: "2027-02-01"
    url: "https://example.org/hack"
    tags: ["systems"]
`))
	if err != nil {
		t.Fatal(err)
	}
	b := Bot{
		opportunities: cat,
		now:           func() time.Time { return time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC) },
	}

	reply, err := b.command(t.Context(), &discordgo.Interaction{
		Type:   discordgo.InteractionApplicationCommand,
		Member: &discordgo.Member{User: &discordgo.User{ID: "1"}},
		Data: discordgo.ApplicationCommandInteractionData{
			Name: "opportunities",
			Options: []*discordgo.ApplicationCommandInteractionDataOption{{
				Name: "internships",
				Type: discordgo.ApplicationCommandOptionSubCommand,
				Options: []*discordgo.ApplicationCommandInteractionDataOption{
					{Name: "topic", Type: discordgo.ApplicationCommandOptionString, Value: "linux"},
					{Name: "remote", Type: discordgo.ApplicationCommandOptionBoolean, Value: true},
				},
			}},
		},
	})
	if err != nil {
		t.Fatalf("opportunities internships: %v", err)
	}
	for _, want := range []string{"may be stale", "Linux Kernel Intern", "Bengaluru (Remote)", "Deadline: 2027-01-10", "Rolling Research Role", "Deadline: unknown"} {
		if !strings.Contains(reply, want) {
			t.Fatalf("reply missing %q:\n%s", want, reply)
		}
	}
	if strings.Contains(reply, "Past Role") {
		t.Fatalf("expired listing appeared in reply:\n%s", reply)
	}
	if strings.Index(reply, "Linux Kernel Intern") > strings.Index(reply, "Rolling Research Role") {
		t.Fatalf("known deadline must sort before unknown deadline:\n%s", reply)
	}

	emptyReply, err := b.command(t.Context(), &discordgo.Interaction{
		Type:   discordgo.InteractionApplicationCommand,
		Member: &discordgo.Member{User: &discordgo.User{ID: "1"}},
		Data: discordgo.ApplicationCommandInteractionData{
			Name: "opportunities",
			Options: []*discordgo.ApplicationCommandInteractionDataOption{{
				Name: "hackathons",
				Type: discordgo.ApplicationCommandOptionSubCommand,
				Options: []*discordgo.ApplicationCommandInteractionDataOption{
					{Name: "topic", Type: discordgo.ApplicationCommandOptionString, Value: "nonexistent"},
				},
			}},
		},
	})
	if err != nil || !strings.Contains(emptyReply, "may be stale") {
		t.Fatalf("expected stale warning on empty result, got %q (%v)", emptyReply, err)
	}
}
