package admin

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// EasyUpstreamHandler 上游快速接入接口。
//
// 挂在管理员路由组下（已挂管理员鉴权 + 审计中间件）。
// 上游 Key 只允许写入，响应里永不回显。
type EasyUpstreamHandler struct {
	svc  *service.EasyUpstreamService
	sync *service.UpstreamSyncService
}

// NewEasyUpstreamHandler 创建 handler。
func NewEasyUpstreamHandler(svc *service.EasyUpstreamService, sync *service.UpstreamSyncService) *EasyUpstreamHandler {
	return &EasyUpstreamHandler{svc: svc, sync: sync}
}

// Platforms 返回可选平台，供前端渲染下拉。
func (h *EasyUpstreamHandler) Platforms(c *gin.Context) {
	response.Success(c, service.EasyUpstreamPlatforms())
}

// Preview 已停用。分组创建只走 Onboard 和 Confirm，避免两套语义。
func (h *EasyUpstreamHandler) Preview(c *gin.Context) {
	easyUpstreamGone(c)
}

// Apply 已停用。分组创建只走 Onboard 和 Confirm，避免两套语义。
func (h *EasyUpstreamHandler) Apply(c *gin.Context) {
	easyUpstreamGone(c)
}

func easyUpstreamGone(c *gin.Context) {
	c.Header("Deprecation", "true")
	response.Error(c, http.StatusGone, "该接口已停用。请使用上游管理中的接入确认，分组只从那里创建。")
}

// Onboard 保存上游档案并返回发现结果，尚未创建分组。
func (h *EasyUpstreamHandler) Onboard(c *gin.Context) {
	if h.sync == nil {
		response.BadRequest(c, "上游同步不可用")
		return
	}
	var req service.UpstreamSyncOnboardInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请求参数错误："+err.Error())
		return
	}
	out, err := h.sync.Onboard(c.Request.Context(), &req)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, out)
}

// Confirm 按最新预览一次性创建分组和账号，并写入同步映射。
func (h *EasyUpstreamHandler) Confirm(c *gin.Context) {
	if h.sync == nil {
		response.BadRequest(c, "上游同步不可用")
		return
	}
	var req struct {
		UpstreamID string `json:"upstream_id"`
		SmokeTest  *bool  `json:"smoke_test"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请求参数错误："+err.Error())
		return
	}
	out, err := h.sync.ConfirmFirstRun(c.Request.Context(), req.UpstreamID, req.SmokeTest)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, out)
}
