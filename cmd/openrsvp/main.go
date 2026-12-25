package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	_ "time/tzdata" // event times need the zone data even where the system has none

	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/config"
	"github.com/yannkr/openrsvp/internal/database"
	"github.com/yannkr/openrsvp/internal/server"
)

func main() {
	if len(os.Args) > 1 {
		os.Exit(runCommand(os.Args[1:], os.Stdout, os.Stderr))
	}

	// --- Logger ---
	logger := zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr}).
		With().
		Timestamp().
		Caller().
		Logger()

	// --- Config ---
	cfg, err := config.Load()
	if err != nil {
		logger.Fatal().Err(err).Msg("failed to load config")
	}

	if cfg.Env == "production" {
		logger = zerolog.New(os.Stderr).With().Timestamp().Logger()
	}

	logger.Info().
		Str("env", cfg.Env).
		Str("port", cfg.Port).
		Str("db_driver", cfg.DBDriver).
		Msg("starting openrsvp")

	// --- Database ---
	db, err := database.New(cfg)
	if err != nil {
		logger.Fatal().Err(err).Msg("failed to connect to database")
	}
	defer func() { _ = db.Close() }()

	logger.Info().Str("dialect", db.Dialect()).Msg("database connected")

	// --- Migrations ---
	if err := database.RunMigrations(db); err != nil {
		logger.Fatal().Err(err).Msg("failed to run migrations")
	}
	logger.Info().Msg("migrations applied")
	if altered, err := database.AlteredParts(db); err != nil {
		logger.Warn().Err(err).Msg("could not compare the database with its migrations")
	} else if len(altered) > 0 {
		logger.Warn().Strs("parts", altered).Msg("these parts of the database are missing or were changed by hand: OpenRSVP may not work correctly until they are as the migrations in internal/database/migrations create them")
	}

	// --- Server ---
	srv := server.New(cfg, db, logger)

	// --- Graceful shutdown ---
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := srv.Start(ctx); err != nil {
		logger.Fatal().Err(err).Msg("server error")
	}
}
