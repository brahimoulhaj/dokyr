package database

import (
	"context"

	"panel/internal/store"
)

// Why the variables of an app cannot name a database.
const (
	// ProblemNetwork: the two are on different networks.
	ProblemNetwork = "network"
	// ProblemName: another database of the same name is the one the app would get, or neither
	// is as the two cannot be told apart.
	ProblemName = "name"
	// ProblemShared: the database is accessible from all projects, but not from the server's
	// shared network, which the app is on.
	ProblemShared = "shared_network"
)

// AppAccess is a database as one app sees it: whether the app's variables can name it once
// deployed and, when they cannot, what would let them.
type AppAccess struct {
	store.DBInstance
	Problem string // empty when the app reaches it
	// Join is the network the app would reach it from, "@project" for its project's own.
	Join *string
	// CanShare says that opening it to all projects would do.
	CanShare bool
}

// AccessFrom lists the databases of the app's organisation as the app sees them on the
// network its next deployment puts it on.
func (s *Service) AccessFrom(ctx context.Context, app store.App) ([]AppAccess, error) {
	app = app.ApplyPendingVPC()
	scoped, err := s.st.PeerScope(ctx, app.ProjectID)
	if err != nil {
		return nil, err
	}
	project, err := s.st.GetProject(scoped, app.ProjectID)
	if err != nil {
		return nil, err
	}
	list, err := s.st.ListDBInstances(scoped)
	if err != nil {
		return nil, err
	}
	now, err := reachable(ctx, s.st, app)
	if err != nil {
		return nil, err
	}
	// What the app would reach from another network, by the network.
	from := map[string]candidates{}
	names := func(c candidates, d store.DBInstance) bool {
		found, err := c.find(d.Name, "")
		return err == nil && found.ID == d.ID
	}
	out := make([]AppAccess, 0, len(list))
	for _, d := range list {
		a := AppAccess{DBInstance: d}
		switch {
		case names(now, d):
		case d.Shared && now.closed[d.Name] && len(now.byName[d.Name]) == 0:
			a.Problem = ProblemShared
		case d.Shared || store.SameNetwork(app.ProjectID, app.VPC, d.ProjectID, d.VPC):
			a.Problem = ProblemName
		default:
			a.Problem = ProblemNetwork
			join := d.VPC
			if d.VPC == nil && d.ProjectID == app.ProjectID && project.OwnNetwork() {
				own := store.ProjectVPC
				join = &own
			}
			if join != nil && *join != "" {
				there, ok := from[*join]
				if !ok {
					moved := app
					moved.PendingVPC = join
					if there, err = reachable(ctx, s.st, moved.ApplyPendingVPC()); err != nil {
						return nil, err
					}
					from[*join] = there
				}
				if names(there, d) {
					a.Join = join
				}
			}
			// A guest on the app's network, which must be private and have no other of the name.
			onShared, err := s.onSharedNetwork(scoped, d)
			if err != nil {
				return nil, err
			}
			appPrivate := app.VPC != nil || project.OwnNetwork()
			a.CanShare = !onShared && shareable(d) == nil && appPrivate && len(now.byName[d.Name]) == 0
		}
		out = append(out, a)
	}
	return out, nil
}

// ReferenceTo is what stands for a database of an instance in ${db.….URL}: the name of the
// instance alone for the one it was created with. false for a name no reference can hold.
func ReferenceTo(d store.DBInstance, name string) (string, bool) {
	if name == d.DatabaseName {
		return d.Name, true
	}
	ref := d.Name + "." + name
	match := dbRef.FindStringSubmatch("${db." + ref + ".URL}")
	return ref, match != nil && match[0] == "${db."+ref+".URL}" && match[2] == name
}

// ConnectionField tells whether a connection has this field, as in ${db.main.HOST}.
func ConnectionField(field string) bool {
	_, ok := Connection(store.DBInstance{}, nil)[field]
	return ok
}
