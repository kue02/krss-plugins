package plugin

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRemotePlugin_PublicHTTPAdapter(t *testing.T) {
	var got PublicHTTPRequest
	mux := http.NewServeMux()
	mux.HandleFunc("/meta", func(w http.ResponseWriter, _ *http.Request) {
		testWriteJSON(w, metaResponse{ID: "pub-ext", Capabilities: []string{CapabilityPublicHTTP}})
	})
	mux.HandleFunc(RoutePublic, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.NoError(t, json.NewDecoder(r.Body).Decode(&got))
		testWriteJSON(w, PublicHTTPResponse{
			Status:      http.StatusCreated,
			ContentType: "text/html; charset=utf-8",
			Headers:     map[string]string{"Content-Language": "zh-CN"},
			Body:        []byte("<h1>分享</h1>"),
		})
	})
	env := startExtPlugin(t, mux)
	plug := AttachPublicRoutes(env.p, []PublicRoute{{Prefix: "/share"}})
	require.Equal(t, []PublicRoute{{Prefix: "/share"}}, plug.Meta().PublicRoutes)

	reporter, ok := plug.(CapabilityReporter)
	require.True(t, ok)
	require.True(t, reporter.ReportsCapability(CapabilityPublicHTTP))
	require.False(t, reporter.ReportsCapability("other-cap"))

	var provider PublicHTTPProvider = plug.(*remotePlugin)
	resp, err := provider.ServePublic(t.Context(), PublicHTTPRequest{
		Method: "GET", Path: "/t/abc/json", Query: "x=1",
		Headers: map[string]string{"Accept": "application/json"},
		BaseURL: "https://krss.example",
	})
	require.NoError(t, err)
	require.Equal(t, http.StatusCreated, resp.Status)
	require.Equal(t, "text/html; charset=utf-8", resp.ContentType)
	require.Equal(t, map[string]string{"Content-Language": "zh-CN"}, resp.Headers)
	require.Equal(t, "<h1>分享</h1>", string(resp.Body))
	require.Equal(t, "GET", got.Method)
	require.Equal(t, "/t/abc/json", got.Path)
	require.Equal(t, "x=1", got.Query)
	require.Equal(t, "https://krss.example", got.BaseURL)
	require.Equal(t, "application/json", got.Headers["Accept"])
}

func TestRemotePlugin_PublicHTTPAdapter_NoCapabilityAndError(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/meta", func(w http.ResponseWriter, _ *http.Request) {
		testWriteJSON(w, metaResponse{ID: "plain-ext"})
	})
	mux.HandleFunc(RoutePublic, func(w http.ResponseWriter, _ *http.Request) {
		testWriteJSON(w, map[string]string{"error": "token expired"})
	})
	env := startExtPlugin(t, mux)
	require.False(t, env.p.ReportsCapability(CapabilityPublicHTTP), "未自报 public-http 时宿主应判为不支持")

	var provider PublicHTTPProvider = env.p
	_, err := provider.ServePublic(t.Context(), PublicHTTPRequest{Method: "GET", Path: "/"})
	require.ErrorContains(t, err, "token expired")
}
