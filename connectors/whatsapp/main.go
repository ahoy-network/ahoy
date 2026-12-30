// Command whatsapp joins a number of WhatsApp with a channel of Ahoy. It is a
// connector as any other: it only uses what docs/integrations/connectors.md
// says. README.md is its guide.
package main

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	wastore "go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, "whatsapp:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	// AHOY_KEY is how the key was called before Ahoy ran connectors.
	address, key, dir := os.Getenv("AHOY_URL"), cmp.Or(os.Getenv("AHOY_TOKEN"), os.Getenv("AHOY_KEY")), os.Getenv("DATA_DIR")
	if address == "" || key == "" {
		return errors.New("AHOY_URL and AHOY_TOKEN are needed: the address of Ahoy, and the key of the connector")
	}
	if dir == "" {
		dir = "/data"
	}
	usual, err := parseChats(os.Getenv("WHATSAPP_CHATS"))
	if err != nil {
		return fmt.Errorf("WHATSAPP_CHATS: %w", err)
	}
	a := newAhoy(address, key)
	name, err := a.name(ctx)
	if err != nil {
		return known(err)
	}
	slog.Info("Connected to Ahoy", "as", name)

	// Whoever reads the keys of the session writes as that number.
	syscall.Umask(0o077)
	// What was on its way when it stopped is asked for again.
	files := filepath.Join(dir, "files")
	if err := os.RemoveAll(files); err != nil {
		return err
	}
	if err := os.MkdirAll(files, 0o700); err != nil {
		return err
	}
	if err := os.Setenv("TMPDIR", files); err != nil { // the library writes there too
		return err
	}
	s, err := openStore(ctx, dir)
	if err != nil {
		return err
	}
	defer func() { _ = s.close() }()
	db, err := sql.Open("sqlite", databaseAt(dir, "whatsapp.db"))
	if err != nil {
		return err
	}
	keys := sqlstore.NewWithDB(db, "sqlite", libraryLog{})
	defer func() { _ = keys.Close() }()
	if err := keys.Upgrade(ctx); err != nil {
		return fmt.Errorf("prepare the keys of WhatsApp: %w", err)
	}
	wastore.SetOSInfo("Ahoy", [3]uint32{1, 0, 0}) // how the phone calls it
	b := newBridge(a, s, files)
	revision, err := b.configure(ctx, usual)
	if err != nil {
		return known(err)
	}
	if err := a.offer(ctx, tools); err != nil {
		return known(err)
	}
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	go func() { stop(b.follow(ctx, revision)) }()
	err = b.keep(ctx, keys)
	if ctx.Err() != nil {
		err = context.Cause(ctx)
	}
	return known(err)
}

func known(err error) error {
	var no *refusal
	if errors.As(err, &no) && no.Status == http.StatusUnauthorized {
		return errKey
	}
	return err
}
