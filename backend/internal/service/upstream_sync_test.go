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

func TestUpstreamSyncHostAndBaseURL(t *testing.T) {
	if got := upstreamSyncHost("https://relay.example.com/"); got != "relay.example.com" {
		t.Fatalf("host 解析错误: %s", got)
	}
	if got := upstreamSyncAPIBaseURL("https://relay.example.com/"); got != "https://relay.example.com/v1" {
		t.Fatalf("base_url 拼接错误: %s", got)
	}
	if got := upstreamSyncAPIBaseURL("https://relay.example.com/v1"); got != "https://relay.example.com/v1" {
		t.Fatalf("base_url 不应重复拼接: %s", got)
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

	cfg, err := svc.loadConfig(context.Background())
	require.NoError(t, err)
	require.NotNil(t, cfg)
	require.Equal(t, UpstreamSyncDefaultMarkup, cfg.Markup)
	require.Empty(t, cfg.BaseURL)
	require.Empty(t, cfg.Email)
	require.Empty(t, cfg.PasswordCipher)

	view := configView(cfg)
	require.False(t, view.HasPassword)
}

// 其他错误仍然要如实抛出，不能被当成空配置吞掉。
func TestUpstreamSyncLoadConfigPropagatesRealErrors(t *testing.T) {
	svc := &UpstreamSyncService{settings: &upstreamSyncStubSettings{getErr: context.DeadlineExceeded}}

	cfg, err := svc.loadConfig(context.Background())
	require.Error(t, err)
	require.Nil(t, cfg)
}
