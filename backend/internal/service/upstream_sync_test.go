package service

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func f64(v float64) *float64 { return &v }

func TestUpstreamSyncPriceTextToken(t *testing.T) {
	models := []UpstreamSyncPlazaModel{
		{
			Name: "gpt-5.2",
			Pricing: &ChannelModelPricing{
				BillingMode:    BillingModeToken,
				InputPrice:     f64(2e-7),
				OutputPrice:    f64(1.2e-6),
				CacheReadPrice: f64(2e-8),
			},
		},
	}

	// 上游倍率 0.45 × 加价 1.5 = 0.675
	text := upstreamSyncPriceText(models, 0.675)
	if !strings.Contains(text, "共 1 个模型") {
		t.Fatalf("缺少模型数量: %s", text)
	}
	if !strings.Contains(text, "输入 $0.135/M") {
		t.Fatalf("输入价计算错误: %s", text)
	}
	if !strings.Contains(text, "输出 $0.810/M") {
		t.Fatalf("输出价计算错误: %s", text)
	}
	if !strings.Contains(text, "缓存读取 $0.0135/M") {
		t.Fatalf("缓存价计算错误: %s", text)
	}
	for _, kw := range upstreamSyncLeakKeywords {
		if strings.Contains(text, kw) {
			t.Fatalf("文案泄露内部信息 %q: %s", kw, text)
		}
	}
}

func TestUpstreamSyncPriceTextPerRequestAndImage(t *testing.T) {
	perRequest := []UpstreamSyncPlazaModel{
		{Name: "gpt-image-2", Pricing: &ChannelModelPricing{BillingMode: BillingModePerRequest, PerRequestPrice: f64(0.05)}},
	}
	text := upstreamSyncPriceText(perRequest, 1.5)
	if !strings.Contains(text, "按次计费 $0.0750/次") {
		t.Fatalf("按次价计算错误: %s", text)
	}

	image := []UpstreamSyncPlazaModel{
		{Name: "gpt-image-5-NSFW", Pricing: &ChannelModelPricing{BillingMode: BillingModeImage, PerRequestPrice: f64(0.04)}},
	}
	text = upstreamSyncPriceText(image, 1.5)
	if !strings.Contains(text, "按张计费 $0.0600/张") {
		t.Fatalf("按张价计算错误: %s", text)
	}
}

func TestUpstreamSyncPriceTextEmpty(t *testing.T) {
	if got := upstreamSyncPriceText(nil, 1.5); got != "" {
		t.Fatalf("空模型应返回空文案, got %q", got)
	}
}

func TestDetectUpstreamSyncLeaks(t *testing.T) {
	base := "https://relay.example.com"
	cases := []struct {
		text string
		want bool
	}{
		{"全模型不降智，90+ 缓存命中", false},
		{"上游成本价转售", true},
		{"我方倍率 0.675", true},
		{"接入 relay.example.com", true},
		{"按张计费 $0.05/张", false},
	}
	for _, c := range cases {
		hits := detectUpstreamSyncLeaks(c.text, base)
		if (len(hits) > 0) != c.want {
			t.Fatalf("text=%q hits=%v want=%v", c.text, hits, c.want)
		}
	}
}

func TestDiffPricingDetectsChanges(t *testing.T) {
	localPricing := ChannelModelPricing{
		BillingMode: BillingModeToken,
		InputPrice:  f64(2e-7),
		OutputPrice: f64(1.2e-6),
		Intervals: []PricingInterval{
			{MinTokens: 0, MaxTokens: upstreamSyncIntPtr(272000), InputPrice: f64(2e-7), OutputPrice: f64(1.2e-6)},
		},
	}
	upstream := ChannelModelPricing{
		BillingMode: BillingModeToken,
		InputPrice:  f64(2e-7),
		OutputPrice: f64(1.5e-6),
		Intervals: []PricingInterval{
			{MinTokens: 0, MaxTokens: upstreamSyncIntPtr(272000), InputPrice: f64(2e-7), OutputPrice: f64(1.5e-6)},
		},
	}

	changes := diffPricing(localPricing, upstream)
	if len(changes) == 0 {
		t.Fatal("应检测到输出价变化")
	}
	found := false
	for _, c := range changes {
		if c.Field == "output_price" {
			found = true
		}
	}
	if !found {
		t.Fatalf("缺少 output_price 变更: %+v", changes)
	}

	if got := diffPricing(localPricing, localPricing); len(got) != 0 {
		t.Fatalf("相同定价不应产生差异: %+v", got)
	}
}

func TestNormalizeUpstreamPricing(t *testing.T) {
	model := UpstreamSyncPlazaModel{
		Name:     "gpt-5.2",
		Platform: "openai",
		Pricing: &ChannelModelPricing{
			ID:        42,
			ChannelID: 7,
			Models:    []string{"legacy"},
			Intervals: []PricingInterval{
				{ID: 9, PricingID: 42, MinTokens: 0, InputPrice: f64(1e-7)},
			},
		},
	}

	got := normalizeUpstreamPricing(model, "anthropic")
	if got.ID != 0 || got.ChannelID != 0 {
		t.Fatalf("应清空本地标识: %+v", got)
	}
	if len(got.Models) != 1 || got.Models[0] != "gpt-5.2" {
		t.Fatalf("模型名应替换为上游模型: %+v", got.Models)
	}
	if got.Platform != "openai" {
		t.Fatalf("平台应取模型平台: %s", got.Platform)
	}
	if len(got.Intervals) != 1 || got.Intervals[0].ID != 0 || got.Intervals[0].PricingID != 0 {
		t.Fatalf("区间标识应清空: %+v", got.Intervals)
	}
}

func TestBuildIdentityMapping(t *testing.T) {
	pricing := []ChannelModelPricing{
		{Platform: "openai", Models: []string{"gpt-5.2", "gpt-5.4"}},
		{Platform: "", Models: []string{"claude-opus-4"}},
	}
	mapping := buildIdentityMapping(pricing)
	if mapping["openai"]["gpt-5.2"] != "gpt-5.2" {
		t.Fatalf("openai 映射错误: %+v", mapping)
	}
	if mapping[PlatformOpenAI]["claude-opus-4"] != "claude-opus-4" {
		t.Fatalf("空平台应回落到 openai: %+v", mapping)
	}
}

func TestRoundRateAndAlmostEqual(t *testing.T) {
	if got := roundRate(0.45 * 1.5); math.Abs(got-0.675) > 1e-9 {
		t.Fatalf("roundRate 错误: %v", got)
	}
	if !almostEqual(0.675, 0.6750000001) {
		t.Fatal("almostEqual 应容忍浮点误差")
	}
	if almostEqual(0.675, 0.676) {
		t.Fatal("almostEqual 不应忽略真实差异")
	}
}

func TestUpstreamSyncHost(t *testing.T) {
	if got := upstreamSyncHost("https://relay.example.com/"); got != "relay.example.com" {
		t.Fatalf("host 解析错误: %s", got)
	}
}

// Anthropic 平台本地按 {base}/v1/messages 拼路径，base_url 必须是根域，
// 否则会拼出 /v1/v1/messages 导致上游 404。
func TestUpstreamSyncAccountBaseURLPerPlatform(t *testing.T) {
	cases := []struct {
		baseURL  string
		platform string
		want     string
	}{
		{"https://relay.example.com/", PlatformOpenAI, "https://relay.example.com/v1"},
		{"https://relay.example.com/v1", PlatformOpenAI, "https://relay.example.com/v1"},
		{"https://relay.example.com/", PlatformAnthropic, "https://relay.example.com"},
		{"https://relay.example.com/v1", PlatformAnthropic, "https://relay.example.com"},
		{"https://relay.example.com/v1/", PlatformAnthropic, "https://relay.example.com"},
		{"https://relay.example.com", "Anthropic", "https://relay.example.com"},
		{"", PlatformAnthropic, ""},
	}
	for _, c := range cases {
		if got := upstreamSyncAccountBaseURL(c.baseURL, c.platform); got != c.want {
			t.Fatalf("base=%q platform=%q got=%q want=%q", c.baseURL, c.platform, got, c.want)
		}
	}
}

// 平台适配表必须 fail-loud：表里没有的平台不能给出任何 base_url / UA，
// 否则会静默上线一个必然 404 的账号。
func TestUpstreamSyncPlatformProfileFailLoud(t *testing.T) {
	if !upstreamSyncPlatformSupported(PlatformOpenAI) || !upstreamSyncPlatformSupported(PlatformAnthropic) {
		t.Fatal("openai / anthropic 必须已适配")
	}
	// 大小写与空白不影响判定。
	if !upstreamSyncPlatformSupported("  Anthropic ") {
		t.Fatal("平台名大小写与空白应被忽略")
	}

	for _, platform := range []string{"", "   ", "sora", "unknown_vendor"} {
		if upstreamSyncPlatformSupported(platform) {
			t.Fatalf("未注册的平台 %q 不应被判为已适配", platform)
		}
		if got := upstreamSyncAccountBaseURL("https://relay.example.com", platform); got != "" {
			t.Fatalf("未适配平台 %q 不应生成 base_url，实际 %q", platform, got)
		}
		if got := upstreamSyncAccountUserAgent(platform); got != "" {
			t.Fatalf("未适配平台 %q 不应生成 User-Agent，实际 %q", platform, got)
		}
	}

	// 已注册的平台必须三项齐全，否则转发必然失败。
	for platform, profile := range upstreamSyncPlatformProfiles {
		if profile.ProbePath == "" || profile.AuthStyle == "" || profile.UserAgent == "" {
			t.Fatalf("平台 %q 的适配参数不完整: %+v", platform, profile)
		}
	}
}

// gemini 走 /v1beta/models/{model}:generateContent，base_url 必须是根域；
// 配置里若已带 /v1 或 /v1beta 都要先剥掉，避免拼出重复路径。
func TestUpstreamSyncAccountBaseURLStripsProtocolSuffix(t *testing.T) {
	cases := []struct {
		baseURL  string
		platform string
		want     string
	}{
		{"https://relay.example.com", PlatformGemini, "https://relay.example.com"},
		{"https://relay.example.com/v1", PlatformGemini, "https://relay.example.com"},
		{"https://relay.example.com/v1beta", PlatformGemini, "https://relay.example.com"},
		{"https://relay.example.com/v1beta/", PlatformGemini, "https://relay.example.com"},
		{"https://relay.example.com/v1beta", PlatformOpenAI, "https://relay.example.com/v1"},
	}
	for _, c := range cases {
		if got := upstreamSyncAccountBaseURL(c.baseURL, c.platform); got != c.want {
			t.Fatalf("base=%q platform=%q got=%q want=%q", c.baseURL, c.platform, got, c.want)
		}
	}
}

// 未适配平台的上游分组必须被标记为 unsupported 并跳过，不能给出候选分组，
// 也不能因为已有本地绑定就被静默改写。
func TestBuildGroupItemMarksUnsupportedPlatform(t *testing.T) {
	bundle := &upstreamSyncBundle{
		Group: UpstreamSyncGroup{ID: 77, Name: "Sora 视频", Platform: "sora"},
		Models: []UpstreamSyncPlazaModel{
			{Name: "sora-2", Pricing: &ChannelModelPricing{BillingMode: BillingModeToken, InputPrice: f64(1e-6)}},
		},
	}
	local := &upstreamSyncLocal{
		groupByID:      map[int64]*Group{},
		channelByGroup: map[int64]*Channel{},
	}
	state := &UpstreamSyncState{Groups: map[string]*UpstreamSyncGroupLink{}, Accounts: map[string]*UpstreamSyncAccountLink{}}
	cfg := &UpstreamSyncConfig{BaseURL: "https://relay.example.com", Markup: UpstreamSyncDefaultMarkup}

	item := buildGroupItem(bundle, local, state, cfg, map[int64]bool{})
	if item.Action != "unsupported" {
		t.Fatalf("未适配平台应标记为 unsupported，实际 %q", item.Action)
	}
	if len(item.Candidates) != 0 {
		t.Fatalf("未适配平台不应推荐候选分组: %+v", item.Candidates)
	}
	if len(item.Warnings) == 0 {
		t.Fatal("未适配平台必须给出告警")
	}
}

// 平台参数尚未实测时允许同步，但必须提示管理员开启冒烟验证。
func TestBuildGroupItemWarnsOnUnverifiedPlatform(t *testing.T) {
	bundle := &upstreamSyncBundle{
		Group: UpstreamSyncGroup{ID: 78, Name: "Kimi", Platform: PlatformKimi},
	}
	local := &upstreamSyncLocal{
		groupByID:      map[int64]*Group{},
		channelByGroup: map[int64]*Channel{},
	}
	state := &UpstreamSyncState{Groups: map[string]*UpstreamSyncGroupLink{}, Accounts: map[string]*UpstreamSyncAccountLink{}}
	cfg := &UpstreamSyncConfig{BaseURL: "https://relay.example.com", Markup: UpstreamSyncDefaultMarkup}

	item := buildGroupItem(bundle, local, state, cfg, map[int64]bool{})
	if item.Action == "unsupported" {
		t.Fatal("已注册的平台不应被判为 unsupported")
	}
	joined := strings.Join(item.Warnings, " ")
	if !strings.Contains(joined, "尚未在生产实测") {
		t.Fatalf("未实测平台应给出告警: %+v", item.Warnings)
	}
	if item.PlatformVerified {
		t.Fatal("未实测平台不能标记为已验证")
	}
}

func TestInferredPlatformsStayUnverified(t *testing.T) {
	openai, ok := upstreamSyncPlatformProfileFor(PlatformOpenAI)
	if !ok || !openai.Verified || openai.BaseURLSuffix != "/v1" {
		t.Fatalf("OpenAI 应保持已验证且路径后缀为 /v1: %+v", openai)
	}
	for _, platform := range []string{PlatformGemini, PlatformKimi, PlatformZhipu, PlatformDeepseek, PlatformMiniMax, PlatformGrok} {
		profile, found := upstreamSyncPlatformProfileFor(platform)
		if !found || profile.Verified {
			t.Fatalf("%s 没有生产实测证据，不能标成已验证", platform)
		}
	}
}

// 定价缺失的模型绝不能写进渠道：0 价等于免费送。
func TestUpstreamSyncPricingUsable(t *testing.T) {
	usable := []*ChannelModelPricing{
		{BillingMode: BillingModeToken, InputPrice: f64(2e-7)},
		{BillingMode: BillingModeToken, OutputPrice: f64(1e-6)},
		{BillingMode: BillingModeToken, Intervals: []PricingInterval{{MinTokens: 0, InputPrice: f64(1e-7)}}},
		{BillingMode: BillingModePerRequest, PerRequestPrice: f64(0.05)},
		{BillingMode: BillingModeImage, Intervals: []PricingInterval{{MinTokens: 0, PerRequestPrice: f64(0.04)}}},
	}
	for i, p := range usable {
		if !upstreamSyncPricingUsable(p) {
			t.Fatalf("用例 %d 应判定为可用: %+v", i, p)
		}
	}

	unusable := []*ChannelModelPricing{
		nil,
		{},
		{BillingMode: BillingModeToken},
		{BillingMode: BillingModeToken, InputPrice: f64(0), OutputPrice: f64(0)},
		{BillingMode: BillingModePerRequest},
		{BillingMode: BillingModePerRequest, PerRequestPrice: f64(0)},
		{BillingMode: BillingModeImage, PerRequestPrice: f64(0)},
		{BillingMode: BillingModeToken, Intervals: []PricingInterval{{MinTokens: 0}}},
	}
	for i, p := range unusable {
		if upstreamSyncPricingUsable(p) {
			t.Fatalf("用例 %d 应判定为不可用: %+v", i, p)
		}
	}
}

func TestUpstreamSyncUnusablePricingModels(t *testing.T) {
	models := []UpstreamSyncPlazaModel{
		{Name: "zeta", Pricing: nil},
		{Name: "alpha", Pricing: &ChannelModelPricing{BillingMode: BillingModeToken}},
		{Name: "good", Pricing: &ChannelModelPricing{BillingMode: BillingModeToken, InputPrice: f64(1e-6)}},
	}
	got := upstreamSyncUnusablePricingModels(models)
	if len(got) != 2 || got[0] != "alpha" || got[1] != "zeta" {
		t.Fatalf("应返回升序的缺失模型名，实际 %v", got)
	}

	bundle := &upstreamSyncBundle{Models: models}
	suffix := upstreamSyncSkippedPricingSuffix(bundle)
	if !strings.Contains(suffix, "alpha") || !strings.Contains(suffix, "zeta") {
		t.Fatalf("同步结果应列出缺失定价的模型: %q", suffix)
	}
	if got := upstreamSyncSkippedPricingSuffix(&upstreamSyncBundle{Models: models[2:]}); got != "" {
		t.Fatalf("定价完整时不应有补充说明: %q", got)
	}
}

// 上游 Cloudflare 会拦截无 User-Agent 的请求（error code 1010），
// 同步创建的 api_key 账号必须带 UA 覆写，且两个平台都要有非空值。
func TestUpstreamSyncAccountUserAgent(t *testing.T) {
	anthropic := upstreamSyncAccountUserAgent(PlatformAnthropic)
	openai := upstreamSyncAccountUserAgent(PlatformOpenAI)

	if anthropic == "" || openai == "" {
		t.Fatal("User-Agent 不能为空，否则会被上游 Cloudflare 1010 拦截")
	}
	// 大小写不敏感的平台名也要走对分支，且结果稳定可复现。
	if got := upstreamSyncAccountUserAgent("Anthropic"); got != anthropic {
		t.Fatalf("平台名大小写应不影响结果，实际 %q", got)
	}
	if got := upstreamSyncAccountUserAgent("openai"); got != openai {
		t.Fatalf("openai 平台 UA 应稳定，实际 %q", got)
	}
}

// 新建分组在本次请求里才落库，local 快照里查不到；此时必须用上游分组平台兜底，
// 否则 anthropic 分组的账号会被写成 openai，转发时拼出错误路径。
func TestUpstreamSyncAccountPlatformFallsBackToUpstreamGroup(t *testing.T) {
	up := &upstreamSyncUpstream{byID: map[int64]*upstreamSyncBundle{
		43: {Group: UpstreamSyncGroup{ID: 43, Platform: PlatformAnthropic}},
		74: {Group: UpstreamSyncGroup{ID: 74, Platform: PlatformOpenAI}},
	}}

	// 本地快照里没有这两个分组（本次请求刚创建）。
	empty := &upstreamSyncLocal{groupByID: map[int64]*Group{}}

	if got := resolveUpstreamSyncAccountPlatform(empty, up, 43, 11); got != PlatformAnthropic {
		t.Fatalf("anthropic 分组平台应回退到上游，实际 %q", got)
	}
	if got := resolveUpstreamSyncAccountPlatform(empty, up, 74, 3); got != PlatformOpenAI {
		t.Fatalf("openai 分组平台应回退到上游，实际 %q", got)
	}

	// 本地分组存在时以本地为准。
	local := &upstreamSyncLocal{groupByID: map[int64]*Group{
		11: {ID: 11, Platform: PlatformAnthropic},
	}}
	if got := resolveUpstreamSyncAccountPlatform(local, up, 43, 11); got != PlatformAnthropic {
		t.Fatalf("本地分组平台应优先，实际 %q", got)
	}

	// 两边都查不到时保持默认 openai。
	if got := resolveUpstreamSyncAccountPlatform(empty, up, 999, 999); got != PlatformOpenAI {
		t.Fatalf("未知分组应回退 openai，实际 %q", got)
	}
}

func TestNameSimilarity(t *testing.T) {
	if got := nameSimilarity("【长期稳定】GPT- 官key", "长期稳定GPT官key"); got != 1 {
		t.Fatalf("应判定为同名: %v", got)
	}
	if got := nameSimilarity("稳定GPT官key", "NB-model-v2"); got != 0 {
		t.Fatalf("不同名应返回 0: %v", got)
	}
}

func upstreamSyncIntPtr(v int) *int { return &v }

// 并发保存状态时，后保存的请求不能把另一方刚写入的映射清掉。
func TestMergeUpstreamSyncLinks(t *testing.T) {
	state := &UpstreamSyncState{
		Groups:   map[string]*UpstreamSyncGroupLink{"46": {UpstreamGroupID: 46, LocalGroupID: 4}},
		Accounts: map[string]*UpstreamSyncAccountLink{"1610": {UpstreamKeyID: 1610, LocalAccountID: 9}},
	}
	stored := &UpstreamSyncState{
		Groups: map[string]*UpstreamSyncGroupLink{
			"46":  {UpstreamGroupID: 46, LocalGroupID: 4, LastMarkup: 1.5},
			"74":  {UpstreamGroupID: 74, LocalGroupID: 3},
			"999": {UpstreamGroupID: 999, LocalGroupID: 404}, // 本地分组已不存在
		},
		Accounts: map[string]*UpstreamSyncAccountLink{
			"1610": {UpstreamKeyID: 1610, LocalAccountID: 9},
			"1611": {UpstreamKeyID: 1611, LocalAccountID: 7},
		},
	}

	mergeUpstreamSyncLinks(state, stored, map[int64]bool{3: true, 4: true}, map[string]bool{"74": true})

	// 本次已写入的映射以本次为准，不被存储覆盖。
	if state.Groups["46"].LastMarkup != 0 {
		t.Fatalf("本次写入的映射不应被存储覆盖: %+v", state.Groups["46"])
	}
	// 显式解除映射的分组不复活。
	if _, ok := state.Groups["74"]; ok {
		t.Fatal("已解除映射的分组不应被复活")
	}
	// 指向已删除本地分组的映射不合并。
	if _, ok := state.Groups["999"]; ok {
		t.Fatal("悬空映射不应合并")
	}
	// 存储里本次没碰过的账号映射要补进来。
	if link := state.Accounts["1611"]; link == nil || link.LocalAccountID != 7 {
		t.Fatalf("存储中的账号映射应合并: %+v", state.Accounts)
	}
	if len(state.Groups) != 1 || len(state.Accounts) != 2 {
		t.Fatalf("合并结果数量不对: groups=%d accounts=%d", len(state.Groups), len(state.Accounts))
	}
}

// upstreamSyncStubSettings 是只实现 SettingRepository 的最小桩，用于验证配置读取的容错。
type upstreamSyncStubSettings struct {
	getErr error
	value  string
}

func (s *upstreamSyncStubSettings) Get(_ context.Context, key string) (*Setting, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	return &Setting{Key: key, Value: s.value}, nil
}

func (s *upstreamSyncStubSettings) GetValue(_ context.Context, _ string) (string, error) {
	return s.value, nil
}

func (s *upstreamSyncStubSettings) Set(_ context.Context, _ string, value string) error {
	s.value = value
	return nil
}

func (s *upstreamSyncStubSettings) GetMultiple(_ context.Context, _ []string) (map[string]string, error) {
	return map[string]string{}, nil
}

func (s *upstreamSyncStubSettings) SetMultiple(_ context.Context, _ map[string]string) error {
	return nil
}

func (s *upstreamSyncStubSettings) GetAll(_ context.Context) (map[string]string, error) {
	return map[string]string{}, nil
}

func (s *upstreamSyncStubSettings) Delete(_ context.Context, _ string) error { return nil }

// 首次打开页面时还没有这条设置：仓储返回应用层 ErrSettingNotFound，必须当成空配置而不是报错。
func TestUpstreamSyncLoadConfigTreatsMissingSettingAsEmpty(t *testing.T) {
	svc := &UpstreamSyncService{settings: &upstreamSyncStubSettings{getErr: ErrSettingNotFound}}

	list, err := svc.loadUpstreams(context.Background())
	require.NoError(t, err)
	require.Len(t, list, 1)

	cfg := list[0]
	require.Equal(t, UpstreamSyncLegacyUpstreamID, cfg.ID)
	require.Equal(t, UpstreamSyncLegacyPrefix, cfg.Prefix)
	require.Equal(t, UpstreamSyncDefaultMarkup, cfg.Markup)
	require.Empty(t, cfg.BaseURL)
	require.Empty(t, cfg.Email)
	require.Empty(t, cfg.PasswordCipher)

	view := configView(cfg)
	require.False(t, view.HasPassword)
	require.Equal(t, UpstreamSyncLegacyUpstreamID, view.ID)
}

// 其他错误仍然要如实抛出，不能被当成空配置吞掉。
func TestUpstreamSyncLoadConfigPropagatesRealErrors(t *testing.T) {
	svc := &UpstreamSyncService{settings: &upstreamSyncStubSettings{getErr: context.DeadlineExceeded}}

	list, err := svc.loadUpstreams(context.Background())
	require.Error(t, err)
	require.Nil(t, list)
}

// 迁移前的裸数字键必须补上命名空间前缀，且幂等。
func TestNormalizeUpstreamSyncState(t *testing.T) {
	state := &UpstreamSyncState{
		Groups: map[string]*UpstreamSyncGroupLink{
			"46":     {UpstreamGroupID: 46, LocalGroupID: 4},
			"up2:74": {UpstreamID: "up2", UpstreamGroupID: 74, LocalGroupID: 9},
		},
		Accounts: map[string]*UpstreamSyncAccountLink{
			"1610": {UpstreamKeyID: 1610, LocalAccountID: 7},
		},
	}

	normalizeUpstreamSyncState(state)
	normalizeUpstreamSyncState(state) // 幂等

	legacyKey := upstreamSyncLinkKey(UpstreamSyncLegacyUpstreamID, 46)
	require.Contains(t, state.Groups, legacyKey)
	require.Equal(t, UpstreamSyncLegacyUpstreamID, state.Groups[legacyKey].UpstreamID)
	require.Contains(t, state.Groups, "up2:74")
	require.NotContains(t, state.Groups, "46")

	accountKey := upstreamSyncLinkKey(UpstreamSyncLegacyUpstreamID, 1610)
	require.Contains(t, state.Accounts, accountKey)
	require.Equal(t, UpstreamSyncLegacyUpstreamID, state.Accounts[accountKey].UpstreamID)
}

// 映射键必须能解析出上游 ID 与实体 ID，解析失败时不能误判。
func TestUpstreamSyncLinkKey(t *testing.T) {
	key := upstreamSyncLinkKey("up2", 74)
	require.Equal(t, "up2:74", key)

	upstreamID, id, ok := parseUpstreamSyncLinkKey(key)
	require.True(t, ok)
	require.Equal(t, "up2", upstreamID)
	require.Equal(t, int64(74), id)

	for _, bad := range []string{"", "74", "up2:", ":74", "up2:abc"} {
		if _, _, ok := parseUpstreamSyncLinkKey(bad); ok {
			t.Fatalf("键 %q 不应解析成功", bad)
		}
	}
}

// 前缀规则：格式受限、生成名固定、且必须真的出现在名字开头。
func TestUpstreamSyncPrefixRules(t *testing.T) {
	for _, ok := range []string{"UP1", "ab", "a_b-c", "A12345678901"} {
		if err := validateUpstreamSyncPrefix(ok); err != nil {
			t.Fatalf("前缀 %q 应合法: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "  ", "a", "中文前缀", "way-too-long-prefix", "has space", "a.b"} {
		if err := validateUpstreamSyncPrefix(bad); err == nil {
			t.Fatalf("前缀 %q 应被拒绝", bad)
		}
	}

	require.Equal(t, "[UP1] GPT 稳定", upstreamSyncPrefixedName("UP1", "GPT 稳定"))
	require.Equal(t, "[UP1]", upstreamSyncPrefixedName("UP1", "  "))
	require.Equal(t, "GPT 稳定", upstreamSyncPrefixedName("", "GPT 稳定"))

	require.True(t, upstreamSyncNameHasPrefix("[UP1] GPT 稳定", "UP1"))
	require.False(t, upstreamSyncNameHasPrefix("GPT 稳定", "UP1"))
	require.False(t, upstreamSyncNameHasPrefix("[UP2] GPT 稳定", "UP1"))
	// 没有前缀要求时一律通过。
	require.True(t, upstreamSyncNameHasPrefix("GPT 稳定", ""))
}

// 冒烟验证默认开启，只有显式传 false 才关闭。
func TestSmokeTestEnabled(t *testing.T) {
	require.True(t, smokeTestEnabled(nil))
	require.True(t, smokeTestEnabled(upstreamSyncBoolPtr(true)))
	require.False(t, smokeTestEnabled(upstreamSyncBoolPtr(false)))
}

// 探测成本按上游注入的约 8000 输入 token 估算，并乘上游分组倍率。
func TestEstimateProbeCost(t *testing.T) {
	token := &ChannelModelPricing{BillingMode: BillingModeToken, InputPrice: f64(1e-6), OutputPrice: f64(2e-6)}
	// (1e-6 × 8000 + 2e-6 × 1) × 0.5
	got := estimateProbeCost(token, 0.5)
	want := (1e-6*8000 + 2e-6*1) * 0.5
	if math.Abs(got-want) > 1e-12 {
		t.Fatalf("token 成本估算错误: got=%v want=%v", got, want)
	}

	perRequest := &ChannelModelPricing{BillingMode: BillingModePerRequest, PerRequestPrice: f64(0.05)}
	if got := estimateProbeCost(perRequest, 2); math.Abs(got-0.1) > 1e-12 {
		t.Fatalf("按次成本估算错误: %v", got)
	}
	if got := estimateProbeCost(nil, 1); got != 0 {
		t.Fatalf("无定价时应为 0: %v", got)
	}
}

func upstreamSyncBoolPtr(v bool) *bool { return &v }
