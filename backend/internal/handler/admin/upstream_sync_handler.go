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

// GetConfig 返回上游同步配置（不含密码）。
func (h *UpstreamSyncHandler) GetConfig(c *gin.Context) {
	cfg, err := h.syncService.GetConfig(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, cfg)
}

// UpdateConfig 保存上游站点地址、账号、密码与加价倍率。
func (h *UpstreamSyncHandler) UpdateConfig(c *gin.Context) {
	var req service.UpstreamSyncConfigInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请求参数错误："+err.Error())
		return
	}
	cfg, err := h.syncService.SaveConfig(c.Request.Context(), &req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, cfg)
}

// TestConnection 用已保存的凭据测试上游连通性。
func (h *UpstreamSyncHandler) TestConnection(c *gin.Context) {
	result, err := h.syncService.TestConnection(c.Request.Context())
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

// Preview 拉取上游并生成差异计划（不写库）。
func (h *UpstreamSyncHandler) Preview(c *gin.Context) {
	plan, err := h.syncService.Preview(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, plan)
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
