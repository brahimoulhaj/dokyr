package feature_test

import (
	"testing"

	"app/database/factories"
	"app/services"
	"app/tests"
)

func TestStorageRegistryAndMailRuntimeActions(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	admin := client.Create(factories.User.State(factories.Admin))
	maintainer := client.Create(factories.User.State(factories.Maintainer))
	st := services.Store(client.Context())
	stubS3Check(t, nil)

	// Storage: built-in object store toggle is admin-only; S3 connections CRUD works.
	client.ActingAs(&maintainer).PutJSON("/storage/object-store", map[string]any{
		"enabled": true,
		"domain":  "s3.example.test",
	}).AssertForbidden()
	client.ActingAs(&admin).PutJSON("/storage/object-store", map[string]any{
		"enabled": true,
		"domain":  "s3.example.test",
	}).AssertRedirect("/storage?tab=builtin")

	client.ActingAs(&maintainer).PostJSON("/storage/connections", map[string]any{
		"name":       "r2-prod",
		"endpoint":   "r2.example.test",
		"bucket":     "backups",
		"access_key": "ak",
		"secret_key": "sk",
		"use_ssl":    true,
		"path_style": true,
	}).AssertRedirect("/storage?tab=connections")

	conns, err := st.ListS3Connections(client.Context())
	if err != nil || len(conns) != 1 || conns[0].Name != "r2-prod" {
		t.Fatalf("unexpected s3 connections: %+v (%v)", conns, err)
	}
	client.ActingAs(&admin).Delete("/storage/connections/" + conns[0].ID).AssertRedirect("/storage?tab=connections")

	// Built-in registry: toggle is admin-only; token creation works.
	client.ActingAs(&maintainer).PutJSON("/registry/builtin", map[string]any{
		"enabled": true,
		"domain":  "reg.example.test",
	}).AssertForbidden()
	client.ActingAs(&admin).PutJSON("/registry/builtin", map[string]any{
		"enabled": true,
		"domain":  "reg.example.test",
	}).AssertRedirect("/registry/builtin")

	client.ActingAs(&maintainer).PostJSON("/registry/builtin/tokens", map[string]any{
		"name":  "ci-push",
		"scope": "push",
	}).AssertRedirect("/registry/builtin")
	tokens, err := st.ListRegistryTokens(client.Context())
	if err != nil || len(tokens) != 1 || tokens[0].Name != "ci-push" {
		t.Fatalf("unexpected registry tokens: %+v (%v)", tokens, err)
	}
	client.ActingAs(&admin).Delete("/registry/builtin/tokens/" + tokens[0].ID).AssertRedirect("/registry/builtin")

	// Mail server: install/disable is owner-only; domains are admin-only.
	client.ActingAs(&admin).PutJSON("/mail/server", map[string]any{
		"enabled":  true,
		"hostname": "mail.example.test",
	}).AssertForbidden()
	client.ActingAs(&owner).PutJSON("/mail/server", map[string]any{
		"enabled":  true,
		"hostname": "mail.example.test",
	}).AssertRedirect("/mail?tab=server")

	client.ActingAs(&maintainer).PostJSON("/mail/domains", map[string]any{
		"name": "example.test",
	}).AssertForbidden()
	client.ActingAs(&admin).PostJSON("/mail/domains", map[string]any{
		"name": "example.test",
	}).AssertRedirect("/mail?tab=domains")
	domains, err := st.ListMailDomains(client.Context())
	if err != nil || len(domains) != 1 || domains[0].Name != "example.test" {
		t.Fatalf("unexpected mail domains: %+v (%v)", domains, err)
	}
	client.ActingAs(&admin).Delete("/mail/domains/" + domains[0].ID).AssertRedirect("/mail?tab=domains")
}
