package nowledgemem_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/kue02/krss-plugins/plugins/nowledge-mem/internal/nowledgemem"
	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"
	"github.com/stretchr/testify/require"
)

type fakeStore struct {
	mu     sync.Mutex
	values map[string]string
}

func (s *fakeStore) Get(_ context.Context, key string) (*model.Setting, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.values[key]
	if !ok {
		return nil, nil
	}
	return &model.Setting{Key: key, Value: value}, nil
}

func (s *fakeStore) Set(_ context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.values == nil {
		s.values = map[string]string{}
	}
	s.values[key] = value
	return nil
}

func (s *fakeStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.values, key)
	return nil
}

func newStore(baseURL, apiKey, space string) *fakeStore {
	values := map[string]string{}
	if baseURL != "" {
		values["plugin.nowledge-mem.base_url"] = baseURL
	}
	if apiKey != "" {
		values["plugin.nowledge-mem.api_key"] = apiKey
	}
	if space != "" {
		values["plugin.nowledge-mem.space_id"] = space
	}
	return &fakeStore{values: values}
}

type captured struct {
	mu     sync.Mutex
	calls  []string
	auth   string
	apiKey string
	paths  []string
	bodies []map[string]any
}

func (c *captured) add(r *http.Request, body map[string]any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, r.Method+" "+r.URL.Path)
	c.paths = append(c.paths, r.URL.RequestURI())
	c.auth = r.Header.Get("Authorization")
	c.apiKey = r.Header.Get("X-API-Key")
	c.bodies = append(c.bodies, body)
}

const workingJSON = `{
  "exists": true,
  "content": "# Working Memory -- 2026-12-31\n\n## Focus Areas\n- tinyasr 评测收束（nowledgemem://memory/crystal_1）\n- 待审技能建议 6 条\n\n## Briefing\n- tinyasr 形成知识结晶，部署仍未完成。\n",
  "date": "2026-12-31",
  "space_id": "default",
  "updated_at": "2026-12-31T00:00:00Z"
}`

func TestRecall_WorkingMemoryThenRecent(t *testing.T) {
	cap := &captured{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/agent/working-memory":
			cap.add(r, nil)
			_, _ = w.Write([]byte(workingJSON))
		case "/memories":
			cap.add(r, nil)
			_, _ = w.Write([]byte(`{"memories":[
				{"id":"m1","title":"Tone UI 设计系统","content":"Tone UI 建在 Base UI 之上。","source":"agent","created_at":"2026-12-31T07:00:00Z","importance":0.7},
				{"id":"m2","title":"空记忆","content":""}
			]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	nowledgemem.Configure(srv.Client(), newStore(srv.URL, "", "work"))

	out, err := nowledgemem.Recall(context.Background(), plugin.MemoryRequest{Limit: 4})
	require.NoError(t, err)
	require.Empty(t, out.Error)
	require.Equal(t, 300, out.CacheTTLSeconds)
	require.Len(t, out.Items, 4) // 2 focus + 1 briefing + 1 recent（空内容那条被丢掉）
	require.Equal(t, "tinyasr 评测收束（nowledgemem://memory/crystal_1）", out.Items[0].Title)
	require.Equal(t, "nowledgemem://memory/crystal_1", out.Items[0].URL)
	require.Equal(t, "Nowledge Mem · Focus", out.Items[0].Source)
	require.Equal(t, "tinyasr 形成知识结晶，部署仍未完成。", out.Items[2].Title)
	require.Equal(t, "Nowledge Mem · Briefing", out.Items[2].Source)
	require.Equal(t, "Tone UI 设计系统", out.Items[3].Title)
	require.Equal(t, "Nowledge Mem · agent", out.Items[3].Source)
	require.Equal(t, 0.7, out.Items[3].Confidence)
	require.Contains(t, cap.paths, "/memories?limit=1&space_id=work")
}

func TestRecall_QueryUsesSearch(t *testing.T) {
	cap := &captured{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/memories/search":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			cap.add(r, body)
			_, _ = w.Write([]byte(`[{"memory":{"id":"m9","title":"记忆系统","content":"用户在做 Krss 推荐记忆。","source":"manual"},"similarity_score":0.82}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	nowledgemem.Configure(srv.Client(), newStore(srv.URL+"/", "secret-token", "default"))

	out, err := nowledgemem.Recall(context.Background(), plugin.MemoryRequest{Query: "推荐 记忆", Limit: 5})
	require.NoError(t, err)
	require.Len(t, out.Items, 1)
	require.Equal(t, "记忆系统", out.Items[0].Title)
	require.Equal(t, 0.82, out.Items[0].Confidence)
	require.Equal(t, []string{"POST /memories/search"}, cap.calls)
	require.Equal(t, float64(5), cap.bodies[0]["limit"])
	require.Equal(t, "fast", cap.bodies[0]["mode"])
	require.Equal(t, "推荐 记忆", cap.bodies[0]["query"])
	require.Equal(t, "Bearer secret-token", cap.auth)
	require.Equal(t, "secret-token", cap.apiKey)
}

func TestRecall_UnreachableReturnsErrorField(t *testing.T) {
	nowledgemem.Configure(httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})).Client(), newStore("http://127.0.0.1:1", "", ""))

	out, err := nowledgemem.Recall(context.Background(), plugin.MemoryRequest{Limit: 5})
	require.NoError(t, err)
	require.NotEmpty(t, out.Error)
	require.Empty(t, out.Items)
}

func TestRecall_WorkingMemoryMissingFallsBackToRecent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/agent/working-memory":
			_, _ = w.Write([]byte(`{"exists":false}`))
		case "/memories":
			_, _ = w.Write([]byte(`{"memories":[{"id":"m1","title":"只有最近记忆","content":"正文"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	nowledgemem.Configure(srv.Client(), newStore(srv.URL, "", ""))

	out, err := nowledgemem.Recall(context.Background(), plugin.MemoryRequest{Limit: 3})
	require.NoError(t, err)
	require.Empty(t, out.Error)
	require.Len(t, out.Items, 1)
	require.Equal(t, "只有最近记忆", out.Items[0].Title)
}

func TestTestConnectionAction(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"status":"ok","version":"0.9.0"}`))
		case "/agent/working-memory":
			_, _ = w.Write([]byte(workingJSON))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	nowledgemem.Configure(srv.Client(), newStore(srv.URL, "", ""))

	var action plugin.Action
	for _, a := range (nowledgemem.Plugin{}).Actions() {
		if a.ID() == "memory.test" {
			action = a
		}
	}
	require.NotNil(t, action)
	require.NoError(t, action.Execute(context.Background(), plugin.ActionRequest{}))
}

func TestProviderDescriptor(t *testing.T) {
	desc := (nowledgemem.Plugin{}).Providers()
	require.Len(t, desc, 1)
	require.Equal(t, plugin.ProviderKindMemory, desc[0].Kind)
	require.Equal(t, "nowledgemem", desc[0].ID)
	require.Contains(t, desc[0].Caps, plugin.PermissionMemoryContext)
	meta := (nowledgemem.Plugin{}).Meta()
	require.Contains(t, meta.Permissions, plugin.PermissionMemoryContext)
	require.Contains(t, meta.Permissions, plugin.PermissionLocalNetwork)
}
