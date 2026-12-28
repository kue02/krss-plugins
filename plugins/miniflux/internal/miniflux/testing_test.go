package miniflux_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/kue02/krss-plugins/plugins/miniflux/internal/miniflux"
	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"
)

// fakeStore 插件设置存储最小实现（键 = 完整键 plugin.miniflux.*）。
type fakeStore struct {
	values map[string]string
}

func (s *fakeStore) Get(_ context.Context, key string) (*model.Setting, error) {
	value, ok := s.values[key]
	if !ok {
		return nil, nil
	}
	return &model.Setting{Key: key, Value: value}, nil
}

func (s *fakeStore) Set(_ context.Context, key, value string) error {
	if s.values == nil {
		s.values = map[string]string{}
	}
	s.values[key] = value
	return nil
}

func (s *fakeStore) Delete(_ context.Context, key string) error {
	delete(s.values, key)
	return nil
}

// fakeData 插件数据通道测试实现：collection -> key -> value。
type fakeData struct {
	values map[string]map[string]string
}

func (d *fakeData) Get(_ context.Context, collection, key string) (string, bool, error) {
	if d.values == nil {
		return "", false, nil
	}
	m, ok := d.values[collection]
	if !ok {
		return "", false, nil
	}
	v, ok := m[key]
	return v, ok, nil
}

func (d *fakeData) Put(_ context.Context, collection, key, value string) error {
	if d.values == nil {
		d.values = map[string]map[string]string{}
	}
	if d.values[collection] == nil {
		d.values[collection] = map[string]string{}
	}
	d.values[collection][key] = value
	return nil
}

func (d *fakeData) Delete(_ context.Context, collection, key string) error {
	if d.values != nil {
		delete(d.values[collection], key)
	}
	return nil
}

// fakeCall 记下假 Miniflux 收到的一次请求。
type fakeCall struct {
	method string
	path   string
	query  string
	body   string
	token  string
	accept string
}

// fakeDoer 出网抽象的测试实现：直接打 httptest 假 Miniflux，绕过宿主代抓通道。
type fakeDoer struct {
	srv   *httptest.Server
	calls *[]fakeCall
}

func (f *fakeDoer) Net(ctx context.Context, req plugin.NetRequest) (plugin.NetResponse, error) {
	httpReq, _ := http.NewRequestWithContext(ctx, req.Method, req.URL, strings.NewReader(req.Body))
	httpReq.Header = http.Header{}
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}
	resp, err := f.srv.Client().Do(httpReq)
	if err != nil {
		return plugin.NetResponse{}, err
	}
	body, _ := io.ReadAll(resp.Body)
	defer resp.Body.Close()
	u, _ := url.Parse(req.URL)
	*f.calls = append(*f.calls, fakeCall{
		method: req.Method,
		path:   u.Path,
		query:  u.RawQuery,
		body:   req.Body,
		token:  httpReq.Header.Get("X-Auth-Token"),
		accept: httpReq.Header.Get("Accept"),
	})
	return plugin.NetResponse{Status: resp.StatusCode, Body: string(body), Headers: map[string]string{}}, nil
}

// newHarness 起一个假 Miniflux，造好带设置的插件实例。
func newHarness(t *testing.T, handler http.HandlerFunc) (*miniflux.Plugin, *[]fakeCall) {
	t.Helper()
	calls := &[]fakeCall{}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	doer := &fakeDoer{srv: srv, calls: calls}
	store := &fakeStore{values: map[string]string{
		"plugin.miniflux.serverUrl": srv.URL,
		"plugin.miniflux.apiToken":  "test-token-123",
	}}
	return miniflux.New(doer, store), calls
}

// newHarnessData 同 newHarness，但额外注入 fakeData 用于图标元数据缓存断言。
func newHarnessData(t *testing.T, handler http.HandlerFunc) (*miniflux.Plugin, *[]fakeCall, *fakeData) {
	t.Helper()
	calls := &[]fakeCall{}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	doer := &fakeDoer{srv: srv, calls: calls}
	store := &fakeStore{values: map[string]string{
		"plugin.miniflux.serverUrl": srv.URL,
		"plugin.miniflux.apiToken":  "test-token-123",
	}}
	data := &fakeData{values: map[string]map[string]string{}}
	return miniflux.New(doer, store, data), calls, data
}

// entryJSON 拼一条 Miniflux 条目 JSON。
func entryJSON(id, feedID int64, status, title, url, author, content, published string, starred bool, enclosures string) string {
	return `{"id":` + itoa(id) + `,"feed_id":` + itoa(feedID) + `,"status":"` + status +
		`","title":` + jsonStr(title) + `,"url":` + jsonStr(url) + `,"author":` + jsonStr(author) +
		`,"content":` + jsonStr(content) + `,"published_at":` + jsonStr(published) +
		`,"starred":` + boolStr(starred) + `,"enclosures":` + enclosures + `}`
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

// jsonStr 包成 JSON 字符串（测试用最小转义，足够覆盖样例）。
func jsonStr(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func boolStr(v bool) string {
	if v {
		return "true"
	}
	return "false"
}
