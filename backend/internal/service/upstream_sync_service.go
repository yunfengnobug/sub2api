package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// UpstreamSyncService 上游同步服务。
//
// 职责：
//   - 保存上游站点地址、账号、密码（密码 AES-GCM 加密后存 settings）与加价倍率；
//   - 拉取上游「我的 key」与「模型广场」，与本地分组 / 账号 / 渠道定价做差异对比；
//   - 按管理员确认后的决定写入本地分组、渠道定价、账号与映射关系。
//
// 定价口径（与现网一致）：
//   - 渠道定价 1:1 复制上游**基准价**（含阶梯 / 缓存 / 按次价）；
//   - 本地分组倍率 = 上游分组倍率 × 加价倍率（默认 1.5），保证实收 = 成本 × 1.5；
//   - 渠道始终开启 restrict_models，模型广场只展示渠道里真实存在的模型。
type UpstreamSyncService struct {
	settings    SettingRepository
	encryptor   SecretEncryptor
	admin       AdminService
	channelSvc  *ChannelService
	channelRepo ChannelRepository
	// db 用于分组删除影响面统计与 key / 订阅迁移（这两件事没有现成仓储方法）。
	db *sql.DB
	// applyMu 串行化 Apply 写入。
	//
	// 页面上的「同步分组 / 同步账号 / 同步模型 / 同步定价」是各自独立的请求，
	// 并发时每个请求都会先读到同一份旧状态再整份覆盖保存，后保存的那次会把
	// 另一方刚写入的映射清掉（曾导致生产环境分组映射全部丢失）。
	// 多上游同样靠这把锁串行，避免两个上游同时创建同名分组。
	applyMu sync.Mutex
}

// NewUpstreamSyncService 创建上游同步服务。
func NewUpstreamSyncService(
	settings SettingRepository,
	encryptor SecretEncryptor,
	admin AdminService,
	channelSvc *ChannelService,
	channelRepo ChannelRepository,
	db *sql.DB,
) *UpstreamSyncService {
	svc := &UpstreamSyncService{
		settings:    settings,
		encryptor:   encryptor,
		admin:       admin,
		channelSvc:  channelSvc,
		channelRepo: channelRepo,
		db:          db,
	}
	svc.StartScheduler()
	return svc
}

// --- 上游 / 本地快照 ---

func (s *UpstreamSyncService) loadState(ctx context.Context) *UpstreamSyncState {
	state := &UpstreamSyncState{
		Groups:   map[string]*UpstreamSyncGroupLink{},
		Accounts: map[string]*UpstreamSyncAccountLink{},
	}
	if s.settings == nil {
		return state
	}
	setting, err := s.settings.Get(ctx, UpstreamSyncStateSettingKey)
	if err != nil || setting == nil || strings.TrimSpace(setting.Value) == "" {
		return state
	}
	var stored UpstreamSyncState
	if err := json.Unmarshal([]byte(setting.Value), &stored); err != nil {
		return state
	}
	if stored.Groups != nil {
		state.Groups = stored.Groups
	}
	if stored.Accounts != nil {
		state.Accounts = stored.Accounts
	}
	state.LastSyncAt = stored.LastSyncAt
	// 迁移前写入的裸数字键在这里补上命名空间前缀（幂等）。
	normalizeUpstreamSyncState(state)
	return state
}

func (s *UpstreamSyncService) saveState(ctx context.Context, state *UpstreamSyncState) error {
	if s.settings == nil {
		return nil
	}
	payload, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode upstream sync state: %w", err)
	}
	if err := s.settings.Set(ctx, UpstreamSyncStateSettingKey, string(payload)); err != nil {
		return fmt.Errorf("save upstream sync state: %w", err)
	}
	return nil
}

func (s *UpstreamSyncService) decryptPassword(cfg *UpstreamSyncConfig) (string, error) {
	if strings.TrimSpace(cfg.PasswordCipher) == "" {
		return "", infraerrors.BadRequest("UPSTREAM_SYNC_PASSWORD_REQUIRED", "尚未配置上游密码，请先保存配置")
	}
	if s.encryptor == nil {
		return "", infraerrors.BadRequest("UPSTREAM_SYNC_ENCRYPTOR_UNAVAILABLE", "加密组件不可用")
	}
	plain, err := s.encryptor.Decrypt(cfg.PasswordCipher)
	if err != nil {
		return "", fmt.Errorf("decrypt upstream password: %w", err)
	}
	return plain, nil
}

// --- 上游 / 本地快照 ---

// TestConnection 验证上游凭据是否可用，并返回 key / 分组数量。
func (s *UpstreamSyncService) TestConnection(ctx context.Context, upstreamID string) (*UpstreamSyncTestResult, error) {
	cfg, err := s.resolveUpstream(ctx, upstreamID)
	if err != nil {
		return nil, err
	}
	up, err := s.fetchUpstream(ctx, cfg)
	if err != nil {
		return &UpstreamSyncTestResult{OK: false, Message: err.Error()}, nil
	}
	user := up.User
	return &UpstreamSyncTestResult{
		OK:         true,
		Message:    "连接成功",
		User:       &user,
		KeyCount:   len(up.Keys),
		GroupCount: len(up.Bundles),
	}, nil
}

// GetState 返回当前映射关系（供前端展示已绑定的分组 / 账号）。
func (s *UpstreamSyncService) GetState(ctx context.Context) (*UpstreamSyncState, error) {
	return s.loadState(ctx), nil
}

type upstreamSyncBundle struct {
	Group   UpstreamSyncGroup
	Models  []UpstreamSyncPlazaModel
	Keys    []UpstreamSyncKey
	KeyNote string
}

type upstreamSyncUpstream struct {
	BaseURL       string
	User          UpstreamSyncUser
	Keys          []UpstreamSyncKey
	Bundles       []*upstreamSyncBundle
	byID          map[int64]*upstreamSyncBundle
	PlazaEnabled  bool
	PricingSource string
}

type upstreamSyncLocal struct {
	groups          []Group
	groupByID       map[int64]*Group
	channels        []Channel
	channelByGroup  map[int64]*Channel
	accounts        []Account
	accountByID     map[int64]*Account
	accountByAPIKey map[string]*Account
	// accountByUpstreamKey 按「上游 ID + 上游 key ID」索引账号。
	//
	// 不能只用 key ID：不同上游的 key ID 会撞车，必须带上游命名空间。
	accountByUpstreamKey map[string]*Account
}

func (s *UpstreamSyncService) fetchUpstream(ctx context.Context, cfg *UpstreamSyncConfig) (*upstreamSyncUpstream, error) {
	if strings.TrimSpace(cfg.BaseURL) == "" {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_NOT_CONFIGURED", "请先填写上游站点地址")
	}
	if strings.TrimSpace(cfg.Email) == "" && len(cfg.APIKeys) == 0 {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_NOT_CONFIGURED", "请先填写上游登录账号，或至少一把 API Key")
	}

	client := newUpstreamSyncClient(cfg.BaseURL)
	up, err := s.discoverUpstream(ctx, client, cfg)
	if err != nil {
		s.rememberUpstreamStatus(ctx, cfg.ID, &UpstreamSyncUpstreamStatus{
			AuthOK:    boolPtr(false),
			LastError: err.Error(),
			UpdatedAt: time.Now(),
		})
		return nil, err
	}
	s.rememberUpstreamStatus(ctx, cfg.ID, &UpstreamSyncUpstreamStatus{
		PlazaEnabled:             boolPtr(up.PlazaEnabled),
		AvailableChannelsEnabled: boolPtr(up.PricingSource == upstreamSyncPricingChannels),
		AuthOK:                   boolPtr(true),
		PricingSource:            up.PricingSource,
		UpdatedAt:                time.Now(),
	})
	return up, nil
}

func (s *UpstreamSyncService) loadLocal(ctx context.Context) (*upstreamSyncLocal, error) {
	local := &upstreamSyncLocal{
		groupByID:            map[int64]*Group{},
		channelByGroup:       map[int64]*Channel{},
		accountByID:          map[int64]*Account{},
		accountByAPIKey:      map[string]*Account{},
		accountByUpstreamKey: map[string]*Account{},
	}

	groups, err := s.admin.GetAllGroupsIncludingInactive(ctx)
	if err != nil {
		return nil, fmt.Errorf("list local groups: %w", err)
	}
	local.groups = groups
	for i := range groups {
		g := groups[i]
		local.groupByID[g.ID] = &g
	}

	channels, err := s.channelRepo.ListAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("list local channels: %w", err)
	}
	local.channels = channels
	for i := range channels {
		ch := channels[i]
		for _, gid := range ch.GroupIDs {
			if _, exists := local.channelByGroup[gid]; !exists {
				local.channelByGroup[gid] = &ch
			}
		}
	}

	accounts, err := s.listAllAccounts(ctx)
	if err != nil {
		return nil, err
	}
	local.accounts = accounts
	for i := range accounts {
		acc := accounts[i]
		local.accountByID[acc.ID] = &acc
		if key := strings.TrimSpace(acc.GetCredential("api_key")); key != "" {
			if _, exists := local.accountByAPIKey[key]; !exists {
				local.accountByAPIKey[key] = &acc
			}
		}
		if raw, ok := acc.Extra[UpstreamSyncAccountKeyIDExtraKey]; ok {
			if id := upstreamSyncToInt64(raw); id > 0 {
				upstreamID := UpstreamSyncLegacyUpstreamID
				if rawID, ok := acc.Extra[UpstreamSyncAccountUpstreamIDExtraKey]; ok {
					if trimmed := strings.TrimSpace(fmt.Sprint(rawID)); trimmed != "" {
						upstreamID = trimmed
					}
				}
				linkKey := upstreamSyncLinkKey(upstreamID, id)
				if _, exists := local.accountByUpstreamKey[linkKey]; !exists {
					local.accountByUpstreamKey[linkKey] = &acc
				}
			}
		}
	}

	return local, nil
}

func (s *UpstreamSyncService) listAllAccounts(ctx context.Context) ([]Account, error) {
	const pageSize = 100
	out := make([]Account, 0, 32)
	for page := 1; page <= 50; page++ {
		accounts, total, err := s.admin.ListAccounts(ctx, page, pageSize, "", "", "", "", 0, "", "", "")
		if err != nil {
			return nil, fmt.Errorf("list local accounts: %w", err)
		}
		out = append(out, accounts...)
		if len(accounts) < pageSize || int64(len(out)) >= total {
			break
		}
	}
	return out, nil
}

// --- 预览 ---

// Preview 拉取上游并生成分组 / 账号 / 模型 / 定价 / 广场的差异计划。
//
// 发现不读取模型广场。无论广场开关开还是关，都会读取可用分组，并为还没有可用 Key 的开放分组补建一把 Key。
// 除此之外，本地只更新「上游缺失计数」；计数用于区分「上游真的删了分组」与「上游接口抽风」，
// 必须连续两次缺失才会建议停用。
func (s *UpstreamSyncService) Preview(ctx context.Context, upstreamID string) (*UpstreamSyncPlan, error) {
	cfg, err := s.resolveUpstream(ctx, upstreamID)
	if err != nil {
		return nil, err
	}
	return s.previewWithConfig(ctx, cfg)
}

// Recalculate 用一份尚未保存的加价倍率和覆盖表重新预览，不改已保存的配置。
func (s *UpstreamSyncService) Recalculate(ctx context.Context, upstreamID string, markup float64, overrides []UpstreamSyncMarkupOverride) (*UpstreamSyncPlan, error) {
	cfg, err := s.resolveUpstream(ctx, upstreamID)
	if err != nil {
		return nil, err
	}
	cloned, err := upstreamSyncConfigForRecalculate(cfg, markup, overrides)
	if err != nil {
		return nil, err
	}
	return s.previewWithConfig(ctx, cloned)
}

func upstreamSyncConfigForRecalculate(cfg *UpstreamSyncConfig, markup float64, overrides []UpstreamSyncMarkupOverride) (*UpstreamSyncConfig, error) {
	if cfg == nil {
		cfg = &UpstreamSyncConfig{}
	}
	if err := validateUpstreamSyncMarkup(markup); err != nil {
		return nil, err
	}
	cloned := *cfg
	cloned.Markup = markup
	if overrides != nil {
		normalized, err := normalizeMarkupOverrides(overrides)
		if err != nil {
			return nil, err
		}
		cloned.MarkupOverrides = normalized
	}
	return &cloned, nil
}

func (s *UpstreamSyncService) previewWithConfig(ctx context.Context, cfg *UpstreamSyncConfig) (*UpstreamSyncPlan, error) {
	up, err := s.fetchUpstream(ctx, cfg)
	if err != nil {
		return nil, err
	}
	local, err := s.loadLocal(ctx)
	if err != nil {
		return nil, err
	}
	state := s.loadState(ctx)

	plan := &UpstreamSyncPlan{
		GeneratedAt: time.Now(),
		UpstreamID:  cfg.ID,
		Prefix:      cfg.Prefix,
		Markup:      cfg.Markup,
		Upstream: UpstreamSyncUpstreamInfo{
			ID:            cfg.ID,
			Name:          cfg.Name,
			Prefix:        cfg.Prefix,
			BaseURL:       up.BaseURL,
			User:          up.User,
			KeyCount:      len(up.Keys),
			GroupCount:    len(up.Bundles),
			PlazaEnabled:  up.PlazaEnabled,
			PricingSource: up.PricingSource,
		},
	}

	// 已被其它上游分组占用的本地分组，避免重复推荐。
	claimed := map[int64]bool{}
	for _, link := range state.Groups {
		if link != nil && link.LocalGroupID > 0 {
			claimed[link.LocalGroupID] = true
		}
	}

	present := make(map[int64]bool, len(up.Bundles))
	groupItemByUpstreamID := map[int64]*UpstreamSyncGroupItem{}
	for _, bundle := range up.Bundles {
		present[bundle.Group.ID] = true
		item := buildGroupItem(bundle, local, state, cfg, claimed)
		if item.LocalGroupID != nil {
			claimed[*item.LocalGroupID] = true
		}
		plan.Groups = append(plan.Groups, item)
		stored := plan.Groups[len(plan.Groups)-1]
		groupItemByUpstreamID[bundle.Group.ID] = &stored
		if item.Action == "unsupported" {
			// 未适配平台不会写入任何东西，模型与定价差异没有意义。
			continue
		}
		plan.Models = append(plan.Models, buildModelItem(bundle, local, state, cfg))
		plan.Pricing = append(plan.Pricing, buildPricingItem(bundle, local, state, cfg))
		plan.Upstream.ModelCount += len(bundle.Models)
	}

	// 记录缺失计数后再生成「上游已消失」条目，保证展示的是下一次判断要用的值。
	missingCounts := s.recordMissingGroups(ctx, cfg.ID, present)

	// 上游已消失、但本地仍绑定的分组：先观察，连续缺失才建议停用。
	for _, link := range state.Groups {
		if link == nil || link.UpstreamID != cfg.ID {
			continue
		}
		if present[link.UpstreamGroupID] {
			continue
		}
		localGroup := local.groupByID[link.LocalGroupID]
		if localGroup == nil {
			continue
		}

		missing := missingCounts[link.UpstreamGroupID]
		action := "missing"
		warnings := []string{fmt.Sprintf(
			"本次预览未在上游看到该分组（连续 %d/%d 次）；连续缺失 %d 次后才会建议停用，避免上游接口抽风导致误删",
			missing, upstreamSyncMissingThreshold, upstreamSyncMissingThreshold)}
		if missing >= upstreamSyncMissingThreshold {
			action = "disable"
			warnings = []string{fmt.Sprintf("上游已连续 %d 次不存在该分组，建议停用本地分组", missing)}
		}

		plan.Groups = append(plan.Groups, UpstreamSyncGroupItem{
			UpstreamGroupID: link.UpstreamGroupID,
			Action:          action,
			Upstream:        UpstreamSyncGroup{ID: link.UpstreamGroupID, Name: link.UpstreamName},
			Markup:          cfg.Markup,
			LocalGroupID:    &localGroup.ID,
			CurrentRate:     &localGroup.RateMultiplier,
			IsExclusive:     localGroup.IsExclusive,
			Impact:          s.groupImpact(ctx, localGroup.ID),
			Text: UpstreamSyncText{
				CurrentName:        localGroup.Name,
				CurrentDescription: localGroup.Description,
				UpstreamName:       link.UpstreamName,
			},
			Warnings: warnings,
		})
	}

	plan.Accounts = buildAccountItems(up, local, state, groupItemByUpstreamID, cfg)
	plan.Plaza = buildPlazaPreview(plan, local)
	plan.LocalGroups = buildLocalGroupRefs(local)
	plan.PendingModels = collectUpstreamSyncPendingModels(up, plan)
	plan.Warnings = collectPlanWarnings(plan, up, local, cfg)
	if up.PricingSource == upstreamSyncPricingPlaceholder {
		plan.Warnings = append(plan.Warnings, "没有可用渠道价。模型已列出，价格标为待核价，补价前不会写入渠道")
	}
	s.rememberUpstreamStatus(ctx, cfg.ID, &UpstreamSyncUpstreamStatus{
		ReplacePendingModels: true,
		PendingModels:        plan.PendingModels,
		PricingSource:        up.PricingSource,
	})
	return plan, nil
}

// buildLocalGroupRefs 输出本地分组清单，供删除分组时选择迁移目标。
func buildLocalGroupRefs(local *upstreamSyncLocal) []UpstreamSyncLocalGroupRef {
	if local == nil {
		return nil
	}
	refs := make([]UpstreamSyncLocalGroupRef, 0, len(local.groups))
	for i := range local.groups {
		g := local.groups[i]
		refs = append(refs, UpstreamSyncLocalGroupRef{
			ID:       g.ID,
			Name:     g.Name,
			Platform: g.Platform,
			Status:   g.Status,
		})
	}
	sort.SliceStable(refs, func(i, j int) bool { return refs[i].ID < refs[j].ID })
	return refs
}

func buildGroupItem(
	bundle *upstreamSyncBundle,
	local *upstreamSyncLocal,
	state *UpstreamSyncState,
	cfg *UpstreamSyncConfig,
	claimed map[int64]bool,
) UpstreamSyncGroupItem {
	item := UpstreamSyncGroupItem{
		UpstreamGroupID: bundle.Group.ID,
		Upstream:        bundle.Group,
		Markup:          upstreamSyncEffectiveMarkup(cfg, bundle.Group.Platform),
		TargetRate:      upstreamSyncTargetRate(cfg, bundle.Group),
		ModelCount:      len(bundle.Models),
		KeyCount:        len(bundle.Keys),
	}
	if note := strings.TrimSpace(bundle.KeyNote); note != "" {
		item.Warnings = append(item.Warnings, note)
	}

	// 本地未适配的平台一律 fail-loud：既不新建分组 / 渠道 / 账号，也不改动已有绑定。
	// 兜底猜测 base_url 的后果不是报错，而是静默上线一个必然 404 的账号。
	profile, platformSupported := upstreamSyncPlatformProfileFor(bundle.Group.Platform)
	if !platformSupported {
		item.Action = "unsupported"
		item.Warnings = append(item.Warnings, fmt.Sprintf(
			"本地尚未适配 %s 平台，已跳过该分组（不会创建分组、渠道与账号）",
			upstreamSyncPlatformLabel(bundle.Group.Platform)))
		if link := state.Groups[upstreamSyncLinkKey(cfg.ID, bundle.Group.ID)]; link != nil {
			if g := local.groupByID[link.LocalGroupID]; g != nil {
				id := g.ID
				item.LocalGroupID = &id
				item.CurrentRate = &g.RateMultiplier
				item.IsExclusive = g.IsExclusive
				item.Text = UpstreamSyncText{
					CurrentName:         g.Name,
					CurrentDescription:  g.Description,
					UpstreamName:        bundle.Group.Name,
					UpstreamDescription: bundle.Group.Description,
				}
				item.Warnings = append(item.Warnings,
					"该分组已有本地绑定，但上游平台已变成本地未适配的平台；本地分组保持原样，请人工确认后再处理")
			}
		}
		return item
	}
	item.PlatformVerified = profile.Verified
	if !profile.Verified {
		item.Warnings = append(item.Warnings, fmt.Sprintf(
			"%s 平台的转发参数尚未在生产实测，建议同步时开启冒烟验证",
			upstreamSyncPlatformLabel(bundle.Group.Platform)))
	}
	if skipped := upstreamSyncUnusablePricingModels(bundle.Models); len(skipped) > 0 {
		item.Warnings = append(item.Warnings, fmt.Sprintf(
			"%d 个模型上游定价缺失，同步时不会写入渠道（避免 0 价免费送出），请人工补价：%s",
			len(skipped), strings.Join(skipped, "、")))
	}

	link := state.Groups[upstreamSyncLinkKey(cfg.ID, bundle.Group.ID)]
	var localGroup *Group
	if link != nil {
		localGroup = local.groupByID[link.LocalGroupID]
		if localGroup != nil {
			id := localGroup.ID
			item.LocalGroupID = &id
			if ch := local.channelByGroup[id]; ch != nil {
				chID := ch.ID
				item.LocalChannelID = &chID
			}
		}
	}

	// 新建分组的建议名统一带上游前缀，多上游并存时才分得清来源。
	// 已映射分组不走这条：默认保留本地名称，只补缺失的前缀。
	suggestedName := upstreamSyncPrefixedName(cfg.Prefix, bundle.Group.Name)
	suggestedDesc := upstreamSyncPriceText(bundle.Models, item.TargetRate)
	if localGroup != nil {
		mappedName := upstreamSyncMappedGroupName(cfg.Prefix, localGroup.Name, bundle.Group.Name, cfg.BaseURL, cfg.OverwriteGroupNames)
		item.CurrentRate = &localGroup.RateMultiplier
		item.IsExclusive = localGroup.IsExclusive
		item.Text = UpstreamSyncText{
			SuggestedName:        mappedName,
			SuggestedDescription: localGroup.Description,
			CurrentName:          localGroup.Name,
			CurrentDescription:   localGroup.Description,
			UpstreamName:         bundle.Group.Name,
			UpstreamDescription:  bundle.Group.Description,
		}
		if cfg.OverwriteGroupNames {
			if _, ok := upstreamSyncUpstreamGroupDisplayName(cfg.Prefix, bundle.Group.Name, cfg.BaseURL); !ok && strings.TrimSpace(bundle.Group.Name) != "" {
				item.Warnings = append(item.Warnings, "上游原名不能写入用户可见的分组名，已保留本地名称")
			}
		}
		item.Changes = diffGroupFields(localGroup, bundle, item.TargetRate)
		nameChanged := strings.TrimSpace(mappedName) != strings.TrimSpace(localGroup.Name)
		if len(item.Changes) == 0 && !nameChanged {
			item.Action = "unchanged"
		} else {
			item.Action = "update"
			// 倍率或定价变化会让旧的价格文案失真，必须人工确认。
			// 只补前缀或按档案覆盖名称时，不额外要求确认文案。
			if len(item.Changes) > 0 {
				item.Text.NeedsConfirm = true
				item.Text.SuggestedDescription = suggestedDesc
			}
		}
		if suggestedDesc == "" {
			item.Text.SuggestedDescription = localGroup.Description
		}
		return item
	}

	item.Action = "unmapped"
	item.Text = UpstreamSyncText{
		SuggestedName:        suggestedName,
		SuggestedDescription: suggestedDesc,
		UpstreamName:         bundle.Group.Name,
		UpstreamDescription:  bundle.Group.Description,
		NeedsConfirm:         true,
	}
	item.Candidates = rankGroupCandidates(bundle, local, claimed, cfg.BaseURL)
	if len(item.Candidates) == 0 {
		item.Warnings = append(item.Warnings, "未找到可自动匹配的本地分组，请选择「新建分组」或手动指定已有分组")
	}
	return item
}

// diffGroupFields 计算本地分组与上游期望值之间的字段差异。
func diffGroupFields(localGroup *Group, bundle *upstreamSyncBundle, targetRate float64) []UpstreamSyncChange {
	changes := make([]UpstreamSyncChange, 0, 6)
	if !almostEqual(localGroup.RateMultiplier, targetRate) {
		changes = append(changes, UpstreamSyncChange{
			Field: "rate_multiplier",
			From:  localGroup.RateMultiplier,
			To:    targetRate,
		})
	}
	if bundle.Group.Platform != "" && !strings.EqualFold(localGroup.Platform, bundle.Group.Platform) {
		changes = append(changes, UpstreamSyncChange{
			Field: "platform",
			From:  localGroup.Platform,
			To:    bundle.Group.Platform,
		})
	}
	if localGroup.LongContextPricingEnabled != bundle.Group.LongContextPricingEnabled {
		changes = append(changes, UpstreamSyncChange{
			Field: "long_context_pricing_enabled",
			From:  localGroup.LongContextPricingEnabled,
			To:    bundle.Group.LongContextPricingEnabled,
		})
	}
	if localGroup.AllowImageGeneration != bundle.Group.AllowImageGeneration {
		changes = append(changes, UpstreamSyncChange{
			Field: "allow_image_generation",
			From:  localGroup.AllowImageGeneration,
			To:    bundle.Group.AllowImageGeneration,
		})
	}
	if localGroup.ImageCountBilling != bundle.Group.ImageCountBilling {
		changes = append(changes, UpstreamSyncChange{
			Field: "image_count_billing",
			From:  localGroup.ImageCountBilling,
			To:    bundle.Group.ImageCountBilling,
		})
	}
	if localGroup.AllowBatchImageGeneration != bundle.Group.AllowBatchImageGeneration {
		changes = append(changes, UpstreamSyncChange{
			Field: "allow_batch_image_generation",
			From:  localGroup.AllowBatchImageGeneration,
			To:    bundle.Group.AllowBatchImageGeneration,
		})
	}
	return changes
}

// rankGroupCandidates 为未映射的上游分组推荐本地候选分组。
//
// 名称、平台和账号地址（base_url 的站点根）都会加分。名称加平台，或账号地址加平台，视为高置信。
func rankGroupCandidates(bundle *upstreamSyncBundle, local *upstreamSyncLocal, claimed map[int64]bool, siteURL string) []UpstreamSyncCandidate {
	upstreamModels := make(map[string]struct{}, len(bundle.Models))
	for _, m := range bundle.Models {
		upstreamModels[strings.ToLower(m.Name)] = struct{}{}
	}

	candidates := make([]UpstreamSyncCandidate, 0, 8)
	for i := range local.groups {
		g := local.groups[i]
		if claimed[g.ID] {
			continue
		}
		reason := ""
		score := 0.0

		if ch := local.channelByGroup[g.ID]; ch != nil && len(upstreamModels) > 0 {
			localModels := map[string]struct{}{}
			for _, p := range ch.ModelPricing {
				for _, name := range p.Models {
					localModels[strings.ToLower(name)] = struct{}{}
				}
			}
			inter := 0
			for name := range localModels {
				if _, ok := upstreamModels[name]; ok {
					inter++
				}
			}
			union := len(localModels) + len(upstreamModels) - inter
			if union > 0 {
				jaccard := float64(inter) / float64(union)
				score += 0.7 * jaccard
				if jaccard > 0 {
					reason = fmt.Sprintf("模型重合 %d/%d", inter, len(upstreamModels))
				}
			}
		}
		platformMatch := bundle.Group.Platform != "" && strings.EqualFold(g.Platform, bundle.Group.Platform)
		if platformMatch {
			score += 0.15
			if reason == "" {
				reason = "平台一致"
			}
		}
		nameScore := upstreamSyncGroupNameScore(g.Name, bundle.Group.Name)
		if nameScore > 0 {
			score += 0.15 * nameScore
			if nameScore == 1 {
				score += 0.4
			}
			if reason == "" {
				reason = "名称相近"
			}
		}
		baseMatch := groupAccountBaseMatches(local, g.ID, siteURL)
		if baseMatch {
			score += 0.45
			reason = "账号地址一致"
		}
		if score < 0.2 {
			continue
		}
		exactName := nameScore == 1
		candidates = append(candidates, UpstreamSyncCandidate{
			LocalGroupID:   g.ID,
			Name:           g.Name,
			Score:          math.Round(score*1000) / 1000,
			Reason:         reason,
			IsExclusive:    g.IsExclusive,
			Description:    g.Description,
			RateMultiplier: g.RateMultiplier,
			HighConfidence: (exactName && platformMatch) || (baseMatch && platformMatch) || score >= 0.8,
		})
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].Score != candidates[j].Score {
			return candidates[i].Score > candidates[j].Score
		}
		return candidates[i].LocalGroupID < candidates[j].LocalGroupID
	})
	if len(candidates) > 5 {
		candidates = candidates[:5]
	}
	return candidates
}

func buildModelItem(bundle *upstreamSyncBundle, local *upstreamSyncLocal, state *UpstreamSyncState, cfg *UpstreamSyncConfig) UpstreamSyncModelItem {
	item := UpstreamSyncModelItem{
		UpstreamGroupID: bundle.Group.ID,
		UpstreamCount:   len(bundle.Models),
		Added:           []string{},
		Removed:         []string{},
	}

	upstreamModels := map[string]string{}
	for _, m := range bundle.Models {
		upstreamModels[strings.ToLower(m.Name)] = m.Name
	}

	localModels := map[string]string{}
	if link := state.Groups[upstreamSyncLinkKey(cfg.ID, bundle.Group.ID)]; link != nil {
		if g := local.groupByID[link.LocalGroupID]; g != nil {
			id := g.ID
			item.LocalGroupID = &id
			item.LocalGroupName = g.Name
			if ch := local.channelByGroup[g.ID]; ch != nil {
				for _, p := range ch.ModelPricing {
					for _, name := range p.Models {
						localModels[strings.ToLower(name)] = name
					}
				}
			}
		}
	}
	item.CurrentCount = len(localModels)

	for lower, name := range upstreamModels {
		if _, ok := localModels[lower]; ok {
			item.Unchanged++
			continue
		}
		item.Added = append(item.Added, name)
	}
	for lower, name := range localModels {
		if _, ok := upstreamModels[lower]; !ok {
			item.Removed = append(item.Removed, name)
		}
	}
	sort.Strings(item.Added)
	sort.Strings(item.Removed)
	return item
}

func buildPricingItem(bundle *upstreamSyncBundle, local *upstreamSyncLocal, state *UpstreamSyncState, cfg *UpstreamSyncConfig) UpstreamSyncPricingItem {
	item := UpstreamSyncPricingItem{
		UpstreamGroupID: bundle.Group.ID,
		Changes:         []UpstreamSyncChange{},
	}

	link := state.Groups[upstreamSyncLinkKey(cfg.ID, bundle.Group.ID)]
	if link == nil {
		return item
	}
	g := local.groupByID[link.LocalGroupID]
	if g == nil {
		return item
	}
	id := g.ID
	item.LocalGroupID = &id
	item.LocalGroupName = g.Name

	ch := local.channelByGroup[g.ID]
	if ch == nil {
		return item
	}

	localPricing := map[string]ChannelModelPricing{}
	for _, p := range ch.ModelPricing {
		for _, name := range p.Models {
			localPricing[strings.ToLower(name)] = p
		}
	}

	const maxChanges = 60
	for _, m := range bundle.Models {
		if !upstreamSyncPricingUsable(m.Pricing) {
			continue
		}
		existing, ok := localPricing[strings.ToLower(m.Name)]
		if !ok {
			continue
		}
		diffs := diffPricing(existing, upstreamSyncStoredPricing(cfg, m, bundle.Group.Platform))
		if len(diffs) == 0 {
			continue
		}
		item.ChangedModels++
		if len(item.Changes) >= maxChanges {
			continue
		}
		for _, d := range diffs {
			d.Field = m.Name + "." + d.Field
			item.Changes = append(item.Changes, d)
		}
	}
	return item
}

// diffPricing 比较单个模型的基准价差异。
func diffPricing(localPricing, upstreamPricing ChannelModelPricing) []UpstreamSyncChange {
	changes := make([]UpstreamSyncChange, 0, 6)
	appendPrice := func(field string, from, to *float64) {
		if priceEqual(from, to) {
			return
		}
		changes = append(changes, UpstreamSyncChange{Field: field, From: from, To: to})
	}
	appendPrice("input_price", localPricing.InputPrice, upstreamPricing.InputPrice)
	appendPrice("output_price", localPricing.OutputPrice, upstreamPricing.OutputPrice)
	appendPrice("cache_write_price", localPricing.CacheWritePrice, upstreamPricing.CacheWritePrice)
	appendPrice("cache_write_1h_price", localPricing.CacheWrite1hPrice, upstreamPricing.CacheWrite1hPrice)
	appendPrice("cache_write_12h_price", localPricing.CacheWrite12hPrice, upstreamPricing.CacheWrite12hPrice)
	appendPrice("cache_read_price", localPricing.CacheReadPrice, upstreamPricing.CacheReadPrice)
	appendPrice("per_request_price", localPricing.PerRequestPrice, upstreamPricing.PerRequestPrice)
	appendPrice("image_input_price", localPricing.ImageInputPrice, upstreamPricing.ImageInputPrice)
	appendPrice("image_output_price", localPricing.ImageOutputPrice, upstreamPricing.ImageOutputPrice)

	if string(localPricing.BillingMode) != string(upstreamPricing.BillingMode) {
		changes = append(changes, UpstreamSyncChange{
			Field: "billing_mode",
			From:  string(localPricing.BillingMode),
			To:    string(upstreamPricing.BillingMode),
		})
	}
	if len(localPricing.Intervals) != len(upstreamPricing.Intervals) {
		changes = append(changes, UpstreamSyncChange{
			Field: "intervals",
			From:  len(localPricing.Intervals),
			To:    len(upstreamPricing.Intervals),
		})
	} else {
		for i := range upstreamPricing.Intervals {
			up := upstreamPricing.Intervals[i]
			lo := localPricing.Intervals[i]
			if lo.MinTokens != up.MinTokens || !intPtrEqual(lo.MaxTokens, up.MaxTokens) ||
				!priceEqual(lo.InputPrice, up.InputPrice) || !priceEqual(lo.OutputPrice, up.OutputPrice) ||
				!priceEqual(lo.CacheWritePrice, up.CacheWritePrice) || !priceEqual(lo.CacheReadPrice, up.CacheReadPrice) ||
				!priceEqual(lo.PerRequestPrice, up.PerRequestPrice) {
				changes = append(changes, UpstreamSyncChange{
					Field: fmt.Sprintf("intervals[%d]", i),
					From:  intervalSummary(lo),
					To:    intervalSummary(up),
				})
			}
		}
	}
	return changes
}

func buildAccountItems(
	up *upstreamSyncUpstream,
	local *upstreamSyncLocal,
	state *UpstreamSyncState,
	groupItems map[int64]*UpstreamSyncGroupItem,
	cfg *UpstreamSyncConfig,
) []UpstreamSyncAccountItem {
	items := make([]UpstreamSyncAccountItem, 0, len(up.Keys))
	claimedAccounts := map[int64]bool{}
	for _, key := range up.Keys {
		item := UpstreamSyncAccountItem{
			UpstreamKeyID:   key.ID,
			UpstreamKeyName: key.Name,
			UpstreamGroupID: key.GroupID,
			UpstreamStatus:  key.Status,
			Changes:         []UpstreamSyncChange{},
		}

		var matched *Account
		linkKey := upstreamSyncLinkKey(cfg.ID, key.ID)
		switch {
		case state.Accounts[linkKey] != nil:
			link := state.Accounts[linkKey]
			if acc := local.accountByID[link.LocalAccountID]; acc != nil {
				matched = acc
				item.MatchedBy = "映射记录"
			}
		case local.accountByUpstreamKey[linkKey] != nil:
			matched = local.accountByUpstreamKey[linkKey]
			item.MatchedBy = "账号标记"
		case key.Key != "" && local.accountByAPIKey[key.Key] != nil:
			matched = local.accountByAPIKey[key.Key]
			item.MatchedBy = "密钥一致"
		}
		if matched != nil {
			if claimedAccounts[matched.ID] {
				matched = nil
				item.MatchedBy = ""
			} else {
				claimedAccounts[matched.ID] = true
			}
		}

		if groupItem := groupItems[key.GroupID]; groupItem != nil {
			if groupItem.Action == "unsupported" {
				item.Action = "skip"
				item.Warnings = append(item.Warnings, "所属分组的平台本地尚未适配，已跳过该 key（不会创建或改动账号）")
				items = append(items, item)
				continue
			}
			if groupItem.LocalGroupID != nil {
				target := *groupItem.LocalGroupID
				item.TargetGroupID = &target
			}
		}

		if matched == nil && item.TargetGroupID == nil {
			if groupItem := groupItems[key.GroupID]; groupItem != nil {
				if cand, ok := upstreamSyncPickClaim(groupItem.Candidates); ok {
					id := cand.LocalGroupID
					item.TargetGroupID = &id
				}
			}
		}
		if matched == nil && item.TargetGroupID != nil {
			if acc := claimAccountByBase(local, cfg, *item.TargetGroupID, key, claimedAccounts); acc != nil {
				matched = acc
				item.MatchedBy = "账号地址"
				claimedAccounts[acc.ID] = true
			}
		}

		if matched == nil {
			customerName, sourceLabel := upstreamSyncAccountNames(cfg, key, upstreamSyncKeyPlatform(key))
			item.CustomerName = customerName
			item.SourceLabel = sourceLabel
			item.Action = "create"
			if item.TargetGroupID == nil {
				item.Warnings = append(item.Warnings, "对应上游分组尚未绑定本地分组，请先处理分组")
			}
			items = append(items, item)
			continue
		}

		id := matched.ID
		item.LocalAccountID = &id
		item.LocalAccountName = matched.Name
		item.LocalGroupIDs = append([]int64(nil), matched.GroupIDs...)

		customerName, sourceLabel := upstreamSyncAccountNames(cfg, key, upstreamSyncKeyPlatform(key))
		item.CustomerName = customerName
		item.SourceLabel = sourceLabel
		if matched != nil {
			item.CustomerName = matched.Name
			if label := accountSourceLabel(matched); label != "" {
				item.SourceLabel = label
			}
		}
		if item.TargetGroupID != nil && !containsInt64(matched.GroupIDs, *item.TargetGroupID) {
			item.Changes = append(item.Changes, UpstreamSyncChange{
				Field: "group_ids",
				From:  matched.GroupIDs,
				To:    []int64{*item.TargetGroupID},
			})
		}
		if upstreamSyncEndpointDrift(matched.Credentials, cfg.BaseURL, matched.Platform) {
			expected := upstreamSyncAccountBaseURL(cfg.BaseURL, matched.Platform)
			item.Changes = append(item.Changes, UpstreamSyncChange{
				Field: "base_url",
				From:  strings.TrimSpace(matched.GetCredential("base_url")),
				To:    expected,
			})
		}
		if link := state.Accounts[linkKey]; upstreamSyncKeyRotated(link, key.Key) {
			item.Changes = append(item.Changes, UpstreamSyncChange{
				Field: "api_key",
				From:  "previous",
				To:    "rotated",
			})
		}

		switch {
		case !strings.EqualFold(key.Status, StatusActive):
			item.Action = "disable"
			item.Warnings = append(item.Warnings, "上游 key 非激活状态，建议停用对应账号")
		case len(item.Changes) > 0:
			item.Action = "update"
		default:
			item.Action = "unchanged"
		}
		items = append(items, item)
	}

	// 上游已删除的 key：提示软删本地账号。
	//
	// 绝不能硬删：usage_logs.account_id 是 ON DELETE CASCADE，硬删会连带清空用量与账单历史。
	presentKeys := make(map[int64]bool, len(up.Keys))
	for _, key := range up.Keys {
		presentKeys[key.ID] = true
	}
	for _, link := range state.Accounts {
		if link == nil || link.UpstreamID != cfg.ID || presentKeys[link.UpstreamKeyID] {
			continue
		}
		acc := local.accountByID[link.LocalAccountID]
		if acc == nil {
			continue
		}
		id := acc.ID
		items = append(items, UpstreamSyncAccountItem{
			UpstreamKeyID:    link.UpstreamKeyID,
			Action:           "delete",
			UpstreamKeyName:  acc.Name,
			UpstreamGroupID:  link.UpstreamGroupID,
			LocalAccountID:   &id,
			LocalAccountName: acc.Name,
			LocalGroupIDs:    append([]int64(nil), acc.GroupIDs...),
			MatchedBy:        "映射记录",
			Changes:          []UpstreamSyncChange{},
			Warnings: []string{
				"上游已删除该 key，建议软删本地账号（硬删会连带清空用量与账单历史，因此只做软删）",
			},
		})
	}
	return items
}

func buildPlazaPreview(plan *UpstreamSyncPlan, local *upstreamSyncLocal) []UpstreamSyncPlazaGroupPreview {
	preview := make([]UpstreamSyncPlazaGroupPreview, 0, len(plan.Groups))
	for _, item := range plan.Groups {
		if item.Action == "disable" || item.Action == "unsupported" {
			continue
		}
		entry := UpstreamSyncPlazaGroupPreview{
			Name:           item.Text.SuggestedName,
			Description:    item.Text.SuggestedDescription,
			IsExclusive:    item.IsExclusive,
			RateMultiplier: item.TargetRate,
			ModelCount:     item.ModelCount,
		}
		if item.LocalGroupID != nil {
			entry.LocalGroupID = *item.LocalGroupID
			if g := local.groupByID[*item.LocalGroupID]; g != nil {
				entry.IsExclusive = g.IsExclusive
				if item.Action == "unchanged" {
					entry.RateMultiplier = g.RateMultiplier
				}
			}
		}
		entry.VisiblePublic = !entry.IsExclusive && entry.ModelCount > 0
		preview = append(preview, entry)
	}
	sort.SliceStable(preview, func(i, j int) bool {
		return preview[i].RateMultiplier < preview[j].RateMultiplier
	})
	return preview
}

func collectPlanWarnings(plan *UpstreamSyncPlan, up *upstreamSyncUpstream, local *upstreamSyncLocal, cfg *UpstreamSyncConfig) []string {
	warnings := make([]string, 0, 4)
	unsupported := map[string]int{}
	for _, item := range plan.Groups {
		switch item.Action {
		case "unmapped":
			warnings = append(warnings, fmt.Sprintf("上游分组「%s」尚未绑定本地分组", item.Upstream.Name))
		case "unsupported":
			unsupported[upstreamSyncPlatformLabel(item.Upstream.Platform)]++
		}
	}
	// map 遍历顺序不稳定，按平台名排序保证告警顺序可复现。
	platforms := make([]string, 0, len(unsupported))
	for platform := range unsupported {
		platforms = append(platforms, platform)
	}
	sort.Strings(platforms)
	for _, platform := range platforms {
		warnings = append(warnings, fmt.Sprintf("本地尚未适配 %s 平台，已跳过 %d 个上游分组", platform, unsupported[platform]))
	}
	for _, item := range plan.Models {
		if len(item.Removed) > 0 {
			warnings = append(warnings, fmt.Sprintf("分组「%s」有 %d 个模型上游已下线，同步模型后会被移除", item.LocalGroupName, len(item.Removed)))
		}
	}
	if plan.Upstream.ModelCount == 0 {
		warnings = append(warnings, "上游模型广场没有返回任何模型，请确认上游账号是否有可用分组")
	}
	_ = up
	_ = local
	_ = cfg
	return warnings
}

// --- 价格文案 ---

// GeneratePriceText 按当前加价倍率生成本地价格文案（不含任何上游信息）。
func (s *UpstreamSyncService) GeneratePriceText(ctx context.Context, req *UpstreamSyncPriceTextRequest) (*UpstreamSyncPriceTextResponse, error) {
	if req == nil || req.UpstreamGroupID <= 0 {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_INVALID_GROUP", "请指定上游分组")
	}
	cfg, err := s.resolveUpstream(ctx, req.UpstreamID)
	if err != nil {
		return nil, err
	}
	if req.Markup != nil {
		if err := validateUpstreamSyncMarkup(*req.Markup); err != nil {
			return nil, err
		}
	}
	up, err := s.fetchUpstream(ctx, cfg)
	if err != nil {
		return nil, err
	}
	bundle := up.byID[req.UpstreamGroupID]
	if bundle == nil {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_GROUP_NOT_FOUND", "上游不存在该分组")
	}
	markup := upstreamSyncEffectiveMarkup(cfg, bundle.Group.Platform)
	if req.Markup != nil {
		markup = *req.Markup
	}
	return &UpstreamSyncPriceTextResponse{
		Description: upstreamSyncPriceText(bundle.Models, roundRate(bundle.Group.RateMultiplier*markup)),
	}, nil
}

// upstreamSyncPriceText 用我方实收价生成分组描述文案。
//
// 只使用本地实收价（基准价 × 分组倍率），不出现上游域名、成本或倍率计算过程。
func upstreamSyncPriceText(models []UpstreamSyncPlazaModel, rate float64) string {
	if len(models) == 0 || rate <= 0 {
		return ""
	}

	var (
		inMin, inMax       = math.MaxFloat64, 0.0
		outMin, outMax     = math.MaxFloat64, 0.0
		cacheMin, cacheMax = math.MaxFloat64, 0.0
		perMin, perMax     = math.MaxFloat64, 0.0
		hasToken, hasCache bool
		hasPerRequest      bool
		hasImage           bool
	)

	track := func(min, max *float64, value float64) {
		if value < *min {
			*min = value
		}
		if value > *max {
			*max = value
		}
	}

	for _, m := range models {
		if m.Pricing == nil {
			continue
		}
		p := m.Pricing
		switch p.BillingMode {
		case BillingModePerRequest:
			if p.PerRequestPrice != nil {
				hasPerRequest = true
				track(&perMin, &perMax, *p.PerRequestPrice*rate)
			}
			for _, iv := range p.Intervals {
				if iv.PerRequestPrice != nil {
					hasPerRequest = true
					track(&perMin, &perMax, *iv.PerRequestPrice*rate)
				}
			}
		case BillingModeImage:
			if p.PerRequestPrice != nil {
				hasImage = true
				track(&perMin, &perMax, *p.PerRequestPrice*rate)
			}
			for _, iv := range p.Intervals {
				if iv.PerRequestPrice != nil {
					hasImage = true
					track(&perMin, &perMax, *iv.PerRequestPrice*rate)
				}
			}
		default:
			if p.InputPrice != nil {
				hasToken = true
				track(&inMin, &inMax, *p.InputPrice*rate*1e6)
			}
			if p.OutputPrice != nil {
				hasToken = true
				track(&outMin, &outMax, *p.OutputPrice*rate*1e6)
			}
			if p.CacheReadPrice != nil {
				hasCache = true
				track(&cacheMin, &cacheMax, *p.CacheReadPrice*rate*1e6)
			}
		}
	}

	parts := make([]string, 0, 4)
	if hasToken && inMax > 0 {
		parts = append(parts, "输入 "+formatPriceRange(inMin, inMax)+"/M")
	}
	if hasToken && outMax > 0 {
		parts = append(parts, "输出 "+formatPriceRange(outMin, outMax)+"/M")
	}
	if hasCache && cacheMax > 0 {
		parts = append(parts, "缓存读取 "+formatPriceRange(cacheMin, cacheMax)+"/M")
	}
	if hasImage && perMax > 0 {
		parts = append(parts, "按张计费 "+formatPriceRange(perMin, perMax)+"/张")
	} else if hasPerRequest && perMax > 0 {
		parts = append(parts, "按次计费 "+formatPriceRange(perMin, perMax)+"/次")
	}
	if len(parts) == 0 {
		return fmt.Sprintf("共 %d 个模型", len(models))
	}
	return fmt.Sprintf("共 %d 个模型；%s", len(models), strings.Join(parts, " · "))
}

func formatPriceRange(min, max float64) string {
	if min == math.MaxFloat64 {
		min = max
	}
	if almostEqual(min, max) {
		return "$" + formatPrice(max)
	}
	return "$" + formatPrice(min) + "~" + formatPrice(max)
}

func formatPrice(v float64) string {
	switch {
	case v >= 100:
		return strconv.FormatFloat(v, 'f', 0, 64)
	case v >= 1:
		return strconv.FormatFloat(v, 'f', 2, 64)
	case v >= 0.1:
		return strconv.FormatFloat(v, 'f', 3, 64)
	default:
		return strconv.FormatFloat(v, 'f', 4, 64)
	}
}

// --- 应用 ---

// Apply 按管理员确认后的决定写入本地数据。
func (s *UpstreamSyncService) Apply(ctx context.Context, req *UpstreamSyncApplyRequest) (*UpstreamSyncApplyResult, error) {
	if req == nil {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_INVALID_REQUEST", "请求不能为空")
	}
	cfg, err := s.resolveUpstream(ctx, req.UpstreamID)
	if err != nil {
		return nil, err
	}
	up, err := s.fetchUpstream(ctx, cfg)
	if err != nil {
		return nil, err
	}
	local, err := s.loadLocal(ctx)
	if err != nil {
		return nil, err
	}

	// 整个写入过程串行化，避免并发请求互相覆盖状态。
	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	state := s.loadState(ctx)

	result := &UpstreamSyncApplyResult{
		DryRun:   req.DryRun,
		Groups:   make([]UpstreamSyncApplyOutcome, 0, len(req.Groups)),
		Accounts: make([]UpstreamSyncApplyOutcome, 0, len(req.Accounts)),
	}

	// 记录本次显式解除映射的分组，保存时不要被存储里的旧值复活。
	groupsBefore := make(map[string]bool, len(state.Groups))
	for key := range state.Groups {
		groupsBefore[key] = true
	}

	// 分组先落地，账号需要引用新建的分组。
	for _, decision := range req.Groups {
		outcome := s.applyGroupDecision(ctx, decision, up, local, state, cfg, req.DryRun)
		result.Groups = append(result.Groups, outcome)
	}

	// 重新读取本地分组映射（可能刚刚新建）。
	// 不刷新的话，新建分组不在 local 快照里，账号会回退成默认平台。
	if !req.DryRun {
		if refreshed, err := s.loadLocal(ctx); err == nil {
			local = refreshed
		}
	}
	for _, decision := range req.Accounts {
		outcome := s.applyAccountDecision(ctx, decision, up, local, state, cfg, req.DryRun)
		result.Accounts = append(result.Accounts, outcome)
	}

	if !req.DryRun {
		removedGroups := make(map[string]bool)
		for key := range groupsBefore {
			if _, ok := state.Groups[key]; !ok {
				removedGroups[key] = true
			}
		}
		state.LastSyncAt = time.Now()
		if err := s.saveState(ctx, s.mergeStoredState(ctx, state, removedGroups)); err != nil {
			result.Errors = append(result.Errors, err.Error())
		}

		// 冒烟验证放在状态保存之后：只读刚建好的账号，不影响映射写入。
		if smokeTestEnabled(req.SmokeTest) {
			verifications, cost := s.runSmokeTests(ctx, cfg, up, req.Accounts, result.Accounts)
			result.Verifications = verifications
			result.SmokeTestCost = cost
			for _, v := range verifications {
				if v.OK {
					continue
				}
				result.Warnings = append(result.Warnings, fmt.Sprintf(
					"账号「%s」冒烟验证未通过（HTTP %d）：%s", v.AccountName, v.HTTPStatus, v.Message))
			}
		}
	}
	return result, nil
}

// mergeStoredState 把存储里最新、但本次请求没碰过的映射合并进来。
//
// 多实例部署下仍可能出现「另一个请求刚写入、本次请求读到的状态里没有」的映射，
// 整份覆盖保存会把它清掉。合并时遵循两条规则：
//   - 本次显式解除映射（unlink）的分组不复活；
//   - 存储里指向已不存在本地分组的映射直接丢弃，避免预览出现悬空绑定。
func (s *UpstreamSyncService) mergeStoredState(
	ctx context.Context,
	state *UpstreamSyncState,
	removedGroups map[string]bool,
) *UpstreamSyncState {
	if s.settings == nil || state == nil {
		return state
	}
	stored := s.loadState(ctx)
	if len(stored.Groups) == 0 && len(stored.Accounts) == 0 {
		return state
	}

	existingGroupIDs := map[int64]bool{}
	if groups, err := s.admin.GetAllGroupsIncludingInactive(ctx); err == nil {
		for i := range groups {
			existingGroupIDs[groups[i].ID] = true
		}
	} else {
		// 读不到本地分组时不做合并，避免误删映射。
		return state
	}

	mergeUpstreamSyncLinks(state, stored, existingGroupIDs, removedGroups)
	return state
}

// mergeUpstreamSyncLinks 把 stored 里本次没碰过的映射补进 state（纯函数，便于单测）。
func mergeUpstreamSyncLinks(
	state, stored *UpstreamSyncState,
	existingGroupIDs map[int64]bool,
	removedGroups map[string]bool,
) {
	if state == nil || stored == nil {
		return
	}
	if state.Groups == nil {
		state.Groups = map[string]*UpstreamSyncGroupLink{}
	}
	if state.Accounts == nil {
		state.Accounts = map[string]*UpstreamSyncAccountLink{}
	}
	for key, link := range stored.Groups {
		if link == nil || removedGroups[key] {
			continue
		}
		if _, exists := state.Groups[key]; exists {
			continue
		}
		if !existingGroupIDs[link.LocalGroupID] {
			continue
		}
		state.Groups[key] = link
	}
	for key, link := range stored.Accounts {
		if link == nil {
			continue
		}
		if _, exists := state.Accounts[key]; exists {
			continue
		}
		state.Accounts[key] = link
	}
}

func (s *UpstreamSyncService) applyGroupDecision(
	ctx context.Context,
	decision UpstreamSyncGroupDecision,
	up *upstreamSyncUpstream,
	local *upstreamSyncLocal,
	state *UpstreamSyncState,
	cfg *UpstreamSyncConfig,
	dryRun bool,
) UpstreamSyncApplyOutcome {
	id := "group:" + strconv.FormatInt(decision.UpstreamGroupID, 10)
	outcome := UpstreamSyncApplyOutcome{ID: id, Action: decision.Action}
	bundle := up.byID[decision.UpstreamGroupID]

	switch strings.ToLower(strings.TrimSpace(decision.Action)) {
	case "", "skip":
		outcome.Status = "skipped"
		outcome.Message = "已跳过"
		return outcome

	case "unlink":
		delete(state.Groups, upstreamSyncLinkKey(cfg.ID, decision.UpstreamGroupID))
		outcome.Status = "applied"
		outcome.Message = "已解除映射"
		return outcome

	case "disable":
		if decision.LocalGroupID == nil {
			outcome.Status = "failed"
			outcome.Message = "缺少本地分组 ID"
			return outcome
		}
		group := local.groupByID[*decision.LocalGroupID]
		if group == nil {
			outcome.Status = "failed"
			outcome.Message = "本地分组不存在"
			return outcome
		}
		if dryRun {
			outcome.Status = "applied"
			outcome.LocalID = &group.ID
			outcome.Message = "演练：将停用分组「" + group.Name + "」"
			return outcome
		}
		if _, err := s.admin.UpdateGroup(ctx, group.ID, &UpdateGroupInput{Status: StatusDisabled}); err != nil {
			outcome.Status = "failed"
			outcome.Message = err.Error()
			return outcome
		}
		if ch := local.channelByGroup[group.ID]; ch != nil {
			if _, err := s.channelSvc.Update(ctx, ch.ID, &UpdateChannelInput{Status: StatusDisabled}); err != nil {
				result := err.Error()
				outcome.Message = "分组已停用，但渠道停用失败：" + result
			}
		}
		outcome.Status = "applied"
		outcome.LocalID = &group.ID
		outcome.Message = "已停用分组「" + group.Name + "」"
		return outcome

	case "delete":
		if decision.LocalGroupID == nil {
			outcome.Status = "failed"
			outcome.Message = "缺少本地分组 ID"
			return outcome
		}
		group := local.groupByID[*decision.LocalGroupID]
		if group == nil {
			outcome.Status = "failed"
			outcome.Message = "本地分组不存在"
			return outcome
		}
		// 三段式的最后一段：必须先停用，确认没有流量后再删。
		if !strings.EqualFold(group.Status, StatusDisabled) {
			outcome.Status = "failed"
			outcome.Message = "请先停用该分组，确认没有流量后再删除"
			return outcome
		}

		impact := s.groupImpact(ctx, group.ID)
		var target *Group
		if impact.RequiresMigration {
			if decision.MigrateToGroupID == nil || *decision.MigrateToGroupID <= 0 {
				outcome.Status = "failed"
				outcome.Message = fmt.Sprintf(
					"该分组仍被 %d 个 key 与 %d 个订阅绑定：直接删除会让 key 失效、订阅被连带删除，必须先指定迁移目标分组",
					impact.APIKeyCount, impact.SubscriptionCount)
				return outcome
			}
			if *decision.MigrateToGroupID == group.ID {
				outcome.Status = "failed"
				outcome.Message = "迁移目标不能是分组本身"
				return outcome
			}
			target = local.groupByID[*decision.MigrateToGroupID]
			if target == nil {
				outcome.Status = "failed"
				outcome.Message = "迁移目标分组不存在"
				return outcome
			}
			if !strings.EqualFold(target.Status, StatusActive) {
				outcome.Status = "failed"
				outcome.Message = "迁移目标分组必须是启用状态"
				return outcome
			}
		}

		if dryRun {
			outcome.Status = "applied"
			outcome.LocalID = &group.ID
			outcome.Message = fmt.Sprintf("演练：将删除分组「%s」（绑定 key %d、订阅 %d、近 %d 天请求 %d）",
				group.Name, impact.APIKeyCount, impact.SubscriptionCount, upstreamSyncUsageWindowDays, impact.RequestsLast30d)
			if target != nil {
				outcome.Message += "，并把绑定迁移到「" + target.Name + "」"
			}
			return outcome
		}

		migratedKeys, migratedSubs, skippedSubs := int64(0), int64(0), int64(0)
		if target != nil {
			var err error
			migratedKeys, migratedSubs, skippedSubs, err = s.migrateGroupBindings(ctx, group.ID, target.ID)
			if err != nil {
				outcome.Status = "failed"
				outcome.Message = "迁移绑定失败：" + err.Error()
				return outcome
			}
			if skippedSubs > 0 {
				// 这些订阅的用户在目标分组已有订阅，无法迁移；继续删除会连带删掉它们。
				outcome.Status = "failed"
				outcome.Message = fmt.Sprintf(
					"已迁移 %d 个 key 与 %d 个订阅，但有 %d 个订阅因用户在目标分组已有订阅而无法迁移；为避免连带删除，已中止删除，请人工处理",
					migratedKeys, migratedSubs, skippedSubs)
				return outcome
			}
		}

		if err := s.admin.DeleteGroup(ctx, group.ID); err != nil {
			outcome.Status = "failed"
			outcome.Message = err.Error()
			return outcome
		}
		delete(state.Groups, upstreamSyncLinkKey(cfg.ID, decision.UpstreamGroupID))
		outcome.Status = "applied"
		outcome.LocalID = &group.ID
		outcome.Message = "已删除分组「" + group.Name + "」"
		if target != nil {
			outcome.Message += fmt.Sprintf("，并把 %d 个 key 与 %d 个订阅迁移到「%s」", migratedKeys, migratedSubs, target.Name)
		}
		return outcome

	case "create":
		if bundle == nil {
			outcome.Status = "failed"
			outcome.Message = "上游不存在该分组"
			return outcome
		}
		if !upstreamSyncPlatformSupported(bundle.Group.Platform) {
			outcome.Status = "failed"
			outcome.Message = "本地尚未适配该分组的平台（" + upstreamSyncPlatformLabel(bundle.Group.Platform) + "），已拒绝写入"
			return outcome
		}
		name := strings.TrimSpace(decision.Name)
		if name == "" {
			outcome.Status = "failed"
			outcome.Message = "新建分组必须填写名称"
			return outcome
		}
		if !decision.ConfirmText {
			outcome.Status = "failed"
			outcome.Message = "请先在弹窗中确认分组名称与描述"
			return outcome
		}
		if leaks := detectUpstreamSyncLeaks(name+" "+decision.Description, cfg.BaseURL); len(leaks) > 0 {
			outcome.Status = "failed"
			outcome.Message = "名称或描述包含不可对外的信息：" + strings.Join(leaks, "、")
			return outcome
		}
		// 多上游并存时靠前缀区分来源，新建分组名必须带前缀。
		if !upstreamSyncNameHasPrefix(name, cfg.Prefix) {
			outcome.Status = "failed"
			outcome.Message = "新建分组名必须带上游前缀，例如「" + upstreamSyncPrefixedName(cfg.Prefix, bundle.Group.Name) + "」"
			return outcome
		}
		// 本地重名必须人工改名：自动加后缀会把来源信息暴露给用户。
		if dup := findLocalGroupByName(local, name); dup != nil {
			outcome.Status = "failed"
			outcome.Message = fmt.Sprintf("本地已存在同名分组「%s」（ID %d），请改名后再同步", dup.Name, dup.ID)
			return outcome
		}
		targetRate := upstreamSyncTargetRate(cfg, bundle.Group)
		if dryRun {
			outcome.Status = "applied"
			outcome.Message = fmt.Sprintf("演练：将新建分组「%s」（倍率 %.4f，%d 个模型）", name, targetRate, len(bundle.Models))
			return outcome
		}

		input := buildCreateGroupInput(bundle, name, decision.Description, targetRate, upstreamSyncEffectiveMarkup(cfg, bundle.Group.Platform), decision.IsExclusive)
		group, err := s.admin.CreateGroup(ctx, input)
		if err != nil {
			outcome.Status = "failed"
			outcome.Message = err.Error()
			return outcome
		}

		channel, err := s.syncChannel(ctx, cfg, group, bundle, name, decision.Description, nil, true, true)
		if err != nil {
			outcome.Status = "failed"
			outcome.LocalID = &group.ID
			outcome.Message = "分组已创建，但渠道写入失败：" + err.Error()
			return outcome
		}

		state.Groups[upstreamSyncLinkKey(cfg.ID, bundle.Group.ID)] = &UpstreamSyncGroupLink{
			UpstreamID:       cfg.ID,
			UpstreamGroupID:  bundle.Group.ID,
			LocalGroupID:     group.ID,
			LocalChannelID:   channel.ID,
			UpstreamName:     bundle.Group.Name,
			LastUpstreamRate: bundle.Group.RateMultiplier,
			LastMarkup:       upstreamSyncEffectiveMarkup(cfg, bundle.Group.Platform),
			ModelCount:       len(bundle.Models),
			UpdatedAt:        time.Now(),
		}
		outcome.Status = "applied"
		outcome.LocalID = &group.ID
		outcome.Message = fmt.Sprintf("已新建分组「%s」与渠道「%s」", group.Name, channel.Name)
		outcome.Message += upstreamSyncSkippedPricingSuffix(bundle)
		return outcome

	case "update":
		if bundle == nil {
			outcome.Status = "failed"
			outcome.Message = "上游不存在该分组"
			return outcome
		}
		if !upstreamSyncPlatformSupported(bundle.Group.Platform) {
			outcome.Status = "failed"
			outcome.Message = "本地尚未适配该分组的平台（" + upstreamSyncPlatformLabel(bundle.Group.Platform) + "），已拒绝写入"
			return outcome
		}
		if decision.LocalGroupID == nil {
			outcome.Status = "failed"
			outcome.Message = "请选择要更新的本地分组"
			return outcome
		}
		group := local.groupByID[*decision.LocalGroupID]
		if group == nil {
			outcome.Status = "failed"
			outcome.Message = "本地分组不存在"
			return outcome
		}
		targetRate := upstreamSyncTargetRate(cfg, bundle.Group)

		// 把专属分组改成公开会让受限内容出现在模型广场，必须在弹窗里显式确认，
		// 不能因为上游的 is_exclusive 为 false 就被静默放开。
		if decision.IsExclusive != nil && group.IsExclusive && !*decision.IsExclusive && !decision.ConfirmText {
			outcome.Status = "failed"
			outcome.Message = "该分组当前为专属分组，改为公开前必须先在弹窗中确认名称与描述"
			return outcome
		}

		name, operatorEdited := resolveMappedGroupUpdateName(cfg, group.Name, bundle.Group.Name, decision)
		description := group.Description
		nameNote := ""
		if decision.ConfirmText {
			description = decision.Description
		}
		if strings.TrimSpace(name) != strings.TrimSpace(group.Name) {
			if dup := findLocalGroupByName(local, name); dup != nil && dup.ID != group.ID {
				if operatorEdited {
					outcome.Status = "failed"
					outcome.Message = fmt.Sprintf("本地已存在同名分组「%s」（ID %d），请改名后再同步", dup.Name, dup.ID)
					return outcome
				}
				name = group.Name
				nameNote = "本地已有同名分组，已保留原名"
			}
		}
		if leaks := detectUpstreamSyncLeaks(name+" "+description, cfg.BaseURL); len(leaks) > 0 {
			outcome.Status = "failed"
			outcome.Message = "名称或描述包含不可对外的信息：" + strings.Join(leaks, "、")
			return outcome
		}

		if dryRun {
			outcome.Status = "applied"
			outcome.LocalID = &group.ID
			outcome.Message = fmt.Sprintf("演练：将更新分组「%s」（倍率 %.4f → %.4f）", group.Name, group.RateMultiplier, targetRate)
			if strings.TrimSpace(name) != strings.TrimSpace(group.Name) {
				outcome.Message += fmt.Sprintf("，名称改为「%s」", name)
			}
			if nameNote != "" {
				outcome.Message += "（" + nameNote + "）"
			}
			return outcome
		}

		updateInput := buildUpdateGroupInput(bundle, group, targetRate, name, description, upstreamSyncEffectiveMarkup(cfg, bundle.Group.Platform), decision)
		updated, err := s.admin.UpdateGroup(ctx, group.ID, updateInput)
		if err != nil {
			outcome.Status = "failed"
			outcome.Message = err.Error()
			return outcome
		}

		existingChannel := local.channelByGroup[group.ID]
		channel := existingChannel
		if decision.SyncModels || decision.SyncPricing || existingChannel == nil {
			channel, err = s.syncChannel(ctx, cfg, updated, bundle, name, description, existingChannel, decision.SyncModels, decision.SyncPricing)
			if err != nil {
				outcome.Status = "failed"
				outcome.LocalID = &group.ID
				outcome.Message = "分组已更新，但渠道写入失败：" + err.Error()
				return outcome
			}
		}

		linkKey := upstreamSyncLinkKey(cfg.ID, bundle.Group.ID)
		link := state.Groups[linkKey]
		if link == nil {
			link = &UpstreamSyncGroupLink{UpstreamID: cfg.ID, UpstreamGroupID: bundle.Group.ID}
			state.Groups[linkKey] = link
		}
		link.UpstreamID = cfg.ID
		link.LocalGroupID = updated.ID
		if channel != nil {
			link.LocalChannelID = channel.ID
		}
		link.UpstreamName = bundle.Group.Name
		link.LastUpstreamRate = bundle.Group.RateMultiplier
		link.LastMarkup = upstreamSyncEffectiveMarkup(cfg, bundle.Group.Platform)
		link.ModelCount = len(bundle.Models)
		link.MissingCount = 0
		link.MissingSince = time.Time{}
		link.UpdatedAt = time.Now()

		if strings.TrimSpace(name) != strings.TrimSpace(group.Name) {
			if ch := local.channelByGroup[group.ID]; ch != nil && strings.TrimSpace(ch.Name) == strings.TrimSpace(group.Name) && s.channelSvc != nil {
				if _, err := s.channelSvc.Update(ctx, ch.ID, &UpdateChannelInput{Name: name}); err != nil {
					if nameNote != "" {
						nameNote += "；"
					}
					nameNote += "分组已改名，渠道改名失败：" + err.Error()
				}
			}
		}

		outcome.Status = "applied"
		outcome.LocalID = &updated.ID
		outcome.Message = "已更新分组「" + updated.Name + "」"
		if nameNote != "" {
			outcome.Message += "（" + nameNote + "）"
		}
		outcome.Message += upstreamSyncSkippedPricingSuffix(bundle)
		return outcome

	default:
		outcome.Status = "failed"
		outcome.Message = "未知操作：" + decision.Action
		return outcome
	}
}

func buildCreateGroupInput(
	bundle *upstreamSyncBundle,
	name, description string,
	targetRate float64,
	markup float64,
	isExclusive *bool,
) *CreateGroupInput {
	exclusive := false
	if isExclusive != nil {
		exclusive = *isExclusive
	}
	input := &CreateGroupInput{
		Name:                      name,
		Description:               description,
		Platform:                  bundle.Group.Platform,
		RateMultiplier:            targetRate,
		IsExclusive:               exclusive,
		SubscriptionType:          SubscriptionTypeStandard,
		LongContextPricingEnabled: bundle.Group.LongContextPricingEnabled,
		AllowImageGeneration:      bundle.Group.AllowImageGeneration,
		AllowBatchImageGeneration: bundle.Group.AllowBatchImageGeneration,
		ImageCountBilling:         bundle.Group.ImageCountBilling,
		// 图片/视频若在上游使用独立倍率，本地必须同样独立并乘上加价倍率，
		// 否则图片请求会绕过加价导致亏本。
		ImageRateIndependent: bundle.Group.ImageRateIndependent,
		ImageRateMultiplier:  scaledIndependentRate(bundle.Group.ImageRateIndependent, bundle.Group.ImageRateMultiplier, markup),
		VideoRateIndependent: bundle.Group.VideoRateIndependent,
		VideoRateMultiplier:  scaledIndependentRate(bundle.Group.VideoRateIndependent, bundle.Group.VideoRateMultiplier, markup),
	}
	return input
}

func buildUpdateGroupInput(
	bundle *upstreamSyncBundle,
	group *Group,
	targetRate float64,
	name, description string,
	markup float64,
	decision UpstreamSyncGroupDecision,
) *UpdateGroupInput {
	desc := description
	input := &UpdateGroupInput{
		Name:                      name,
		Description:               &desc,
		RateMultiplier:            &targetRate,
		LongContextPricingEnabled: &bundle.Group.LongContextPricingEnabled,
		AllowImageGeneration:      &bundle.Group.AllowImageGeneration,
		AllowBatchImageGeneration: &bundle.Group.AllowBatchImageGeneration,
		ImageCountBilling:         &bundle.Group.ImageCountBilling,
	}
	imageIndependent := bundle.Group.ImageRateIndependent
	videoIndependent := bundle.Group.VideoRateIndependent
	input.ImageRateIndependent = &imageIndependent
	input.ImageRateMultiplier = scaledIndependentRate(imageIndependent, bundle.Group.ImageRateMultiplier, markup)
	input.VideoRateIndependent = &videoIndependent
	input.VideoRateMultiplier = scaledIndependentRate(videoIndependent, bundle.Group.VideoRateMultiplier, markup)
	if decision.IsExclusive != nil {
		exclusive := *decision.IsExclusive
		input.IsExclusive = &exclusive
	}
	if bundle.Group.Platform != "" && !strings.EqualFold(group.Platform, bundle.Group.Platform) {
		input.Platform = bundle.Group.Platform
	}
	return input
}

// scaledIndependentRate 计算独立倍率：开启独立时必须乘加价倍率，否则会亏本。
func scaledIndependentRate(independent bool, upstreamRate, markup float64) *float64 {
	if !independent {
		return nil
	}
	if upstreamRate <= 0 {
		upstreamRate = 1
	}
	if markup <= 0 {
		markup = UpstreamSyncDefaultMarkup
	}
	scaled := roundRate(upstreamRate * markup)
	return &scaled
}

// syncChannel 写入或更新分组绑定的渠道定价（基准价 1:1 复制 + 限制模型）。
func (s *UpstreamSyncService) syncChannel(
	ctx context.Context,
	cfg *UpstreamSyncConfig,
	group *Group,
	bundle *upstreamSyncBundle,
	name, description string,
	existing *Channel,
	syncModels, syncPricing bool,
) (*Channel, error) {
	upstreamPricing := make([]ChannelModelPricing, 0, len(bundle.Models))
	for _, m := range bundle.Models {
		// 定价缺失的模型不写入渠道：0 价等于免费送，必须等人工补价。
		if !upstreamSyncPricingUsable(m.Pricing) {
			continue
		}
		upstreamPricing = append(upstreamPricing, upstreamSyncStoredPricing(cfg, m, bundle.Group.Platform))
	}

	desired := upstreamPricing
	if existing != nil && !syncModels {
		// 只同步定价时保留本地独有模型，避免误删。
		upstreamByModel := map[string]ChannelModelPricing{}
		for _, p := range upstreamPricing {
			for _, model := range p.Models {
				upstreamByModel[strings.ToLower(model)] = p
			}
		}
		desired = make([]ChannelModelPricing, 0, len(existing.ModelPricing))
		for _, p := range existing.ModelPricing {
			replaced := false
			for _, model := range p.Models {
				if up, ok := upstreamByModel[strings.ToLower(model)]; ok {
					desired = append(desired, up)
					replaced = true
					break
				}
			}
			if !replaced {
				desired = append(desired, p)
			}
		}
		if !syncPricing {
			desired = existing.ModelPricing
		}
	}

	mapping := buildIdentityMapping(desired)
	restrict := true

	if existing == nil {
		channelName, err := s.uniqueChannelName(ctx, name)
		if err != nil {
			return nil, err
		}
		created, err := s.channelSvc.Create(ctx, &CreateChannelInput{
			Name:           channelName,
			Description:    description,
			GroupIDs:       []int64{group.ID},
			ModelPricing:   desired,
			ModelMapping:   mapping,
			RestrictModels: restrict,
		})
		if err != nil {
			return nil, err
		}
		return created, nil
	}

	pricing := desired
	updated, err := s.channelSvc.Update(ctx, existing.ID, &UpdateChannelInput{
		Description:    &description,
		GroupIDs:       &[]int64{group.ID},
		ModelPricing:   &pricing,
		ModelMapping:   mapping,
		RestrictModels: &restrict,
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// uniqueChannelName 保证渠道名不与现有渠道冲突（渠道名对客户可见）。
func (s *UpstreamSyncService) uniqueChannelName(ctx context.Context, name string) (string, error) {
	base := strings.TrimSpace(name)
	if base == "" {
		base = "同步渠道"
	}
	candidate := base
	for i := 2; i <= 20; i++ {
		exists, err := s.channelRepo.ExistsByName(ctx, candidate)
		if err != nil {
			return "", fmt.Errorf("check channel name: %w", err)
		}
		if !exists {
			return candidate, nil
		}
		candidate = fmt.Sprintf("%s %d", base, i)
	}
	return "", infraerrors.BadRequest("UPSTREAM_SYNC_CHANNEL_NAME_TAKEN", "渠道名称已存在，请修改分组名称后重试")
}

// normalizeUpstreamPricing 把上游广场定价转换成可写入本地渠道的定价条目。
func normalizeUpstreamPricing(model UpstreamSyncPlazaModel, groupPlatform string) ChannelModelPricing {
	pricing := *model.Pricing
	pricing.ID = 0
	pricing.ChannelID = 0
	pricing.CreatedAt = time.Time{}
	pricing.UpdatedAt = time.Time{}
	pricing.Models = []string{model.Name}
	platform := strings.TrimSpace(model.Platform)
	if platform == "" {
		platform = groupPlatform
	}
	pricing.Platform = platform
	for i := range pricing.Intervals {
		pricing.Intervals[i].ID = 0
		pricing.Intervals[i].PricingID = 0
		pricing.Intervals[i].CreatedAt = time.Time{}
		pricing.Intervals[i].UpdatedAt = time.Time{}
		pricing.Intervals[i].SortOrder = i
	}
	return pricing
}

func buildIdentityMapping(pricing []ChannelModelPricing) map[string]map[string]string {
	mapping := map[string]map[string]string{}
	for _, p := range pricing {
		platform := strings.TrimSpace(p.Platform)
		if platform == "" {
			platform = PlatformOpenAI
		}
		if mapping[platform] == nil {
			mapping[platform] = map[string]string{}
		}
		for _, model := range p.Models {
			mapping[platform][model] = model
		}
	}
	return mapping
}

func (s *UpstreamSyncService) applyAccountDecision(
	ctx context.Context,
	decision UpstreamSyncAccountDecision,
	up *upstreamSyncUpstream,
	local *upstreamSyncLocal,
	state *UpstreamSyncState,
	cfg *UpstreamSyncConfig,
	dryRun bool,
) UpstreamSyncApplyOutcome {
	id := "account:" + strconv.FormatInt(decision.UpstreamKeyID, 10)
	outcome := UpstreamSyncApplyOutcome{ID: id, Action: decision.Action}

	var key *UpstreamSyncKey
	for i := range up.Keys {
		if up.Keys[i].ID == decision.UpstreamKeyID {
			key = &up.Keys[i]
			break
		}
	}

	action := strings.ToLower(strings.TrimSpace(decision.Action))
	linkKey := upstreamSyncLinkKey(cfg.ID, decision.UpstreamKeyID)

	// 上游已删除的 key 只允许 delete / disable / skip：凭据已经不存在，不能再创建或更新。
	if key == nil && action != "delete" && action != "disable" && action != "skip" && action != "" {
		outcome.Status = "failed"
		outcome.Message = "上游不存在该 key"
		return outcome
	}

	// 目标分组：取上游分组对应的本地分组。
	var groupID int64
	if key != nil {
		if link := state.Groups[upstreamSyncLinkKey(cfg.ID, key.GroupID)]; link != nil {
			groupID = link.LocalGroupID
		}
	}

	switch action {
	case "", "skip":
		outcome.Status = "skipped"
		outcome.Message = "已跳过"
		return outcome

	case "disable":
		localID := decision.LocalAccountID
		if localID == nil {
			if link := state.Accounts[linkKey]; link != nil {
				localID = &link.LocalAccountID
			}
		}
		if localID == nil {
			outcome.Status = "failed"
			outcome.Message = "缺少本地账号 ID"
			return outcome
		}
		account := local.accountByID[*localID]
		if account == nil {
			outcome.Status = "failed"
			outcome.Message = "本地账号不存在"
			return outcome
		}
		if dryRun {
			outcome.Status = "applied"
			outcome.LocalID = &account.ID
			outcome.Message = "演练：将停用账号「" + account.Name + "」"
			return outcome
		}
		if _, err := s.admin.SetAccountSchedulable(ctx, account.ID, false); err != nil {
			outcome.Status = "failed"
			outcome.Message = err.Error()
			return outcome
		}
		outcome.Status = "applied"
		outcome.LocalID = &account.ID
		outcome.Message = "已停用账号「" + account.Name + "」"
		return outcome

	case "delete":
		localID := decision.LocalAccountID
		if localID == nil {
			if link := state.Accounts[linkKey]; link != nil {
				localID = &link.LocalAccountID
			}
		}
		if localID == nil {
			outcome.Status = "failed"
			outcome.Message = "缺少本地账号 ID"
			return outcome
		}
		account := local.accountByID[*localID]
		if account == nil {
			outcome.Status = "failed"
			outcome.Message = "本地账号不存在"
			return outcome
		}
		if dryRun {
			outcome.Status = "applied"
			outcome.LocalID = &account.ID
			outcome.Message = "演练：将软删账号「" + account.Name + "」（保留用量与账单历史）"
			return outcome
		}

		// 只软删：usage_logs.account_id 是 ON DELETE CASCADE，硬删会清空账单历史。
		// 先在 extra 里记下来源与删除时间，方便误删后人工恢复。
		if err := s.admin.UpdateAccountExtra(ctx, account.ID, map[string]any{
			UpstreamSyncAccountUpstreamIDExtraKey: cfg.ID,
			UpstreamSyncAccountDeletedAtExtraKey:  time.Now().Format(time.RFC3339),
		}); err != nil {
			outcome.Message = "记录删除来源失败（不影响删除）：" + err.Error()
		}
		if err := s.admin.DeleteAccount(ctx, account.ID); err != nil {
			outcome.Status = "failed"
			outcome.Message = err.Error()
			return outcome
		}
		delete(state.Accounts, linkKey)
		outcome.Status = "applied"
		outcome.LocalID = &account.ID
		if outcome.Message == "" {
			outcome.Message = "已软删账号「" + account.Name + "」（用量与账单历史保留）"
		}
		return outcome

	case "create":
		if groupID <= 0 {
			outcome.Status = "failed"
			outcome.Message = "对应上游分组尚未绑定本地分组，请先同步分组"
			return outcome
		}
		platform := resolveUpstreamSyncAccountPlatform(local, up, key.GroupID, groupID)
		// 既要看解析出的账号平台，也要看上游分组当前平台：上游把分组平台改成
		// 本地未适配的平台后，不能因为本地旧分组还是 openai 就继续建账号。
		if bundle := up.byID[key.GroupID]; bundle != nil && !upstreamSyncPlatformSupported(bundle.Group.Platform) {
			outcome.Status = "failed"
			outcome.Message = "上游分组平台（" + upstreamSyncPlatformLabel(bundle.Group.Platform) + "）本地尚未适配，已拒绝创建账号"
			return outcome
		}
		if !upstreamSyncPlatformSupported(platform) {
			outcome.Status = "failed"
			outcome.Message = "本地尚未适配该账号的平台（" + upstreamSyncPlatformLabel(platform) + "），已拒绝创建"
			return outcome
		}
		customerName, sourceLabel := upstreamSyncAccountNames(cfg, *key, platform)
		if dryRun {
			outcome.Status = "applied"
			outcome.Message = fmt.Sprintf("演练：将新建账号「%s」并绑定分组 %d", customerName, groupID)
			return outcome
		}

		probe := true
		groupSync := true
		name := customerName
		creds := map[string]any{
			"api_key": key.Key,
			// 上游站点前置 Cloudflare，无 User-Agent 的请求会被 error code 1010 拦截；
			// api_key 账号不走 Claude Code 指纹分支，不会自动补 UA，必须显式覆写。
			"header_override_enabled": true,
			"header_overrides":        map[string]any{"user-agent": upstreamSyncAccountUserAgent(platform)},
		}
		creds, _, endpointOK := applyUpstreamSyncEndpoint(creds, cfg.BaseURL, platform)
		if !endpointOK {
			outcome.Status = "failed"
			outcome.Message = "无法为平台 " + upstreamSyncPlatformLabel(platform) + " 生成上游地址"
			return outcome
		}
		extra := map[string]any{
			UpstreamSyncAccountKeyIDExtraKey:      key.ID,
			UpstreamSyncAccountUpstreamIDExtraKey: cfg.ID,
		}
		if sourceLabel != "" {
			extra[UpstreamSyncAccountSourceLabelExtraKey] = sourceLabel
		}
		account, err := s.admin.CreateAccount(ctx, &CreateAccountInput{
			Name:                  name,
			Platform:              platform,
			Type:                  AccountTypeAPIKey,
			Credentials:           creds,
			Extra:                 extra,
			GroupIDs:              []int64{groupID},
			Concurrency:           10,
			Priority:              50,
			ProbeEnabled:          &probe,
			GroupSyncEnabled:      &groupSync,
			SkipDefaultGroupBind:  true,
			SkipMixedChannelCheck: true,
		})
		if err != nil {
			outcome.Status = "failed"
			outcome.Message = err.Error()
			return outcome
		}
		state.Accounts[linkKey] = &UpstreamSyncAccountLink{
			UpstreamID:      cfg.ID,
			UpstreamKeyID:   key.ID,
			LocalAccountID:  account.ID,
			UpstreamGroupID: key.GroupID,
			KeyFingerprint:  upstreamSyncKeyFingerprint(key.Key),
			UpdatedAt:       time.Now(),
		}
		outcome.Status = "applied"
		outcome.LocalID = &account.ID
		outcome.Message = "已新建账号「" + account.Name + "」"
		return outcome

	case "update":
		localID := decision.LocalAccountID
		if localID == nil {
			if link := state.Accounts[linkKey]; link != nil {
				localID = &link.LocalAccountID
			}
		}
		if localID == nil {
			outcome.Status = "failed"
			outcome.Message = "缺少本地账号 ID"
			return outcome
		}
		account := local.accountByID[*localID]
		if account == nil {
			outcome.Status = "failed"
			outcome.Message = "本地账号不存在"
			return outcome
		}
		if dryRun {
			outcome.Status = "applied"
			outcome.LocalID = &account.ID
			outcome.Message = "演练：将更新账号「" + account.Name + "」"
			return outcome
		}

		input := &UpdateAccountInput{}
		if groupID > 0 && !containsInt64(account.GroupIDs, groupID) {
			groupIDs := []int64{groupID}
			input.GroupIDs = &groupIDs
		}
		if upstreamSyncEndpointDrift(account.Credentials, cfg.BaseURL, account.Platform) {
			if creds, ok := upstreamSyncCredentialsWithEndpoint(account.Credentials, cfg.BaseURL, account.Platform); ok {
				input.Credentials = creds
			}
		}
		if upstreamSyncKeyRotated(state.Accounts[linkKey], key.Key) {
			if len(input.Credentials) == 0 {
				if creds, ok := upstreamSyncCredentialsWithEndpoint(account.Credentials, cfg.BaseURL, account.Platform); ok {
					input.Credentials = creds
				} else {
					input.Credentials = copyNonSensitiveCredentials(account.Credentials)
				}
			}
			input.Credentials["api_key"] = key.Key
		}
		if input.Name == "" && input.GroupIDs == nil && len(input.Credentials) == 0 {
			s.rememberAccountSourceLabel(ctx, account, key.Name)
			outcome.Status = "skipped"
			outcome.LocalID = &account.ID
			outcome.Message = "无需更新"
			return outcome
		}
		updated, err := s.admin.UpdateAccount(ctx, account.ID, input)
		if err != nil {
			outcome.Status = "failed"
			outcome.Message = err.Error()
			return outcome
		}
		state.Accounts[linkKey] = &UpstreamSyncAccountLink{
			UpstreamID:      cfg.ID,
			UpstreamKeyID:   key.ID,
			LocalAccountID:  updated.ID,
			UpstreamGroupID: key.GroupID,
			KeyFingerprint:  upstreamSyncKeyFingerprint(key.Key),
			UpdatedAt:       time.Now(),
		}
		s.rememberAccountSourceLabel(ctx, updated, key.Name)
		outcome.Status = "applied"
		outcome.LocalID = &updated.ID
		outcome.Message = "已更新账号「" + updated.Name + "」"
		return outcome

	default:
		outcome.Status = "failed"
		outcome.Message = "未知操作：" + decision.Action
		return outcome
	}
}

// --- 工具函数 ---

// findLocalGroupByName 按名称（大小写不敏感）查找本地分组，用于新建分组时的重名检测。
func findLocalGroupByName(local *upstreamSyncLocal, name string) *Group {
	if local == nil {
		return nil
	}
	target := strings.ToLower(strings.TrimSpace(name))
	if target == "" {
		return nil
	}
	for i := range local.groups {
		if strings.ToLower(strings.TrimSpace(local.groups[i].Name)) == target {
			return &local.groups[i]
		}
	}
	return nil
}

// resolveUpstreamSyncAccountPlatform 决定新建账号的平台。
//
// 优先用本地分组；本次请求刚新建的分组不在 local 快照里，此时回退到上游分组平台，
// 避免 anthropic 分组的账号被写成 openai（会拼出错误的转发路径）。
func resolveUpstreamSyncAccountPlatform(
	local *upstreamSyncLocal,
	up *upstreamSyncUpstream,
	upstreamGroupID, localGroupID int64,
) string {
	if local != nil {
		if group := local.groupByID[localGroupID]; group != nil && group.Platform != "" {
			return group.Platform
		}
	}
	if up != nil {
		if bundle := up.byID[upstreamGroupID]; bundle != nil && bundle.Group.Platform != "" {
			return bundle.Group.Platform
		}
	}
	return PlatformOpenAI
}

// upstreamSyncLeakKeywords 不允许出现在用户可见文案中的词。
var upstreamSyncLeakKeywords = []string{"上游", "倍率", "成本", "进货", "批发", "进价"}

// detectUpstreamSyncLeaks 检查用户可见文案是否泄露上游信息。
func detectUpstreamSyncLeaks(text, baseURL string) []string {
	lower := strings.ToLower(text)
	hits := make([]string, 0, 4)
	if host := upstreamSyncHost(baseURL); host != "" && strings.Contains(lower, host) {
		hits = append(hits, host)
	}
	for _, kw := range upstreamSyncLeakKeywords {
		if strings.Contains(lower, strings.ToLower(kw)) {
			hits = append(hits, kw)
		}
	}
	return hits
}

func upstreamSyncKeyFingerprint(key string) string {
	if key == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])[:12]
}

func roundRate(v float64) float64 {
	return math.Round(v*1e6) / 1e6
}

func almostEqual(a, b float64) bool {
	return math.Abs(a-b) < 1e-9
}

func priceEqual(a, b *float64) bool {
	switch {
	case a == nil && b == nil:
		return true
	case a == nil || b == nil:
		return false
	default:
		return almostEqual(*a, *b)
	}
}

func intPtrEqual(a, b *int) bool {
	switch {
	case a == nil && b == nil:
		return true
	case a == nil || b == nil:
		return false
	default:
		return *a == *b
	}
}

func intervalSummary(iv PricingInterval) map[string]any {
	return map[string]any{
		"min_tokens":        iv.MinTokens,
		"max_tokens":        iv.MaxTokens,
		"input_price":       iv.InputPrice,
		"output_price":      iv.OutputPrice,
		"cache_write_price": iv.CacheWritePrice,
		"cache_read_price":  iv.CacheReadPrice,
		"per_request_price": iv.PerRequestPrice,
	}
}

func upstreamSyncToInt64(raw any) int64 {
	switch v := raw.(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	case json.Number:
		n, err := v.Int64()
		if err != nil {
			return 0
		}
		return n
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil {
			return 0
		}
		return n
	default:
		return 0
	}
}

func upstreamSyncKeyPlatform(key UpstreamSyncKey) string {
	if key.Group == nil {
		return ""
	}
	return key.Group.Platform
}

func accountSourceLabel(account *Account) string {
	if account == nil || account.Extra == nil {
		return ""
	}
	label, _ := account.Extra[UpstreamSyncAccountSourceLabelExtraKey].(string)
	return strings.TrimSpace(label)
}

func (s *UpstreamSyncService) rememberAccountSourceLabel(ctx context.Context, account *Account, source string) {
	source = strings.TrimSpace(source)
	if s == nil || s.admin == nil || account == nil || source == "" || accountSourceLabel(account) == source {
		return
	}
	_ = s.admin.UpdateAccountExtra(ctx, account.ID, map[string]any{
		UpstreamSyncAccountSourceLabelExtraKey: source,
	})
}

func upstreamSyncTextHasURL(text string) bool {
	lower := strings.ToLower(text)
	return strings.Contains(lower, "://") || strings.Contains(lower, "www.")
}

// upstreamSyncAccountNames 分开管理员来源标记和用户可见名称。
// 用户可见名称只带前缀和平台，不带站点地址、成本或加价算法。
func upstreamSyncAccountNames(cfg *UpstreamSyncConfig, key UpstreamSyncKey, platform string) (string, string) {
	source := strings.TrimSpace(key.Name)
	baseURL := ""
	prefix := ""
	if cfg != nil {
		baseURL = cfg.BaseURL
		prefix = cfg.Prefix
	}
	neutral := strings.TrimSpace(platform)
	if neutral == "" {
		neutral = "通道"
	}
	visible := source
	if visible == "" || len(detectUpstreamSyncLeaks(visible, baseURL)) > 0 || upstreamSyncTextHasURL(visible) {
		visible = neutral
	}
	name := upstreamSyncPrefixedName(prefix, visible)
	if len(detectUpstreamSyncLeaks(name, baseURL)) > 0 || upstreamSyncTextHasURL(name) {
		name = upstreamSyncPrefixedName(prefix, neutral)
	}
	id := strconv.FormatInt(key.ID, 10)
	if id != "0" && !strings.Contains(name, "#"+id) {
		name = name + " #" + id
	}
	return name, source
}

// upstreamSyncGroupNameScore 比较分组名，忽略已有的 [前缀]。
func upstreamSyncGroupNameScore(localName, upstreamName string) float64 {
	score := nameSimilarity(localName, upstreamName)
	stripped := nameSimilarity(upstreamSyncStripBracketPrefix(localName), upstreamName)
	if stripped > score {
		return stripped
	}
	return score
}

func upstreamSyncStripBracketPrefix(name string) string {
	name = strings.TrimSpace(name)
	if !strings.HasPrefix(name, "[") {
		return name
	}
	end := strings.Index(name, "]")
	if end <= 1 {
		return name
	}
	return strings.TrimSpace(name[end+1:])
}

func groupAccountBaseMatches(local *upstreamSyncLocal, groupID int64, siteURL string) bool {
	if local == nil || strings.TrimSpace(siteURL) == "" {
		return false
	}
	for i := range local.accounts {
		account := &local.accounts[i]
		if !containsInt64(account.GroupIDs, groupID) {
			continue
		}
		if upstreamSyncAccountBaseMatches(account, siteURL) {
			return true
		}
	}
	return false
}

func upstreamSyncAccountBaseMatches(account *Account, siteURL string) bool {
	if account == nil {
		return false
	}
	base := credentialString(account.Credentials, "base_url")
	root := strings.TrimRight(strings.ToLower(upstreamSyncSiteRoot(siteURL)), "/")
	got := strings.TrimRight(strings.ToLower(upstreamSyncSiteRoot(base)), "/")
	if root == "" || got == "" {
		return false
	}
	return got == root
}

// upstreamSyncPickClaim 选出唯一的高置信本地分组。两个候选太接近时不自动绑定。
func upstreamSyncPickClaim(candidates []UpstreamSyncCandidate) (UpstreamSyncCandidate, bool) {
	if len(candidates) == 0 || !candidates[0].HighConfidence {
		return UpstreamSyncCandidate{}, false
	}
	if len(candidates) > 1 && candidates[1].HighConfidence && candidates[0].Score-candidates[1].Score < 0.15 {
		return UpstreamSyncCandidate{}, false
	}
	return candidates[0], true
}

func claimAccountByBase(local *upstreamSyncLocal, cfg *UpstreamSyncConfig, groupID int64, key UpstreamSyncKey, claimed map[int64]bool) *Account {
	if local == nil || cfg == nil || groupID <= 0 {
		return nil
	}
	var found *Account
	for i := range local.accounts {
		account := &local.accounts[i]
		if claimed[account.ID] || !containsInt64(account.GroupIDs, groupID) {
			continue
		}
		if !upstreamSyncAccountBaseMatches(account, cfg.BaseURL) {
			continue
		}
		if account.Extra != nil {
			if id := upstreamSyncToInt64(account.Extra[UpstreamSyncAccountKeyIDExtraKey]); id > 0 && id != key.ID {
				continue
			}
		}
		if found != nil {
			return nil
		}
		found = account
	}
	return found
}

func nameSimilarity(a, b string) float64 {
	na := normalizeNameForMatch(a)
	nb := normalizeNameForMatch(b)
	if na == "" || nb == "" {
		return 0
	}
	if na == nb {
		return 1
	}
	if strings.Contains(na, nb) || strings.Contains(nb, na) {
		return 0.6
	}
	return 0
}

func normalizeNameForMatch(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	replacer := strings.NewReplacer("【", "", "】", "", "-", "", "_", "", " ", "", "　", "")
	return replacer.Replace(s)
}
