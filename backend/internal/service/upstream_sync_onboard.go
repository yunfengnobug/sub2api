package service

import (
	"context"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// UpstreamSyncOnboardInput 快速接入向导的入参。
//
// 只收连接信息和加价策略。模型和价格由预览从上游发现，不再要求管理员手填。
type UpstreamSyncOnboardInput struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Prefix     string   `json:"prefix"`
	AdminLabel string   `json:"admin_label"`
	BaseURL    string   `json:"base_url"`
	Email      string   `json:"email"`
	Password   string   `json:"password"`
	APIKeys    []string `json:"api_keys"`
	Markup     *float64 `json:"markup"`
	SyncMode   string   `json:"sync_mode"`
	AutoApply  *bool    `json:"auto_apply"`
}

// UpstreamSyncOnboardResult 向导第一步的结果：档案已保存，分组尚未写入。
type UpstreamSyncOnboardResult struct {
	Config    *UpstreamSyncConfigView   `json:"config"`
	Plan      *UpstreamSyncPlan         `json:"plan"`
	Decisions *UpstreamSyncApplyRequest `json:"decisions"`
}

// Onboard 保存上游档案并立刻预览差异。
//
// 档案先落库，这样广场关闭或登录失败时，管理员仍能在上游同步页重试，
// 而不用重新填写密码。预览失败时配置已经保存，调用方应把错误原样返回。
func (s *UpstreamSyncService) Onboard(ctx context.Context, input *UpstreamSyncOnboardInput) (*UpstreamSyncOnboardResult, error) {
	if input == nil {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_INVALID_CONFIG", "配置不能为空")
	}
	prefix := strings.TrimSpace(input.Prefix)
	id := strings.TrimSpace(input.ID)
	if prefix == "" {
		list, err := s.loadUpstreams(ctx)
		if err != nil {
			return nil, err
		}
		if id == "" {
			prefix = strings.ToUpper(nextUpstreamSyncID(filterConfiguredUpstreams(list)))
		} else {
			prefix = strings.ToUpper(id)
		}
	}
	view, err := s.SaveUpstream(ctx, &UpstreamSyncConfigInput{
		ID:         id,
		Name:       input.Name,
		Prefix:     prefix,
		AdminLabel: input.AdminLabel,
		BaseURL:    input.BaseURL,
		Email:      input.Email,
		Password:   input.Password,
		APIKeys:    input.APIKeys,
		Markup:     input.Markup,
		SyncMode:   input.SyncMode,
		AutoApply:  input.AutoApply,
	})
	if err != nil {
		return nil, err
	}
	plan, err := s.Preview(ctx, view.ID)
	if err != nil {
		return nil, err
	}
	return &UpstreamSyncOnboardResult{
		Config:    view,
		Plan:      plan,
		Decisions: buildFirstRunApply(plan, nil),
	}, nil
}

// ConfirmFirstRun 按当前预览一次性创建尚未映射的分组和账号。
//
// 决定在服务端重新生成，避免前端把过期的分组 ID 或未带前缀的名称写进来。
// 已映射且有字段变化的分组会一起更新；消失、停用、删除和未适配平台留给人工确认。
func (s *UpstreamSyncService) ConfirmFirstRun(ctx context.Context, upstreamID string, smoke *bool) (*UpstreamSyncApplyResult, error) {
	plan, err := s.Preview(ctx, upstreamID)
	if err != nil {
		return nil, err
	}
	return s.Apply(ctx, buildFirstRunApply(plan, smoke))
}

// buildFirstRunApply 把预览转成「全部新建 + 已映射则更新」的决定。
func buildFirstRunApply(plan *UpstreamSyncPlan, smoke *bool) *UpstreamSyncApplyRequest {
	req := &UpstreamSyncApplyRequest{SmokeTest: smoke}
	if plan == nil {
		return req
	}
	req.UpstreamID = plan.UpstreamID
	for _, item := range plan.Groups {
		switch item.Action {
		case "unmapped":
			if cand, ok := upstreamSyncPickClaim(item.Candidates); ok {
				id := cand.LocalGroupID
				req.Groups = append(req.Groups, UpstreamSyncGroupDecision{
					UpstreamGroupID: item.UpstreamGroupID,
					Action:          "update",
					LocalGroupID:    &id,
					Name:            cand.Name,
					Description:     cand.Description,
					SyncModels:      true,
					SyncPricing:     true,
					ConfirmText:     false,
				})
				continue
			}
			name := strings.TrimSpace(item.Text.SuggestedName)
			if name == "" {
				continue
			}
			req.Groups = append(req.Groups, UpstreamSyncGroupDecision{
				UpstreamGroupID: item.UpstreamGroupID,
				Action:          "create",
				Name:            name,
				Description:     item.Text.SuggestedDescription,
				SyncModels:      true,
				SyncPricing:     true,
				ConfirmText:     true,
			})
		case "update", "unchanged":
			if item.LocalGroupID == nil {
				continue
			}
			req.Groups = append(req.Groups, UpstreamSyncGroupDecision{
				UpstreamGroupID: item.UpstreamGroupID,
				Action:          "update",
				LocalGroupID:    item.LocalGroupID,
				Name:            firstNonEmpty(item.Text.SuggestedName, item.Text.CurrentName),
				Description:     item.Text.SuggestedDescription,
				SyncModels:      true,
				SyncPricing:     true,
				ConfirmText:     item.Action == "update" && item.Text.NeedsConfirm,
			})
		}
	}
	for _, item := range plan.Accounts {
		switch item.Action {
		case "create", "update":
			req.Accounts = append(req.Accounts, UpstreamSyncAccountDecision{
				UpstreamKeyID:  item.UpstreamKeyID,
				Action:         item.Action,
				LocalAccountID: item.LocalAccountID,
			})
		}
	}
	return req
}
