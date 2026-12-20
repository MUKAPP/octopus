package handlers

import (
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/op"
	"github.com/bestruirui/octopus/internal/price"
	"github.com/bestruirui/octopus/internal/server/middleware"
	"github.com/bestruirui/octopus/internal/server/resp"
	"github.com/bestruirui/octopus/internal/server/router"
	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
)

func init() {
	router.NewGroupRouter("/api/v1/model").
		Use(middleware.Auth()).
		Use(middleware.RequireJSON()).
		AddRoute(
			router.NewRoute("/batch", http.MethodPost).
				Handle(batchPrices),
		).
		AddRoute(
			router.NewRoute("/estimate", http.MethodPost).
				Handle(estimatePrice),
		).
		AddRoute(
			router.NewRoute("/sync-report", http.MethodGet).
				Handle(syncReport),
		).
		AddRoute(
			router.NewRoute("/list", http.MethodGet).
				Handle(listLLM),
		).
		AddRoute(
			router.NewRoute("/create", http.MethodPost).
				Handle(createLLM),
		).
		AddRoute(
			router.NewRoute("/channel", http.MethodGet).
				Handle(listLLMByChannel),
		).
		AddRoute(
			router.NewRoute("/update", http.MethodPost).
				Handle(updateLLM),
		).
		AddRoute(
			router.NewRoute("/delete", http.MethodPost).
				Handle(deleteLLM),
		).
		AddRoute(
			router.NewRoute("/update-price", http.MethodPost).
				Handle(updateLLMPrice),
		).
		AddRoute(
			router.NewRoute("/rebuild-price", http.MethodPost).
				Handle(rebuildLLMPrice),
		).
		AddRoute(
			router.NewRoute("/last-update-time", http.MethodGet).
				Handle(getLastUpdateTime),
		)
	router.NewGroupRouter("/v1").
		Use(middleware.APIKeyAuth()).
		AddRoute(
			router.NewRoute("/models", http.MethodGet).
				Handle(getModelList),
		)
}

func getModelList(c *gin.Context) {
	models, err := op.GroupListModel(c.Request.Context())
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	if supportedModelsValue := c.GetString("supported_models"); supportedModelsValue != "" {
		supportedModels := lo.Map(strings.Split(supportedModelsValue, ","), func(s string, _ int) string {
			return strings.TrimSpace(s)
		})
		models = lo.Filter(models, func(m string, _ int) bool {
			return lo.Contains(supportedModels, m)
		})
	}

	if c.GetHeader("x-api-key") != "" {
		var anthropicModels []model.AnthropicModel
		for _, m := range models {
			anthropicModels = append(anthropicModels, model.AnthropicModel{
				ID:          m,
				CreatedAt:   "2024-01-01T00:00:00Z",
				DisplayName: m,
				Type:        "model",
			})
		}
		response := gin.H{
			"data":     anthropicModels,
			"has_more": false,
		}
		if len(anthropicModels) > 0 {
			response["first_id"] = anthropicModels[0].ID
			response["last_id"] = anthropicModels[len(anthropicModels)-1].ID
		}
		c.JSON(200, response)
	} else {
		var openAIModels []model.OpenAIModel
		for _, m := range models {
			openAIModels = append(openAIModels, model.OpenAIModel{
				ID:      m,
				Object:  "model",
				Created: 1763395200,
				OwnedBy: "octopus",
			})
		}
		c.JSON(200, gin.H{
			"success": true,
			"data":    openAIModels,
			"object":  "list",
		})
	}
}

func listLLM(c *gin.Context) {
	models, err := op.LLMList(c.Request.Context())
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	type row struct {
		model.LLMInfo
		Active model.LLMPrice  `json:"active"`
		Preset *model.LLMPrice `json:"preset,omitempty"`
	}
	rows := make([]row, 0, len(models))
	now := time.Now()
	for _, m := range models {
		m.PriceSource = m.Source()
		rows = append(rows, row{m, m.At(now), price.Preset(m.Name)})
	}
	resp.Success(c, rows)
}

func listLLMByChannel(c *gin.Context) {
	channels, err := op.ChannelLLMList(c.Request.Context())
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, channels)
}

func createLLM(c *gin.Context) {
	var llmInfo model.LLMInfo
	if err := c.ShouldBindJSON(&llmInfo); err != nil {
		resp.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	llmInfo.Name = strings.ToLower(strings.TrimSpace(llmInfo.Name))
	if llmInfo.Name == "" {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidParam)
		return
	}
	if err := price.Prepare(&llmInfo); err != nil {
		resp.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := op.LLMCreate(llmInfo, c.Request.Context()); err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, llmInfo)
}

func updateLLM(c *gin.Context) {
	var llmInfo model.LLMInfo
	if err := c.ShouldBindJSON(&llmInfo); err != nil {
		resp.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	llmInfo.Name = strings.ToLower(strings.TrimSpace(llmInfo.Name))
	if llmInfo.Name == "" {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidParam)
		return
	}
	if err := price.Prepare(&llmInfo); err != nil {
		resp.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := op.LLMUpdate(llmInfo, c.Request.Context()); err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, llmInfo)
}

func deleteLLM(c *gin.Context) {
	var req struct {
		Name string `json:"name" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	req.Name = strings.ToLower(strings.TrimSpace(req.Name))
	if req.Name == "" {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidParam)
		return
	}
	if err := op.LLMDelete(req.Name, c.Request.Context()); err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, nil)
}

func updateLLMPrice(c *gin.Context) {
	err := price.UpdateLLMPrice(c.Request.Context())
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, nil)
}

// rebuildLLMPrice removes only unpriced unreferenced rows, preserving custom prices.
func rebuildLLMPrice(c *gin.Context) {
	ctx := c.Request.Context()
	if err := op.LLMCleanupGhosts(ctx); err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}

	count, err := op.RefreshPrices(ctx, price.Preset, nil)
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, gin.H{"count": count})
}

func getLastUpdateTime(c *gin.Context) {
	report, err := op.LastPriceSync(c.Request.Context())
	if err != nil {
		resp.Error(c, 500, err.Error())
		return
	}
	resp.Success(c, report.At)
}

func syncReport(c *gin.Context) {
	report, err := op.LastPriceSync(c.Request.Context())
	if err != nil {
		resp.Error(c, 500, err.Error())
		return
	}
	resp.Success(c, report)
}

func batchPrices(c *gin.Context) {
	var changes []model.PriceChange
	if err := c.ShouldBindJSON(&changes); err != nil || len(changes) == 0 {
		resp.Error(c, 400, resp.ErrInvalidParam)
		return
	}
	cleanup := c.Query("cleanup") == "true"
	for _, change := range changes {
		if cleanup {
			continue
		}
		info := model.LLMInfo{Name: change.Name, LLMPrice: change.After}
		if err := price.Prepare(&info); err != nil {
			resp.Error(c, 400, err.Error())
			return
		}
		if !reflect.DeepEqual(info.LLMPrice, change.After) {
			resp.Error(c, 409, "price preview out of date")
			return
		}
	}
	if err := op.ApplyPriceChanges(c.Request.Context(), changes, cleanup); err != nil {
		resp.Error(c, 409, err.Error())
		return
	}
	resp.Success(c, len(changes))
}

func estimatePrice(c *gin.Context) {
	var req struct {
		Model model.LLMInfo    `json:"model"`
		At    time.Time        `json:"at"`
		Usage model.PriceUsage `json:"usage"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.At.IsZero() || req.Usage.Input < 0 || req.Usage.Output < 0 || req.Usage.Read < 0 || req.Usage.Write < 0 || req.Usage.Read > req.Usage.Input-req.Usage.Write {
		resp.Error(c, 400, resp.ErrInvalidParam)
		return
	}
	if err := price.Prepare(&req.Model); err != nil {
		resp.Error(c, 400, err.Error())
		return
	}
	active, rule := req.Model.Resolve(req.At)
	resp.Success(c, gin.H{"rule": rule, "cost": active.Cost(req.Usage), "base": req.Model.Cost(req.Usage), "source": req.Model.PriceSource})
}
