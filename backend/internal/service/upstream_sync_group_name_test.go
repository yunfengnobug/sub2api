package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func mappedGroupSyncFixture(localName, upstreamName string, overwrite bool) (*upstreamSyncBundle, *upstreamSyncLocal, *UpstreamSyncState, *UpstreamSyncConfig) {
	group := Group{
		ID:             8,
		Name:           localName,
		Platform:       PlatformOpenAI,
		RateMultiplier: 1,
		Description:    "本地说明",
	}
	local := &upstreamSyncLocal{
		groups:         []Group{group},
		channelByGroup: map[int64]*Channel{},
	}
	local.groupByID = map[int64]*Group{group.ID: &local.groups[0]}
	state := &UpstreamSyncState{Groups: map[string]*UpstreamSyncGroupLink{
		upstreamSyncLinkKey("up1", 3): {UpstreamID: "up1", UpstreamGroupID: 3, LocalGroupID: group.ID},
	}}
	cfg := &UpstreamSyncConfig{
		ID:                  "up1",
		Prefix:              "UP1",
		BaseURL:             "https://relay.example.com",
		Markup:              1,
		OverwriteGroupNames: overwrite,
	}
	bundle := &upstreamSyncBundle{
		Group: UpstreamSyncGroup{ID: 3, Name: upstreamName, Platform: PlatformOpenAI, RateMultiplier: 1},
	}
	return bundle, local, state, cfg
}

func TestMappedSyncPreservesLocalNameUnlessOptedIn(t *testing.T) {
	bundle, local, state, cfg := mappedGroupSyncFixture("手动改过的名字", "DeepSeek 通道", false)
	item := buildGroupItem(bundle, local, state, cfg, map[int64]bool{})

	require.Equal(t, "update", item.Action)
	require.Equal(t, "手动改过的名字", item.Text.CurrentName)
	require.Equal(t, "[UP1] 手动改过的名字", item.Text.SuggestedName)
	require.NotEqual(t, "[UP1] DeepSeek 通道", item.Text.SuggestedName)
	require.False(t, item.Text.NeedsConfirm)
	require.NotContains(t, item.Text.SuggestedName, "relay.example.com")

	plan := &UpstreamSyncPlan{UpstreamID: "up1", Groups: []UpstreamSyncGroupItem{item}}
	first := buildFirstRunApply(plan, nil)
	require.Len(t, first.Groups, 1)
	require.Equal(t, "update", first.Groups[0].Action)
	require.Equal(t, "[UP1] 手动改过的名字", first.Groups[0].Name)
	require.False(t, first.Groups[0].ConfirmText)

	auto, _ := buildSafeAutoApply(plan)
	require.Len(t, auto.Groups, 1)
	require.Equal(t, "[UP1] 手动改过的名字", auto.Groups[0].Name)
	require.False(t, auto.Groups[0].ConfirmText)

	poisoned := first.Groups[0]
	poisoned.Name = "[UP1] DeepSeek 通道"
	poisoned.ConfirmText = true
	got, edited := resolveMappedGroupUpdateName(cfg, "手动改过的名字", "DeepSeek 通道", poisoned)
	require.False(t, edited)
	require.Equal(t, "[UP1] 手动改过的名字", got)
}

func TestPrefixEnsureKeepsLocalBase(t *testing.T) {
	missing, local, state, cfg := mappedGroupSyncFixture("我的 DeepSeek", "DeepSeek 通道", false)
	item := buildGroupItem(missing, local, state, cfg, map[int64]bool{})
	require.Equal(t, "[UP1] 我的 DeepSeek", item.Text.SuggestedName)
	require.NotEqual(t, "[UP1] DeepSeek 通道", item.Text.SuggestedName)

	already, local2, state2, cfg2 := mappedGroupSyncFixture("[UP1] 手动改过的名字", "DeepSeek 通道", false)
	kept := buildGroupItem(already, local2, state2, cfg2, map[int64]bool{})
	require.Equal(t, "unchanged", kept.Action)
	require.Equal(t, "[UP1] 手动改过的名字", kept.Text.SuggestedName)
	require.Equal(t, kept.Text.CurrentName, kept.Text.SuggestedName)

	got, edited := resolveMappedGroupUpdateName(cfg2, "[UP1] 手动改过的名字", "DeepSeek 通道", UpstreamSyncGroupDecision{
		Name:        "[UP1] DeepSeek 通道",
		ConfirmText: true,
	})
	require.False(t, edited)
	require.Equal(t, "[UP1] 手动改过的名字", got)

	leakyLocal, leakyLocalState, leakyState, leakyCfg := mappedGroupSyncFixture("成本通道", "DeepSeek 通道", false)
	skipped := buildGroupItem(leakyLocal, leakyLocalState, leakyState, leakyCfg, map[int64]bool{})
	require.Equal(t, "成本通道", skipped.Text.SuggestedName)
	require.NotContains(t, skipped.Text.SuggestedName, "[UP1]")
}

func TestOptInOverwriteUsesPrefixedUpstreamName(t *testing.T) {
	bundle, local, state, cfg := mappedGroupSyncFixture("手动改过的名字", "DeepSeek 通道", true)
	item := buildGroupItem(bundle, local, state, cfg, map[int64]bool{})
	require.Equal(t, "update", item.Action)
	require.Equal(t, "[UP1] DeepSeek 通道", item.Text.SuggestedName)
	require.Empty(t, item.Warnings)

	got, edited := resolveMappedGroupUpdateName(cfg, "手动改过的名字", "DeepSeek 通道", UpstreamSyncGroupDecision{
		Name:        "手动改过的名字",
		ConfirmText: false,
	})
	require.False(t, edited)
	require.Equal(t, "[UP1] DeepSeek 通道", got)

	custom, edited := resolveMappedGroupUpdateName(cfg, "手动改过的名字", "DeepSeek 通道", UpstreamSyncGroupDecision{
		Name:        "活动专线",
		ConfirmText: true,
	})
	require.True(t, edited)
	require.Equal(t, "活动专线", custom)

	leaky, leakyLocal, leakyState, leakyCfg := mappedGroupSyncFixture("手动改过的名字", "relay.example.com 成本通道", true)
	refused := buildGroupItem(leaky, leakyLocal, leakyState, leakyCfg, map[int64]bool{})
	require.Equal(t, "[UP1] 手动改过的名字", refused.Text.SuggestedName)
	require.NotContains(t, refused.Text.SuggestedName, "relay.example.com")
	require.NotContains(t, refused.Text.SuggestedName, "成本")
	require.NotEmpty(t, refused.Warnings)
}

func TestUnmappedCreateStillUsesPrefixedUpstreamName(t *testing.T) {
	bundle := &upstreamSyncBundle{
		Group: UpstreamSyncGroup{ID: 9, Name: "DeepSeek 通道", Platform: PlatformOpenAI, RateMultiplier: 1},
	}
	local := &upstreamSyncLocal{
		groupByID:      map[int64]*Group{},
		channelByGroup: map[int64]*Channel{},
	}
	state := &UpstreamSyncState{Groups: map[string]*UpstreamSyncGroupLink{}}
	cfg := &UpstreamSyncConfig{ID: "up1", Prefix: "UP1", BaseURL: "https://relay.example.com", Markup: 1}
	item := buildGroupItem(bundle, local, state, cfg, map[int64]bool{})
	require.Equal(t, "unmapped", item.Action)
	require.Equal(t, "[UP1] DeepSeek 通道", item.Text.SuggestedName)

	cfg.OverwriteGroupNames = true
	optIn := buildGroupItem(bundle, local, state, cfg, map[int64]bool{})
	require.Equal(t, "[UP1] DeepSeek 通道", optIn.Text.SuggestedName)
}

func TestSaveUpstreamKeepsGroupNameOverwriteChoice(t *testing.T) {
	settings := &upstreamSyncMemSettings{values: map[string]string{}}
	svc := &UpstreamSyncService{settings: settings, encryptor: upstreamSyncPlainEncryptor{}}
	markup := 1.5
	overwrite := true
	created, err := svc.SaveUpstream(context.Background(), &UpstreamSyncConfigInput{
		Name:                "Relay A",
		Prefix:              "RA",
		BaseURL:             "https://relay.example.com",
		APIKeys:             []string{"sk-example"},
		Markup:              &markup,
		SyncMode:            UpstreamSyncModeManual,
		OverwriteGroupNames: &overwrite,
	})
	require.NoError(t, err)
	require.True(t, created.OverwriteGroupNames)

	kept, err := svc.SaveUpstream(context.Background(), &UpstreamSyncConfigInput{
		ID:      created.ID,
		Name:    "Relay A",
		Prefix:  "RA",
		BaseURL: "https://relay.example.com",
		Markup:  &markup,
	})
	require.NoError(t, err)
	require.True(t, kept.OverwriteGroupNames)

	off := false
	cleared, err := svc.SaveUpstream(context.Background(), &UpstreamSyncConfigInput{
		ID:                  created.ID,
		Name:                "Relay A",
		Prefix:              "RA",
		BaseURL:             "https://relay.example.com",
		Markup:              &markup,
		OverwriteGroupNames: &off,
	})
	require.NoError(t, err)
	require.False(t, cleared.OverwriteGroupNames)
}
