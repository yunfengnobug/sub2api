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
			{UpstreamGroupID: 6, Action: "update", LocalGroupID: &localID, Text: UpstreamSyncText{CurrentName: "[UP1] 只改价", NeedsConfirm: true}},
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
	req, counts := buildSafeAutoApply(plan)
	require.Equal(t, "up1", req.UpstreamID)
	require.NotNil(t, req.SmokeTest)
	require.False(t, *req.SmokeTest)
	require.Len(t, req.Groups, 3)
	require.Equal(t, int64(1), req.Groups[0].UpstreamGroupID)
	require.False(t, req.Groups[0].ConfirmText)
	require.False(t, req.Groups[0].SyncModels)
	require.True(t, req.Groups[0].SyncPricing)
	require.Equal(t, int64(5), req.Groups[1].UpstreamGroupID)
	require.True(t, req.Groups[1].SyncModels)
	require.False(t, req.Groups[1].SyncPricing)
	require.Equal(t, int64(6), req.Groups[2].UpstreamGroupID)
	require.False(t, req.Groups[2].ConfirmText)
	require.True(t, req.Groups[2].SyncPricing)
	require.Len(t, req.Accounts, 1)
	require.Equal(t, "update", req.Accounts[0].Action)
	require.Equal(t, 2, counts.AutoPrice)
	require.Equal(t, 2, counts.PendingText)
	require.Equal(t, 6, counts.Manual)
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
		LastSummary:  upstreamSyncScheduleSummary(true, upstreamSyncAutoCounts{AutoPrice: 2, PendingText: 1}),
	})
	done := svc.loadUpstreamStatus(ctx).Upstreams["up1"]
	require.Equal(t, 0, done.ConsecutiveFailures)
	require.Empty(t, done.AdminNotice)
	require.Empty(t, done.LastError)
	require.Equal(t, "已自动改价 2 项，仍待确认文案 1 项", done.LastSummary)
}

func TestNextUpstreamSyncRun(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 54, 0, 0, time.UTC)
	hourly := nextUpstreamSyncRun(UpstreamSyncModeHourly, now)
	require.Equal(t, time.Date(2026, 12, 7, 16, 0, 0, 0, time.UTC), hourly)
	daily := nextUpstreamSyncRun(UpstreamSyncModeDaily, now)
	shanghai := daily.In(upstreamSyncShanghai())
	require.Equal(t, 2026, shanghai.Year())
	require.Equal(t, time.December, shanghai.Month())
	require.Equal(t, 8, shanghai.Day())
	require.Equal(t, 3, shanghai.Hour())
	_, offset := shanghai.Zone()
	require.Equal(t, 8*3600, offset)
	early := time.Date(2026, 12, 7, 2, 0, 0, 0, time.UTC)
	earlyNext := nextUpstreamSyncRun(UpstreamSyncModeDaily, early).In(upstreamSyncShanghai())
	require.Equal(t, 8, earlyNext.Day())
	require.Equal(t, 3, earlyNext.Hour())
	before := time.Date(2026, 12, 7, 18, 30, 0, 0, time.UTC)
	beforeNext := nextUpstreamSyncRun(UpstreamSyncModeDaily, before).In(upstreamSyncShanghai())
	require.Equal(t, 8, beforeNext.Day())
	require.Equal(t, 3, beforeNext.Hour())

	future := hourly
	require.False(t, upstreamSyncDue(UpstreamSyncModeHourly, nil, &future, now))
	require.True(t, upstreamSyncDue(UpstreamSyncModeHourly, nil, nil, now))
	require.False(t, upstreamSyncDue(UpstreamSyncModeManual, nil, nil, now))
}
