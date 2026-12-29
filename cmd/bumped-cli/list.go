package main

import (
	"fmt"
	"strings"

	"github.com/jcardarelli/bumped/internal/store"
	"github.com/spf13/cobra"
)

func newListCmd(opts *rootOptions) *cobra.Command {
	var jsonOutput bool
	var state string

	cmd := &cobra.Command{
		Use:     "list",
		Short:   "List restaurants",
		Args:    cobra.NoArgs,
		PreRunE: opts.preRun,
		RunE: func(cmd *cobra.Command, args []string) error {
			restaurants, err := opts.store.List(strings.TrimSpace(state))
			if err != nil {
				return fmt.Errorf("listing restaurants: %w", err)
			}

			out := cmd.OutOrStdout()
			if jsonOutput {
				items := make([]store.Restaurant, 0, len(restaurants))
				for _, r := range restaurants {
					items = append(items, jsonReady(r))
				}
				return writeJSON(out, items)
			}
			if len(restaurants) == 0 {
				fmt.Fprintln(out, "No restaurants found.")
				return nil
			}
			return writeRestaurantsTable(out, restaurants)
		},
	}
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "output as JSON")
	cmd.Flags().StringVar(&state, "state", "", "only list restaurants in this state")
	return cmd
}
