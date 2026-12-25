package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/bwmarrin/discordgo"
	"github.com/scoifa/discord/internal/bot"
	"github.com/scoifa/discord/internal/buildinfo"
	"github.com/scoifa/discord/internal/computestatus"
	"github.com/scoifa/discord/internal/directory"
	"github.com/scoifa/discord/internal/events"
	"github.com/scoifa/discord/internal/githubfeed"
	"github.com/scoifa/discord/internal/opportunities"
	"github.com/scoifa/discord/internal/provision"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := execute(ctx, os.Args[1:], os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) {
		slog.Error("bot stopped", "error", err)
		os.Exit(1)
	}
}

func execute(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 1 && (args[0] == "version" || args[0] == "--version") {
		return buildinfo.Write(out, "scoifa-bot")
	}
	flags := flag.NewFlagSet("scoifa-bot", flag.ContinueOnError)
	flags.SetOutput(out)
	guild := flags.String("guild", "", "Discord guild ID")
	path := flags.String("database", "community.db", "private SQLite database path")
	timezone := flags.String("timezone", "Asia/Kolkata", "IANA timezone for event creation")
	githubOrg := flags.String("github-org", "", "optional public GitHub organization for discovery")
	community := flags.String("community", "", "optional YAML community directory")
	oppsPath := flags.String("opportunities", "", "optional YAML reviewed internships and hackathons catalog")
	computeURL := flags.String("compute-url", "", "optional approved compute HTTPS origin")
	computeToken := flags.String("compute-token-file", "", "private reader-scoped compute credential file")
	computeCA := flags.String("compute-ca", "", "optional compute CA certificate file")
	register := flags.Bool("register-commands", false, "explicitly register slash commands in the selected guild and exit")
	version := flags.Bool("version", false, "print offline build information and exit")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments")
	}
	if *version {
		return buildinfo.Write(out, "scoifa-bot")
	}
	return run(ctx, *guild, *path, *timezone, *githubOrg, *community, *oppsPath, *register, computeConfig{*computeURL, *computeToken, *computeCA})
}

type computeConfig struct{ origin, tokenFile, caFile string }

func (config computeConfig) source() (bot.ComputeStatus, error) {
	if config.origin == "" && config.tokenFile == "" && config.caFile == "" {
		return nil, nil
	}
	if config.origin == "" || config.tokenFile == "" {
		return nil, fmt.Errorf("compute status requires both --compute-url and --compute-token-file")
	}
	return computestatus.New(config.origin, config.tokenFile, config.caFile)
}

func run(ctx context.Context, guild, path, timezone, githubOrg, community, oppsPath string, register bool, compute computeConfig) error {
	if !provision.Snowflake(guild) {
		return fmt.Errorf("select a guild with --guild")
	}
	source, err := compute.source()
	if err != nil {
		return err
	}
	token := os.Getenv("SCOIFA_BOT_TOKEN")
	if path := os.Getenv("SCOIFA_BOT_TOKEN_FILE"); path != "" {
		if token != "" {
			return fmt.Errorf("select only one runtime token source")
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("could not read the runtime bot token file")
		}
		token = strings.TrimSpace(string(b))
	}
	if token == "" || token == os.Getenv("SCOIFA_PROVISION_TOKEN") {
		return fmt.Errorf("set SCOIFA_BOT_TOKEN to the dedicated runtime bot token")
	}
	zone, err := time.LoadLocation(timezone)
	if err != nil {
		return err
	}
	s, err := discordgo.New("Bot " + token)
	if err != nil {
		return err
	}
	s.Client.Timeout = 10 * time.Second
	s.MaxRestRetries = 0
	s.ShouldRetryOnRateLimit = false
	s.Identify.Intents = discordgo.IntentsGuilds
	var feed *githubfeed.Feed
	if githubOrg != "" {
		feed, err = githubfeed.New(githubOrg)
		if err != nil {
			return err
		}
	}
	var dir *directory.Directory
	if community != "" {
		f, err := os.Open(community)
		if err != nil {
			return err
		}
		dir, err = directory.Decode(f)
		f.Close()
		if err != nil {
			return err
		}
	}
	var opps *opportunities.Catalog
	if oppsPath != "" {
		f, err := os.Open(oppsPath)
		if err != nil {
			return err
		}
		opps, err = opportunities.Decode(f)
		f.Close()
		if err != nil {
			return err
		}
	}
	if register {
		call, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if err := bot.New(nil, guild, zone, feed, dir, bot.WithComputeStatus(source)).WithOpportunities(opps).Register(call, s); err != nil {
			return fmt.Errorf("failed to register slash commands in the selected guild")
		}
		slog.Info("guild slash commands registered", "guild", guild)
		return nil
	}
	syscall.Umask(0077)
	store, err := events.Open(ctx, path, guild)
	if err != nil {
		return err
	}
	defer store.Close()
	service := bot.New(store, guild, zone, feed, dir, bot.WithComputeStatus(source)).WithOpportunities(opps)
	s.AddHandler(func(session *discordgo.Session, interaction *discordgo.InteractionCreate) {
		service.Handle(ctx, session, interaction)
	})
	if err := s.Open(); err != nil {
		return fmt.Errorf("could not open the Discord gateway")
	}
	defer s.Close()
	defer service.Stop()
	slog.Info("community bot running", "guild", guild, "timezone", zone.String())
	service.Reminders(ctx, s)
	return nil
}
