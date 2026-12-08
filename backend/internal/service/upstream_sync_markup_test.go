package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUpstreamSyncConfigForRecalculateUsesUnsavedOverrides(t *testing.T) {
	original := &UpstreamSyncConfig{
		Markup: 1.5,
		MarkupOverrides: []UpstreamSyncMarkupOverride{{
			Scope:  UpstreamSyncMarkupScopePlatform,
			Match:  PlatformOpenAI,
			Markup: 2,
		}},
	}
	cloned, err := upstreamSyncConfigForRecalculate(original, 1.2, []UpstreamSyncMarkupOverride{{
		Scope:  UpstreamSyncMarkupScopeModel,
		Match:  "gpt-*",
		Markup: 3,
	}})
	require.NoError(t, err)
	require.InDelta(t, 1.2, cloned.Markup, 1e-9)
	require.Len(t, cloned.MarkupOverrides, 1)
	require.Equal(t, "gpt-*", cloned.MarkupOverrides[0].Match)
	require.InDelta(t, 1.5, original.Markup, 1e-9)
	require.InDelta(t, 2, original.MarkupOverrides[0].Markup, 1e-9)

	cleared, err := upstreamSyncConfigForRecalculate(original, 1.2, []UpstreamSyncMarkupOverride{})
	require.NoError(t, err)
	require.Empty(t, cleared.MarkupOverrides)
}

func TestSaveUpstreamAllowsMarkupOne(t *testing.T) {
	svc := &UpstreamSyncService{
		settings:  &upstreamSyncMemSettings{values: map[string]string{}},
		encryptor: upstreamSyncPlainEncryptor{},
	}
	markup := 1.0
	view, err := svc.SaveUpstream(context.Background(), &UpstreamSyncConfigInput{
		Prefix:  "UP1",
		BaseURL: "https://relay.example.com",
		APIKeys: []string{"sk-example"},
		Markup:  &markup,
	})
	require.NoError(t, err)
	require.InDelta(t, 1, view.Markup, 1e-9)

	below := 0.5
	_, err = svc.SaveUpstream(context.Background(), &UpstreamSyncConfigInput{
		ID:      view.ID,
		Prefix:  "UP1",
		BaseURL: "https://relay.example.com",
		Markup:  &below,
	})
	require.Error(t, err)
}

func TestUpstreamSyncMarkupOverrideChangesRateAndModelPrice(t *testing.T) {
	input := 2.0
	cfg := &UpstreamSyncConfig{
		Markup: 1.5,
		MarkupOverrides: []UpstreamSyncMarkupOverride{
			{Scope: UpstreamSyncMarkupScopePlatform, Match: "openai", Markup: 2},
			{Scope: UpstreamSyncMarkupScopeModel, Match: "gpt-image*", Markup: 3},
		},
	}
	group := UpstreamSyncGroup{Platform: "openai", RateMultiplier: 0.1}
	require.InDelta(t, 0.2, upstreamSyncTargetRate(cfg, group), 1e-9)

	pricing := upstreamSyncStoredPricing(cfg, UpstreamSyncPlazaModel{
		Name:     "gpt-image-1",
		Platform: "openai",
		Pricing:  &ChannelModelPricing{InputPrice: &input, BillingMode: BillingModeToken},
	}, "openai")
	require.NotNil(t, pricing.InputPrice)
	// 模型倍率 3 / 分组倍率 2 = 1.5，渠道标价从 2 变成 3。
	require.InDelta(t, 3, *pricing.InputPrice, 1e-9)

	plain := upstreamSyncStoredPricing(cfg, UpstreamSyncPlazaModel{
		Name:     "gpt-4.1",
		Platform: "openai",
		Pricing:  &ChannelModelPricing{InputPrice: &input},
	}, "openai")
	require.InDelta(t, 2, *plain.InputPrice, 1e-9)
}

func TestEasyUpstreamKeepsListPriceAndPutsMarkupOnGroupRate(t *testing.T) {
	cost := 2.0
	group := &EasyUpstreamGroupInput{MarkupMultiplier: 1.5, RateMultiplier: 0.1}
	input, output, perRequest, _, notes := resolveEasyUpstreamPricing(group, EasyUpstreamPricingInput{
		BillingMode: "token",
		CostInput:   &cost,
	})
	require.NotNil(t, input)
	require.InDelta(t, 2.0/1_000_000, *input, 1e-15)
	require.Nil(t, output)
	require.Nil(t, perRequest)
	require.NotEmpty(t, notes)
	require.InDelta(t, 0.15, easyUpstreamGroupRate(group), 1e-9)

	flat := &EasyUpstreamGroupInput{MarkupMultiplier: 1}
	require.InDelta(t, 1, easyUpstreamGroupRate(flat), 1e-9)
}
