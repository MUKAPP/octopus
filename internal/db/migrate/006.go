package migrate

import (
	"fmt"

	"github.com/bestruirui/octopus/internal/utils/snowflake"
	"gorm.io/gorm"
)

func init() {
	RegisterAfterAutoMigration(Migration{
		Version: 6,
		Up:      migrateResourceGenerations,
	})
}

// 006: backfill unique non-zero generation values for existing channels, groups, and api_keys,
// and normalize legacy extension_bindings.scope_generation compatibility.
func migrateResourceGenerations(db *gorm.DB) error {
	if db == nil {
		return fmt.Errorf("db is nil")
	}

	dialect := ""
	if db.Dialector != nil {
		dialect = db.Dialector.Name()
	}

	hasColumn := func(tx *gorm.DB, table, column string) (bool, error) {
		if dialect == "sqlite" {
			var name string
			if err := tx.Raw("SELECT name FROM pragma_table_info(?) WHERE name = ? LIMIT 1", table, column).
				Scan(&name).Error; err != nil {
				return false, fmt.Errorf("failed to check sqlite column %s.%s: %w", table, column, err)
			}
			return name == column, nil
		}
		return tx.Migrator().HasColumn(table, column), nil
	}

	return db.Transaction(func(tx *gorm.DB) error {
		tables := []string{"channels", "groups", "api_keys"}
		for _, table := range tables {
			if !tx.Migrator().HasTable(table) {
				continue
			}
			ok, err := hasColumn(tx, table, "generation")
			if err != nil {
				return err
			}
			if !ok {
				continue
			}

			type idGenRow struct {
				ID         int    `gorm:"column:id"`
				Generation *int64 `gorm:"column:generation"`
			}
			var rows []idGenRow
			if err := tx.Raw(fmt.Sprintf("SELECT id, generation FROM %s ORDER BY id ASC", table)).Scan(&rows).Error; err != nil {
				return fmt.Errorf("failed to query %s generations: %w", table, err)
			}

			seen := make(map[int64]struct{}, len(rows))
			for _, r := range rows {
				var current int64
				if r.Generation != nil {
					current = *r.Generation
				}
				_, dup := seen[current]
				if current <= 1 || dup {
					nextGen := snowflake.GenerateID()
					for {
						if _, exists := seen[nextGen]; !exists {
							break
						}
						nextGen = snowflake.GenerateID()
					}
					if err := tx.Exec(fmt.Sprintf("UPDATE %s SET generation = ? WHERE id = ?", table), nextGen, r.ID).Error; err != nil {
						return fmt.Errorf("failed to backfill %s.generation for id=%d: %w", table, r.ID, err)
					}
					seen[nextGen] = struct{}{}
					continue
				}
				seen[current] = struct{}{}
			}
		}

		if tx.Migrator().HasTable("extension_bindings") {
			ok, err := hasColumn(tx, "extension_bindings", "scope_generation")
			if err != nil {
				return err
			}
			if ok {
				// Keep unlocked legacy bindings at scope_generation = 0 so existing bindings are not invalidated.
				if err := tx.Exec("UPDATE extension_bindings SET scope_generation = 0 WHERE scope_generation IS NULL").Error; err != nil {
					return fmt.Errorf("failed to normalize extension_bindings.scope_generation: %w", err)
				}
			}
		}

		return nil
	})
}
