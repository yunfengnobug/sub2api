package service

import (
	"fmt"
	"sort"
	"strings"
)

// 上游同步的平台适配表。
//
// 同步出来的账号最终由本地网关转发到上游，而转发路径、认证头与 User-Agent 都随平台不同。
// 过去这里只有「anthropic / 其他」两条 if-else 规则：任何新平台都会被默认当成
// OpenAI 兼容（base_url = 上游根域 + /v1）。猜错的后果不是报错，而是**静默上线一个
// 必然 404 的账号**，要等真实用户请求才会暴露。
//
// 因此改成显式注册表：表里没有的平台一律 fail-loud —— 预览阶段标记为 unsupported 并跳过，
// 绝不保留「其他平台默认 +/v1」这种兜底。新增平台时在这里加一行并实测一次即可。

const (
	// upstreamSyncAuthBearer OpenAI 兼容协议：Authorization: Bearer <key>
	upstreamSyncAuthBearer = "bearer"
	// upstreamSyncAuthXAPIKey Anthropic 原生协议：x-api-key: <key>
	upstreamSyncAuthXAPIKey = "x-api-key"
	// upstreamSyncAuthGoogAPIKey Gemini 原生协议：x-goog-api-key: <key>
	upstreamSyncAuthGoogAPIKey = "x-goog-api-key"

	// upstreamSyncBrowserUA 通过上游 Cloudflare 所需的常规浏览器 UA。
	//
	// 上游站点前置 Cloudflare：实测不带 User-Agent 的请求一律返回
	// 「error code: 1010」（按浏览器签名拦截），带上任意常规 UA 即可通过。
	upstreamSyncBrowserUA = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"
	// upstreamSyncClaudeCLIUA Anthropic 平台使用的 CLI UA。
	upstreamSyncClaudeCLIUA = "claude-cli/1.0.60 (external, cli)"
)

// upstreamSyncPlatformProfile 单个平台的转发适配参数。
type upstreamSyncPlatformProfile struct {
	// BaseURLSuffix 写入账号凭据 base_url 时附加在「上游根域」之后的路径。
	//
	// 本地出站 URL 的拼法随平台不同：
	//   - OpenAI 兼容：{base}/chat/completions，因此 base 必须是「根域 + /v1」；
	//   - 原生 Anthropic：{base}/v1/messages，因此 base 必须是**根域**
	//     （带 /v1 会拼出 /v1/v1/messages 导致上游 404）；
	//   - 原生 Gemini：{base}/v1beta/models/{model}:generateContent，base 是根域。
	BaseURLSuffix string
	// ProbePath 冒烟验证使用的最小请求路径（相对 base_url）。
	ProbePath string
	// AuthStyle 认证头风格，见 upstreamSyncAuth* 常量。
	AuthStyle string
	// UserAgent 转发到上游时使用的 User-Agent。
	UserAgent string
	// Verified 是否已在生产环境实测通过。
	//
	// false 表示参数按协议推断、尚未验证：允许同步，但预览会给出「未实测」告警，
	// 建议开启冒烟验证确认链路可用。
	Verified bool
}

// upstreamSyncPlatformProfiles 已适配的平台注册表（键为小写平台名）。
var upstreamSyncPlatformProfiles = map[string]upstreamSyncPlatformProfile{
	PlatformOpenAI: {
		BaseURLSuffix: "/v1",
		ProbePath:     "/chat/completions",
		AuthStyle:     upstreamSyncAuthBearer,
		UserAgent:     upstreamSyncBrowserUA,
		Verified:      true,
	},
	PlatformAnthropic: {
		BaseURLSuffix: "",
		ProbePath:     "/v1/messages",
		AuthStyle:     upstreamSyncAuthXAPIKey,
		UserAgent:     upstreamSyncClaudeCLIUA,
		Verified:      true,
	},
	PlatformGemini: {
		BaseURLSuffix: "",
		ProbePath:     "/v1beta/models/{model}:generateContent",
		AuthStyle:     upstreamSyncAuthGoogAPIKey,
		UserAgent:     upstreamSyncBrowserUA,
	},
	// 以下平台均为 OpenAI 兼容协议，参数按协议推断，尚未在生产实测。
	PlatformKimi: {
		BaseURLSuffix: "/v1",
		ProbePath:     "/chat/completions",
		AuthStyle:     upstreamSyncAuthBearer,
		UserAgent:     upstreamSyncBrowserUA,
	},
	PlatformZhipu: {
		BaseURLSuffix: "/v1",
		ProbePath:     "/chat/completions",
		AuthStyle:     upstreamSyncAuthBearer,
		UserAgent:     upstreamSyncBrowserUA,
	},
	PlatformDeepseek: {
		BaseURLSuffix: "/v1",
		ProbePath:     "/chat/completions",
		AuthStyle:     upstreamSyncAuthBearer,
		UserAgent:     upstreamSyncBrowserUA,
	},
	PlatformMiniMax: {
		BaseURLSuffix: "/v1",
		ProbePath:     "/chat/completions",
		AuthStyle:     upstreamSyncAuthBearer,
		UserAgent:     upstreamSyncBrowserUA,
	},
	PlatformGrok: {
		BaseURLSuffix: "/v1",
		ProbePath:     "/chat/completions",
		AuthStyle:     upstreamSyncAuthBearer,
		UserAgent:     upstreamSyncBrowserUA,
	},
}

// upstreamSyncPlatformProfileFor 按平台名查适配参数（大小写不敏感）。
func upstreamSyncPlatformProfileFor(platform string) (upstreamSyncPlatformProfile, bool) {
	key := strings.ToLower(strings.TrimSpace(platform))
	if key == "" {
		return upstreamSyncPlatformProfile{}, false
	}
	profile, ok := upstreamSyncPlatformProfiles[key]
	return profile, ok
}

// upstreamSyncPlatformSupported 判断本地是否已适配该平台。
func upstreamSyncPlatformSupported(platform string) bool {
	_, ok := upstreamSyncPlatformProfileFor(platform)
	return ok
}

// upstreamSyncAccountBaseURL 返回写入账号凭据的 base_url，按平台适配表拼接。
//
// 未适配的平台返回空串：调用方必须拒绝创建账号，而不是拿空 base_url 落库。
func upstreamSyncAccountBaseURL(baseURL, platform string) string {
	profile, ok := upstreamSyncPlatformProfileFor(platform)
	if !ok {
		return ""
	}
	root := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if root == "" {
		return ""
	}
	// 配置里可能已经带了协议后缀，先剥掉再按平台追加，避免拼出 /v1/v1。
	for _, suffix := range []string{"/v1beta", "/v1"} {
		root = strings.TrimSuffix(root, suffix)
	}
	return root + profile.BaseURLSuffix
}

// upstreamSyncAccountUserAgent 返回转发到上游时使用的 User-Agent。
//
// 未适配的平台返回空串：sub2api 只对 OAuth 账号注入 Claude Code 指纹头，
// api_key 账号必须显式覆写 UA，否则会被上游 Cloudflare 1010 拦截。
func upstreamSyncAccountUserAgent(platform string) string {
	profile, ok := upstreamSyncPlatformProfileFor(platform)
	if !ok {
		return ""
	}
	return profile.UserAgent
}

// upstreamSyncPlatformLabel 用于告警文案的平台展示名。
func upstreamSyncPlatformLabel(platform string) string {
	trimmed := strings.TrimSpace(platform)
	if trimmed == "" {
		return "未知平台"
	}
	return trimmed
}

// upstreamSyncPricingUsable 判断上游定价是否可用于写入本地渠道。
//
// 定价缺失（关键价格为 nil 或 0）时绝不能照写：0 价等于把模型免费送出去。
// 这类模型一律不写入渠道，并在预览与同步结果里列出来等人工补价。
func upstreamSyncPricingUsable(p *ChannelModelPricing) bool {
	if p == nil {
		return false
	}
	positive := func(v *float64) bool { return v != nil && *v > 0 }

	switch p.BillingMode {
	case BillingModePerRequest, BillingModeImage:
		if positive(p.PerRequestPrice) {
			return true
		}
		for _, iv := range p.Intervals {
			if positive(iv.PerRequestPrice) {
				return true
			}
		}
		return false
	default:
		if positive(p.InputPrice) || positive(p.OutputPrice) {
			return true
		}
		for _, iv := range p.Intervals {
			if positive(iv.InputPrice) || positive(iv.OutputPrice) || positive(iv.PerRequestPrice) {
				return true
			}
		}
		return false
	}
}

// upstreamSyncUnusablePricingModels 返回定价缺失、不能写入渠道的模型名（升序）。
func upstreamSyncUnusablePricingModels(models []UpstreamSyncPlazaModel) []string {
	skipped := make([]string, 0, 4)
	for _, m := range models {
		if upstreamSyncPricingUsable(m.Pricing) {
			continue
		}
		skipped = append(skipped, m.Name)
	}
	sort.Strings(skipped)
	return skipped
}

// upstreamSyncSkippedPricingSuffix 生成同步结果里「定价缺失未写入」的补充说明。
func upstreamSyncSkippedPricingSuffix(bundle *upstreamSyncBundle) string {
	if bundle == nil {
		return ""
	}
	skipped := upstreamSyncUnusablePricingModels(bundle.Models)
	if len(skipped) == 0 {
		return ""
	}
	return fmt.Sprintf("；%d 个模型定价缺失未写入渠道：%s", len(skipped), strings.Join(skipped, "、"))
}
