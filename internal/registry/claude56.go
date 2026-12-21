package registry

import (
	"context"
	"encoding/json"
	"strings"
)

// Keep the fork's early Claude entries during default refreshes until upstream
// publishes them. Explicit catalogs remain authoritative.
func fetchGeneralCatalog(ctx context.Context, source string) ([]byte, string, error) {
	data, url, err := catalogFetcherWithSource(embeddedModelsJSON, modelsURLs, validateCatalogBytes)(ctx, source)
	if err != nil || source != "" {
		return data, url, err
	}
	data, err = addMissingClaude56(data)
	return data, url, err
}

func addMissingClaude56(data []byte) ([]byte, error) {
	var catalog map[string]json.RawMessage
	if err := json.Unmarshal(data, &catalog); err != nil {
		return nil, err
	}
	var models []json.RawMessage
	if err := json.Unmarshal(catalog["claude"], &models); err != nil || len(models) == 0 {
		return data, err
	}
	missing := map[string]bool{"claude-opus-5-6": true, "claude-sonnet-5-6": true}
	var entry struct {
		ID string `json:"id"`
	}
	for _, m := range models {
		if err := json.Unmarshal(m, &entry); err != nil {
			return nil, err
		}
		delete(missing, strings.ToLower(entry.ID))
	}
	if len(missing) == 0 {
		return data, nil
	}
	var embedded struct {
		Claude []json.RawMessage `json:"claude"`
	}
	if err := json.Unmarshal(embeddedModelsJSON, &embedded); err != nil {
		return nil, err
	}
	for _, m := range embedded.Claude {
		if err := json.Unmarshal(m, &entry); err != nil {
			return nil, err
		}
		if missing[entry.ID] {
			models = append(models, m)
		}
	}
	updated, err := json.Marshal(models)
	if err != nil {
		return nil, err
	}
	catalog["claude"] = updated
	return json.Marshal(catalog)
}
