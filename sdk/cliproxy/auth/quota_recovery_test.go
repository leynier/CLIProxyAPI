package auth

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
)

const quotaRecoveryTestModel = "gpt-quota-recovery-test"

type quotaRecoveryProbeExecutor struct {
	codexOnlyFailureExecutor
	available bool
	err       error
	probes    atomic.Int32
}

func (e *quotaRecoveryProbeExecutor) ProbeQuotaRecovered(context.Context, *Auth) (bool, error) {
	e.probes.Add(1)
	return e.available, e.err
}

func newQuotaRecoveryTestManager(t *testing.T, executor ProviderExecutor) (*Manager, *Auth) {
	t.Helper()
	manager := NewManager(nil, nil, nil)
	if executor != nil {
		manager.RegisterExecutor(executor)
	}
	auth := &Auth{
		ID:       uuid.NewString() + "-codex-quota-recovery",
		Provider: "codex",
		Metadata: map[string]any{"access_token": "test-token", "account_id": "test-account"},
	}
	reg := registry.GetGlobalRegistry()
	reg.RegisterClient(auth.ID, "codex", []*registry.ModelInfo{{ID: quotaRecoveryTestModel}})
	t.Cleanup(func() { reg.UnregisterClient(auth.ID) })
	if _, err := manager.Register(context.Background(), auth); err != nil {
		t.Fatalf("register auth: %v", err)
	}
	return manager, auth
}

func markQuotaRecoveryUsageLimit(manager *Manager, authID string, retryAfter time.Duration, credentialScope bool) {
	manager.MarkResult(context.Background(), Result{
		AuthID:          authID,
		Provider:        "codex",
		Model:           quotaRecoveryTestModel,
		Success:         false,
		RetryAfter:      &retryAfter,
		CredentialScope: credentialScope,
		Error:           &Error{HTTPStatus: http.StatusTooManyRequests, Message: `{"error":{"type":"usage_limit_reached"}}`},
	})
}

func quotaRecoveryBlocked(t *testing.T, manager *Manager, authID string) bool {
	t.Helper()
	current, ok := manager.GetByID(authID)
	if !ok || current == nil {
		t.Fatal("auth not found")
	}
	blocked, _, _ := isAuthBlockedForModel(current, quotaRecoveryTestModel, time.Now())
	return blocked
}

func TestRecoverStaleQuotaCooldowns_ClearsCooldownWhenUpstreamQuotaReset(t *testing.T) {
	for _, credentialScope := range []bool{true, false} {
		executor := &quotaRecoveryProbeExecutor{available: true}
		manager, auth := newQuotaRecoveryTestManager(t, executor)
		markQuotaRecoveryUsageLimit(manager, auth.ID, 45*time.Hour, credentialScope)
		if !quotaRecoveryBlocked(t, manager, auth.ID) {
			t.Fatalf("credentialScope=%v: auth not blocked after usage limit", credentialScope)
		}

		if got := manager.recoverStaleQuotaCooldowns(context.Background(), time.Now(), quotaRecoveryInterval); got != 1 {
			t.Fatalf("credentialScope=%v: recovered = %d, want 1", credentialScope, got)
		}
		if executor.probes.Load() != 1 {
			t.Fatalf("credentialScope=%v: probes = %d, want 1", credentialScope, executor.probes.Load())
		}
		if quotaRecoveryBlocked(t, manager, auth.ID) {
			t.Fatalf("credentialScope=%v: auth still blocked after upstream reported available quota", credentialScope)
		}
		if _, ok := staleQuotaCooldownDeadline(mustQuotaRecoveryAuth(t, manager, auth.ID), time.Now()); ok {
			t.Fatalf("credentialScope=%v: quota cooldown deadline still present", credentialScope)
		}
	}
}

func TestRecoverStaleQuotaCooldowns_KeepsCooldownWhenQuotaStillExhausted(t *testing.T) {
	cases := []struct {
		name     string
		executor *quotaRecoveryProbeExecutor
	}{
		{"exhausted", &quotaRecoveryProbeExecutor{available: false}},
		{"probe error", &quotaRecoveryProbeExecutor{available: true, err: errors.New("status 401")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			manager, auth := newQuotaRecoveryTestManager(t, tc.executor)
			markQuotaRecoveryUsageLimit(manager, auth.ID, 45*time.Hour, true)
			if got := manager.recoverStaleQuotaCooldowns(context.Background(), time.Now(), quotaRecoveryInterval); got != 0 {
				t.Fatalf("recovered = %d, want 0", got)
			}
			if tc.executor.probes.Load() != 1 {
				t.Fatalf("probes = %d, want 1", tc.executor.probes.Load())
			}
			if !quotaRecoveryBlocked(t, manager, auth.ID) {
				t.Fatal("cooldown was cleared without positive upstream evidence")
			}
		})
	}
}

func TestRecoverStaleQuotaCooldowns_SkipsShortCooldownsAndUnsupportedExecutors(t *testing.T) {
	executor := &quotaRecoveryProbeExecutor{available: true}
	manager, auth := newQuotaRecoveryTestManager(t, executor)
	markQuotaRecoveryUsageLimit(manager, auth.ID, 2*time.Minute, true)
	if got := manager.recoverStaleQuotaCooldowns(context.Background(), time.Now(), quotaRecoveryInterval); got != 0 || executor.probes.Load() != 0 {
		t.Fatalf("short cooldown probed: recovered=%d probes=%d", got, executor.probes.Load())
	}

	plain, plainAuth := newQuotaRecoveryTestManager(t, codexOnlyFailureExecutor{})
	markQuotaRecoveryUsageLimit(plain, plainAuth.ID, 45*time.Hour, true)
	if got := plain.recoverStaleQuotaCooldowns(context.Background(), time.Now(), quotaRecoveryInterval); got != 0 {
		t.Fatalf("recovered = %d without a prober, want 0", got)
	}
	if !quotaRecoveryBlocked(t, plain, plainAuth.ID) {
		t.Fatal("cooldown cleared for an executor that cannot probe quota")
	}
}

func TestRecoverStaleQuotaCooldowns_IgnoresHealthyAuths(t *testing.T) {
	executor := &quotaRecoveryProbeExecutor{available: true}
	manager, _ := newQuotaRecoveryTestManager(t, executor)
	if got := manager.recoverStaleQuotaCooldowns(context.Background(), time.Now(), quotaRecoveryInterval); got != 0 || executor.probes.Load() != 0 {
		t.Fatalf("healthy auth probed: recovered=%d probes=%d", got, executor.probes.Load())
	}
}

func mustQuotaRecoveryAuth(t *testing.T, manager *Manager, authID string) *Auth {
	t.Helper()
	current, ok := manager.GetByID(authID)
	if !ok || current == nil {
		t.Fatal("auth not found")
	}
	return current
}
