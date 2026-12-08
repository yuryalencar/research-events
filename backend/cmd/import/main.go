// Command import runs the event importer by hand: a thin wrapper around
// importer.Run. It defaults to a dry run; -apply creates Events.
// Geocoding reads the cache only unless -geocode is given.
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
	apply := flag.Bool("apply", false, "create Events for clean conferences (default: dry run, report only)")
	geocode := flag.Bool("geocode", false, "call the geocoding provider (Nominatim) on cache misses; without it only cached places resolve")
	resume := flag.Uint("resume", 0, "id of an earlier failed or interrupted -apply run to continue; finished records are skipped")
	asJSON := flag.Bool("json", false, "print the machine-readable report instead of text")
	flag.Parse()

	mode := importer.ModeDryRun
	if *apply {
		mode = importer.ModeApply
	}

	// Release gate: a production apply needs the upstream permission recorded.
	// ENV matches the API's config; dry runs and development are never blocked.
	if err := importer.CheckApplyAllowed(os.Getenv("ENV"), mode, os.Getenv("IMPORT_PERMISSION_REF")); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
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

	// A nil Geocoder means "cache only"; it is a nil *interface*, so build it explicitly.
	var geocoder importer.Geocoder
	if *geocode {
		// Nominatim's usage policy asks clients to identify themselves; set
		// NOMINATIM_USER_AGENT to include a contact (kept out of the repo on purpose).
		ua := os.Getenv("NOMINATIM_USER_AGENT")
		if ua == "" {
			ua = "research-events-importer/1.0"
		}
		nominatim, err := importer.NewNominatim(importer.NominatimConfig{UserAgent: ua, MaxRetries: 3})
		if err != nil {
			fmt.Fprintln(os.Stderr, "cannot create geocoder:", err)
			return 2
		}
		geocoder = nominatim
	}

	report, err := importer.Run(ctx, db, importer.Deps{
		Source:   importer.NewSEDeadlines(*repo, *branch),
		Geocoder: geocoder,
	}, importer.Options{Mode: mode, Limits: importer.DefaultLimits(), Retry: importer.DefaultRetry(), ResumeRunID: *resume})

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
