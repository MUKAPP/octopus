package op

import (
	"context"
	"time"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/extension"
	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/utils/log"
)

const relayLogCleanupRetention = 7 * 24 * time.Hour

// RelayLogCleanupTask removes old terminal memory records and legacy persisted logs.
// New relay logs are not written to SQLite, but old relay_logs rows can remain after upgrading.
func RelayLogCleanupTask() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	now := time.Now()
	cutoff := now.Add(-relayLogCleanupRetention)
	memoryRemoved := RelayLogStorePrune(cutoff)
	if err := cleanupLegacyRelayLogs(ctx, cutoff); err != nil {
		log.Errorf("relay log cleanup failed: %v", err)
	} else {
		log.Debugf("relay log cleanup completed: memory=%d, cutoff=%s", memoryRemoved, cutoff.Format(time.RFC3339))
	}

	if mgr := extension.DefaultManager(); mgr != nil && mgr.Audit() != nil {
		removed, err := mgr.Audit().CleanupOlderThan(ctx, cutoff.Unix())
		if err != nil {
			log.Errorf("extension audit cleanup failed: %v", err)
		} else {
			log.Debugf("extension audit cleanup completed: rows=%d, cutoff=%s", removed, cutoff.Format(time.RFC3339))
		}
	}
}

func cleanupLegacyRelayLogs(ctx context.Context, cutoff time.Time) error {
	return db.GetDB().WithContext(ctx).Where("time < ?", cutoff.Unix()).Delete(&model.RelayLog{}).Error
}
