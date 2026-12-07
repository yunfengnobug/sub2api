package service

import (
	"math"
	"path"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// upstreamSyncEffectiveMarkup 取某个平台实际使用的加价倍率。
//
// 平台覆盖优先于全局倍率。模型覆盖不改分组倍率，只缩放该模型的渠道标价。
func upstreamSyncEffectiveMarkup(cfg *UpstreamSyncConfig, platform string) float64 {
	markup := UpstreamSyncDefaultMarkup
	if cfg != nil && cfg.Markup > 0 {
		markup = cfg.Markup
	}
	if cfg == nil {
		return markup
	}
	for _, item := range cfg.MarkupOverrides {
		if item.Scope == UpstreamSyncMarkupScopePlatform && strings.EqualFold(strings.TrimSpace(item.Match), strings.TrimSpace(platform)) {
			return item.Markup
		}
	}
	return markup
}

// upstreamSyncTargetRate 本地分组倍率 = 上游分组倍率 × 本站加价。
func upstreamSyncTargetRate(cfg *UpstreamSyncConfig, group UpstreamSyncGroup) float64 {
	return roundRate(group.RateMultiplier * upstreamSyncEffectiveMarkup(cfg, group.Platform))
}

// upstreamSyncModelPriceScale 模型覆盖相对分组加价的缩放。
//
// 同一分组共用一个倍率。某个模型要单独加价时，渠道里的标价乘上
// 模型倍率 / 分组倍率，用户实付仍然等于标价 × 分组倍率。
func upstreamSyncModelPriceScale(cfg *UpstreamSyncConfig, model string, groupMarkup float64) float64 {
	if cfg == nil || groupMarkup <= 0 {
		return 1
	}
	for _, item := range cfg.MarkupOverrides {
		if item.Scope != UpstreamSyncMarkupScopeModel {
			continue
		}
		if upstreamSyncModelMatches(item.Match, model) {
			return item.Markup / groupMarkup
		}
	}
	return 1
}

func upstreamSyncModelMatches(pattern, model string) bool {
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	model = strings.ToLower(strings.TrimSpace(model))
	if pattern == "" || model == "" {
		return false
	}
	ok, err := path.Match(pattern, model)
	if err != nil {
		return pattern == model
	}
	return ok
}

func validateUpstreamSyncMarkup(markup float64) error {
	if math.IsNaN(markup) || math.IsInf(markup, 0) || markup < UpstreamSyncMinMarkup || markup > UpstreamSyncMaxMarkup {
		return infraerrors.BadRequest("UPSTREAM_SYNC_INVALID_MARKUP", "加价倍率必须在 1 到 100 之间，1 表示不加价")
	}
	return nil
}

// upstreamSyncStoredPricing 写入渠道的标价。没有模型覆盖时与上游标价一致。
func upstreamSyncStoredPricing(cfg *UpstreamSyncConfig, model UpstreamSyncPlazaModel, groupPlatform string) ChannelModelPricing {
	pricing := normalizeUpstreamPricing(model, groupPlatform)
	platform := pricing.Platform
	if platform == "" {
		platform = groupPlatform
	}
	groupMarkup := upstreamSyncEffectiveMarkup(cfg, platform)
	scale := upstreamSyncModelPriceScale(cfg, model.Name, groupMarkup)
	return scaleChannelPricing(pricing, scale)
}

func scaleChannelPricing(pricing ChannelModelPricing, scale float64) ChannelModelPricing {
	if scale == 1 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		return pricing
	}
	pricing.InputPrice = scalePrice(pricing.InputPrice, scale)
	pricing.OutputPrice = scalePrice(pricing.OutputPrice, scale)
	pricing.CacheWritePrice = scalePrice(pricing.CacheWritePrice, scale)
	pricing.CacheWrite1hPrice = scalePrice(pricing.CacheWrite1hPrice, scale)
	pricing.CacheWrite12hPrice = scalePrice(pricing.CacheWrite12hPrice, scale)
	pricing.CacheReadPrice = scalePrice(pricing.CacheReadPrice, scale)
	pricing.ImageInputPrice = scalePrice(pricing.ImageInputPrice, scale)
	pricing.ImageOutputPrice = scalePrice(pricing.ImageOutputPrice, scale)
	pricing.PerRequestPrice = scalePrice(pricing.PerRequestPrice, scale)
	for i := range pricing.Intervals {
		pricing.Intervals[i].InputPrice = scalePrice(pricing.Intervals[i].InputPrice, scale)
		pricing.Intervals[i].OutputPrice = scalePrice(pricing.Intervals[i].OutputPrice, scale)
		pricing.Intervals[i].CacheWritePrice = scalePrice(pricing.Intervals[i].CacheWritePrice, scale)
		pricing.Intervals[i].CacheWrite1hPrice = scalePrice(pricing.Intervals[i].CacheWrite1hPrice, scale)
		pricing.Intervals[i].CacheWrite12hPrice = scalePrice(pricing.Intervals[i].CacheWrite12hPrice, scale)
		pricing.Intervals[i].CacheReadPrice = scalePrice(pricing.Intervals[i].CacheReadPrice, scale)
		pricing.Intervals[i].PerRequestPrice = scalePrice(pricing.Intervals[i].PerRequestPrice, scale)
	}
	return pricing
}

func scalePrice(price *float64, scale float64) *float64 {
	if price == nil {
		return nil
	}
	value := *price * scale
	return &value
}
