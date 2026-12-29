package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jcardarelli/bumped/internal/store"
	"github.com/spf13/cobra"
)

func newDeleteCmd(opts *rootOptions) *cobra.Command {
	var force bool
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:     "delete <id>",
		Short:   "Delete a restaurant",
		Args:    cobra.ExactArgs(1),
		PreRunE: opts.preRun,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parseIDArg(args[0])
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()

			if !force {
				restaurant, err := opts.store.Get(id)
				if errors.Is(err, store.ErrNotFound) {
					return fmt.Errorf("restaurant #%d not found", id)
				}
				if err != nil {
					return fmt.Errorf("loading restaurant: %w", err)
				}

				// In --json mode stdout must stay parseable, so the prompt and
				// other human chatter go to stderr instead.
				promptOut := out
				if jsonOutput {
					promptOut = cmd.ErrOrStderr()
				}
				fmt.Fprintf(promptOut, "Delete restaurant #%d (%s)? [y/N] ", id, restaurant.Name)
				reader := bufio.NewReader(cmd.InOrStdin())
				answer, readErr := reader.ReadString('\n')
				// EOF or a missing trailing newline still yields a usable answer;
				// any other input failure must not be mistaken for an answer.
				if readErr != nil && !errors.Is(readErr, io.EOF) {
					return fmt.Errorf("reading confirmation: %w", readErr)
				}
				switch strings.ToLower(strings.TrimSpace(answer)) {
				case "y", "yes":
				default:
					if jsonOutput {
						if err := writeJSON(out, map[string]any{"id": id, "deleted": false}); err != nil {
							return err
						}
						return nil
					}
					fmt.Fprintln(out, "Aborted.")
					return nil
				}
			}

			if err := opts.store.Delete(id); err != nil {
				if errors.Is(err, store.ErrNotFound) {
					return fmt.Errorf("restaurant #%d not found", id)
				}
				return fmt.Errorf("deleting restaurant: %w", err)
			}

			if jsonOutput {
				return writeJSON(out, map[string]any{"id": id, "deleted": true})
			}
			fmt.Fprintf(out, "Deleted restaurant #%d.\n", id)
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "skip the confirmation prompt")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "output as JSON")
	return cmd
}
