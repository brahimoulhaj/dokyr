package database

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"panel/internal/executor"
	"panel/internal/store"
)

// sharer connects a database container to the networks of the apps that may reach it;
// *executor.Docker implements it.
type sharer interface {
	ShareDatabase(ctx context.Context, name, resource string, keys []string) error
}

const sharedProblem = "The database is running, but it could not be connected to the networks of all apps; restart it to retry"

// shareable says why an instance cannot be opened to every project; nil when it can. Which
// network it is on is for onSharedNetwork to say.
func shareable(d store.DBInstance) error {
	switch {
	case d.WorkerID != "":
		return fmt.Errorf("%w: a database on a worker cannot be accessible from all projects", ErrInvalid)
	case d.SwarmService:
		return fmt.Errorf("%w: a database running on Swarm cannot be accessible from all projects; run it as a container first", ErrInvalid)
	}
	return nil
}

// onSharedNetwork tells whether an instance is on the server's shared network, or on its way
// to or from it: the workloads of every team are there.
func (s *Service) onSharedNetwork(ctx context.Context, d store.DBInstance) (bool, error) {
	if d.VPC != nil {
		return false, nil
	}
	p, err := s.st.GetProject(ctx, d.ProjectID)
	return !p.OwnNetwork(), err
}

// sharingTimeout bounds a change of the setting, which outlives the request that asked for it.
const sharingTimeout = time.Minute

// SetShared opens an instance to the apps of every project of its organisation, or closes
// it. The networks change at once, on a running database too. If they cannot, the setting
// goes back to what it was, but to closed only once the container is off every network it
// joined: it never says less than what is open.
func (s *Service) SetShared(ctx context.Context, id string, shared bool) (store.DBInstance, error) {
	if !s.acquire(id) {
		return store.DBInstance{}, ErrBusy
	}
	defer s.release(id)
	d, err := s.st.GetDBInstance(ctx, id)
	if err != nil {
		return d, err
	}
	if shared {
		if err := shareable(d); err != nil {
			return d, err
		}
		onShared, err := s.onSharedNetwork(ctx, d)
		if err != nil {
			return d, err
		}
		if onShared {
			return d, fmt.Errorf("%w: this database is on the server's shared network; choose another network for it first", ErrInvalid)
		}
		if err := s.needsRestart(ctx, d); err != nil {
			return d, err
		}
	}
	// A client that goes away must not leave the setting and the networks apart.
	ctx = context.WithoutCancel(ctx)
	change, cancel := context.WithTimeout(ctx, sharingTimeout)
	defer cancel()
	if d.Shared != shared {
		if err := s.st.SetDBInstanceShared(change, id, shared); err != nil {
			return d, err
		}
	}
	if err := s.syncShared(change, id); err != nil {
		if d.Shared != shared {
			undo, cancel := context.WithTimeout(ctx, sharingTimeout)
			defer cancel()
			if d.Shared {
				err = errors.Join(err, s.st.KeepDBInstanceShared(undo, id), s.syncShared(undo, id))
			} else {
				err = errors.Join(err, s.closeShared(undo, id))
			}
		}
		return d, err
	}
	if err := s.st.SetDBInstanceProblem(ctx, id, sharedProblem, ""); err != nil {
		return d, err
	}
	return s.st.GetDBInstance(ctx, id)
}

// needsRestart refuses a container that a project migration moved: its label, which cannot
// change, still names its old network, so nothing would tell its own network from the ones it
// visits. A restart makes the container again.
func (s *Service) needsRestart(ctx context.Context, d store.DBInstance) error {
	c, err := s.ex.InspectContainer(ctx, runtimeName(d))
	if errors.Is(err, executor.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if c.Moved {
		return fmt.Errorf("%w: restart this database first: its container is from before its project had a private network", ErrInvalid)
	}
	return nil
}

// closeShared takes an instance off every network it visits, then marks it as not shared.
// When it cannot, the instance stays marked as shared, and says that something is wrong.
func (s *Service) closeShared(ctx context.Context, id string) error {
	// Held for both, or a deployment could connect it again in between.
	s.shareMu.Lock()
	defer s.shareMu.Unlock()
	if ex, ok := s.ex.(sharer); ok {
		if err := ex.ShareDatabase(ctx, ContainerName(id), id, nil); err != nil && !errors.Is(err, executor.ErrNotFound) {
			return errors.Join(err, s.st.SetDBInstanceProblem(context.WithoutCancel(ctx), id, "", sharedProblem))
		}
	}
	return s.st.SetDBInstanceShared(ctx, id, false)
}

// syncShared makes the container of an instance a guest on the networks of its
// organisation's apps, or on none when it is not shared. An instance without a container
// has nothing to connect: its next start calls this again.
func (s *Service) syncShared(ctx context.Context, id string) error {
	s.shareMu.Lock()
	defer s.shareMu.Unlock()
	// Read under the lock: what is applied last must be what was decided last.
	d, err := s.st.GetDBInstance(ctx, id)
	if err != nil {
		return err
	}
	onShared, err := s.onSharedNetwork(ctx, d)
	if err != nil {
		return err
	}
	if onShared || shareable(d) != nil {
		return nil // never a guest anywhere; the store refuses to mark it as shared
	}
	var keys []string
	if d.Shared {
		org, err := s.st.ProjectOrg(ctx, d.ProjectID)
		if err != nil {
			return err
		}
		if keys, err = s.appNetworks(ctx, org); err != nil {
			return err
		}
	}
	ex, ok := s.ex.(sharer)
	if !ok {
		if d.Shared {
			return errors.New("this container host cannot connect a database to several networks")
		}
		return nil
	}
	if err := ex.ShareDatabase(ctx, ContainerName(id), id, keys); err != nil && !errors.Is(err, executor.ErrNotFound) {
		return err
	}
	return nil
}

// appNetworks lists the networks of an organisation's apps: the ones they are set to, and
// the ones their containers are on. The two differ while an app moved to another project,
// or to another network, runs on its old network until its next deployment.
func (s *Service) appNetworks(ctx context.Context, org string) ([]string, error) {
	apps, err := s.st.AppNetworks(ctx, org)
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, keys := range apps {
		for _, key := range keys {
			set[key] = true
		}
	}
	list, err := s.ex.ListContainers(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		if _, ours := apps[c.ResourceID]; ours && c.Kind == executor.KindApp && c.ProjectNetwork != "" {
			set[c.ProjectNetwork] = true
		}
	}
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys, nil
}

// reshare is syncShared, recording on a running instance whether it worked.
func (s *Service) reshare(ctx context.Context, id string) error {
	if err := s.syncShared(ctx, id); err != nil {
		return errors.Join(fmt.Errorf("connect it to the networks of the apps: %w", err), s.st.SetDBInstanceProblem(ctx, id, "", sharedProblem))
	}
	return s.st.SetDBInstanceProblem(ctx, id, sharedProblem, "")
}

// ShareWith connects the shared databases of a project's organisation to the networks its
// apps are on now. A deployment calls it once its container exists and before it starts,
// and again when the old ones are gone.
func (s *Service) ShareWith(ctx context.Context, projectID string) error {
	org, err := s.st.ProjectOrg(ctx, projectID)
	if err != nil {
		return err
	}
	if has, err := s.st.HasSharedDatabase(ctx, org); err != nil || !has {
		return err
	}
	list, err := s.st.ListDBInstances(store.WithOrg(ctx, org))
	if err != nil {
		return err
	}
	var errs []error
	for _, d := range list {
		if !d.Shared {
			continue
		}
		if err := s.reshare(ctx, d.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
			errs = append(errs, fmt.Errorf("database %s: %w", d.Name, err))
		}
	}
	return errors.Join(errs...)
}

// candidates are the databases an app's variables can name, by name.
type candidates struct {
	byName map[string][]store.DBInstance
	shared map[string]bool // the ones of this name are shared, not on the app's network
	closed map[string]bool // shared, but the app's own network cannot be opened to it
}

// reachable finds them: the databases on the app's network, then the shared ones of its
// organisation. One on the app's network hides the shared ones of the same name.
func reachable(ctx context.Context, st *store.Store, app store.App) (candidates, error) {
	out := candidates{byName: map[string][]store.DBInstance{}, shared: map[string]bool{}, closed: map[string]bool{}}
	// The organisation is the app's own, also in a background job, which has none.
	scoped, err := st.PeerScope(ctx, app.ProjectID)
	if err != nil {
		return out, err
	}
	list, err := st.ListDBInstances(scoped)
	if err != nil {
		return out, err
	}
	for _, d := range list {
		if store.SameNetwork(app.ProjectID, app.VPC, d.ProjectID, d.VPC) {
			out.byName[d.Name] = append(out.byName[d.Name], d)
		}
	}
	// The network of a legacy shared project is every organisation's: no database is
	// opened to it.
	private := true
	if app.VPC == nil {
		key, err := st.ProjectNetwork(scoped, app.ProjectID)
		if err != nil {
			return out, err
		}
		private = key != ""
	}
	for _, d := range list {
		if !d.Shared || len(out.byName[d.Name]) > 0 && !out.shared[d.Name] {
			continue
		}
		if !private {
			out.closed[d.Name] = true
			continue
		}
		out.shared[d.Name] = true
		out.byName[d.Name] = append(out.byName[d.Name], d)
	}
	return out, nil
}

// find is the database a reference to name means for the app.
func (c candidates) find(name, ref string) (store.DBInstance, error) {
	switch list := c.byName[name]; {
	case len(list) == 1:
		return list[0], nil
	case len(list) > 1 && c.shared[name]:
		return store.DBInstance{}, fmt.Errorf("%w: %d databases accessible from all projects are named %s; rename all but one (%s)", ErrReference, len(list), name, ref)
	case len(list) > 1:
		return store.DBInstance{}, fmt.Errorf("%w: %d databases on this network are named %s; rename all but one (%s)", ErrReference, len(list), name, ref)
	case c.closed[name]:
		return store.DBInstance{}, fmt.Errorf("database reference %s: %s is accessible from all projects, but this app is on the server's shared network; choose Isolated or a named network for the app, or give its project a private network", ref, name)
	}
	return store.DBInstance{}, fmt.Errorf("database reference %s does not exist on this network", ref)
}

// CheckReference tells whether ${db.NAME.…} in this app's variables means this instance.
func CheckReference(ctx context.Context, st *store.Store, app store.App, d store.DBInstance) error {
	c, err := reachable(ctx, st, app)
	if err != nil {
		return err
	}
	found, err := c.find(d.Name, "${db."+d.Name+"}")
	if err == nil && found.ID != d.ID {
		err = errors.New("another database named " + d.Name + " is on this app's network, and is the one its variables mean")
	}
	if err != nil && !errors.Is(err, ErrReference) {
		err = fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return err
}
