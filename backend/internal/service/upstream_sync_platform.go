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

// upstreamSyncSiteRoot 把管理员填写的上游站点地址收成根域。
//
// 只去掉末尾的协议版本段（/v1、/v1beta）。这是「站点根」上多出来的版本，
// 不是供应商自己的路径前缀（例如 /anthropic）。各平台再按适配表决定要不要加回 /v1：
// OpenAI 兼容与 Grok 的出站是 {base}/chat/completions（Grok 不会自动补 /v1），
// Anthropic 是朴素的 {base}/v1/messages，Gemini 是 {base}/v1beta/models/...。
func upstreamSyncSiteRoot(raw string) string {
	root := strings.TrimRight(strings.TrimSpace(raw), "/")
	for {
		lower := strings.ToLower(root)
		trimmed := false
		for _, suffix := range []string{"/v1beta", "/v1"} {
			if strings.HasSuffix(lower, suffix) {
				root = strings.TrimRight(root[:len(root)-len(suffix)], "/")
				trimmed = true
				break
			}
		}
		if !trimmed {
			return root
		}
	}
}

// upstreamSyncEndpointPlan 写入账号凭据的上游地址。
//
// BaseURL 是 credentials.base_url（平台默认协议读它）。
// 多协议供应商（DeepSeek / Kimi / 智谱 / MiniMax）同时写 api_protocol=adaptive
// 和 api_base_urls：Chat / Responses 用带 /v1 的基址，Messages 用根域，
// 避免同一条 base_url 既要满足 {base}/chat/completions 又要满足 {base}/v1/messages。
type upstreamSyncEndpointPlan struct {
	BaseURL     string
	APIProtocol string
	APIBaseURLs map[string]string
	Notes       []string
}

// upstreamSyncEndpointPlanFor 按平台生成应落库的地址。未适配平台返回 false。
func upstreamSyncEndpointPlanFor(siteURL, platform string) (upstreamSyncEndpointPlan, bool) {
	profile, ok := upstreamSyncPlatformProfileFor(platform)
	if !ok {
		return upstreamSyncEndpointPlan{}, false
	}
	root := upstreamSyncSiteRoot(siteURL)
	if root == "" {
		return upstreamSyncEndpointPlan{}, false
	}
	plan := upstreamSyncEndpointPlan{BaseURL: root + profile.BaseURLSuffix}
	key := strings.ToLower(strings.TrimSpace(platform))
	provider := LookupProviderProfile(key)
	if provider != nil {
		endpoints := provider.Endpoints(provider.DefaultMode)
		urls := map[string]string{}
		chat := root + "/v1"
		if _, exists := endpoints.BaseURLs[APIProtocolChatCompletions]; exists {
			urls[APIProtocolChatCompletions] = chat
			plan.BaseURL = chat
		}
		if _, exists := endpoints.BaseURLs[APIProtocolResponses]; exists {
			urls[APIProtocolResponses] = chat
		}
		if _, exists := endpoints.BaseURLs[APIProtocolAnthropic]; exists {
			// 这些供应商的 Messages 拼接是朴素的 {base}/v1/messages，基址必须是根域。
			urls[APIProtocolAnthropic] = root
		}
		if len(urls) > 0 {
			plan.APIProtocol = APIProtocolAdaptive
			plan.APIBaseURLs = urls
		}
	}
	plan.Notes = upstreamSyncEndpointNotes(key, root, plan)
	return plan, true
}

func upstreamSyncEndpointNotes(platform, root string, plan upstreamSyncEndpointPlan) []string {
	switch platform {
	case PlatformAnthropic:
		return []string{"Anthropic 账号地址写入站点根域，转发时再拼 /v1/messages"}
	case PlatformGemini:
		return []string{"Gemini 账号地址写入站点根域，转发时再拼 /v1beta/models/{model}:generateContent"}
	case PlatformGrok:
		return []string{"Grok 账号地址写入 " + plan.BaseURL + "（chat / images / videos 都接在这个 /v1 后面）"}
	}
	if plan.APIProtocol == APIProtocolAdaptive {
		note := "Chat Completions 地址写入 " + plan.BaseURL
		if anth := plan.APIBaseURLs[APIProtocolAnthropic]; anth != "" {
			note += "；Messages 地址写入 " + anth + "（再拼 /v1/messages）"
		}
		if resp := plan.APIBaseURLs[APIProtocolResponses]; resp != "" {
			note += "；Responses 与 Chat 共用带 /v1 的基址"
		}
		return []string{note}
	}
	if strings.HasSuffix(plan.BaseURL, "/v1") {
		return []string{"OpenAI 兼容地址写入 " + plan.BaseURL + "（chat/completions、images、responses 都从这里接）"}
	}
	return []string{"账号地址写入 " + plan.BaseURL}
}

// applyUpstreamSyncEndpoint 把平台对应的地址写进凭据，返回给管理员看的说明。
//
// 不改 api_key 等敏感字段。未适配平台返回 false，调用方不得落库。
func applyUpstreamSyncEndpoint(creds map[string]any, siteURL, platform string) (map[string]any, []string, bool) {
	plan, ok := upstreamSyncEndpointPlanFor(siteURL, platform)
	if !ok {
		return creds, nil, false
	}
	if creds == nil {
		creds = map[string]any{}
	}
	creds["base_url"] = plan.BaseURL
	if plan.APIProtocol != "" {
		creds["api_protocol"] = plan.APIProtocol
		urls := make(map[string]any, len(plan.APIBaseURLs))
		for k, v := range plan.APIBaseURLs {
			urls[k] = v
		}
		creds["api_base_urls"] = urls
	}
	return creds, plan.Notes, true
}

// upstreamSyncCredentialsWithEndpoint 复制已有非敏感凭据，并盖上正确的平台地址。
//
// 更新账号时必须带回 model_mapping、header_overrides 这些非敏感字段：
// 仓储合并时没出现在入参里的非敏感键会被丢掉。api_key 留空，由合并逻辑保留原值。
func upstreamSyncCredentialsWithEndpoint(existing map[string]any, siteURL, platform string) (map[string]any, bool) {
	plan, ok := upstreamSyncEndpointPlanFor(siteURL, platform)
	if !ok {
		return nil, false
	}
	out := make(map[string]any, len(existing)+3)
	for k, v := range existing {
		if IsSensitiveCredentialKey(k) {
			continue
		}
		out[k] = v
	}
	out["base_url"] = plan.BaseURL
	if plan.APIProtocol != "" {
		out["api_protocol"] = plan.APIProtocol
		urls := make(map[string]any, len(plan.APIBaseURLs))
		for k, v := range plan.APIBaseURLs {
			urls[k] = v
		}
		out["api_base_urls"] = urls
	}
	return out, true
}

// upstreamSyncEndpointDrift 判断已落库的地址是否和当前平台规则不一致。
func upstreamSyncEndpointDrift(creds map[string]any, siteURL, platform string) bool {
	plan, ok := upstreamSyncEndpointPlanFor(siteURL, platform)
	if !ok {
		return false
	}
	got := strings.TrimRight(strings.TrimSpace(credentialString(creds, "base_url")), "/")
	if !strings.EqualFold(got, strings.TrimRight(plan.BaseURL, "/")) {
		return true
	}
	if plan.APIProtocol == "" {
		return false
	}
	if credentialString(creds, "api_protocol") != plan.APIProtocol {
		return true
	}
	return !upstreamSyncAPIBaseURLsEqual(creds["api_base_urls"], plan.APIBaseURLs)
}

func credentialString(creds map[string]any, key string) string {
	if creds == nil {
		return ""
	}
	v, ok := creds[key]
	if !ok || v == nil {
		return ""
	}
	switch typed := v.(type) {
	case string:
		return strings.TrimSpace(typed)
	default:
		return strings.TrimSpace(fmt.Sprint(typed))
	}
}

func upstreamSyncAPIBaseURLsEqual(stored any, want map[string]string) bool {
	got, ok := stored.(map[string]any)
	if !ok || len(got) != len(want) {
		return false
	}
	for k, v := range want {
		raw, exists := got[k]
		if !exists {
			return false
		}
		if !strings.EqualFold(strings.TrimRight(strings.TrimSpace(fmt.Sprint(raw)), "/"), strings.TrimRight(v, "/")) {
			return false
		}
	}
	return true
}

// upstreamSyncAccountBaseURL 返回写入账号凭据的 base_url，按平台适配表拼接。
//
// 未适配的平台返回空串：调用方必须拒绝创建账号，而不是拿空 base_url 落库。
func upstreamSyncAccountBaseURL(baseURL, platform string) string {
	plan, ok := upstreamSyncEndpointPlanFor(baseURL, platform)
	if !ok {
		return ""
	}
	return plan.BaseURL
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
