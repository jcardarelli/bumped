package main

import (
	"fmt"
	"strings"

	"github.com/jcardarelli/bumped/internal/store"
	"github.com/spf13/cobra"
)

func newCreateCmd(opts *rootOptions) *cobra.Command {
	var (
		name       string
		stars      int
		address    string
		chef       string
		state      string
		website    string
		info       string
		hours      string
		staff      []string
		photos     []string
		menus      []string
		jsonOutput bool
	)

	cmd := &cobra.Command{
		Use:     "create",
		Short:   "Create a restaurant",
		Args:    cobra.NoArgs,
		PreRunE: opts.preRun,
		RunE: func(cmd *cobra.Command, args []string) error {
			cleanName, err := requiredValue(name, "name")
			if err != nil {
				return err
			}
			cleanAddress, err := requiredValue(address, "address")
			if err != nil {
				return err
			}
			cleanChef, err := requiredValue(chef, "chef")
			if err != nil {
				return err
			}
			if _, err := validateStars(stars); err != nil {
				return err
			}

			restaurant := store.Restaurant{
				Name:    cleanName,
				Stars:   stars,
				Address: cleanAddress,
				Chef:    cleanChef,
				State:   strings.TrimSpace(state),
				Website: strings.TrimSpace(website),
				Info:    strings.TrimSpace(info),
				Hours:   strings.TrimSpace(hours),
				Staff:   staff,
				Photos:  photos,
				Menus:   menus,
			}

			created, err := opts.store.Create(restaurant)
			if err != nil {
				return fmt.Errorf("creating restaurant: %w", err)
			}

			out := cmd.OutOrStdout()
			if jsonOutput {
				return writeJSON(out, jsonReady(created))
			}
			fmt.Fprintf(out, "Created restaurant #%d (%s).\n", created.ID, created.Name)
			return nil
		},
	}

	flags := cmd.Flags()
	flags.StringVar(&name, "name", "", "restaurant name (required)")
	flags.IntVar(&stars, "stars", 0, "star rating between 0 and 3")
	flags.StringVar(&address, "address", "", "street address (required)")
	flags.StringVar(&chef, "chef", "", "chef name (required)")
	flags.StringVar(&state, "state", "", "state or region")
	flags.StringVar(&website, "website", "", "website URL")
	flags.StringVar(&info, "info", "", "free-form notes")
	flags.StringVar(&hours, "hours", "", "opening hours")
	flags.StringSliceVar(&staff, "staff", nil, "comma-separated staff names")
	flags.StringSliceVar(&photos, "photos", nil, "comma-separated photo URLs")
	flags.StringSliceVar(&menus, "menus", nil, "comma-separated menu items")
	flags.BoolVar(&jsonOutput, "json", false, "output as JSON")
	return cmd
}
