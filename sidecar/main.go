// Command sheets-sync mirrors the kondate database to a Google spreadsheet.
//
// Usage:
//
//	sheets-sync [sync]              mirror the database whenever it changes
//	sheets-sync restore [--force]   rebuild the database from the spreadsheet
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/api/sheets/v4"
)

const callTimeout = 30 * time.Second

func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}
}

func run(args []string) error {
	command := "sync"
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	force := flags.Bool("force", false, "restore: replace existing day entries and shopping items")
	if err := flags.Parse(args); err != nil {
		return err
	}

	spreadsheetID := os.Getenv("SPREADSHEET_ID")
	if spreadsheetID == "" {
		return errors.New("SPREADSHEET_ID is not set")
	}
	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "/data/app.db"
	}
	interval := 30 * time.Second
	if v := os.Getenv("SYNC_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return fmt.Errorf("SYNC_INTERVAL %q is not a positive duration", v)
		}
		interval = d
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Credentials come from GOOGLE_APPLICATION_CREDENTIALS.
	service, err := sheets.NewService(context.Background())
	if err != nil {
		return fmt.Errorf("create sheets client: %w", err)
	}
	store := &googleStore{service: service, spreadsheetID: spreadsheetID}
	db, err := openDB(dbPath)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = db.Close() }()

	switch command {
	case "sync":
		loop(ctx, &syncer{db: db, store: store}, interval)
		return nil
	case "restore":
		ctx, cancel := context.WithTimeout(ctx, callTimeout)
		defer cancel()
		if err := restore(ctx, db, store, *force); err != nil {
			return fmt.Errorf("restore: %w", err)
		}
		slog.Info("restored the database from the spreadsheet")
		return nil
	default:
		return fmt.Errorf("unknown command %q", command)
	}
}

// loop syncs on every tick and once more when ctx is cancelled.
func loop(ctx context.Context, s *syncer, interval time.Duration) {
	once := func() {
		// Not derived from ctx: the final sync runs after ctx is cancelled.
		ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
		defer cancel()
		written, err := s.sync(ctx)
		switch {
		case err != nil:
			slog.Error("sync failed", "error", err)
		case written:
			slog.Info("synced")
		}
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		once()
		select {
		case <-ticker.C:
		case <-ctx.Done():
			once()
			return
		}
	}
}
