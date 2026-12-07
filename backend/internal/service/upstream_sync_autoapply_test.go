package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestBuildSafeAutoApplyKeepsRiskyChangesForPeople(t *testing.T) {
	localID := int64(8)
	accountID := int64(4)
	plan := &UpstreamSyncPlan{
		UpstreamID: "up1",
		Groups: []UpstreamSyncGroupItem{
			{
				UpstreamGroupID: 1,
				Action:          "update",
				LocalGroupID:    &localID,
				Text:            UpstreamSyncText{CurrentName: "[UP1] 已有", NeedsConfirm: true},
			},
			{UpstreamGroupID: 2, Action: "unmapped", Text: UpstreamSyncText{SuggestedName: "[UP1] 新分组"}},
			{UpstreamGroupID: 3, Action: "disable", LocalGroupID: &localID},
			{UpstreamGroupID: 4, Action: "unsupported"},
			{UpstreamGroupID: 5, Action: "unchanged", LocalGroupID: &localID, Text: UpstreamSyncText{CurrentName: "[UP1] 不变"}},
		},
		Models: []UpstreamSyncModelItem{
			{UpstreamGroupID: 5, Added: []string{"deepseek-v4"}},
			{UpstreamGroupID: 1, Removed: []string{"old-model"}},
		},
		Pricing: []UpstreamSyncPricingItem{
			{UpstreamGroupID: 1, ChangedModels: 1},
		},
		Accounts: []UpstreamSyncAccountItem{
			{UpstreamKeyID: 10, Action: "update", LocalAccountID: &accountID},
			{UpstreamKeyID: 11, Action: "create"},
			{UpstreamKeyID: 12, Action: "delete", LocalAccountID: &accountID},
		},
	}
	req, safe, manual := buildSafeAutoApply(plan)
	require.Equal(t, "up1", req.UpstreamID)
	require.NotNil(t, req.SmokeTest)
	require.False(t, *req.SmokeTest)
	require.Len(t, req.Groups, 2)
	require.Equal(t, int64(1), req.Groups[0].UpstreamGroupID)
	require.False(t, req.Groups[0].ConfirmText)
	require.False(t, req.Groups[0].SyncModels)
	require.True(t, req.Groups[0].SyncPricing)
	require.Equal(t, int64(5), req.Groups[1].UpstreamGroupID)
	require.True(t, req.Groups[1].SyncModels)
	require.False(t, req.Groups[1].SyncPricing)
	require.Len(t, req.Accounts, 1)
	require.Equal(t, "update", req.Accounts[0].Action)
	require.Equal(t, 3, safe)
	require.Equal(t, 6, manual)
}

func TestUpstreamSyncKeyRotationDoesNotExposeTheKey(t *testing.T) {
	link := &UpstreamSyncAccountLink{KeyFingerprint: upstreamSyncKeyFingerprint("sk-old")}
	require.True(t, upstreamSyncKeyRotated(link, "sk-new"))
	require.False(t, upstreamSyncKeyRotated(link, "sk-old"))
	require.False(t, upstreamSyncKeyRotated(nil, "sk-new"))
}

func TestConsecutiveScheduleFailuresRaiseAnAdminNotice(t *testing.T) {
	svc := &UpstreamSyncService{settings: &upstreamSyncMemSettings{values: map[string]string{}}}
	ctx := context.Background()
	fail := false
	svc.rememberUpstreamStatus(ctx, "up1", &UpstreamSyncUpstreamStatus{
		AuthOK:       &fail,
		LastError:    "dial timeout",
		TouchFailure: true,
	})
	first := svc.loadUpstreamStatus(ctx).Upstreams["up1"]
	require.Equal(t, 1, first.ConsecutiveFailures)
	require.Empty(t, first.AdminNotice)
	require.Equal(t, "dial timeout", first.LastError)

	svc.rememberUpstreamStatus(ctx, "up1", &UpstreamSyncUpstreamStatus{
		AuthOK:       &fail,
		LastError:    "dial timeout",
		TouchFailure: true,
	})
	second := svc.loadUpstreamStatus(ctx).Upstreams["up1"]
	require.Equal(t, 2, second.ConsecutiveFailures)
	require.Contains(t, second.AdminNotice, "连续失败 2 次")
	require.Contains(t, second.AdminNotice, "dial timeout")
	require.NotContains(t, second.AdminNotice, "@")

	ok := true
	svc.rememberUpstreamStatus(ctx, "up1", &UpstreamSyncUpstreamStatus{
		AuthOK:       &ok,
		TouchSuccess: true,
		LastSummary:  upstreamSyncScheduleSummary(true, 2, 1),
	})
	done := svc.loadUpstreamStatus(ctx).Upstreams["up1"]
	require.Equal(t, 0, done.ConsecutiveFailures)
	require.Empty(t, done.AdminNotice)
	require.Empty(t, done.LastError)
	require.Equal(t, "自动应用了 2 项，还需确认 1 项", done.LastSummary)
}

func TestNextUpstreamSyncRun(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 54, 0, 0, time.UTC)
	hourly := nextUpstreamSyncRun(UpstreamSyncModeHourly, now)
	require.Equal(t, time.Date(2026, 12, 7, 16, 0, 0, 0, time.UTC), hourly)
	daily := nextUpstreamSyncRun(UpstreamSyncModeDaily, now)
	require.Equal(t, time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC), daily)
	early := time.Date(2026, 12, 7, 2, 0, 0, 0, time.UTC)
	require.Equal(t, time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC), nextUpstreamSyncRun(UpstreamSyncModeDaily, early))

	future := hourly
	require.False(t, upstreamSyncDue(UpstreamSyncModeHourly, nil, &future, now))
	require.True(t, upstreamSyncDue(UpstreamSyncModeHourly, nil, nil, now))
	require.False(t, upstreamSyncDue(UpstreamSyncModeManual, nil, nil, now))
}
