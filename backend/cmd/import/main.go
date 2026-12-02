// Command import runs the event importer by hand: a thin wrapper around
// importer.Run. Only dry run exists so far, so it never writes Events.
//
// It reads DATABASE_URL from the environment only and deliberately does NOT
// load backend/.env, which points at production.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/yuryalencar/research-events/internal/importer"
)

const defaultSeDeadlinesRepo = "https://github.com/se-deadlines/se-deadlines.github.io.git"

func main() {
	os.Exit(run())
}

// run returns the process exit code: non-zero only for whole-run failures.
// A malformed record is reported but does not change the exit code.
func run() int {
	repo := flag.String("repo", defaultSeDeadlinesRepo, "Source Git repository (URL or local path)")
	branch := flag.String("branch", "", "Source branch (default: the remote's default branch)")
	dryRun := flag.Bool("dry-run", true, "report what would change without writing Events (the only mode for now)")
	asJSON := flag.Bool("json", false, "print the machine-readable report instead of text")
	flag.Parse()

	mode := importer.ModeApply
	if *dryRun {
		mode = importer.ModeDryRun
	}

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL is required")
		return 2
	}
	db, err := gorm.Open(postgres.Open(dbURL), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot open database:", err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	report, err := importer.Run(ctx, db, importer.Deps{
		Source: importer.NewSEDeadlines(*repo, *branch),
		// Nominatim arrives in its own ticket; until then every location is held for review.
		Geocoder: importer.UnavailableGeocoder{},
	}, importer.Options{Mode: mode, Limits: importer.DefaultLimits()})

	if *asJSON {
		if encErr := json.NewEncoder(os.Stdout).Encode(report); encErr != nil {
			fmt.Fprintln(os.Stderr, "cannot write report:", encErr)
			return 1
		}
	} else {
		fmt.Print(report.Text())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "import failed:", err)
		return 1
	}
	return 0
}
