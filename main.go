package main

import (
	"context"
	"fmt"
	"log"
	"os"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"golang.org/x/term"

	"app/bootstrap"
	"app/database/migrations"
	panelconfig "app/internal/config"
	"app/internal/selfbackup"
	"app/internal/startup"
	"app/internal/update"
	"app/services"
)

func main() {
	// Gate containers run only the database proxy, without booting the panel.
	if len(os.Args) == 2 && os.Args[1] == "db-gate" {
		if err := dbGate(context.Background()); err != nil {
			log.Fatal(err)
		}
		return
	}
	// The update helper swaps the panel's container: it must not open the database or start the engines.
	if len(os.Args) > 1 && os.Args[1] == "update-apply" {
		if err := update.Helper(context.Background(), panelconfig.Load().DataDir, os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	env := config.ReadEnv(".")
	cfg := services.PanelConfig(env)
	production := env.String("APP_ENV", "") == string(config.Production)
	if production {
		if err := startup.Environment(env, cfg); err != nil {
			log.Fatal(err)
		}
		env = config.ReadEnv(".")
	}
	// Restore and migrate before Laravel opens SQLite or loads the panel encryption key.
	if len(os.Args) == 1 || os.Args[1] == "restore" {
		if len(os.Args) > 1 {
			if len(os.Args) != 3 {
				log.Fatal("usage: panel restore <archive>")
			}
			f, err := os.Open(os.Args[2])
			if err != nil {
				log.Fatal(err)
			}
			defer f.Close()
			fmt.Fprint(os.Stderr, "Backup passphrase: ")
			pass, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Fprintln(os.Stderr)
			if err != nil {
				log.Fatal(err)
			}
			if _, err := selfbackup.Stage(context.Background(), f, string(pass), cfg.DataDir); err != nil {
				log.Fatal(err)
			}
			log.Print("Backup staged. Restart the panel and its workers to finish.")
			return
		}
		db, isFile := startup.SQLitePath(env.String("DATABASE_URL", ""))
		restored := selfbackup.Pending(cfg.DataDir)
		if restored {
			if !isFile {
				log.Fatal("restore requires a file-backed sqlite: DATABASE_URL")
			}
			aside, err := selfbackup.ApplyPending(cfg.DataDir, db, cfg.KeyPath(), cfg.BackupDir())
			if err != nil {
				log.Fatal(err)
			}
			log.Printf("Panel restored. Previous database and key saved in %s", aside)
		}
		// In development `migrate` is run by hand, but a restored backup can be older than the code.
		if isFile && (production || restored) {
			kept, err := startup.Migrate(context.Background(), db, cfg.BackupDir(), migrations.All)
			if err != nil {
				log.Fatalf("The database could not be migrated and was left as it was: %v", err)
			}
			if kept != "" {
				log.Printf("Database migrated. The one from before is %s", kept)
			}
		}
	}
	laravel.Run(bootstrap.Options())
}
