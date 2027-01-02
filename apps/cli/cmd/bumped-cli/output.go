package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/jcardarelli/bumped/libs/store"
)

// jsonReady returns a copy safe for JSON output: nil lists become empty slices
// so script consumers never see null arrays.
func jsonReady(r store.Restaurant) store.Restaurant {
	if r.Staff == nil {
		r.Staff = []string{}
	}
	if r.Photos == nil {
		r.Photos = []string{}
	}
	if r.Menus == nil {
		r.Menus = []string{}
	}
	return r
}

func writeJSON(w io.Writer, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(data))
	return err
}

// writeRestaurantsTable renders the compact list view used by `list`.
func writeRestaurantsTable(w io.Writer, restaurants []store.Restaurant) error {
	tw := tabwriter.NewWriter(w, 0, 4, 3, ' ', 0)
	fmt.Fprintln(tw, "ID\tNAME\tSTARS\tSTATE\tCHEF")
	for _, r := range restaurants {
		fmt.Fprintf(tw, "%d\t%s\t%d\t%s\t%s\n", r.ID, r.Name, r.Stars, r.State, r.Chef)
	}
	return tw.Flush()
}

// writeGapsTable renders the gaps ranking used by `gaps`: one row per
// restaurant with its item count and last-collected time for the kind
// ("-" when nothing of that kind has been collected yet).
func writeGapsTable(w io.Writer, gaps []store.RestaurantGap) error {
	tw := tabwriter.NewWriter(w, 0, 4, 3, ' ', 0)
	fmt.Fprintln(tw, "ID\tNAME\tCOUNT\tLAST_COLLECTED")
	for _, g := range gaps {
		lastCollected := g.LastCollectedAt
		if lastCollected == "" {
			lastCollected = "-"
		}
		fmt.Fprintf(tw, "%d\t%s\t%d\t%s\n", g.RestaurantID, g.Name, g.Count, lastCollected)
	}
	return tw.Flush()
}

// writeRestaurantDetails renders the full key/value view used by `show`,
// `create`, and `update`.
func writeRestaurantDetails(w io.Writer, r store.Restaurant) error {
	lines := [][2]string{
		{"ID", strconv.Itoa(r.ID)},
		{"Name", r.Name},
		{"Stars", strconv.Itoa(r.Stars)},
		{"Address", r.Address},
		{"Chef", r.Chef},
		{"State", r.State},
		{"Website", r.Website},
		{"Info", r.Info},
		{"Hours", r.Hours},
		{"Staff", strings.Join(r.Staff, ", ")},
		{"Photos", strings.Join(r.Photos, ", ")},
		{"Menus", strings.Join(r.Menus, ", ")},
	}
	tw := tabwriter.NewWriter(w, 0, 4, 3, ' ', 0)
	for _, line := range lines {
		fmt.Fprintf(tw, "%s:\t%s\n", line[0], line[1])
	}
	return tw.Flush()
}
