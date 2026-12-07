package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuildFirstRunApplyBindsHighConfidenceGroup(t *testing.T) {
	plan := &UpstreamSyncPlan{
		UpstreamID: "up2",
		Groups: []UpstreamSyncGroupItem{{
			UpstreamGroupID: 3,
			Action:          "unmapped",
			Text: UpstreamSyncText{
				SuggestedName:        "[UP2] DeepSeek 通道",
				SuggestedDescription: "按量计费",
			},
			Candidates: []UpstreamSyncCandidate{{
				LocalGroupID:   8,
				Name:           "DeepSeek 通道",
				Description:    "本地说明",
				Score:          0.9,
				HighConfidence: true,
				Reason:         "名称相近",
			}},
		}},
	}
	req := buildFirstRunApply(plan, nil)
	require.Len(t, req.Groups, 1)
	require.Equal(t, "update", req.Groups[0].Action)
	require.NotNil(t, req.Groups[0].LocalGroupID)
	require.Equal(t, int64(8), *req.Groups[0].LocalGroupID)
	require.Equal(t, "DeepSeek 通道", req.Groups[0].Name)
	require.False(t, req.Groups[0].ConfirmText)
}

func TestUpstreamSyncPickClaimSkipsAmbiguousMatches(t *testing.T) {
	_, ok := upstreamSyncPickClaim([]UpstreamSyncCandidate{
		{LocalGroupID: 1, Score: 0.9, HighConfidence: true},
		{LocalGroupID: 2, Score: 0.88, HighConfidence: true},
	})
	require.False(t, ok)
	picked, ok := upstreamSyncPickClaim([]UpstreamSyncCandidate{
		{LocalGroupID: 1, Score: 0.9, HighConfidence: true},
		{LocalGroupID: 2, Score: 0.4, HighConfidence: false},
	})
	require.True(t, ok)
	require.Equal(t, int64(1), picked.LocalGroupID)
}

func TestRankGroupCandidatesUsesNamePlatformAndAccountBase(t *testing.T) {
	input := 1e-6
	bundle := &upstreamSyncBundle{
		Group:  UpstreamSyncGroup{ID: 3, Name: "DeepSeek 通道", Platform: PlatformDeepseek},
		Models: []UpstreamSyncPlazaModel{{Name: "deepseek-v4", Pricing: &ChannelModelPricing{BillingMode: BillingModeToken, InputPrice: &input}}},
	}
	local := &upstreamSyncLocal{
		groups: []Group{{
			ID:       8,
			Name:     "[OLD] DeepSeek 通道",
			Platform: PlatformDeepseek,
		}},
		channelByGroup: map[int64]*Channel{
			8: {ModelPricing: []ChannelModelPricing{{Models: []string{"deepseek-v4"}, BillingMode: BillingModeToken, InputPrice: &input}}},
		},
		accounts: []Account{{
			ID:          4,
			GroupIDs:    []int64{8},
			Credentials: map[string]any{"base_url": "https://relay.example.com/v1"},
		}},
	}
	candidates := rankGroupCandidates(bundle, local, map[int64]bool{}, "https://relay.example.com")
	require.NotEmpty(t, candidates)
	require.Equal(t, int64(8), candidates[0].LocalGroupID)
	require.True(t, candidates[0].HighConfidence)
	require.Contains(t, candidates[0].Reason, "账号地址")
	picked, ok := upstreamSyncPickClaim(candidates)
	require.True(t, ok)
	require.Equal(t, int64(8), picked.LocalGroupID)
}

func TestUpstreamSyncAccountNamesStayNeutral(t *testing.T) {
	cfg := &UpstreamSyncConfig{Prefix: "UP1", BaseURL: "https://relay.example.com"}
	customer, source := upstreamSyncAccountNames(cfg, UpstreamSyncKey{ID: 11, Name: "relay.example.com 成本 x1.5"}, PlatformOpenAI)
	require.Equal(t, "relay.example.com 成本 x1.5", source)
	require.NotContains(t, customer, "relay.example.com")
	require.NotContains(t, customer, "成本")
	require.NotContains(t, customer, "x1.5")
	require.Contains(t, customer, "[UP1]")
	require.Contains(t, customer, "#11")

	plain, plainSource := upstreamSyncAccountNames(cfg, UpstreamSyncKey{ID: 12, Name: "主通道"}, PlatformOpenAI)
	require.Equal(t, "主通道", plainSource)
	require.Equal(t, "[UP1] 主通道 #12", plain)
	require.NotContains(t, plain, "http")
}

func TestBuildFirstRunApplyCreatesPrefixedGroupsAndSkipsRiskyActions(t *testing.T) {
	localID := int64(8)
	plan := &UpstreamSyncPlan{
		UpstreamID: "up2",
		Groups: []UpstreamSyncGroupItem{
			{
				UpstreamGroupID: 3,
				Action:          "unmapped",
				Text: UpstreamSyncText{
					SuggestedName:        "[UP2] DeepSeek 通道",
					SuggestedDescription: "按量计费",
				},
			},
			{
				UpstreamGroupID: 4,
				Action:          "unsupported",
				Text:            UpstreamSyncText{SuggestedName: "[UP2] 未知"},
			},
			{
				UpstreamGroupID: 5,
				Action:          "disable",
				LocalGroupID:    &localID,
			},
			{
				UpstreamGroupID: 6,
				Action:          "update",
				LocalGroupID:    &localID,
				Text: UpstreamSyncText{
					CurrentName:          "[UP2] 已有",
					SuggestedDescription: "新价格",
					NeedsConfirm:         true,
				},
			},
			{
				UpstreamGroupID: 7,
				Action:          "unchanged",
				LocalGroupID:    &localID,
				Text:            UpstreamSyncText{CurrentName: "[UP2] 不变"},
			},
		},
		Accounts: []UpstreamSyncAccountItem{
			{UpstreamKeyID: 11, Action: "create"},
			{UpstreamKeyID: 12, Action: "disable"},
			{UpstreamKeyID: 13, Action: "update", LocalAccountID: &localID},
		},
	}
	off := false
	req := buildFirstRunApply(plan, &off)
	require.Equal(t, "up2", req.UpstreamID)
	require.NotNil(t, req.SmokeTest)
	require.False(t, *req.SmokeTest)
	require.Len(t, req.Groups, 3)
	require.Equal(t, "create", req.Groups[0].Action)
	require.Equal(t, "[UP2] DeepSeek 通道", req.Groups[0].Name)
	require.True(t, req.Groups[0].ConfirmText)
	require.True(t, req.Groups[0].SyncModels)
	require.True(t, req.Groups[0].SyncPricing)
	require.Equal(t, "update", req.Groups[1].Action)
	require.True(t, req.Groups[1].ConfirmText)
	require.Equal(t, "update", req.Groups[2].Action)
	require.False(t, req.Groups[2].ConfirmText)
	require.Len(t, req.Accounts, 2)
	require.Equal(t, "create", req.Accounts[0].Action)
	require.Equal(t, "update", req.Accounts[1].Action)
}

func TestOnboardPersistsProfileWhenDiscoveryFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream down", http.StatusBadGateway)
	}))
	defer srv.Close()

	markup := 1.5
	svc := &UpstreamSyncService{
		settings:  &upstreamSyncMemSettings{values: map[string]string{}},
		encryptor: upstreamSyncPlainEncryptor{},
	}
	_, err := svc.Onboard(context.Background(), &UpstreamSyncOnboardInput{
		BaseURL:  srv.URL,
		Email:    "operator@example.com",
		Password: "secret",
		Markup:   &markup,
		SyncMode: UpstreamSyncModeDaily,
	})
	require.Error(t, err)

	list, err := svc.ListUpstreams(context.Background())
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, "up1", list[0].ID)
	require.Equal(t, "UP1", list[0].Prefix)
	require.True(t, list[0].HasPassword)
	require.Equal(t, UpstreamSyncModeDaily, list[0].SyncMode)
	stored := svc.settings.(*upstreamSyncMemSettings).values[UpstreamSyncConfigsSettingKey]
	require.NotContains(t, stored, "secret")
}

func TestOnboardRejectsMissingBaseURL(t *testing.T) {
	svc := &UpstreamSyncService{
		settings:  &upstreamSyncMemSettings{values: map[string]string{}},
		encryptor: upstreamSyncPlainEncryptor{},
	}
	_, err := svc.Onboard(context.Background(), &UpstreamSyncOnboardInput{APIKeys: []string{"sk-example"}})
	require.Error(t, err)
	require.Empty(t, svc.settings.(*upstreamSyncMemSettings).values[UpstreamSyncConfigsSettingKey])
}
