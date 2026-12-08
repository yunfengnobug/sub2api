package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDiscoverUpstreamPlazaOffUsesModelsAndGroupRate(t *testing.T) {
	var sawModels bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/settings/public":
			writeUpstreamEnvelope(w, map[string]any{
				"model_plaza_enabled":        false,
				"available_channels_enabled": false,
			})
		case r.URL.Path == "/api/v1/auth/login":
			writeUpstreamEnvelope(w, map[string]any{
				"access_token": "token-1",
				"user":         map[string]any{"id": 7, "email": "operator@example.com"},
			})
		case r.URL.Path == "/api/v1/keys":
			writeUpstreamEnvelope(w, map[string]any{
				"items": []any{map[string]any{
					"id": 11, "name": "primary", "key": "sk-plaza-off", "group_id": 3, "status": "active",
					"group": map[string]any{
						"id": 3, "name": "DeepSeek 通道", "platform": "deepseek", "rate_multiplier": 0.1, "status": "active",
					},
				}},
				"page": 1, "pages": 1,
			})
		case r.URL.Path == "/api/v1/model-plaza":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":404,"message":"Model plaza is not enabled"}`))
		case r.URL.Path == "/api/v1/groups/available":
			writeUpstreamEnvelope(w, []any{map[string]any{
				"id": 3, "name": "DeepSeek 通道", "platform": "deepseek", "rate_multiplier": 0.1,
			}})
		case r.URL.Path == "/api/v1/groups/rates":
			// 用户专属倍率不能覆盖分组公开倍率。
			writeUpstreamEnvelope(w, map[string]any{"3": 0.02})
		case r.URL.Path == "/v1/models":
			sawModels = true
			if r.Header.Get("Authorization") != "Bearer sk-plaza-off" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"message":"API_KEY_REQUIRED"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"deepseek-v4-pro"},{"id":"deepseek-chat"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := &UpstreamSyncService{
		settings:  &upstreamSyncMemSettings{values: map[string]string{}},
		encryptor: upstreamSyncPlainEncryptor{},
	}
	cfg := &UpstreamSyncConfig{
		ID:             "up1",
		BaseURL:        srv.URL,
		Email:          "operator@example.com",
		PasswordCipher: "hex:736563726574",
		Markup:         1.5,
	}
	up, err := svc.fetchUpstream(context.Background(), cfg)
	require.NoError(t, err)
	require.True(t, sawModels)
	require.False(t, up.PlazaEnabled)
	require.Equal(t, upstreamSyncPricingPlaceholder, up.PricingSource)
	require.Len(t, up.Bundles, 1)
	require.Equal(t, "deepseek", up.Bundles[0].Group.Platform)
	require.InDelta(t, 0.1, up.Bundles[0].Group.RateMultiplier, 1e-9)
	require.Len(t, up.Bundles[0].Models, 2)
	require.Equal(t, upstreamSyncPricingPlaceholder, up.Bundles[0].Models[0].PricingStatus)
	require.Nil(t, up.Bundles[0].Models[0].Pricing)

	var status UpstreamSyncStatus
	require.NoError(t, json.Unmarshal([]byte(svc.settings.(*upstreamSyncMemSettings).values[UpstreamSyncStatusSettingKey]), &status))
	require.NotNil(t, status.Upstreams["up1"].PlazaEnabled)
	require.False(t, *status.Upstreams["up1"].PlazaEnabled)
	require.NotNil(t, status.Upstreams["up1"].AuthOK)
	require.True(t, *status.Upstreams["up1"].AuthOK)
}

func TestDiscoverUpstreamUsesChannelPricesWhenPlazaOff(t *testing.T) {
	input := 2e-6
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/settings/public":
			writeUpstreamEnvelope(w, map[string]any{
				"model_plaza_enabled":        false,
				"available_channels_enabled": true,
			})
		case "/api/v1/auth/login":
			writeUpstreamEnvelope(w, map[string]any{"access_token": "token-1", "user": map[string]any{"id": 1}})
		case "/api/v1/keys":
			writeUpstreamEnvelope(w, map[string]any{
				"items": []any{map[string]any{
					"id": 4, "name": "img", "key": "sk-img", "group_id": 9, "status": "active",
					"group": map[string]any{"id": 9, "name": "图像", "platform": "openai", "rate_multiplier": 1, "status": "active"},
				}},
			})
		case "/api/v1/model-plaza":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":404,"message":"Model plaza is not enabled"}`))
		case "/api/v1/groups/available":
			writeUpstreamEnvelope(w, []any{})
		case "/api/v1/groups/rates":
			writeUpstreamEnvelope(w, map[string]any{})
		case "/api/v1/channels/available":
			writeUpstreamEnvelope(w, []any{map[string]any{
				"name": "images",
				"platforms": []any{map[string]any{
					"platform": "openai",
					"groups":   []any{map[string]any{"id": 9}},
					"supported_models": []any{map[string]any{
						"name": "gpt-image", "platform": "openai",
						"pricing": map[string]any{"billing_mode": "token", "input_price": input},
					}},
				}},
			}})
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"gpt-image"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := &UpstreamSyncService{encryptor: upstreamSyncPlainEncryptor{}}
	up, err := svc.fetchUpstream(context.Background(), &UpstreamSyncConfig{
		ID: "up2", BaseURL: srv.URL, Email: "operator@example.com", PasswordCipher: "hex:736563726574",
	})
	require.NoError(t, err)
	require.Equal(t, upstreamSyncPricingChannels, up.PricingSource)
	require.Len(t, up.Bundles, 1)
	require.NotNil(t, up.Bundles[0].Models[0].Pricing)
	require.True(t, upstreamSyncPricingUsable(up.Bundles[0].Models[0].Pricing))
	require.Equal(t, upstreamSyncPricingChannels, up.Bundles[0].Models[0].PricingStatus)
}

func TestDiscoverUpstreamKeepsPlazaPrices(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/settings/public":
			writeUpstreamEnvelope(w, map[string]any{"model_plaza_enabled": true, "available_channels_enabled": false})
		case "/api/v1/auth/login":
			writeUpstreamEnvelope(w, map[string]any{"access_token": "token-1", "user": map[string]any{"id": 1}})
		case "/api/v1/keys":
			writeUpstreamEnvelope(w, map[string]any{
				"items": []any{map[string]any{
					"id": 1, "name": "k", "key": "sk-plaza", "group_id": 5, "status": "active",
					"group": map[string]any{"id": 5, "name": "GPT", "platform": "openai", "rate_multiplier": 1},
				}},
			})
		case "/api/v1/model-plaza":
			writeUpstreamEnvelope(w, map[string]any{
				"groups": []any{map[string]any{
					"id": 5, "name": "GPT", "platform": "openai", "rate_multiplier": 1,
					"models": []any{map[string]any{
						"name": "gpt-4.1", "platform": "openai",
						"pricing": map[string]any{"billing_mode": "token", "input_price": 1e-6},
					}},
				}},
			})
		case "/v1/models":
			t.Errorf("plaza-on discovery must not call /v1/models")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := &UpstreamSyncService{encryptor: upstreamSyncPlainEncryptor{}}
	up, err := svc.fetchUpstream(context.Background(), &UpstreamSyncConfig{
		BaseURL: srv.URL, Email: "operator@example.com", PasswordCipher: "hex:736563726574",
	})
	require.NoError(t, err)
	require.True(t, up.PlazaEnabled)
	require.Equal(t, upstreamSyncPricingPlaza, up.PricingSource)
	require.Equal(t, "gpt-4.1", up.Bundles[0].Models[0].Name)
	require.True(t, upstreamSyncPricingUsable(up.Bundles[0].Models[0].Pricing))
}

func TestDiscoverUpstreamPlazaOffUsesAvailableGroupsWhenNoKeysExist(t *testing.T) {
	type createdKey struct {
		Name    string `json:"name"`
		GroupID int64  `json:"group_id"`
	}
	var created []createdKey
	var channelCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/settings/public":
			writeUpstreamEnvelope(w, map[string]any{
				"model_plaza_enabled":        false,
				"available_channels_enabled": false,
			})
		case "/api/v1/auth/login":
			writeUpstreamEnvelope(w, map[string]any{"access_token": "token-1", "user": map[string]any{"id": 7}})
		case "/api/v1/keys":
			if r.Method == http.MethodPost {
				if r.Header.Get("Authorization") != "Bearer token-1" {
					t.Errorf("create key must use the login session")
				}
				var body createdKey
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode create key body: %v", err)
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				created = append(created, body)
				writeUpstreamEnvelope(w, map[string]any{
					"id": body.GroupID + 100, "name": body.Name, "key": "sk-group-" + strconv.FormatInt(body.GroupID, 10),
					"group_id": body.GroupID, "status": "active",
				})
				return
			}
			writeUpstreamEnvelope(w, map[string]any{
				"items": []any{map[string]any{
					"id": 4, "name": "已有通道", "key": "sk-existing", "group_id": 4, "status": "active",
					"group": map[string]any{"id": 4, "name": "已有分组", "platform": "openai", "rate_multiplier": 1, "status": "active"},
				}},
				"page": 1, "pages": 1,
			})
		case "/api/v1/model-plaza":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":404,"message":"Model plaza is not enabled"}`))
		case "/api/v1/groups/available":
			writeUpstreamEnvelope(w, []any{
				map[string]any{"id": 3, "name": "DeepSeek 通道", "platform": "deepseek", "rate_multiplier": 0.1, "status": "active"},
				map[string]any{"id": 4, "name": "已有分组", "platform": "openai", "rate_multiplier": 1, "status": "active"},
				map[string]any{"id": 8, "name": "图像", "platform": "openai", "rate_multiplier": 1, "status": "active"},
				map[string]any{"id": 9, "name": "停用分组", "platform": "openai", "rate_multiplier": 1, "status": "disabled"},
				map[string]any{"id": 12, "name": "relay.example.com 成本 x1.5", "platform": "openai", "rate_multiplier": 1, "status": "active"},
			})
		case "/api/v1/groups/rates":
			writeUpstreamEnvelope(w, map[string]any{"3": 0.02, "99": 3})
		case "/api/v1/channels/available":
			channelCalls++
			http.NotFound(w, r)
		case "/v1/models":
			token := r.Header.Get("Authorization")
			if token == "Bearer sk-group-3" {
				_, _ = w.Write([]byte(`{"data":[{"id":"deepseek-v4"}]}`))
				return
			}
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"message":"catalog unavailable"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := &UpstreamSyncService{encryptor: upstreamSyncPlainEncryptor{}}
	cfg := &UpstreamSyncConfig{
		ID: "up-off", BaseURL: srv.URL, Email: "operator@example.com", PasswordCipher: "hex:736563726574",
		Prefix: "UP1", Markup: 1.5,
	}
	up, err := svc.fetchUpstream(context.Background(), cfg)
	require.NoError(t, err)
	require.False(t, up.PlazaEnabled)
	require.Equal(t, upstreamSyncPricingPlaceholder, up.PricingSource)
	require.Zero(t, channelCalls)

	gotIDs := make([]int64, 0, len(up.Bundles))
	byID := map[int64]*upstreamSyncBundle{}
	for _, bundle := range up.Bundles {
		gotIDs = append(gotIDs, bundle.Group.ID)
		byID[bundle.Group.ID] = bundle
	}
	require.Equal(t, []int64{3, 4, 8, 12}, gotIDs)
	require.NotContains(t, gotIDs, int64(9))
	require.NotContains(t, gotIDs, int64(99))
	require.InDelta(t, 0.1, byID[3].Group.RateMultiplier, 1e-9)
	require.Len(t, byID[3].Models, 1)
	require.Equal(t, upstreamSyncPricingPlaceholder, byID[3].Models[0].PricingStatus)
	require.Nil(t, byID[3].Models[0].Pricing)
	require.Empty(t, byID[8].Models)
	require.Len(t, byID[8].Keys, 1)
	require.Len(t, byID[4].Keys, 1)
	require.Equal(t, "sk-existing", byID[4].Keys[0].Key)

	require.Len(t, created, 3)
	createdGroups := map[int64]string{}
	for _, item := range created {
		createdGroups[item.GroupID] = item.Name
	}
	require.Equal(t, map[int64]string{
		3:  "DeepSeek 通道 #3",
		8:  "图像 #8",
		12: "通道 #12",
	}, createdGroups)

	local := &upstreamSyncLocal{
		groupByID:            map[int64]*Group{},
		channelByGroup:       map[int64]*Channel{},
		accountByID:          map[int64]*Account{},
		accountByAPIKey:      map[string]*Account{},
		accountByUpstreamKey: map[string]*Account{},
	}
	state := &UpstreamSyncState{
		Groups:   map[string]*UpstreamSyncGroupLink{},
		Accounts: map[string]*UpstreamSyncAccountLink{},
	}
	plan := &UpstreamSyncPlan{UpstreamID: cfg.ID, Prefix: cfg.Prefix}
	groupItems := map[int64]*UpstreamSyncGroupItem{}
	for _, bundle := range up.Bundles {
		item := buildGroupItem(bundle, local, state, cfg, map[int64]bool{})
		plan.Groups = append(plan.Groups, item)
		stored := plan.Groups[len(plan.Groups)-1]
		groupItems[bundle.Group.ID] = &stored
	}
	plan.Accounts = buildAccountItems(up, local, state, groupItems, cfg)
	req := buildFirstRunApply(plan, nil)
	require.Len(t, req.Groups, 4)
	for _, group := range req.Groups {
		require.Equal(t, "create", group.Action)
	}
	require.Len(t, req.Accounts, 4)
	for _, account := range req.Accounts {
		require.Equal(t, "create", account.Action)
	}
	for _, item := range plan.Accounts {
		require.NotContains(t, item.CustomerName, "example.com")
		require.NotContains(t, item.CustomerName, "成本")
		require.NotContains(t, item.CustomerName, srv.URL)
	}
}

func writeUpstreamEnvelope(w http.ResponseWriter, data any) {
	payload, _ := json.Marshal(map[string]any{"code": 0, "message": "ok", "data": data})
	_, _ = w.Write(payload)
}
