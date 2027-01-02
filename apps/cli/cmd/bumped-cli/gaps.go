package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jcardarelli/bumped/libs/store"
	"github.com/spf13/cobra"
)

// Bounds for the optional --limit flag on the gaps command: they mirror the
// HTTP gaps endpoint (see listRestaurantGaps in the API server), which shares
// them with the search endpoint.
const (
	gapsLimitDefault = 20
	gapsLimitMax     = 100
)

func newGapsCmd(opts *rootOptions) *cobra.Command {
	var jsonOutput bool
	var kind string
	var limit int

	cmd := &cobra.Command{
		Use:     "gaps",
		Short:   "Rank restaurants by how little collected data of one kind they have",
		Long:    "List restaurants emptiest-first for one collected-data kind (photos, reviews, or metadata): fewest items, then stalest last-collected, then ID. This is the collection work queue: take the head of the list as the next target to fill.",
		Args:    cobra.NoArgs,
		PreRunE: opts.preRun,
		RunE: func(cmd *cobra.Command, args []string) error {
			if limit < 1 || limit > gapsLimitMax {
				return errors.New("limit must be an integer between 1 and 100")
			}

			gaps, err := opts.store.Gaps(strings.TrimSpace(kind), limit)
			if errors.Is(err, store.ErrUnknownKind) {
				return errors.New("kind must be one of photos, reviews, metadata")
			}
			if err != nil {
				return fmt.Errorf("listing restaurant gaps: %w", err)
			}
			if gaps == nil {
				gaps = []store.RestaurantGap{}
			}

			out := cmd.OutOrStdout()
			if jsonOutput {
				return writeJSON(out, gaps)
			}
			if len(gaps) == 0 {
				fmt.Fprintln(out, "No restaurants found.")
				return nil
			}
			return writeGapsTable(out, gaps)
		},
	}
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "output as JSON")
	cmd.Flags().StringVar(&kind, "kind", "", "collected-data kind to rank by: photos, reviews, or metadata")
	cmd.Flags().IntVar(&limit, "limit", gapsLimitDefault, "maximum number of restaurants to list (1-100)")
	_ = cmd.MarkFlagRequired("kind")
	return cmd
}
