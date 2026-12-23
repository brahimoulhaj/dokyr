package feature_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/database/factories"
	"app/internal/deploy"
	"app/internal/executor/executortest"
	"app/internal/notify"
	"app/internal/store"
	"app/services"
	"app/tests"
)

// alertInbox is a webhook channel's receiver; it keeps the titles of the alerts it gets.
type alertInbox struct {
	mu     sync.Mutex
	titles []string
}

// newAlertInbox sends each event to the inbox by a rule for every target.
func newAlertInbox(t *testing.T, client *laraveltest.Client, rules ...store.AlertRule) *alertInbox {
	t.Helper()
	inbox := &alertInbox{}
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var alert struct{ Title string }
		_ = json.NewDecoder(r.Body).Decode(&alert)
		inbox.mu.Lock()
		defer inbox.mu.Unlock()
		inbox.titles = append(inbox.titles, alert.Title)
	}))
	t.Cleanup(server.Close)

	st := services.Store(client.Context())
	channel, err := st.CreateNotificationChannel(client.Context(), "ops", "webhook", map[string]string{"url": server.URL})
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range rules {
		rule.ChannelID, rule.Enabled = channel.ID, true
		if _, err := st.CreateAlertRule(client.Context(), rule); err != nil {
			t.Fatal(err)
		}
	}
	return inbox
}

func (i *alertInbox) assert(t *testing.T, want ...string) {
	t.Helper()
	i.mu.Lock()
	defer i.mu.Unlock()
	if !slices.Equal(i.titles, want) {
		t.Errorf("alerts = %q, want %q", i.titles, want)
	}
}

func alertApp(t *testing.T, client *laraveltest.Client, image string) store.App {
	t.Helper()
	st := services.Store(client.Context())
	project, err := st.CreateProject(client.Context(), "shop", "")
	if err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApp(client.Context(), project.ID, store.AppInput{Name: "web", Image: image, Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	return app
}

func TestAnEventRecordedByAHandlerSendsOneAlert(t *testing.T) {
	record := func(r *web.Request) *web.Response {
		for _, action := range []string{"backup.failed", "app.create"} {
			event := store.Event{Actor: "system", Action: action, TargetType: "database", TargetName: "orders"}
			if err := services.Store(r).AddEvent(r, event); err != nil {
				return web.Fail(err)
			}
		}
		return web.NoContent()
	}
	client := tests.New(t, laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		api := options.Routes.API
		options.Routes.API = func(route *routing.Router, cfg *config.Config) {
			api(route, cfg)
			route.Post("/test/events", record)
		}
	}))
	inbox := newAlertInbox(t, client, store.AlertRule{Event: "backup.failed"})

	client.PostJSON("/api/test/events", nil).AssertNoContent()

	inbox.assert(t, "Backup failed: orders")
}

func TestAnEventRecordedByAnEngineSendsOneAlert(t *testing.T) {
	client := tests.New(t)
	maintainer := client.Create(factories.User.State(factories.Maintainer))
	app := alertApp(t, client, "registry.test/missing:1")
	inbox := newAlertInbox(t, client, store.AlertRule{Event: "deployment.failed"}, store.AlertRule{Event: "deployment.succeeded"})
	deployer := deploy.New(client.Context(), deploy.Options{
		Store: services.Store(client.Context()), Executor: executortest.New(), DataDir: t.TempDir(),
		Log: slog.New(slog.DiscardHandler), RetryDelays: []time.Duration{time.Millisecond},
	})
	services.From(client.Context()).Deployer = deployer

	client.ActingAs(&maintainer).PostJSON("/projects/"+app.ProjectID+"/apps/"+app.ID+"/deploy", nil)
	deployer.Wait()
	client.Get("/up") // the client waits for background work after a request

	inbox.assert(t, "Deployment failed: web")
}

func TestUsageAlertsAreSentOnceByTheHTTPServer(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	app := alertApp(t, client, "nginx:1")
	inbox := newAlertInbox(t, client, store.AlertRule{Event: notify.UsageCPU, Threshold: 1, Duration: 60})
	for age := range 6 {
		at := time.Now().Add(-time.Duration(age) * 10 * time.Second).Unix()
		if err := services.Store(ctx).AddMetricSamples(ctx, at, []store.MetricSample{{Kind: "app", ResourceID: app.ID, CPU: 1.5}}); err != nil {
			t.Fatal(err)
		}
	}

	for range 2 {
		if err := client.Tick(services.WatchAlerts.Name); err != nil {
			t.Fatal(err)
		}
	}
	inbox.assert(t, "High CPU: web")

	for kind, want := range map[laravel.HostKind]bool{laravel.HostServer: true, laravel.HostWorker: false, laravel.HostCommand: false} {
		if got := services.WatchAlerts.When(laravel.Host{Kind: kind}); got != want {
			t.Errorf("host kind %v runs the watchers: %v, want %v", kind, got, want)
		}
	}
}
