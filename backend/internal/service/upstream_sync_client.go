package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// upstreamSyncHTTPTimeout 单次上游请求超时。
const upstreamSyncHTTPTimeout = 60 * time.Second

// upstreamSyncMaxKeys 最多拉取的上游 key 数量（分页累加上限）。
const upstreamSyncMaxKeys = 500

// upstreamSyncClient 上游 Sub2API 站点的只读客户端。
//
// 只使用「用户态」接口：登录、我的 key 列表、模型广场、/v1/models。
// 不依赖上游管理员权限，因此普通上游账号即可完成同步。
type upstreamSyncClient struct {
	baseURL string
	client  *http.Client
}

func newUpstreamSyncClient(baseURL string) *upstreamSyncClient {
	return &upstreamSyncClient{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		client:  &http.Client{Timeout: upstreamSyncHTTPTimeout},
	}
}

// upstreamSyncEnvelope 上游统一响应包装。
type upstreamSyncEnvelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

type upstreamSyncLoginData struct {
	AccessToken string           `json:"access_token"`
	User        UpstreamSyncUser `json:"user"`
	Extra       map[string]any   `json:"-"`
}

type upstreamSyncKeysData struct {
	Items    []UpstreamSyncKey `json:"items"`
	Total    int               `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
	Pages    int               `json:"pages"`
}

type upstreamSyncPlazaData struct {
	Description string                   `json:"description"`
	Groups      []UpstreamSyncPlazaGroup `json:"groups"`
}

// request 发起一次上游请求并把 data 解码到 out。
func (c *upstreamSyncClient) request(ctx context.Context, method, path, token string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		reader = bytes.NewReader(payload)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("request %s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return fmt.Errorf("read response %s: %w", path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("upstream %s %s returned HTTP %d: %s", method, path, resp.StatusCode, truncateForError(raw))
	}

	var env upstreamSyncEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("decode response %s: %w", path, err)
	}
	if env.Code != 0 && env.Code != http.StatusOK {
		msg := strings.TrimSpace(env.Message)
		if msg == "" {
			msg = "upstream error"
		}
		return fmt.Errorf("upstream %s failed: %s", path, msg)
	}
	if out == nil {
		return nil
	}
	if len(env.Data) == 0 || string(env.Data) == "null" {
		return fmt.Errorf("upstream %s returned empty data", path)
	}
	if err := json.Unmarshal(env.Data, out); err != nil {
		return fmt.Errorf("decode %s data: %w", path, err)
	}
	return nil
}

// login 登录上游并返回访问令牌与用户信息。
func (c *upstreamSyncClient) login(ctx context.Context, email, password string) (string, *UpstreamSyncUser, error) {
	var data upstreamSyncLoginData
	if err := c.request(ctx, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email":    email,
		"password": password,
	}, &data); err != nil {
		return "", nil, err
	}
	if strings.TrimSpace(data.AccessToken) == "" {
		return "", nil, fmt.Errorf("upstream login succeeded but no access token returned")
	}
	user := data.User
	return data.AccessToken, &user, nil
}

// listKeys 分页拉取上游全部 key（含分组对象）。
func (c *upstreamSyncClient) listKeys(ctx context.Context, token string) ([]UpstreamSyncKey, error) {
	const pageSize = 100
	keys := make([]UpstreamSyncKey, 0, 16)
	for page := 1; page <= 20; page++ {
		var data upstreamSyncKeysData
		path := "/api/v1/keys?page=" + strconv.Itoa(page) + "&page_size=" + strconv.Itoa(pageSize)
		if err := c.request(ctx, http.MethodGet, path, token, nil, &data); err != nil {
			return nil, err
		}
		keys = append(keys, data.Items...)
		if len(data.Items) < pageSize || len(keys) >= upstreamSyncMaxKeys {
			break
		}
		if data.Pages > 0 && page >= data.Pages {
			break
		}
	}
	return keys, nil
}

// fetchPlaza 拉取上游模型广场（分组 + 模型 + 基准价）。
func (c *upstreamSyncClient) fetchPlaza(ctx context.Context, token string) (*upstreamSyncPlazaData, error) {
	var data upstreamSyncPlazaData
	if err := c.request(ctx, http.MethodGet, "/api/v1/model-plaza", token, nil, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// listModels 用某个上游 key 调 /v1/models，返回上游实际可用的模型 ID。
//
// 该接口是 OpenAI 兼容格式，不走统一包装，因此单独解析。
func (c *upstreamSyncClient) listModels(ctx context.Context, apiKey string) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/models", nil)
	if err != nil {
		return nil, fmt.Errorf("build models request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request /v1/models: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("read /v1/models: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("/v1/models returned HTTP %d: %s", resp.StatusCode, truncateForError(raw))
	}

	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("decode /v1/models: %w", err)
	}
	models := make([]string, 0, len(payload.Data))
	for _, m := range payload.Data {
		if id := strings.TrimSpace(m.ID); id != "" {
			models = append(models, id)
		}
	}
	return models, nil
}

// upstreamSyncAPIBaseURL 返回 OpenAI 兼容平台的 base_url（上游根域 + /v1）。
func upstreamSyncAPIBaseURL(baseURL string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmed == "" {
		return ""
	}
	if strings.HasSuffix(trimmed, "/v1") {
		return trimmed
	}
	return trimmed + "/v1"
}

// upstreamSyncAccountBaseURL 返回写入账号凭据的 base_url，按账号平台区分。
//
// 本地出站 URL 的拼法随平台不同：
//   - OpenAI 兼容平台：{base}/chat/completions，因此 base 必须是「根域 + /v1」；
//   - 原生 Anthropic 平台：{base}/v1/messages（见 buildAnthropicMessagesURL），
//     因此 base 必须是**根域**。若仍带 /v1，会拼出 /v1/v1/messages 导致上游 404。
func upstreamSyncAccountBaseURL(baseURL, platform string) string {
	if strings.EqualFold(strings.TrimSpace(platform), PlatformAnthropic) {
		trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
		if trimmed == "" {
			return ""
		}
		return strings.TrimSuffix(trimmed, "/v1")
	}
	return upstreamSyncAPIBaseURL(baseURL)
}

// upstreamSyncHost 从配置的上游地址里取出主机名，用于文案泄露检测。
func upstreamSyncHost(baseURL string) string {
	trimmed := strings.TrimSpace(baseURL)
	if trimmed == "" {
		return ""
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "https://" + trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func truncateForError(raw []byte) string {
	const limit = 240
	s := strings.TrimSpace(string(raw))
	if len(s) <= limit {
		return s
	}
	return s[:limit] + "..."
}
