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

// createKey 在上游为指定分组补一把 Key。请求体与本仓库 POST /api/v1/keys 一致：name + group_id。
func (c *upstreamSyncClient) createKey(ctx context.Context, token, name string, groupID int64) (*UpstreamSyncKey, error) {
	var created UpstreamSyncKey
	if err := c.request(ctx, http.MethodPost, "/api/v1/keys", token, map[string]any{
		"name":     name,
		"group_id": groupID,
	}, &created); err != nil {
		return nil, err
	}
	return &created, nil
}

// fetchPlaza 拉取上游模型广场（分组 + 模型 + 基准价）。
func (c *upstreamSyncClient) fetchPlaza(ctx context.Context, token string) (*upstreamSyncPlazaData, error) {
	var data upstreamSyncPlazaData
	if err := c.request(ctx, http.MethodGet, "/api/v1/model-plaza", token, nil, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// upstreamSyncPlazaDisabled 判断错误是不是「广场没开」，而不是网络或鉴权故障。
func upstreamSyncPlazaDisabled(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "http 404") ||
		strings.Contains(msg, "not enabled") ||
		strings.Contains(msg, "model plaza")
}

// 平台相关的 base_url / User-Agent 规则见 upstream_sync_platform.go。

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
