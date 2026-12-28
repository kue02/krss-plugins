package sdk

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"
)

const capTestToken = "cap-token"

// realCapPlugin 在 uiTestPlugin 基础之上实现 FeedIconProvider /
// ReadabilityExtractor / OriginalSiteRenderer 三个扩展点，返回可断言的固定结果。
type realCapPlugin struct{ uiTestPlugin }

func (realCapPlugin) ID() string { return "cap" }

func (realCapPlugin) FeedIcon(_ context.Context, _ model.Feed) (string, error) {
	return "https://avatars.githubusercontent.com/u/1?s=120", nil
}

func (realCapPlugin) MatchReadability(_ context.Context, u *url.URL) bool {
	return u != nil && u.Hostname() == "mp.weixin.qq.com"
}

func (realCapPlugin) ExtractReadable(_ context.Context, _ *url.URL, body []byte) (string, error) {
	return "<div id=\"js_content\">" + string(body) + "</div>", nil
}

func (realCapPlugin) MatchOriginalSite(_ context.Context, u *url.URL) bool {
	return u != nil && u.Hostname() == "mp.weixin.qq.com"
}

func (realCapPlugin) RenderOriginalSite(_ context.Context, _ *url.URL, body []byte) (string, error) {
	return "<html><body>" + string(body) + "</body></html>", nil
}

func newCapHandler(t *testing.T, p plugin.Plugin) http.Handler {
	t.Helper()
	srv := &server{plugin: p, token: capTestToken, store: newFileSettings(filepath.Join(t.TempDir(), "plugin.sock"))}
	return auth(capTestToken, srv.routes())
}

func capPost(t *testing.T, h http.Handler, path string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Header.Set("X-Krss-Plugin-Token", capTestToken)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeCap(t *testing.T, rec *httptest.ResponseRecorder) map[string]interface{} {
	t.Helper()
	out := map[string]interface{}{}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	return out
}

func TestServerCapabilities_MetaListsImplemented(t *testing.T) {
	h := newCapHandler(t, realCapPlugin{})
	req := httptest.NewRequest(http.MethodGet, "/meta", nil)
	req.Header.Set("X-Krss-Plugin-Token", capTestToken)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	var meta struct {
		Capabilities []string `json:"capabilities"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &meta))
	require.ElementsMatch(t, []string{"ui", "feed-icon", "readability", "original-site"}, meta.Capabilities)
}

func TestServerCapabilities_FeedIcon(t *testing.T) {
	h := newCapHandler(t, realCapPlugin{})
	rec := capPost(t, h, "/feed-icon", map[string]interface{}{"feed": model.Feed{URL: "https://github.com/u.atom"}})
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "https://avatars.githubusercontent.com/u/1?s=120", decodeCap(t, rec)["icon"])
}

func TestServerCapabilities_ReadabilityMatch(t *testing.T) {
	h := newCapHandler(t, realCapPlugin{})
	hit := capPost(t, h, "/readability/match", map[string]string{"url": "https://mp.weixin.qq.com/s/abc"})
	require.True(t, decodeCap(t, hit)["match"].(bool))
	miss := capPost(t, h, "/readability/match", map[string]string{"url": "https://example.com/a"})
	require.False(t, decodeCap(t, miss)["match"].(bool))
}

func TestServerCapabilities_ReadabilityExtract(t *testing.T) {
	h := newCapHandler(t, realCapPlugin{})
	rec := capPost(t, h, "/readability/extract", map[string]string{
		"url":  "https://mp.weixin.qq.com/s/abc",
		"body": base64.StdEncoding.EncodeToString([]byte("hello")),
	})
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, decodeCap(t, rec)["html"], "hello")
}

func TestServerCapabilities_OriginalSite(t *testing.T) {
	h := newCapHandler(t, realCapPlugin{})
	hit := capPost(t, h, "/original-site/match", map[string]string{"url": "https://mp.weixin.qq.com/s/abc"})
	require.True(t, decodeCap(t, hit)["match"].(bool))
	rec := capPost(t, h, "/original-site/render", map[string]string{
		"url":  "https://mp.weixin.qq.com/s/abc",
		"body": base64.StdEncoding.EncodeToString([]byte("world")),
	})
	require.Contains(t, decodeCap(t, rec)["html"], "world")
}

func TestServerCapabilities_UnsupportedReturns404(t *testing.T) {
	h := newCapHandler(t, uiTestPlugin{})
	rec := capPost(t, h, "/readability/match", map[string]string{"url": "https://x.com"})
	require.Equal(t, http.StatusNotFound, rec.Code)
}
