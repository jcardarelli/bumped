package main

import (
	"errors"
	"fmt"

	"github.com/jcardarelli/bumped/internal/store"
	"github.com/spf13/cobra"
)

func newShowCmd(opts *rootOptions) *cobra.Command {
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:     "show <id>",
		Short:   "Show full details for one restaurant",
		Args:    cobra.ExactArgs(1),
		PreRunE: opts.preRun,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parseIDArg(args[0])
			if err != nil {
				return err
			}

			restaurant, err := opts.store.Get(id)
			if errors.Is(err, store.ErrNotFound) {
				return fmt.Errorf("restaurant #%d not found", id)
			}
			if err != nil {
				return fmt.Errorf("loading restaurant: %w", err)
			}

			out := cmd.OutOrStdout()
			if jsonOutput {
				return writeJSON(out, jsonReady(restaurant))
			}
			return writeRestaurantDetails(out, restaurant)
		},
	}
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "output as JSON")
	return cmd
}
