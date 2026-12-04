// Package cli composes the lifecycle workflow and exposes the local consumer.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/persistence/postgres"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

type request struct {
	command string
	orgID   uuid.UUID
	eventID uuid.UUID
}

func Run(ctx context.Context, args []string, out, diagnostics io.Writer, logger *slog.Logger) int {
	exitCode := 2
	root := newRootCommand(func(cmd *cobra.Command, req request) error {
		exitCode = 1
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		encoder := json.NewEncoder(cmd.OutOrStdout())
		encoder.SetIndent("", "  ")
		req.command = cmd.Name()
		return runCommand(cmd.Context(), cfg, req, encoder, logger)
	})
	root.SetArgs(append([]string{}, args...))
	root.SetOut(out)
	root.SetErr(diagnostics)
	cmd, err := root.ExecuteContextC(ctx)
	if err != nil {
		if exitCode == 2 {
			fmt.Fprintf(diagnostics, "Error: %v\nRun %q for usage.\n", err, cmd.CommandPath()+" --help")
		} else {
			logger.Error("command failed", "command", cmd.Name(), "error", err)
		}
		return exitCode
	}
	return 0
}

func newRootCommand(run func(*cobra.Command, request) error) *cobra.Command {
	root := &cobra.Command{
		Use:           "lifecycle",
		Short:         "Run or inspect the customer lifecycle fixture workflow",
		Args:          cobra.NoArgs,
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE:          func(cmd *cobra.Command, args []string) error { return cmd.Help() },
	}
	root.CompletionOptions.DisableDefaultCmd = true

	runWithoutSelector := func(cmd *cobra.Command, args []string) error { return run(cmd, request{}) }
	migrate := &cobra.Command{
		Use:   "migrate",
		Short: "Apply PostgreSQL schema migrations",
		Args:  cobra.NoArgs,
		RunE:  runWithoutSelector,
	}
	demo := &cobra.Command{
		Use:   "demo",
		Short: "Run the fixture reconciliation and duplicate delivery",
		Args:  cobra.NoArgs,
		RunE:  runWithoutSelector,
	}

	var readOrg string
	read := &cobra.Command{
		Use:   "read --org UUID",
		Short: "Read the confirmed lifecycle assessment for an organization",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			orgID, err := parseUUID(readOrg, "--org")
			if err != nil {
				return err
			}
			return run(cmd, request{orgID: orgID})
		},
	}
	read.Flags().StringVar(&readOrg, "org", "", "canonical organization UUID")
	_ = read.MarkFlagRequired("org")

	var auditOrg, auditEvent string
	audit := &cobra.Command{
		Use:   "audit (--org UUID | --event UUID)",
		Short: "Read audit entries for an organization or event",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var req request
			var err error
			if cmd.Flags().Changed("org") {
				req.orgID, err = parseUUID(auditOrg, "--org")
			} else {
				req.eventID, err = parseUUID(auditEvent, "--event")
			}
			if err != nil {
				return err
			}
			return run(cmd, req)
		},
	}
	audit.Flags().StringVar(&auditOrg, "org", "", "canonical organization UUID")
	audit.Flags().StringVar(&auditEvent, "event", "", "canonical event UUID")
	audit.MarkFlagsOneRequired("org", "event")
	audit.MarkFlagsMutuallyExclusive("org", "event")

	root.AddCommand(migrate, demo, read, audit)
	return root
}

func parseUUID(value, flagName string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, fmt.Errorf("%s must be a valid nonzero UUID", flagName)
	}
	return id, nil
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
