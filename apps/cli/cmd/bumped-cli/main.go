package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/jcardarelli/bumped/libs/store"
	"github.com/spf13/cobra"
)

// rootOptions carries state shared across commands for one invocation.
type rootOptions struct {
	dbPath string
	store  *store.Store
}

// preRun resolves the database path (--db flag, then the DB environment
// variable) and opens it, running pending migrations like the web server.
func (o *rootOptions) preRun(*cobra.Command, []string) error {
	if o.store != nil {
		return nil
	}
	path := o.dbPath
	if path == "" {
		path = os.Getenv("DB")
	}
	if path == "" {
		return errors.New("no database specified: pass --db or set the DB environment variable")
	}
	db, err := store.Open(path)
	if err != nil {
		return fmt.Errorf("opening database %q: %w", path, err)
	}
	// Mirror the server so deleting a restaurant also cleans up its stored
	// photo files when MEDIA_DIR is configured.
	if mediaDir := os.Getenv("MEDIA_DIR"); mediaDir != "" {
		db.SetMediaDir(mediaDir)
	}
	o.store = db
	return nil
}

func newRootCmd(opts *rootOptions) *cobra.Command {
	root := &cobra.Command{
		Use:           "bumped-cli",
		Short:         "Manage Bumped restaurants from the command line",
		Long:          "bumped-cli reads and writes the same SQLite database as the Bumped web server, so restaurants can be managed without running the server.",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().StringVar(&opts.dbPath, "db", "", "path to the SQLite database file (defaults to the DB environment variable)")
	root.AddCommand(newListCmd(opts), newShowCmd(opts), newCreateCmd(opts), newUpdateCmd(opts), newDeleteCmd(opts), newIngestCmd(opts), newGapsCmd(opts))
	return root
}

func main() {
	opts := &rootOptions{}
	root := newRootCmd(opts)

	err := root.Execute()
	if opts.store != nil {
		_ = opts.store.Close()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
