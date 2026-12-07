package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func writeUpstreamEnvelope(w http.ResponseWriter, data any) {
	payload, _ := json.Marshal(map[string]any{"code": 0, "message": "ok", "data": data})
	_, _ = w.Write(payload)
}
