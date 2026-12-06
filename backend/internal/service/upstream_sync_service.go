package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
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
	// applyMu 串行化 Apply 写入。
	//
	// 页面上的「同步分组 / 同步账号 / 同步模型 / 同步定价」是各自独立的请求，
	// 并发时每个请求都会先读到同一份旧状态再整份覆盖保存，后保存的那次会把
	// 另一方刚写入的映射清掉（曾导致生产环境分组映射全部丢失）。
	applyMu sync.Mutex
}

// NewUpstreamSyncService 创建上游同步服务。
func NewUpstreamSyncService(
	settings SettingRepository,
	encryptor SecretEncryptor,
	admin AdminService,
	channelSvc *ChannelService,
	channelRepo ChannelRepository,
) *UpstreamSyncService {
	return &UpstreamSyncService{
		settings:    settings,
		encryptor:   encryptor,
		admin:       admin,
		channelSvc:  channelSvc,
		channelRepo: channelRepo,
	}
}

// --- 配置 ---

// GetConfig 返回上游同步配置（不含密码）。
func (s *UpstreamSyncService) GetConfig(ctx context.Context) (*UpstreamSyncConfigView, error) {
	cfg, err := s.loadConfig(ctx)
	if err != nil {
		return nil, err
	}
	return configView(cfg), nil
}

// SaveConfig 保存上游同步配置；密码为空表示保留原密码。
func (s *UpstreamSyncService) SaveConfig(ctx context.Context, input *UpstreamSyncConfigInput) (*UpstreamSyncConfigView, error) {
	if input == nil {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_INVALID_CONFIG", "配置不能为空")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(input.BaseURL), "/")
	if baseURL == "" {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_INVALID_BASE_URL", "请填写上游站点地址")
	}
	if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_INVALID_BASE_URL", "上游站点地址必须以 http:// 或 https:// 开头")
	}
	email := strings.TrimSpace(input.Email)
	if email == "" {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_INVALID_EMAIL", "请填写上游登录邮箱")
	}

	cfg, err := s.loadConfig(ctx)
	if err != nil {
		return nil, err
	}
	cfg.BaseURL = baseURL
	cfg.Email = email

	if input.Markup != nil {
		markup := *input.Markup
		if math.IsNaN(markup) || math.IsInf(markup, 0) || markup < UpstreamSyncMinMarkup || markup > UpstreamSyncMaxMarkup {
			return nil, infraerrors.BadRequest("UPSTREAM_SYNC_INVALID_MARKUP",
				fmt.Sprintf("加价倍率必须在 %.4f ~ %.0f 之间（必须大于 1，否则会亏本）", UpstreamSyncMinMarkup, UpstreamSyncMaxMarkup))
		}
		cfg.Markup = markup
	}
	if cfg.Markup <= 0 {
		cfg.Markup = UpstreamSyncDefaultMarkup
	}

	if password := strings.TrimSpace(input.Password); password != "" {
		if s.encryptor == nil {
			return nil, infraerrors.BadRequest("UPSTREAM_SYNC_ENCRYPTOR_UNAVAILABLE", "加密组件不可用，无法保存密码")
		}
		cipher, err := s.encryptor.Encrypt(password)
		if err != nil {
			return nil, fmt.Errorf("encrypt upstream password: %w", err)
		}
		cfg.PasswordCipher = cipher
	}
	if strings.TrimSpace(cfg.PasswordCipher) == "" {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_PASSWORD_REQUIRED", "请填写上游登录密码")
	}

	cfg.UpdatedAt = time.Now()
	if err := s.saveConfig(ctx, cfg); err != nil {
		return nil, err
	}
	return configView(cfg), nil
}

// TestConnection 验证上游凭据是否可用，并返回 key / 分组数量。
func (s *UpstreamSyncService) TestConnection(ctx context.Context) (*UpstreamSyncTestResult, error) {
	cfg, err := s.loadConfig(ctx)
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

func configView(cfg *UpstreamSyncConfig) *UpstreamSyncConfigView {
	markup := cfg.Markup
	if markup <= 0 {
		markup = UpstreamSyncDefaultMarkup
	}
	return &UpstreamSyncConfigView{
		BaseURL:     cfg.BaseURL,
		Email:       cfg.Email,
		HasPassword: strings.TrimSpace(cfg.PasswordCipher) != "",
		Markup:      markup,
		UpdatedAt:   cfg.UpdatedAt,
	}
}

func (s *UpstreamSyncService) loadConfig(ctx context.Context) (*UpstreamSyncConfig, error) {
	cfg := &UpstreamSyncConfig{Markup: UpstreamSyncDefaultMarkup}
	if s.settings == nil {
		return cfg, nil
	}
	setting, err := s.settings.Get(ctx, UpstreamSyncConfigSettingKey)
	if err != nil {
		// 首次使用还没有这条设置：仓储返回应用层 ErrSettingNotFound（404），
		// ent 的 IsNotFound 判断不到，必须一并视为「空配置」，否则页面首次打开会报错。
		if dbent.IsNotFound(err) || infraerrors.IsNotFound(err) {
			return cfg, nil
		}
		return nil, fmt.Errorf("load upstream sync config: %w", err)
	}
	if setting == nil || strings.TrimSpace(setting.Value) == "" {
		return cfg, nil
	}
	var stored UpstreamSyncConfig
	if err := json.Unmarshal([]byte(setting.Value), &stored); err != nil {
		return nil, fmt.Errorf("parse upstream sync config: %w", err)
	}
	if stored.Markup <= 0 {
		stored.Markup = UpstreamSyncDefaultMarkup
	}
	return &stored, nil
}

func (s *UpstreamSyncService) saveConfig(ctx context.Context, cfg *UpstreamSyncConfig) error {
	if s.settings == nil {
		return infraerrors.BadRequest("UPSTREAM_SYNC_SETTINGS_UNAVAILABLE", "设置存储不可用")
	}
	payload, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("encode upstream sync config: %w", err)
	}
	if err := s.settings.Set(ctx, UpstreamSyncConfigSettingKey, string(payload)); err != nil {
		return fmt.Errorf("save upstream sync config: %w", err)
	}
	return nil
}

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

type upstreamSyncBundle struct {
	Group  UpstreamSyncGroup
	Models []UpstreamSyncPlazaModel
	Keys   []UpstreamSyncKey
}

type upstreamSyncUpstream struct {
	BaseURL string
	User    UpstreamSyncUser
	Keys    []UpstreamSyncKey
	Bundles []*upstreamSyncBundle
	byID    map[int64]*upstreamSyncBundle
}

type upstreamSyncLocal struct {
	groups          []Group
	groupByID       map[int64]*Group
	channels        []Channel
	channelByGroup  map[int64]*Channel
	accounts        []Account
	accountByID     map[int64]*Account
	accountByAPIKey map[string]*Account
	accountByKeyID  map[int64]*Account
}

func (s *UpstreamSyncService) fetchUpstream(ctx context.Context, cfg *UpstreamSyncConfig) (*upstreamSyncUpstream, error) {
	if strings.TrimSpace(cfg.BaseURL) == "" || strings.TrimSpace(cfg.Email) == "" {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_NOT_CONFIGURED", "请先在上游同步页面填写上游地址与账号")
	}
	password, err := s.decryptPassword(cfg)
	if err != nil {
		return nil, err
	}

	client := newUpstreamSyncClient(cfg.BaseURL)
	token, user, err := client.login(ctx, cfg.Email, password)
	if err != nil {
		return nil, err
	}
	keys, err := client.listKeys(ctx, token)
	if err != nil {
		return nil, err
	}
	plaza, err := client.fetchPlaza(ctx, token)
	if err != nil {
		return nil, err
	}

	up := &upstreamSyncUpstream{
		BaseURL: cfg.BaseURL,
		User:    *user,
		Keys:    keys,
		byID:    map[int64]*upstreamSyncBundle{},
	}

	plazaByID := make(map[int64]UpstreamSyncPlazaGroup, len(plaza.Groups))
	for _, g := range plaza.Groups {
		plazaByID[g.ID] = g
	}

	// 只同步「我们持有 key 的上游分组」：广场上其余分组我们无权使用。
	for _, k := range keys {
		groupID := k.GroupID
		if k.Group != nil && k.Group.ID > 0 {
			groupID = k.Group.ID
		}
		if groupID <= 0 {
			continue
		}
		bundle := up.byID[groupID]
		if bundle == nil {
			group := UpstreamSyncGroup{ID: groupID}
			if k.Group != nil {
				group = *k.Group
				group.ID = groupID
			}
			if pg, ok := plazaByID[groupID]; ok {
				if group.Name == "" {
					group.Name = pg.Name
				}
				if group.Description == "" {
					group.Description = pg.Description
				}
				if group.Platform == "" {
					group.Platform = pg.Platform
				}
				if group.RateMultiplier == 0 {
					group.RateMultiplier = pg.RateMultiplier
				}
				if group.SubscriptionType == "" {
					group.SubscriptionType = pg.SubscriptionType
				}
				group.LongContextPricingEnabled = pg.LongContextPricingEnabled
				bundle = &upstreamSyncBundle{Group: group, Models: pg.Models}
			} else {
				bundle = &upstreamSyncBundle{Group: group}
			}
			up.byID[groupID] = bundle
			up.Bundles = append(up.Bundles, bundle)
		}
		bundle.Keys = append(bundle.Keys, k)
	}

	sort.SliceStable(up.Bundles, func(i, j int) bool {
		return up.Bundles[i].Group.ID < up.Bundles[j].Group.ID
	})
	return up, nil
}

func (s *UpstreamSyncService) loadLocal(ctx context.Context) (*upstreamSyncLocal, error) {
	local := &upstreamSyncLocal{
		groupByID:       map[int64]*Group{},
		channelByGroup:  map[int64]*Channel{},
		accountByID:     map[int64]*Account{},
		accountByAPIKey: map[string]*Account{},
		accountByKeyID:  map[int64]*Account{},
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
				if _, exists := local.accountByKeyID[id]; !exists {
					local.accountByKeyID[id] = &acc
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

// Preview 拉取上游并生成分组 / 账号 / 模型 / 定价 / 广场的差异计划（不写库）。
func (s *UpstreamSyncService) Preview(ctx context.Context) (*UpstreamSyncPlan, error) {
	cfg, err := s.loadConfig(ctx)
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
	state := s.loadState(ctx)

	plan := &UpstreamSyncPlan{
		GeneratedAt: time.Now(),
		Markup:      cfg.Markup,
		Upstream: UpstreamSyncUpstreamInfo{
			BaseURL:    up.BaseURL,
			User:       up.User,
			KeyCount:   len(up.Keys),
			GroupCount: len(up.Bundles),
		},
	}

	// 已被其它上游分组占用的本地分组，避免重复推荐。
	claimed := map[int64]bool{}
	for _, link := range state.Groups {
		if link != nil && link.LocalGroupID > 0 {
			claimed[link.LocalGroupID] = true
		}
	}

	groupItemByUpstreamID := map[int64]*UpstreamSyncGroupItem{}
	for _, bundle := range up.Bundles {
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
		plan.Models = append(plan.Models, buildModelItem(bundle, local, state))
		plan.Pricing = append(plan.Pricing, buildPricingItem(bundle, local, state))
		plan.Upstream.ModelCount += len(bundle.Models)
	}

	// 上游已消失、但本地仍绑定的分组：提示可停用。
	for key, link := range state.Groups {
		if link == nil {
			continue
		}
		upstreamID, err := strconv.ParseInt(key, 10, 64)
		if err != nil {
			continue
		}
		if _, exists := up.byID[upstreamID]; exists {
			continue
		}
		localGroup := local.groupByID[link.LocalGroupID]
		if localGroup == nil {
			continue
		}
		plan.Groups = append(plan.Groups, UpstreamSyncGroupItem{
			UpstreamGroupID: upstreamID,
			Action:          "disable",
			Upstream:        UpstreamSyncGroup{ID: upstreamID, Name: link.UpstreamName},
			Markup:          cfg.Markup,
			LocalGroupID:    &localGroup.ID,
			CurrentRate:     &localGroup.RateMultiplier,
			IsExclusive:     localGroup.IsExclusive,
			Text: UpstreamSyncText{
				CurrentName:        localGroup.Name,
				CurrentDescription: localGroup.Description,
				UpstreamName:       link.UpstreamName,
			},
			Warnings: []string{"上游已不存在该分组（我们不再持有它的 key），建议停用本地分组"},
		})
	}

	plan.Accounts = buildAccountItems(up, local, state, groupItemByUpstreamID, cfg)
	plan.Plaza = buildPlazaPreview(plan, local)
	plan.Warnings = collectPlanWarnings(plan, up, local, cfg)
	return plan, nil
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
		Markup:          cfg.Markup,
		TargetRate:      roundRate(bundle.Group.RateMultiplier * cfg.Markup),
		ModelCount:      len(bundle.Models),
		KeyCount:        len(bundle.Keys),
	}

	// 本地未适配的平台一律 fail-loud：既不新建分组 / 渠道 / 账号，也不改动已有绑定。
	// 兜底猜测 base_url 的后果不是报错，而是静默上线一个必然 404 的账号。
	profile, platformSupported := upstreamSyncPlatformProfileFor(bundle.Group.Platform)
	if !platformSupported {
		item.Action = "unsupported"
		item.Warnings = append(item.Warnings, fmt.Sprintf(
			"本地尚未适配 %s 平台，已跳过该分组（不会创建分组、渠道与账号）",
			upstreamSyncPlatformLabel(bundle.Group.Platform)))
		if link := state.Groups[strconv.FormatInt(bundle.Group.ID, 10)]; link != nil {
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

	link := state.Groups[strconv.FormatInt(bundle.Group.ID, 10)]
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

	suggestedName := bundle.Group.Name
	suggestedDesc := upstreamSyncPriceText(bundle.Models, item.TargetRate)
	if localGroup != nil {
		item.CurrentRate = &localGroup.RateMultiplier
		item.IsExclusive = localGroup.IsExclusive
		item.Text = UpstreamSyncText{
			SuggestedName:        localGroup.Name,
			SuggestedDescription: localGroup.Description,
			CurrentName:          localGroup.Name,
			CurrentDescription:   localGroup.Description,
			UpstreamName:         bundle.Group.Name,
			UpstreamDescription:  bundle.Group.Description,
		}
		item.Changes = diffGroupFields(localGroup, bundle, item.TargetRate)
		if len(item.Changes) == 0 {
			item.Action = "unchanged"
		} else {
			item.Action = "update"
			// 倍率或定价变化会让旧的价格文案失真，必须人工确认。
			item.Text.NeedsConfirm = true
			item.Text.SuggestedDescription = suggestedDesc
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
	item.Candidates = rankGroupCandidates(bundle, local, claimed)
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
func rankGroupCandidates(bundle *upstreamSyncBundle, local *upstreamSyncLocal, claimed map[int64]bool) []UpstreamSyncCandidate {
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
		if bundle.Group.Platform != "" && strings.EqualFold(g.Platform, bundle.Group.Platform) {
			score += 0.15
			if reason == "" {
				reason = "平台一致"
			}
		}
		if nameSimilarity(g.Name, bundle.Group.Name) > 0 {
			score += 0.15 * nameSimilarity(g.Name, bundle.Group.Name)
			if reason == "" {
				reason = "名称相近"
			}
		}
		if score < 0.2 {
			continue
		}
		candidates = append(candidates, UpstreamSyncCandidate{
			LocalGroupID:   g.ID,
			Name:           g.Name,
			Score:          math.Round(score*1000) / 1000,
			Reason:         reason,
			IsExclusive:    g.IsExclusive,
			Description:    g.Description,
			RateMultiplier: g.RateMultiplier,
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

func buildModelItem(bundle *upstreamSyncBundle, local *upstreamSyncLocal, state *UpstreamSyncState) UpstreamSyncModelItem {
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
	if link := state.Groups[strconv.FormatInt(bundle.Group.ID, 10)]; link != nil {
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

func buildPricingItem(bundle *upstreamSyncBundle, local *upstreamSyncLocal, state *UpstreamSyncState) UpstreamSyncPricingItem {
	item := UpstreamSyncPricingItem{
		UpstreamGroupID: bundle.Group.ID,
		Changes:         []UpstreamSyncChange{},
	}

	link := state.Groups[strconv.FormatInt(bundle.Group.ID, 10)]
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
		diffs := diffPricing(existing, *m.Pricing)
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
	for _, key := range up.Keys {
		item := UpstreamSyncAccountItem{
			UpstreamKeyID:   key.ID,
			UpstreamKeyName: key.Name,
			UpstreamGroupID: key.GroupID,
			UpstreamStatus:  key.Status,
			Changes:         []UpstreamSyncChange{},
		}

		var matched *Account
		switch {
		case state.Accounts[strconv.FormatInt(key.ID, 10)] != nil:
			link := state.Accounts[strconv.FormatInt(key.ID, 10)]
			if acc := local.accountByID[link.LocalAccountID]; acc != nil {
				matched = acc
				item.MatchedBy = "映射记录"
			}
		case local.accountByKeyID[key.ID] != nil:
			matched = local.accountByKeyID[key.ID]
			item.MatchedBy = "账号标记"
		case key.Key != "" && local.accountByAPIKey[key.Key] != nil:
			matched = local.accountByAPIKey[key.Key]
			item.MatchedBy = "密钥一致"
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

		if matched == nil {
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

		if key.Name != "" && matched.Name != key.Name {
			item.Changes = append(item.Changes, UpstreamSyncChange{
				Field: "name",
				From:  matched.Name,
				To:    key.Name,
			})
		}
		if item.TargetGroupID != nil && !containsInt64(matched.GroupIDs, *item.TargetGroupID) {
			item.Changes = append(item.Changes, UpstreamSyncChange{
				Field: "group_ids",
				From:  matched.GroupIDs,
				To:    []int64{*item.TargetGroupID},
			})
		}
		if base := strings.TrimSpace(matched.GetCredential("base_url")); base != "" {
			expected := upstreamSyncAccountBaseURL(cfg.BaseURL, matched.Platform)
			if !strings.EqualFold(strings.TrimRight(base, "/"), expected) {
				item.Warnings = append(item.Warnings, "账号 base_url 与当前上游地址不一致，同步时不会自动修改")
			}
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
	cfg, err := s.loadConfig(ctx)
	if err != nil {
		return nil, err
	}
	markup := cfg.Markup
	if req.Markup != nil && *req.Markup >= UpstreamSyncMinMarkup && *req.Markup <= UpstreamSyncMaxMarkup {
		markup = *req.Markup
	}
	up, err := s.fetchUpstream(ctx, cfg)
	if err != nil {
		return nil, err
	}
	bundle := up.byID[req.UpstreamGroupID]
	if bundle == nil {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_GROUP_NOT_FOUND", "上游不存在该分组")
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
	cfg, err := s.loadConfig(ctx)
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
		delete(state.Groups, strconv.FormatInt(decision.UpstreamGroupID, 10))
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
		targetRate := roundRate(bundle.Group.RateMultiplier * cfg.Markup)
		if dryRun {
			outcome.Status = "applied"
			outcome.Message = fmt.Sprintf("演练：将新建分组「%s」（倍率 %.4f，%d 个模型）", name, targetRate, len(bundle.Models))
			return outcome
		}

		input := buildCreateGroupInput(bundle, name, decision.Description, targetRate, cfg.Markup, decision.IsExclusive)
		group, err := s.admin.CreateGroup(ctx, input)
		if err != nil {
			outcome.Status = "failed"
			outcome.Message = err.Error()
			return outcome
		}

		channel, err := s.syncChannel(ctx, group, bundle, name, decision.Description, nil, true, true)
		if err != nil {
			outcome.Status = "failed"
			outcome.LocalID = &group.ID
			outcome.Message = "分组已创建，但渠道写入失败：" + err.Error()
			return outcome
		}

		state.Groups[strconv.FormatInt(bundle.Group.ID, 10)] = &UpstreamSyncGroupLink{
			UpstreamGroupID:  bundle.Group.ID,
			LocalGroupID:     group.ID,
			LocalChannelID:   channel.ID,
			UpstreamName:     bundle.Group.Name,
			LastUpstreamRate: bundle.Group.RateMultiplier,
			LastMarkup:       cfg.Markup,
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
		targetRate := roundRate(bundle.Group.RateMultiplier * cfg.Markup)

		// 把专属分组改成公开会让受限内容出现在模型广场，必须在弹窗里显式确认，
		// 不能因为上游的 is_exclusive 为 false 就被静默放开。
		if decision.IsExclusive != nil && group.IsExclusive && !*decision.IsExclusive && !decision.ConfirmText {
			outcome.Status = "failed"
			outcome.Message = "该分组当前为专属分组，改为公开前必须先在弹窗中确认名称与描述"
			return outcome
		}

		name := group.Name
		description := group.Description
		if decision.ConfirmText {
			if trimmed := strings.TrimSpace(decision.Name); trimmed != "" {
				name = trimmed
			}
			description = decision.Description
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
			return outcome
		}

		updateInput := buildUpdateGroupInput(bundle, group, targetRate, name, description, cfg.Markup, decision)
		updated, err := s.admin.UpdateGroup(ctx, group.ID, updateInput)
		if err != nil {
			outcome.Status = "failed"
			outcome.Message = err.Error()
			return outcome
		}

		existingChannel := local.channelByGroup[group.ID]
		channel := existingChannel
		if decision.SyncModels || decision.SyncPricing || existingChannel == nil {
			channel, err = s.syncChannel(ctx, updated, bundle, name, description, existingChannel, decision.SyncModels, decision.SyncPricing)
			if err != nil {
				outcome.Status = "failed"
				outcome.LocalID = &group.ID
				outcome.Message = "分组已更新，但渠道写入失败：" + err.Error()
				return outcome
			}
		}

		link := state.Groups[strconv.FormatInt(bundle.Group.ID, 10)]
		if link == nil {
			link = &UpstreamSyncGroupLink{UpstreamGroupID: bundle.Group.ID}
			state.Groups[strconv.FormatInt(bundle.Group.ID, 10)] = link
		}
		link.LocalGroupID = updated.ID
		if channel != nil {
			link.LocalChannelID = channel.ID
		}
		link.UpstreamName = bundle.Group.Name
		link.LastUpstreamRate = bundle.Group.RateMultiplier
		link.LastMarkup = cfg.Markup
		link.ModelCount = len(bundle.Models)
		link.UpdatedAt = time.Now()

		outcome.Status = "applied"
		outcome.LocalID = &updated.ID
		outcome.Message = "已更新分组「" + updated.Name + "」"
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
		upstreamPricing = append(upstreamPricing, normalizeUpstreamPricing(m, bundle.Group.Platform))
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
	if key == nil {
		outcome.Status = "failed"
		outcome.Message = "上游不存在该 key"
		return outcome
	}

	linkKey := strconv.FormatInt(key.ID, 10)
	targetGroupID := decision.LocalAccountID
	_ = targetGroupID

	// 目标分组：优先取映射，其次取上游分组对应的本地分组。
	var groupID int64
	if link := state.Groups[strconv.FormatInt(key.GroupID, 10)]; link != nil {
		groupID = link.LocalGroupID
	}

	switch strings.ToLower(strings.TrimSpace(decision.Action)) {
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
		if dryRun {
			outcome.Status = "applied"
			outcome.Message = fmt.Sprintf("演练：将新建账号「%s」并绑定分组 %d", key.Name, groupID)
			return outcome
		}

		probe := true
		groupSync := true
		name := strings.TrimSpace(key.Name)
		if name == "" {
			name = "key-" + strconv.FormatInt(key.ID, 10)
		}
		account, err := s.admin.CreateAccount(ctx, &CreateAccountInput{
			Name:     name,
			Platform: platform,
			Type:     AccountTypeAPIKey,
			Credentials: map[string]any{
				"api_key":  key.Key,
				"base_url": upstreamSyncAccountBaseURL(cfg.BaseURL, platform),
				// 上游站点前置 Cloudflare，无 User-Agent 的请求会被 error code 1010 拦截；
				// api_key 账号不走 Claude Code 指纹分支，不会自动补 UA，必须显式覆写。
				"header_override_enabled": true,
				"header_overrides":        map[string]any{"user-agent": upstreamSyncAccountUserAgent(platform)},
			},
			Extra:                 map[string]any{UpstreamSyncAccountKeyIDExtraKey: key.ID},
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
		if name := strings.TrimSpace(key.Name); name != "" && name != account.Name {
			input.Name = name
		}
		if groupID > 0 && !containsInt64(account.GroupIDs, groupID) {
			groupIDs := []int64{groupID}
			input.GroupIDs = &groupIDs
		}
		if input.Name == "" && input.GroupIDs == nil {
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
			UpstreamKeyID:   key.ID,
			LocalAccountID:  updated.ID,
			UpstreamGroupID: key.GroupID,
			KeyFingerprint:  upstreamSyncKeyFingerprint(key.Key),
			UpdatedAt:       time.Now(),
		}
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
