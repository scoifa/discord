package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/scoifa/discord/internal/buildinfo"
	"github.com/scoifa/discord/internal/provision"
	"go.yaml.in/yaml/v3"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) {
		slog.Error("guildctl", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	const usage = "usage: guildctl {version|validate|plan|diff|apply|export} [flags]"
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(out, usage)
		return nil
	}
	if len(args) == 1 && (args[0] == "version" || args[0] == "--version") {
		return buildinfo.Write(out, "guildctl")
	}
	command := args[0]
	switch command {
	case "validate", "plan", "diff", "apply", "export":
	default:
		return fmt.Errorf("%s", usage)
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(out)
	config := flags.String("config", "", "YAML configuration (`file`)")
	guild := flags.String("guild", "", "explicit target Discord guild ID")
	statePath := flags.String("state", "", "private local state `file` (default .guild-state/GUILD.json)")
	approval := flags.String("approve", "", "approval digest from a reviewed plan")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments")
	}
	var cfg provision.Config
	if command != "export" {
		f, err := os.Open(*config)
		if err != nil {
			return fmt.Errorf("open --config: %w", err)
		}
		defer f.Close()
		cfg, err = provision.Decode(f)
		if err != nil {
			return fmt.Errorf("validate config: %w", err)
		}
	}
	if command == "validate" {
		_, err := fmt.Fprintln(out, "configuration valid")
		return err
	}
	if !provision.Snowflake(*guild) || (cfg.Guild != "" && cfg.Guild != *guild) {
		return fmt.Errorf("--guild must select the target guild and match any guild in the configuration")
	}
	if command == "apply" && *approval == "" {
		return fmt.Errorf("apply requires --approve from a reviewed plan")
	}
	token := os.Getenv("SCOIFA_PROVISION_TOKEN")
	if token == "" {
		return fmt.Errorf("SCOIFA_PROVISION_TOKEN must contain a provisioning bot token")
	}
	if token == os.Getenv("SCOIFA_BOT_TOKEN") {
		return fmt.Errorf("use separate provisioning and runtime applications")
	}
	api, err := provision.NewDiscord(token)
	if err != nil {
		return err
	}
	if command == "export" {
		live, err := api.Snapshot(ctx, *guild, cfg.Onboarding != nil)
		if err != nil {
			return err
		}
		cfg, err := provision.Export(*guild, live)
		if err != nil {
			return err
		}
		return yaml.NewEncoder(out).Encode(cfg)
	}
	if *statePath == "" {
		*statePath = filepath.Join(".guild-state", *guild+".json")
	}
	if command == "apply" {
		unlock, err := provision.Lock(*statePath)
		if err != nil {
			return err
		}
		defer unlock()
	}
	state, err := provision.LoadState(*statePath, *guild)
	if err != nil {
		return err
	}
	if command == "apply" {
		if err := provision.Apply(ctx, api, cfg, *guild, *approval, state, func(s provision.State) error {
			return provision.SaveState(*statePath, *guild, s)
		}); err != nil {
			return err
		}
		_, err := fmt.Fprintln(out, "configuration reconciled")
		return err
	}
	live, err := api.Snapshot(ctx, *guild, cfg.Onboarding != nil)
	if err != nil {
		return err
	}
	p, err := provision.MakePlan(cfg, *guild, state, live)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if command == "diff" {
		return encoder.Encode(p.Operations)
	}
	return encoder.Encode(p)
}
