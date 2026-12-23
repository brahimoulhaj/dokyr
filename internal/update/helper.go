package update

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/moby/moby/client"
)

// Helper is `panel update-apply`: the helper container's side of an update.
func Helper(ctx context.Context, dataDir string, args []string) error {
	fs := flag.NewFlagSet("update-apply", flag.ContinueOnError)
	target := fs.String("container", "", "panel container id")
	image := fs.String("image", "", "new image")
	from := fs.String("from", "", "current image")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *target == "" || *image == "" {
		return errors.New("update-apply needs --container and --image")
	}
	cli, err := client.New(client.FromEnv)
	if err != nil {
		return err
	}
	defer cli.Close()
	log, err := os.OpenFile(LogPath(dataDir), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()

	// A stray stop halfway would leave the server without a panel: only the timeout ends a swap.
	signal.Ignore(os.Interrupt, syscall.SIGTERM)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	return Swap(ctx, SwapOptions{
		Docker: cli, DataDir: dataDir, Container: *target, Image: *image, From: *from,
		Out: io.MultiWriter(log, os.Stdout),
	})
}
