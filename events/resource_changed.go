package events

import "go.laravel.com/broadcast"

// ResourceChanged notifies every connected browser in OrgID that a resource was created,
// updated, or removed, so pages and the sidebar refresh live over Reverb.
type ResourceChanged struct {
	OrgID    string `json:"-"`
	Resource string `json:"resource"`
	ID       string `json:"id,omitempty"`
}

func (e ResourceChanged) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{broadcast.Private("teams." + e.OrgID)}
}

func (ResourceChanged) BroadcastAs() string {
	return "resource.changed"
}

func (e ResourceChanged) BroadcastWhen() bool {
	return e.OrgID != ""
}
