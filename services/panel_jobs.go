package services

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"app/internal/account"
	"app/internal/database"
	"app/internal/deploy"
	"app/internal/executor"
	"app/internal/selfbackup"
	"app/internal/storage"
	"app/internal/store"
	"app/models"
)

// Run alongside the Docker supervisors so jobs share their per-service locks.
// An interrupted mutation may have taken effect, so never replay it automatically.
func (s Services) watchPanelJobs(ctx context.Context, st *store.Store) {
	defer close(s.jobsDone)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for st.RecoverPanelJobs(ctx) != nil {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
	slots := make(chan struct{}, 3)
	var workers sync.WaitGroup
	defer workers.Wait()
	nextPrune := time.Time{}
	for {
		if time.Now().After(nextPrune) {
			_ = st.PrunePanelJobs(ctx)
			nextPrune = time.Now().Add(time.Hour)
		}
		for len(slots) < cap(slots) && ctx.Err() == nil {
			j, err := st.ClaimPanelJob(ctx)
			if err != nil {
				if !errors.Is(err, sql.ErrNoRows) {
					slog.Error("claim panel job", "error", err)
				}
				break
			}
			slots <- struct{}{}
			workers.Go(func() { defer func() { <-slots }(); s.runPanelJob(ctx, st, j) })
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s Services) runPanelJob(parent context.Context, st *store.Store, j store.PanelJob) {
	ctx, cancel := context.WithTimeout(store.WithOrg(parent, j.OrgID), time.Hour)
	defer cancel()
	status, step := "failed", "Operation failed. See the panel log."
	defer func() {
		if j.Kind == "backup.inspect" || j.Kind == "backup.restore" {
			s.backupInputs.Delete(j.Argument)
		}
		if reason := recover(); reason != nil {
			slog.Error("panel job panic", "id", j.ID, "kind", j.Kind, "stack", string(debug.Stack()))
		}
		finish, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		if err := st.UpdatePanelJob(finish, j.ID, status, step); err != nil {
			slog.Error("finish panel job", "id", j.ID, "error", err)
		}
	}()
	progress := func(text string) { _ = st.UpdatePanelJob(ctx, j.ID, "running", text) }
	if err := s.executePanelJob(ctx, st, j, progress); err != nil {
		slog.Error("panel job", "id", j.ID, "kind", j.Kind, "error", err)
		if errors.Is(err, database.ErrInvalid) || errors.Is(err, database.ErrBusy) || errors.Is(err, deploy.ErrBusy) || errors.Is(err, deploy.ErrNotDeployed) || errors.Is(err, executor.ErrNotOrphan) || errors.Is(err, selfbackup.ErrPassphrase) || errors.Is(err, selfbackup.ErrNewer) || errors.Is(err, selfbackup.ErrForeign) {
			step = err.Error()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			step = "Timed out"
		}
		return
	}
	status, step = "succeeded", "Completed"
	if j.Kind == "backup.restore" {
		step = "Restore staged. Restart the panel to apply it."
	}
}

func (s Services) executePanelJob(ctx context.Context, st *store.Store, j store.PanelJob, progress func(string)) error {
	org, err := st.GetOrganization(ctx, j.OrgID)
	if err != nil {
		return err
	}
	u, err := st.GetUserByID(ctx, j.UserID)
	if err != nil {
		return err
	}
	admin := u.Role == account.RoleOwner || u.Role == account.RoleAdmin
	if org.Status == store.OrgSuspended || (!admin && u.Role != account.RoleMaintainer) {
		return errors.New("membership unavailable")
	}
	audit := store.Event{Actor: u.Email, UserID: u.ID, Action: j.Kind, TargetID: j.Resource}
	switch j.Kind {
	case "database.public_access", "database.delete_backup", "database.delete_archive":
		if !admin {
			return errors.New("administrator required")
		}
		if j.Kind == "database.delete_archive" {
			b, err := st.GetOrphanDBBackup(ctx, j.Resource)
			if err != nil {
				return err
			}
			if err := st.InOrg(ctx, store.KindS3Connection, b.S3ConnectionID); err != nil {
				return err
			}
			progress("Removing archive from storage")
			_, err = s.Databases.DeleteOrphanBackup(ctx, b.ID)
			return err
		}
		if err := st.InOrg(ctx, store.KindDatabase, j.Resource); err != nil {
			return err
		}
		if j.Kind == "database.delete_backup" {
			progress("Removing backup from storage")
			_, err := s.Databases.DeleteBackup(ctx, j.Resource, j.Argument)
			return err
		}
		raw, allow, _ := strings.Cut(j.Argument, ":")
		port, err := strconv.Atoi(raw)
		if err != nil {
			return err
		}
		progress("Applying database network settings")
		instance, err := s.Databases.SetPublicAccess(ctx, j.Resource, port, allow)
		if err != nil {
			return err
		}
		audit.TargetType, audit.TargetName = "database", instance.Name
	case "mail.apply":
		progress("Applying mail configuration")
		mail, stop := context.WithTimeout(ctx, 10*time.Minute)
		defer stop()
		return s.Mail.Apply(store.WithOrg(mail, ""))
	case "proxy.apply":
		progress("Loading proxy configuration")
		return s.Proxy.Apply(store.WithOrg(ctx, ""))
	case "volume.backup_delete":
		if !admin {
			return errors.New("administrator required")
		}
		if err := st.InOrg(ctx, store.KindVolumeBackup, j.Resource); err != nil {
			return err
		}
		progress("Removing volume archive")
		b, err := s.VolumeBackups.Delete(ctx, j.Resource)
		if err != nil {
			return err
		}
		audit.TargetType, audit.TargetID, audit.TargetName, audit.Detail = "app", b.AppID, b.AppName, b.Volume
	case "app.start", "app.stop", "app.restart", "app.delete":
		if err := st.InOrg(ctx, store.KindApp, j.Resource); err != nil {
			return err
		}
		app, err := st.GetApp(ctx, j.Resource)
		if err != nil {
			return err
		}
		progress("Updating containers")
		if j.Kind == "app.delete" && !admin {
			return errors.New("administrator required")
		}
		action := map[string]func(context.Context, string) error{"app.delete": s.Deployer.Remove, "app.start": s.Deployer.Start, "app.stop": s.Deployer.Stop, "app.restart": s.Deployer.Restart}
		if err := action[j.Kind](ctx, app.ID); err != nil {
			return err
		}
		if j.Kind == "app.delete" {
			progress("Deleting app records")
			if err := st.DeleteApp(ctx, app.ID); err != nil {
				return err
			}
			if s.Executor != nil {
				if err := st.CleanupWorkloadNetwork(ctx, app.ProjectID, app.ID, app.VPC, s.Executor.RemoveProjectNetworks); err != nil {
					slog.Warn("clean up app network", "app", app.ID, "error", err)
				}
			}
		}
		audit.TargetType, audit.TargetName = "app", app.Name
	case "storage.test":
		if err := st.InOrg(ctx, store.KindS3Connection, j.Argument); err != nil {
			return err
		}
		progress("Checking bucket access")
		in, err := st.S3Secret(ctx, j.Argument)
		if err != nil {
			return err
		}
		check, stop := context.WithTimeout(ctx, 30*time.Second)
		defer stop()
		return storage.Test(check, in)
	default:
		if !admin || s.MultiTenant && !u.PlatformAdmin {
			return errors.New("administrator required")
		}
		switch j.Kind {
		case "orphan.remove":
			progress("Checking ownership and removing container")
			_, err := s.Orphans(st).Remove(ctx, j.Argument)
			return err
		case "backup.inspect", "backup.restore":
			if u.Role != account.RoleOwner {
				return errors.New("owner required")
			}
			return s.checkBackup(ctx, st, j, u.Email, progress)
		case "backup.run":
			progress("Creating encrypted backup and uploading to S3")
			_, err := s.PanelBackups.Run(ctx, u.Email)
			return err
		case "registry.gc", "registry.tag_delete":
			audit.TargetType = "registry"
			if j.Kind == "registry.gc" {
				progress("Reclaiming unused layers")
				gc, stop := context.WithTimeout(ctx, 30*time.Minute)
				defer stop()
				if _, err := s.Registry.GarbageCollect(gc); err != nil {
					return err
				}
			} else {
				progress("Removing image tag")
				repo, tag, _ := strings.Cut(j.Argument, ":")
				if err := s.Registry.DeleteTag(ctx, repo, tag); err != nil {
					return err
				}
				audit.TargetID, audit.TargetName = repo, j.Argument
			}
		case "registry.apply", "storage.apply":
			apply, stop := context.WithTimeout(ctx, 5*time.Minute)
			defer stop()
			progress("Applying container configuration")
			if j.Kind == "registry.apply" {
				err = s.Registry.Apply(apply)
			} else {
				err = s.ObjectStore.Apply(apply)
			}
			if err != nil {
				return err
			}
			if s.Proxy != nil {
				progress("Updating routes")
				if err := s.Proxy.Apply(store.WithOrg(apply, "")); err != nil {
					return err
				}
			}
			if j.Kind == "storage.apply" && j.Argument == "enabled" {
				progress("Preparing bucket and S3 connection")
				ready, cancel := context.WithTimeout(apply, time.Minute)
				defer cancel()
				for {
					if err := s.ObjectStore.EnsureConnection(ready); err == nil {
						return nil
					}
					select {
					case <-ready.Done():
						return ready.Err()
					case <-time.After(time.Second):
					}
				}
			}
			return nil
		default:
			return errors.New("unknown panel job")
		}
	}
	if err := st.AddEvent(ctx, audit); err != nil {
		slog.Error("record panel job event", "error", err)
	}
	return nil
}

// A proxy reload builds the complete routing table, even for a team change.
func QueueProxy(ctx context.Context) {
	if _, err := Store(ctx).QueuePanelJob(ctx, store.PanelJob{UserID: models.CurrentUser(ctx).ID, Kind: "proxy.apply", Label: "Update routing", Href: "/routing"}); err != nil {
		slog.Error("queue routing update", "error", err)
	}
}
