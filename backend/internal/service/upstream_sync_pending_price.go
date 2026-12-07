package service

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"math"
	"sort"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// 待核价录入。
//
// 广场关闭且没有可用渠道价时，模型只列出来，不把空价或 0 价写入渠道。
// 管理员在这里按模型粘贴标价，预览后再写入对应渠道的标价。
// 写入的是渠道标价，分组倍率保持不变（本站加价已经在分组倍率里）。

const upstreamSyncPricePerMillion = 1_000_000.0

// UpstreamSyncPendingModel 一个还没有可用标价的模型。
type UpstreamSyncPendingModel struct {
	Model             string `json:"model"`
	Platform          string `json:"platform,omitempty"`
	UpstreamGroupID   int64  `json:"upstream_group_id"`
	UpstreamGroupName string `json:"upstream_group_name,omitempty"`
	LocalGroupID      *int64 `json:"local_group_id,omitempty"`
	LocalChannelID    *int64 `json:"local_channel_id,omitempty"`
	LocalGroupName    string `json:"local_group_name,omitempty"`
	Writable          bool   `json:"writable"`
}

// UpstreamSyncPendingPriceList 某个上游当前的待核价模型。
type UpstreamSyncPendingPriceList struct {
	UpstreamID    string                     `json:"upstream_id"`
	PricingSource string                     `json:"pricing_source,omitempty"`
	Models        []UpstreamSyncPendingModel `json:"models"`
}

// UpstreamSyncPendingPriceRow 一条粘贴价格的预览或写入结果。
type UpstreamSyncPendingPriceRow struct {
	Model           string   `json:"model"`
	Platform        string   `json:"platform,omitempty"`
	UpstreamGroupID int64    `json:"upstream_group_id,omitempty"`
	LocalGroupName  string   `json:"local_group_name,omitempty"`
	LocalChannelID  int64    `json:"local_channel_id,omitempty"`
	Status          string   `json:"status"`
	Message         string   `json:"message,omitempty"`
	BillingMode     string   `json:"billing_mode,omitempty"`
	InputPrice      *float64 `json:"input_price,omitempty"`
	OutputPrice     *float64 `json:"output_price,omitempty"`
	PerRequestPrice *float64 `json:"per_request_price,omitempty"`
}

// UpstreamSyncPendingPricePreview 粘贴价格的预览。写入接口复用同一结构，并填上 Applied。
type UpstreamSyncPendingPricePreview struct {
	Rows     []UpstreamSyncPendingPriceRow `json:"rows"`
	Writable int                           `json:"writable"`
	Rejected int                           `json:"rejected"`
	Applied  int                           `json:"applied,omitempty"`
}

type pendingPriceDraft struct {
	Model                string
	BillingMode          string
	InputPrice           *float64
	OutputPrice          *float64
	CacheWritePrice      *float64
	CacheReadPrice       *float64
	ImageInputPrice      *float64
	ImageOutputPrice     *float64
	PerRequestPrice      *float64
	InputPerMillion      *float64
	OutputPerMillion     *float64
	CacheWritePerMillion *float64
	CacheReadPerMillion  *float64
	CostInput            *float64
	CostOutput           *float64
	CostPerRequest       *float64
}

// ListPendingPrices 返回最近一次预览记下的待核价模型，不再次请求上游。
func (s *UpstreamSyncService) ListPendingPrices(ctx context.Context, upstreamID string) (*UpstreamSyncPendingPriceList, error) {
	cfg, err := s.resolveUpstream(ctx, upstreamID)
	if err != nil {
		return nil, err
	}
	status := s.loadUpstreamStatus(ctx)
	out := &UpstreamSyncPendingPriceList{
		UpstreamID: cfg.ID,
		Models:     []UpstreamSyncPendingModel{},
	}
	if status != nil && status.Upstreams != nil && status.Upstreams[cfg.ID] != nil {
		current := status.Upstreams[cfg.ID]
		out.PricingSource = current.PricingSource
		if len(current.PendingModels) > 0 {
			out.Models = append(out.Models, current.PendingModels...)
		}
	}
	return out, nil
}

// PreviewPendingPrices 把粘贴的 JSON 对上待核价模型，说明将写入哪些渠道标价。
func (s *UpstreamSyncService) PreviewPendingPrices(ctx context.Context, upstreamID, document string) (*UpstreamSyncPendingPricePreview, error) {
	cfg, drafts, models, err := s.preparePendingPrices(ctx, upstreamID, document)
	if err != nil {
		return nil, err
	}
	return buildPendingPricePreview(cfg, models, drafts), nil
}

// ApplyPendingPrices 把预览通过的标价写入对应渠道。空价和 0 价不会写入。
func (s *UpstreamSyncService) ApplyPendingPrices(ctx context.Context, upstreamID, document string) (*UpstreamSyncPendingPricePreview, error) {
	cfg, drafts, models, err := s.preparePendingPrices(ctx, upstreamID, document)
	if err != nil {
		return nil, err
	}
	preview := buildPendingPricePreview(cfg, models, drafts)
	if preview.Writable == 0 {
		return preview, infraerrors.BadRequest("UPSTREAM_SYNC_PENDING_PRICE_EMPTY", "没有可以写入的标价")
	}
	if s.channelSvc == nil || s.channelRepo == nil || s.admin == nil {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_CHANNEL_UNAVAILABLE", "渠道服务不可用")
	}
	local, err := s.loadLocal(ctx)
	if err != nil {
		return nil, err
	}

	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	type writeOp struct {
		index   int
		pricing ChannelModelPricing
	}
	grouped := map[int64][]writeOp{}
	for i := range preview.Rows {
		row := preview.Rows[i]
		if row.Status != "write" || row.LocalChannelID <= 0 {
			continue
		}
		draft, ok := draftForModel(drafts, row.Model)
		if !ok {
			preview.Rows[i].Status = "invalid"
			preview.Rows[i].Message = "价格为空或为 0，已拒绝"
			preview.Writable--
			preview.Rejected++
			continue
		}
		pricing, err := draft.pricing()
		if err != nil || !upstreamSyncPricingUsable(&pricing) {
			preview.Rows[i].Status = "invalid"
			preview.Rows[i].Message = "价格为空或为 0，已拒绝"
			preview.Writable--
			preview.Rejected++
			continue
		}
		pricing.Platform = row.Platform
		stored := upstreamSyncStoredPricing(cfg, UpstreamSyncPlazaModel{
			Name:     row.Model,
			Platform: row.Platform,
			Pricing:  &pricing,
		}, row.Platform)
		if !upstreamSyncPricingUsable(&stored) {
			preview.Rows[i].Status = "invalid"
			preview.Rows[i].Message = "价格为空或为 0，已拒绝"
			preview.Writable--
			preview.Rejected++
			continue
		}
		grouped[row.LocalChannelID] = append(grouped[row.LocalChannelID], writeOp{index: i, pricing: stored})
	}

	written := map[pendingModelKey]bool{}
	for channelID, ops := range grouped {
		channel := findLocalChannel(local, channelID)
		if channel == nil {
			for _, op := range ops {
				preview.Rows[op.index].Status = "failed"
				preview.Rows[op.index].Message = "找不到对应渠道"
				preview.Writable--
				preview.Rejected++
			}
			continue
		}
		additions := make([]ChannelModelPricing, 0, len(ops))
		for _, op := range ops {
			additions = append(additions, op.pricing)
		}
		merged := mergePendingListPrices(channel.ModelPricing, additions)
		mapping := buildIdentityMapping(merged)
		if _, err := s.channelSvc.Update(ctx, channel.ID, &UpdateChannelInput{
			ModelPricing: &merged,
			ModelMapping: mapping,
		}); err != nil {
			for _, op := range ops {
				preview.Rows[op.index].Status = "failed"
				preview.Rows[op.index].Message = "写入渠道标价失败"
				preview.Writable--
				preview.Rejected++
			}
			continue
		}
		for _, op := range ops {
			preview.Rows[op.index].Status = "applied"
			preview.Rows[op.index].Message = "已写入渠道标价"
			preview.Applied++
			written[pendingModelKey{model: strings.ToLower(preview.Rows[op.index].Model), groupID: preview.Rows[op.index].UpstreamGroupID}] = true
		}
	}
	if preview.Applied > 0 {
		s.dropWrittenPendingModels(ctx, cfg.ID, models, written)
	}
	return preview, nil
}

func (s *UpstreamSyncService) preparePendingPrices(ctx context.Context, upstreamID, document string) (*UpstreamSyncConfig, map[string]pendingPriceDraft, []UpstreamSyncPendingModel, error) {
	cfg, err := s.resolveUpstream(ctx, upstreamID)
	if err != nil {
		return nil, nil, nil, err
	}
	drafts, err := parsePendingPriceDocument(document)
	if err != nil {
		return nil, nil, nil, err
	}
	list, err := s.ListPendingPrices(ctx, cfg.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	return cfg, drafts, list.Models, nil
}

func (s *UpstreamSyncService) dropWrittenPendingModels(ctx context.Context, upstreamID string, models []UpstreamSyncPendingModel, written map[pendingModelKey]bool) {
	kept := make([]UpstreamSyncPendingModel, 0, len(models))
	for _, model := range models {
		if written[pendingModelKey{model: strings.ToLower(model.Model), groupID: model.UpstreamGroupID}] {
			continue
		}
		kept = append(kept, model)
	}
	s.rememberUpstreamStatus(ctx, upstreamID, &UpstreamSyncUpstreamStatus{
		ReplacePendingModels: true,
		PendingModels:        kept,
	})
}

type pendingModelKey struct {
	model   string
	groupID int64
}

func collectUpstreamSyncPendingModels(up *upstreamSyncUpstream, plan *UpstreamSyncPlan) []UpstreamSyncPendingModel {
	if up == nil {
		return []UpstreamSyncPendingModel{}
	}
	byGroup := map[int64]UpstreamSyncGroupItem{}
	if plan != nil {
		for _, item := range plan.Groups {
			byGroup[item.UpstreamGroupID] = item
		}
	}
	out := make([]UpstreamSyncPendingModel, 0)
	for _, bundle := range up.Bundles {
		if bundle == nil {
			continue
		}
		item := byGroup[bundle.Group.ID]
		for _, model := range bundle.Models {
			if upstreamSyncPricingUsable(model.Pricing) {
				continue
			}
			name := strings.TrimSpace(model.Name)
			if name == "" {
				continue
			}
			platform := strings.TrimSpace(model.Platform)
			if platform == "" {
				platform = strings.TrimSpace(bundle.Group.Platform)
			}
			row := UpstreamSyncPendingModel{
				Model:             name,
				Platform:          platform,
				UpstreamGroupID:   bundle.Group.ID,
				UpstreamGroupName: strings.TrimSpace(bundle.Group.Name),
				LocalGroupName:    firstNonEmpty(item.Text.CurrentName, item.Text.SuggestedName),
			}
			if item.LocalGroupID != nil {
				id := *item.LocalGroupID
				row.LocalGroupID = &id
			}
			if item.LocalChannelID != nil && *item.LocalChannelID > 0 {
				id := *item.LocalChannelID
				row.LocalChannelID = &id
				row.Writable = true
			}
			out = append(out, row)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Model != out[j].Model {
			return out[i].Model < out[j].Model
		}
		return out[i].UpstreamGroupID < out[j].UpstreamGroupID
	})
	return out
}

func buildPendingPricePreview(cfg *UpstreamSyncConfig, models []UpstreamSyncPendingModel, drafts map[string]pendingPriceDraft) *UpstreamSyncPendingPricePreview {
	preview := &UpstreamSyncPendingPricePreview{Rows: []UpstreamSyncPendingPriceRow{}}
	if drafts == nil {
		drafts = map[string]pendingPriceDraft{}
	}
	pendingByModel := map[string][]UpstreamSyncPendingModel{}
	for _, model := range models {
		key := strings.ToLower(strings.TrimSpace(model.Model))
		if key == "" {
			continue
		}
		pendingByModel[key] = append(pendingByModel[key], model)
	}
	names := make([]string, 0, len(drafts))
	for name := range drafts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		draft := drafts[name]
		matches := pendingByModel[strings.ToLower(name)]
		if len(matches) == 0 {
			preview.Rows = append(preview.Rows, UpstreamSyncPendingPriceRow{
				Model:   name,
				Status:  "unknown_model",
				Message: "不在待核价列表里",
			})
			preview.Rejected++
			continue
		}
		pricing, err := draft.pricing()
		for _, match := range matches {
			row := UpstreamSyncPendingPriceRow{
				Model:           match.Model,
				Platform:        match.Platform,
				UpstreamGroupID: match.UpstreamGroupID,
				LocalGroupName:  match.LocalGroupName,
			}
			if match.LocalChannelID != nil {
				row.LocalChannelID = *match.LocalChannelID
			}
			if err != nil {
				row.Status = "invalid"
				row.Message = upstreamSyncErrorMessage(err)
				preview.Rejected++
				preview.Rows = append(preview.Rows, row)
				continue
			}
			stored := upstreamSyncStoredPricing(cfg, UpstreamSyncPlazaModel{
				Name:     match.Model,
				Platform: match.Platform,
				Pricing:  &pricing,
			}, match.Platform)
			if !upstreamSyncPricingUsable(&stored) {
				row.Status = "invalid"
				row.Message = "价格为空或为 0，已拒绝"
				preview.Rejected++
				preview.Rows = append(preview.Rows, row)
				continue
			}
			row.BillingMode = string(stored.BillingMode)
			row.InputPrice = stored.InputPrice
			row.OutputPrice = stored.OutputPrice
			row.PerRequestPrice = stored.PerRequestPrice
			if !match.Writable || row.LocalChannelID <= 0 {
				row.Status = "missing_channel"
				row.Message = "还没有对应渠道，请先绑定分组"
				preview.Rejected++
				preview.Rows = append(preview.Rows, row)
				continue
			}
			row.Status = "write"
			row.Message = "将写入渠道标价"
			preview.Writable++
			preview.Rows = append(preview.Rows, row)
		}
	}
	return preview
}

func draftForModel(drafts map[string]pendingPriceDraft, model string) (pendingPriceDraft, bool) {
	if draft, ok := drafts[model]; ok {
		return draft, true
	}
	for name, draft := range drafts {
		if strings.EqualFold(name, model) {
			return draft, true
		}
	}
	return pendingPriceDraft{}, false
}

func mergePendingListPrices(existing, additions []ChannelModelPricing) []ChannelModelPricing {
	out := append([]ChannelModelPricing(nil), existing...)
	for _, add := range additions {
		if len(add.Models) == 0 {
			continue
		}
		target := strings.ToLower(add.Models[0])
		replaced := false
		for i := range out {
			index := -1
			for n, name := range out[i].Models {
				if strings.EqualFold(name, target) {
					index = n
					break
				}
			}
			if index < 0 {
				continue
			}
			if len(out[i].Models) == 1 {
				add.ID = out[i].ID
				add.ChannelID = out[i].ChannelID
				add.CreatedAt = out[i].CreatedAt
				out[i] = add
			} else {
				models := append([]string(nil), out[i].Models...)
				out[i].Models = append(models[:index], models[index+1:]...)
				out = append(out, add)
			}
			replaced = true
			break
		}
		if !replaced {
			out = append(out, add)
		}
	}
	return out
}

func upstreamSyncErrorMessage(err error) string {
	var app *infraerrors.ApplicationError
	if stderrors.As(err, &app) && app != nil && strings.TrimSpace(app.Message) != "" {
		return app.Message
	}
	return "价格无法使用"
}

func findLocalChannel(local *upstreamSyncLocal, id int64) *Channel {
	if local == nil || id <= 0 {
		return nil
	}
	for i := range local.channels {
		if local.channels[i].ID == id {
			return &local.channels[i]
		}
	}
	return nil
}

func parsePendingPriceDocument(raw string) (map[string]pendingPriceDraft, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_PENDING_PRICE_EMPTY", "请粘贴或导入价格 JSON")
	}
	var probe any
	if err := json.Unmarshal([]byte(raw), &probe); err != nil {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_PENDING_PRICE_INVALID", "价格 JSON 无法解析")
	}
	switch typed := probe.(type) {
	case []any:
		return draftsFromArray(typed)
	case map[string]any:
		if models, ok := typed["models"]; ok {
			list, ok := models.([]any)
			if !ok {
				return nil, infraerrors.BadRequest("UPSTREAM_SYNC_PENDING_PRICE_INVALID", "models 必须是数组")
			}
			return draftsFromArray(list)
		}
		if isPriceObject(typed) {
			draft, err := draftFromMap("", typed)
			if err != nil {
				return nil, err
			}
			out := map[string]pendingPriceDraft{}
			if err := acceptPendingPriceDraft(out, draft); err != nil {
				return nil, err
			}
			return out, nil
		}
		out := map[string]pendingPriceDraft{}
		for name, value := range typed {
			body, ok := value.(map[string]any)
			if !ok {
				return nil, infraerrors.BadRequest("UPSTREAM_SYNC_PENDING_PRICE_INVALID", "每个模型的价格必须是对象")
			}
			draft, err := draftFromMap(name, body)
			if err != nil {
				return nil, err
			}
			if err := acceptPendingPriceDraft(out, draft); err != nil {
				return nil, err
			}
		}
		if len(out) == 0 {
			return nil, infraerrors.BadRequest("UPSTREAM_SYNC_PENDING_PRICE_EMPTY", "请至少填写一个模型的标价")
		}
		return out, nil
	default:
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_PENDING_PRICE_INVALID", "价格 JSON 必须是对象或数组")
	}
}

func draftsFromArray(list []any) (map[string]pendingPriceDraft, error) {
	if len(list) == 0 {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_PENDING_PRICE_EMPTY", "请至少填写一个模型的标价")
	}
	out := map[string]pendingPriceDraft{}
	for _, item := range list {
		body, ok := item.(map[string]any)
		if !ok {
			return nil, infraerrors.BadRequest("UPSTREAM_SYNC_PENDING_PRICE_INVALID", "每个模型的价格必须是对象")
		}
		draft, err := draftFromMap("", body)
		if err != nil {
			return nil, err
		}
		if err := acceptPendingPriceDraft(out, draft); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func acceptPendingPriceDraft(out map[string]pendingPriceDraft, draft pendingPriceDraft) error {
	if _, exists := out[draft.Model]; exists {
		return infraerrors.BadRequest("UPSTREAM_SYNC_PENDING_PRICE_INVALID", "模型 "+draft.Model+" 重复")
	}
	if _, err := draft.pricing(); err != nil {
		return err
	}
	out[draft.Model] = draft
	return nil
}

func isPriceObject(body map[string]any) bool {
	_, hasModel := body["model"]
	_, hasName := body["name"]
	if !hasModel && !hasName {
		return false
	}
	for _, key := range pendingPriceFieldNames {
		if _, ok := body[key]; ok {
			return true
		}
	}
	return false
}

var pendingPriceFieldNames = []string{
	"billing_mode", "input_price", "output_price", "cache_write_price", "cache_read_price",
	"image_input_price", "image_output_price", "per_request_price",
	"input_per_million", "output_per_million", "cache_write_per_million", "cache_read_per_million",
	"cost_input", "cost_output", "cost_per_request",
}

func draftFromMap(name string, body map[string]any) (pendingPriceDraft, error) {
	model := strings.TrimSpace(name)
	if model == "" {
		model = strings.TrimSpace(stringField(body, "model"))
	}
	if model == "" {
		model = strings.TrimSpace(stringField(body, "name"))
	}
	if model == "" {
		return pendingPriceDraft{}, infraerrors.BadRequest("UPSTREAM_SYNC_PENDING_PRICE_INVALID", "每条价格都要有模型名")
	}
	draft := pendingPriceDraft{Model: model, BillingMode: strings.TrimSpace(stringField(body, "billing_mode"))}
	var err error
	if draft.InputPrice, err = optionalPrice(body, "input_price"); err != nil {
		return pendingPriceDraft{}, err
	}
	if draft.OutputPrice, err = optionalPrice(body, "output_price"); err != nil {
		return pendingPriceDraft{}, err
	}
	if draft.CacheWritePrice, err = optionalPrice(body, "cache_write_price"); err != nil {
		return pendingPriceDraft{}, err
	}
	if draft.CacheReadPrice, err = optionalPrice(body, "cache_read_price"); err != nil {
		return pendingPriceDraft{}, err
	}
	if draft.ImageInputPrice, err = optionalPrice(body, "image_input_price"); err != nil {
		return pendingPriceDraft{}, err
	}
	if draft.ImageOutputPrice, err = optionalPrice(body, "image_output_price"); err != nil {
		return pendingPriceDraft{}, err
	}
	if draft.PerRequestPrice, err = optionalPrice(body, "per_request_price"); err != nil {
		return pendingPriceDraft{}, err
	}
	if draft.InputPerMillion, err = optionalPrice(body, "input_per_million"); err != nil {
		return pendingPriceDraft{}, err
	}
	if draft.OutputPerMillion, err = optionalPrice(body, "output_per_million"); err != nil {
		return pendingPriceDraft{}, err
	}
	if draft.CacheWritePerMillion, err = optionalPrice(body, "cache_write_per_million"); err != nil {
		return pendingPriceDraft{}, err
	}
	if draft.CacheReadPerMillion, err = optionalPrice(body, "cache_read_per_million"); err != nil {
		return pendingPriceDraft{}, err
	}
	if draft.CostInput, err = optionalPrice(body, "cost_input"); err != nil {
		return pendingPriceDraft{}, err
	}
	if draft.CostOutput, err = optionalPrice(body, "cost_output"); err != nil {
		return pendingPriceDraft{}, err
	}
	if draft.CostPerRequest, err = optionalPrice(body, "cost_per_request"); err != nil {
		return pendingPriceDraft{}, err
	}
	return draft, nil
}

func (d pendingPriceDraft) pricing() (ChannelModelPricing, error) {
	input, err := resolveTokenPrice(d.InputPrice, firstPrice(d.InputPerMillion, d.CostInput), "input_price")
	if err != nil {
		return ChannelModelPricing{}, err
	}
	output, err := resolveTokenPrice(d.OutputPrice, firstPrice(d.OutputPerMillion, d.CostOutput), "output_price")
	if err != nil {
		return ChannelModelPricing{}, err
	}
	cacheWrite, err := resolveTokenPrice(d.CacheWritePrice, d.CacheWritePerMillion, "cache_write_price")
	if err != nil {
		return ChannelModelPricing{}, err
	}
	cacheRead, err := resolveTokenPrice(d.CacheReadPrice, d.CacheReadPerMillion, "cache_read_price")
	if err != nil {
		return ChannelModelPricing{}, err
	}
	perRequest := d.PerRequestPrice
	if perRequest == nil {
		perRequest = d.CostPerRequest
	} else if d.CostPerRequest != nil {
		return ChannelModelPricing{}, infraerrors.BadRequest("UPSTREAM_SYNC_PENDING_PRICE_INVALID", "per_request_price 不能和 cost_per_request 同时填写")
	}
	mode := BillingMode(strings.ToLower(strings.TrimSpace(d.BillingMode)))
	if mode == "" {
		if perRequest != nil && input == nil && output == nil {
			mode = BillingModePerRequest
		} else {
			mode = BillingModeToken
		}
	}
	switch mode {
	case BillingModeToken, BillingModePerRequest, BillingModeImage, BillingModeVideo:
	default:
		return ChannelModelPricing{}, infraerrors.BadRequest("UPSTREAM_SYNC_PENDING_PRICE_INVALID", "不支持的计费方式")
	}
	pricing := ChannelModelPricing{
		Models:           []string{d.Model},
		BillingMode:      mode,
		InputPrice:       input,
		OutputPrice:      output,
		CacheWritePrice:  cacheWrite,
		CacheReadPrice:   cacheRead,
		ImageInputPrice:  d.ImageInputPrice,
		ImageOutputPrice: d.ImageOutputPrice,
		PerRequestPrice:  perRequest,
	}
	if !upstreamSyncPricingUsable(&pricing) {
		return ChannelModelPricing{}, infraerrors.BadRequest("UPSTREAM_SYNC_PENDING_PRICE_ZERO", "价格为空或为 0，已拒绝")
	}
	return pricing, nil
}

func resolveTokenPrice(perToken, perMillion *float64, field string) (*float64, error) {
	if perToken != nil && perMillion != nil {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_PENDING_PRICE_INVALID", field+" 不能同时填写每 token 和每百万 token")
	}
	if perMillion == nil {
		return perToken, nil
	}
	value := *perMillion / upstreamSyncPricePerMillion
	return &value, nil
}

func firstPrice(values ...*float64) *float64 {
	for _, value := range values {
		if value != nil {
			return value
		}
	}
	return nil
}

func optionalPrice(body map[string]any, key string) (*float64, error) {
	raw, ok := body[key]
	if !ok || raw == nil {
		return nil, nil
	}
	value, ok := floatFromJSON(raw)
	if !ok || math.IsNaN(value) || math.IsInf(value, 0) {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_PENDING_PRICE_INVALID", key+" 不是有效数字")
	}
	if value <= 0 {
		return nil, infraerrors.BadRequest("UPSTREAM_SYNC_PENDING_PRICE_ZERO", key+" 不能为 0")
	}
	return &value, nil
}

func floatFromJSON(raw any) (float64, bool) {
	switch typed := raw.(type) {
	case float64:
		return typed, true
	case json.Number:
		value, err := typed.Float64()
		return value, err == nil
	case string:
		var value float64
		if err := json.Unmarshal([]byte(strings.TrimSpace(typed)), &value); err != nil {
			return 0, false
		}
		return value, true
	default:
		return 0, false
	}
}

func stringField(body map[string]any, key string) string {
	raw, ok := body[key]
	if !ok || raw == nil {
		return ""
	}
	text, ok := raw.(string)
	if !ok {
		return ""
	}
	return text
}
