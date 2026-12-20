package helps

import (
	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/util"
)

// CodexUsageAllowsRequests inspects a ChatGPT /wham/usage response and reports
// whether the credential's main Codex rate limit currently admits requests.
//
// known is false when the body carries no usable main rate-limit data, so
// callers must not treat an unknown answer as a recovered quota. Additional
// per-feature limits are intentionally ignored: they belong to specific models,
// and a model that is still limited simply cools down again on its next 429.
func CodexUsageAllowsRequests(body []byte) (allows bool, known bool) {
	if len(body) == 0 {
		return false, false
	}
	root := util.ParseGJSONBytesNoCopy(body)
	rateLimit := firstCodexQuotaResult(root, "rate_limit", "rateLimit")
	if !rateLimit.Exists() || !rateLimit.IsObject() {
		return false, false
	}
	if allowed := firstCodexQuotaResult(rateLimit, "allowed"); allowed.Exists() {
		known = true
		if !allowed.Bool() {
			return false, true
		}
	}
	if reached := firstCodexQuotaResult(rateLimit, "limit_reached", "limitReached"); reached.Exists() {
		known = true
		if reached.Bool() {
			return false, true
		}
	}
	for _, window := range []ojson.Result{
		firstCodexQuotaResult(rateLimit, "primary_window", "primaryWindow"),
		firstCodexQuotaResult(rateLimit, "secondary_window", "secondaryWindow"),
	} {
		if !window.Exists() || !window.IsObject() {
			continue
		}
		used := firstCodexQuotaResult(window, "used_percent", "usedPercent")
		if !used.Exists() {
			continue
		}
		known = true
		if used.Float() >= 100 {
			return false, true
		}
	}
	return known, known
}
