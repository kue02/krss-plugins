package plugin

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestReadLimited_WithinLimit 上限内：原样读回，不动一个字节。
func TestReadLimited_WithinLimit(t *testing.T) {
	raw, err := readLimited(strings.NewReader("hello"), 8)
	require.NoError(t, err)
	require.Equal(t, "hello", string(raw))
}

// TestReadLimited_ExactlyAtLimit 恰好等于上限：算「没超」，原样读回（不能因为多读的那 1 字节报错）。
func TestReadLimited_ExactlyAtLimit(t *testing.T) {
	body := strings.Repeat("a", 8)
	raw, err := readLimited(strings.NewReader(body), 8)
	require.NoError(t, err)
	require.Equal(t, body, string(raw))
}

// TestReadLimited_OverLimit 超上限：明确报「响应超过上限」，且**不返回截断数据**
// （旧实现 io.ReadAll(io.LimitReader(r, max)) 会把半截数据当成功结果交给上层）。
func TestReadLimited_OverLimit(t *testing.T) {
	body := strings.Repeat("a", 9)
	raw, err := readLimited(strings.NewReader(body), 8)
	require.Error(t, err)
	require.ErrorIs(t, err, errResponseTooLarge)
	require.Contains(t, err.Error(), "响应超过上限")
	require.Contains(t, err.Error(), "超过 8 字节")
	require.Nil(t, raw, "超限时不能返回截断后的半截数据")
}

// TestUIAsset_OverLimitReturnsError 界面资源超过 8MiB：明确报错，不返回被截断的资源。
func TestUIAsset_OverLimitReturnsError(t *testing.T) {
	// macOS 的 Unix socket 路径上限约 104 字节，用 /tmp 下的短目录。
	dir, err := os.MkdirTemp("/tmp", "krss-sock")
	require.NoError(t, err)
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "p.sock")
	ln, err := net.Listen("unix", socket)
	require.NoError(t, err)

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write(bytes.Repeat([]byte("a"), maxUIAssetBytes+1))
	})
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	client := NewRemoteClient(socket, "tok")
	defer client.Close()

	file, err := client.UIAsset(context.Background(), "index.html")
	require.Error(t, err)
	require.ErrorIs(t, err, errResponseTooLarge)
	require.Empty(t, file.Body, "超限时不能把截断的资源交给浏览器")
}

// TestUIAsset_WithinLimit 界面资源在上限内：照常返回。
func TestUIAsset_WithinLimit(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "krss-sock")
	require.NoError(t, err)
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "p.sock")
	ln, err := net.Listen("unix", socket)
	require.NoError(t, err)

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html></html>"))
	})
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	client := NewRemoteClient(socket, "tok")
	defer client.Close()

	file, err := client.UIAsset(context.Background(), "index.html")
	require.NoError(t, err)
	require.Equal(t, "<html></html>", string(file.Body))
	require.Equal(t, "text/html", file.ContentType)
}
