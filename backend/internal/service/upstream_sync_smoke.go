package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// 新建账号的一次性冒烟验证。
//
// 这与「用户进页面全量检测」完全是两回事：
//   - 全量检测：200 个模型 × 每次进页面 × 用户付费 ≈ $5.9/次，不可行；
//   - 这里：只测本次新建的账号各 1 个模型，管理员手动触发，15 个账号约 $0.45，
//     且只在同步时跑一次。
//
// 换来的是「同步出来的账号立刻知道能不能用」，而不是等真实用户报 404。
// 探测直接打上游（用刚拿到的 key + 适配表里的 base_url / UA / 认证头），
// 不经过本地网关，因此不需要给任何本地用户充值。

const (
	// upstreamSyncProbeTimeout 单次探测超时。
	upstreamSyncProbeTimeout = 90 * time.Second
	// upstreamSyncProbeInputTokens 估算成本用的输入 token 数。
	//
	// 实测上游每次请求都会注入约 8000 tokens 的 prompt，我们这边内容再短也省不掉。
	upstreamSyncProbeInputTokens = 8000
	// upstreamSyncProbeOutputTokens 探测请求的输出 token 上限。
	upstreamSyncProbeOutputTokens = 1
)

// smokeTestEnabled 判断是否执行冒烟验证（未显式关闭即开启）。
func smokeTestEnabled(flag *bool) bool {
	return flag == nil || *flag
}

// runSmokeTests 对本次新建成功的账号各发一次最小请求，返回验证结果与估算成本。
func (s *UpstreamSyncService) runSmokeTests(
	ctx context.Context,
	cfg *UpstreamSyncConfig,
	up *upstreamSyncUpstream,
	decisions []UpstreamSyncAccountDecision,
	outcomes []UpstreamSyncApplyOutcome,
) ([]UpstreamSyncVerification, float64) {
	if cfg == nil || up == nil {
		return nil, 0
	}

	outcomeByID := map[string]*UpstreamSyncApplyOutcome{}
	for i := range outcomes {
		outcomeByID[outcomes[i].ID] = &outcomes[i]
	}

	results := make([]UpstreamSyncVerification, 0, len(outcomes))
	total := 0.0
	for _, decision := range decisions {
		if !strings.EqualFold(strings.TrimSpace(decision.Action), "create") {
			continue
		}
		var key *UpstreamSyncKey
		for i := range up.Keys {
			if up.Keys[i].ID == decision.UpstreamKeyID {
				key = &up.Keys[i]
				break
			}
		}
		if key == nil || key.Key == "" {
			continue
		}
		bundle := up.byID[key.GroupID]
		if bundle == nil {
			continue
		}
		profile, ok := upstreamSyncPlatformProfileFor(bundle.Group.Platform)
		if !ok {
			continue
		}
		model, pricing := pickProbeModel(bundle.Models)
		if model == "" {
			continue
		}

		// 只验证本次真的建出来的账号。
		outcome := outcomeByID["account:"+strconv.FormatInt(key.ID, 10)]
		if outcome == nil || outcome.Status != "applied" || outcome.LocalID == nil {
			continue
		}
		localID := *outcome.LocalID

		status, message := probeUpstreamModel(ctx, cfg, profile, bundle.Group.Platform, key.Key, model)
		cost := estimateProbeCost(pricing, bundle.Group.RateMultiplier)
		total += cost

		verification := UpstreamSyncVerification{
			LocalAccountID: localID,
			AccountName:    key.Name,
			Platform:       bundle.Group.Platform,
			Model:          model,
			OK:             status >= 200 && status < 300,
			HTTPStatus:     status,
			Message:        message,
			CostUSD:        cost,
		}

		// 429 是上游限流，不代表账号坏了，不做停用。
		// 其余失败说明凭据 / base_url / UA 有问题，停用避免把坏账号放进调度。
		if !verification.OK && status != http.StatusTooManyRequests && status > 0 {
			if _, err := s.admin.SetAccountSchedulable(ctx, localID, false); err != nil {
				verification.Message += "；停用失败：" + err.Error()
			} else {
				verification.Message += "；已自动停用该账号"
			}
		}
		results = append(results, verification)
	}
	return results, total
}

// pickProbeModel 选一个定价可用的模型用于探测。
func pickProbeModel(models []UpstreamSyncPlazaModel) (string, *ChannelModelPricing) {
	for _, m := range models {
		if upstreamSyncPricingUsable(m.Pricing) {
			return m.Name, m.Pricing
		}
	}
	return "", nil
}

// estimateProbeCost 估算一次探测在 upstream 侧的成本。
func estimateProbeCost(pricing *ChannelModelPricing, groupRate float64) float64 {
	if pricing == nil {
		return 0
	}
	if groupRate <= 0 {
		groupRate = 1
	}
	cost := 0.0
	switch pricing.BillingMode {
	case BillingModePerRequest, BillingModeImage:
		if pricing.PerRequestPrice != nil {
			cost = *pricing.PerRequestPrice
		}
	default:
		if pricing.InputPrice != nil {
			cost += *pricing.InputPrice * upstreamSyncProbeInputTokens
		}
		if pricing.OutputPrice != nil {
			cost += *pricing.OutputPrice * upstreamSyncProbeOutputTokens
		}
	}
	return cost * groupRate
}

// probeUpstreamModel 按平台适配表向上游发一次最小请求，返回 HTTP 状态码与说明。
func probeUpstreamModel(
	ctx context.Context,
	cfg *UpstreamSyncConfig,
	profile upstreamSyncPlatformProfile,
	platform, apiKey, model string,
) (int, string) {
	baseURL := upstreamSyncAccountBaseURL(cfg.BaseURL, platform)
	if baseURL == "" || profile.ProbePath == "" {
		return 0, "平台未适配，无法探测"
	}
	path := strings.ReplaceAll(profile.ProbePath, "{model}", model)
	url := strings.TrimRight(baseURL, "/") + path

	var body []byte
	switch profile.AuthStyle {
	case upstreamSyncAuthGoogAPIKey:
		body, _ = json.Marshal(map[string]any{
			"contents": []any{map[string]any{"parts": []any{map[string]any{"text": "1"}}}},
		})
	default:
		body, _ = json.Marshal(map[string]any{
			"model":      model,
			"max_tokens": upstreamSyncProbeOutputTokens,
			"messages":   []any{map[string]any{"role": "user", "content": "1"}},
		})
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, "构造探测请求失败：" + err.Error()
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if profile.UserAgent != "" {
		req.Header.Set("User-Agent", profile.UserAgent)
	}
	switch profile.AuthStyle {
	case upstreamSyncAuthXAPIKey:
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	case upstreamSyncAuthGoogAPIKey:
		req.Header.Set("x-goog-api-key", apiKey)
	default:
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	client := &http.Client{Timeout: upstreamSyncProbeTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "探测请求失败：" + err.Error()
	}
	defer func() { _ = resp.Body.Close() }()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp.StatusCode, ""
	}
	return resp.StatusCode, fmt.Sprintf("上游返回 HTTP %d：%s", resp.StatusCode, truncateForError(raw))
}
