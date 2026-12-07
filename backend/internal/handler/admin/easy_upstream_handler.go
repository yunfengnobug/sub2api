package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// EasyUpstreamHandler 上游快速接入接口。
//
// 挂在管理员路由组下（已挂管理员鉴权 + 审计中间件）。
// 上游 Key 只允许写入，响应里永不回显。
type EasyUpstreamHandler struct {
	svc *service.EasyUpstreamService
}

// NewEasyUpstreamHandler 创建 handler。
func NewEasyUpstreamHandler(svc *service.EasyUpstreamService) *EasyUpstreamHandler {
	return &EasyUpstreamHandler{svc: svc}
}

// Platforms 返回可选平台，供前端渲染下拉。
func (h *EasyUpstreamHandler) Platforms(c *gin.Context) {
	response.Success(c, service.EasyUpstreamPlatforms())
}

// Preview 演练：只校验并说明将要做什么，不写库。
func (h *EasyUpstreamHandler) Preview(c *gin.Context) {
	var req service.EasyUpstreamInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请求参数错误："+err.Error())
		return
	}
	out, err := h.svc.Preview(c.Request.Context(), &req)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, out)
}

// Apply 落地配置。
func (h *EasyUpstreamHandler) Apply(c *gin.Context) {
	var req service.EasyUpstreamInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请求参数错误："+err.Error())
		return
	}
	out, err := h.svc.Apply(c.Request.Context(), &req)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, out)
}
