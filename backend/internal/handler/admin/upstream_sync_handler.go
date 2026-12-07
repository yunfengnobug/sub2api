package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// UpstreamSyncHandler 上游同步管理接口。
//
// 所有接口都在管理员路由组下（已挂管理员鉴权 + 审计中间件）。
// 密码只允许写入，永不返回给前端。
type UpstreamSyncHandler struct {
	syncService *service.UpstreamSyncService
}

// NewUpstreamSyncHandler 创建上游同步 handler。
func NewUpstreamSyncHandler(syncService *service.UpstreamSyncService) *UpstreamSyncHandler {
	return &UpstreamSyncHandler{syncService: syncService}
}

// upstreamSyncUpstreamID 从 query 或 JSON body 里取上游 ID。
//
// 只有一个上游时允许不传（兼容旧调用），多个上游时服务端会要求显式指定。
func upstreamSyncUpstreamID(c *gin.Context) string {
	if id := c.Query("upstream_id"); id != "" {
		return id
	}
	var body struct {
		UpstreamID string `json:"upstream_id"`
	}
	// body 可能为空（旧的 preview 调用就是空 body），解析失败时按未指定处理。
	_ = c.ShouldBindJSON(&body)
	return body.UpstreamID
}

// ListUpstreams 返回全部上游配置（不含密码）。
func (h *UpstreamSyncHandler) ListUpstreams(c *gin.Context) {
	list, err := h.syncService.ListUpstreams(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, list)
}

// SaveUpstream 新增或更新一个上游配置（地址、账号、密码、前缀与加价倍率）。
func (h *UpstreamSyncHandler) SaveUpstream(c *gin.Context) {
	var req service.UpstreamSyncConfigInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请求参数错误："+err.Error())
		return
	}
	cfg, err := h.syncService.SaveUpstream(c.Request.Context(), &req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, cfg)
}

// DeleteUpstream 删除一个上游配置及其映射（不动本地分组、渠道与账号）。
func (h *UpstreamSyncHandler) DeleteUpstream(c *gin.Context) {
	if err := h.syncService.DeleteUpstream(c.Request.Context(), c.Param("id")); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

// TestConnection 用已保存的凭据测试上游连通性。
func (h *UpstreamSyncHandler) TestConnection(c *gin.Context) {
	result, err := h.syncService.TestConnection(c.Request.Context(), upstreamSyncUpstreamID(c))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

// GetState 返回当前的上游 ↔ 本地映射关系。
func (h *UpstreamSyncHandler) GetState(c *gin.Context) {
	state, err := h.syncService.GetState(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, state)
}

// ListLinks 返回已映射分组，可按上游筛选。
func (h *UpstreamSyncHandler) ListLinks(c *gin.Context) {
	links, err := h.syncService.ListLinks(c.Request.Context(), c.Query("upstream_id"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, links)
}

// BackfillPrefixes 给已映射分组补上前缀，不改映射。
func (h *UpstreamSyncHandler) BackfillPrefixes(c *gin.Context) {
	var req struct {
		UpstreamID string `json:"upstream_id"`
	}
	_ = c.ShouldBindJSON(&req)
	result, err := h.syncService.BackfillPrefixes(c.Request.Context(), req.UpstreamID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

// Preview 拉取上游并生成差异计划（除缺失计数外不写库）。
func (h *UpstreamSyncHandler) Preview(c *gin.Context) {
	plan, err := h.syncService.Preview(c.Request.Context(), upstreamSyncUpstreamID(c))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, plan)
}

// ApplySafe 只写入倍率、标价、有标价的新模型和 Key 轮换。
func (h *UpstreamSyncHandler) ApplySafe(c *gin.Context) {
	var req struct {
		UpstreamID string `json:"upstream_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请求参数错误："+err.Error())
		return
	}
	result, err := h.syncService.ApplySafe(c.Request.Context(), req.UpstreamID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

// Apply 按管理员确认后的决定写入本地数据。
func (h *UpstreamSyncHandler) Apply(c *gin.Context) {
	var req service.UpstreamSyncApplyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请求参数错误："+err.Error())
		return
	}
	result, err := h.syncService.Apply(c.Request.Context(), &req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

// Recalculate 用尚未保存的加价倍率重新预览。
func (h *UpstreamSyncHandler) Recalculate(c *gin.Context) {
	var req struct {
		UpstreamID      string                               `json:"upstream_id"`
		Markup          float64                              `json:"markup"`
		MarkupOverrides []service.UpstreamSyncMarkupOverride `json:"markup_overrides"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请求参数错误："+err.Error())
		return
	}
	plan, err := h.syncService.Recalculate(c.Request.Context(), req.UpstreamID, req.Markup, req.MarkupOverrides)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, plan)
}

// ListPendingPrices 返回最近一次预览记下的待核价模型。
func (h *UpstreamSyncHandler) ListPendingPrices(c *gin.Context) {
	list, err := h.syncService.ListPendingPrices(c.Request.Context(), c.Query("upstream_id"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, list)
}

// PreviewPendingPrices 预览粘贴的标价将写入哪些渠道。
func (h *UpstreamSyncHandler) PreviewPendingPrices(c *gin.Context) {
	var req struct {
		UpstreamID string `json:"upstream_id"`
		Document   string `json:"document"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请求参数错误："+err.Error())
		return
	}
	out, err := h.syncService.PreviewPendingPrices(c.Request.Context(), req.UpstreamID, req.Document)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, out)
}

// ApplyPendingPrices 把预览通过的标价写入对应渠道。
func (h *UpstreamSyncHandler) ApplyPendingPrices(c *gin.Context) {
	var req struct {
		UpstreamID string `json:"upstream_id"`
		Document   string `json:"document"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请求参数错误："+err.Error())
		return
	}
	out, err := h.syncService.ApplyPendingPrices(c.Request.Context(), req.UpstreamID, req.Document)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, out)
}

// GeneratePriceText 按当前加价倍率生成不含上游信息的价格文案。
func (h *UpstreamSyncHandler) GeneratePriceText(c *gin.Context) {
	var req service.UpstreamSyncPriceTextRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请求参数错误："+err.Error())
		return
	}
	result, err := h.syncService.GeneratePriceText(c.Request.Context(), &req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}
