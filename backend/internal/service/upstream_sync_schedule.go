package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const upstreamSyncSchedulerLockKey = "upstream-sync-scheduler"

// StartScheduler 按档案里的 daily / hourly 跑同步。
//
// 多实例时用数据库咨询锁，拿不到锁的进程本轮直接跳过。
func (s *UpstreamSyncService) StartScheduler() {
	if s == nil {
		return
	}
	go func() {
		timer := time.NewTimer(time.Minute)
		defer timer.Stop()
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-timer.C:
				s.runScheduledSync(context.Background())
			case <-ticker.C:
				s.runScheduledSync(context.Background())
			}
		}
	}()
}

func (s *UpstreamSyncService) runScheduledSync(ctx context.Context) {
	if s == nil {
		return
	}
	if s.db != nil {
		release, ok := tryAcquireDBAdvisoryLock(ctx, s.db, hashAdvisoryLockID(upstreamSyncSchedulerLockKey))
		if !ok {
			return
		}
		defer release()
	}
	configs, err := s.loadUpstreams(ctx)
	if err != nil {
		return
	}
	status := s.loadUpstreamStatus(ctx)
	now := time.Now()
	for _, cfg := range filterConfiguredUpstreams(configs) {
		if cfg == nil || cfg.SyncMode == UpstreamSyncModeManual || cfg.SyncMode == "" {
			continue
		}
		var last, next *time.Time
		if status != nil && status.Upstreams != nil && status.Upstreams[cfg.ID] != nil {
			last = status.Upstreams[cfg.ID].LastSyncAt
			next = status.Upstreams[cfg.ID].NextRunAt
		}
		if !upstreamSyncDue(cfg.SyncMode, last, next, now) {
			continue
		}
		s.syncUpstreamOnSchedule(ctx, cfg, now)
	}
}

func (s *UpstreamSyncService) syncUpstreamOnSchedule(ctx context.Context, cfg *UpstreamSyncConfig, now time.Time) {
	next := nextUpstreamSyncRun(cfg.SyncMode, now)
	plan, err := s.Preview(ctx, cfg.ID)
	if err != nil {
		ok := false
		retry := now.Add(10 * time.Minute)
		s.rememberUpstreamStatus(ctx, cfg.ID, &UpstreamSyncUpstreamStatus{
			AuthOK:       &ok,
			LastError:    err.Error(),
			NextRunAt:    &retry,
			TouchFailure: true,
		})
		return
	}
	req, counts := buildSafeAutoApply(plan)
	if cfg.AutoApply && (len(req.Groups) > 0 || len(req.Accounts) > 0) {
		if _, err := s.Apply(ctx, req); err != nil {
			ok := false
			s.rememberUpstreamStatus(ctx, cfg.ID, &UpstreamSyncUpstreamStatus{
				AuthOK:        &ok,
				LastError:     err.Error(),
				PendingSafe:   counts.AutoPrice,
				PendingText:   counts.PendingText,
				PendingManual: counts.Manual,
				LastSyncAt:    &now,
				NextRunAt:     &next,
				TouchFailure:  true,
			})
			return
		}
	}
	ok := true
	s.rememberUpstreamStatus(ctx, cfg.ID, &UpstreamSyncUpstreamStatus{
		AuthOK:        &ok,
		LastError:     "",
		PricingSource: plan.Upstream.PricingSource,
		PlazaEnabled:  boolPtr(plan.Upstream.PlazaEnabled),
		PendingSafe:   counts.AutoPrice,
		PendingText:   counts.PendingText,
		PendingManual: counts.Manual,
		LastSyncAt:    &now,
		NextRunAt:     &next,
		TouchSuccess:  true,
		LastSummary:   upstreamSyncScheduleSummary(cfg.AutoApply, counts),
	})
}

func upstreamSyncScheduleSummary(autoApply bool, counts upstreamSyncAutoCounts) string {
	if !autoApply && counts.AutoPrice == 0 && counts.PendingText == 0 && counts.Manual == 0 {
		return ""
	}
	priceLabel := "可自动改价"
	if autoApply {
		priceLabel = "已自动改价"
	}
	summary := fmt.Sprintf("%s %d 项，仍待确认文案 %d 项", priceLabel, counts.AutoPrice, counts.PendingText)
	if counts.Manual > 0 {
		summary += fmt.Sprintf("，另有 %d 项需人工处理", counts.Manual)
	}
	return summary
}

// upstreamSyncFailureNotice 只在管理后台展示，不发邮件。
func upstreamSyncFailureNotice(failures int, lastError string) string {
	msg := strings.TrimSpace(lastError)
	if len([]rune(msg)) > 240 {
		msg = string([]rune(msg)[:240])
	}
	if msg == "" {
		return fmt.Sprintf("定时同步已连续失败 %d 次", failures)
	}
	return fmt.Sprintf("定时同步已连续失败 %d 次：%s", failures, msg)
}

// ApplySafe 只写入安全差异，新建分组、停用和文案仍留在预览里。
func (s *UpstreamSyncService) ApplySafe(ctx context.Context, upstreamID string) (*UpstreamSyncApplyResult, error) {
	plan, err := s.Preview(ctx, upstreamID)
	if err != nil {
		return nil, err
	}
	req, _ := buildSafeAutoApply(plan)
	if len(req.Groups) == 0 && len(req.Accounts) == 0 {
		return &UpstreamSyncApplyResult{Groups: []UpstreamSyncApplyOutcome{}, Accounts: []UpstreamSyncApplyOutcome{}}, nil
	}
	return s.Apply(ctx, req)
}

func upstreamSyncDue(mode string, _, next *time.Time, now time.Time) bool {
	switch mode {
	case UpstreamSyncModeDaily, UpstreamSyncModeHourly:
	default:
		return false
	}
	if next != nil && now.Before(*next) {
		return false
	}
	return true
}

func upstreamSyncShanghai() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil || loc == nil {
		return time.FixedZone("Asia/Shanghai", 8*3600)
	}
	return loc
}

func nextUpstreamSyncRun(mode string, now time.Time) time.Time {
	switch mode {
	case UpstreamSyncModeHourly:
		return now.Add(time.Hour).Truncate(time.Hour)
	case UpstreamSyncModeDaily:
		loc := upstreamSyncShanghai()
		local := now.In(loc)
		next := time.Date(local.Year(), local.Month(), local.Day(), 3, 0, 0, 0, loc)
		if !next.After(now) {
			next = next.AddDate(0, 0, 1)
		}
		return next
	default:
		return time.Time{}
	}
}

func (s *UpstreamSyncService) loadUpstreamStatus(ctx context.Context) *UpstreamSyncStatus {
	status := &UpstreamSyncStatus{Upstreams: map[string]*UpstreamSyncUpstreamStatus{}}
	if s == nil || s.settings == nil {
		return status
	}
	setting, err := s.settings.Get(ctx, UpstreamSyncStatusSettingKey)
	if err != nil || setting == nil || strings.TrimSpace(setting.Value) == "" {
		return status
	}
	_ = json.Unmarshal([]byte(setting.Value), status)
	if status.Upstreams == nil {
		status.Upstreams = map[string]*UpstreamSyncUpstreamStatus{}
	}
	return status
}
