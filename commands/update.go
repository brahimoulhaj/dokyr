package commands

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"

	"go.laravel.com/console"

	"app/internal/brand"
	"app/internal/store"
	"app/services"
)

// Update is Settings → Updates on the command line, for a panel reached over SSH. It runs
// inside the panel's container, so it ends when the update helper stops the panel.
type Update struct {
	check bool
	yes   bool
}

func (*Update) Name() string        { return "update" }
func (*Update) Description() string { return "Update the panel to the newest release" }

func (cmd *Update) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.check, "check", false, "Only report whether an update is available")
	flags.BoolVar(&cmd.yes, "yes", false, "Update without asking")
}

func (cmd *Update) Run(ctx context.Context, c *console.Console) error {
	updater := services.From(ctx).Updater
	if updater == nil {
		return errors.New("updates need the Docker socket, which this process cannot reach")
	}
	c.Line("Checking for updates…")
	info := updater.Check(ctx)
	c.Linef("Running   %s (%s)", info.Version, cmp.Or(info.Image, "-"))
	switch {
	case !info.Supported:
		return errors.New("updates are not supported here: " + info.Reason)
	case info.Error != "":
		return errors.New(info.Error)
	case !info.Available:
		c.Line("Up to date.")
		return nil
	}
	c.Linef("Available %s (%s)", info.Latest, info.LatestImage)
	if cmd.check {
		return nil
	}
	if !cmd.yes {
		ok, err := c.Confirm(ctx, "Update now? The panel restarts; deployed apps keep running.", false)
		if err != nil {
			return err
		}
		if !ok {
			c.Line("Not updated.")
			return nil
		}
	}

	c.Linef("Pulling %s…", info.LatestImage)
	if err := updater.Apply(ctx); err != nil {
		return err
	}
	if err := services.Store(ctx).AddEvent(ctx, store.Event{
		OrgID: store.DefaultOrgID, Actor: "cli", Action: "panel.update", TargetType: "panel",
		TargetName: info.Latest, Detail: info.Image + " → " + info.LatestImage,
	}); err != nil {
		c.Warn(fmt.Sprintf("Could not record the update in Activity: %v", err))
	}
	c.Linef("The update helper is swapping the panel to %s; this session ends when the panel stops.", info.Latest)
	c.Linef("Follow it with: docker logs -f %s-updater", brand.Slug)
	c.Linef("Then check with: %s panel:version", brand.Slug)
	return nil
}
