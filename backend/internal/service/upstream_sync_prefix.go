package service

import (
	"context"
	"sort"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// UpstreamSyncLinkView 给管理员看的来源映射，不含上游域名。
type UpstreamSyncLinkView struct {
	UpstreamID      string `json:"upstream_id"`
	Prefix          string `json:"prefix"`
	AdminLabel      string `json:"admin_label,omitempty"`
	LocalGroupID    int64  `json:"local_group_id"`
	LocalGroupName  string `json:"local_group_name,omitempty"`
	UpstreamGroupID int64  `json:"upstream_group_id"`
	HasPrefix       bool   `json:"has_prefix"`
}

// UpstreamSyncPrefixRename 一次前缀回填的分组改名。
type UpstreamSyncPrefixRename struct {
	UpstreamID   string `json:"upstream_id"`
	Prefix       string `json:"prefix"`
	LocalGroupID int64  `json:"local_group_id"`
	From         string `json:"from"`
	To           string `json:"to"`
	Status       string `json:"status"`
	Message      string `json:"message,omitempty"`
}

// ListLinks 按上游列出已映射的本地分组，供后台筛选来源。
func (s *UpstreamSyncService) ListLinks(ctx context.Context, upstreamID string) ([]UpstreamSyncLinkView, error) {
	configs, err := s.loadUpstreams(ctx)
	if err != nil {
		return nil, err
	}
	var groups []Group
	if s.admin != nil {
		if local, err := s.loadLocal(ctx); err == nil {
			groups = local.groups
		}
	}
	return buildUpstreamSyncLinks(configs, s.loadState(ctx), groups, upstreamID), nil
}

func buildUpstreamSyncLinks(configs []*UpstreamSyncConfig, state *UpstreamSyncState, groups []Group, upstreamID string) []UpstreamSyncLinkView {
	byID := map[string]*UpstreamSyncConfig{}
	for _, cfg := range configs {
		if cfg != nil {
			byID[cfg.ID] = cfg
		}
	}
	groupName := map[int64]string{}
	for _, group := range groups {
		groupName[group.ID] = group.Name
	}
	upstreamID = strings.TrimSpace(upstreamID)
	out := make([]UpstreamSyncLinkView, 0)
	if state == nil {
		return out
	}
	for _, link := range state.Groups {
		if link == nil || link.LocalGroupID <= 0 {
			continue
		}
		if upstreamID != "" && link.UpstreamID != upstreamID {
			continue
		}
		cfg := byID[link.UpstreamID]
		item := UpstreamSyncLinkView{
			UpstreamID:      link.UpstreamID,
			LocalGroupID:    link.LocalGroupID,
			LocalGroupName:  groupName[link.LocalGroupID],
			UpstreamGroupID: link.UpstreamGroupID,
		}
		if cfg != nil {
			item.Prefix = cfg.Prefix
			item.AdminLabel = cfg.AdminLabel
			item.HasPrefix = upstreamSyncNameHasPrefix(item.LocalGroupName, cfg.Prefix)
		}
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].UpstreamID != out[j].UpstreamID {
			return out[i].UpstreamID < out[j].UpstreamID
		}
		return out[i].LocalGroupID < out[j].LocalGroupID
	})
	return out
}

// BackfillPrefixes 给已映射、但分组名还没带前缀的分组补上 [前缀]。
//
// 只改名称。映射键、倍率、模型和价格都保持原样。模型广场读的是分组名，所以会跟着变。
func (s *UpstreamSyncService) BackfillPrefixes(ctx context.Context, upstreamID string) ([]UpstreamSyncPrefixRename, error) {
	configs, err := s.loadUpstreams(ctx)
	if err != nil {
		return nil, err
	}
	if s.admin == nil {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_ADMIN_UNAVAILABLE", "分组服务不可用")
	}
	local, err := s.loadLocal(ctx)
	if err != nil {
		return nil, err
	}
	plan := planUpstreamPrefixBackfill(configs, s.loadState(ctx), local.groups, upstreamID)
	for i := range plan {
		if plan[i].Status != "planned" {
			continue
		}
		if _, err := s.admin.UpdateGroup(ctx, plan[i].LocalGroupID, &UpdateGroupInput{Name: plan[i].To}); err != nil {
			plan[i].Status = "failed"
			plan[i].Message = err.Error()
			continue
		}
		if s.channelSvc != nil {
			if ch := local.channelByGroup[plan[i].LocalGroupID]; ch != nil && ch.Name == plan[i].From {
				if _, err := s.channelSvc.Update(ctx, ch.ID, &UpdateChannelInput{Name: plan[i].To}); err != nil {
					plan[i].Status = "applied"
					plan[i].Message = "分组已改名，渠道改名失败：" + err.Error()
					continue
				}
			}
		}
		plan[i].Status = "applied"
		plan[i].Message = "已补上前缀"
	}
	return plan, nil
}

func planUpstreamPrefixBackfill(configs []*UpstreamSyncConfig, state *UpstreamSyncState, groups []Group, upstreamID string) []UpstreamSyncPrefixRename {
	byID := map[string]*UpstreamSyncConfig{}
	for _, cfg := range configs {
		if cfg != nil {
			byID[cfg.ID] = cfg
		}
	}
	groupByID := map[int64]Group{}
	nameOwner := map[string]int64{}
	for _, group := range groups {
		groupByID[group.ID] = group
		nameOwner[strings.ToLower(strings.TrimSpace(group.Name))] = group.ID
	}
	upstreamID = strings.TrimSpace(upstreamID)
	out := make([]UpstreamSyncPrefixRename, 0)
	if state == nil {
		return out
	}
	for _, link := range state.Groups {
		if link == nil || link.LocalGroupID <= 0 {
			continue
		}
		if upstreamID != "" && link.UpstreamID != upstreamID {
			continue
		}
		cfg := byID[link.UpstreamID]
		group, ok := groupByID[link.LocalGroupID]
		if cfg == nil || !ok {
			continue
		}
		if upstreamSyncNameHasPrefix(group.Name, cfg.Prefix) {
			continue
		}
		item := UpstreamSyncPrefixRename{
			UpstreamID:   cfg.ID,
			Prefix:       cfg.Prefix,
			LocalGroupID: group.ID,
			From:         group.Name,
			To:           upstreamSyncPrefixedName(cfg.Prefix, group.Name),
			Status:       "planned",
		}
		if leaks := detectUpstreamSyncLeaks(item.To, cfg.BaseURL); len(leaks) > 0 {
			item.Status = "skipped"
			item.Message = "新名称包含不可对外的信息"
			out = append(out, item)
			continue
		}
		if owner, exists := nameOwner[strings.ToLower(item.To)]; exists && owner != group.ID {
			item.Status = "skipped"
			item.Message = "本地已有同名分组"
			out = append(out, item)
			continue
		}
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].LocalGroupID < out[j].LocalGroupID })
	return out
}
