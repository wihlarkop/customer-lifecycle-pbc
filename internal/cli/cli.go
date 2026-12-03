// Package cli composes the lifecycle workflow and exposes the local consumer.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/persistence/postgres"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

const usage = `Usage
  lifecycle migrate
  lifecycle demo
  lifecycle read -org <organization UUID>
  lifecycle audit -org <organization UUID>
  lifecycle audit -event <event UUID>

Use go run . followed by a command when running from source.
`

type request struct {
	command string
	orgID   uuid.UUID
	eventID uuid.UUID
}

func Run(ctx context.Context, args []string, out, diagnostics io.Writer, logger *slog.Logger) int {
	req, err := parseRequest(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(out, usage)
		return 0
	}
	if err != nil {
		fmt.Fprintln(diagnostics, err)
		fmt.Fprint(diagnostics, usage)
		return 2
	}

	cfg, err := loadConfig()
	if err == nil {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		err = runCommand(ctx, cfg, req, encoder, logger)
	}
	if err != nil {
		logger.Error("command failed", "command", req.command, "error", err)
		return 1
	}
	return 0
}

func parseRequest(args []string) (request, error) {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		return request{}, flag.ErrHelp
	}
	req := request{command: args[0]}
	flags := flag.NewFlagSet(req.command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var org, event string
	switch req.command {
	case "migrate", "demo":
	case "read":
		flags.StringVar(&org, "org", "", "canonical organization UUID")
	case "audit":
		flags.StringVar(&org, "org", "", "canonical organization UUID")
		flags.StringVar(&event, "event", "", "canonical event UUID")
	default:
		return request{}, errors.New("unknown command")
	}
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		return request{}, flag.ErrHelp
	} else if err != nil || flags.NArg() != 0 {
		return request{}, fmt.Errorf("invalid arguments for %s", req.command)
	}

	if req.command == "read" || req.command == "audit" {
		if (org == "") == (event == "") {
			return request{}, errors.New("specify an organization UUID or, for audit, an event UUID")
		}
		var err error
		if org != "" {
			req.orgID, err = uuid.Parse(org)
		} else {
			req.eventID, err = uuid.Parse(event)
		}
		if err != nil || (req.orgID == uuid.Nil && req.eventID == uuid.Nil) {
			return request{}, errors.New("invalid canonical UUID")
		}
	}
	return req, nil
}

func runCommand(ctx context.Context, cfg config, req request, encoder *json.Encoder, logger *slog.Logger) error {
	switch req.command {
	case "migrate":
		if err := postgres.Migrate(ctx, cfg.databaseURL); err != nil {
			return err
		}
		logger.Info("lifecycle migrations applied")
		return nil
	case "demo":
		report, err := runDemo(ctx, cfg, logger)
		if err != nil {
			return err
		}
		return encoder.Encode(report)
	}
	return inspect(ctx, cfg, req, encoder)
}

func inspect(ctx context.Context, cfg config, req request, encoder *json.Encoder) error {
	reader, err := postgres.OpenReader(ctx, cfg.databaseURL, cfg.scope)
	if err != nil {
		return err
	}
	defer closeReader(reader)

	if req.command == "read" {
		assessment, err := reader.Assessment(ctx, req.orgID)
		if errors.Is(err, ports.ErrNotFound) {
			return errors.New("no confirmed lifecycle assessment for this organization")
		}
		if err != nil {
			return err
		}
		return encoder.Encode(assessment)
	}
	audit, err := reader.Audit(ctx, req.eventID, req.orgID)
	if err != nil {
		return err
	}
	if audit == nil {
		audit = []ports.AuditEntry{}
	}
	return encoder.Encode(audit)
}

func closeReader(reader *postgres.Reader) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = reader.Close(ctx)
}
