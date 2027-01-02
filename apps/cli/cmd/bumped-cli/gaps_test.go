package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jcardarelli/bumped/libs/store"
)

// seedGapsDB creates three restaurants in a fresh database: one with no
// reviews, one with a review, and one with two reviews, so the reviews
// gaps ranking is fully determined by count alone.
func seedGapsDB(t *testing.T) (string, store.Restaurant, store.Restaurant, store.Restaurant) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "cli.db")

	s, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("opening seed database: %v", err)
	}
	defer func() { _ = s.Close() }()

	mk := func(name string, reviews int) store.Restaurant {
		r, err := s.Create(store.Restaurant{Name: name, Stars: 1, Address: "1 St", Chef: "Chef", State: "NY"})
		if err != nil {
			t.Fatalf("creating %q: %v", name, err)
		}
		for i := 0; i < reviews; i++ {
			if _, _, err := s.CreateReview(store.RestaurantReview{RestaurantID: r.ID, Author: "Casey", Body: "Great"}); err != nil {
				t.Fatalf("adding review to %q: %v", name, err)
			}
		}
		return r
	}

	empty := mk("Empty", 0)
	one := mk("One Review", 1)
	two := mk("Two Reviews", 2)
	return dbPath, empty, one, two
}

func TestCLIGapsRankingJSON(t *testing.T) {
	dbPath, empty, one, two := seedGapsDB(t)

	stdout, err := runCLI(t, "", "--db", dbPath, "gaps", "--kind=reviews", "--json")
	if err != nil {
		t.Fatalf("gaps: %v", err)
	}
	var gaps []store.RestaurantGap
	if err := json.Unmarshal([]byte(stdout), &gaps); err != nil {
		t.Fatalf("gaps JSON output invalid: %v\n%s", err, stdout)
	}
	if len(gaps) != 3 {
		t.Fatalf("expected 3 gaps, got %+v", gaps)
	}
	wantIDs := []int{empty.ID, one.ID, two.ID}
	wantNames := []string{"Empty", "One Review", "Two Reviews"}
	wantCounts := []int{0, 1, 2}
	for i := range gaps {
		if gaps[i].RestaurantID != wantIDs[i] || gaps[i].Name != wantNames[i] || gaps[i].Count != wantCounts[i] {
			t.Errorf("gaps[%d] = %+v, want id=%d name=%q count=%d", i, gaps[i], wantIDs[i], wantNames[i], wantCounts[i])
		}
	}
	if gaps[0].LastCollectedAt != "" {
		t.Errorf("never-collected restaurant should report an empty last-collected time, got %q", gaps[0].LastCollectedAt)
	}
	if gaps[1].LastCollectedAt == "" || gaps[2].LastCollectedAt == "" {
		t.Errorf("collected restaurants should report a last-collected time, got %+v", gaps)
	}

	stdout, err = runCLI(t, "", "--db", dbPath, "gaps", "--kind=reviews", "--limit=1", "--json")
	if err != nil {
		t.Fatalf("gaps --limit=1: %v", err)
	}
	gaps = nil
	if err := json.Unmarshal([]byte(stdout), &gaps); err != nil {
		t.Fatalf("gaps --limit=1 JSON output invalid: %v\n%s", err, stdout)
	}
	if len(gaps) != 1 || gaps[0].RestaurantID != empty.ID {
		t.Fatalf("limit should cap the ranking at the emptiest restaurant, got %+v", gaps)
	}
}

func TestCLIGapsTableOutput(t *testing.T) {
	dbPath, _, _, _ := seedGapsDB(t)

	stdout, err := runCLI(t, "", "--db", dbPath, "gaps", "--kind", "reviews")
	if err != nil {
		t.Fatalf("gaps: %v", err)
	}
	for _, want := range []string{"ID", "NAME", "COUNT", "LAST_COLLECTED", "Empty", "One Review", "Two Reviews"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("table missing %q:\n%s", want, stdout)
		}
	}
	// The never-collected restaurant renders its missing timestamp as "-".
	emptyLine := ""
	for _, line := range strings.Split(stdout, "\n") {
		if strings.Contains(line, "Empty") {
			emptyLine = line
		}
	}
	if !strings.Contains(emptyLine, "-") {
		t.Errorf("expected '-' placeholder for never-collected restaurant, got line %q:\n%s", emptyLine, stdout)
	}
}

func TestCLIGapsValidation(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cli.db")

	cases := []struct {
		name string
		args []string
		want string
	}{
		{"missing kind", []string{"gaps"}, `required flag(s) "kind" not set`},
		{"unknown kind", []string{"gaps", "--kind=menus"}, "kind must be one of photos, reviews, metadata"},
		{"limit too small", []string{"gaps", "--kind=photos", "--limit=0"}, "limit must be an integer between 1 and 100"},
		{"limit too large", []string{"gaps", "--kind=photos", "--limit=101"}, "limit must be an integer between 1 and 100"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := runCLI(t, "", append([]string{"--db", dbPath}, tc.args...)...)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.want)
			}
		})
	}
}

func TestCLIGapsEmptyDatabase(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cli.db")

	stdout, err := runCLI(t, "", "--db", dbPath, "gaps", "--kind=photos", "--json")
	if err != nil {
		t.Fatalf("gaps on empty database: %v", err)
	}
	if strings.TrimSpace(stdout) != "[]" {
		t.Fatalf("expected empty JSON array, got:\n%s", stdout)
	}

	stdout, err = runCLI(t, "", "--db", dbPath, "gaps", "--kind=photos")
	if err != nil {
		t.Fatalf("gaps table on empty database: %v", err)
	}
	if !strings.Contains(stdout, "No restaurants found.") {
		t.Fatalf("expected empty message, got:\n%s", stdout)
	}
}

func TestWriteGapsTable(t *testing.T) {
	var buf bytes.Buffer
	gaps := []store.RestaurantGap{
		{RestaurantID: 1, Name: "Empty", Count: 0, LastCollectedAt: ""},
		{RestaurantID: 2, Name: "Collected", Count: 3, LastCollectedAt: "2026-01-02 03:04:05"},
	}
	if err := writeGapsTable(&buf, gaps); err != nil {
		t.Fatalf("writeGapsTable: %v", err)
	}
	out := buf.String()
	for _, want := range []string{"ID", "NAME", "COUNT", "LAST_COLLECTED", "Empty", "Collected", "2026-01-02 03:04:05"} {
		if !strings.Contains(out, want) {
			t.Errorf("table missing %q:\n%s", want, out)
		}
	}
}
