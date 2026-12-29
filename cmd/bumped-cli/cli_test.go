package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jcardarelli/bumped/internal/server"
)

func newTestStore(t *testing.T) *store {
	t.Helper()
	s, err := openStore(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	t.Cleanup(func() { _ = s.close() })
	return s
}

// runCLI executes the CLI in-process and returns its stdout along with the
// error (if any) from the command chain.
func runCLI(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	opts := &rootOptions{}
	root := newRootCmd(opts)

	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(strings.NewReader(stdin))
	root.SetArgs(args)

	err := root.Execute()
	if opts.store != nil {
		_ = opts.store.close()
	}
	return out.String(), err
}

func sampleRestaurant() server.Restaurant {
	return server.Restaurant{
		Name:    "Joe's Pizza",
		Stars:   3,
		Address: "123 Main St",
		Chef:    "Joe",
		State:   "NY",
		Website: "https://joes.example.com",
		Info:    "cash only",
		Hours:   "9AM-9PM",
		Staff:   []string{"Joe", "Mario"},
	}
}

func TestStoreCRUDRoundTrip(t *testing.T) {
	s := newTestStore(t)

	created, err := s.create(sampleRestaurant())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.ID <= 0 {
		t.Fatalf("expected positive ID, got %d", created.ID)
	}
	if len(created.Staff) != 2 {
		t.Fatalf("expected staff round trip, got %v", created.Staff)
	}

	got, err := s.get(created.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	want := sampleRestaurant()
	want.ID = created.ID
	if got.Name != want.Name || got.Stars != want.Stars || got.Address != want.Address ||
		got.Chef != want.Chef || got.State != want.State || got.Website != want.Website ||
		got.Info != want.Info || got.Hours != want.Hours {
		t.Fatalf("scalar fields mismatch: %+v", got)
	}
	if strings.Join(got.Staff, ",") != "Joe,Mario" {
		t.Fatalf("staff mismatch: %v", got.Staff)
	}

	updated, err := s.update(created.ID, restaurantPatch{stars: ptr(1)})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Stars != 1 || updated.Name != want.Name {
		t.Fatalf("partial update mismatch: %+v", updated)
	}

	if err := s.delete(created.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.get(created.ID); !errors.Is(err, errNotFound) {
		t.Fatalf("expected errNotFound after delete, got %v", err)
	}
	if err := s.delete(created.ID); !errors.Is(err, errNotFound) {
		t.Fatalf("expected errNotFound deleting twice, got %v", err)
	}
}

func TestStoreListStateFilter(t *testing.T) {
	s := newTestStore(t)

	for _, r := range []server.Restaurant{
		{Name: "A", Address: "x", Chef: "c", State: "NY"},
		{Name: "B", Address: "x", Chef: "c", State: "CA"},
		{Name: "C", Address: "x", Chef: "c", State: "NY"},
	} {
		if _, err := s.create(r); err != nil {
			t.Fatalf("create: %v", err)
		}
	}

	all, err := s.list("")
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("expected 3 restaurants, got %d", len(all))
	}

	ny, err := s.list("NY")
	if err != nil {
		t.Fatalf("list NY: %v", err)
	}
	if len(ny) != 2 {
		t.Fatalf("expected 2 NY restaurants, got %d", len(ny))
	}
	for _, r := range ny {
		if r.State != "NY" {
			t.Fatalf("unexpected state in filtered results: %+v", r)
		}
	}
}

func TestParseIDArg(t *testing.T) {
	for _, raw := range []string{"0", "-1", "abc", "", "1.5"} {
		if _, err := parseIDArg(raw); err == nil {
			t.Errorf("parseIDArg(%q) expected error", raw)
		}
	}
	id, err := parseIDArg("7")
	if err != nil || id != 7 {
		t.Errorf("parseIDArg(\"7\") = %d, %v", id, err)
	}
}

func TestValidateStars(t *testing.T) {
	for _, stars := range []int{-1, 4, 100} {
		if _, err := validateStars(stars); err == nil {
			t.Errorf("validateStars(%d) expected error", stars)
		}
	}
	for _, stars := range []int{0, 1, 2, 3} {
		got, err := validateStars(stars)
		if err != nil || got != stars {
			t.Errorf("validateStars(%d) = %d, %v", stars, got, err)
		}
	}
}

func TestRequiredValue(t *testing.T) {
	if _, err := requiredValue("  ", "name"); err == nil {
		t.Error("expected error for blank value")
	}
	got, err := requiredValue("  Joe  ", "chef")
	if err != nil || got != "Joe" {
		t.Errorf("requiredValue trimmed incorrectly: %q, %v", got, err)
	}
}

func TestEncodeListField(t *testing.T) {
	if got := encodeListField(nil); got != "" {
		t.Errorf("nil list should encode as empty string, got %q", got)
	}
	if got := encodeListField([]string{"a", "b"}); got != `["a","b"]` {
		t.Errorf("unexpected encoding: %q", got)
	}
}

func TestJSONReadyNormalizesNilSlices(t *testing.T) {
	data, err := json.Marshal(jsonReady(server.Restaurant{Name: "x"}))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(data), `"staff":[]`) {
		t.Errorf("expected empty arrays instead of nulls, got %s", data)
	}
}

func TestWriteRestaurantsTable(t *testing.T) {
	var buf bytes.Buffer
	restaurants := []server.Restaurant{
		{ID: 1, Name: "Joe's Pizza", Stars: 3, State: "NY", Chef: "Joe"},
		{ID: 2, Name: "Maria's Bistro", Stars: 2, State: "CA", Chef: "Maria"},
	}
	if err := writeRestaurantsTable(&buf, restaurants); err != nil {
		t.Fatalf("writeRestaurantsTable: %v", err)
	}
	out := buf.String()
	for _, want := range []string{"ID", "NAME", "STARS", "STATE", "CHEF", "Joe's Pizza", "Maria's Bistro", "CA", "Maria"} {
		if !strings.Contains(out, want) {
			t.Errorf("table missing %q:\n%s", want, out)
		}
	}
}

func TestWriteRestaurantDetails(t *testing.T) {
	var buf bytes.Buffer
	r := sampleRestaurant()
	r.ID = 4
	if err := writeRestaurantDetails(&buf, r); err != nil {
		t.Fatalf("writeRestaurantDetails: %v", err)
	}
	out := buf.String()
	for _, want := range []string{"ID:", "Name:", "Joe's Pizza", "Stars:", "3", "Joe, Mario", "cash only", "9AM-9PM"} {
		if !strings.Contains(out, want) {
			t.Errorf("details missing %q:\n%s", want, out)
		}
	}
}

func TestCLICreateListShowUpdateDelete(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cli.db")

	stdout, err := runCLI(t, "", "--db", dbPath, "create",
		"--name", "Joe's Pizza", "--address", "123 Main St", "--chef", "Joe",
		"--stars", "3", "--state", "NY", "--staff", "Joe,Mario", "--json")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	var created server.Restaurant
	if err := json.Unmarshal([]byte(stdout), &created); err != nil {
		t.Fatalf("create JSON output invalid: %v\n%s", err, stdout)
	}
	if created.ID != 1 || created.Name != "Joe's Pizza" || len(created.Staff) != 2 {
		t.Fatalf("unexpected created restaurant: %+v", created)
	}

	stdout, err = runCLI(t, "", "--db", dbPath, "list", "--json")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var listed []server.Restaurant
	if err := json.Unmarshal([]byte(stdout), &listed); err != nil {
		t.Fatalf("list JSON output invalid: %v\n%s", err, stdout)
	}
	if len(listed) != 1 || listed[0].Name != "Joe's Pizza" {
		t.Fatalf("unexpected list output: %+v", listed)
	}

	stdout, err = runCLI(t, "", "--db", dbPath, "show", "1", "--json")
	if err != nil {
		t.Fatalf("show: %v", err)
	}
	var shown server.Restaurant
	if err := json.Unmarshal([]byte(stdout), &shown); err != nil {
		t.Fatalf("show JSON output invalid: %v\n%s", err, stdout)
	}
	if shown.Chef != "Joe" || shown.State != "NY" {
		t.Fatalf("unexpected show output: %+v", shown)
	}

	stdout, err = runCLI(t, "", "--db", dbPath, "update", "1", "--stars", "1", "--info", "visit log", "--json")
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	var updated server.Restaurant
	if err := json.Unmarshal([]byte(stdout), &updated); err != nil {
		t.Fatalf("update JSON output invalid: %v\n%s", err, stdout)
	}
	if updated.Stars != 1 || updated.Info != "visit log" || updated.Name != "Joe's Pizza" {
		t.Fatalf("unexpected update output: %+v", updated)
	}

	stdout, err = runCLI(t, "", "--db", dbPath, "delete", "1", "--force", "--json")
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if !strings.Contains(stdout, `"deleted": true`) {
		t.Fatalf("unexpected delete output:\n%s", stdout)
	}

	stdout, err = runCLI(t, "", "--db", dbPath, "list")
	if err != nil {
		t.Fatalf("list after delete: %v", err)
	}
	if !strings.Contains(stdout, "No restaurants found.") {
		t.Fatalf("expected empty list message, got:\n%s", stdout)
	}
}

func TestCLIDeleteConfirmation(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cli.db")
	if _, err := runCLI(t, "", "--db", dbPath, "create", "--name", "X", "--address", "a", "--chef", "c"); err != nil {
		t.Fatalf("create: %v", err)
	}

	stdout, err := runCLI(t, "n\n", "--db", dbPath, "delete", "1")
	if err != nil {
		t.Fatalf("delete aborted: %v", err)
	}
	if !strings.Contains(stdout, "Aborted.") {
		t.Fatalf("expected abort message, got:\n%s", stdout)
	}
	stdout, err = runCLI(t, "", "--db", dbPath, "list")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(stdout, "X") {
		t.Fatalf("restaurant should still exist after aborted delete:\n%s", stdout)
	}

	stdout, err = runCLI(t, "y\n", "--db", dbPath, "delete", "1")
	if err != nil {
		t.Fatalf("delete confirmed: %v", err)
	}
	if !strings.Contains(stdout, "Deleted restaurant #1.") {
		t.Fatalf("unexpected output:\n%s", stdout)
	}
}

func TestCLIValidationErrors(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cli.db")

	cases := []struct {
		name string
		args []string
		want string
	}{
		{"missing name", []string{"--db", dbPath, "create", "--address", "a", "--chef", "c"}, "name is required"},
		{"bad stars", []string{"--db", dbPath, "create", "--name", "a", "--address", "b", "--chef", "c", "--stars", "7"}, "stars must be an integer between 0 and 3"},
		{"bad id", []string{"--db", dbPath, "show", "abc"}, "id must be a positive integer"},
		{"not found", []string{"--db", dbPath, "show", "42"}, "restaurant #42 not found"},
		{"no update fields", []string{"--db", dbPath, "update", "1"}, "no fields to update"},
		{"blank required on update", []string{"--db", dbPath, "update", "1", "--name", " "}, "name is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := runCLI(t, "", tc.args...)
			if err == nil {
				t.Fatalf("expected error containing %q, got none", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.want)
			}
		})
	}
}

func TestCLIDatabaseResolution(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "env.db")
	t.Setenv("DB", dbPath)

	if _, err := runCLI(t, "", "create", "--name", "EnvDB", "--address", "a", "--chef", "c"); err != nil {
		t.Fatalf("create via DB env var: %v", err)
	}
	stdout, err := runCLI(t, "", "list")
	if err != nil {
		t.Fatalf("list via DB env var: %v", err)
	}
	if !strings.Contains(stdout, "EnvDB") {
		t.Fatalf("expected restaurant from env DB:\n%s", stdout)
	}

	t.Setenv("DB", "")
	if _, err := runCLI(t, "", "list"); err == nil {
		t.Fatal("expected error when no database is specified")
	}
}

func ptr[T any](v T) *T {
	return &v
}
