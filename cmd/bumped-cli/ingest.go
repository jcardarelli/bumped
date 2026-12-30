package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/jcardarelli/bumped/internal/media"
	"github.com/jcardarelli/bumped/internal/store"
	"github.com/spf13/cobra"
)

// The manifest shapes mirror the HTTP bundle endpoint (POST
// /api/v1/restaurant/{id}/collected-data) so one collected-data document
// works against either surface.
type manifestPhoto struct {
	URL     string `json:"url"`
	Caption string `json:"caption"`
	Source  string `json:"source"`
}

type manifestReview struct {
	Author    string `json:"author"`
	Rating    int    `json:"rating"`
	Body      string `json:"body"`
	SourceURL string `json:"source_url"`
}

type ingestManifest struct {
	Photos   []manifestPhoto   `json:"photos"`
	Reviews  []manifestReview  `json:"reviews"`
	Metadata map[string]string `json:"metadata"`
}

// buildBundle validates a manifest with the same rules as the bundle
// endpoint — literal-required checks after trimming every string, URL checks
// via media.CheckURL, ratings bounded 0–5 — and converts it into store
// inputs. Error messages name the offending item index like the handler's.
func buildBundle(m ingestManifest) (store.CollectedDataBundle, error) {
	bundle := store.CollectedDataBundle{Metadata: make(map[string]string, len(m.Metadata))}

	for i, p := range m.Photos {
		p.URL = strings.TrimSpace(p.URL)
		p.Caption = strings.TrimSpace(p.Caption)
		p.Source = strings.TrimSpace(p.Source)
		if p.URL == "" {
			return bundle, fmt.Errorf("photos[%d]: url is required", i)
		}
		if err := media.CheckURL(p.URL); err != nil {
			return bundle, fmt.Errorf("photos[%d]: %w", i, err)
		}
		bundle.Photos = append(bundle.Photos, store.BundlePhoto{URL: p.URL, Caption: p.Caption, Source: p.Source})
	}

	for i, r := range m.Reviews {
		r.Author = strings.TrimSpace(r.Author)
		r.Body = strings.TrimSpace(r.Body)
		r.SourceURL = strings.TrimSpace(r.SourceURL)
		if r.Author == "" {
			return bundle, fmt.Errorf("reviews[%d]: author is required", i)
		}
		if r.Body == "" {
			return bundle, fmt.Errorf("reviews[%d]: body is required", i)
		}
		if r.Rating < 0 || r.Rating > 5 {
			return bundle, fmt.Errorf("reviews[%d]: rating must be between 0 and 5", i)
		}
		if r.SourceURL != "" {
			if err := media.CheckURL(r.SourceURL); err != nil {
				return bundle, fmt.Errorf("reviews[%d]: %w", i, err)
			}
		}
		bundle.Reviews = append(bundle.Reviews, store.BundleReview{
			Author: r.Author, Rating: r.Rating, Body: r.Body, SourceURL: r.SourceURL,
		})
	}

	for key, value := range m.Metadata {
		key = strings.TrimSpace(key)
		if key == "" {
			return bundle, errors.New("metadata keys must not be empty")
		}
		bundle.Metadata[key] = strings.TrimSpace(value)
	}

	return bundle, nil
}

func newIngestCmd(opts *rootOptions) *cobra.Command {
	var (
		file       string
		jsonOutput bool
	)

	cmd := &cobra.Command{
		Use:   "ingest <id>",
		Short: "Ingest a collected-data bundle for a restaurant",
		Long: `Ingest a JSON manifest mixing photos, reviews, and metadata key/value pairs for one restaurant, applied in a single transaction. Ingestion is idempotent per source (photos on URL, reviews on source URL plus author, metadata on key), so re-running the same manifest converges instead of duplicating rows.

The manifest format mirrors POST /api/v1/restaurant/{id}/collected-data. Note: unlike the server endpoint, the CLI does not download stored copies of URL-only photos; those photos keep redirecting to their source URLs until the server fetches them.`,
		Args:    cobra.ExactArgs(1),
		PreRunE: opts.preRun,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parseIDArg(args[0])
			if err != nil {
				return err
			}
			// The store does not enforce the foreign key (SQLite leaves it
			// off by default), so mirror the endpoint's existence check
			// rather than orphaning rows under a missing restaurant.
			if _, err := opts.store.Get(id); err != nil {
				if errors.Is(err, store.ErrNotFound) {
					return fmt.Errorf("restaurant #%d not found", id)
				}
				return fmt.Errorf("checking restaurant: %w", err)
			}
			if strings.TrimSpace(file) == "" {
				return errors.New("pass --file with the manifest path")
			}

			data, err := os.ReadFile(file)
			if err != nil {
				return fmt.Errorf("reading manifest %q: %w", file, err)
			}
			var manifest ingestManifest
			if err := json.Unmarshal(data, &manifest); err != nil {
				return fmt.Errorf("parsing manifest %q: %w", file, err)
			}

			bundle, err := buildBundle(manifest)
			if err != nil {
				return err
			}

			summary, _, err := opts.store.IngestCollectedData(id, bundle)
			if err != nil {
				return fmt.Errorf("ingesting bundle: %w", err)
			}

			out := cmd.OutOrStdout()
			if jsonOutput {
				return writeJSON(out, summary)
			}
			fmt.Fprintf(out, "Restaurant #%d: photos %d created / %d existing; reviews %d created / %d existing; metadata %d upserted.\n",
				id, summary.PhotosCreated, summary.PhotosExisting,
				summary.ReviewsCreated, summary.ReviewsExisting, summary.MetadataUpserts)
			return nil
		},
	}

	flags := cmd.Flags()
	flags.StringVar(&file, "file", "", "path to the bundle manifest JSON (required)")
	flags.BoolVar(&jsonOutput, "json", false, "output as JSON")
	return cmd
}
