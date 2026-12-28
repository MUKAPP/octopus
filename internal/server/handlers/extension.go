package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/bestruirui/octopus/internal/extension"
	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/op"
	"github.com/bestruirui/octopus/internal/server/middleware"
	"github.com/bestruirui/octopus/internal/server/resp"
	"github.com/bestruirui/octopus/internal/server/router"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	router.NewGroupRouter("/api/v1/extensions").
		Use(middleware.Auth()).
		AddRoute(router.NewRoute("", http.MethodGet).Handle(listExtensions)).
		AddRoute(router.NewRoute("/bindings", http.MethodGet).Handle(listExtensionBindings)).
		AddRoute(router.NewRoute("/configuration/export", http.MethodGet).Handle(exportExtensionConfiguration)).
		AddRoute(router.NewRoute("/audits", http.MethodGet).Handle(listExtensionAudits)).
		AddRoute(router.NewRoute("/quota", http.MethodGet).Handle(listExtensionQuotas)).
		AddRoute(router.NewRoute("/providers", http.MethodGet).Handle(listExtensionProviders)).
		AddRoute(router.NewRoute("/metrics", http.MethodGet).Handle(getExtensionMetrics)).
		AddRoute(router.NewRoute("/policies", http.MethodGet).Handle(listRoutingPolicies)).
		AddRoute(router.NewRoute("/policies/export", http.MethodGet).Handle(exportRoutingPolicies)).
		AddRoute(router.NewRoute("/ui/manifest", http.MethodGet).Handle(getExtensionUIManifest)).
		AddRoute(router.NewRoute("/ui/grants", http.MethodGet).Handle(listExtensionUIGrants)).
		AddRoute(router.NewRoute("/ui/assets/:id/:digest/*filepath", http.MethodGet).Handle(getExtensionUIAsset)).
		AddRoute(router.NewRoute("/:id", http.MethodGet).Handle(getExtension))

	router.NewGroupRouter("/api/v1/extensions").
		Use(middleware.Auth()).
		Use(middleware.SameOrigin()).
		Use(middleware.RequireExtensionJSON()).
		AddRoute(router.NewRoute("/scan", http.MethodPost).Handle(scanExtensions)).
		AddRoute(router.NewRoute("/install", http.MethodPost).Handle(installExtension)).
		AddRoute(router.NewRoute("/dry-run", http.MethodPost).Handle(dryRunExtension)).
		AddRoute(router.NewRoute("/configuration/import", http.MethodPost).Handle(importExtensionConfiguration)).
		AddRoute(router.NewRoute("/providers/:point", http.MethodPut).Handle(selectExtensionProvider)).
		AddRoute(router.NewRoute("/policies", http.MethodPost).Handle(upsertRoutingPolicy)).
		AddRoute(router.NewRoute("/policies/import", http.MethodPost).Handle(importRoutingPolicies)).
		AddRoute(router.NewRoute("/policies/:id", http.MethodDelete).Handle(deleteRoutingPolicy)).
		AddRoute(router.NewRoute("/:id/enable", http.MethodPost).Handle(enableExtension)).
		AddRoute(router.NewRoute("/:id/config", http.MethodPut).Handle(updateExtensionConfig)).
		AddRoute(router.NewRoute("/:id/permissions", http.MethodPost).Handle(updateExtensionPermissions)).
		AddRoute(router.NewRoute("/:id/rollback", http.MethodPost).Handle(rollbackExtension)).
		AddRoute(router.NewRoute("/:id/ui/grant", http.MethodPost).Handle(approveExtensionUIGrant)).
		AddRoute(router.NewRoute("/:id/ui/revoke", http.MethodPost).Handle(revokeExtensionUIGrant)).
		AddRoute(router.NewRoute("/:id/actions/:action", http.MethodPost).Handle(invokeExtensionAction)).
		AddRoute(router.NewRoute("/:id", http.MethodDelete).Handle(uninstallExtension)).
		AddRoute(router.NewRoute("/bindings", http.MethodPost).Handle(createExtensionBinding)).
		AddRoute(router.NewRoute("/bindings/:binding_id", http.MethodPut).Handle(updateExtensionBinding)).
		AddRoute(router.NewRoute("/bindings/:binding_id", http.MethodDelete).Handle(deleteExtensionBinding))
}

func requireExtensionManager(c *gin.Context) *extension.Manager {
	mgr := extension.DefaultManager()
	if mgr == nil {
		resp.Error(c, http.StatusServiceUnavailable, "extension manager not initialized")
		return nil
	}
	return mgr
}

func deleteRevision(c *gin.Context) (int64, bool) {
	rev, err := strconv.ParseInt(c.Query("expected_revision"), 10, 64)
	if err != nil || rev <= 0 {
		resp.Error(c, http.StatusBadRequest, "expected_revision must be a positive integer")
		return 0, false
	}
	return rev, true
}

func extensionWriteError(c *gin.Context, err error) {
	status := http.StatusBadRequest
	if errors.Is(err, extension.ErrRevisionConflict) {
		status = http.StatusConflict
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		status = http.StatusNotFound
	}
	resp.Error(c, status, err.Error())
}

func listExtensions(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	items, err := mgr.ListExtensions(c.Request.Context())
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	snap := mgr.Snapshot()
	rev := int64(0)
	if snap != nil {
		rev = snap.Revision
	}
	resp.Success(c, gin.H{
		"revision": rev,
		"items":    items,
	})
}

func scanExtensions(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	pkgs, warnings, err := mgr.Scan()
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, gin.H{
		"packages": pkgs,
		"warnings": warnings,
	})
}

func installExtension(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	var req extension.InstallInput
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
		return
	}
	ext, err := mgr.Install(c.Request.Context(), req)
	if err != nil {
		extensionWriteError(c, err)
		return
	}
	resp.Success(c, ext)
}

func getExtension(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	detail, err := mgr.GetExtension(c.Request.Context(), c.Param("id"))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			resp.Error(c, http.StatusNotFound, resp.ErrResourceNotFound)
			return
		}
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, detail)
}

func enableExtension(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	var req struct {
		ExpectedRevision int64 `json:"expected_revision" binding:"gt=0"`
		Enabled          bool  `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
		return
	}
	ext, err := mgr.SetEnabled(c.Request.Context(), c.Param("id"), req.Enabled, req.ExpectedRevision)
	if err != nil {
		extensionWriteError(c, err)
		return
	}
	resp.Success(c, ext)
}

func updateExtensionConfig(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	var req struct {
		ExpectedRevision int64          `json:"expected_revision" binding:"gt=0"`
		Config           map[string]any `json:"config" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
		return
	}
	ext, err := mgr.UpdateConfig(c.Request.Context(), c.Param("id"), req.Config, req.ExpectedRevision)
	if err != nil {
		extensionWriteError(c, err)
		return
	}
	resp.Success(c, ext)
}

func updateExtensionPermissions(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	var req struct {
		ExpectedRevision int64                  `json:"expected_revision" binding:"gt=0"`
		Permissions      []extension.Permission `json:"permissions"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
		return
	}
	ext, err := mgr.UpdatePermissions(c.Request.Context(), c.Param("id"), req.Permissions, req.ExpectedRevision)
	if err != nil {
		extensionWriteError(c, err)
		return
	}
	resp.Success(c, ext)
}

func rollbackExtension(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	var req struct {
		ExpectedRevision int64  `json:"expected_revision" binding:"gt=0"`
		Version          string `json:"version" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
		return
	}
	ext, err := mgr.Rollback(c.Request.Context(), c.Param("id"), req.Version, req.ExpectedRevision)
	if err != nil {
		extensionWriteError(c, err)
		return
	}
	resp.Success(c, ext)
}

func uninstallExtension(c *gin.Context) {
	expected, ok := deleteRevision(c)
	if !ok {
		return
	}
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	if err := mgr.Uninstall(c.Request.Context(), c.Param("id"), expected); err != nil {
		extensionWriteError(c, err)
		return
	}
	resp.Success(c, nil)
}

func listExtensionBindings(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	items, err := mgr.ListBindings(c.Request.Context(), c.Query("extension_id"))
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, items)
}

func createExtensionBinding(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	// 在解码前设置默认值，显式的 enabled: false 会覆盖它。
	var req struct {
		model.ExtensionBinding
		ExpectedRevision *int64 `json:"expected_revision" binding:"required,gte=0"`
	}
	req.Enabled = true
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
		return
	}
	created, err := mgr.CreateBinding(c.Request.Context(), &req.ExtensionBinding, *req.ExpectedRevision)
	if err != nil {
		extensionWriteError(c, err)
		return
	}
	resp.Success(c, created)
}

func updateExtensionBinding(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	id, err := strconv.ParseInt(c.Param("binding_id"), 10, 64)
	if err != nil || id <= 0 {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidParam)
		return
	}
	var req struct {
		ExpectedRevision int64 `json:"expected_revision" binding:"gt=0"`
		extension.BindingPatch
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
		return
	}
	updated, err := mgr.UpdateBinding(c.Request.Context(), id, &req.BindingPatch, req.ExpectedRevision)
	if err != nil {
		extensionWriteError(c, err)
		return
	}
	resp.Success(c, updated)
}

func deleteExtensionBinding(c *gin.Context) {
	expected, ok := deleteRevision(c)
	if !ok {
		return
	}
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	id, err := strconv.ParseInt(c.Param("binding_id"), 10, 64)
	if err != nil || id <= 0 {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidParam)
		return
	}
	if err := mgr.DeleteBinding(c.Request.Context(), id, expected); err != nil {
		extensionWriteError(c, err)
		return
	}
	resp.Success(c, nil)
}

func exportExtensionConfiguration(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	out, err := mgr.ExportConfiguration(c.Request.Context())
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, out)
}

func importExtensionConfiguration(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	var req extension.ConfigurationExport
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
		return
	}
	out, err := mgr.ImportConfiguration(c.Request.Context(), req)
	if err != nil {
		extensionWriteError(c, err)
		return
	}
	resp.Success(c, out)
}

func listExtensionAudits(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	var reqID int64
	if raw := c.Query("request_id"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			resp.Error(c, http.StatusBadRequest, resp.ErrInvalidParam)
			return
		}
		reqID = parsed
	}
	var bindingID int64
	if raw := c.Query("binding_id"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			resp.Error(c, http.StatusBadRequest, resp.ErrInvalidParam)
			return
		}
		bindingID = parsed
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	items, err := mgr.Audit().List(c.Request.Context(), extension.AuditFilter{
		RequestID:   reqID,
		BindingID:   bindingID,
		CandidateID: c.Query("candidate_id"),
		DispatchID:  c.Query("dispatch_id"),
		ExtensionID: c.Query("extension_id"),
		Hook:        c.Query("hook"),
		Decision:    c.Query("decision"),
		Limit:       limit,
		Offset:      offset,
	})
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	c.Header("Cache-Control", "no-store")
	resp.Success(c, items)
}

func listExtensionQuotas(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	items, err := mgr.State().ListQuotaStates(c.Request.Context(), c.Query("extension_id"), c.Query("quota_scope_id"), limit)
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, items)
}

func dryRunExtension(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	var req struct {
		extension.DryRunInput
		AttemptIndex *int `json:"attempt_index,omitempty"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
		return
	}

	input := req.DryRunInput
	if input.RequestID > 0 && input.Body == "" {
		idx := 0
		if req.AttemptIndex != nil {
			idx = *req.AttemptIndex
		}
		if idx < 0 {
			resp.Error(c, http.StatusBadRequest, "attempt_index must be non-negative")
			return
		}
		replay, exists := op.RelayLogStoreReplay(input.RequestID, idx)
		if !exists {
			resp.Error(c, http.StatusNotFound, "log not found")
			return
		}
		input.Replay = replay
	}

	result, err := mgr.DryRun(c.Request.Context(), input)
	if err != nil {
		resp.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	c.Header("Cache-Control", "no-store")
	resp.Success(c, result)
}

func getExtensionUIManifest(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	manifest, err := mgr.BuildUIManifest(c.Request.Context(), c.DefaultQuery("surface", extension.UISurfaceAdmin))
	if err != nil {
		resp.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	c.Header("Cache-Control", "no-store")
	resp.Success(c, manifest)
}

func listExtensionUIGrants(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	items, err := mgr.ListUIGrants(c.Request.Context(), c.Query("extension_id"))
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, items)
}

func approveExtensionUIGrant(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	var req extension.ApproveUIGrantInput
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
		return
	}
	req.ExtensionID = c.Param("id")
	if req.ApprovedBy == "" {
		req.ApprovedBy = "admin"
	}
	grant, err := mgr.ApproveUIGrant(c.Request.Context(), req)
	if err != nil {
		extensionWriteError(c, err)
		return
	}
	resp.Success(c, grant)
}

func revokeExtensionUIGrant(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	var req struct {
		ExpectedRevision int64  `json:"expected_revision" binding:"gt=0"`
		Surface          string `json:"surface"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
		return
	}
	grant, err := mgr.RevokeUIGrant(c.Request.Context(), c.Param("id"), req.Surface, req.ExpectedRevision)
	if err != nil {
		extensionWriteError(c, err)
		return
	}
	resp.Success(c, grant)
}

func listExtensionProviders(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	resp.Success(c, mgr.ListProviders())
}

func selectExtensionProvider(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	var req struct {
		ExtensionID      string `json:"extension_id"`
		ExpectedRevision *int64 `json:"expected_revision" binding:"required,gte=0"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
		return
	}
	selection, err := mgr.SelectProvider(c.Request.Context(), c.Param("point"), req.ExtensionID, *req.ExpectedRevision)
	if err != nil {
		extensionWriteError(c, err)
		return
	}
	resp.Success(c, selection)
}

func invokeExtensionAction(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	var payload map[string]any
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&payload); err != nil {
			resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
			return
		}
	}
	res, err := mgr.InvokeAction(c.Request.Context(), c.Param("id"), c.Param("action"), payload)
	if err != nil {
		if errors.Is(err, extension.ErrExtensionActionNotFound) {
			resp.Error(c, http.StatusNotFound, err.Error())
			return
		}
		resp.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	resp.Success(c, res)
}

func getExtensionUIAsset(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	rel := strings.TrimPrefix(c.Param("filepath"), "/")
	data, contentType, err := mgr.ReadApprovedUIAsset(c.Request.Context(), c.Param("id"), c.Param("digest"), rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			resp.Error(c, http.StatusNotFound, resp.ErrResourceNotFound)
			return
		}
		resp.Error(c, http.StatusForbidden, err.Error())
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	if strings.HasPrefix(strings.ToLower(contentType), "text/html") {
		c.Header("Content-Security-Policy", "default-src 'none'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'none'; form-action 'none'; base-uri 'none'")
	}
	c.Header("Cache-Control", "public, max-age=31536000, immutable")
	c.Data(http.StatusOK, contentType, data)
}

func getExtensionMetrics(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	c.Header("Cache-Control", "no-store")
	resp.Success(c, mgr.MetricsSnapshot())
}

func listRoutingPolicies(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	items, err := mgr.ListRoutingPolicies(c.Request.Context())
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, items)
}

func upsertRoutingPolicy(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	var req struct {
		ExpectedRevision *int64                       `json:"expected_revision"`
		PolicyYAML       string                       `json:"policy_yaml,omitempty"`
		PolicyJSON       string                       `json:"policy_json,omitempty"`
		Policy           *extension.RoutingPolicySpec `json:"policy,omitempty"`
		Enabled          *bool                        `json:"enabled,omitempty"`
		Priority         *int                         `json:"priority,omitempty"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
		return
	}
	in := extension.RoutingPolicyUpsertInput{
		ExpectedRevision: req.ExpectedRevision,
		PolicyYAML:       req.PolicyYAML,
		Policy:           req.Policy,
		Enabled:          req.Enabled,
		Priority:         req.Priority,
	}
	if in.Policy == nil && strings.TrimSpace(in.PolicyYAML) == "" && strings.TrimSpace(req.PolicyJSON) != "" {
		spec, err := extension.ParseRoutingPolicyBytes([]byte(req.PolicyJSON))
		if err != nil {
			resp.Error(c, http.StatusBadRequest, err.Error())
			return
		}
		in.Policy = spec
	}
	saved, err := mgr.UpsertRoutingPolicy(c.Request.Context(), in)
	if err != nil {
		extensionWriteError(c, err)
		return
	}
	resp.Success(c, saved)
}

func deleteRoutingPolicy(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	var expected int64
	if raw := strings.TrimSpace(c.Query("expected_revision")); raw != "" {
		rev, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || rev <= 0 {
			resp.Error(c, http.StatusBadRequest, "expected_revision must be a positive integer")
			return
		}
		expected = rev
	} else if c.Request.Body != nil {
		body, err := io.ReadAll(io.LimitReader(c.Request.Body, 4096))
		if err != nil {
			resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
			return
		}
		if len(bytes.TrimSpace(body)) > 0 {
			var req struct {
				ExpectedRevision int64 `json:"expected_revision"`
			}
			if err := json.Unmarshal(body, &req); err != nil {
				resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
				return
			}
			expected = req.ExpectedRevision
		}
	}
	if expected <= 0 {
		resp.Error(c, http.StatusBadRequest, "expected_revision must be a positive integer")
		return
	}
	if err := mgr.DeleteRoutingPolicy(c.Request.Context(), c.Param("id"), expected); err != nil {
		extensionWriteError(c, err)
		return
	}
	resp.Success(c, nil)
}

func exportRoutingPolicies(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	out, err := mgr.ExportRoutingPolicies(c.Request.Context())
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, out)
}

func importRoutingPolicies(c *gin.Context) {
	mgr := requireExtensionManager(c)
	if mgr == nil {
		return
	}
	const maxImportBytes = 4 << 20
	rawBody, err := io.ReadAll(io.LimitReader(c.Request.Body, maxImportBytes+1))
	if err != nil {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
		return
	}
	if len(rawBody) > maxImportBytes {
		resp.Error(c, http.StatusBadRequest, "routing policy import payload too large")
		return
	}
	payload := bytes.TrimSpace(rawBody)
	if len(payload) == 0 {
		resp.Error(c, http.StatusBadRequest, "empty routing policy import payload")
		return
	}
	if payload[0] == '{' {
		var doc map[string]any
		if err := json.Unmarshal(payload, &doc); err == nil {
			if rawPolicies, ok := doc["policies"].([]any); ok {
				changed := false
				for _, elem := range rawPolicies {
					item, ok := elem.(map[string]any)
					if !ok {
						continue
					}
					yamlStr, _ := item["policy_yaml"].(string)
					pj, hasPJ := item["policy_json"].(string)
					if item["policy"] == nil && strings.TrimSpace(yamlStr) == "" && hasPJ && strings.TrimSpace(pj) != "" {
						var specObj map[string]any
						if err := json.Unmarshal([]byte(pj), &specObj); err != nil {
							resp.Error(c, http.StatusBadRequest, "invalid policy_json in import item")
							return
						}
						item["policy"] = specObj
						delete(item, "policy_json")
						changed = true
					}
				}
				if changed {
					normalized, err := json.Marshal(doc)
					if err != nil {
						resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
						return
					}
					payload = normalized
				}
			}
		}
	}
	res, err := mgr.ImportRoutingPoliciesRaw(c.Request.Context(), payload)
	if err != nil {
		extensionWriteError(c, err)
		return
	}
	resp.Success(c, res)
}
