package helps

import "testing"

func TestCodexUsageAllowsRequests(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		allows bool
		known  bool
	}{
		{"empty", ``, false, false},
		{"no rate limit", `{"plan_type":"pro"}`, false, false},
		{"rate limit without data", `{"rate_limit":{}}`, false, false},
		{"reset early", `{"rate_limit":{"allowed":true,"limit_reached":false,"primary_window":{"used_percent":11},"secondary_window":{"used_percent":0}}}`, true, true},
		{"camel case", `{"rateLimit":{"limitReached":false,"primaryWindow":{"usedPercent":40}}}`, true, true},
		{"limit reached", `{"rate_limit":{"allowed":true,"limit_reached":true,"primary_window":{"used_percent":20}}}`, false, true},
		{"not allowed", `{"rate_limit":{"allowed":false,"primary_window":{"used_percent":20}}}`, false, true},
		{"weekly window full", `{"rate_limit":{"primary_window":{"used_percent":5},"secondary_window":{"used_percent":100}}}`, false, true},
		{"only additional limit reached", `{"rate_limit":{"allowed":true,"limit_reached":false,"primary_window":{"used_percent":3}},"additional_rate_limits":[{"limit_name":"Spark","rate_limit":{"limit_reached":true}}]}`, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			allows, known := CodexUsageAllowsRequests([]byte(tc.body))
			if allows != tc.allows || known != tc.known {
				t.Fatalf("CodexUsageAllowsRequests() = (%v, %v), want (%v, %v)", allows, known, tc.allows, tc.known)
			}
		})
	}
}
