package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParsePendingPriceDocumentRejectsZeroAndEmpty(t *testing.T) {
	_, err := parsePendingPriceDocument("")
	require.Error(t, err)

	_, err = parsePendingPriceDocument(`{"gpt-4.1":{"input_price":0,"output_price":0.000002}}`)
	require.Error(t, err)
	require.Contains(t, upstreamSyncErrorMessage(err), "不能为 0")

	_, err = parsePendingPriceDocument(`[{"model":"gpt-4.1"}]`)
	require.Error(t, err)

	drafts, err := parsePendingPriceDocument(`{"gpt-4.1":{"input_price":0.000002,"output_price":0}}`)
	require.Error(t, err)
	require.Nil(t, drafts)
}

func TestParsePendingPriceDocumentAcceptsMapArrayAndPerMillion(t *testing.T) {
	drafts, err := parsePendingPriceDocument(`{
		"gpt-4.1": {"input_per_million": 2, "output_per_million": 8},
		"dall-e-3": {"billing_mode": "per_request", "per_request_price": 0.04}
	}`)
	require.NoError(t, err)
	pricing, err := drafts["gpt-4.1"].pricing()
	require.NoError(t, err)
	require.InDelta(t, 2.0/1_000_000, *pricing.InputPrice, 1e-15)
	require.InDelta(t, 8.0/1_000_000, *pricing.OutputPrice, 1e-15)

	image, err := drafts["dall-e-3"].pricing()
	require.NoError(t, err)
	require.Equal(t, BillingModePerRequest, image.BillingMode)
	require.InDelta(t, 0.04, *image.PerRequestPrice, 1e-12)

	fromArray, err := parsePendingPriceDocument(`[{"model":"gpt-4.1","cost_input":2,"cost_output":8}]`)
	require.NoError(t, err)
	again, err := fromArray["gpt-4.1"].pricing()
	require.NoError(t, err)
	require.InDelta(t, *pricing.InputPrice, *again.InputPrice, 1e-15)

	_, err = parsePendingPriceDocument(`{"gpt-4.1":{"input_price":0.000002,"input_per_million":2}}`)
	require.Error(t, err)
}

func TestBuildPendingPricePreviewWritesListPriceWithoutGroupRate(t *testing.T) {
	channelID := int64(9)
	cfg := &UpstreamSyncConfig{
		Markup: 1.5,
		MarkupOverrides: []UpstreamSyncMarkupOverride{{
			Scope:  UpstreamSyncMarkupScopeModel,
			Match:  "gpt-4.1",
			Markup: 3,
		}},
	}
	models := []UpstreamSyncPendingModel{
		{Model: "gpt-4.1", Platform: PlatformOpenAI, UpstreamGroupID: 3, LocalChannelID: &channelID, LocalGroupName: "[UP1] 通道", Writable: true},
		{Model: "gpt-4.1-mini", Platform: PlatformOpenAI, UpstreamGroupID: 4, LocalGroupName: "[UP1] 未绑定"},
	}
	drafts, err := parsePendingPriceDocument(`{
		"gpt-4.1": {"input_per_million": 2, "output_per_million": 8},
		"gpt-4.1-mini": {"input_price": 0.000001, "output_price": 0.000002},
		"missing-model": {"input_price": 0.000001, "output_price": 0.000002}
	}`)
	require.NoError(t, err)
	preview := buildPendingPricePreview(cfg, models, drafts)
	require.Equal(t, 1, preview.Writable)
	require.Equal(t, 2, preview.Rejected)

	var wrote, missing, unknown *UpstreamSyncPendingPriceRow
	for i := range preview.Rows {
		row := &preview.Rows[i]
		switch row.Status {
		case "write":
			wrote = row
		case "missing_channel":
			missing = row
		case "unknown_model":
			unknown = row
		}
	}
	require.NotNil(t, wrote)
	require.NotNil(t, missing)
	require.NotNil(t, unknown)
	// 模型覆盖 3 / 分组加价 1.5 = 2，只缩放标价，不再乘分组倍率。
	require.InDelta(t, 4.0/1_000_000, *wrote.InputPrice, 1e-15)
	require.InDelta(t, 16.0/1_000_000, *wrote.OutputPrice, 1e-15)
	require.Equal(t, "将写入渠道标价", wrote.Message)
	require.NotContains(t, wrote.Message, "倍率")
	require.Equal(t, "还没有对应渠道，请先绑定分组", missing.Message)
	require.Equal(t, "不在待核价列表里", unknown.Message)
}

func TestMergePendingListPricesKeepsOtherModels(t *testing.T) {
	oldInput := 1e-6
	newInput := 2e-6
	newOutput := 4e-6
	existing := []ChannelModelPricing{
		{ID: 7, Models: []string{"gpt-4.1", "gpt-4.1-mini"}, BillingMode: BillingModeToken, InputPrice: &oldInput},
		{ID: 8, Models: []string{"other"}, BillingMode: BillingModeToken, InputPrice: &oldInput},
	}
	merged := mergePendingListPrices(existing, []ChannelModelPricing{{
		Models:      []string{"gpt-4.1"},
		BillingMode: BillingModeToken,
		InputPrice:  &newInput,
		OutputPrice: &newOutput,
	}})
	require.Equal(t, []string{"gpt-4.1-mini"}, merged[0].Models)
	require.Equal(t, int64(7), merged[0].ID)
	require.Equal(t, []string{"other"}, merged[1].Models)
	require.Equal(t, []string{"gpt-4.1"}, merged[2].Models)
	require.InDelta(t, newInput, *merged[2].InputPrice, 1e-15)
	require.InDelta(t, oldInput, *merged[0].InputPrice, 1e-15)
}

func TestCollectPendingModelsSkipsUsablePrices(t *testing.T) {
	input := 1e-6
	up := &upstreamSyncUpstream{Bundles: []*upstreamSyncBundle{{
		Group: UpstreamSyncGroup{ID: 3, Name: "通道", Platform: PlatformOpenAI},
		Models: []UpstreamSyncPlazaModel{
			{Name: "priced", Platform: PlatformOpenAI, Pricing: &ChannelModelPricing{BillingMode: BillingModeToken, InputPrice: &input}},
			{Name: "pending", Platform: PlatformOpenAI, PricingStatus: upstreamSyncPricingPlaceholder},
		},
	}}}
	channelID := int64(4)
	groupID := int64(8)
	plan := &UpstreamSyncPlan{Groups: []UpstreamSyncGroupItem{{
		UpstreamGroupID: 3,
		LocalGroupID:    &groupID,
		LocalChannelID:  &channelID,
		Text:            UpstreamSyncText{CurrentName: "[UP1] 通道"},
	}}}
	got := collectUpstreamSyncPendingModels(up, plan)
	require.Len(t, got, 1)
	require.Equal(t, "pending", got[0].Model)
	require.True(t, got[0].Writable)
	require.Equal(t, channelID, *got[0].LocalChannelID)
	require.NotContains(t, got[0].LocalGroupName, "http")
}

func TestListPendingPricesReadsSnapshot(t *testing.T) {
	channelID := int64(4)
	payload, err := json.Marshal([]*UpstreamSyncConfig{{
		ID:      "up1",
		Prefix:  "UP1",
		BaseURL: "https://relay.example.com",
		Markup:  1.5,
	}})
	require.NoError(t, err)
	settings := &upstreamSyncMemSettings{values: map[string]string{
		UpstreamSyncConfigsSettingKey: string(payload),
	}}
	svc := &UpstreamSyncService{settings: settings}
	svc.rememberUpstreamStatus(context.Background(), "up1", &UpstreamSyncUpstreamStatus{
		PricingSource:        upstreamSyncPricingPlaceholder,
		ReplacePendingModels: true,
		PendingModels: []UpstreamSyncPendingModel{{
			Model:          "gpt-4.1",
			Platform:       PlatformOpenAI,
			LocalChannelID: &channelID,
			Writable:       true,
		}},
	})

	list, err := svc.ListPendingPrices(context.Background(), "up1")
	require.NoError(t, err)
	require.Equal(t, upstreamSyncPricingPlaceholder, list.PricingSource)
	require.Len(t, list.Models, 1)
	require.Equal(t, "gpt-4.1", list.Models[0].Model)

	svc.rememberUpstreamStatus(context.Background(), "up1", &UpstreamSyncUpstreamStatus{
		ReplacePendingModels: true,
		PendingModels:        []UpstreamSyncPendingModel{},
	})
	list, err = svc.ListPendingPrices(context.Background(), "up1")
	require.NoError(t, err)
	require.Empty(t, list.Models)
}
