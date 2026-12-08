package service

import "strings"

// upstreamSyncCustomerNameSafe 判断一段用户可见名称能否落库。
//
// 站点地址、成本、进价和加价算法都不能出现在分组名里。
func upstreamSyncCustomerNameSafe(name, baseURL string) bool {
	name = strings.TrimSpace(name)
	if name == "" || upstreamSyncTextHasURL(name) {
		return false
	}
	return len(detectUpstreamSyncLeaks(name, baseURL)) == 0
}

// upstreamSyncPreserveLocalGroupName 保留本地分组名，只在缺少配置前缀时补上。
//
// 补的是当前本地名称，不是上游原名。补完之后若会泄露上游信息，则保持原名。
func upstreamSyncPreserveLocalGroupName(prefix, localName, baseURL string) string {
	localName = strings.TrimSpace(localName)
	if localName == "" || upstreamSyncNameHasPrefix(localName, prefix) {
		return localName
	}
	ensured := upstreamSyncPrefixedName(prefix, localName)
	if !upstreamSyncCustomerNameSafe(ensured, baseURL) {
		return localName
	}
	return ensured
}

// upstreamSyncUpstreamGroupDisplayName 生成「[前缀] + 上游原名」。
//
// 上游原名为空，或结果会泄露站点、成本、加价算法时，返回不可用。
func upstreamSyncUpstreamGroupDisplayName(prefix, upstreamName, baseURL string) (string, bool) {
	upstreamName = strings.TrimSpace(upstreamName)
	if upstreamName == "" {
		return "", false
	}
	name := upstreamSyncPrefixedName(prefix, upstreamName)
	if !upstreamSyncCustomerNameSafe(name, baseURL) {
		return "", false
	}
	return name, true
}

// upstreamSyncMappedGroupName 决定已映射分组在预览里建议写入的名称。
//
// 默认保留本地名称，并只补缺失的前缀。overwrite 为 true 时才改成带前缀的上游原名。
func upstreamSyncMappedGroupName(prefix, localName, upstreamName, baseURL string, overwrite bool) string {
	preserved := upstreamSyncPreserveLocalGroupName(prefix, localName, baseURL)
	if !overwrite {
		return preserved
	}
	if rewritten, ok := upstreamSyncUpstreamGroupDisplayName(prefix, upstreamName, baseURL); ok {
		return rewritten
	}
	return preserved
}

// resolveMappedGroupUpdateName 决定一次更新实际写入的分组名。
//
// 客户端随请求带上的上游原名不会生效，除非该上游档案打开了覆盖本地分组名。
// 管理员在文案弹窗里改成一个不同的名称时，按他确认的名称写入。
// 第二个返回值表示名称来自这次人工修改。
func resolveMappedGroupUpdateName(cfg *UpstreamSyncConfig, localName, upstreamName string, decision UpstreamSyncGroupDecision) (string, bool) {
	prefix := ""
	baseURL := ""
	overwrite := false
	if cfg != nil {
		prefix = cfg.Prefix
		baseURL = cfg.BaseURL
		overwrite = cfg.OverwriteGroupNames
	}
	localName = strings.TrimSpace(localName)
	preserved := upstreamSyncPreserveLocalGroupName(prefix, localName, baseURL)
	rewritten, rewrittenOK := upstreamSyncUpstreamGroupDisplayName(prefix, upstreamName, baseURL)

	submitted := strings.TrimSpace(decision.Name)
	operatorEdited := decision.ConfirmText && submitted != "" &&
		submitted != localName &&
		submitted != preserved &&
		(!rewrittenOK || submitted != rewritten)
	if operatorEdited {
		return submitted, true
	}
	if overwrite && rewrittenOK {
		return rewritten, false
	}
	if preserved == "" {
		return localName, false
	}
	return preserved, false
}
