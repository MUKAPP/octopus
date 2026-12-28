package extension

import (
	"context"
	"testing"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/model"
	"gorm.io/gorm"
)

func TestTaskLeaseSQLiteBusySnapshot(t *testing.T) {
	initTestExtensionDB(t, "task-lease.db")
	ctx := context.Background()
	store := db.GetDB()
	mgr, err := NewManager(ctx, Options{Dir: t.TempDir(), DB: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Shutdown)
	const id = "test-scheduler"
	if err := store.Create(&model.Extension{ID: id, Enabled: true, Revision: 1}).Error; err != nil {
		t.Fatal(err)
	}
	rev := mgr.Snapshot().Revision
	task := ManifestTask{Name: "refresh", IntervalSeconds: 30}

	// 在读共享修订和首次写租约之间，让另一连接提交，真实触发 WAL 快照升级冲突。
	var collided bool
	if err := store.Callback().Create().Before("gorm:create").Register("test:lease_conflict", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*model.ExtensionTaskLease); !ok || collided {
			return
		}
		collided = true
		if err := store.Create(&model.ExtensionTaskLease{ExtensionID: id, TaskName: task.Name}).Error; err != nil {
			tx.AddError(err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	token, ok, err := mgr.claimTask(ctx, rev, 1, id, task, 500)
	if !collided || err != nil || !ok || token == "" {
		t.Fatalf("collision=%v admitted=%v err=%v", collided, ok, err)
	}
	mgr.releaseTask(id, task.Name, token)
	var lease model.ExtensionTaskLease
	if err := store.Where("extension_id = ? AND task_name = ?", id, task.Name).First(&lease).Error; err != nil {
		t.Fatal(err)
	}
	if lease.OwnerToken != "" || lease.LeaseExpiresAt != 0 || lease.NextRunAt == 0 {
		t.Fatal("release must clear ownership but preserve the interval")
	}
	if _, ok, err := mgr.claimTask(ctx, rev, 1, id, task, 500); err != nil || ok {
		t.Fatalf("same interval: admitted=%v err=%v", ok, err)
	}
}
