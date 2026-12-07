package service

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/xai"
	"github.com/stretchr/testify/require"
)

// 下游用户接通后，网关按平台把路径接到账号 base_url 上。
// 这里用真实拼接函数核对：OpenAI 兼容与 Grok 必须带 /v1，
// Anthropic / Gemini / 多协议 Messages 不能把 /v1 再拼一次。
func TestUpstreamSyncEndpointReachesPlatformPaths(t *testing.T) {
	t.Parallel()

	const site = "https://relay.example.com"
	const pasted = "https://relay.example.com/v1"

	t.Run("openai chat images responses", func(t *testing.T) {
		for _, raw := range []string{site, pasted, pasted + "/"} {
			creds, _, ok := applyUpstreamSyncEndpoint(map[string]any{}, raw, PlatformOpenAI)
			require.True(t, ok)
			base := creds["base_url"].(string)
			require.Equal(t, site+"/v1", base)
			require.Equal(t, site+"/v1/chat/completions", buildOpenAIChatCompletionsURL(base))
			require.Equal(t, site+"/v1/images/generations", buildOpenAIImagesURL(base, "/v1/images/generations"))
			require.Equal(t, site+"/v1/images/edits", buildOpenAIImagesURL(base, "/v1/images/edits"))
			require.Equal(t, site+"/v1/responses", buildOpenAIResponsesURL(base))
		}
	})

	t.Run("anthropic messages stay on site root", func(t *testing.T) {
		creds, _, ok := applyUpstreamSyncEndpoint(map[string]any{}, pasted, PlatformAnthropic)
		require.True(t, ok)
		base := creds["base_url"].(string)
		require.Equal(t, site, base)
		account := &Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: creds}
		require.Equal(t, site+"/v1/messages", anthropicProtocolEndpointURL(account, base, "/v1/messages"))
		require.NotContains(t, creds, "api_protocol")
	})

	t.Run("gemini native stays on site root", func(t *testing.T) {
		creds, _, ok := applyUpstreamSyncEndpoint(map[string]any{}, pasted+"/v1beta", PlatformGemini)
		require.True(t, ok)
		base := creds["base_url"].(string)
		require.Equal(t, site, base)
		got, err := buildGeminiAIStudioModelActionURL(base, "gemini-2.5-pro", "generateContent", false)
		require.NoError(t, err)
		require.Equal(t, site+"/v1beta/models/gemini-2.5-pro:generateContent", got)
	})

	t.Run("grok appends paths onto /v1", func(t *testing.T) {
		creds, _, ok := applyUpstreamSyncEndpoint(map[string]any{}, site, PlatformGrok)
		require.True(t, ok)
		base := creds["base_url"].(string)
		require.Equal(t, site+"/v1", base)
		chat, err := xai.BuildChatCompletionsURL(base)
		require.NoError(t, err)
		require.Equal(t, site+"/v1/chat/completions", chat)
		images, err := xai.BuildImagesGenerationsURL(base)
		require.NoError(t, err)
		require.Equal(t, site+"/v1/images/generations", images)
		videos, err := xai.BuildVideosGenerationsURL(base)
		require.NoError(t, err)
		require.Equal(t, site+"/v1/videos/generations", videos)
	})

	for _, platform := range []string{PlatformDeepseek, PlatformKimi, PlatformMiniMax, PlatformZhipu} {
		t.Run(platform+" adaptive chat and messages", func(t *testing.T) {
			creds, _, ok := applyUpstreamSyncEndpoint(map[string]any{"api_key": "sk-test"}, pasted, platform)
			require.True(t, ok)
			account := &Account{Platform: platform, Type: AccountTypeAPIKey, Credentials: creds}
			require.True(t, account.IsAdaptiveAPIProtocol())
			chatBase := account.GetCNProtocolBaseURL(APIProtocolChatCompletions)
			require.Equal(t, site+"/v1", chatBase)
			require.Equal(t, site+"/v1/chat/completions", buildOpenAIChatCompletionsURL(chatBase))
			anthBase := account.GetAnthropicProtocolBaseURL()
			require.Equal(t, site, anthBase)
			require.Equal(t, site+"/v1/messages", anthropicProtocolEndpointURL(account, anthBase, "/v1/messages"))
			if platform != PlatformZhipu {
				respBase := account.GetCNProtocolBaseURL(APIProtocolResponses)
				require.Equal(t, site+"/v1", respBase)
				require.Equal(t, site+"/v1/responses", buildOpenAIResponsesURLForPlatform(platform, respBase))
			}
		})
	}
}

func TestEasyUpstreamAccountCredentialsFollowPlatform(t *testing.T) {
	t.Parallel()

	openaiCreds, notes, err := easyUpstreamAccountCredentials(PlatformOpenAI, "https://relay.example.com/v1", "sk-test", []string{"gpt-4.1"})
	require.NoError(t, err)
	require.Equal(t, "https://relay.example.com/v1", openaiCreds["base_url"])
	require.NotEmpty(t, notes)
	require.Equal(t, "https://relay.example.com/v1/chat/completions", buildOpenAIChatCompletionsURL(openaiCreds["base_url"].(string)))

	grokCreds, _, err := easyUpstreamAccountCredentials(PlatformGrok, "https://relay.example.com", "sk-test", []string{"grok-2"})
	require.NoError(t, err)
	video, err := xai.BuildVideosGenerationsURL(grokCreds["base_url"].(string))
	require.NoError(t, err)
	require.Equal(t, "https://relay.example.com/v1/videos/generations", video)

	anthCreds, _, err := easyUpstreamAccountCredentials(PlatformAnthropic, "https://relay.example.com/v1/", "sk-test", []string{"claude-sonnet"})
	require.NoError(t, err)
	require.Equal(t, "https://relay.example.com", anthCreds["base_url"])
	anthAccount := &Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: anthCreds}
	require.Equal(t, "https://relay.example.com/v1/messages", anthropicProtocolEndpointURL(anthAccount, anthCreds["base_url"].(string), "/v1/messages"))

	_, _, err = easyUpstreamAccountCredentials("not-a-platform", "https://relay.example.com", "sk-test", nil)
	require.Error(t, err)
}

func TestUpstreamSyncEndpointDriftDetectsWrongSuffix(t *testing.T) {
	t.Parallel()

	wrong := map[string]any{"base_url": "https://relay.example.com"}
	require.True(t, upstreamSyncEndpointDrift(wrong, "https://relay.example.com", PlatformOpenAI))
	require.True(t, upstreamSyncEndpointDrift(wrong, "https://relay.example.com", PlatformGrok))

	fixed, _, ok := applyUpstreamSyncEndpoint(map[string]any{}, "https://relay.example.com", PlatformOpenAI)
	require.True(t, ok)
	require.False(t, upstreamSyncEndpointDrift(fixed, "https://relay.example.com/v1", PlatformOpenAI))

	anth := map[string]any{"base_url": "https://relay.example.com/v1"}
	require.True(t, upstreamSyncEndpointDrift(anth, "https://relay.example.com", PlatformAnthropic))
}
