package bot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/scoifa/discord/internal/events"
	"github.com/scoifa/discord/internal/githubfeed"
)

func sub(name, description string, options ...*discordgo.ApplicationCommandOption) *discordgo.ApplicationCommandOption {
	return &discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionSubCommand, Name: name, Description: description, Options: options}
}

func option(kind discordgo.ApplicationCommandOptionType, name, description string, required bool) *discordgo.ApplicationCommandOption {
	return &discordgo.ApplicationCommandOption{Type: kind, Name: name, Description: description, Required: required}
}

func (b *Bot) commands() []*discordgo.ApplicationCommand {
	const number = discordgo.ApplicationCommandOptionInteger
	const text = discordgo.ApplicationCommandOptionString
	const boolean = discordgo.ApplicationCommandOptionBoolean
	event := option(number, "id", "Event ID listed by /event upcoming", true)
	admin := int64(discordgo.PermissionManageEvents)
	out := []*discordgo.ApplicationCommand{
		{Name: "event", Description: "Find and join student workshops and events", Options: []*discordgo.ApplicationCommandOption{
			sub("upcoming", "List upcoming events"),
			sub("join", "Reserve a seat or join the waitlist", event),
			sub("leave", "Release your seat or leave the waitlist", event),
			sub("status", "Check your registration status", event),
			sub("reminder", "Choose whether to receive a DM before this event", event,
				option(boolean, "enable", "Send one reminder if your seat is confirmed", true)),
			sub("feedback", "Rate an event privately after it starts", event,
				option(number, "rating", "A number from 1 to 5", true)),
		}},
		{Name: "event-admin", Description: "Organize student events", DefaultMemberPermissions: &admin, Options: []*discordgo.ApplicationCommandOption{
			sub("create", "Create an event in the SCOIFA calendar",
				option(text, "title", "Event name (up to 100 characters)", true),
				option(text, "starts", "Local date and time (YYYY-MM-DD HH:MM) or RFC3339 with offset", true),
				option(number, "capacity", "Number of seats or team places available", true),
				option(text, "description", "Short description (up to 250 characters)", false),
				option(boolean, "competition", "Use team registration and a leaderboard for this event", false)),
			sub("cancel", "Cancel an upcoming event", event),
			sub("feedback", "View aggregate feedback for an event", event),
		}},
		{Name: "competition", Description: "Browse, register for and follow student competitions", Options: []*discordgo.ApplicationCommandOption{
			sub("upcoming", "List upcoming competitions"),
			sub("register", "Register or rename your team as captain", event,
				option(text, "team", "Your public team name (up to 60 characters)", true)),
			sub("withdraw", "Withdraw your team before the competition starts", event),
			sub("leaderboard", "View team IDs and ranked results", event,
				option(number, "page", "Page number, starting at 1", false)),
		}},
		{Name: "competition-admin", Description: "Record competition results", DefaultMemberPermissions: &admin, Options: []*discordgo.ApplicationCommandOption{
			sub("score", "Set or correct a team's score after the competition starts", event,
				option(number, "team", "Team ID from /competition leaderboard", true),
				option(number, "points", "A score from 0 to 1,000,000", true)),
		}},
		{Name: "privacy", Description: "Manage your personal data in the community bot", Options: []*discordgo.ApplicationCommandOption{
			sub("delete", "Delete your registrations, teams, reminders and ratings",
				option(boolean, "confirm", "Confirm deletion and release of reserved seats or teams", true)),
		}},
	}
	if b.compute != nil {
		out = append(out, &discordgo.ApplicationCommand{Name: "compute", Description: "View experimental volunteer compute availability", Options: []*discordgo.ApplicationCommandOption{
			sub("status", "Read aggregate compute counts and their observation time"),
		}})
	}
	if b.github != nil {
		out = append(out, &discordgo.ApplicationCommand{Name: "open-source", Description: "Explore public GitHub projects and contribution opportunities", Options: []*discordgo.ApplicationCommandOption{
			sub("projects", "Browse projects from the community organization"),
			sub("issues", "Find issues labeled good first issue"),
			sub("pulls", "Find active pull requests"),
			sub("release", "Find the latest published release", option(text, "repository", "Repository name in the community organization", true)),
		}})
	}
	if b.directory != nil {
		topic := option(text, "topic", "Optional keyword, topic or required skill", false)
		out = append(out, &discordgo.ApplicationCommand{Name: "discover", Description: "Find projects, learning paths and competitions", Options: []*discordgo.ApplicationCommandOption{
			sub("projects", "Find projects, collaborators and mentorship resources", topic),
			sub("learning", "Find resources and pathways by topic", topic),
			sub("competitions", "Find competitions and recreational opportunities", topic),
		}})
	}
	if b.opportunities != nil {
		topic := option(text, "topic", "Optional keyword, skill or organizer", false)
		location := option(text, "location", "Optional city, region or 'remote'", false)
		remote := option(boolean, "remote", "Show only remote-friendly listings", false)
		out = append(out, &discordgo.ApplicationCommand{Name: "opportunities", Description: "Find reviewed student internships and hackathons", Options: []*discordgo.ApplicationCommandOption{
			sub("internships", "Browse upcoming student internships", topic, location, remote),
			sub("hackathons", "Browse upcoming student hackathons", topic, location, remote),
		}})
	}
	return out
}

func (b *Bot) command(ctx context.Context, i *discordgo.Interaction) (string, error) {
	d := i.ApplicationCommandData()
	if len(d.Options) != 1 {
		return "Unknown command. Refresh your Discord command list.", nil
	}
	subcommand := d.Options[0]
	spec := commandOptions(b.commands(), d.Name, subcommand.Name)
	if spec == nil {
		return "Unknown command. Refresh your Discord command list.", nil
	}
	opts := make(map[string]*discordgo.ApplicationCommandInteractionDataOption)
	for _, o := range subcommand.Options {
		opts[o.Name] = o
	}
	for _, required := range *spec {
		if value := opts[required.Name]; (value == nil && required.Required) || (value != nil && value.Type != required.Type) {
			return "This command needs updated inputs. Refresh your Discord command list.", nil
		}
	}
	user := i.Member.User.ID
	now := time.Now()
	if b.now != nil {
		now = b.now()
	}
	if d.Name == "privacy" && subcommand.Name == "delete" {
		if !opts["confirm"].BoolValue() {
			return "Set confirm to true to delete your data.", nil
		}
		return "Your event registrations, teams, reminders and ratings were deleted.", b.store.DeleteUser(ctx, user, now)
	}
	var event int64
	if id := opts["id"]; id != nil {
		event = id.IntValue()
	}
	switch d.Name {
	case "compute":
		return b.compute.Status(ctx), nil
	case "discover":
		var topic string
		if o := opts["topic"]; o != nil {
			topic = o.StringValue()
		}
		items := b.directory.Search(subcommand.Name, topic)
		if len(items) == 0 {
			return "No entries match. Try a broader search.", nil
		}
		var lines []string
		for _, entry := range items {
			line := escapeDiscord(entry.Title)
			if entry.Note != "" {
				line += " · " + escapeDiscord(entry.Note)
			}
			line += "\n<" + entry.URL + ">"
			if len([]rune(strings.Join(append(lines, line), "\n\n"))) > 930 {
				break
			}
			lines = append(lines, line)
		}
		msg := strings.Join(lines, "\n\n")
		if len(lines) < len(items) {
			msg += fmt.Sprintf("\n\nShowing %d of %d. Search by topic to narrow the results.", len(lines), len(items))
		}
		return msg, nil
	case "opportunities":
		var topic, location string
		var remoteOnly bool
		if o := opts["topic"]; o != nil {
			topic = o.StringValue()
		}
		if o := opts["location"]; o != nil {
			location = o.StringValue()
		}
		if o := opts["remote"]; o != nil {
			remoteOnly = o.BoolValue()
		}
		res := b.opportunities.Search(subcommand.Name, topic, location, remoteOnly, now)
		var prefix string
		if res.Stale && res.StaleNote != "" {
			prefix = res.StaleNote + "\n\n"
		}
		if len(res.Entries) == 0 {
			if prefix != "" {
				return prefix + "No matching open listings were found in the current file.", nil
			}
			return "No open listings match those filters. Try clearing a filter or check back after the next organizer review.", nil
		}
		var lines []string
		for _, entry := range res.Entries {
			parts := []string{escapeDiscord(entry.Title)}
			if entry.Organizer != "" {
				parts = append(parts, escapeDiscord(entry.Organizer))
			}
			switch {
			case entry.Location != "" && entry.Remote:
				parts = append(parts, escapeDiscord(entry.Location)+" (Remote)")
			case entry.Location != "":
				parts = append(parts, escapeDiscord(entry.Location))
			case entry.Remote:
				parts = append(parts, "Remote")
			}
			if entry.Deadline != "" {
				parts = append(parts, "Deadline: "+entry.Deadline)
			} else {
				parts = append(parts, "Deadline: unknown")
			}
			line := strings.Join(parts, " · ") + "\n<" + entry.URL + ">"
			if len([]rune(prefix+strings.Join(append(lines, line), "\n\n"))) > 930 {
				break
			}
			lines = append(lines, line)
		}
		msg := prefix + strings.Join(lines, "\n\n")
		if len(lines) < len(res.Entries) {
			msg += fmt.Sprintf("\n\nShowing %d of %d. Add a topic or location filter to narrow results.", len(lines), len(res.Entries))
		}
		return msg, nil
	case "open-source":
		var repo string
		if o := opts["repository"]; o != nil {
			repo = o.StringValue()
		}
		items, err := b.github.Browse(ctx, subcommand.Name, repo)
		if err != nil {
			return "", err
		}
		if len(items) == 0 {
			return "No matching public GitHub results. Check the repository name or try another view.", nil
		}
		var lines []string
		for _, item := range items {
			lines = append(lines, escapeDiscord(item.Title)+"\n<"+item.URL+">")
		}
		return fitMessage(strings.Join(lines, "\n\n")), nil
	case "event":
		switch subcommand.Name {
		case "upcoming":
			return b.upcoming(ctx, now, events.Meetup)
		case "join":
			confirmed, err := b.store.Register(ctx, event, user, now)
			if confirmed {
				return "Your seat is confirmed.", err
			}
			return "This event is full. You are on the waitlist.", err
		case "status":
			return b.store.Status(ctx, event, user)
		case "leave":
			return "Your registration was withdrawn.", b.store.Withdraw(ctx, event, user, now)
		case "reminder":
			enabled := opts["enable"].BoolValue()
			err := b.store.SetReminder(ctx, event, user, enabled, now)
			if enabled {
				return "Reminder enabled. The bot will try to DM you within 30 minutes of the start if your seat is confirmed.", err
			}
			return "Reminder turned off.", err
		case "feedback":
			return "Your rating was saved.", b.store.Feedback(ctx, event, user, int(opts["rating"].IntValue()), now)
		}
	case "competition":
		switch subcommand.Name {
		case "upcoming":
			return b.upcoming(ctx, now, events.Competition)
		case "register":
			id, err := b.store.RegisterTeam(ctx, event, user, opts["team"].StringValue(), now)
			return fmt.Sprintf("Registered team #%d. Ask your teammates before including their names in a team name.", id), err
		case "withdraw":
			return "Your team was withdrawn.", b.store.WithdrawTeam(ctx, event, user, now)
		case "leaderboard":
			page := int64(1)
			if p := opts["page"]; p != nil {
				page = p.IntValue()
			}
			if page < 1 || page > 500 {
				return "Choose a page from 1 to 500.", nil
			}
			rows, err := b.store.Leaderboard(ctx, event, int(page))
			if err != nil {
				return "", err
			}
			if len(rows) == 0 {
				return "There are no teams to display on this page.", nil
			}
			lines := []string{fmt.Sprintf("Competition #%d · page %d", event, page)}
			for _, team := range rows {
				label := "Awaiting score"
				if team.Score != nil {
					label = fmt.Sprintf("Rank %d · %d points", team.Rank, *team.Score)
				}
				lines = append(lines, fmt.Sprintf("Team #%d · %s · %s", team.ID, escapeDiscord(team.Name), label))
			}
			return fitMessage(strings.Join(lines, "\n")), nil
		}
	case "competition-admin":
		if i.Member.Permissions&(discordgo.PermissionManageEvents|discordgo.PermissionAdministrator) == 0 {
			return "Managing results requires the Manage Events permission.", nil
		}
		points := opts["points"].IntValue()
		if points < 0 || points > 1_000_000 {
			return "Choose a score from 0 to 1,000,000.", nil
		}
		return "Competition score saved.", b.store.RecordScore(ctx, event, opts["team"].IntValue(), int(points), now)
	case "event-admin":
		if i.Member.Permissions&(discordgo.PermissionManageEvents|discordgo.PermissionAdministrator) == 0 {
			return "Managing events requires the Manage Events permission.", nil
		}
		switch subcommand.Name {
		case "create":
			title, when := opts["title"].StringValue(), opts["starts"].StringValue()
			capacity := opts["capacity"].IntValue()
			if capacity < 1 || capacity > 5000 || strings.TrimSpace(title) == "" || len([]rune(title)) > 100 {
				return "Supply a title of 1–100 characters and a capacity of 1–5,000.", nil
			}
			start, err := parseStart(when, b.zone)
			if err != nil || !start.After(now) {
				return fmt.Sprintf("Enter a future time as YYYY-MM-DD HH:MM (%s), or RFC3339 with an explicit offset.", b.zone), nil
			}
			var description string
			if o := opts["description"]; o != nil {
				description = o.StringValue()
				if len([]rune(description)) > 250 {
					return "Keep the description to 250 characters.", nil
				}
			}
			kind := events.Meetup
			if o := opts["competition"]; o != nil && o.BoolValue() {
				kind = events.Competition
			}
			id, err := b.store.Create(ctx, events.Event{Kind: kind, Title: title, Starts: start, Capacity: int(capacity), Description: description}, now)
			return fmt.Sprintf("Event #%d created for <t:%d:f>.", id, start.Unix()), err
		case "cancel":
			return "Event cancelled. It will be marked cancelled for registrants and removed from upcoming events.", b.store.Cancel(ctx, event, now)
		case "feedback":
			count, mean, err := b.store.FeedbackSummary(ctx, event)
			if count == 0 {
				return "This event has no ratings.", err
			}
			return fmt.Sprintf("%d rating(s), %.1f / 5.", count, mean), err
		}
	}
	return "Unknown command. Refresh your Discord command list.", nil
}

func (b *Bot) upcoming(ctx context.Context, now time.Time, kind events.Kind) (string, error) {
	list, err := b.store.Upcoming(ctx, now, kind)
	if err != nil {
		return "", err
	}
	if len(list) == 0 {
		if kind == events.Competition {
			return "There are no upcoming competitions.", nil
		}
		return "There are no upcoming events.", nil
	}
	var lines []string
	for _, e := range list {
		size := fmt.Sprintf("%d/%d seats · %d waiting", e.Registered, e.Capacity, e.Waiting)
		if kind == events.Competition {
			size = fmt.Sprintf("%d/%d teams", e.Registered, e.Capacity)
		}
		line := fmt.Sprintf("#%d · %s · <t:%d:f> · %s", e.ID, escapeDiscord(e.Title), e.Starts.Unix(), size)
		if e.Description != "" {
			line += "\n" + escapeDiscord(e.Description)
		}
		lines = append(lines, line)
	}
	return fitMessage(strings.Join(lines, "\n\n")), nil
}

func commandOptions(cmds []*discordgo.ApplicationCommand, name, sub string) *[]*discordgo.ApplicationCommandOption {
	for _, cmd := range cmds {
		if cmd.Name == name {
			for _, option := range cmd.Options {
				if option.Name == sub {
					return &option.Options
				}
			}
		}
	}
	return nil
}

func escapeDiscord(s string) string {
	return strings.NewReplacer("\n", " ", "\r", " ", "\x60", "\\\x60", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]", "<", "\\<", ">", "\\>", "~", "\\~", "|", "\\|").Replace(s)
}

func userError(err error) bool {
	return errors.Is(err, events.ErrEvent) || errors.Is(err, events.ErrClosed) ||
		errors.Is(err, events.ErrUnregistered) || errors.Is(err, events.ErrFeedback) ||
		errors.Is(err, events.ErrReminder) || errors.Is(err, events.ErrTeamCapacity) || errors.Is(err, events.ErrTeamName) ||
		errors.Is(err, events.ErrTeam) || errors.Is(err, events.ErrScore) || errors.Is(err, githubfeed.ErrBusy) || errors.Is(err, githubfeed.ErrRepo)
}

func parseStart(s string, zone *time.Location) (time.Time, error) {
	const layout = "2006-01-02 15:04"
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	t, err := time.ParseInLocation(layout, s, zone)
	if err != nil || t.Format(layout) != s {
		return time.Time{}, fmt.Errorf("invalid local date or time")
	}
	// On fall-back days the same wall time can occur twice. Require an explicit
	// offset in that case so attendees all see the intended instant.
	_, offset := t.Zone()
	for _, near := range []time.Time{t.Add(-24 * time.Hour), t.Add(24 * time.Hour)} {
		_, other := near.Zone()
		if other != offset && t.Add(time.Duration(offset-other)*time.Second).In(zone).Format(layout) == s {
			return time.Time{}, fmt.Errorf("ambiguous local time")
		}
	}
	return t, nil
}

func fitMessage(s string) string {
	rs := []rune(s)
	if len(rs) > 950 { // A rune can occupy two UTF-16 code units.
		return string(rs[:950]) + "…"
	}
	return s
}
