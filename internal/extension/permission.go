package extension

import (
	"fmt"
	"slices"
)

// Permission 定义服务端扩展可申请和获批的最小权限标识。
type Permission string

const (
	PermRequestReadRaw           Permission = "request.read.raw"
	PermRequestWriteRaw          Permission = "request.write.raw"
	PermRequestReadNormalized    Permission = "request.read.normalized"
	PermRequestWriteNormalized   Permission = "request.write.normalized"
	PermRequestReadHeaders       Permission = "request.read.headers"
	PermRequestReadOutbound      Permission = "request.read.outbound"
	PermRequestWriteOutbound     Permission = "request.write.outbound"
	PermRequestWriteOutboundHdrs Permission = "request.write.outbound.headers"
	PermConversationReadInbound  Permission = "conversation.read.inbound"
	PermConversationReadOutbound Permission = "conversation.read.outbound"
	PermRouteFilter              Permission = "route.filter"
	PermRouteReject              Permission = "route.reject"
	PermConfigRead               Permission = "config.read"
	PermStateKVRead              Permission = "state.kv.read"
	PermStateKVWrite             Permission = "state.kv.write"
	PermSessionRead              Permission = "session.read"
	PermQuotaReserve             Permission = "quota.reserve"

	// 后续阶段预留权限标识，先纳入合法权限集合以便清单校验和前端展示。
	PermResponseRead    Permission = "response.read"
	PermResponseWrite   Permission = "response.write"
	PermStreamRead      Permission = "stream.read"
	PermStreamWrite     Permission = "stream.write"
	PermTaskSchedule    Permission = "task.schedule"
	PermEventsSubscribe Permission = "events.subscribe"
)

var allKnownPermissions = map[Permission]struct{}{
	PermRequestReadRaw:           {},
	PermRequestWriteRaw:          {},
	PermRequestReadNormalized:    {},
	PermRequestWriteNormalized:   {},
	PermRequestReadHeaders:       {},
	PermRequestReadOutbound:      {},
	PermRequestWriteOutbound:     {},
	PermRequestWriteOutboundHdrs: {},
	PermConversationReadInbound:  {},
	PermConversationReadOutbound: {},
	PermRouteFilter:              {},
	PermRouteReject:              {},
	PermConfigRead:               {},
	PermStateKVRead:              {},
	PermStateKVWrite:             {},
	PermSessionRead:              {},
	PermQuotaReserve:             {},
	PermResponseRead:             {},
	PermResponseWrite:            {},
	PermStreamRead:               {},
	PermStreamWrite:              {},
	PermTaskSchedule:             {},
	PermEventsSubscribe:          {},
}

var dangerousPermissions = map[Permission]struct{}{
	PermRequestWriteRaw:      {},
	PermRequestWriteOutbound: {},
	PermRouteReject:          {},
	PermStateKVWrite:         {},
	PermResponseWrite:        {},
	PermStreamWrite:          {},
}

// ValidatePermission 检查权限名是否属于宿主已知集合。
func ValidatePermission(p Permission) error {
	if _, ok := allKnownPermissions[p]; !ok {
		return fmt.Errorf("unknown permission: %q", p)
	}
	return nil
}

// IsDangerousPermission 标识需要在管理界面重点提示并审计的高风险权限。
func IsDangerousPermission(p Permission) bool {
	_, ok := dangerousPermissions[p]
	return ok
}

// PermissionSet 表示已批准或已申请的不可变权限集合。
type PermissionSet map[Permission]struct{}

// NewPermissionSet 从切片构造去重后的权限集合。
func NewPermissionSet(perms []Permission) PermissionSet {
	set := make(PermissionSet, len(perms))
	for _, p := range perms {
		if p != "" {
			set[p] = struct{}{}
		}
	}
	return set
}

// Has 判断集合是否包含指定权限。
func (s PermissionSet) Has(p Permission) bool {
	if s == nil {
		return false
	}
	_, ok := s[p]
	return ok
}

// SubsetOf 判断 s 的全部权限是否都包含在 other 中。
func (s PermissionSet) SubsetOf(other PermissionSet) bool {
	for p := range s {
		if !other.Has(p) {
			return false
		}
	}
	return true
}

// Diff 返回存在于 s 但不在 base 中的新增权限（按字典序）。
func (s PermissionSet) Diff(base PermissionSet) []Permission {
	var added []Permission
	for p := range s {
		if !base.Has(p) {
			added = append(added, p)
		}
	}
	slices.Sort(added)
	return added
}

// Slice 按字典序返回权限列表。
func (s PermissionSet) Slice() []Permission {
	out := make([]Permission, 0, len(s))
	for p := range s {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}
