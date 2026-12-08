package service

import "strings"

// upstreamSyncAutoCounts 把自动改价和待确认文案分开计数。
// 倍率与标价仍会写入。描述保持原样。分组名只补缺失前缀，除非档案选择覆盖。
type upstreamSyncAutoCounts struct {
	AutoPrice   int
	PendingText int
	Manual      int
}

// buildSafeAutoApply 选出可以自动写入的差异。
//
// 可以自动做的：已映射分组的倍率与标价、有标价的新模型、Key 轮换和地址修正。
// 描述不覆盖。分组名默认保留本地名称，只补缺失的前缀；只有档案打开了覆盖本地分组名，才会改成带前缀的上游原名。
// 下线模型、新建、删除、停用、未适配平台和新账号仍留给人工。
func buildSafeAutoApply(plan *UpstreamSyncPlan) (*UpstreamSyncApplyRequest, upstreamSyncAutoCounts) {
	off := false
	req := &UpstreamSyncApplyRequest{SmokeTest: &off}
	if plan == nil {
		return req, upstreamSyncAutoCounts{}
	}
	req.UpstreamID = plan.UpstreamID

	added := map[int64]int{}
	removed := map[int64]int{}
	for _, item := range plan.Models {
		added[item.UpstreamGroupID] = len(item.Added)
		removed[item.UpstreamGroupID] = len(item.Removed)
	}
	pricingChanged := map[int64]bool{}
	for _, item := range plan.Pricing {
		if item.ChangedModels > 0 {
			pricingChanged[item.UpstreamGroupID] = true
		}
	}

	var counts upstreamSyncAutoCounts
	for _, item := range plan.Groups {
		switch item.Action {
		case "update", "unchanged":
			if item.LocalGroupID == nil {
				counts.Manual++
				continue
			}
			syncModels := added[item.UpstreamGroupID] > 0 && removed[item.UpstreamGroupID] == 0
			syncPricing := pricingChanged[item.UpstreamGroupID] || item.Action == "update"
			if item.Action == "unchanged" && !syncModels && !syncPricing {
				continue
			}
			name := strings.TrimSpace(item.Text.SuggestedName)
			if name == "" {
				name = strings.TrimSpace(item.Text.CurrentName)
			}
			req.Groups = append(req.Groups, UpstreamSyncGroupDecision{
				UpstreamGroupID: item.UpstreamGroupID,
				Action:          "update",
				LocalGroupID:    item.LocalGroupID,
				Name:            name,
				Description:     item.Text.CurrentDescription,
				SyncModels:      syncModels,
				SyncPricing:     syncPricing,
				ConfirmText:     false,
			})
			if syncPricing {
				counts.AutoPrice++
			}
			if item.Text.NeedsConfirm {
				counts.PendingText++
			}
			if removed[item.UpstreamGroupID] > 0 {
				counts.Manual++
			}
		default:
			counts.Manual++
		}
	}
	for _, item := range plan.Accounts {
		switch item.Action {
		case "update":
			if item.LocalAccountID == nil {
				counts.Manual++
				continue
			}
			req.Accounts = append(req.Accounts, UpstreamSyncAccountDecision{
				UpstreamKeyID:  item.UpstreamKeyID,
				Action:         "update",
				LocalAccountID: item.LocalAccountID,
			})
		case "unchanged":
		default:
			counts.Manual++
		}
	}
	return req, counts
}

func upstreamSyncKeyRotated(link *UpstreamSyncAccountLink, raw string) bool {
	if link == nil || strings.TrimSpace(raw) == "" || strings.TrimSpace(link.KeyFingerprint) == "" {
		return false
	}
	return link.KeyFingerprint != upstreamSyncKeyFingerprint(raw)
}

func copyNonSensitiveCredentials(existing map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range existing {
		if IsSensitiveCredentialKey(key) {
			continue
		}
		out[key] = value
	}
	return out
}
