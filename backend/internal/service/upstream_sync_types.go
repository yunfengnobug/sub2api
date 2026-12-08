package service

import "time"

// 上游同步（Upstream Sync）模块的常量。
//
// 设计目标：管理员在后台填写上游站点（另一个 Sub2API 实例）的账号密码后，
// 可以一键或分按钮同步「分组 / 账号 / 模型 / 定价 / 模型广场」。
// 同步只做「拉取 + 生成差异 + 人工确认 + 写入」，绝不自动把上游文案落库，
// 也绝不在任何用户可见字段里写入上游域名、成本或倍率计算过程。
const (
	// UpstreamSyncConfigSettingKey 迁移前的单份上游同步配置在 settings 表中的键（只读兼容）。
	UpstreamSyncConfigSettingKey = "upstream_sync_config"
	// UpstreamSyncConfigsSettingKey 上游同步配置列表在 settings 表中的键。
	UpstreamSyncConfigsSettingKey = "upstream_sync_configs"
	// UpstreamSyncStateSettingKey 上游同步映射与快照在 settings 表中的键。
	UpstreamSyncStateSettingKey = "upstream_sync_state"
	// UpstreamSyncAccountKeyIDExtraKey 账号 extra 中记录的上游 key ID（仅管理员可见）。
	UpstreamSyncAccountKeyIDExtraKey = "upstream_sync_key_id"
	// UpstreamSyncAccountUpstreamIDExtraKey 账号 extra 中记录的来源上游 ID（仅管理员可见）。
	UpstreamSyncAccountUpstreamIDExtraKey = "upstream_sync_upstream_id"
	// UpstreamSyncAccountDeletedAtExtraKey 账号 extra 中记录的上游删除时间（仅管理员可见）。
	UpstreamSyncAccountDeletedAtExtraKey = "upstream_sync_deleted_at"
	// UpstreamSyncAccountSourceLabelExtraKey 账号 extra 中的来源标记，只给管理员看。
	UpstreamSyncAccountSourceLabelExtraKey = "upstream_sync_source_label"
	// UpstreamSyncDefaultMarkup 默认加价倍率：本地售价 = 上游成本 × markup。
	UpstreamSyncDefaultMarkup = 1.5
	// UpstreamSyncMaxMarkup 加价倍率上限，防止误填导致天价或亏损。
	UpstreamSyncMaxMarkup = 100.0
	// UpstreamSyncMinMarkup 加价倍率下限。1 表示不加价，按上游标价原样转售。
	UpstreamSyncMinMarkup = 1.0
	// UpstreamSyncModeManual 只在管理员手动预览 / 应用时同步。
	UpstreamSyncModeManual = "manual"
	// UpstreamSyncModeDaily 每天跑一次同步。
	UpstreamSyncModeDaily = "daily"
	// UpstreamSyncModeHourly 每小时跑一次同步。
	UpstreamSyncModeHourly = "hourly"
	// UpstreamSyncStatusSettingKey 各上游最近一次探测 / 同步的运行状态。
	UpstreamSyncStatusSettingKey = "upstream_sync_status"
	// UpstreamSyncMarkupScopePlatform 按平台覆盖加价倍率。
	UpstreamSyncMarkupScopePlatform = "platform"
	// UpstreamSyncMarkupScopeModel 按模型通配覆盖加价倍率。
	UpstreamSyncMarkupScopeModel = "model"
)

// UpstreamSyncAPIKeyCipher 档案里保存的上游 API Key（密文，不下发明文）。
type UpstreamSyncAPIKeyCipher struct {
	Name   string `json:"name,omitempty"`
	Cipher string `json:"cipher"`
}

// UpstreamSyncMarkupOverride 在全局加价之外，按平台或模型通配覆盖倍率。
type UpstreamSyncMarkupOverride struct {
	Scope  string  `json:"scope"`
	Match  string  `json:"match"`
	Markup float64 `json:"markup"`
}

// UpstreamSyncConfig 单个上游档案（持久化在 settings 表，密码与 API Key 为 AES-GCM 密文）。
type UpstreamSyncConfig struct {
	ID              string                       `json:"id,omitempty"`
	Name            string                       `json:"name,omitempty"`
	Prefix          string                       `json:"prefix,omitempty"`
	AdminLabel      string                       `json:"admin_label,omitempty"`
	BaseURL         string                       `json:"base_url"`
	Email           string                       `json:"email"`
	PasswordCipher  string                       `json:"password_cipher,omitempty"`
	APIKeys         []UpstreamSyncAPIKeyCipher   `json:"api_keys,omitempty"`
	Markup          float64                      `json:"markup"`
	MarkupOverrides []UpstreamSyncMarkupOverride `json:"markup_overrides,omitempty"`
	SyncMode        string                       `json:"sync_mode,omitempty"`
	AutoApply       bool                         `json:"auto_apply,omitempty"`
	// OverwriteGroupNames 为 true 时，同步已映射分组会把本地名称改成「[前缀] + 上游原名」。
	// 默认 false：保留本地名称，只给缺少前缀的名称补上前缀。
	OverwriteGroupNames bool      `json:"overwrite_group_names,omitempty"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// UpstreamSyncConfigView 返回给前端的配置（绝不下发密码或 API Key 明文）。
type UpstreamSyncConfigView struct {
	ID                  string                       `json:"id"`
	Name                string                       `json:"name"`
	Prefix              string                       `json:"prefix"`
	AdminLabel          string                       `json:"admin_label,omitempty"`
	BaseURL             string                       `json:"base_url"`
	Email               string                       `json:"email"`
	HasPassword         bool                         `json:"has_password"`
	HasAPIKey           bool                         `json:"has_api_key"`
	APIKeyCount         int                          `json:"api_key_count"`
	Markup              float64                      `json:"markup"`
	MarkupOverrides     []UpstreamSyncMarkupOverride `json:"markup_overrides,omitempty"`
	SyncMode            string                       `json:"sync_mode"`
	AutoApply           bool                         `json:"auto_apply"`
	OverwriteGroupNames bool                         `json:"overwrite_group_names"`
	UpdatedAt           time.Time                    `json:"updated_at"`
	// 运行状态（来自 upstream_sync_status，可能为空）。
	PlazaEnabled             *bool      `json:"plaza_enabled,omitempty"`
	AvailableChannelsEnabled *bool      `json:"available_channels_enabled,omitempty"`
	AuthOK                   *bool      `json:"auth_ok,omitempty"`
	LastError                string     `json:"last_error,omitempty"`
	PricingSource            string     `json:"pricing_source,omitempty"`
	LastSyncAt               *time.Time `json:"last_sync_at,omitempty"`
	NextRunAt                *time.Time `json:"next_run_at,omitempty"`
	PendingSafe              int        `json:"pending_safe,omitempty"`
	PendingText              int        `json:"pending_text,omitempty"`
	PendingManual            int        `json:"pending_manual,omitempty"`
	ConsecutiveFailures      int        `json:"consecutive_failures,omitempty"`
	AdminNotice              string     `json:"admin_notice,omitempty"`
	LastSummary              string     `json:"last_summary,omitempty"`
}

// UpstreamSyncConfigInput 保存配置的入参；Password 为空表示保留原密码。
// APIKeys 非空时替换已保存的 Key；ClearAPIKeys 为 true 时清空。
type UpstreamSyncConfigInput struct {
	ID              string                       `json:"id"`
	Name            string                       `json:"name"`
	Prefix          string                       `json:"prefix"`
	AdminLabel      string                       `json:"admin_label"`
	BaseURL         string                       `json:"base_url"`
	Email           string                       `json:"email"`
	Password        string                       `json:"password"`
	APIKeys         []string                     `json:"api_keys"`
	ClearAPIKeys    bool                         `json:"clear_api_keys"`
	Markup          *float64                     `json:"markup"`
	MarkupOverrides []UpstreamSyncMarkupOverride `json:"markup_overrides"`
	SyncMode        string                       `json:"sync_mode"`
	AutoApply       *bool                        `json:"auto_apply"`
	// OverwriteGroupNames 为空表示保留原设置。显式 false 才会关掉覆盖。
	OverwriteGroupNames *bool `json:"overwrite_group_names"`
}

// UpstreamSyncUpstreamStatus 单个上游最近一次探测与定时同步的结果。
type UpstreamSyncUpstreamStatus struct {
	PlazaEnabled             *bool                      `json:"plaza_enabled,omitempty"`
	AvailableChannelsEnabled *bool                      `json:"available_channels_enabled,omitempty"`
	AuthOK                   *bool                      `json:"auth_ok,omitempty"`
	LastError                string                     `json:"last_error,omitempty"`
	PricingSource            string                     `json:"pricing_source,omitempty"`
	LastSyncAt               *time.Time                 `json:"last_sync_at,omitempty"`
	NextRunAt                *time.Time                 `json:"next_run_at,omitempty"`
	PendingSafe              int                        `json:"pending_safe"`
	PendingText              int                        `json:"pending_text"`
	PendingManual            int                        `json:"pending_manual"`
	PendingModels            []UpstreamSyncPendingModel `json:"pending_models,omitempty"`
	ReplacePendingModels     bool                       `json:"-"`
	ConsecutiveFailures      int                        `json:"consecutive_failures,omitempty"`
	AdminNotice              string                     `json:"admin_notice,omitempty"`
	LastSummary              string                     `json:"last_summary,omitempty"`
	TouchFailure             bool                       `json:"-"`
	TouchSuccess             bool                       `json:"-"`
	UpdatedAt                time.Time                  `json:"updated_at"`
}

// UpstreamSyncStatus 全部上游的运行状态。
type UpstreamSyncStatus struct {
	Upstreams map[string]*UpstreamSyncUpstreamStatus `json:"upstreams"`
}

// UpstreamSyncState 上游同步的映射与上次快照，用于判断新增 / 修改 / 删除。
type UpstreamSyncState struct {
	LastSyncAt time.Time                           `json:"last_sync_at"`
	Groups     map[string]*UpstreamSyncGroupLink   `json:"groups"`
	Accounts   map[string]*UpstreamSyncAccountLink `json:"accounts"`
}

// UpstreamSyncGroupLink 我方分组 ↔ 上游分组的映射。
type UpstreamSyncGroupLink struct {
	UpstreamID       string  `json:"upstream_id,omitempty"`
	UpstreamGroupID  int64   `json:"upstream_group_id"`
	LocalGroupID     int64   `json:"local_group_id"`
	LocalChannelID   int64   `json:"local_channel_id"`
	UpstreamName     string  `json:"upstream_name"`
	LastUpstreamRate float64 `json:"last_upstream_rate"`
	LastMarkup       float64 `json:"last_markup"`
	ModelCount       int     `json:"model_count"`
	// MissingCount 连续多少次预览都没在上游看到这个分组。
	//
	// 上游接口抽风时单次拉不到不代表分组真被删了，因此必须连续两次才判定为消失。
	MissingCount int       `json:"missing_count,omitempty"`
	MissingSince time.Time `json:"missing_since,omitempty"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// UpstreamSyncAccountLink 我方账号 ↔ 上游 key 的映射。
type UpstreamSyncAccountLink struct {
	UpstreamID      string    `json:"upstream_id,omitempty"`
	UpstreamKeyID   int64     `json:"upstream_key_id"`
	LocalAccountID  int64     `json:"local_account_id"`
	UpstreamGroupID int64     `json:"upstream_group_id"`
	KeyFingerprint  string    `json:"key_fingerprint"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// --- 上游 DTO ---

// UpstreamSyncUser 上游登录用户信息。
type UpstreamSyncUser struct {
	ID          int64   `json:"id"`
	Email       string  `json:"email"`
	Username    string  `json:"username"`
	Role        string  `json:"role"`
	Balance     float64 `json:"balance"`
	Concurrency int     `json:"concurrency"`
}

// UpstreamSyncGroup 上游分组（取自上游 key 上的 group 对象，字段最全）。
type UpstreamSyncGroup struct {
	ID                        int64   `json:"id"`
	Name                      string  `json:"name"`
	Description               string  `json:"description"`
	Platform                  string  `json:"platform"`
	RateMultiplier            float64 `json:"rate_multiplier"`
	IsExclusive               bool    `json:"is_exclusive"`
	Status                    string  `json:"status"`
	SubscriptionType          string  `json:"subscription_type"`
	LongContextPricingEnabled bool    `json:"long_context_pricing_enabled"`
	AllowImageGeneration      bool    `json:"allow_image_generation"`
	AllowBatchImageGeneration bool    `json:"allow_batch_image_generation"`
	ImageCountBilling         bool    `json:"image_count_billing"`
	ImageRateIndependent      bool    `json:"image_rate_independent"`
	ImageRateMultiplier       float64 `json:"image_rate_multiplier"`
	VideoRateIndependent      bool    `json:"video_rate_independent"`
	VideoRateMultiplier       float64 `json:"video_rate_multiplier"`
}

// UpstreamSyncKey 上游 API Key（即我方账号的凭据来源）。
type UpstreamSyncKey struct {
	ID      int64              `json:"id"`
	Name    string             `json:"name"`
	Key     string             `json:"key"`
	GroupID int64              `json:"group_id"`
	Status  string             `json:"status"`
	Group   *UpstreamSyncGroup `json:"group"`
}

// UpstreamSyncPlazaModel 上游模型广场里的单个模型及其基准价。
//
// 注意：上游广场返回的 pricing 是「未乘分组倍率的基准价」，
// 我方渠道定价 1:1 复制基准价，再由我方分组倍率（= 上游倍率 × 加价倍率）决定实收。
type UpstreamSyncPlazaModel struct {
	Name     string               `json:"name"`
	Platform string               `json:"platform"`
	Pricing  *ChannelModelPricing `json:"pricing"`
	// PricingStatus 说明价格从哪来：plaza / channels / placeholder。
	// placeholder 表示广场和可用渠道都没有基准价，模型先列出来，等人工补价后再写入渠道。
	PricingStatus string `json:"pricing_status,omitempty"`
}

// UpstreamSyncPlazaGroup 上游模型广场里的分组条目。
type UpstreamSyncPlazaGroup struct {
	ID                        int64                    `json:"id"`
	Name                      string                   `json:"name"`
	Description               string                   `json:"description"`
	Platform                  string                   `json:"platform"`
	SubscriptionType          string                   `json:"subscription_type"`
	RateMultiplier            float64                  `json:"rate_multiplier"`
	IsExclusive               bool                     `json:"is_exclusive"`
	LongContextPricingEnabled bool                     `json:"long_context_pricing_enabled"`
	Models                    []UpstreamSyncPlazaModel `json:"models"`
}

// --- 预览（差异）DTO ---

// UpstreamSyncChange 单个字段的变更描述。
type UpstreamSyncChange struct {
	Field string `json:"field"`
	From  any    `json:"from,omitempty"`
	To    any    `json:"to,omitempty"`
}

// UpstreamSyncText 用户可见文案的确认信息。
//
// 上游原始文案只作为参考展示，默认不落库；写入前必须由管理员确认（needs_confirm）。
type UpstreamSyncText struct {
	SuggestedName        string `json:"suggested_name"`
	SuggestedDescription string `json:"suggested_description"`
	CurrentName          string `json:"current_name"`
	CurrentDescription   string `json:"current_description"`
	UpstreamName         string `json:"upstream_name"`
	UpstreamDescription  string `json:"upstream_description"`
	NeedsConfirm         bool   `json:"needs_confirm"`
}

// UpstreamSyncCandidate 未建立映射时给出的本地分组候选。
type UpstreamSyncCandidate struct {
	LocalGroupID   int64   `json:"local_group_id"`
	Name           string  `json:"name"`
	Score          float64 `json:"score"`
	Reason         string  `json:"reason"`
	IsExclusive    bool    `json:"is_exclusive"`
	Description    string  `json:"description"`
	RateMultiplier float64 `json:"rate_multiplier"`
	// HighConfidence 名称、平台或账号地址足够像同一条通道，确认接入时默认绑定而不是新建。
	HighConfidence bool `json:"high_confidence,omitempty"`
}

// UpstreamSyncGroupImpact 删除本地分组前必须展示的影响面。
//
// 删分组不是纯清理：api_keys.group_id 是 ON DELETE SET NULL（用户 key 会变孤儿），
// user_subscriptions.group_id 是 ON DELETE CASCADE（付费订阅会被删）。
type UpstreamSyncGroupImpact struct {
	APIKeyCount       int     `json:"api_key_count"`
	SubscriptionCount int     `json:"subscription_count"`
	RequestsLast30d   int64   `json:"requests_last_30d"`
	CostLast30d       float64 `json:"cost_last_30d"`
	// RequiresMigration 为 true 时，硬删必须先指定迁移目标分组。
	RequiresMigration bool `json:"requires_migration"`
}

// UpstreamSyncGroupItem 分组维度的差异条目。
type UpstreamSyncGroupItem struct {
	UpstreamGroupID  int64                    `json:"upstream_group_id"`
	Action           string                   `json:"action"` // create / update / unchanged / unmapped / disable / delete / unsupported
	Upstream         UpstreamSyncGroup        `json:"upstream"`
	Markup           float64                  `json:"markup"`
	TargetRate       float64                  `json:"target_rate"`
	CurrentRate      *float64                 `json:"current_rate"`
	LocalGroupID     *int64                   `json:"local_group_id"`
	LocalChannelID   *int64                   `json:"local_channel_id"`
	IsExclusive      bool                     `json:"is_exclusive"`
	ModelCount       int                      `json:"model_count"`
	KeyCount         int                      `json:"key_count"`
	Changes          []UpstreamSyncChange     `json:"changes"`
	Candidates       []UpstreamSyncCandidate  `json:"candidates,omitempty"`
	Text             UpstreamSyncText         `json:"text"`
	Impact           *UpstreamSyncGroupImpact `json:"impact,omitempty"`
	Warnings         []string                 `json:"warnings,omitempty"`
	PlatformVerified bool                     `json:"platform_verified"`
}

// UpstreamSyncAccountItem 账号（上游 key）维度的差异条目。
type UpstreamSyncAccountItem struct {
	UpstreamKeyID    int64                `json:"upstream_key_id"`
	Action           string               `json:"action"` // create / update / unchanged / disable / skip
	UpstreamKeyName  string               `json:"upstream_key_name"`
	UpstreamGroupID  int64                `json:"upstream_group_id"`
	UpstreamStatus   string               `json:"upstream_status"`
	LocalAccountID   *int64               `json:"local_account_id"`
	LocalAccountName string               `json:"local_account_name"`
	CustomerName     string               `json:"customer_name,omitempty"`
	SourceLabel      string               `json:"source_label,omitempty"`
	LocalGroupIDs    []int64              `json:"local_group_ids"`
	TargetGroupID    *int64               `json:"target_group_id"`
	MatchedBy        string               `json:"matched_by"`
	Changes          []UpstreamSyncChange `json:"changes"`
	Warnings         []string             `json:"warnings,omitempty"`
}

// UpstreamSyncModelItem 模型清单差异（只保留上游实际模型）。
type UpstreamSyncModelItem struct {
	UpstreamGroupID int64    `json:"upstream_group_id"`
	LocalGroupID    *int64   `json:"local_group_id"`
	LocalGroupName  string   `json:"local_group_name"`
	UpstreamCount   int      `json:"upstream_count"`
	CurrentCount    int      `json:"current_count"`
	Added           []string `json:"added"`
	Removed         []string `json:"removed"`
	Unchanged       int      `json:"unchanged"`
}

// UpstreamSyncPricingItem 定价差异（基准价 1:1 复制）。
type UpstreamSyncPricingItem struct {
	UpstreamGroupID int64                `json:"upstream_group_id"`
	LocalGroupID    *int64               `json:"local_group_id"`
	LocalGroupName  string               `json:"local_group_name"`
	ChangedModels   int                  `json:"changed_models"`
	Changes         []UpstreamSyncChange `json:"changes"`
}

// UpstreamSyncPlazaGroupPreview 同步后模型广场的预期展示。
type UpstreamSyncPlazaGroupPreview struct {
	LocalGroupID   int64   `json:"local_group_id"`
	Name           string  `json:"name"`
	Description    string  `json:"description"`
	IsExclusive    bool    `json:"is_exclusive"`
	RateMultiplier float64 `json:"rate_multiplier"`
	ModelCount     int     `json:"model_count"`
	VisiblePublic  bool    `json:"visible_public"`
}

// UpstreamSyncUpstreamInfo 上游站点概况。
type UpstreamSyncUpstreamInfo struct {
	ID            string           `json:"id"`
	Name          string           `json:"name"`
	Prefix        string           `json:"prefix"`
	BaseURL       string           `json:"base_url"`
	User          UpstreamSyncUser `json:"user"`
	KeyCount      int              `json:"key_count"`
	GroupCount    int              `json:"group_count"`
	ModelCount    int              `json:"model_count"`
	PlazaEnabled  bool             `json:"plaza_enabled"`
	PricingSource string           `json:"pricing_source,omitempty"`
}

// UpstreamSyncLocalGroupRef 本地分组引用（删除分组时选择迁移目标用）。
type UpstreamSyncLocalGroupRef struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Status   string `json:"status"`
}

// UpstreamSyncPlan 一次预览的完整差异结果。
type UpstreamSyncPlan struct {
	GeneratedAt   time.Time                       `json:"generated_at"`
	UpstreamID    string                          `json:"upstream_id"`
	Prefix        string                          `json:"prefix"`
	Upstream      UpstreamSyncUpstreamInfo        `json:"upstream"`
	Markup        float64                         `json:"markup"`
	Groups        []UpstreamSyncGroupItem         `json:"groups"`
	Accounts      []UpstreamSyncAccountItem       `json:"accounts"`
	Models        []UpstreamSyncModelItem         `json:"models"`
	Pricing       []UpstreamSyncPricingItem       `json:"pricing"`
	Plaza         []UpstreamSyncPlazaGroupPreview `json:"plaza"`
	PendingModels []UpstreamSyncPendingModel      `json:"pending_models,omitempty"`
	// LocalGroups 本地分组清单，供「删除分组前迁移 key 与订阅」时选择目标。
	LocalGroups []UpstreamSyncLocalGroupRef `json:"local_groups,omitempty"`
	Warnings    []string                    `json:"warnings,omitempty"`
}

// UpstreamSyncTestResult 连接测试结果。
type UpstreamSyncTestResult struct {
	OK         bool              `json:"ok"`
	Message    string            `json:"message"`
	User       *UpstreamSyncUser `json:"user,omitempty"`
	KeyCount   int               `json:"key_count"`
	GroupCount int               `json:"group_count"`
}

// --- 应用（写入）DTO ---

// UpstreamSyncGroupDecision 管理员对单个上游分组的处理决定。
type UpstreamSyncGroupDecision struct {
	UpstreamGroupID int64  `json:"upstream_group_id"`
	Action          string `json:"action"` // create / update / skip / disable / unlink / delete
	LocalGroupID    *int64 `json:"local_group_id"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	IsExclusive     *bool  `json:"is_exclusive"`
	SyncModels      bool   `json:"sync_models"`
	SyncPricing     bool   `json:"sync_pricing"`
	ConfirmText     bool   `json:"confirm_text"`
	// MigrateToGroupID 硬删分组前必须把绑定它的 key 与订阅迁到哪个分组。
	MigrateToGroupID *int64 `json:"migrate_to_group_id"`
}

// UpstreamSyncAccountDecision 管理员对单个上游 key 的处理决定。
type UpstreamSyncAccountDecision struct {
	UpstreamKeyID  int64  `json:"upstream_key_id"`
	Action         string `json:"action"` // create / update / skip / disable / delete
	LocalAccountID *int64 `json:"local_account_id"`
}

// UpstreamSyncApplyRequest 应用差异的请求体。
//
// 服务端会重新拉取上游数据并按决定执行，避免前端提交过期或被篡改的载荷。
type UpstreamSyncApplyRequest struct {
	UpstreamID string                        `json:"upstream_id"`
	Groups     []UpstreamSyncGroupDecision   `json:"groups"`
	Accounts   []UpstreamSyncAccountDecision `json:"accounts"`
	DryRun     bool                          `json:"dry_run"`
	// SmokeTest 是否对本次新建的账号做一次性冒烟验证（默认开）。
	//
	// 指针用于区分「未传」与「显式关闭」：未传时按开启处理。
	SmokeTest *bool `json:"smoke_test"`
}

// UpstreamSyncVerification 单个账号的冒烟验证结果。
type UpstreamSyncVerification struct {
	LocalAccountID int64   `json:"local_account_id"`
	AccountName    string  `json:"account_name"`
	Platform       string  `json:"platform"`
	Model          string  `json:"model"`
	OK             bool    `json:"ok"`
	HTTPStatus     int     `json:"http_status"`
	Message        string  `json:"message,omitempty"`
	CostUSD        float64 `json:"cost_usd"`
}

// UpstreamSyncApplyOutcome 单条决定的执行结果。
type UpstreamSyncApplyOutcome struct {
	ID      string `json:"id"`
	Action  string `json:"action"`
	Status  string `json:"status"` // applied / skipped / failed
	LocalID *int64 `json:"local_id,omitempty"`
	Message string `json:"message,omitempty"`
}

// UpstreamSyncApplyResult 应用结果。
type UpstreamSyncApplyResult struct {
	DryRun        bool                       `json:"dry_run"`
	Groups        []UpstreamSyncApplyOutcome `json:"groups"`
	Accounts      []UpstreamSyncApplyOutcome `json:"accounts"`
	Verifications []UpstreamSyncVerification `json:"verifications,omitempty"`
	SmokeTestCost float64                    `json:"smoke_test_cost_usd"`
	Warnings      []string                   `json:"warnings,omitempty"`
	Errors        []string                   `json:"errors,omitempty"`
}

// UpstreamSyncPriceTextRequest 生成「我方价格文案」的请求。
type UpstreamSyncPriceTextRequest struct {
	UpstreamID      string   `json:"upstream_id"`
	UpstreamGroupID int64    `json:"upstream_group_id"`
	Markup          *float64 `json:"markup"`
}

// UpstreamSyncPriceTextResponse 生成结果。
type UpstreamSyncPriceTextResponse struct {
	Description string `json:"description"`
}
