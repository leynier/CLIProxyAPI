package executor

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/runtime/executor/helps"
	cliproxyauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	log "github.com/sirupsen/logrus"
)

const codexUsageProbeMaxBody = 1 << 20

// codexUsageProbeURL is the ChatGPT endpoint Codex CLI uses to display quota.
// Reading it does not consume quota. Tests replace it with a local server.
var codexUsageProbeURL = "https://chatgpt.com/backend-api/wham/usage"

// ProbeQuotaRecovered reads the real ChatGPT usage windows of an OAuth Codex
// credential and reports whether its main rate limit admits requests again.
// API-key credentials have no ChatGPT usage endpoint and are never probed.
func (e *CodexExecutor) ProbeQuotaRecovered(ctx context.Context, auth *cliproxyauth.Auth) (bool, error) {
	if auth == nil || codexAuthUsesAPIKey(auth) || auth.Metadata == nil {
		return false, nil
	}
	accessToken, _ := auth.Metadata["access_token"].(string)
	accessToken = strings.TrimSpace(accessToken)
	if accessToken == "" {
		return false, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	req, errReq := http.NewRequestWithContext(ctx, http.MethodGet, codexUsageProbeURL, nil)
	if errReq != nil {
		return false, fmt.Errorf("codex quota probe: build request: %w", errReq)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	userAgent, _ := codexHeaderDefaults(e.cfg, auth)
	if userAgent == "" {
		userAgent = codexUserAgent
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Originator", codexOriginator)
	if accountID, ok := auth.Metadata["account_id"].(string); ok && strings.TrimSpace(accountID) != "" {
		req.Header.Set("Chatgpt-Account-Id", strings.TrimSpace(accountID))
	}

	resp, errDo := helps.NewUtlsHTTPClient(ctx, e.cfg, auth, 0).Do(req)
	if errDo != nil {
		return false, fmt.Errorf("codex quota probe: request failed: %w", errDo)
	}
	defer func() {
		if errClose := resp.Body.Close(); errClose != nil {
			log.Errorf("codex quota probe: close response body: %v", errClose)
		}
	}()
	body, errRead := io.ReadAll(io.LimitReader(resp.Body, codexUsageProbeMaxBody))
	if errRead != nil {
		return false, fmt.Errorf("codex quota probe: read response: %w", errRead)
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("codex quota probe: unexpected status %d", resp.StatusCode)
	}
	allows, known := helps.CodexUsageAllowsRequests(body)
	return allows && known, nil
}

// ProbeQuotaRecovered delegates to the HTTP executor, which owns credential
// headers and transport selection for ChatGPT endpoints.
func (e *CodexAutoExecutor) ProbeQuotaRecovered(ctx context.Context, auth *cliproxyauth.Auth) (bool, error) {
	if e == nil || e.httpExec == nil {
		return false, nil
	}
	return e.httpExec.ProbeQuotaRecovered(ctx, auth)
}
