package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
)

// =============================================================================
// 上游快速接入（Easy Upstream Setup）
//
// 目标：让不熟悉本项目的人也能在后台「填几个框」接好一个上游。
//
// 设计取向：
//   - 所有踩过的坑在后端一次性兜住，不依赖前端传对参数。
//   - 写入全部走 AdminService / ChannelService（而非直接改库），这样仓储层会
//     自动同步 Redis 调度缓存，**不需要重启容器**（直接 UPDATE 数据库才需要）。
//   - 幂等：按分组名匹配，已存在则更新，重复提交不会产生重复通道。
//   - 主备自动：账号数组首位为主（priority 50），其余为备（100）。
//     注意调度器是「数值小者优先」，备用必须配更大值。
// =============================================================================

// EasyUpstreamAccountInput 单条通道（一条上游 Key）。
type EasyUpstreamAccountInput struct {
	// Name 对外显示的通道名，不得含上游信息。
	Name string `json:"name"`
	// APIKey 上游密钥。
	APIKey string `json:"api_key"`
	// BaseURL 上游站点根域。可以带或不带 /v1，落库时按平台决定是否保留。
	BaseURL string `json:"base_url"`
	// Concurrency 并发数，0 时取默认 5。
	Concurrency int `json:"concurrency"`
}

// EasyUpstreamPricingInput 单个模型的定价。
//
// 两种填法二选一（同时填会被拒绝，避免「以为在用成本价、其实写进了直填价」）：
//
//	成本价 + 分组倍率：填 Cost* 系列，单位是「每百万 token」或「每次」，
//	                   最终价 = 成本价 × MarkupMultiplier ÷ 1e6（按次则不除）。
//	直填最终价：      填 InputPrice/OutputPrice 等，单位是「每 1 个 token」，
//	                   与渠道定价表存储单位一致，供精确控制或兼容旧调用方。
type EasyUpstreamPricingInput struct {
	// BillingMode: token（按量）或 per_request（按次）。
	BillingMode string `json:"billing_mode"`

	// ---- 成本价（推荐）----
	// 单位：按量计费为「元 / 百万 token」；按次计费为「元 / 次」。
	// 填了任意一个 Cost* 字段即视为走成本价模式。
	CostInput       *float64 `json:"cost_input"`
	CostOutput      *float64 `json:"cost_output"`
	CostPerRequest  *float64 `json:"cost_per_request"`
	CostImageOutput *float64 `json:"cost_image_output"`

	// ---- 直填最终价（兼容）----
	// 单位：每 1 个 token（按次则为每次）。
	InputPrice       *float64 `json:"input_price"`
	OutputPrice      *float64 `json:"output_price"`
	PerRequestPrice  *float64 `json:"per_request_price"`
	ImageOutputPrice *float64 `json:"image_output_price"`
}

// HasCost 表示该模型用了成本价填法。
func (p EasyUpstreamPricingInput) HasCost() bool {
	return p.CostInput != nil || p.CostOutput != nil ||
		p.CostPerRequest != nil || p.CostImageOutput != nil
}

// HasDirect 表示该模型用了直填最终价。
func (p EasyUpstreamPricingInput) HasDirect() bool {
	return p.InputPrice != nil || p.OutputPrice != nil ||
		p.PerRequestPrice != nil || p.ImageOutputPrice != nil
}

// EasyUpstreamGroupInput 一个对外分组。
type EasyUpstreamGroupInput struct {
	// Name 分组名（用户可见，不得含上游信息）。
	Name        string `json:"name"`
	Description string `json:"description"`
	// ChannelName 渠道名（用户可见，不得含上游信息）。留空则用 Name + " 白名单"。
	ChannelName string `json:"channel_name"`
	// Platform 平台标识。接 /v1/messages 必须是国产平台（deepseek 等），
	// openai 平台会被 sanitizeGroupMessagesDispatchFields 强制关掉 messages 分发。
	Platform string `json:"platform"`
	// Models 要放行的模型 ID 列表。
	Models []string `json:"models"`
	// Pricing 按模型 ID 给定价，缺省时该模型按 0 价写入并给出告警。
	Pricing map[string]EasyUpstreamPricingInput `json:"pricing"`
	// AllowImageGeneration 是否允许生图。默认 false，不开则生图 403。
	AllowImageGeneration bool `json:"allow_image_generation"`
	// RateMultiplier 分组倍率，0 时取 1.0。
	//
	// 注意：这是「分组级再乘一次」的倍率，会在最终价上叠加。
	// 想做「上游成本 × 加价倍率」请用 MarkupMultiplier，那个会直接算进单价，
	// 两者同时用会乘两次。
	RateMultiplier float64 `json:"rate_multiplier"`
	// MarkupMultiplier 加价倍率：卖价 = 上游成本 × 该值。
	// 例：上游 1 元、填 1.5 → 卖 1.5 元。0 或未填时取 1.0（即平价转售）。
	MarkupMultiplier float64 `json:"markup_multiplier"`
	// Accounts 主备通道，顺序即优先级：首位为主。
	Accounts []EasyUpstreamAccountInput `json:"accounts"`
}

// EasyUpstreamInput 一次接入请求。
type EasyUpstreamInput struct {
	// Alias 上游代号，仅用于返回文案标识，不写入任何用户可见字段。
	Alias  string                   `json:"alias"`
	Groups []EasyUpstreamGroupInput `json:"groups"`
}

// EasyUpstreamResultItem 单个分组的落地结果。
type EasyUpstreamResultItem struct {
	GroupName  string   `json:"group_name"`
	GroupID    int64    `json:"group_id"`
	ChannelID  int64    `json:"channel_id"`
	AccountIDs []int64  `json:"account_ids"`
	Created    bool     `json:"created"`
	Warnings   []string `json:"warnings"`
}

// EasyUpstreamResult 一次接入的完整结果。
type EasyUpstreamResult struct {
	Items    []EasyUpstreamResultItem `json:"items"`
	Warnings []string                 `json:"warnings"`
}

// EasyUpstreamPreviewItem 演练结果（不写库）。
type EasyUpstreamPreviewItem struct {
	GroupName      string   `json:"group_name"`
	Action         string   `json:"action"` // create / update
	Accounts       []string `json:"accounts"`
	Warnings       []string `json:"warnings"`
	Normalizations []string `json:"normalizations"`
}

// EasyUpstreamPreview 演练结果。
type EasyUpstreamPreview struct {
	Items []EasyUpstreamPreviewItem `json:"items"`
	// RequireRestart 恒为 false：走服务层写入会自动同步调度缓存。
	RequireRestart bool     `json:"require_restart"`
	Warnings       []string `json:"warnings"`
}

// easyUpstreamLeakWords 与 upstreamSyncLeakKeywords 保持一致。
var easyUpstreamLeakWords = []string{"上游", "倍率", "成本", "进货", "批发", "进价"}

// easyUpstreamNameRe 约束命名只能含中英文、数字、空格与少量连接符。
var easyUpstreamNameRe = regexp.MustCompile(`^[\p{Han}A-Za-z0-9 _\-·.]+$`)

// easyUpstreamCNPlatforms 支持 /v1/messages 分发的国产平台。
var easyUpstreamCNPlatforms = map[string]bool{
	PlatformDeepseek: true,
	PlatformKimi:     true,
	PlatformZhipu:    true,
	PlatformMiniMax:  true,
}

var easyUpstreamMu sync.Mutex

// EasyUpstreamService 上游快速接入服务。
type EasyUpstreamService struct {
	admin   AdminService
	channel *ChannelService
}

// NewEasyUpstreamService 创建服务。
func NewEasyUpstreamService(admin AdminService, channel *ChannelService) *EasyUpstreamService {
	return &EasyUpstreamService{admin: admin, channel: channel}
}

// EasyUpstreamPlatformOption 平台下拉项。
type EasyUpstreamPlatformOption struct {
	ID               string `json:"id"`
	Label            string `json:"label"`
	SupportsMessages bool   `json:"supports_messages"`
	SupportsImage    bool   `json:"supports_image"`
}

// EasyUpstreamPlatforms 返回可选平台（供前端下拉）。
func EasyUpstreamPlatforms() []EasyUpstreamPlatformOption {
	return []EasyUpstreamPlatformOption{
		{ID: PlatformDeepseek, Label: "DeepSeek", SupportsMessages: true},
		{ID: PlatformKimi, Label: "Kimi", SupportsMessages: true},
		{ID: PlatformZhipu, Label: "智谱 GLM", SupportsMessages: true},
		{ID: PlatformMiniMax, Label: "MiniMax", SupportsMessages: true},
		{ID: PlatformOpenAI, Label: "OpenAI 兼容（生图等）", SupportsImage: true},
	}
}

// easyUpstreamAccountCredentials 按平台写入账号地址，不再对所有平台一刀切剥掉 /v1。
//
// OpenAI 兼容与 Grok 需要带 /v1 的基址；Anthropic / Gemini 以及多协议供应商的
// Messages 基址保持站点根域。模型映射仍由调用方按分组模型列表填入。
func easyUpstreamAccountCredentials(platform, rawBase, apiKey string, models []string) (map[string]any, []string, error) {
	if !upstreamSyncPlatformSupported(platform) {
		return nil, nil, fmt.Errorf("平台 %s 尚未适配，无法确定上游路径", platform)
	}
	mapping := make(map[string]any, len(models))
	for _, m := range models {
		mapping[m] = m
	}
	creds := map[string]any{
		"api_key":       apiKey,
		"model_mapping": mapping,
	}
	creds, notes, ok := applyUpstreamSyncEndpoint(creds, rawBase, platform)
	if !ok {
		return nil, nil, fmt.Errorf("平台 %s 的上游地址无效", platform)
	}
	return creds, notes, nil
}

// easyUpstreamHostVariants 返回该主机名需要拦截的所有写法。
//
// 上游同步的 detectUpstreamSyncLeaks 只做完整主机名子串匹配，会漏掉
// 「pp.dog 国模」这类写法（主机名是 api.pp.dog）。这里逐级剥掉最左标签。
func easyUpstreamHostVariants(host string) []string {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(host)), ".")
	out := make([]string, 0, len(parts))
	for i := 0; i < len(parts)-1; i++ {
		v := strings.Join(parts[i:], ".")
		// 至少保留两段，避免把顶级域当成关键词
		if strings.Count(v, ".") >= 1 {
			out = append(out, v)
		}
	}
	return out
}

// detectEasyUpstreamLeaks 检查用户可见文案是否泄露上游信息。
func detectEasyUpstreamLeaks(text string, hosts []string) []string {
	lower := strings.ToLower(text)
	hits := make([]string, 0, 4)
	for _, host := range hosts {
		for _, variant := range easyUpstreamHostVariants(host) {
			if strings.Contains(lower, variant) {
				hits = append(hits, "主机名 "+variant)
				break
			}
		}
	}
	for _, w := range easyUpstreamLeakWords {
		if strings.Contains(lower, strings.ToLower(w)) {
			hits = append(hits, w)
		}
	}
	return hits
}

func easyUpstreamHostOf(baseURL string) string {
	s := strings.TrimSpace(baseURL)
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndex(s, "@"); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.LastIndex(s, ":"); i >= 0 {
		s = s[:i]
	}
	return s
}

func easyUpstreamContains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// validateEasyUpstreamInput 统一校验，Preview 与 Apply 共用。
func validateEasyUpstreamInput(input *EasyUpstreamInput) ([]string, error) {
	if input == nil || len(input.Groups) == 0 {
		return nil, errors.New("请至少配置一个分组")
	}

	hosts := make([]string, 0, 4)
	for _, g := range input.Groups {
		for _, a := range g.Accounts {
			h := easyUpstreamHostOf(a.BaseURL)
			if h != "" && !easyUpstreamContains(hosts, h) {
				hosts = append(hosts, h)
			}
		}
	}

	warnings := make([]string, 0, 4)
	seenGroup := map[string]bool{}

	for gi := range input.Groups {
		g := &input.Groups[gi]
		prefix := fmt.Sprintf("第 %d 个分组", gi+1)

		if strings.TrimSpace(g.Name) == "" {
			return nil, fmt.Errorf("%s：分组名不能为空", prefix)
		}
		// 倍率上限：防止手滑多打一个 0 导致天价，或填成负数导致倒贴。
		if g.MarkupMultiplier < 0 {
			return nil, fmt.Errorf("%s：加价倍率不能为负数（当前 %v）", prefix, g.MarkupMultiplier)
		}
		if g.MarkupMultiplier > easyUpstreamMaxMarkup {
			return nil, fmt.Errorf("%s：加价倍率 %v 超过上限 %v，请确认是否填错", prefix, g.MarkupMultiplier, easyUpstreamMaxMarkup)
		}
		if !easyUpstreamNameRe.MatchString(g.Name) {
			return nil, fmt.Errorf("%s：分组名「%s」含不允许的字符（只允许中英文、数字、空格与 - _ · .）", prefix, g.Name)
		}
		if seenGroup[g.Name] {
			return nil, fmt.Errorf("分组名「%s」重复", g.Name)
		}
		seenGroup[g.Name] = true

		channelName := strings.TrimSpace(g.ChannelName)
		if channelName == "" {
			channelName = g.Name + " 白名单"
			g.ChannelName = channelName
		}
		if !easyUpstreamNameRe.MatchString(channelName) {
			return nil, fmt.Errorf("%s：渠道名「%s」含不允许的字符", prefix, channelName)
		}

		// 泄露检测覆盖三个用户可见字段
		for _, f := range []struct{ label, text string }{
			{"分组名", g.Name},
			{"分组描述", g.Description},
			{"渠道名", channelName},
		} {
			if hits := detectEasyUpstreamLeaks(f.text, hosts); len(hits) > 0 {
				return nil, fmt.Errorf("%s：%s「%s」含不允许出现的信息 %v —— 用户可见文案不得暴露上游", prefix, f.label, f.text, hits)
			}
		}

		if strings.TrimSpace(g.Platform) == "" {
			return nil, fmt.Errorf("%s「%s」：请选择平台", prefix, g.Name)
		}
		if len(g.Models) == 0 {
			return nil, fmt.Errorf("%s「%s」：请至少填写一个模型", prefix, g.Name)
		}
		if len(g.Accounts) == 0 {
			return nil, fmt.Errorf("%s「%s」：请至少配置一条通道（上游 Key）", prefix, g.Name)
		}

		// 模型名去重与校验
		seenModel := map[string]bool{}
		cleanModels := make([]string, 0, len(g.Models))
		for _, m := range g.Models {
			m = strings.TrimSpace(m)
			if m == "" {
				continue
			}
			if strings.ContainsAny(m, " \t\n") {
				return nil, fmt.Errorf("%s「%s」：模型名「%s」不能含空格", prefix, g.Name, m)
			}
			if seenModel[m] {
				continue
			}
			seenModel[m] = true
			cleanModels = append(cleanModels, m)
		}
		if len(cleanModels) == 0 {
			return nil, fmt.Errorf("%s「%s」：模型列表为空", prefix, g.Name)
		}
		g.Models = cleanModels

		if g.AllowImageGeneration && g.Platform != PlatformOpenAI {
			warnings = append(warnings, fmt.Sprintf("「%s」：生图通常需要 openai 平台，当前为 %s，若生图 403 请改用 openai 平台", g.Name, g.Platform))
		}
		if !easyUpstreamCNPlatforms[g.Platform] {
			warnings = append(warnings, fmt.Sprintf("「%s」：%s 平台不支持 /v1/messages 分发（会被强制关闭），Claude Code 类客户端将无法使用", g.Name, g.Platform))
		}

		// 成本价模式下要提示用户「倍率会算进单价」，避免再叠加分组倍率造成乘两次。
		if markup := easyUpstreamMarkupOf(g); markup != 1.0 && g.RateMultiplier > 0 && g.RateMultiplier != 1.0 {
			warnings = append(warnings, fmt.Sprintf(
				"「%s」：同时设置了加价倍率 %.4f 与分组倍率 %.4f，两者会连乘（实际 = %.4f 倍）。一般只用加价倍率即可",
				g.Name, markup, g.RateMultiplier, markup*g.RateMultiplier))
		}

		for _, m := range g.Models {
			p, ok := g.Pricing[m]
			if !ok {
				warnings = append(warnings, fmt.Sprintf("「%s」：模型 %s 未填定价，将按 0 价写入（会免费放行）", g.Name, m))
				continue
			}
			// 两种填法互斥：同时填会让「以为在用成本价」的人实际写进直填价。
			if p.HasCost() && p.HasDirect() {
				return nil, fmt.Errorf("%s「%s」：模型 %s 同时填了上游成本价与最终单价，请只保留一种填法", prefix, g.Name, m)
			}
			switch p.BillingMode {
			case "token":
				if p.HasCost() {
					if p.CostInput == nil || p.CostOutput == nil {
						return nil, fmt.Errorf("%s「%s」：模型 %s 按量计费需同时填上游输入成本与输出成本", prefix, g.Name, m)
					}
				} else if p.InputPrice == nil || p.OutputPrice == nil {
					warnings = append(warnings, fmt.Sprintf("「%s」：模型 %s 按量计费需同时填输入价与输出价", g.Name, m))
				}
			case "per_request":
				if p.HasCost() {
					if p.CostPerRequest == nil {
						return nil, fmt.Errorf("%s「%s」：模型 %s 按次计费需填上游单次成本", prefix, g.Name, m)
					}
				} else if p.PerRequestPrice == nil {
					warnings = append(warnings, fmt.Sprintf("「%s」：模型 %s 按次计费需填单次价格", g.Name, m))
				}
			case "":
				warnings = append(warnings, fmt.Sprintf("「%s」：模型 %s 未指定计费方式，将按 token 处理", g.Name, m))
			default:
				return nil, fmt.Errorf("%s「%s」：模型 %s 的计费方式「%s」不支持（可选 token 或 per_request）", prefix, g.Name, m, p.BillingMode)
			}
			// 成本价模式下，成本必须为正：0 或负数等于免费送或倒贴。
			if p.HasCost() {
				for _, f := range []struct {
					label string
					v     *float64
				}{
					{"输入成本", p.CostInput},
					{"输出成本", p.CostOutput},
					{"单次成本", p.CostPerRequest},
					{"图片输出成本", p.CostImageOutput},
				} {
					if f.v != nil && *f.v <= 0 {
						return nil, fmt.Errorf("%s「%s」：模型 %s 的上游%s必须大于 0（当前 %s）", prefix, g.Name, m, f.label, formatEasyUpstreamFloat(f.v))
					}
				}
			}
		}

		seenAcc := map[string]bool{}
		for ai := range g.Accounts {
			a := &g.Accounts[ai]
			aprefix := fmt.Sprintf("%s「%s」第 %d 条通道", prefix, g.Name, ai+1)
			if strings.TrimSpace(a.Name) == "" {
				return nil, fmt.Errorf("%s：通道名不能为空", aprefix)
			}
			if !easyUpstreamNameRe.MatchString(a.Name) {
				return nil, fmt.Errorf("%s：通道名「%s」含不允许的字符", aprefix, a.Name)
			}
			if hits := detectEasyUpstreamLeaks(a.Name, hosts); len(hits) > 0 {
				return nil, fmt.Errorf("%s：通道名「%s」含不允许出现的信息 %v", aprefix, a.Name, hits)
			}
			if seenAcc[a.Name] {
				return nil, fmt.Errorf("%s：通道名「%s」重复", aprefix, a.Name)
			}
			seenAcc[a.Name] = true
			if strings.TrimSpace(a.APIKey) == "" {
				return nil, fmt.Errorf("%s：上游 Key 不能为空", aprefix)
			}
			if strings.TrimSpace(a.BaseURL) == "" {
				return nil, fmt.Errorf("%s：上游地址不能为空", aprefix)
			}
			if !strings.HasPrefix(strings.TrimSpace(a.BaseURL), "https://") {
				return nil, fmt.Errorf("%s：上游地址必须以 https:// 开头", aprefix)
			}
		}
	}

	return warnings, nil
}

// Preview 演练：只校验并说明将要做什么，不写库。
func (s *EasyUpstreamService) Preview(ctx context.Context, input *EasyUpstreamInput) (*EasyUpstreamPreview, error) {
	warnings, err := validateEasyUpstreamInput(input)
	if err != nil {
		return nil, err
	}

	out := &EasyUpstreamPreview{
		Items:          make([]EasyUpstreamPreviewItem, 0, len(input.Groups)),
		RequireRestart: false,
		Warnings:       warnings,
	}

	for _, g := range input.Groups {
		item := EasyUpstreamPreviewItem{
			GroupName:      g.Name,
			Accounts:       make([]string, 0, len(g.Accounts)),
			Warnings:       make([]string, 0, 2),
			Normalizations: make([]string, 0, 2),
		}
		existing, err := s.findGroupByName(ctx, g.Name)
		if err != nil {
			return nil, err
		}
		if existing != nil {
			item.Action = "update"
		} else {
			item.Action = "create"
		}
		for _, a := range g.Accounts {
			item.Accounts = append(item.Accounts, a.Name)
			if _, notes, err := easyUpstreamAccountCredentials(g.Platform, a.BaseURL, a.APIKey, g.Models); err == nil {
				item.Normalizations = append(item.Normalizations, notes...)
			}
		}
		// 展示成本价 → 最终单价的换算，让用户在写库前就能核对卖价。
		for _, m := range g.Models {
			if p, ok := g.Pricing[m]; ok && p.HasCost() {
				if _, _, _, _, notes := resolveEasyUpstreamPricing(&g, p); len(notes) > 0 {
					for _, n := range notes {
						item.Normalizations = append(item.Normalizations, m+"："+n)
					}
				}
			}
		}
		if len(g.Accounts) > 1 {
			item.Warnings = append(item.Warnings,
				fmt.Sprintf("共 %d 条通道：第 1 条为主（priority 50），其余为备（priority 100）", len(g.Accounts)))
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// Apply 落地：建/更分组、渠道、定价、账号与绑定关系。
func (s *EasyUpstreamService) Apply(ctx context.Context, input *EasyUpstreamInput) (*EasyUpstreamResult, error) {
	easyUpstreamMu.Lock()
	defer easyUpstreamMu.Unlock()

	warnings, err := validateEasyUpstreamInput(input)
	if err != nil {
		return nil, err
	}

	result := &EasyUpstreamResult{
		Items:    make([]EasyUpstreamResultItem, 0, len(input.Groups)),
		Warnings: warnings,
	}

	for gi := range input.Groups {
		g := &input.Groups[gi]
		item := EasyUpstreamResultItem{
			GroupName:  g.Name,
			AccountIDs: make([]int64, 0, len(g.Accounts)),
			Warnings:   make([]string, 0, 2),
		}

		rateMultiplier := g.RateMultiplier
		if rateMultiplier <= 0 {
			rateMultiplier = 1.0
		}
		allowMessages := easyUpstreamCNPlatforms[g.Platform]

		// ---- 分组 ----
		existing, err := s.findGroupByName(ctx, g.Name)
		if err != nil {
			return nil, err
		}
		if existing == nil {
			created, err := s.admin.CreateGroup(ctx, &CreateGroupInput{
				Name:                  g.Name,
				Description:           g.Description,
				Platform:              g.Platform,
				RateMultiplier:        rateMultiplier,
				AllowImageGeneration:  g.AllowImageGeneration,
				AllowMessagesDispatch: allowMessages,
			})
			if err != nil {
				return nil, fmt.Errorf("创建分组「%s」失败：%w", g.Name, err)
			}
			item.GroupID = created.ID
			item.Created = true
		} else {
			if _, err := s.admin.UpdateGroup(ctx, existing.ID, &UpdateGroupInput{
				Name:                  g.Name,
				Description:           &g.Description,
				Platform:              g.Platform,
				RateMultiplier:        &rateMultiplier,
				AllowImageGeneration:  &g.AllowImageGeneration,
				AllowMessagesDispatch: &allowMessages,
			}); err != nil {
				return nil, fmt.Errorf("更新分组「%s」失败：%w", g.Name, err)
			}
			item.GroupID = existing.ID
		}

		// ---- 渠道（含定价与分组绑定）----
		channelID, err := s.ensureChannel(ctx, g, item.GroupID)
		if err != nil {
			return nil, err
		}
		item.ChannelID = channelID

		// ---- 账号（首位为主 50，其余为备 100）----
		for idx := range g.Accounts {
			a := &g.Accounts[idx]
			priority := 50
			if idx > 0 {
				priority = 100
			}
			concurrency := a.Concurrency
			if concurrency <= 0 {
				concurrency = 5
			}

			// model_mapping 是绕过平台官方模型白名单的唯一手段
			// （DeepSeek 的 deepseekServableModels 不含 v4.1-flash 这类新名）
			// 地址按平台写入：OpenAI / Grok 保留 /v1，Anthropic / Gemini / Messages 用根域。
			creds, _, err := easyUpstreamAccountCredentials(g.Platform, a.BaseURL, a.APIKey, g.Models)
			if err != nil {
				return nil, fmt.Errorf("分组「%s」的账号「%s」：%w", g.Name, a.Name, err)
			}

			accID, err := s.ensureAccount(ctx, g, a, creds, concurrency, priority, item.GroupID)
			if err != nil {
				return nil, err
			}
			item.AccountIDs = append(item.AccountIDs, accID)
		}

		if len(g.Accounts) > 1 {
			item.Warnings = append(item.Warnings, "主备已就绪：第 1 条为主，其余为备；主通道异常时自动转移")
		}
		result.Items = append(result.Items, item)
	}

	return result, nil
}

func (s *EasyUpstreamService) findGroupByName(ctx context.Context, name string) (*Group, error) {
	list, _, err := s.admin.ListGroups(ctx, 1, 1000, "", "active", name, nil, "", "")
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Name == name {
			return &list[i], nil
		}
	}
	return nil, nil
}

func (s *EasyUpstreamService) findAccountByName(ctx context.Context, name string) (*Account, error) {
	list, _, err := s.admin.ListAccounts(ctx, 1, 1000, "", "", "active", name, 0, "", "", "")
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Name == name {
			return &list[i], nil
		}
	}
	return nil, nil
}

// ensureChannel 建或更新渠道，连带定价行与分组绑定。
func (s *EasyUpstreamService) ensureChannel(ctx context.Context, g *EasyUpstreamGroupInput, groupID int64) (int64, error) {
	// model_mapping 按平台名索引，键必须与分组 platform 一致，
	// 否则会 503 channel pricing restriction
	mapping := map[string]map[string]string{
		g.Platform: easyUpstreamSelfMap(g.Models),
	}

	pricing := make([]ChannelModelPricing, 0, len(g.Models))
	for _, m := range g.Models {
		p := g.Pricing[m]
		mode := p.BillingMode
		if mode == "" {
			mode = "token"
		}
		// 成本价 → 最终单价（直填模式原样透传）。
		inputPrice, outputPrice, perRequestPrice, imageOutputPrice, _ :=
			resolveEasyUpstreamPricing(g, p)
		pricing = append(pricing, ChannelModelPricing{
			Models:           []string{m},
			Platform:         g.Platform,
			BillingMode:      BillingMode(mode),
			InputPrice:       inputPrice,
			OutputPrice:      outputPrice,
			PerRequestPrice:  perRequestPrice,
			ImageOutputPrice: imageOutputPrice,
		})
	}

	existing, err := s.findChannelByName(ctx, g.ChannelName)
	if err != nil {
		return 0, err
	}

	if existing == nil {
		created, err := s.channel.Create(ctx, &CreateChannelInput{
			Name:               g.ChannelName,
			Description:        g.Description,
			GroupIDs:           []int64{groupID},
			ModelPricing:       pricing,
			ModelMapping:       mapping,
			BillingModelSource: "channel_mapped",
			RestrictModels:     true,
		})
		if err != nil {
			return 0, fmt.Errorf("创建渠道「%s」失败：%w", g.ChannelName, err)
		}
		return created.ID, nil
	}

	groupIDs := []int64{groupID}
	restrict := true
	if _, err := s.channel.Update(ctx, existing.ID, &UpdateChannelInput{
		Name:               g.ChannelName,
		Description:        &g.Description,
		GroupIDs:           &groupIDs,
		ModelPricing:       &pricing,
		ModelMapping:       mapping,
		BillingModelSource: "channel_mapped",
		RestrictModels:     &restrict,
	}); err != nil {
		return 0, fmt.Errorf("更新渠道「%s」失败：%w", g.ChannelName, err)
	}
	return existing.ID, nil
}

func (s *EasyUpstreamService) findChannelByName(ctx context.Context, name string) (*Channel, error) {
	list, _, err := s.channel.List(ctx, pagination.PaginationParams{
		Page:      1,
		PageSize:  1000,
		SortBy:    "created_at",
		SortOrder: "desc",
	}, "", name)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Name == name {
			return &list[i], nil
		}
	}
	return nil, nil
}

func easyUpstreamSelfMap(models []string) map[string]string {
	m := make(map[string]string, len(models))
	for _, v := range models {
		m[v] = v
	}
	return m
}

// easyUpstreamPerMillion 成本价单位换算系数：「元/百万 token」→「元/token」。
const easyUpstreamPerMillion = 1_000_000

// easyUpstreamMaxMarkup 加价倍率上限。100 倍已远超正常转售区间，
// 主要是拦住「1.5 误填成 15 或 150」这类手滑。
const easyUpstreamMaxMarkup = 100.0

// easyUpstreamMarkupOf 取分组加价倍率，非法值（<=0 或 NaN）回落到 1.0。
func easyUpstreamMarkupOf(g *EasyUpstreamGroupInput) float64 {
	m := g.MarkupMultiplier
	if m <= 0 || m != m {
		return 1.0
	}
	return m
}

// resolveEasyUpstreamPricing 把成本价换算成最终单价。
//
// 返回可直接写入渠道定价的字段（单位与 ChannelModelPricing 一致：每 1 个 token / 每次），
// 以及给用户看的换算说明。
//
// 单位说明：
//   - 按量（token）：成本价单位是「元 / 百万 token」，最终价 = 成本 × 倍率 ÷ 1e6。
//   - 按次（per_request）：成本价单位是「元 / 次」，最终价 = 成本 × 倍率，不除 1e6。
func resolveEasyUpstreamPricing(
	g *EasyUpstreamGroupInput,
	p EasyUpstreamPricingInput,
) (input, output, perRequest, imageOutput *float64, notes []string) {
	notes = make([]string, 0, 2)

	// 直填模式：原样透传，不乘倍率（倍率只在成本价模式下生效）。
	if !p.HasCost() {
		return p.InputPrice, p.OutputPrice, p.PerRequestPrice, p.ImageOutputPrice, notes
	}

	markup := easyUpstreamMarkupOf(g)
	mode := p.BillingMode
	if mode == "" {
		mode = "token"
	}

	// 按量：成本价除以 1e6 落到每 token。
	scaleToken := func(cost *float64) *float64 {
		if cost == nil {
			return nil
		}
		v := *cost * markup / easyUpstreamPerMillion
		return &v
	}
	// 按次：成本价本身就是每次价格，不做单位换算。
	scaleRequest := func(cost *float64) *float64 {
		if cost == nil {
			return nil
		}
		v := *cost * markup
		return &v
	}

	input = scaleToken(p.CostInput)
	output = scaleToken(p.CostOutput)
	// 图片输出单价在渠道定价里是「每 token」，与文本同单位。
	imageOutput = scaleToken(p.CostImageOutput)
	perRequest = scaleRequest(p.CostPerRequest)

	switch mode {
	case "per_request":
		notes = append(notes, fmt.Sprintf(
			"按次计费：上游成本 %s 元/次 × 倍率 %.4f = 卖 %s 元/次",
			formatEasyUpstreamFloat(p.CostPerRequest), markup, formatEasyUpstreamFloat(perRequest)))
	default:
		if p.CostInput != nil || p.CostOutput != nil {
			notes = append(notes, fmt.Sprintf(
				"按量计费：上游成本（输入 %s / 输出 %s）元每百万 token × 倍率 %.4f → 写入单价（输入 %s / 输出 %s）元每 token",
				formatEasyUpstreamFloat(p.CostInput), formatEasyUpstreamFloat(p.CostOutput),
				markup, formatEasyUpstreamFloat(input), formatEasyUpstreamFloat(output)))
		}
	}
	return input, output, perRequest, imageOutput, notes
}

// formatEasyUpstreamFloat 把价格格式化成不带多余尾零的字符串，便于放进提示文案。
//
// 单价普遍是 1e-6 量级，浮点乘除会留下 6.300000000000001e-06 这类尾巴，
// 直接打印会让用户以为算错了。这里按有效数字取整到 12 位小数再裁掉尾零，
// 既能消掉二进制误差，又不会把真实的小数位（如 0.00000028）抹掉。
func formatEasyUpstreamFloat(v *float64) string {
	if v == nil {
		return "未填"
	}
	s := strconv.FormatFloat(*v, 'f', 12, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimSuffix(s, ".")
	}
	if s == "" || s == "-" {
		return "0"
	}
	return s
}

// ensureAccount 建或更新账号并绑定分组。
func (s *EasyUpstreamService) ensureAccount(
	ctx context.Context,
	g *EasyUpstreamGroupInput,
	a *EasyUpstreamAccountInput,
	creds map[string]any,
	concurrency, priority int,
	groupID int64,
) (int64, error) {
	existing, err := s.findAccountByName(ctx, a.Name)
	if err != nil {
		return 0, err
	}

	groupIDs := []int64{groupID}

	if existing == nil {
		created, err := s.admin.CreateAccount(ctx, &CreateAccountInput{
			Name:                  a.Name,
			Platform:              g.Platform,
			Type:                  AccountTypeAPIKey,
			Credentials:           creds,
			Concurrency:           concurrency,
			Priority:              priority,
			GroupIDs:              groupIDs,
			SkipDefaultGroupBind:  true,
			SkipMixedChannelCheck: true,
		})
		if err != nil {
			return 0, fmt.Errorf("创建账号「%s」失败：%w", a.Name, err)
		}
		return created.ID, nil
	}

	// 注意：UpdateAccountInput 没有 Platform 字段 —— 平台不允许事后改。
	// 若既有账号的平台与本次配置不一致，拒绝更新并提示改用新通道名，
	// 否则会出现「账号平台与分组平台不一致」导致模型被判不支持。
	if existing.Platform != g.Platform {
		return 0, fmt.Errorf(
			"账号「%s」已存在且平台为 %s，与本次配置的 %s 不一致：账号平台不支持事后修改，请换一个通道名，或先在账号管理里删除该账号",
			a.Name, existing.Platform, g.Platform)
	}

	if _, err := s.admin.UpdateAccount(ctx, existing.ID, &UpdateAccountInput{
		Name:                  a.Name,
		Type:                  AccountTypeAPIKey,
		Credentials:           creds,
		Concurrency:           &concurrency,
		Priority:              &priority,
		GroupIDs:              &groupIDs,
		SkipMixedChannelCheck: true,
	}); err != nil {
		return 0, fmt.Errorf("更新账号「%s」失败：%w", a.Name, err)
	}
	return existing.ID, nil
}
