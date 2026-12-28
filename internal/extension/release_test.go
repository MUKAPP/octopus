package extension

import (
	"context"
	"fmt"
	"testing"

	"github.com/bestruirui/octopus/internal/db"
)

func TestReleaseFailureAndRollbackPreserveEffectiveConfig(t *testing.T) {
	initTestExtensionDB(t, "rollback.db")
	ctx := context.Background()
	dir := t.TempDir()
	mgr, err := NewManager(ctx, Options{Dir: dir, DB: db.GetDB()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Shutdown)
	const id = "rollback-test"
	const manifest = `apiVersion: octopus.extension/v1
kind: Extension
metadata: {id: rollback-test, name: Rollback, version: %s}
runtime: {type: javascript, entrypoint: main.js}
permissions: [config.read, route.filter]
hooks: [beforeDispatch]
config: {limit: 1}
configSchema:
  type: object
  properties:
    limit: {type: integer}
`
	const pass = `defineExtension({hooks:{beforeDispatch(ctx){return ctx.pass()}}})`
	install := func(version, script string, rev int64, perms ...Permission) error {
		writeTestPkg(t, dir, id, version, fmt.Sprintf(manifest, version), script)
		_, err := mgr.Install(ctx, InstallInput{ID: id, Version: version, ExpectedRevision: &rev, Enable: true, GrantedPermissions: perms})
		return err
	}
	if err := install("1.0.0", pass, 0, PermConfigRead, PermRouteFilter); err != nil {
		t.Fatal(err)
	}
	saved, err := mgr.UpdateConfig(ctx, id, map[string]any{"limit": 7}, mgr.Snapshot().Extensions[id].Record.Revision)
	if err != nil {
		t.Fatal(err)
	}
	before := mgr.Snapshot()
	if err := install("1.1.0", `defineExtension({hooks:{beforeDispatch(){throw Error("trial failed")}}})`, saved.Revision, PermConfigRead); err == nil {
		t.Fatal("broken candidate accepted")
	}
	if mgr.Snapshot() != before {
		t.Fatal("failed trial published a new snapshot")
	}
	if err := install("2.0.0", pass, saved.Revision, PermConfigRead); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Rollback(ctx, id, "1.0.0", mgr.Snapshot().Extensions[id].Record.Revision); err != nil {
		t.Fatal(err)
	}
	active := mgr.Snapshot().Extensions[id]
	if !active.Available || active.Record.Version != "1.0.0" || active.Record.ConfigJSON != saved.ConfigJSON || !active.GrantedPermissions.Has(PermConfigRead) || active.GrantedPermissions.Has(PermRouteFilter) {
		t.Fatalf("rollback: version=%s config=%s permissions=%v", active.Record.Version, active.Record.ConfigJSON, active.GrantedPermissions)
	}
}
