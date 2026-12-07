package service

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	upstreamSyncPricingPlaza       = "plaza"
	upstreamSyncPricingChannels    = "channels"
	upstreamSyncPricingPlaceholder = "placeholder"
	upstreamSyncPricingStatusList  = "list"
)

// upstreamSyncCapabilities 是一次探测看到的上游能力，不依赖模型广场。
type upstreamSyncCapabilities struct {
	PlazaEnabled             *bool
	AvailableChannelsEnabled *bool
}

type upstreamSyncPublicSettings struct {
	ModelPlazaEnabled        bool `json:"model_plaza_enabled"`
	AvailableChannelsEnabled bool `json:"available_channels_enabled"`
}

type upstreamSyncDiscoveredChannel struct {
	Platforms []struct {
		Platform string `json:"platform"`
		Groups   []struct {
			ID int64 `json:"id"`
		} `json:"groups"`
		SupportedModels []struct {
			Name     string               `json:"name"`
			Platform string               `json:"platform"`
			Pricing  *ChannelModelPricing `json:"pricing"`
		} `json:"supported_models"`
	} `json:"platforms"`
}

// discoverUpstream 登录（或只用 API Key）后拉取分组、模型与价格。
//
// 模型广场开着就走广场价；关着则退到 groups/available、groups/rates、
// 可用渠道，以及用 API Key 调 /v1/models。没有基准价时模型仍列出，但标成待核价。
func (s *UpstreamSyncService) discoverUpstream(ctx context.Context, client *upstreamSyncClient, cfg *UpstreamSyncConfig) (*upstreamSyncUpstream, error) {
	caps := client.probeCapabilities(ctx)

	token, user, keys, err := s.openUpstreamSession(ctx, client, cfg)
	if err != nil {
		return nil, err
	}

	if token != "" && (caps.PlazaEnabled == nil || *caps.PlazaEnabled) {
		plaza, plazaErr := client.fetchPlaza(ctx, token)
		if plazaErr == nil && plaza != nil {
			up := assembleUpstreamFromPlaza(cfg.BaseURL, user, keys, plaza)
			up.PlazaEnabled = true
			up.PricingSource = upstreamSyncPricingPlaza
			return up, nil
		}
		if plazaErr != nil && !upstreamSyncPlazaDisabled(plazaErr) && caps.PlazaEnabled != nil && *caps.PlazaEnabled {
			return nil, plazaErr
		}
		off := false
		caps.PlazaEnabled = &off
	}

	return s.assembleUpstreamWithoutPlaza(ctx, client, cfg, token, user, keys, caps)
}

func (s *UpstreamSyncService) openUpstreamSession(ctx context.Context, client *upstreamSyncClient, cfg *UpstreamSyncConfig) (string, *UpstreamSyncUser, []UpstreamSyncKey, error) {
	var (
		token    string
		user     *UpstreamSyncUser
		loginErr error
	)
	if strings.TrimSpace(cfg.Email) != "" && strings.TrimSpace(cfg.PasswordCipher) != "" {
		password, err := s.decryptPassword(cfg)
		if err != nil {
			return "", nil, nil, err
		}
		token, user, loginErr = client.login(ctx, cfg.Email, password)
		if loginErr != nil && len(cfg.APIKeys) == 0 {
			return "", nil, nil, loginErr
		}
	}
	var keys []UpstreamSyncKey
	if token != "" {
		listed, err := client.listKeys(ctx, token)
		if err != nil {
			return "", nil, nil, err
		}
		keys = listed
	}
	extra, err := s.decryptStoredAPIKeys(cfg)
	if err != nil {
		return "", nil, nil, err
	}
	keys = mergeDiscoveredAPIKeys(keys, extra)
	if token == "" && len(keys) == 0 {
		if loginErr != nil {
			return "", nil, nil, loginErr
		}
		return "", nil, nil, fmt.Errorf("upstream login failed and no api key is configured")
	}
	if user == nil {
		user = &UpstreamSyncUser{}
	}
	return token, user, keys, nil
}

func (s *UpstreamSyncService) decryptStoredAPIKeys(cfg *UpstreamSyncConfig) ([]string, error) {
	if cfg == nil || len(cfg.APIKeys) == 0 {
		return nil, nil
	}
	if s.encryptor == nil {
		return nil, fmt.Errorf("encryptor unavailable")
	}
	out := make([]string, 0, len(cfg.APIKeys))
	for _, item := range cfg.APIKeys {
		if strings.TrimSpace(item.Cipher) == "" {
			continue
		}
		plain, err := s.encryptor.Decrypt(item.Cipher)
		if err != nil {
			return nil, fmt.Errorf("decrypt upstream api key: %w", err)
		}
		plain = strings.TrimSpace(plain)
		if plain != "" {
			out = append(out, plain)
		}
	}
	return out, nil
}

func mergeDiscoveredAPIKeys(keys []UpstreamSyncKey, extras []string) []UpstreamSyncKey {
	seen := map[string]bool{}
	for _, key := range keys {
		if trimmed := strings.TrimSpace(key.Key); trimmed != "" {
			seen[trimmed] = true
		}
	}
	for i, raw := range extras {
		raw = strings.TrimSpace(raw)
		if raw == "" || seen[raw] {
			continue
		}
		seen[raw] = true
		keys = append(keys, UpstreamSyncKey{
			ID:     syntheticUpstreamKeyID(raw),
			Name:   fmt.Sprintf("imported-%d", i+1),
			Key:    raw,
			Status: StatusActive,
		})
	}
	return keys
}

func syntheticUpstreamKeyID(raw string) int64 {
	sum := sha256.Sum256([]byte(raw))
	id := int64(binary.BigEndian.Uint64(sum[:8]) & 0x7fffffffffffffff)
	if id == 0 {
		return 1
	}
	return id
}

func assembleUpstreamFromPlaza(baseURL string, user *UpstreamSyncUser, keys []UpstreamSyncKey, plaza *upstreamSyncPlazaData) *upstreamSyncUpstream {
	up := &upstreamSyncUpstream{
		BaseURL: baseURL,
		Keys:    keys,
		byID:    map[int64]*upstreamSyncBundle{},
	}
	if user != nil {
		up.User = *user
	}
	plazaByID := make(map[int64]UpstreamSyncPlazaGroup, len(plaza.Groups))
	for _, g := range plaza.Groups {
		plazaByID[g.ID] = g
	}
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
				models := make([]UpstreamSyncPlazaModel, len(pg.Models))
				copy(models, pg.Models)
				for i := range models {
					if models[i].PricingStatus == "" && upstreamSyncPricingUsable(models[i].Pricing) {
						models[i].PricingStatus = upstreamSyncPricingPlaza
					}
				}
				bundle = &upstreamSyncBundle{Group: group, Models: models}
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
	return up
}

func (s *UpstreamSyncService) assembleUpstreamWithoutPlaza(
	ctx context.Context,
	client *upstreamSyncClient,
	cfg *UpstreamSyncConfig,
	token string,
	user *UpstreamSyncUser,
	keys []UpstreamSyncKey,
	caps upstreamSyncCapabilities,
) (*upstreamSyncUpstream, error) {
	up := &upstreamSyncUpstream{
		BaseURL:       cfg.BaseURL,
		Keys:          keys,
		byID:          map[int64]*upstreamSyncBundle{},
		PlazaEnabled:  false,
		PricingSource: upstreamSyncPricingPlaceholder,
	}
	if user != nil {
		up.User = *user
	}

	available := map[int64]UpstreamSyncGroup{}
	if token != "" {
		if groups, err := client.fetchGroupsAvailable(ctx, token); err == nil {
			for _, g := range groups {
				available[g.ID] = g
			}
		}
		if rates, err := client.fetchGroupRates(ctx, token); err == nil {
			for id, rate := range rates {
				g := available[id]
				g.ID = id
				if g.RateMultiplier == 0 && rate > 0 {
					g.RateMultiplier = rate
				}
				available[id] = g
			}
		}
	}

	for _, k := range keys {
		groupID := k.GroupID
		group := UpstreamSyncGroup{}
		if k.Group != nil {
			group = *k.Group
			if group.ID > 0 {
				groupID = group.ID
			}
		}
		if groupID <= 0 {
			groupID = k.ID
		}
		if extra, ok := available[groupID]; ok {
			group = mergeDiscoveredGroup(group, extra)
		}
		group.ID = groupID
		if group.RateMultiplier == 0 {
			group.RateMultiplier = 1
		}
		if strings.TrimSpace(group.Name) == "" {
			if strings.TrimSpace(k.Name) != "" {
				group.Name = k.Name
			} else {
				group.Name = "导入分组"
			}
		}
		if strings.TrimSpace(group.Status) == "" {
			group.Status = StatusActive
		}
		bundle := up.byID[groupID]
		if bundle == nil {
			bundle = &upstreamSyncBundle{Group: group}
			up.byID[groupID] = bundle
			up.Bundles = append(up.Bundles, bundle)
		}
		k.GroupID = groupID
		if k.Group == nil {
			copied := group
			k.Group = &copied
		}
		bundle.Keys = append(bundle.Keys, k)
	}

	for _, bundle := range up.Bundles {
		names := make([]string, 0, 8)
		seen := map[string]bool{}
		for _, key := range bundle.Keys {
			if strings.TrimSpace(key.Key) == "" {
				continue
			}
			models, err := client.fetchModelIDs(ctx, key.Key)
			if err != nil || len(models) == 0 {
				continue
			}
			for _, name := range models {
				if seen[strings.ToLower(name)] {
					continue
				}
				seen[strings.ToLower(name)] = true
				names = append(names, name)
			}
		}
		if bundle.Group.Platform == "" {
			bundle.Group.Platform = inferUpstreamPlatform(names)
		}
		for _, name := range names {
			bundle.Models = append(bundle.Models, UpstreamSyncPlazaModel{
				Name:          name,
				Platform:      bundle.Group.Platform,
				PricingStatus: upstreamSyncPricingPlaceholder,
			})
		}
	}

	if token != "" && caps.AvailableChannelsEnabled != nil && *caps.AvailableChannelsEnabled {
		if channels, err := client.fetchAvailableChannels(ctx, token); err == nil {
			if applyDiscoveredChannelPricing(up, channels) {
				up.PricingSource = upstreamSyncPricingChannels
			}
		}
	}

	sort.SliceStable(up.Bundles, func(i, j int) bool {
		return up.Bundles[i].Group.ID < up.Bundles[j].Group.ID
	})
	return up, nil
}

func mergeDiscoveredGroup(dst, src UpstreamSyncGroup) UpstreamSyncGroup {
	if dst.ID == 0 {
		dst.ID = src.ID
	}
	if dst.Name == "" {
		dst.Name = src.Name
	}
	if dst.Description == "" {
		dst.Description = src.Description
	}
	if dst.Platform == "" {
		dst.Platform = src.Platform
	}
	if dst.RateMultiplier == 0 {
		dst.RateMultiplier = src.RateMultiplier
	}
	if dst.SubscriptionType == "" {
		dst.SubscriptionType = src.SubscriptionType
	}
	dst.IsExclusive = dst.IsExclusive || src.IsExclusive
	dst.LongContextPricingEnabled = dst.LongContextPricingEnabled || src.LongContextPricingEnabled
	dst.AllowImageGeneration = dst.AllowImageGeneration || src.AllowImageGeneration
	if src.ImageRateMultiplier > 0 {
		dst.ImageRateIndependent = dst.ImageRateIndependent || src.ImageRateIndependent
		if dst.ImageRateMultiplier == 0 {
			dst.ImageRateMultiplier = src.ImageRateMultiplier
		}
	}
	if src.VideoRateMultiplier > 0 {
		dst.VideoRateIndependent = dst.VideoRateIndependent || src.VideoRateIndependent
		if dst.VideoRateMultiplier == 0 {
			dst.VideoRateMultiplier = src.VideoRateMultiplier
		}
	}
	return dst
}

func inferUpstreamPlatform(models []string) string {
	counts := map[string]int{}
	for _, name := range models {
		lower := strings.ToLower(name)
		switch {
		case strings.Contains(lower, "claude"):
			counts[PlatformAnthropic]++
		case strings.Contains(lower, "gemini"):
			counts[PlatformGemini]++
		case strings.Contains(lower, "deepseek"):
			counts[PlatformDeepseek]++
		case strings.Contains(lower, "kimi"), strings.Contains(lower, "moonshot"):
			counts[PlatformKimi]++
		case strings.Contains(lower, "glm"), strings.Contains(lower, "zhipu"):
			counts[PlatformZhipu]++
		case strings.Contains(lower, "minimax"), strings.Contains(lower, "abab"):
			counts[PlatformMiniMax]++
		case strings.Contains(lower, "grok"):
			counts[PlatformGrok]++
		default:
			counts[PlatformOpenAI]++
		}
	}
	best, n := PlatformOpenAI, 0
	for platform, count := range counts {
		if count > n {
			best, n = platform, count
		}
	}
	return best
}

func applyDiscoveredChannelPricing(up *upstreamSyncUpstream, channels []upstreamSyncDiscoveredChannel) bool {
	type priceHit struct {
		pricing  *ChannelModelPricing
		groupIDs map[int64]bool
	}
	byName := map[string]priceHit{}
	for _, ch := range channels {
		for _, section := range ch.Platforms {
			groups := map[int64]bool{}
			for _, g := range section.Groups {
				if g.ID > 0 {
					groups[g.ID] = true
				}
			}
			for _, model := range section.SupportedModels {
				if !upstreamSyncPricingUsable(model.Pricing) {
					continue
				}
				name := strings.ToLower(strings.TrimSpace(model.Name))
				if name == "" {
					continue
				}
				hit := byName[name]
				if hit.pricing == nil {
					copied := *model.Pricing
					hit.pricing = &copied
					hit.groupIDs = map[int64]bool{}
				}
				for id := range groups {
					hit.groupIDs[id] = true
				}
				byName[name] = hit
			}
		}
	}
	if len(byName) == 0 {
		return false
	}
	applied := false
	for _, bundle := range up.Bundles {
		for i := range bundle.Models {
			hit, ok := byName[strings.ToLower(bundle.Models[i].Name)]
			if !ok {
				continue
			}
			if len(hit.groupIDs) > 0 && !hit.groupIDs[bundle.Group.ID] {
				continue
			}
			bundle.Models[i].Pricing = hit.pricing
			bundle.Models[i].PricingStatus = upstreamSyncPricingChannels
			applied = true
		}
	}
	return applied
}

func (c *upstreamSyncClient) probeCapabilities(ctx context.Context) upstreamSyncCapabilities {
	var settings upstreamSyncPublicSettings
	if err := c.request(ctx, http.MethodGet, "/api/v1/settings/public", "", nil, &settings); err != nil {
		return upstreamSyncCapabilities{}
	}
	plaza := settings.ModelPlazaEnabled
	channels := settings.AvailableChannelsEnabled
	return upstreamSyncCapabilities{PlazaEnabled: &plaza, AvailableChannelsEnabled: &channels}
}

func (c *upstreamSyncClient) fetchGroupsAvailable(ctx context.Context, token string) ([]UpstreamSyncGroup, error) {
	var groups []UpstreamSyncGroup
	if err := c.request(ctx, http.MethodGet, "/api/v1/groups/available", token, nil, &groups); err != nil {
		return nil, err
	}
	return groups, nil
}

func (c *upstreamSyncClient) fetchGroupRates(ctx context.Context, token string) (map[int64]float64, error) {
	var raw map[string]float64
	if err := c.request(ctx, http.MethodGet, "/api/v1/groups/rates", token, nil, &raw); err != nil {
		return nil, err
	}
	out := make(map[int64]float64, len(raw))
	for key, rate := range raw {
		id, err := strconv.ParseInt(key, 10, 64)
		if err != nil || id <= 0 {
			continue
		}
		out[id] = rate
	}
	return out, nil
}

func (c *upstreamSyncClient) fetchAvailableChannels(ctx context.Context, token string) ([]upstreamSyncDiscoveredChannel, error) {
	var channels []upstreamSyncDiscoveredChannel
	if err := c.request(ctx, http.MethodGet, "/api/v1/channels/available", token, nil, &channels); err != nil {
		return nil, err
	}
	return channels, nil
}

func (c *upstreamSyncClient) fetchModelIDs(ctx context.Context, apiKey string) ([]string, error) {
	status, raw, err := c.requestRaw(ctx, http.MethodGet, "/v1/models", "", apiKey, nil)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, fmt.Errorf("model catalog unauthorized")
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("model catalog HTTP %d", status)
	}
	ids := parseModelCatalogIDs(raw)
	if len(ids) == 0 {
		return nil, fmt.Errorf("model catalog was empty")
	}
	sort.Strings(ids)
	return ids, nil
}

func parseModelCatalogIDs(raw []byte) []string {
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	ids := make([]string, 0, 8)
	appendID := func(id string) {
		id = strings.TrimSpace(id)
		if id != "" {
			ids = append(ids, id)
		}
	}
	if err := json.Unmarshal(raw, &envelope); err == nil && len(envelope.Data) > 0 && envelope.Data[0] == '[' {
		var models []struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(envelope.Data, &models); err == nil {
			for _, model := range models {
				appendID(model.ID)
			}
			return ids
		}
	}
	if err := json.Unmarshal(raw, &envelope); err == nil && len(envelope.Data) > 0 && envelope.Data[0] == '{' {
		var wrapped struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		// 有的站点把 OpenAI 列表再包进 {code,data}.
		var env upstreamSyncEnvelope
		if err := json.Unmarshal(raw, &env); err == nil && len(env.Data) > 0 {
			if err := json.Unmarshal(env.Data, &wrapped); err == nil {
				for _, model := range wrapped.Data {
					appendID(model.ID)
				}
				if len(ids) > 0 {
					return ids
				}
			}
			var plain []struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(env.Data, &plain); err == nil {
				for _, model := range plain {
					appendID(model.ID)
				}
			}
		}
	}
	var direct struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &direct); err == nil {
		for _, model := range direct.Data {
			appendID(model.ID)
		}
	}
	return ids
}

func (c *upstreamSyncClient) requestRaw(ctx context.Context, method, path, token, apiKey string, body any) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = strings.NewReader(string(payload))
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	} else if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, raw, nil
}

func (s *UpstreamSyncService) rememberUpstreamStatus(ctx context.Context, upstreamID string, patch *UpstreamSyncUpstreamStatus) {
	if s == nil || s.settings == nil || patch == nil || strings.TrimSpace(upstreamID) == "" {
		return
	}
	status := &UpstreamSyncStatus{Upstreams: map[string]*UpstreamSyncUpstreamStatus{}}
	if setting, err := s.settings.Get(ctx, UpstreamSyncStatusSettingKey); err == nil && setting != nil && strings.TrimSpace(setting.Value) != "" {
		_ = json.Unmarshal([]byte(setting.Value), status)
		if status.Upstreams == nil {
			status.Upstreams = map[string]*UpstreamSyncUpstreamStatus{}
		}
	}
	prev := status.Upstreams[upstreamID]
	if prev == nil {
		prev = &UpstreamSyncUpstreamStatus{}
	}
	if patch.PlazaEnabled != nil {
		prev.PlazaEnabled = patch.PlazaEnabled
	}
	if patch.AvailableChannelsEnabled != nil {
		prev.AvailableChannelsEnabled = patch.AvailableChannelsEnabled
	}
	if patch.AuthOK != nil {
		prev.AuthOK = patch.AuthOK
	}
	if patch.LastError != "" || (patch.AuthOK != nil && *patch.AuthOK) {
		prev.LastError = patch.LastError
	}
	if patch.PricingSource != "" {
		prev.PricingSource = patch.PricingSource
	}
	if patch.LastSyncAt != nil {
		prev.LastSyncAt = patch.LastSyncAt
	}
	if patch.NextRunAt != nil {
		prev.NextRunAt = patch.NextRunAt
	}
	if patch.LastSyncAt != nil {
		prev.PendingSafe = patch.PendingSafe
		prev.PendingText = patch.PendingText
		prev.PendingManual = patch.PendingManual
	}
	if patch.ReplacePendingModels {
		if patch.PendingModels == nil {
			prev.PendingModels = []UpstreamSyncPendingModel{}
		} else {
			prev.PendingModels = patch.PendingModels
		}
	}
	if patch.TouchFailure {
		prev.ConsecutiveFailures++
		prev.LastSummary = ""
		if prev.ConsecutiveFailures >= 2 {
			prev.AdminNotice = upstreamSyncFailureNotice(prev.ConsecutiveFailures, prev.LastError)
		}
	}
	if patch.TouchSuccess {
		prev.ConsecutiveFailures = 0
		prev.AdminNotice = ""
		prev.LastSummary = patch.LastSummary
	}
	if !patch.UpdatedAt.IsZero() {
		prev.UpdatedAt = patch.UpdatedAt
	} else {
		prev.UpdatedAt = time.Now()
	}
	status.Upstreams[upstreamID] = prev
	payload, err := json.Marshal(status)
	if err != nil {
		return
	}
	_ = s.settings.Set(ctx, UpstreamSyncStatusSettingKey, string(payload))
}
