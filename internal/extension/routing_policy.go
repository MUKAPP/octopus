package extension

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bestruirui/octopus/internal/extension/conversation"
	"github.com/bestruirui/octopus/internal/model"
	"gopkg.in/yaml.v3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	RoutingPolicyKind      = "RoutingPolicy"
	DefaultPolicyPriority  = 100
	MaxRoutingPolicyBytes  = 128 << 10
	MaxRoutingPolicyImport = 128
)

// RoutingPolicySpec 描述提案 4.1 节声明式路由策略结构。
type RoutingPolicySpec struct {
	APIVersion string                `yaml:"apiVersion" json:"apiVersion"`
	Kind       string                `yaml:"kind" json:"kind"`
	Metadata   RoutingPolicyMetadata `yaml:"metadata" json:"metadata"`
	Match      RoutingPolicyMatch    `yaml:"match,omitempty" json:"match,omitempty"`
	Session    RoutingPolicySession  `yaml:"session,omitempty" json:"session,omitempty"`
	Decision   RoutingPolicyDecision `yaml:"decision" json:"decision"`
}

type RoutingPolicyMetadata struct {
	ID       string `yaml:"id" json:"id"`
	Version  int    `yaml:"version" json:"version"`
	Name     string `yaml:"name,omitempty" json:"name,omitempty"`
	Enabled  *bool  `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	Priority *int   `yaml:"priority,omitempty" json:"priority,omitempty"`
}

func (m RoutingPolicyMetadata) EffectiveEnabled() bool {
	if m.Enabled == nil {
		return true
	}
	return *m.Enabled
}

func (m RoutingPolicyMetadata) EffectivePriority() int {
	if m.Priority == nil {
		return DefaultPolicyPriority
	}
	return *m.Priority
}

type RoutingPolicyMatch struct {
	ChannelIDs []int    `yaml:"channel_ids,omitempty" json:"channel_ids,omitempty"`
	GroupIDs   []int    `yaml:"group_ids,omitempty" json:"group_ids,omitempty"`
	ModelNames []string `yaml:"model_names,omitempty" json:"model_names,omitempty"`
	APIKeyIDs  []int    `yaml:"api_key_ids,omitempty" json:"api_key_ids,omitempty"`
}

type RoutingPolicySession struct {
	Identity         string `yaml:"identity,omitempty" json:"identity,omitempty"`
	MinTurns         *int   `yaml:"minTurns,omitempty" json:"minTurns,omitempty"`
	MaxTurns         *int   `yaml:"maxTurns,omitempty" json:"maxTurns,omitempty"`
	MinUserMessages  *int   `yaml:"minUserMessages,omitempty" json:"minUserMessages,omitempty"`
	RequireToolCalls bool   `yaml:"requireToolCalls,omitempty" json:"requireToolCalls,omitempty"`
	MinTurnMetric    string `yaml:"minTurnMetric,omitempty" json:"minTurnMetric,omitempty"`
	MaxTurnMetric    string `yaml:"maxTurnMetric,omitempty" json:"maxTurnMetric,omitempty"`
}

type RoutingPolicyDecision struct {
	BeforeMin              string `yaml:"before_min,omitempty" json:"before_min,omitempty"`
	AtMax                  string `yaml:"at_max,omitempty" json:"at_max,omitempty"`
	Unknown                string `yaml:"unknown,omitempty" json:"unknown,omitempty"`
	InsufficientUserInputs string `yaml:"insufficient_user_inputs,omitempty" json:"insufficient_user_inputs,omitempty"`
	MissingToolCalls       string `yaml:"missing_tool_calls,omitempty" json:"missing_tool_calls,omitempty"`
}

// CompiledRoutingPolicy 是快照中编译并排序后的只读策略条目。
type CompiledRoutingPolicy struct {
	Record   model.RoutingPolicy
	Spec     RoutingPolicySpec
	Match    BindingMatch
	Enabled  bool
	Priority int
}

// RoutingPolicyUpsertInput 描述创建或更新声明式路由策略的请求体。
type RoutingPolicyUpsertInput struct {
	ExpectedRevision *int64             `json:"expected_revision"`
	PolicyYAML       string             `json:"policy_yaml,omitempty"`
	Policy           *RoutingPolicySpec `json:"policy,omitempty"`
	Enabled          *bool              `json:"enabled,omitempty"`
	Priority         *int               `json:"priority,omitempty"`
}

// RoutingPolicyBundle 描述声明式策略的导出与批量导入负载。
type RoutingPolicyBundle struct {
	Version    int                   `json:"version"`
	ExportedAt time.Time             `json:"exported_at,omitempty"`
	Policies   []ExportedRoutingItem `json:"policies"`
}

type ExportedRoutingItem struct {
	ID         string            `json:"id,omitempty"`
	Revision   int64             `json:"revision,omitempty"`
	Enabled    *bool             `json:"enabled,omitempty"`
	Priority   *int              `json:"priority,omitempty"`
	PolicyYAML string            `json:"policy_yaml,omitempty"`
	Policy     RoutingPolicySpec `json:"policy"`
}

type RoutingPolicyImportResult struct {
	Created []string `json:"created,omitempty"`
	Updated []string `json:"updated,omitempty"`
}

// ParseRoutingPolicyBytes 解析并校验 YAML 或 JSON 格式的声明式 RoutingPolicy。
func ParseRoutingPolicyBytes(data []byte) (*RoutingPolicySpec, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("empty routing policy")
	}
	if len(data) > MaxRoutingPolicyBytes {
		return nil, fmt.Errorf("routing policy exceeds max size %d bytes", MaxRoutingPolicyBytes)
	}
	var spec RoutingPolicySpec
	if err := yaml.Unmarshal(data, &spec); err != nil {
		return nil, fmt.Errorf("parse routing policy: %w", err)
	}
	if err := spec.Validate(); err != nil {
		return nil, err
	}
	return &spec, nil
}

func validatePolicyDecisionAction(field, raw string) (string, error) {
	act := strings.TrimSpace(raw)
	if act == "" {
		return "", nil
	}
	switch DecisionAction(act) {
	case ActionPass, ActionSkipCandidate, ActionDeferCandidate, ActionRejectRequest:
		return act, nil
	default:
		return "", fmt.Errorf("routing policy decision.%s has unsupported action %q", field, raw)
	}
}

// Validate 对声明式 RoutingPolicy 执行静态字段与区间约束校验。
func (p *RoutingPolicySpec) Validate() error {
	if p == nil {
		return errors.New("nil routing policy")
	}
	if p.APIVersion != SupportedAPIVersion {
		return fmt.Errorf("unsupported policy apiVersion: %q (expected %s)", p.APIVersion, SupportedAPIVersion)
	}
	if p.Kind != RoutingPolicyKind {
		return fmt.Errorf("unsupported policy kind: %q (expected %s)", p.Kind, RoutingPolicyKind)
	}
	p.Metadata.ID = strings.TrimSpace(p.Metadata.ID)
	if !extensionIDPattern.MatchString(p.Metadata.ID) {
		return fmt.Errorf("invalid policy metadata.id: %q", p.Metadata.ID)
	}
	if p.Metadata.Version < 1 {
		return errors.New("policy metadata.version must be >= 1")
	}
	for _, id := range p.Match.ChannelIDs {
		if id <= 0 {
			return fmt.Errorf("invalid policy match.channel_ids entry: %d", id)
		}
	}
	for _, id := range p.Match.GroupIDs {
		if id <= 0 {
			return fmt.Errorf("invalid policy match.group_ids entry: %d", id)
		}
	}
	for _, id := range p.Match.APIKeyIDs {
		if id <= 0 {
			return fmt.Errorf("invalid policy match.api_key_ids entry: %d", id)
		}
	}
	for _, name := range p.Match.ModelNames {
		if strings.TrimSpace(name) == "" {
			return errors.New("policy match.model_names cannot contain empty entries")
		}
	}

	ident := strings.TrimSpace(p.Session.Identity)
	if ident != "" && ident != "auto" {
		if !strings.HasPrefix(ident, "header:") {
			return fmt.Errorf("invalid policy session.identity %q", p.Session.Identity)
		}
		hdrName := strings.TrimSpace(strings.TrimPrefix(ident, "header:"))
		if hdrName == "" || IsHeaderBlocked(hdrName) || strings.ContainsAny(hdrName, "\r\n:") {
			return fmt.Errorf("invalid or protected policy session.identity header %q", p.Session.Identity)
		}
		p.Session.Identity = "header:" + hdrName
	} else {
		p.Session.Identity = ident
	}

	if p.Session.MinTurns != nil && *p.Session.MinTurns < 0 {
		return errors.New("policy session.minTurns must be >= 0")
	}
	if p.Session.MaxTurns != nil && *p.Session.MaxTurns < 0 {
		return errors.New("policy session.maxTurns must be >= 0")
	}
	if p.Session.MinTurns != nil && p.Session.MaxTurns != nil && *p.Session.MaxTurns > 0 && *p.Session.MinTurns >= *p.Session.MaxTurns {
		return fmt.Errorf("policy requires session.minTurns (%d) < session.maxTurns (%d)", *p.Session.MinTurns, *p.Session.MaxTurns)
	}
	if p.Session.MinUserMessages != nil && *p.Session.MinUserMessages < 0 {
		return errors.New("policy session.minUserMessages must be >= 0")
	}
	if p.Session.MinTurnMetric != "" && p.Session.MinTurnMetric != "assistantActionTurns" && p.Session.MinTurnMetric != "assistantTurns" {
		return fmt.Errorf("invalid policy session.minTurnMetric %q", p.Session.MinTurnMetric)
	}
	if p.Session.MaxTurnMetric != "" && p.Session.MaxTurnMetric != "assistantActionTurns" && p.Session.MaxTurnMetric != "assistantTurns" {
		return fmt.Errorf("invalid policy session.maxTurnMetric %q", p.Session.MaxTurnMetric)
	}

	var err error
	if p.Decision.BeforeMin, err = validatePolicyDecisionAction("before_min", p.Decision.BeforeMin); err != nil {
		return err
	}
	if p.Decision.AtMax, err = validatePolicyDecisionAction("at_max", p.Decision.AtMax); err != nil {
		return err
	}
	if p.Decision.Unknown, err = validatePolicyDecisionAction("unknown", p.Decision.Unknown); err != nil {
		return err
	}
	if p.Decision.InsufficientUserInputs, err = validatePolicyDecisionAction("insufficient_user_inputs", p.Decision.InsufficientUserInputs); err != nil {
		return err
	}
	if p.Decision.MissingToolCalls, err = validatePolicyDecisionAction("missing_tool_calls", p.Decision.MissingToolCalls); err != nil {
		return err
	}
	return nil
}

func (p *RoutingPolicySpec) toBindingMatch() BindingMatch {
	return BindingMatch{
		ChannelIDs: append([]int(nil), p.Match.ChannelIDs...),
		GroupIDs:   append([]int(nil), p.Match.GroupIDs...),
		ModelNames: append([]string(nil), p.Match.ModelNames...),
		APIKeyIDs:  append([]int(nil), p.Match.APIKeyIDs...),
	}
}

func (m *Manager) loadRoutingPolicies(ctx context.Context, db *gorm.DB) ([]*CompiledRoutingPolicy, error) {
	var rows []model.RoutingPolicy
	if err := db.WithContext(ctx).Order("priority ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("load routing policies: %w", err)
	}
	compiled := make([]*CompiledRoutingPolicy, 0, len(rows))
	for _, row := range rows {
		if !row.Enabled {
			continue
		}
		var spec RoutingPolicySpec
		if err := json.Unmarshal([]byte(row.PolicyJSON), &spec); err != nil {
			continue
		}
		if err := spec.Validate(); err != nil {
			continue
		}
		compiled = append(compiled, &CompiledRoutingPolicy{
			Record:   row,
			Spec:     spec,
			Match:    spec.toBindingMatch(),
			Enabled:  true,
			Priority: row.Priority,
		})
	}
	slices.SortFunc(compiled, func(a, b *CompiledRoutingPolicy) int {
		if a.Priority != b.Priority {
			return a.Priority - b.Priority
		}
		return strings.Compare(a.Spec.Metadata.ID, b.Spec.Metadata.ID)
	})
	return compiled, nil
}

// ListRoutingPolicies 返回数据库中保存的全部声明式路由策略。
func (m *Manager) ListRoutingPolicies(ctx context.Context) ([]model.RoutingPolicy, error) {
	if m == nil || m.db == nil {
		return nil, errors.New("extension manager is nil")
	}
	var rows []model.RoutingPolicy
	if err := m.db.WithContext(ctx).Order("priority ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// GetRoutingPolicy 查询单条声明式路由策略。
func (m *Manager) GetRoutingPolicy(ctx context.Context, id string) (*model.RoutingPolicy, error) {
	if m == nil || m.db == nil {
		return nil, errors.New("extension manager is nil")
	}
	var row model.RoutingPolicy
	if err := m.db.WithContext(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

func upsertRoutingPolicyTx(tx *gorm.DB, in RoutingPolicyUpsertInput, forceUpsert bool) (*model.RoutingPolicy, bool, error) {
	var spec *RoutingPolicySpec
	var rawYAML string
	if strings.TrimSpace(in.PolicyYAML) != "" {
		parsed, err := ParseRoutingPolicyBytes([]byte(in.PolicyYAML))
		if err != nil {
			return nil, false, err
		}
		spec = parsed
		rawYAML = in.PolicyYAML
	} else if in.Policy != nil {
		copied := *in.Policy
		if err := copied.Validate(); err != nil {
			return nil, false, err
		}
		spec = &copied
	} else {
		return nil, false, errors.New("policy or policy_yaml is required")
	}

	if in.Enabled != nil {
		val := *in.Enabled
		spec.Metadata.Enabled = &val
	}
	if in.Priority != nil {
		val := *in.Priority
		spec.Metadata.Priority = &val
	}
	if err := spec.Validate(); err != nil {
		return nil, false, err
	}

	if strings.TrimSpace(rawYAML) == "" {
		yamlBytes, err := yaml.Marshal(spec)
		if err != nil {
			return nil, false, err
		}
		rawYAML = string(yamlBytes)
	}
	jsonBytes, err := json.Marshal(spec)
	if err != nil {
		return nil, false, err
	}

	now := time.Now().Unix()
	var existing model.RoutingPolicy
	findErr := tx.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).
		Where("id = ?", spec.Metadata.ID).Take(&existing).Error
	if findErr != nil && !errors.Is(findErr, gorm.ErrRecordNotFound) {
		return nil, false, findErr
	}

	if errors.Is(findErr, gorm.ErrRecordNotFound) {
		if !forceUpsert && in.ExpectedRevision != nil && *in.ExpectedRevision != 0 {
			return nil, false, ErrRevisionConflict
		}
		rec := model.RoutingPolicy{
			ID:         spec.Metadata.ID,
			Version:    spec.Metadata.Version,
			Name:       spec.Metadata.Name,
			Enabled:    spec.Metadata.EffectiveEnabled(),
			Priority:   spec.Metadata.EffectivePriority(),
			PolicyYAML: rawYAML,
			PolicyJSON: string(jsonBytes),
			Revision:   1,
			CreatedAt:  now,
			UpdatedAt:  now,
		}
		if err := tx.Create(&rec).Error; err != nil {
			return nil, false, err
		}
		return &rec, true, nil
	}

	expectedRev := existing.Revision
	if !forceUpsert {
		if in.ExpectedRevision == nil || *in.ExpectedRevision <= 0 || existing.Revision != *in.ExpectedRevision {
			return nil, false, ErrRevisionConflict
		}
		expectedRev = *in.ExpectedRevision
	}
	rec := model.RoutingPolicy{
		ID:         existing.ID,
		Version:    spec.Metadata.Version,
		Name:       spec.Metadata.Name,
		Enabled:    spec.Metadata.EffectiveEnabled(),
		Priority:   spec.Metadata.EffectivePriority(),
		PolicyYAML: rawYAML,
		PolicyJSON: string(jsonBytes),
		Revision:   existing.Revision + 1,
		CreatedAt:  existing.CreatedAt,
		UpdatedAt:  now,
	}
	if err := checkedWrite(tx.Model(&model.RoutingPolicy{}).
		Where("id = ? AND revision = ?", existing.ID, expectedRev).
		Select("*").Omit("id").Updates(&rec)); err != nil {
		return nil, false, err
	}
	return &rec, false, nil
}

// UpsertRoutingPolicy 校验并原子保存声明式路由策略，同步热更新运行时快照。
func (m *Manager) UpsertRoutingPolicy(ctx context.Context, in RoutingPolicyUpsertInput) (*model.RoutingPolicy, error) {
	if m == nil {
		return nil, errors.New("extension manager is nil")
	}
	var saved *model.RoutingPolicy
	err := m.writeAndPublish(ctx, "", func(tx *gorm.DB) error {
		rec, _, err := upsertRoutingPolicyTx(tx, in, false)
		if err != nil {
			return err
		}
		saved = rec
		return nil
	})
	if err != nil {
		return nil, err
	}
	return saved, nil
}

// DeleteRoutingPolicy 按预期修订原子删除声明式路由策略。
func (m *Manager) DeleteRoutingPolicy(ctx context.Context, id string, expectedRevision int64) error {
	if m == nil {
		return errors.New("extension manager is nil")
	}
	if expectedRevision <= 0 {
		return ErrRevisionConflict
	}
	return m.writeAndPublish(ctx, "", func(tx *gorm.DB) error {
		return checkedWrite(tx.Where("id = ? AND revision = ?", id, expectedRevision).Delete(&model.RoutingPolicy{}))
	})
}

// ExportRoutingPolicies 导出全部声明式路由策略。
func (m *Manager) ExportRoutingPolicies(ctx context.Context) (*RoutingPolicyBundle, error) {
	rows, err := m.ListRoutingPolicies(ctx)
	if err != nil {
		return nil, err
	}
	out := &RoutingPolicyBundle{
		Version:    configurationSchemaVersion,
		ExportedAt: time.Now().UTC(),
		Policies:   make([]ExportedRoutingItem, 0, len(rows)),
	}
	for _, row := range rows {
		var spec RoutingPolicySpec
		if err := json.Unmarshal([]byte(row.PolicyJSON), &spec); err != nil {
			return nil, fmt.Errorf("policy %s has invalid policy_json: %w", row.ID, err)
		}
		enabled := row.Enabled
		priority := row.Priority
		out.Policies = append(out.Policies, ExportedRoutingItem{
			ID:         row.ID,
			Revision:   row.Revision,
			Enabled:    &enabled,
			Priority:   &priority,
			PolicyYAML: row.PolicyYAML,
			Policy:     spec,
		})
	}
	return out, nil
}

// ImportRoutingPolicies 校验并批量导入声明式路由策略。
func (m *Manager) ImportRoutingPolicies(ctx context.Context, in RoutingPolicyBundle) (*RoutingPolicyImportResult, error) {
	if m == nil {
		return nil, errors.New("extension manager is nil")
	}
	if in.Version != 0 && in.Version != configurationSchemaVersion {
		return nil, fmt.Errorf("unsupported routing policy bundle version: %d", in.Version)
	}
	if len(in.Policies) > MaxRoutingPolicyImport {
		return nil, fmt.Errorf("at most %d routing policies can be imported at once", MaxRoutingPolicyImport)
	}
	result := &RoutingPolicyImportResult{}
	err := m.writeAndPublish(ctx, "", func(tx *gorm.DB) error {
		seen := make(map[string]bool, len(in.Policies))
		for _, item := range in.Policies {
			inItem := RoutingPolicyUpsertInput{
				ExpectedRevision: nil,
				PolicyYAML:       item.PolicyYAML,
				Enabled:          item.Enabled,
				Priority:         item.Priority,
			}
			if strings.TrimSpace(inItem.PolicyYAML) == "" {
				specCopy := item.Policy
				inItem.Policy = &specCopy
			}
			rec, created, err := upsertRoutingPolicyTx(tx, inItem, true)
			if err != nil {
				return err
			}
			if seen[rec.ID] {
				return fmt.Errorf("duplicate routing policy id %q in import", rec.ID)
			}
			seen[rec.ID] = true
			if created {
				result.Created = append(result.Created, rec.ID)
			} else {
				result.Updated = append(result.Updated, rec.ID)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ImportRoutingPoliciesRaw 支持导入 JSON Bundle、单条 JSON/YAML 策略或多文档 YAML 策略。
func (m *Manager) ImportRoutingPoliciesRaw(ctx context.Context, data []byte) (*RoutingPolicyImportResult, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, errors.New("empty routing policy import payload")
	}
	if trimmed[0] == '{' {
		var bundle RoutingPolicyBundle
		if err := json.Unmarshal(trimmed, &bundle); err == nil && (bundle.Version != 0 || bundle.Policies != nil) {
			return m.ImportRoutingPolicies(ctx, bundle)
		}
	}
	if trimmed[0] == '[' {
		var specs []RoutingPolicySpec
		if err := json.Unmarshal(trimmed, &specs); err != nil {
			return nil, err
		}
		bundle := RoutingPolicyBundle{Version: configurationSchemaVersion}
		for _, spec := range specs {
			bundle.Policies = append(bundle.Policies, ExportedRoutingItem{Policy: spec})
		}
		return m.ImportRoutingPolicies(ctx, bundle)
	}

	dec := yaml.NewDecoder(bytes.NewReader(trimmed))
	var bundle RoutingPolicyBundle
	bundle.Version = configurationSchemaVersion
	for {
		var doc map[string]any
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse yaml policy document: %w", err)
		}
		if len(doc) == 0 {
			continue
		}
		rawDoc, err := yaml.Marshal(doc)
		if err != nil {
			return nil, err
		}
		spec, err := ParseRoutingPolicyBytes(rawDoc)
		if err != nil {
			return nil, err
		}
		bundle.Policies = append(bundle.Policies, ExportedRoutingItem{
			PolicyYAML: string(rawDoc),
			Policy:     *spec,
		})
	}
	if len(bundle.Policies) == 0 {
		return nil, errors.New("no routing policies found in payload")
	}
	return m.ImportRoutingPolicies(ctx, bundle)
}

// EvaluateRoutingPolicies 对匹配作用域的声明式策略求值并写入脱敏审计。
func (m *Manager) EvaluateRoutingPolicies(ctx context.Context, snap *Snapshot, scope BindingScope, in *HookContextInput) *Verdict {
	verdict := &Verdict{Action: ActionPass}
	if m == nil || snap == nil || len(snap.Policies) == 0 {
		return verdict
	}
	m.evaluateRoutingPoliciesIntoVerdict(ctx, snap, scope, in, verdict)
	return verdict
}

func (m *Manager) evaluateRoutingPoliciesIntoVerdict(ctx context.Context, snap *Snapshot, scope BindingScope, in *HookContextInput, verdict *Verdict) {
	if m == nil || snap == nil || snap.DisableExtensions || len(snap.Policies) == 0 {
		return
	}
	reqID := parseRequestID(in.RequestID)
	var analysis conversation.Analysis
	if in.OutboundConv != nil {
		analysis = in.OutboundConv.Analysis()
	} else if in.NormalizedConversation != nil {
		analysis = in.NormalizedConversation.Analysis()
	}
	algoVer := analysis.AlgorithmVersion

	for _, p := range snap.Policies {
		if !p.Enabled || !p.Match.Matches(scope) {
			continue
		}
		start := time.Now()
		actionStr, reason := evaluateSingleRoutingPolicy(p.Spec, analysis, in)
		act := DecisionAction(actionStr)
		if act == "" {
			act = ActionPass
		}

		fields := map[string]any{
			"available":            analysis.Available,
			"userMessages":         analysis.UserMessages,
			"assistantTurns":       analysis.AssistantTurns,
			"assistantActionTurns": analysis.AssistantActionTurns,
			"matchedToolCalls":     analysis.MatchedToolCalls,
			"reasoningBlocks":      analysis.ReasoningBlocks,
		}
		if analysis.UserInputEstimate != nil {
			fields["userInputEstimate"] = *analysis.UserInputEstimate
		}

		policyID := "policy:" + p.Spec.Metadata.ID
		syntheticBinding := &CompiledBinding{
			Record: model.ExtensionBinding{
				ExtensionID: policyID,
				Mode:        "enforce",
			},
			Extension: &ActiveExtension{
				Record: model.Extension{
					ID:      policyID,
					Version: strconv.Itoa(p.Spec.Metadata.Version),
				},
			},
		}
		dur := time.Since(start)
		m.recordAudit(ctx, reqID, syntheticBinding, in.Route, HookBeforeDispatch, act, reason, "", algoVer, fields, dur, in.OriginalModel)
		if m.metrics != nil {
			m.metrics.RecordHookExecution(policyID, HookBeforeDispatch, dur, act, reason, nil, nil)
		}

		if act != ActionPass {
			status := 0
			msg := ""
			if act == ActionRejectRequest {
				status = http.StatusTooManyRequests
				msg = "request rejected by routing policy " + p.Spec.Metadata.ID
			}
			mergeVerdictPriority(verdict, act, reason, msg, status, syntheticBinding, algoVer, fields, "", nil)
		}
	}
}

func evaluateSingleRoutingPolicy(spec RoutingPolicySpec, analysis conversation.Analysis, in *HookContextInput) (string, string) {
	unknownAct := spec.Decision.Unknown
	if unknownAct == "" {
		unknownAct = string(ActionPass)
	}
	if !analysis.Available {
		return unknownAct, "policy_unknown"
	}

	if ident := spec.Session.Identity; ident != "" {
		if strings.HasPrefix(ident, "header:") {
			hdrName := strings.TrimPrefix(ident, "header:")
			val, ok := GetSafeHeader(in.InboundHeaders, hdrName)
			if !ok || strings.TrimSpace(val) == "" {
				return unknownAct, "policy_unknown"
			}
		} else if ident == "auto" {
			if !in.SessionIDAvailable || !in.SessionTrusted {
				return unknownAct, "policy_unknown"
			}
		}
	}

	minMetricVal := analysis.AssistantActionTurns
	if spec.Session.MinTurnMetric == "assistantTurns" {
		minMetricVal = analysis.AssistantTurns
	}
	maxMetricVal := analysis.AssistantTurns
	if spec.Session.MaxTurnMetric == "assistantActionTurns" {
		maxMetricVal = analysis.AssistantActionTurns
	}

	beforeMinAct := spec.Decision.BeforeMin
	if beforeMinAct == "" {
		beforeMinAct = string(ActionPass)
	}
	atMaxAct := spec.Decision.AtMax
	if atMaxAct == "" {
		atMaxAct = string(ActionPass)
	}
	insufficientUserAct := spec.Decision.InsufficientUserInputs
	if insufficientUserAct == "" {
		insufficientUserAct = beforeMinAct
	}
	missingToolsAct := spec.Decision.MissingToolCalls
	if missingToolsAct == "" {
		missingToolsAct = beforeMinAct
	}

	if spec.Session.MaxTurns != nil && *spec.Session.MaxTurns > 0 && maxMetricVal >= *spec.Session.MaxTurns {
		return atMaxAct, "policy_at_max"
	}
	if spec.Session.MinTurns != nil && minMetricVal < *spec.Session.MinTurns {
		return beforeMinAct, "policy_before_min"
	}
	if spec.Session.MinUserMessages != nil {
		if analysis.UserInputEstimate == nil {
			return unknownAct, "policy_unknown"
		}
		if *analysis.UserInputEstimate < *spec.Session.MinUserMessages {
			return insufficientUserAct, "policy_user_inputs_insufficient"
		}
	}
	if spec.Session.RequireToolCalls && analysis.MatchedToolCalls <= 0 {
		return missingToolsAct, "policy_tool_calls_missing"
	}
	return string(ActionPass), "policy_pass"
}
