package auth

import (
	"context"
	"time"

	log "github.com/sirupsen/logrus"
)

// QuotaRecoveryProber is implemented by executors that can read a credential's
// real upstream quota without spending it. ProbeQuotaRecovered returns true only
// when the upstream positively reports that requests are admitted again.
type QuotaRecoveryProber interface {
	ProbeQuotaRecovered(ctx context.Context, auth *Auth) (bool, error)
}

const (
	// quotaRecoveryInterval is how often quota cooldowns are re-checked against
	// the upstream. It also sets the minimum remaining cooldown worth probing:
	// a cooldown ending sooner expires on its own before the next check.
	quotaRecoveryInterval = 5 * time.Minute
	// quotaRecoveryProbeTimeout bounds one read-only quota probe so a stalled
	// upstream cannot block the recovery loop.
	quotaRecoveryProbeTimeout = 20 * time.Second
)

// runQuotaRecoveryLoop periodically lifts quota cooldowns that the upstream no
// longer enforces. Upstreams such as ChatGPT can reset a usage window before
// the reset time they reported, and without a probe the credential would stay
// excluded until that stale deadline or a process restart.
func (m *Manager) runQuotaRecoveryLoop(ctx context.Context, interval time.Duration) {
	if m == nil || interval <= 0 {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.recoverStaleQuotaCooldowns(ctx, time.Now(), interval)
		}
	}
}

// recoverStaleQuotaCooldowns probes every credential whose quota cooldown lasts
// longer than minRemaining and clears it when the upstream reports available
// quota. It returns the number of credentials whose cooldown was cleared.
func (m *Manager) recoverStaleQuotaCooldowns(ctx context.Context, now time.Time, minRemaining time.Duration) int {
	if m == nil || m.HomeEnabled() {
		return 0
	}
	if ctx == nil {
		ctx = context.Background()
	}
	recovered := 0
	for _, auth := range m.List() {
		if ctx.Err() != nil {
			return recovered
		}
		deadline, ok := staleQuotaCooldownDeadline(auth, now)
		if !ok || !deadline.After(now.Add(minRemaining)) {
			continue
		}
		prober, okProber := m.executorFor(auth.Provider).(QuotaRecoveryProber)
		if !okProber {
			continue
		}
		probeCtx, cancel := context.WithTimeout(m.WithAuthTransport(ctx, auth), quotaRecoveryProbeTimeout)
		available, errProbe := prober.ProbeQuotaRecovered(probeCtx, auth)
		cancel()
		if errProbe != nil {
			log.Debugf("quota recovery: probe failed for %s auth %s: %v", auth.Provider, auth.ID, errProbe)
			continue
		}
		if !available {
			continue
		}
		// Skip the reset when the credential changed while the probe ran: a new
		// quota error recorded after the probe started is more recent evidence.
		current, okCurrent := m.GetByID(auth.ID)
		if !okCurrent || current == nil || current.CredentialVersion != auth.CredentialVersion {
			continue
		}
		if currentDeadline, okDeadline := staleQuotaCooldownDeadline(current, now); !okDeadline || !currentDeadline.Equal(deadline) {
			continue
		}
		if _, _, errReset := m.ResetQuota(ctx, auth.ID); errReset != nil {
			log.Warnf("quota recovery: failed to clear cooldown for %s auth %s: %v", auth.Provider, auth.ID, errReset)
			continue
		}
		log.Infof("quota recovery: upstream reports available quota for %s auth %s; cleared cooldown that was due at %s", auth.Provider, auth.ID, deadline.Format(time.RFC3339))
		recovered++
	}
	return recovered
}

// staleQuotaCooldownDeadline returns the latest active quota cooldown deadline
// of an enabled credential, across the account and its model states. Cloudflare
// challenges are not quota and are never probed.
func staleQuotaCooldownDeadline(auth *Auth, now time.Time) (time.Time, bool) {
	if auth == nil || auth.Disabled || auth.Status == StatusDisabled {
		return time.Time{}, false
	}
	var deadline time.Time
	consider := func(quota QuotaState) {
		if !quota.Exceeded || isNonQuotaChallengeReason(quota.Reason) || !quota.NextRecoverAt.After(now) {
			return
		}
		if quota.NextRecoverAt.After(deadline) {
			deadline = quota.NextRecoverAt
		}
	}
	consider(auth.Quota)
	for _, state := range auth.ModelStates {
		if state == nil || state.Status == StatusDisabled {
			continue
		}
		consider(state.Quota)
	}
	return deadline, !deadline.IsZero()
}
