package migrate

import (
	"testing"

	"github.com/bestruirui/octopus/internal/model"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestMigrate006BackfillGenerationsAndBindingCompat(t *testing.T) {
	conn, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}

	if err := conn.Exec(`CREATE TABLE channels (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE, type TEXT)`).Error; err != nil {
		t.Fatalf("create legacy channels: %v", err)
	}
	if err := conn.Exec(`CREATE TABLE groups (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE, mode INTEGER NOT NULL)`).Error; err != nil {
		t.Fatalf("create legacy groups: %v", err)
	}
	if err := conn.Exec(`CREATE TABLE api_keys (id INTEGER PRIMARY KEY, name TEXT NOT NULL, api_key TEXT NOT NULL)`).Error; err != nil {
		t.Fatalf("create legacy api_keys: %v", err)
	}
	if err := conn.Exec(`CREATE TABLE extension_bindings (id INTEGER PRIMARY KEY, extension_id TEXT NOT NULL, scope_type TEXT NOT NULL, scope_id TEXT NOT NULL)`).Error; err != nil {
		t.Fatalf("create legacy extension_bindings: %v", err)
	}

	if err := conn.Exec(`INSERT INTO channels (id, name, type) VALUES (1, 'c1', 'openai/chat_completions'), (2, 'c2', 'openai/chat_completions')`).Error; err != nil {
		t.Fatalf("insert channels: %v", err)
	}
	if err := conn.Exec(`INSERT INTO groups (id, name, mode) VALUES (1, 'g1', 1), (2, 'g2', 1)`).Error; err != nil {
		t.Fatalf("insert groups: %v", err)
	}
	if err := conn.Exec(`INSERT INTO api_keys (id, name, api_key) VALUES (1, 'k1', 'sk-1'), (2, 'k2', 'sk-2')`).Error; err != nil {
		t.Fatalf("insert api_keys: %v", err)
	}
	if err := conn.Exec(`INSERT INTO extension_bindings (id, extension_id, scope_type, scope_id) VALUES (1, 'ext-a', 'channel', '1')`).Error; err != nil {
		t.Fatalf("insert binding: %v", err)
	}

	if err := conn.AutoMigrate(&model.Channel{}, &model.Group{}, &model.APIKey{}, &model.ExtensionBinding{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}

	if err := migrateResourceGenerations(conn); err != nil {
		t.Fatalf("migrateResourceGenerations: %v", err)
	}

	assertUniqueGenerations := func(table string) {
		t.Helper()
		var gens []int64
		if err := conn.Raw("SELECT generation FROM " + table + " ORDER BY id ASC").Scan(&gens).Error; err != nil {
			t.Fatalf("query %s generations: %v", table, err)
		}
		if len(gens) != 2 {
			t.Fatalf("expected 2 rows in %s, got %d", table, len(gens))
		}
		if gens[0] <= 1 || gens[1] <= 1 || gens[0] == gens[1] {
			t.Fatalf("expected unique >1 generations in %s, got %v", table, gens)
		}
	}

	assertUniqueGenerations("channels")
	assertUniqueGenerations("groups")
	assertUniqueGenerations("api_keys")

	var scopeGen int64
	if err := conn.Raw("SELECT scope_generation FROM extension_bindings WHERE id = 1").Scan(&scopeGen).Error; err != nil {
		t.Fatalf("query scope_generation: %v", err)
	}
	if scopeGen != 0 {
		t.Fatalf("expected legacy binding scope_generation=0, got %d", scopeGen)
	}
}
