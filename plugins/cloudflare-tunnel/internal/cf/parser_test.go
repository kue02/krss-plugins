package cf

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseLine_QuickTunnelURL(t *testing.T) {
	line := "Your quick Tunnel has been created! Visit it at (it may take some time to be reachable):"
	ev := parseLine(line)
	require.Empty(t, ev.QuickURL)

	ev = parseLine("https://magic-pony-1234.trycloudflare.com")
	require.Equal(t, "https://magic-pony-1234.trycloudflare.com", ev.QuickURL)
}

func TestParseLine_Registered(t *testing.T) {
	ev := parseLine("Registered tunnel connection connIndex=0 location=fra address=192.0.2.1 protocol=http2")
	require.True(t, ev.Registered)
}

func TestParseLine_ErrorKind(t *testing.T) {
	cases := []struct {
		line string
		kind string
	}{
		{"error: 429 Too Many Requests", errKindRate},
		{`status_code="429 Too Many Requests"`, errKindRate},
		{"ERR Error unmarshaling QuickTunnel response: error code: 1015", errKindRate},
		{"error code: 1015", errKindRate},
		{"failed to register: 403 Forbidden", errKindToken},
		{"unauthorized: invalid tunnel token", errKindToken},
		{"dial tcp 192.0.2.1:443: connection refused", errKindNetwork},
		{"i/o timeout", errKindNetwork},
		{"info: connection keepalive ok", ""},
		// 数字串误命中防护：状态码按词边界匹配，4032 / 14290 / 4030 不算 403 / 429。
		{"error code: 4032 bad gateway", ""},
		{"request 14290 processed", ""},
		{"listening on port 4030", ""},
		{"queue id 10157 retained", ""},
	}
	for _, tc := range cases {
		ev := parseLine(tc.line)
		require.Equal(t, tc.kind, ev.ErrorKind, "line: %s", tc.line)
	}
}

func TestErrorMessage(t *testing.T) {
	require.NotEmpty(t, errorMessage(errKindToken))
	require.NotEmpty(t, errorMessage(errKindRate))
	require.NotEmpty(t, errorMessage(errKindNetwork))
	require.Empty(t, errorMessage(""))
}
