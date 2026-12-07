package service

import "strings"

// buildSafeAutoApply 选出可以自动写入的差异。
//
// 可以自动做的：已映射分组的倍率与标价、有标价的新模型、Key 轮换和地址修正。
// 必须等人确认的：新建或删除分组、停用、文案、下线模型、未适配平台、新账号。
func buildSafeAutoApply(plan *UpstreamSyncPlan) (*UpstreamSyncApplyRequest, int, int) {
	off := false
	req := &UpstreamSyncApplyRequest{SmokeTest: &off}
	if plan == nil {
		return req, 0, 0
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

	safe, manual := 0, 0
	for _, item := range plan.Groups {
		switch item.Action {
		case "update", "unchanged":
			if item.LocalGroupID == nil {
				manual++
				continue
			}
			if item.Text.NeedsConfirm || removed[item.UpstreamGroupID] > 0 {
				manual++
			}
			syncModels := added[item.UpstreamGroupID] > 0 && removed[item.UpstreamGroupID] == 0
			syncPricing := pricingChanged[item.UpstreamGroupID] || item.Action == "update"
			if item.Action == "unchanged" && !syncModels && !syncPricing {
				continue
			}
			req.Groups = append(req.Groups, UpstreamSyncGroupDecision{
				UpstreamGroupID: item.UpstreamGroupID,
				Action:          "update",
				LocalGroupID:    item.LocalGroupID,
				Name:            strings.TrimSpace(item.Text.CurrentName),
				Description:     item.Text.CurrentDescription,
				SyncModels:      syncModels,
				SyncPricing:     syncPricing,
				ConfirmText:     false,
			})
			safe++
		default:
			manual++
		}
	}
	for _, item := range plan.Accounts {
		switch item.Action {
		case "update":
			if item.LocalAccountID == nil {
				manual++
				continue
			}
			req.Accounts = append(req.Accounts, UpstreamSyncAccountDecision{
				UpstreamKeyID:  item.UpstreamKeyID,
				Action:         "update",
				LocalAccountID: item.LocalAccountID,
			})
			safe++
		case "unchanged":
		default:
			manual++
		}
	}
	return req, safe, manual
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
