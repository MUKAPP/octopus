package extension

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bestruirui/octopus/internal/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	MaxKVValueBytes     = 64 << 10
	MaxKVKeysPerExt     = 1000
	defaultLeaseSeconds = 300
)

// QuotaStatus 表示单次配额预留明细的状态机取值。
type QuotaStatus string

const (
	QuotaReserved   QuotaStatus = "reserved"
	QuotaCharged    QuotaStatus = "charged"
	QuotaCompleted  QuotaStatus = "completed"
	QuotaFailed     QuotaStatus = "failed"
	QuotaUnknown    QuotaStatus = "unknown"
	QuotaRolledBack QuotaStatus = "rolled_back"
)

// ReserveQuotaInput 描述一次原子预留请求。
type ReserveQuotaInput struct {
	ExtensionID     string
	QuotaScopeID    string
	SessionRef      string
	MaxCalls        int64
	RequestID       int64
	ChannelID       int
	ChannelKeyID    int
	LeaseTTLSeconds int
	DispatchID      string
}

// QuotaLease 表示已成功预留、尚未发送的一次发送配额凭证。
type QuotaLease struct {
	DispatchID   string
	ExtensionID  string
	QuotaScopeID string
	SessionRef   string
	Charged      bool
	Settled      bool
}

// StateStore 管理扩展私有 KV 与跨数据库（SQLite/MySQL/PostgreSQL）原子配额账本。
type StateStore struct {
	db            *gorm.DB
	sqliteWriteMu sync.Mutex
	nowFunc       func() time.Time
	metrics       *MetricsCollector
}

// NewStateStore 构造绑定指定 DB 的状态存储。
func NewStateStore(db *gorm.DB) *StateStore {
	return &StateStore{
		db:      db,
		nowFunc: time.Now,
	}
}

func (s *StateStore) setMetrics(m *MetricsCollector) {
	if s != nil {
		s.metrics = m
	}
}

func (s *StateStore) isSQLite() bool {
	return s.db != nil && s.db.Dialector != nil && s.db.Dialector.Name() == "sqlite"
}

func (s *StateStore) withWriteLock(ctx context.Context, fn func() error) error {
	if s.isSQLite() {
		s.sqliteWriteMu.Lock()
		defer s.sqliteWriteMu.Unlock()
		return retrySQLiteBusy(ctx, true, fn)
	}
	return fn()
}

// ComputeSessionRef 生成隔离的会话摘要引用，不在数据库中保存明文会话 ID。
func ComputeSessionRef(extensionID, quotaScopeID, rawSessionID string) string {
	h := sha256.New()
	_, _ = h.Write([]byte("octopus-ext-session-v1\x00"))
	_, _ = h.Write([]byte(extensionID))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(quotaScopeID))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(rawSessionID))
	return hex.EncodeToString(h.Sum(nil))
}

// KVGet 读取按 (extensionID, scope, key) 隔离的键值（自动过滤过期条目）。
func (s *StateStore) KVGet(ctx context.Context, extensionID, scope, key string) (any, int64, bool, error) {
	if err := validateKVIdentifiers(extensionID, scope, key); err != nil {
		return nil, 0, false, err
	}
	var row model.ExtensionKV
	err := s.db.WithContext(ctx).
		Where("extension_id = ? AND scope = ? AND kv_key = ?", extensionID, scope, key).
		First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, 0, false, nil
		}
		return nil, 0, false, err
	}
	if row.ExpiresAt != nil && *row.ExpiresAt <= s.nowFunc().Unix() {
		return nil, 0, false, nil
	}
	var val any
	if err := json.Unmarshal([]byte(row.ValueJSON), &val); err != nil {
		return nil, 0, false, err
	}
	return val, row.Version, true, nil
}

// 同一扩展的所有作用域共用一个容量锁，必须在读取键和计数之前取得，持有至提交。
func (s *StateStore) withKVWrite(ctx context.Context, extensionID string, write func(*gorm.DB) error) error {
	db := s.db.WithContext(ctx)
	if s.isSQLite() {
		return s.withWriteLock(ctx, func() error { return db.Transaction(write) })
	}

	// 用已安装扩展的主键行串行化跨进程写入。读已提交保证等锁后能看见前一个事务的写入。
	return db.Transaction(func(tx *gorm.DB) error {
		var ext model.Extension
		if err := tx.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).
			Select("id").Where("id = ?", extensionID).Take(&ext).Error; err != nil {
			return err
		}
		return write(tx)
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
}

// 新键和重新启用的过期键都占用一个名额，所有作用域共用扩展上限。
func checkKVCapacity(tx *gorm.DB, extensionID string, now int64) error {
	var count int64
	if err := tx.Model(&model.ExtensionKV{}).
		Where("extension_id = ? AND (expires_at IS NULL OR expires_at > ?)", extensionID, now).
		Count(&count).Error; err != nil {
		return err
	}
	if count >= MaxKVKeysPerExt {
		return fmt.Errorf("kv key limit %d reached for extension %s", MaxKVKeysPerExt, extensionID)
	}
	return nil
}

// KVPut 写入私有键值并递增版本号。
func (s *StateStore) KVPut(ctx context.Context, extensionID, scope, key string, value any, ttlSeconds int64) (int64, error) {
	_, version, err := s.writeKV(ctx, extensionID, scope, key, nil, value, ttlSeconds)
	return version, err
}

// KVDelete 删除私有键值。
func (s *StateStore) KVDelete(ctx context.Context, extensionID, scope, key string) error {
	if err := validateKVIdentifiers(extensionID, scope, key); err != nil {
		return err
	}
	return s.withWriteLock(ctx, func() error {
		return s.db.WithContext(ctx).
			Where("extension_id = ? AND scope = ? AND kv_key = ?", extensionID, scope, key).
			Delete(&model.ExtensionKV{}).Error
	})
}

// KVCompareAndSwap 仅在当前版本等于 expectedVersion 时更新（expectedVersion == 0 表示仅在键不存在或已过期时创建）。
func (s *StateStore) KVCompareAndSwap(ctx context.Context, extensionID, scope, key string, expectedVersion int64, value any, ttlSeconds int64) (bool, int64, error) {
	return s.writeKV(ctx, extensionID, scope, key, &expectedVersion, value, ttlSeconds)
}

// Put 和 CAS 共用加锁、过期判断与容量检查；expectedVersion 为 nil 表示无条件写入。
func (s *StateStore) writeKV(ctx context.Context, extensionID, scope, key string, expectedVersion *int64, value any, ttlSeconds int64) (bool, int64, error) {
	if err := validateKVIdentifiers(extensionID, scope, key); err != nil {
		return false, 0, err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return false, 0, err
	}
	if len(raw) > MaxKVValueBytes {
		return false, 0, fmt.Errorf("kv value size %d exceeds limit %d", len(raw), MaxKVValueBytes)
	}
	swapped := false
	var currentVer int64
	err = s.withKVWrite(ctx, extensionID, func(tx *gorm.DB) error {
		swapped = false
		currentVer = 0
		now := s.nowFunc().Unix()
		var expiresAt *int64
		if ttlSeconds > 0 {
			exp := now + ttlSeconds
			expiresAt = &exp
		}

		var existing model.ExtensionKV
		findErr := tx.Where("extension_id = ? AND scope = ? AND kv_key = ?", extensionID, scope, key).First(&existing).Error
		missing := errors.Is(findErr, gorm.ErrRecordNotFound)
		if findErr != nil && !missing {
			return findErr
		}
		if missing || (existing.ExpiresAt != nil && *existing.ExpiresAt <= now) {
			if expectedVersion != nil && *expectedVersion != 0 {
				return nil
			}
			if err := checkKVCapacity(tx, extensionID, now); err != nil {
				return err
			}
		} else if expectedVersion != nil && existing.Version != *expectedVersion {
			currentVer = existing.Version
			return nil
		}
		if missing {
			row := model.ExtensionKV{
				ExtensionID: extensionID,
				Scope:       scope,
				Key:         key,
				ValueJSON:   string(raw),
				Version:     1,
				ExpiresAt:   expiresAt,
				UpdatedAt:   now,
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			swapped = true
			currentVer = 1
			return nil
		}
		nextVer := existing.Version + 1
		res := tx.Model(&model.ExtensionKV{}).
			Where("id = ? AND version = ?", existing.ID, existing.Version).
			Updates(map[string]any{
				"value_json": string(raw),
				"version":    nextVer,
				"expires_at": expiresAt,
				"updated_at": now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 1 {
			swapped = true
			currentVer = nextVer
		} else if expectedVersion == nil {
			return errors.New("kv concurrent update conflict")
		} else {
			currentVer = existing.Version
		}
		return nil
	})
	return swapped, currentVer, err
}

func validateKVIdentifiers(extensionID, scope, key string) error {
	if strings.TrimSpace(extensionID) == "" || len(extensionID) > 128 {
		return errors.New("invalid extension id")
	}
	if strings.TrimSpace(scope) == "" || len(scope) > 128 {
		return errors.New("invalid kv scope")
	}
	if strings.TrimSpace(key) == "" || len(key) > 191 {
		return errors.New("invalid kv key")
	}
	return nil
}

// ReserveQuota 在短事务内原子预留一次发送额度；成功返回 lease 和 allowed=true。
func (s *StateStore) ReserveQuota(ctx context.Context, in ReserveQuotaInput) (*QuotaLease, bool, error) {
	if in.ExtensionID == "" || in.QuotaScopeID == "" || in.SessionRef == "" || in.MaxCalls <= 0 {
		return nil, false, errors.New("invalid reserve quota input")
	}
	ttl := in.LeaseTTLSeconds
	if ttl <= 0 {
		ttl = defaultLeaseSeconds
	}
	dispatchID := strings.TrimSpace(in.DispatchID)
	if dispatchID == "" {
		dispatchID = uuid.NewString()
	}
	now := s.nowFunc().Unix()
	leaseExpires := now + int64(ttl)

	var lease *QuotaLease
	allowed := false
	err := s.withWriteLock(ctx, func() error {
		lease = nil
		allowed = false
		return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			// 先回收同一会话下已过期且尚未进入发送边界的 reserved 租约。
			if _, err := reclaimExpiredForSessionTx(tx, in.ExtensionID, in.QuotaScopeID, in.SessionRef, now); err != nil {
				return err
			}

			stateRow := model.ExtensionSessionState{
				ExtensionID:  in.ExtensionID,
				QuotaScopeID: in.QuotaScopeID,
				SessionRef:   in.SessionRef,
				Status:       "active",
				CreatedAt:    now,
				UpdatedAt:    now,
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{
					{Name: "extension_id"},
					{Name: "quota_scope_id"},
					{Name: "session_ref"},
				},
				DoNothing: true,
			}).Create(&stateRow).Error; err != nil {
				return err
			}

			res := tx.Model(&model.ExtensionSessionState{}).
				Where("extension_id = ? AND quota_scope_id = ? AND session_ref = ? AND (charged_calls + reserved_calls) < ?",
					in.ExtensionID, in.QuotaScopeID, in.SessionRef, in.MaxCalls).
				Updates(map[string]any{
					"reserved_calls": gorm.Expr("reserved_calls + 1"),
					"updated_at":     now,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				allowed = false
				return nil
			}

			reservation := model.ExtensionQuotaReservation{
				DispatchID:     dispatchID,
				ExtensionID:    in.ExtensionID,
				QuotaScopeID:   in.QuotaScopeID,
				SessionRef:     in.SessionRef,
				RequestID:      in.RequestID,
				ChannelID:      in.ChannelID,
				ChannelKeyID:   in.ChannelKeyID,
				Status:         string(QuotaReserved),
				LeaseExpiresAt: leaseExpires,
				CreatedAt:      now,
				UpdatedAt:      now,
			}
			if err := tx.Create(&reservation).Error; err != nil {
				return err
			}
			allowed = true
			lease = &QuotaLease{
				DispatchID:   dispatchID,
				ExtensionID:  in.ExtensionID,
				QuotaScopeID: in.QuotaScopeID,
				SessionRef:   in.SessionRef,
			}
			return nil
		})
	})
	if err != nil {
		return nil, false, err
	}
	return lease, allowed, nil
}

var errQuotaLeaseUnavailable = errors.New("quota lease expired or already consumed")

// 使用同一比较器锁定账本，不依赖数据库的字符串排序规则或明细返回顺序。
func sortQuotaLedgers(rows []model.ExtensionQuotaReservation) {
	slices.SortFunc(rows, func(a, b model.ExtensionQuotaReservation) int {
		return cmp.Or(strings.Compare(a.ExtensionID, b.ExtensionID), strings.Compare(a.QuotaScopeID, b.QuotaScopeID), strings.Compare(a.SessionRef, b.SessionRef))
	})
}

// ChargeQuota 在同一事务内扣减一次发送涉及的所有租约，只有提交成功才允许发包。
func (s *StateStore) ChargeQuota(ctx context.Context, dispatchIDs ...string) (bool, error) {
	if len(dispatchIDs) == 0 {
		return false, errors.New("no quota leases to charge")
	}
	for _, id := range dispatchIDs {
		if id == "" {
			return false, errors.New("empty dispatch id")
		}
	}
	err := s.withWriteLock(ctx, func() error {
		return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			// 不同发送可能以不同顺序匹配同一组账本，按固定顺序更新计数行。
			var rows []model.ExtensionQuotaReservation
			if err := tx.Where("dispatch_id IN ?", dispatchIDs).Find(&rows).Error; err != nil {
				return err
			}
			if len(rows) != len(dispatchIDs) {
				return errors.New("missing or duplicate quota dispatch id")
			}
			now := s.nowFunc().Unix()
			res := tx.Model(&model.ExtensionQuotaReservation{}).
				Where("dispatch_id IN ? AND status = ? AND lease_expires_at >= ?", dispatchIDs, string(QuotaReserved), now).
				Updates(map[string]any{
					"status":     string(QuotaCharged),
					"updated_at": now,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != int64(len(rows)) {
				// 即使只有一份租约失效，也必须回滚其他行的状态转换。
				return errQuotaLeaseUnavailable
			}
			sortQuotaLedgers(rows)
			for _, row := range rows {
				upd := tx.Model(&model.ExtensionSessionState{}).
					Where("extension_id = ? AND quota_scope_id = ? AND session_ref = ? AND reserved_calls > 0",
						row.ExtensionID, row.QuotaScopeID, row.SessionRef).
					Updates(map[string]any{
						"reserved_calls": gorm.Expr("reserved_calls - 1"),
						"charged_calls":  gorm.Expr("charged_calls + 1"),
						"updated_at":     now,
					})
				if upd.Error != nil {
					return upd.Error
				}
				if upd.RowsAffected != 1 {
					return errors.New("failed to transition session quota counter to charged")
				}
			}
			return nil
		})
	})
	if errors.Is(err, errQuotaLeaseUnavailable) {
		return false, nil
	}
	if err == nil && s.metrics != nil {
		s.metrics.RecordQuotaCharge(int64(len(dispatchIDs)))
	}
	return err == nil, err
}

// SettleQuota 将已扣额的发送记录结算为 completed / failed / unknown，绝不退回 charged_calls。
// 租约过期形成的 unknown 可由迟到的已知结果结算，已有 completed / failed 不再改写。
func (s *StateStore) SettleQuota(ctx context.Context, dispatchID string, status QuotaStatus) error {
	if dispatchID == "" {
		return nil
	}
	if status != QuotaCompleted && status != QuotaFailed && status != QuotaUnknown {
		return fmt.Errorf("invalid settle quota status: %q", status)
	}
	fromStatuses := []string{string(QuotaCharged)}
	if status != QuotaUnknown {
		fromStatuses = append(fromStatuses, string(QuotaUnknown))
	}
	now := s.nowFunc().Unix()
	settled := false
	err := s.withWriteLock(ctx, func() error {
		settled = false
		return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var row model.ExtensionQuotaReservation
			if err := tx.Where("dispatch_id = ?", dispatchID).First(&row).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return nil
				}
				return err
			}
			res := tx.Model(&model.ExtensionQuotaReservation{}).
				Where("dispatch_id = ? AND status IN ?", dispatchID, fromStatuses).
				Updates(map[string]any{
					"status":     string(status),
					"updated_at": now,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 1 {
				settled = true
				if status == QuotaCompleted {
					if err := tx.Model(&model.ExtensionSessionState{}).
						Where("extension_id = ? AND quota_scope_id = ? AND session_ref = ?",
							row.ExtensionID, row.QuotaScopeID, row.SessionRef).
						Updates(map[string]any{
							"completed_calls": gorm.Expr("completed_calls + 1"),
							"updated_at":      now,
						}).Error; err != nil {
						return err
					}
				}
			}
			return nil
		})
	})
	if err == nil && settled && s.metrics != nil {
		s.metrics.RecordQuotaSettlement(status, false)
	}
	return err
}

// RollbackQuota 仅回收仍处于 reserved（确定未发送）的预留。
func (s *StateStore) RollbackQuota(ctx context.Context, dispatchID string) (bool, error) {
	if dispatchID == "" {
		return false, nil
	}
	now := s.nowFunc().Unix()
	rolledBack := false
	err := s.withWriteLock(ctx, func() error {
		rolledBack = false
		return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var row model.ExtensionQuotaReservation
			if err := tx.Where("dispatch_id = ?", dispatchID).First(&row).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return nil
				}
				return err
			}
			res := tx.Model(&model.ExtensionQuotaReservation{}).
				Where("dispatch_id = ? AND status = ?", dispatchID, string(QuotaReserved)).
				Updates(map[string]any{
					"status":     string(QuotaRolledBack),
					"updated_at": now,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return nil
			}
			if err := tx.Model(&model.ExtensionSessionState{}).
				Where("extension_id = ? AND quota_scope_id = ? AND session_ref = ? AND reserved_calls > 0",
					row.ExtensionID, row.QuotaScopeID, row.SessionRef).
				Updates(map[string]any{
					"reserved_calls": gorm.Expr("reserved_calls - 1"),
					"updated_at":     now,
				}).Error; err != nil {
				return err
			}
			rolledBack = true
			return nil
		})
	})
	return rolledBack, err
}

func reclaimExpiredForSessionTx(tx *gorm.DB, extensionID, quotaScopeID, sessionRef string, now int64) (int64, error) {
	var expired []model.ExtensionQuotaReservation
	if err := tx.Where("extension_id = ? AND quota_scope_id = ? AND session_ref = ? AND status = ? AND lease_expires_at < ?",
		extensionID, quotaScopeID, sessionRef, string(QuotaReserved), now).
		Find(&expired).Error; err != nil {
		return 0, err
	}
	var reclaimed int64
	for _, row := range expired {
		res := tx.Model(&model.ExtensionQuotaReservation{}).
			Where("id = ? AND status = ? AND lease_expires_at < ?", row.ID, string(QuotaReserved), now).
			Updates(map[string]any{
				"status":     string(QuotaRolledBack),
				"updated_at": now,
			})
		if res.Error != nil {
			return reclaimed, res.Error
		}
		if res.RowsAffected != 1 {
			continue
		}
		if err := tx.Model(&model.ExtensionSessionState{}).
			Where("extension_id = ? AND quota_scope_id = ? AND session_ref = ? AND reserved_calls > 0",
				row.ExtensionID, row.QuotaScopeID, row.SessionRef).
			Updates(map[string]any{
				"reserved_calls": gorm.Expr("reserved_calls - 1"),
				"updated_at":     now,
			}).Error; err != nil {
			return reclaimed, err
		}
		reclaimed++
	}
	return reclaimed, nil
}

// ReclaimExpiredLeases 处理过期租约：未发送的 reserved 回滚，已扣额的 charged 标为 unknown。
// 返回已处理的记录数；仅 reserved 释放预留，charged 绝不退款。状态条件与发送、结算竞争安全。
func (s *StateStore) ReclaimExpiredLeases(ctx context.Context) (int64, error) {
	now := s.nowFunc().Unix()
	var total int64
	err := s.withWriteLock(ctx, func() error {
		total = 0
		return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var expired []model.ExtensionQuotaReservation
			if err := tx.Where("status IN ? AND lease_expires_at < ?", []string{string(QuotaReserved), string(QuotaCharged)}, now).
				Order("id").Limit(200).Find(&expired).Error; err != nil {
				return err
			}
			var rolledBack []model.ExtensionQuotaReservation
			for _, row := range expired {
				nextStatus := QuotaRolledBack
				if row.Status == string(QuotaCharged) {
					nextStatus = QuotaUnknown
				}
				res := tx.Model(&model.ExtensionQuotaReservation{}).
					Where("id = ? AND status = ? AND lease_expires_at < ?", row.ID, row.Status, now).
					Updates(map[string]any{
						"status":     string(nextStatus),
						"updated_at": now,
					})
				if res.Error != nil {
					return res.Error
				}
				if res.RowsAffected != 1 {
					continue
				}
				if row.Status == string(QuotaReserved) {
					rolledBack = append(rolledBack, row)
				}
				total++
			}
			// 先锁本批全部明细，再锁计数行，与结算保持明细 -> 计数的顺序。
			// 否则混合 reserved / charged 回收可能与迟到结算互相等待。
			sortQuotaLedgers(rolledBack)
			for _, row := range rolledBack {
				if err := tx.Model(&model.ExtensionSessionState{}).
					Where("extension_id = ? AND quota_scope_id = ? AND session_ref = ? AND reserved_calls > 0",
						row.ExtensionID, row.QuotaScopeID, row.SessionRef).
					Updates(map[string]any{
						"reserved_calls": gorm.Expr("reserved_calls - 1"),
						"updated_at":     now,
					}).Error; err != nil {
					return err
				}
			}
			return nil
		})
	})
	return total, err
}

// ListQuotaStates 查询当前会话配额状态（仅返回脱敏摘要引用，不含明文会话 ID）。
func (s *StateStore) ListQuotaStates(ctx context.Context, extensionID, quotaScopeID string, limit int) ([]model.ExtensionSessionState, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := s.db.WithContext(ctx).Model(&model.ExtensionSessionState{})
	if extensionID != "" {
		q = q.Where("extension_id = ?", extensionID)
	}
	if quotaScopeID != "" {
		q = q.Where("quota_scope_id = ?", quotaScopeID)
	}
	var rows []model.ExtensionSessionState
	if err := q.Order("updated_at DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}
