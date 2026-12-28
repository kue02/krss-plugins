package sdk

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
)

type publicCapPlugin struct {
	uiTestPlugin
	got plugin.PublicHTTPRequest
}

func (publicCapPlugin) Meta() plugin.Meta { return plugin.Meta{ID: "cap"} }

func (p publicCapPlugin) ServePublic(_ context.Context, req plugin.PublicHTTPRequest) (plugin.PublicHTTPResponse, error) {
	p.got = req
	return plugin.PublicHTTPResponse{
		Status:      http.StatusOK,
		ContentType: "text/html; charset=utf-8",
		Headers:     map[string]string{"Content-Language": "zh-CN"},
		Body:        []byte("<html>" + req.Path + "</html>"),
	}, nil
}

func TestServerCapabilities_PublicHTTP(t *testing.T) {
	p := publicCapPlugin{uiTestPlugin: uiTestPlugin{}}
	h := newCapHandler(t, p)

	// /meta 自报 public-http。
	metaReq := httptest.NewRequest(http.MethodGet, "/meta", nil)
	metaReq.Header.Set("X-Krss-Plugin-Token", capTestToken)
	metaRec := httptest.NewRecorder()
	h.ServeHTTP(metaRec, metaReq)
	require.Equal(t, http.StatusOK, metaRec.Code)
	var meta struct {
		Capabilities []string `json:"capabilities"`
	}
	require.NoError(t, json.Unmarshal(metaRec.Body.Bytes(), &meta))
	require.Contains(t, meta.Capabilities, plugin.CapabilityPublicHTTP)

	// POST /public 携带匿名请求，返回插件响应（body 走 JSON base64）。
	rec := capPost(t, h, plugin.RoutePublic, plugin.PublicHTTPRequest{
		Method: "GET", Path: "/t/abc", Query: "a=1", BaseURL: "http://127.0.0.1:18890",
		Headers: map[string]string{"Accept": "text/html"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	var resp plugin.PublicHTTPResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Equal(t, http.StatusOK, resp.Status)
	require.Equal(t, "text/html; charset=utf-8", resp.ContentType)
	require.Equal(t, "<html>/t/abc</html>", string(resp.Body))

	// 非 POST → 405。
	getReq := httptest.NewRequest(http.MethodGet, plugin.RoutePublic, nil)
	getReq.Header.Set("X-Krss-Plugin-Token", capTestToken)
	getRec := httptest.NewRecorder()
	h.ServeHTTP(getRec, getReq)
	require.Equal(t, http.StatusMethodNotAllowed, getRec.Code)

	// 未实现 PublicHTTPProvider 的插件 → 404（不 panic、不误报实现）。
	h2 := newCapHandler(t, uiTestPlugin{})
	rec2 := capPost(t, h2, plugin.RoutePublic, plugin.PublicHTTPRequest{Method: "GET", Path: "/"})
	require.Equal(t, http.StatusNotFound, rec2.Code)
}
