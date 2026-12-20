package executor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	cliproxyauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

func TestCodexProbeQuotaRecovered(t *testing.T) {
	var gotAuth, gotAccount, gotMethod string
	status := http.StatusOK
	body := `{"rate_limit":{"allowed":true,"limit_reached":false,"primary_window":{"used_percent":11},"secondary_window":{"used_percent":0}}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotAccount, gotMethod = r.Header.Get("Authorization"), r.Header.Get("Chatgpt-Account-Id"), r.Method
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	previousURL := codexUsageProbeURL
	codexUsageProbeURL = server.URL
	defer func() { codexUsageProbeURL = previousURL }()

	exec := NewCodexAutoExecutor(nil)
	auth := &cliproxyauth.Auth{ID: "codex-probe", Provider: "codex", Metadata: map[string]any{"access_token": "oauth-token", "account_id": "acct-1"}}

	recovered, err := exec.ProbeQuotaRecovered(context.Background(), auth)
	if err != nil || !recovered {
		t.Fatalf("ProbeQuotaRecovered() = (%v, %v), want (true, nil)", recovered, err)
	}
	if gotMethod != http.MethodGet || gotAuth != "Bearer oauth-token" || gotAccount != "acct-1" {
		t.Fatalf("probe request method=%q auth=%q account=%q", gotMethod, gotAuth, gotAccount)
	}

	body = `{"rate_limit":{"allowed":false,"limit_reached":true,"primary_window":{"used_percent":100}}}`
	if recovered, err = exec.ProbeQuotaRecovered(context.Background(), auth); err != nil || recovered {
		t.Fatalf("exhausted ProbeQuotaRecovered() = (%v, %v), want (false, nil)", recovered, err)
	}

	status = http.StatusUnauthorized
	body = `{"detail":"unauthorized"}`
	if recovered, err = exec.ProbeQuotaRecovered(context.Background(), auth); err == nil || recovered {
		t.Fatalf("401 ProbeQuotaRecovered() = (%v, %v), want (false, error)", recovered, err)
	}
}

func TestCodexProbeQuotaRecoveredSkipsAPIKeyAndTokenlessAuths(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected probe request to %s", r.URL.Path)
	}))
	defer server.Close()
	previousURL := codexUsageProbeURL
	codexUsageProbeURL = server.URL
	defer func() { codexUsageProbeURL = previousURL }()

	exec := NewCodexExecutor(nil)
	for _, auth := range []*cliproxyauth.Auth{
		nil,
		{ID: "api-key", Provider: "codex", Attributes: map[string]string{"api_key": "sk-test"}, Metadata: map[string]any{"access_token": "x"}},
		{ID: "no-token", Provider: "codex", Metadata: map[string]any{}},
	} {
		if recovered, err := exec.ProbeQuotaRecovered(context.Background(), auth); err != nil || recovered {
			t.Fatalf("ProbeQuotaRecovered(%v) = (%v, %v), want (false, nil)", auth, recovered, err)
		}
	}
}
