package drift

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestReportDeduplicatesAndCreates(t *testing.T) {
	var mu sync.Mutex
	var created []issuePayload

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			existing := []map[string]any{
				{
					"state": "open",
					"user":  map[string]any{"login": BotLogin},
					"body":  "<!-- catalog-drift:v1 alpha default-branch " + strings.Repeat("a", 64) + " -->\n\nexisting",
				},
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(existing)
		case http.MethodPost:
			var p issuePayload
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
				http.Error(w, "bad json", 400)
				return
			}
			mu.Lock()
			created = append(created, p)
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"number":1}`))
		default:
			http.Error(w, "method not allowed", 405)
		}
	}))
	defer srv.Close()

	health := []byte(`{
		"sourceHealth": {
			"alpha": {"status": "isolated", "drift": {"kind": "default-branch", "expected": "main", "observed": "master"}},
			"beta": {"status": "fallback", "drift": {"kind": "outside-paths", "count": 2, "paths": ["a@b.sgmodule", "c.sgmodule"], "digest": "` + strings.Repeat("b", 64) + `"}},
			"gamma": {"status": "ok"}
		}
	}`)

	n, err := Report(context.Background(), health, Options{
		Repository: DefaultRepo,
		Token:      "test-token-never-logged",
		APIBase:    srv.URL,
		Client:     srv.Client(),
	})
	if err != nil {
		t.Fatalf("Report failed: %v", err)
	}
	if n != 1 || len(created) != 1 {
		t.Fatalf("expected 1 created issue (beta only), got n=%d len=%d", n, len(created))
	}
	if !strings.Contains(created[0].Title, "beta") {
		t.Fatalf("unexpected title: %s", created[0].Title)
	}
	if strings.Contains(created[0].Body, "a@b.sgmodule") {
		t.Fatalf("expected @ to be escaped in body: %s", created[0].Body)
	}
}

func TestReportNoopWhenNoDrift(t *testing.T) {
	health := []byte(`{"sourceHealth":{"alpha":{"status":"ok"}}}`)
	n, err := Report(context.Background(), health, Options{Repository: DefaultRepo})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n != 0 {
		t.Fatalf("expected 0, got %d", n)
	}
}
