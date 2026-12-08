package service

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// 多上游支持：配置列表化、前缀区分与映射命名空间隔离。
//
// 单上游时代有三处会撞车：
//   - 配置只有一份（upstream_sync_config），接第二个上游无处可放；
//   - 映射用上游的 group_id / key_id 裸数字做键，两个上游的 ID 都从 1 开始，会互相覆盖；
//   - 分组名直接取上游名，两边都可能有「GPT 稳定」这种名字。
//
// 这里把「上游」变成一等公民：配置是列表，映射键带上游 ID 前缀，新建分组名带统一前缀。

const (
	// UpstreamSyncLegacyUpstreamID 迁移前那唯一一份配置对应的上游 ID。
	UpstreamSyncLegacyUpstreamID = "up1"
	// UpstreamSyncLegacyPrefix 迁移后自动分配的默认前缀（管理员可改）。
	UpstreamSyncLegacyPrefix = "UP1"
)

// upstreamSyncPrefixPattern 前缀字符集：2~12 位字母、数字、下划线或连字符。
var upstreamSyncPrefixPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{2,12}$`)

// upstreamSyncLinkKey 生成带上游命名空间的映射键，避免不同上游的 ID 撞车。
func upstreamSyncLinkKey(upstreamID string, id int64) string {
	return upstreamID + ":" + strconv.FormatInt(id, 10)
}

// parseUpstreamSyncLinkKey 解析映射键，返回上游 ID 与上游实体 ID。
func parseUpstreamSyncLinkKey(key string) (string, int64, bool) {
	idx := strings.LastIndex(key, ":")
	if idx <= 0 || idx == len(key)-1 {
		return "", 0, false
	}
	id, err := strconv.ParseInt(key[idx+1:], 10, 64)
	if err != nil {
		return "", 0, false
	}
	return key[:idx], id, true
}

// normalizeUpstreamSyncState 把迁移前写入的裸数字键改写成带命名空间的键。
//
// 幂等：已经带前缀的键不动。改写只发生在内存里，下一次 Apply 保存时落盘。
func normalizeUpstreamSyncState(state *UpstreamSyncState) {
	if state == nil {
		return
	}
	if state.Groups == nil {
		state.Groups = map[string]*UpstreamSyncGroupLink{}
	}
	if state.Accounts == nil {
		state.Accounts = map[string]*UpstreamSyncAccountLink{}
	}

	for key, link := range state.Groups {
		if link == nil || strings.Contains(key, ":") {
			continue
		}
		if _, err := strconv.ParseInt(key, 10, 64); err != nil {
			continue
		}
		delete(state.Groups, key)
		if strings.TrimSpace(link.UpstreamID) == "" {
			link.UpstreamID = UpstreamSyncLegacyUpstreamID
		}
		state.Groups[upstreamSyncLinkKey(link.UpstreamID, link.UpstreamGroupID)] = link
	}

	for key, link := range state.Accounts {
		if link == nil || strings.Contains(key, ":") {
			continue
		}
		if _, err := strconv.ParseInt(key, 10, 64); err != nil {
			continue
		}
		delete(state.Accounts, key)
		if strings.TrimSpace(link.UpstreamID) == "" {
			link.UpstreamID = UpstreamSyncLegacyUpstreamID
		}
		state.Accounts[upstreamSyncLinkKey(link.UpstreamID, link.UpstreamKeyID)] = link
	}
}

// upstreamSyncPrefixedName 生成带前缀的本地分组名。
func upstreamSyncPrefixedName(prefix, upstreamName string) string {
	prefix = strings.TrimSpace(prefix)
	name := strings.TrimSpace(upstreamName)
	if prefix == "" {
		return name
	}
	if name == "" {
		return "[" + prefix + "]"
	}
	return "[" + prefix + "] " + name
}

// upstreamSyncNameHasPrefix 判断分组名是否已带指定前缀。
func upstreamSyncNameHasPrefix(name, prefix string) bool {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return true
	}
	return strings.HasPrefix(strings.TrimSpace(name), "["+prefix+"]")
}

// validateUpstreamSyncPrefix 校验前缀格式。
func validateUpstreamSyncPrefix(prefix string) error {
	trimmed := strings.TrimSpace(prefix)
	if trimmed == "" {
		return infraerrors.BadRequest("UPSTREAM_SYNC_PREFIX_REQUIRED", "请填写上游前缀（2~12 位字母、数字、下划线或连字符）")
	}
	if !upstreamSyncPrefixPattern.MatchString(trimmed) {
		return infraerrors.BadRequest("UPSTREAM_SYNC_INVALID_PREFIX", "前缀只能包含 2~12 位字母、数字、下划线或连字符")
	}
	return nil
}

// --- 配置列表 ---

// loadUpstreams 读取全部上游配置。
//
// 兼容迁移：旧版本把单份配置写在 upstream_sync_config，这里自动包装成只有一个元素的列表，
// 并补上 ID 与默认前缀。旧键不会被删除，回滚到旧镜像仍能读到原凭据。
func (s *UpstreamSyncService) loadUpstreams(ctx context.Context) ([]*UpstreamSyncConfig, error) {
	if s.settings == nil {
		return []*UpstreamSyncConfig{{ID: UpstreamSyncLegacyUpstreamID, Prefix: UpstreamSyncLegacyPrefix, Markup: UpstreamSyncDefaultMarkup}}, nil
	}

	if setting, err := s.settings.Get(ctx, UpstreamSyncConfigsSettingKey); err == nil && setting != nil && strings.TrimSpace(setting.Value) != "" {
		var list []*UpstreamSyncConfig
		if err := json.Unmarshal([]byte(setting.Value), &list); err != nil {
			return nil, fmt.Errorf("parse upstream sync configs: %w", err)
		}
		out := make([]*UpstreamSyncConfig, 0, len(list))
		for _, cfg := range list {
			if cfg == nil {
				continue
			}
			out = append(out, normalizeUpstreamConfig(cfg))
		}
		return out, nil
	} else if err != nil && !dbent.IsNotFound(err) && !infraerrors.IsNotFound(err) {
		return nil, fmt.Errorf("load upstream sync configs: %w", err)
	}

	// 回落到迁移前的单份配置，并在它真有内容时写成列表。
	// 旧键保留，回滚到旧镜像仍能读到原凭据。
	cfg, err := s.loadLegacyConfig(ctx)
	if err != nil {
		return nil, err
	}
	normalized := normalizeUpstreamConfig(cfg)
	if upstreamConfigHasCredentials(normalized) {
		if err := s.saveUpstreams(ctx, []*UpstreamSyncConfig{normalized}); err != nil {
			return nil, err
		}
	}
	return []*UpstreamSyncConfig{normalized}, nil
}

// loadLegacyConfig 读取迁移前的单份配置（upstream_sync_config）。
func (s *UpstreamSyncService) loadLegacyConfig(ctx context.Context) (*UpstreamSyncConfig, error) {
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
	return &stored, nil
}

// normalizeUpstreamConfig 补齐缺省字段（迁移前的配置没有 ID / 名称 / 前缀）。
func normalizeUpstreamConfig(cfg *UpstreamSyncConfig) *UpstreamSyncConfig {
	if cfg == nil {
		return nil
	}
	if strings.TrimSpace(cfg.ID) == "" {
		cfg.ID = UpstreamSyncLegacyUpstreamID
	}
	if strings.TrimSpace(cfg.Prefix) == "" {
		cfg.Prefix = UpstreamSyncLegacyPrefix
	}
	if strings.TrimSpace(cfg.Name) == "" {
		if label := strings.TrimSpace(cfg.AdminLabel); label != "" {
			cfg.Name = label
		} else if host := upstreamSyncHost(cfg.BaseURL); host != "" {
			cfg.Name = host
		} else {
			cfg.Name = cfg.ID
		}
	}
	if cfg.Markup <= 0 {
		cfg.Markup = UpstreamSyncDefaultMarkup
	}
	cfg.SyncMode = normalizeUpstreamSyncMode(cfg.SyncMode)
	cfg.AdminLabel = strings.TrimSpace(cfg.AdminLabel)
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	cfg.Email = strings.TrimSpace(cfg.Email)
	return cfg
}

func normalizeUpstreamSyncMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case UpstreamSyncModeDaily:
		return UpstreamSyncModeDaily
	case UpstreamSyncModeHourly:
		return UpstreamSyncModeHourly
	default:
		return UpstreamSyncModeManual
	}
}

// filterConfiguredUpstreams 丢掉还没填过连接信息的占位档案。
func filterConfiguredUpstreams(list []*UpstreamSyncConfig) []*UpstreamSyncConfig {
	out := make([]*UpstreamSyncConfig, 0, len(list))
	for _, cfg := range list {
		if upstreamConfigHasCredentials(cfg) {
			out = append(out, cfg)
		}
	}
	return out
}

// upstreamConfigHasCredentials 判断这份配置是不是真的接过上游。
// 空的默认值不能写回 upstream_sync_configs，否则首次打开页面就会造出一条假档案。
func upstreamConfigHasCredentials(cfg *UpstreamSyncConfig) bool {
	if cfg == nil {
		return false
	}
	return strings.TrimSpace(cfg.BaseURL) != "" ||
		strings.TrimSpace(cfg.Email) != "" ||
		strings.TrimSpace(cfg.PasswordCipher) != "" ||
		len(cfg.APIKeys) > 0
}

func (s *UpstreamSyncService) saveUpstreams(ctx context.Context, list []*UpstreamSyncConfig) error {
	if s.settings == nil {
		return infraerrors.BadRequest("UPSTREAM_SYNC_SETTINGS_UNAVAILABLE", "设置存储不可用")
	}
	payload, err := json.Marshal(list)
	if err != nil {
		return fmt.Errorf("encode upstream sync configs: %w", err)
	}
	if err := s.settings.Set(ctx, UpstreamSyncConfigsSettingKey, string(payload)); err != nil {
		return fmt.Errorf("save upstream sync configs: %w", err)
	}
	return nil
}

// resolveUpstream 按 ID 取上游配置。
//
// upstreamID 为空时：只有一个上游就返回它（兼容旧前端），多个上游则要求显式指定。
func (s *UpstreamSyncService) resolveUpstream(ctx context.Context, upstreamID string) (*UpstreamSyncConfig, error) {
	list, err := s.loadUpstreams(ctx)
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(upstreamID)
	if id == "" {
		switch len(list) {
		case 0:
			return &UpstreamSyncConfig{ID: UpstreamSyncLegacyUpstreamID, Prefix: UpstreamSyncLegacyPrefix, Markup: UpstreamSyncDefaultMarkup}, nil
		case 1:
			return list[0], nil
		default:
			return nil, infraerrors.BadRequest("UPSTREAM_SYNC_UPSTREAM_REQUIRED", "已配置多个上游，请指定要操作的上游")
		}
	}
	for _, cfg := range list {
		if cfg.ID == id {
			return cfg, nil
		}
	}
	return nil, infraerrors.BadRequest("UPSTREAM_SYNC_UPSTREAM_NOT_FOUND", "未找到指定的上游配置")
}

// ListUpstreams 返回全部上游配置（不含密码）。
func (s *UpstreamSyncService) ListUpstreams(ctx context.Context) ([]*UpstreamSyncConfigView, error) {
	list, err := s.loadUpstreams(ctx)
	if err != nil {
		return nil, err
	}
	views := make([]*UpstreamSyncConfigView, 0, len(list))
	status := s.loadUpstreamStatus(ctx)
	for _, cfg := range list {
		view := configView(cfg)
		if cfg != nil && status != nil && status.Upstreams[cfg.ID] != nil {
			applyUpstreamStatus(view, status.Upstreams[cfg.ID])
		}
		views = append(views, view)
	}
	return views, nil
}

func applyUpstreamStatus(view *UpstreamSyncConfigView, status *UpstreamSyncUpstreamStatus) {
	if view == nil || status == nil {
		return
	}
	view.PlazaEnabled = status.PlazaEnabled
	view.AvailableChannelsEnabled = status.AvailableChannelsEnabled
	view.AuthOK = status.AuthOK
	view.LastError = status.LastError
	view.PricingSource = status.PricingSource
	view.LastSyncAt = status.LastSyncAt
	view.NextRunAt = status.NextRunAt
	view.PendingSafe = status.PendingSafe
	view.PendingText = status.PendingText
	view.PendingManual = status.PendingManual
	view.ConsecutiveFailures = status.ConsecutiveFailures
	view.AdminNotice = status.AdminNotice
	view.LastSummary = status.LastSummary
}

// SaveUpstream 新增或更新一个上游配置；密码为空表示保留原密码。
func (s *UpstreamSyncService) SaveUpstream(ctx context.Context, input *UpstreamSyncConfigInput) (*UpstreamSyncConfigView, error) {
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
	prefix := strings.TrimSpace(input.Prefix)
	if err := validateUpstreamSyncPrefix(prefix); err != nil {
		return nil, err
	}

	list, err := s.loadUpstreams(ctx)
	if err != nil {
		return nil, err
	}

	id := strings.TrimSpace(input.ID)
	var cfg *UpstreamSyncConfig
	if id == "" {
		// 尚未保存过的空占位（首次打开页面合成的 up1）不能跟新档案一起落盘。
		list = filterConfiguredUpstreams(list)
		cfg = &UpstreamSyncConfig{ID: nextUpstreamSyncID(list)}
		list = append(list, cfg)
	} else {
		for _, existing := range list {
			if existing.ID == id {
				cfg = existing
				break
			}
		}
		if cfg == nil {
			return nil, infraerrors.BadRequest("UPSTREAM_SYNC_UPSTREAM_NOT_FOUND", "未找到要修改的上游配置")
		}
	}

	// 前缀全局唯一（大小写不敏感），否则两个上游的分组名无法区分。
	for _, other := range list {
		if other.ID == cfg.ID {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(other.Prefix), prefix) {
			return nil, infraerrors.BadRequest("UPSTREAM_SYNC_PREFIX_TAKEN",
				fmt.Sprintf("前缀 %q 已被上游「%s」使用，请换一个", prefix, other.Name))
		}
	}

	// 前缀会出现在公开模型广场的分组名里，必须过泄露检测（对所有上游域名都查）。
	for _, other := range list {
		host := upstreamSyncHost(other.BaseURL)
		if host == "" {
			continue
		}
		if strings.Contains(strings.ToLower(prefix), host) {
			return nil, infraerrors.BadRequest("UPSTREAM_SYNC_PREFIX_LEAK", "前缀不能包含上游域名")
		}
	}
	if hits := detectUpstreamSyncLeaks(prefix, baseURL); len(hits) > 0 {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_PREFIX_LEAK", "前缀包含不可对外的信息："+strings.Join(hits, "、"))
	}

	cfg.Prefix = prefix
	cfg.BaseURL = baseURL
	cfg.Email = email
	cfg.AdminLabel = strings.TrimSpace(input.AdminLabel)
	cfg.Name = strings.TrimSpace(input.Name)
	if cfg.Name == "" {
		if cfg.AdminLabel != "" {
			cfg.Name = cfg.AdminLabel
		} else if host := upstreamSyncHost(baseURL); host != "" {
			cfg.Name = host
		} else {
			cfg.Name = cfg.ID
		}
	}
	// 部分保存若没带 sync_mode，保留原来的 daily / hourly，避免把定时同步静默改回手动。
	if strings.TrimSpace(input.SyncMode) == "" {
		if strings.TrimSpace(cfg.SyncMode) == "" {
			cfg.SyncMode = UpstreamSyncModeManual
		}
	} else {
		cfg.SyncMode = normalizeUpstreamSyncMode(input.SyncMode)
	}
	if input.AutoApply != nil {
		cfg.AutoApply = *input.AutoApply
	}
	if input.OverwriteGroupNames != nil {
		cfg.OverwriteGroupNames = *input.OverwriteGroupNames
	}
	if overrides, err := normalizeMarkupOverrides(input.MarkupOverrides); err != nil {
		return nil, err
	} else if input.MarkupOverrides != nil {
		cfg.MarkupOverrides = overrides
	}

	if input.Markup != nil {
		markup := *input.Markup
		if err := validateUpstreamSyncMarkup(markup); err != nil {
			return nil, err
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
	if input.ClearAPIKeys {
		cfg.APIKeys = nil
	}
	if len(input.APIKeys) > 0 {
		if s.encryptor == nil {
			return nil, infraerrors.BadRequest("UPSTREAM_SYNC_ENCRYPTOR_UNAVAILABLE", "加密组件不可用，无法保存 API Key")
		}
		stored := make([]UpstreamSyncAPIKeyCipher, 0, len(input.APIKeys))
		for i, raw := range input.APIKeys {
			key := strings.TrimSpace(raw)
			if key == "" {
				continue
			}
			cipher, err := s.encryptor.Encrypt(key)
			if err != nil {
				return nil, fmt.Errorf("encrypt upstream api key: %w", err)
			}
			stored = append(stored, UpstreamSyncAPIKeyCipher{
				Name:   fmt.Sprintf("key-%d", i+1),
				Cipher: cipher,
			})
		}
		if len(stored) == 0 {
			return nil, infraerrors.BadRequest("UPSTREAM_SYNC_API_KEY_REQUIRED", "请填写至少一把上游 API Key")
		}
		cfg.APIKeys = stored
	}
	hasLogin := email != "" && strings.TrimSpace(cfg.PasswordCipher) != ""
	hasKey := len(cfg.APIKeys) > 0
	if email != "" && strings.TrimSpace(cfg.PasswordCipher) == "" && !hasKey {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_PASSWORD_REQUIRED", "请填写上游登录密码，或改用 API Key 接入")
	}
	if !hasLogin && !hasKey {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_CREDENTIALS_REQUIRED", "请填写登录邮箱和密码，或至少一把 API Key")
	}

	cfg.UpdatedAt = time.Now()
	if err := s.saveUpstreams(ctx, list); err != nil {
		return nil, err
	}
	return configView(cfg), nil
}

// DeleteUpstream 删除一个上游配置，并清掉它名下的映射。
//
// 只删配置与映射，不动本地分组、渠道与账号：那些可能已经被用户绑定，删除必须人工确认。
func (s *UpstreamSyncService) DeleteUpstream(ctx context.Context, upstreamID string) error {
	id := strings.TrimSpace(upstreamID)
	if id == "" {
		return infraerrors.BadRequest("UPSTREAM_SYNC_UPSTREAM_REQUIRED", "请指定要删除的上游")
	}
	list, err := s.loadUpstreams(ctx)
	if err != nil {
		return err
	}
	kept := make([]*UpstreamSyncConfig, 0, len(list))
	found := false
	for _, cfg := range list {
		if cfg.ID == id {
			found = true
			continue
		}
		kept = append(kept, cfg)
	}
	if !found {
		return infraerrors.BadRequest("UPSTREAM_SYNC_UPSTREAM_NOT_FOUND", "未找到要删除的上游配置")
	}
	if err := s.saveUpstreams(ctx, kept); err != nil {
		return err
	}

	state := s.loadState(ctx)
	removed := 0
	for key, link := range state.Groups {
		if link != nil && link.UpstreamID == id {
			delete(state.Groups, key)
			removed++
		}
	}
	for key, link := range state.Accounts {
		if link != nil && link.UpstreamID == id {
			delete(state.Accounts, key)
			removed++
		}
	}
	if removed > 0 {
		if err := s.saveState(ctx, state); err != nil {
			return err
		}
	}
	return nil
}

// nextUpstreamSyncID 生成不与现有上游冲突的 ID（up2、up3…）。
func nextUpstreamSyncID(list []*UpstreamSyncConfig) string {
	used := map[string]bool{}
	for _, cfg := range list {
		if cfg != nil {
			used[cfg.ID] = true
		}
	}
	for i := 1; i <= 1000; i++ {
		candidate := "up" + strconv.Itoa(i)
		if !used[candidate] {
			return candidate
		}
	}
	return "up" + strconv.FormatInt(time.Now().Unix(), 10)
}

func configView(cfg *UpstreamSyncConfig) *UpstreamSyncConfigView {
	if cfg == nil {
		return &UpstreamSyncConfigView{Markup: UpstreamSyncDefaultMarkup}
	}
	markup := cfg.Markup
	if markup <= 0 {
		markup = UpstreamSyncDefaultMarkup
	}
	mode := cfg.SyncMode
	if mode == "" {
		mode = UpstreamSyncModeManual
	}
	return &UpstreamSyncConfigView{
		ID:                  cfg.ID,
		Name:                cfg.Name,
		Prefix:              cfg.Prefix,
		AdminLabel:          cfg.AdminLabel,
		BaseURL:             cfg.BaseURL,
		Email:               cfg.Email,
		HasPassword:         strings.TrimSpace(cfg.PasswordCipher) != "",
		HasAPIKey:           len(cfg.APIKeys) > 0,
		APIKeyCount:         len(cfg.APIKeys),
		Markup:              markup,
		MarkupOverrides:     cfg.MarkupOverrides,
		SyncMode:            mode,
		AutoApply:           cfg.AutoApply,
		OverwriteGroupNames: cfg.OverwriteGroupNames,
		UpdatedAt:           cfg.UpdatedAt,
	}
}

func normalizeMarkupOverrides(in []UpstreamSyncMarkupOverride) ([]UpstreamSyncMarkupOverride, error) {
	if in == nil {
		return nil, nil
	}
	out := make([]UpstreamSyncMarkupOverride, 0, len(in))
	for _, item := range in {
		scope := strings.ToLower(strings.TrimSpace(item.Scope))
		match := strings.TrimSpace(item.Match)
		if scope != UpstreamSyncMarkupScopePlatform && scope != UpstreamSyncMarkupScopeModel {
			return nil, infraerrors.BadRequest("UPSTREAM_SYNC_INVALID_MARKUP_OVERRIDE", "加价覆盖的范围只能是 platform 或 model")
		}
		if match == "" {
			return nil, infraerrors.BadRequest("UPSTREAM_SYNC_INVALID_MARKUP_OVERRIDE", "加价覆盖必须填写平台名或模型通配")
		}
		if err := validateUpstreamSyncMarkup(item.Markup); err != nil {
			return nil, err
		}
		out = append(out, UpstreamSyncMarkupOverride{Scope: scope, Match: match, Markup: item.Markup})
	}
	return out, nil
}
