package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"golang.org/x/term"

	"app/bootstrap"
	"app/internal/selfbackup"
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
	// Restore before Laravel opens SQLite or loads the panel encryption key.
	if len(os.Args) == 1 || os.Args[1] == "restore" {
		env := config.ReadEnv(".")
		cfg := services.PanelConfig(env)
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
		if selfbackup.Pending(cfg.DataDir) {
			db, ok := strings.CutPrefix(env.String("DATABASE_URL", ""), "sqlite:")
			db, _, _ = strings.Cut(db, "?")
			if !ok || db == "" || db == ":memory:" || strings.HasPrefix(db, "file:") {
				log.Fatal("restore requires a file-backed sqlite: DATABASE_URL")
			}
			aside, err := selfbackup.ApplyPending(cfg.DataDir, db, cfg.KeyPath(), cfg.BackupDir())
			if err != nil {
				log.Fatal(err)
			}
			log.Printf("Panel restored. Previous database and key saved in %s", aside)
		}
	}
	laravel.Run(bootstrap.Options())
}
