package service

import (
	"context"
	"fmt"
	"time"
)

// 上游删除时的安全闸门。
//
// 「上游删了我们就跟着删」不能无脑执行，本地数据库的外键决定了后果：
//
//   - api_keys.group_id        → ON DELETE SET NULL  删分组会让用户 key 变成无分组、直接失效
//   - user_subscriptions.group_id → ON DELETE CASCADE  付费订阅会被连带删除
//   - usage_logs.group_id      → ON DELETE SET NULL   用量历史保留（唯一的好消息）
//   - usage_logs.account_id    → ON DELETE CASCADE    **硬删账号会清空账单历史**
//
// 因此账号只允许软删（deleted_at），分组必须「先停用、再看影响面、最后人工确认并迁移绑定」。

const (
	// upstreamSyncMissingThreshold 连续多少次预览缺失才判定上游真的删了分组。
	//
	// 上游接口抽风时单次拉不到不代表分组被删，单次缺失就动作会误伤。
	upstreamSyncMissingThreshold = 2
	// upstreamSyncUsageWindowDays 影响面统计的用量窗口（天）。
	upstreamSyncUsageWindowDays = 30
)

// recordMissingGroups 更新某个上游名下分组的缺失计数，返回更新后的计数。
//
// 这是预览阶段唯一会写的东西，且只写同步状态里的计数字段，不动任何业务数据。
// 写入前重新读取状态并持锁，避免与并发的 Apply 互相覆盖。
func (s *UpstreamSyncService) recordMissingGroups(ctx context.Context, upstreamID string, present map[int64]bool) map[int64]int {
	counts := map[int64]int{}
	if s.settings == nil || upstreamID == "" {
		return counts
	}

	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	state := s.loadState(ctx)
	changed := false
	now := time.Now()
	for _, link := range state.Groups {
		if link == nil || link.UpstreamID != upstreamID {
			continue
		}
		if present[link.UpstreamGroupID] {
			if link.MissingCount != 0 || !link.MissingSince.IsZero() {
				link.MissingCount = 0
				link.MissingSince = time.Time{}
				changed = true
			}
			continue
		}
		if link.MissingCount == 0 {
			link.MissingSince = now
		}
		link.MissingCount++
		counts[link.UpstreamGroupID] = link.MissingCount
		changed = true
	}

	if changed {
		// 计数只是辅助判断的元数据，写失败不应让预览整体失败。
		_ = s.saveState(ctx, state)
	}
	return counts
}

// groupImpact 统计删除某个本地分组的影响面。
func (s *UpstreamSyncService) groupImpact(ctx context.Context, localGroupID int64) *UpstreamSyncGroupImpact {
	impact := &UpstreamSyncGroupImpact{}
	if s.db == nil || localGroupID <= 0 {
		return impact
	}

	_ = s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM api_keys WHERE group_id = $1 AND deleted_at IS NULL`,
		localGroupID,
	).Scan(&impact.APIKeyCount)

	_ = s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM user_subscriptions WHERE group_id = $1 AND deleted_at IS NULL`,
		localGroupID,
	).Scan(&impact.SubscriptionCount)

	_ = s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT COUNT(*), COALESCE(SUM(actual_cost), 0) FROM usage_logs
		 WHERE group_id = $1 AND created_at >= NOW() - INTERVAL '%d days'`,
		upstreamSyncUsageWindowDays),
		localGroupID,
	).Scan(&impact.RequestsLast30d, &impact.CostLast30d)

	impact.RequiresMigration = impact.APIKeyCount > 0 || impact.SubscriptionCount > 0
	return impact
}

// migrateGroupBindings 把绑定在 fromGroupID 上的 key 与订阅迁到 toGroupID。
//
// 返回实际迁移数量与因冲突被跳过的订阅数。订阅表对 (user_id, group_id) 有唯一约束，
// 用户在目标分组已有订阅时不能直接改写，这部分会跳过并如实报告，由管理员人工处理。
func (s *UpstreamSyncService) migrateGroupBindings(ctx context.Context, fromGroupID, toGroupID int64) (migratedKeys int64, migratedSubs int64, skippedSubs int64, err error) {
	if s.db == nil {
		return 0, 0, 0, nil
	}
	if fromGroupID <= 0 || toGroupID <= 0 || fromGroupID == toGroupID {
		return 0, 0, 0, fmt.Errorf("迁移参数无效：from=%d to=%d", fromGroupID, toGroupID)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("begin migrate tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`UPDATE api_keys SET group_id = $2, updated_at = NOW()
		 WHERE group_id = $1 AND deleted_at IS NULL`,
		fromGroupID, toGroupID)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("migrate api keys: %w", err)
	}
	migratedKeys, _ = res.RowsAffected()

	res, err = tx.ExecContext(ctx,
		`UPDATE user_subscriptions SET group_id = $2, updated_at = NOW()
		 WHERE group_id = $1 AND deleted_at IS NULL
		   AND NOT EXISTS (
		     SELECT 1 FROM user_subscriptions t
		     WHERE t.user_id = user_subscriptions.user_id
		       AND t.group_id = $2 AND t.deleted_at IS NULL
		   )`,
		fromGroupID, toGroupID)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("migrate subscriptions: %w", err)
	}
	migratedSubs, _ = res.RowsAffected()

	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM user_subscriptions s
		 WHERE s.group_id = $1 AND s.deleted_at IS NULL
		   AND EXISTS (
		     SELECT 1 FROM user_subscriptions t
		     WHERE t.user_id = s.user_id AND t.group_id = $2 AND t.deleted_at IS NULL
		   )`,
		fromGroupID, toGroupID,
	).Scan(&skippedSubs); err != nil {
		return 0, 0, 0, fmt.Errorf("count conflicting subscriptions: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return 0, 0, 0, fmt.Errorf("commit migrate: %w", err)
	}
	return migratedKeys, migratedSubs, skippedSubs, nil
}
