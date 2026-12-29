package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

func newUpdateCmd(opts *rootOptions) *cobra.Command {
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
		Use:     "update <id>",
		Short:   "Update fields on a restaurant",
		Long:    "Only the fields you pass are changed; everything else keeps its current value.",
		Args:    cobra.ExactArgs(1),
		PreRunE: opts.preRun,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parseIDArg(args[0])
			if err != nil {
				return err
			}

			flags := cmd.Flags()
			patch := restaurantPatch{}
			if flags.Changed("name") {
				value, err := requiredValue(name, "name")
				if err != nil {
					return err
				}
				patch.name = &value
			}
			if flags.Changed("stars") {
				value, err := validateStars(stars)
				if err != nil {
					return err
				}
				patch.stars = &value
			}
			if flags.Changed("address") {
				value, err := requiredValue(address, "address")
				if err != nil {
					return err
				}
				patch.address = &value
			}
			if flags.Changed("chef") {
				value, err := requiredValue(chef, "chef")
				if err != nil {
					return err
				}
				patch.chef = &value
			}
			if flags.Changed("state") {
				value := strings.TrimSpace(state)
				patch.state = &value
			}
			if flags.Changed("website") {
				value := strings.TrimSpace(website)
				patch.website = &value
			}
			if flags.Changed("info") {
				value := strings.TrimSpace(info)
				patch.info = &value
			}
			if flags.Changed("hours") {
				value := strings.TrimSpace(hours)
				patch.hours = &value
			}
			if flags.Changed("staff") {
				value := staff
				patch.staff = &value
			}
			if flags.Changed("photos") {
				value := photos
				patch.photos = &value
			}
			if flags.Changed("menus") {
				value := menus
				patch.menus = &value
			}

			if patch.isEmpty() {
				return errors.New("no fields to update: pass at least one field flag (for example --name or --stars)")
			}

			updated, err := opts.store.update(id, patch)
			if errors.Is(err, errNotFound) {
				return fmt.Errorf("restaurant #%d not found", id)
			}
			if err != nil {
				return fmt.Errorf("updating restaurant: %w", err)
			}

			out := cmd.OutOrStdout()
			if jsonOutput {
				return writeJSON(out, jsonReady(updated))
			}
			fmt.Fprintf(out, "Updated restaurant #%d (%s).\n", updated.ID, updated.Name)
			return nil
		},
	}

	flags := cmd.Flags()
	flags.StringVar(&name, "name", "", "new restaurant name")
	flags.IntVar(&stars, "stars", 0, "new star rating between 0 and 3")
	flags.StringVar(&address, "address", "", "new street address")
	flags.StringVar(&chef, "chef", "", "new chef name")
	flags.StringVar(&state, "state", "", "new state or region")
	flags.StringVar(&website, "website", "", "new website URL")
	flags.StringVar(&info, "info", "", "new free-form notes")
	flags.StringVar(&hours, "hours", "", "new opening hours")
	flags.StringSliceVar(&staff, "staff", nil, "comma-separated staff names")
	flags.StringSliceVar(&photos, "photos", nil, "comma-separated photo URLs")
	flags.StringSliceVar(&menus, "menus", nil, "comma-separated menu items")
	flags.BoolVar(&jsonOutput, "json", false, "output as JSON")
	return cmd
}
