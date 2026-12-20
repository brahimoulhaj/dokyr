package store

import (
	"path/filepath"
	"testing"
)

func TestAgentUpgradePreservesWorkloadSettings(t *testing.T) {
	ctx := t.Context()
	s, err := Open(filepath.Join(t.TempDir(), "upgrade.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// Dokyr v0.55.0 already shipped migrations through version 63.
	if _, err := s.migrate(ctx, 63); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `
INSERT INTO projects(id,name,created_at,updated_at) VALUES ('p','shop','now','now');
INSERT INTO apps(id,project_id,name,image,port,vpc,pending_vpc,created_at,updated_at)
VALUES ('a','p','web','nginx',80,'shop','next','now','now');
INSERT INTO db_instances(id,project_id,name,engine,version,database_name,username,credentials,vpc,swarm_service,require_volume,created_at,updated_at)
VALUES ('d','p','db','postgres','17','db','user','{}','shop',1,1,'now','now');
INSERT INTO volume_homes(volume,home) VALUES ('data','manager');`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		"SELECT 1 FROM apps WHERE id='a' AND vpc='shop' AND pending_vpc='next'",
		"SELECT 1 FROM db_instances WHERE id='d' AND vpc='shop' AND swarm_service=1 AND require_volume=1",
		"SELECT 1 FROM volume_homes WHERE volume='data' AND home='manager'",
		"SELECT 1 WHERE NOT EXISTS (SELECT oauth_token FROM agent_instances)",
		"SELECT 1 WHERE NOT EXISTS (SELECT cached_tokens FROM agent_usage)",
	} {
		var result int
		if err := s.db.QueryRowContext(ctx, query).Scan(&result); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
}
