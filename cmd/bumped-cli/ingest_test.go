package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jcardarelli/bumped/internal/store"
)

const sampleManifest = `{
  "photos": [
    {"url": "https://example.com/room.jpg", "caption": "The room"},
    {"url": "https://example.com/menu.jpg"}
  ],
  "reviews": [
    {"author": "Casey Kim", "rating": 4, "body": "Excellent.", "source_url": "https://review.example/r/1"}
  ],
  "metadata": {"parking": "lot after 6pm", "hours_note": "closed Mondays"}
}`

func writeManifest(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bundle.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("writing manifest: %v", err)
	}
	return path
}

func createRestaurant(t *testing.T, dbPath string) {
	t.Helper()
	_, err := runCLI(t, "", "--db", dbPath, "create", "--name", "Joe's Pizza", "--address", "123 Main St", "--chef", "Joe")
	if err != nil {
		t.Fatalf("creating restaurant: %v", err)
	}
}

func TestIngestCreatesThenConverges(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "bumped.db")
	createRestaurant(t, dbPath)
	manifest := writeManifest(t, sampleManifest)

	stdout, err := runCLI(t, "", "--db", dbPath, "ingest", "1", "--file", manifest)
	if err != nil {
		t.Fatalf("first ingest: %v", err)
	}
	for _, want := range []string{"photos 2 created / 0 existing", "reviews 1 created / 0 existing", "metadata 2 upserted"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("first ingest output missing %q:\n%s", want, stdout)
		}
	}

	// Re-running the same manifest must converge, not duplicate.
	stdout, err = runCLI(t, "", "--db", dbPath, "ingest", "1", "--file", manifest, "--json")
	if err != nil {
		t.Fatalf("second ingest: %v", err)
	}
	var summary store.IngestSummary
	if err := json.Unmarshal([]byte(stdout), &summary); err != nil {
		t.Fatalf("parsing --json summary %q: %v", stdout, err)
	}
	want := store.IngestSummary{PhotosExisting: 2, ReviewsExisting: 1, MetadataUpserts: 2}
	if summary != want {
		t.Errorf("second ingest summary = %+v, want %+v", summary, want)
	}

	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("reopening store: %v", err)
	}
	defer db.Close()
	photos, err := db.ListPhotos(1)
	if err != nil || len(photos) != 2 {
		t.Errorf("photos after convergence: %v (err %v)", photos, err)
	}
	reviews, err := db.ListReviews(1)
	if err != nil || len(reviews) != 1 {
		t.Errorf("reviews after convergence: %v (err %v)", reviews, err)
	}
	metadatas, err := db.ListMetadata(1)
	if err != nil || len(metadatas) != 2 {
		t.Errorf("metadata after convergence: %v (err %v)", metadatas, err)
	}
}

func TestIngestValidation(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "bumped.db")
	createRestaurant(t, dbPath)

	cases := map[string]string{
		"missing url":         `{"photos":[{"caption":"no url"}]}`,
		"bad url":             `{"photos":[{"url":"javascript:alert(1)"}]}`,
		"missing author":      `{"reviews":[{"body":"x"}]}`,
		"rating out of range": `{"reviews":[{"author":"A","body":"x","rating":9}]}`,
		"empty metadata key":  `{"metadata":{"":"orphan"}}`,
	}
	for name, manifest := range cases {
		path := writeManifest(t, manifest)
		_, err := runCLI(t, "", "--db", dbPath, "ingest", "1", "--file", path)
		if err == nil {
			t.Errorf("%s: expected error, got success", name)
		}
	}

	// Missing file, malformed JSON, missing --file flag, bad id.
	if _, err := runCLI(t, "", "--db", dbPath, "ingest", "1", "--file", filepath.Join(t.TempDir(), "absent.json")); err == nil {
		t.Error("missing manifest file: expected error")
	}
	if _, err := runCLI(t, "", "--db", dbPath, "ingest", "1"); err == nil {
		t.Error("missing --file: expected error")
	}
	if _, err := runCLI(t, "", "--db", dbPath, "ingest", "not-an-id", "--file", writeManifest(t, `{}`)); err == nil {
		t.Error("non-numeric id: expected error")
	}
	if _, err := runCLI(t, "", "--db", dbPath, "ingest", "99999", "--file", writeManifest(t, `{}`)); err == nil {
		t.Error("unknown restaurant: expected error")
	}
}
