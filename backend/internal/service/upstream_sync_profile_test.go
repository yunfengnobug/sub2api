package service

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

type upstreamSyncMemSettings struct {
	values map[string]string
}

func (s *upstreamSyncMemSettings) Get(_ context.Context, key string) (*Setting, error) {
	if s.values == nil {
		return nil, ErrSettingNotFound
	}
	v, ok := s.values[key]
	if !ok {
		return nil, ErrSettingNotFound
	}
	return &Setting{Key: key, Value: v}, nil
}

func (s *upstreamSyncMemSettings) GetValue(_ context.Context, key string) (string, error) {
	setting, err := s.Get(context.Background(), key)
	if err != nil {
		return "", err
	}
	return setting.Value, nil
}

func (s *upstreamSyncMemSettings) Set(_ context.Context, key, value string) error {
	if s.values == nil {
		s.values = map[string]string{}
	}
	s.values[key] = value
	return nil
}

func (s *upstreamSyncMemSettings) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	out := map[string]string{}
	for _, key := range keys {
		if v, ok := s.values[key]; ok {
			out[key] = v
		}
	}
	return out, nil
}

func (s *upstreamSyncMemSettings) SetMultiple(_ context.Context, settings map[string]string) error {
	for k, v := range settings {
		_ = s.Set(context.Background(), k, v)
	}
	return nil
}

func (s *upstreamSyncMemSettings) GetAll(_ context.Context) (map[string]string, error) {
	out := map[string]string{}
	for k, v := range s.values {
		out[k] = v
	}
	return out, nil
}

func (s *upstreamSyncMemSettings) Delete(_ context.Context, key string) error {
	delete(s.values, key)
	return nil
}

type upstreamSyncPlainEncryptor struct{}

func (upstreamSyncPlainEncryptor) Encrypt(plaintext string) (string, error) {
	return "hex:" + hex.EncodeToString([]byte(plaintext)), nil
}

func (upstreamSyncPlainEncryptor) Decrypt(ciphertext string) (string, error) {
	raw, err := hex.DecodeString(stringsTrimPrefix(ciphertext, "hex:"))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func stringsTrimPrefix(s, prefix string) string {
	if len(s) >= len(prefix) && s[:len(prefix)] == prefix {
		return s[len(prefix):]
	}
	return s
}

func TestMigrateLegacyUpstreamConfigPersistsList(t *testing.T) {
	legacy, err := json.Marshal(UpstreamSyncConfig{
		BaseURL:        "https://relay.example.com",
		Email:          "operator@example.com",
		PasswordCipher: "enc:secret",
		Markup:         1.5,
	})
	require.NoError(t, err)
	settings := &upstreamSyncMemSettings{values: map[string]string{
		UpstreamSyncConfigSettingKey: string(legacy),
	}}
	svc := &UpstreamSyncService{settings: settings}

	list, err := svc.loadUpstreams(context.Background())
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, UpstreamSyncLegacyUpstreamID, list[0].ID)
	require.Equal(t, UpstreamSyncLegacyPrefix, list[0].Prefix)
	require.Equal(t, "relay.example.com", list[0].Name)
	require.Equal(t, UpstreamSyncModeManual, list[0].SyncMode)

	stored := settings.values[UpstreamSyncConfigsSettingKey]
	require.NotEmpty(t, stored)
	require.Contains(t, stored, "relay.example.com")
	// 旧键保留，回滚仍能读到原凭据。
	require.Equal(t, string(legacy), settings.values[UpstreamSyncConfigSettingKey])

	again, err := svc.loadUpstreams(context.Background())
	require.NoError(t, err)
	require.Equal(t, list[0].ID, again[0].ID)
	require.Equal(t, list[0].PasswordCipher, again[0].PasswordCipher)
}

func TestLoadUpstreamsDoesNotPersistEmptyLegacy(t *testing.T) {
	settings := &upstreamSyncMemSettings{values: map[string]string{}}
	svc := &UpstreamSyncService{settings: settings}

	list, err := svc.loadUpstreams(context.Background())
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Empty(t, list[0].BaseURL)
	_, wrote := settings.values[UpstreamSyncConfigsSettingKey]
	require.False(t, wrote)
}

func TestSaveUpstreamAcceptsAPIKeyWithoutPassword(t *testing.T) {
	settings := &upstreamSyncMemSettings{values: map[string]string{}}
	svc := &UpstreamSyncService{settings: settings, encryptor: upstreamSyncPlainEncryptor{}}
	markup := 1.5
	auto := true
	view, err := svc.SaveUpstream(context.Background(), &UpstreamSyncConfigInput{
		Name:       "Relay A",
		Prefix:     "RA",
		AdminLabel: "机房甲",
		BaseURL:    "https://relay.example.com",
		APIKeys:    []string{"sk-example"},
		Markup:     &markup,
		SyncMode:   UpstreamSyncModeDaily,
		AutoApply:  &auto,
		MarkupOverrides: []UpstreamSyncMarkupOverride{{
			Scope:  UpstreamSyncMarkupScopePlatform,
			Match:  PlatformOpenAI,
			Markup: 2,
		}},
	})
	require.NoError(t, err)
	require.True(t, view.HasAPIKey)
	require.Equal(t, 1, view.APIKeyCount)
	require.False(t, view.HasPassword)
	require.Equal(t, "机房甲", view.AdminLabel)
	require.Equal(t, UpstreamSyncModeDaily, view.SyncMode)
	require.True(t, view.AutoApply)
	stored := settings.values[UpstreamSyncConfigsSettingKey]
	require.NotContains(t, stored, "sk-example")
	require.Contains(t, stored, "hex:"+hex.EncodeToString([]byte("sk-example")))
	var saved []*UpstreamSyncConfig
	require.NoError(t, json.Unmarshal([]byte(stored), &saved))
	require.Len(t, saved, 1)
	require.Equal(t, view.ID, saved[0].ID)
}

func TestSaveUpstreamKeepsSyncModeWhenOmitted(t *testing.T) {
	settings := &upstreamSyncMemSettings{values: map[string]string{}}
	svc := &UpstreamSyncService{settings: settings, encryptor: upstreamSyncPlainEncryptor{}}
	markup := 1.5
	auto := true
	created, err := svc.SaveUpstream(context.Background(), &UpstreamSyncConfigInput{
		Name:      "Relay A",
		Prefix:    "RA",
		BaseURL:   "https://relay.example.com",
		APIKeys:   []string{"sk-example"},
		Markup:    &markup,
		SyncMode:  UpstreamSyncModeDaily,
		AutoApply: &auto,
	})
	require.NoError(t, err)

	view, err := svc.SaveUpstream(context.Background(), &UpstreamSyncConfigInput{
		ID:      created.ID,
		Name:    "Relay A",
		Prefix:  "RA",
		BaseURL: "https://relay.example.com",
		APIKeys: []string{"sk-example"},
		Markup:  &markup,
	})
	require.NoError(t, err)
	require.Equal(t, UpstreamSyncModeDaily, view.SyncMode)
	require.True(t, view.AutoApply)

	manual, err := svc.SaveUpstream(context.Background(), &UpstreamSyncConfigInput{
		ID:       created.ID,
		Name:     "Relay A",
		Prefix:   "RA",
		BaseURL:  "https://relay.example.com",
		Markup:   &markup,
		SyncMode: UpstreamSyncModeManual,
	})
	require.NoError(t, err)
	require.Equal(t, UpstreamSyncModeManual, manual.SyncMode)
}
