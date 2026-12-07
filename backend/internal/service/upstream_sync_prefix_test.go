package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPlanUpstreamPrefixBackfillRenamesOnlyMissingPrefixes(t *testing.T) {
	configs := []*UpstreamSyncConfig{{
		ID:         "up1",
		Prefix:     "UP1",
		AdminLabel: "机房甲",
		BaseURL:    "https://relay.example.com",
	}}
	state := &UpstreamSyncState{Groups: map[string]*UpstreamSyncGroupLink{
		"up1:3": {UpstreamID: "up1", UpstreamGroupID: 3, LocalGroupID: 8, UpstreamName: "DeepSeek 通道"},
		"up1:4": {UpstreamID: "up1", UpstreamGroupID: 4, LocalGroupID: 9, UpstreamName: "已带前缀"},
		"up2:5": {UpstreamID: "up2", UpstreamGroupID: 5, LocalGroupID: 10},
	}}
	groups := []Group{
		{ID: 8, Name: "DeepSeek 通道"},
		{ID: 9, Name: "[UP1] 已带前缀"},
		{ID: 10, Name: "别的上游"},
	}
	plan := planUpstreamPrefixBackfill(configs, state, groups, "up1")
	require.Len(t, plan, 1)
	require.Equal(t, int64(8), plan[0].LocalGroupID)
	require.Equal(t, "[UP1] DeepSeek 通道", plan[0].To)
	require.Equal(t, "planned", plan[0].Status)
	require.Equal(t, int64(3), state.Groups["up1:3"].UpstreamGroupID)

	links := buildUpstreamSyncLinks(configs, state, groups, "up1")
	require.Len(t, links, 2)
	require.Equal(t, "机房甲", links[0].AdminLabel)
	require.Equal(t, "DeepSeek 通道", links[0].LocalGroupName)
	require.False(t, links[0].HasPrefix)
	require.True(t, links[1].HasPrefix)
	require.NotContains(t, links[0].AdminLabel, "relay.example.com")
}

func TestPlanUpstreamPrefixBackfillSkipsLeaksAndDuplicates(t *testing.T) {
	configs := []*UpstreamSyncConfig{{
		ID:      "up1",
		Prefix:  "UP1",
		BaseURL: "https://relay.example.com",
	}}
	state := &UpstreamSyncState{Groups: map[string]*UpstreamSyncGroupLink{
		"up1:1": {UpstreamID: "up1", UpstreamGroupID: 1, LocalGroupID: 1},
		"up1:2": {UpstreamID: "up1", UpstreamGroupID: 2, LocalGroupID: 2},
	}}
	groups := []Group{
		{ID: 1, Name: "relay.example.com 通道"},
		{ID: 2, Name: "图像"},
		{ID: 3, Name: "[UP1] 图像"},
	}
	plan := planUpstreamPrefixBackfill(configs, state, groups, "")
	require.Len(t, plan, 2)
	require.Equal(t, "skipped", plan[0].Status)
	require.Equal(t, "skipped", plan[1].Status)
}
