package registry

import (
	"encoding/json"
	"testing"
)

func TestClaude56Refresh(t *testing.T) {
	for _, base := range []string{`{"claude":[{"id":"older"}]}`, `{"claude":[{"id":"claude-opus-5-6","display_name":"upstream"}]}`, string(embeddedModelsJSON)} {
		data, err := addMissingClaude56([]byte(base))
		if err != nil {
			t.Fatal(err)
		}
		var got staticModelsJSON
		if err = json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		seen := map[string]int{}
		for _, m := range got.Claude {
			seen[m.ID]++
		}
		if seen["claude-sonnet-5-6"] != 1 || seen["claude-opus-5-6"] != 1 {
			t.Fatal(seen)
		}
		if got.Claude[0].ID == "claude-opus-5-6" && got.Claude[0].DisplayName != "upstream" {
			t.Fatal("replaced upstream")
		}
	}
}
