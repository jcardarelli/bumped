package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jcardarelli/bumped/internal/store"
)

// failingReader always fails with a non-EOF error, simulating a broken stdin.
type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("stdin exploded") }

// runCLIStreams executes the CLI in-process and returns stdout, stderr, and
// any error from the command chain.
func runCLIStreams(t *testing.T, stdin io.Reader, args ...string) (string, string, error) {
	t.Helper()
	opts := &rootOptions{}
	root := newRootCmd(opts)

	var outBuf, errBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&errBuf)
	root.SetIn(stdin)
	root.SetArgs(args)

	err := root.Execute()
	if opts.store != nil {
		_ = opts.store.Close()
	}
	return outBuf.String(), errBuf.String(), err
}

// runCLI executes the CLI in-process and returns its stdout along with the
// error (if any) from the command chain.
func runCLI(t *testing.T, stdin string, args ...string) (string, error) {
	stdout, _, err := runCLIStreams(t, strings.NewReader(stdin), args...)
	return stdout, err
}

func sampleRestaurant() store.Restaurant {
	return store.Restaurant{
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

func TestJSONReadyNormalizesNilSlices(t *testing.T) {
	data, err := json.Marshal(jsonReady(store.Restaurant{Name: "x"}))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(data), `"staff":[]`) {
		t.Errorf("expected empty arrays instead of nulls, got %s", data)
	}
}

func TestWriteRestaurantsTable(t *testing.T) {
	var buf bytes.Buffer
	restaurants := []store.Restaurant{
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
	var created store.Restaurant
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
	var listed []store.Restaurant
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
	var shown store.Restaurant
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
	var updated store.Restaurant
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
		{"stray list arg", []string{"--db", dbPath, "list", "NY"}, "unknown command"},
		{"stray create arg", []string{"--db", dbPath, "create", "extra", "--name", "a", "--address", "b", "--chef", "c"}, "unknown command"},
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

func TestCLIDeleteJSONModeKeepsStdoutParseable(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cli.db")
	if _, err := runCLI(t, "", "--db", dbPath, "create", "--name", "X", "--address", "a", "--chef", "c"); err != nil {
		t.Fatalf("create: %v", err)
	}

	// Aborting in --json mode emits JSON on stdout and keeps the prompt on stderr.
	stdout, stderr, err := runCLIStreams(t, strings.NewReader("n\n"), "--db", dbPath, "delete", "1", "--json")
	if err != nil {
		t.Fatalf("aborted delete should not fail: %v", err)
	}
	var aborted struct {
		ID      int  `json:"id"`
		Deleted bool `json:"deleted"`
	}
	if err := json.Unmarshal([]byte(stdout), &aborted); err != nil {
		t.Fatalf("abort output must be valid JSON:\n%s", stdout)
	}
	if aborted.ID != 1 || aborted.Deleted {
		t.Fatalf("unexpected abort payload: %+v", aborted)
	}
	if !strings.Contains(stderr, "[y/N]") {
		t.Errorf("expected confirmation prompt on stderr, got:\n%s", stderr)
	}
	if strings.Contains(stdout, "[y/N]") {
		t.Errorf("prompt leaked into stdout:\n%s", stdout)
	}

	// A confirmed deletion also keeps stdout as pure JSON.
	stdout, stderr, err = runCLIStreams(t, strings.NewReader("y\n"), "--db", dbPath, "delete", "1", "--json")
	if err != nil {
		t.Fatalf("confirmed delete: %v", err)
	}
	var deleted struct {
		ID      int  `json:"id"`
		Deleted bool `json:"deleted"`
	}
	if err := json.Unmarshal([]byte(stdout), &deleted); err != nil {
		t.Fatalf("confirm output must be valid JSON:\n%s", stdout)
	}
	if deleted.ID != 1 || !deleted.Deleted {
		t.Fatalf("unexpected confirm payload: %+v", deleted)
	}
	if !strings.Contains(stderr, "[y/N]") {
		t.Errorf("expected confirmation prompt on stderr, got:\n%s", stderr)
	}
}

func TestCLIDeleteSurfacesStdinErrors(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cli.db")
	if _, err := runCLI(t, "", "--db", dbPath, "create", "--name", "X", "--address", "a", "--chef", "c"); err != nil {
		t.Fatalf("create: %v", err)
	}

	_, _, err := runCLIStreams(t, failingReader{}, "--db", dbPath, "delete", "1")
	if err == nil || !strings.Contains(err.Error(), "reading confirmation") {
		t.Fatalf("expected reading confirmation error, got %v", err)
	}

	stdout, err := runCLI(t, "", "--db", dbPath, "list")
	if err != nil || !strings.Contains(stdout, "X") {
		t.Fatalf("restaurant should survive a failed confirmation:\n%s\n%v", stdout, err)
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
