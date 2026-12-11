package feature_test

import (
	"testing"

	"go.laravel.com/broadcast"
	"go.laravel.com/broadcasttest"
	"go.laravel.com/event"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/events"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestResourceChangedBroadcastsToTheTeamPrivateChannel(t *testing.T) {
	client := tests.New(t)
	broadcasts := broadcasttest.New(client)

	if err := event.Dispatch(client.Context(), events.ResourceChanged{
		OrgID:    store.DefaultOrgID,
		Resource: "projects",
		ID:       "proj-1",
	}); err != nil {
		t.Fatal(err)
	}

	broadcasts.AssertBroadcasted(func(_ events.ResourceChanged, b broadcasttest.Broadcast) bool {
		return len(b.Channels) == 1 &&
			b.Channels[0] == broadcast.Private("teams."+store.DefaultOrgID) &&
			b.Name == "resource.changed" &&
			b.Payload()["resource"] == "projects" &&
			b.Payload()["id"] == "proj-1"
	})
}

func TestTeamChannelAuthorizationChecksMembership(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"BROADCAST_CONNECTION": "reverb",
		"REVERB_APP_ID":        "dokyr",
		"REVERB_APP_KEY":       "test-key",
		"REVERB_APP_SECRET":    "test-secret",
	}))
	owner := client.Create(factories.User)
	outsider := client.Create(factories.User)
	other, err := services.Store(client.Context()).CreateOrganization(client.Context(), "Acme", "acme", owner.ID)
	if err != nil {
		t.Fatal(err)
	}

	body := map[string]string{
		"socket_id":    "123.456",
		"channel_name": "private-teams." + other.ID,
	}

	// Guests are forbidden.
	client.PostJSON("/broadcasting/auth", body).AssertForbidden()

	// Members of the org are authorized.
	client.ActingAs(&owner).PostJSON("/broadcasting/auth", body).AssertOK()

	// Non-members are forbidden.
	client.ActingAs(&outsider).PostJSON("/broadcasting/auth", body).AssertForbidden()
}
