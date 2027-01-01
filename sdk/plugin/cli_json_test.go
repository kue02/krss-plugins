package plugin

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeCliJSONSpec_DefaultsFilled(t *testing.T) {
	spec, err := NormalizeCliJSONSpec(&CliJSONSpec{
		Contract: CliJSONContractTranslate,
		Command:  "./translate.sh",
	})
	require.NoError(t, err)
	require.Equal(t, CliJSONContractTranslate, spec.Contract)
	require.Equal(t, "translate.sh", spec.Command)
	require.Equal(t, CliJSONDefaultTimeoutMs, spec.TimeoutMs)
	require.Equal(t, CliJSONDefaultMaxOutput, spec.MaxOutputBytes)
	require.Equal(t, "default", spec.Provider.ID)
	require.Equal(t, "default", spec.Provider.Label)
}

func TestNormalizeCliJSONSpec_ContractsAccepted(t *testing.T) {
	for _, contract := range []string{CliJSONContractTranslate, CliJSONContractFavorite, CliJSONContractSync} {
		spec, err := NormalizeCliJSONSpec(&CliJSONSpec{Contract: contract, Command: "./x.sh"})
		require.NoError(t, err, "契约 %q 应被接受", contract)
		require.Equal(t, contract, spec.Contract)
	}
}

func TestNormalizeCliJSONSpec_Interpreter(t *testing.T) {
	// 白名单解释器接受：脚本仍是插件目录内相对路径。
	for _, interp := range []string{"python3", "node", "nodejs"} {
		spec, err := NormalizeCliJSONSpec(&CliJSONSpec{
			Contract:    CliJSONContractSync,
			Command:     "./sync.py",
			Interpreter: interp,
		})
		require.NoError(t, err)
		require.Equal(t, interp, spec.Interpreter)
	}

	rejected := []CliJSONSpec{
		{Contract: CliJSONContractTranslate, Command: "./x.py", Interpreter: "/usr/bin/python3"},
		{Contract: CliJSONContractTranslate, Command: "./x.sh", Interpreter: "bash"},
		{Contract: CliJSONContractTranslate, Command: "./x.sh", Interpreter: "python3 --version"},
		{Contract: CliJSONContractTranslate, Command: "./x.sh", Interpreter: "powershell.exe"},
		{Contract: CliJSONContractTranslate, Command: "./x.sh", Interpreter: "../node"},
	}
	for _, spec := range rejected {
		_, err := NormalizeCliJSONSpec(&spec)
		require.Error(t, err, "解释器 %q 应被拒绝", spec.Interpreter)
	}
}

func TestCliJSONContractPermissions(t *testing.T) {
	require.Equal(t, []string{PermissionTranslateText}, CliJSONContractPermissions(CliJSONContractTranslate))
	require.Equal(t, []string{PermissionFavoritesSync, PermissionFavoritesWrite}, CliJSONContractPermissions(CliJSONContractFavorite))
	require.Equal(t, []string{PermissionSyncSource}, CliJSONContractPermissions(CliJSONContractSync))
	require.Nil(t, CliJSONContractPermissions("unknown"))
}

func TestNormalizeCliJSONSpec_RejectsInvalid(t *testing.T) {
	cases := []struct {
		name string
		spec CliJSONSpec
	}{
		{"未知契约", CliJSONSpec{Contract: "feeds", Command: "./x.sh"}},
		{"空命令", CliJSONSpec{Contract: CliJSONContractTranslate, Command: ""}},
		{"绝对路径", CliJSONSpec{Contract: CliJSONContractTranslate, Command: "/bin/echo"}},
		{"穿越", CliJSONSpec{Contract: CliJSONContractTranslate, Command: "../escape.sh"}},
		{"反斜杠穿越", CliJSONSpec{Contract: CliJSONContractTranslate, Command: `..\escape.sh`}},
		{"tilde", CliJSONSpec{Contract: CliJSONContractTranslate, Command: "~/x.sh"}},
		{"超时过小", CliJSONSpec{Contract: CliJSONContractTranslate, Command: "./x.sh", TimeoutMs: 10}},
		{"超时过大", CliJSONSpec{Contract: CliJSONContractTranslate, Command: "./x.sh", TimeoutMs: 99_999}},
		{"输出上限过小", CliJSONSpec{Contract: CliJSONContractTranslate, Command: "./x.sh", MaxOutputBytes: 16}},
		{"输出上限过大", CliJSONSpec{Contract: CliJSONContractTranslate, Command: "./x.sh", MaxOutputBytes: 99 << 20}},
		{"参数过多", CliJSONSpec{Contract: CliJSONContractTranslate, Command: "./x.sh", Args: make([]string, CliJSONMaxArgs+1)}},
		{"未知占位符", CliJSONSpec{Contract: CliJSONContractTranslate, Command: "./x.sh", Args: []string{"{{secret}}"}}},
		{"Provider id 非法", CliJSONSpec{Contract: CliJSONContractTranslate, Command: "./x.sh", Provider: &CliJSONProviderSpec{ID: "bad/id"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NormalizeCliJSONSpec(&tc.spec)
			require.Error(t, err)
		})
	}
}

func TestNormalizeCliJSONSpec_ArgsTrimAndPlaceholders(t *testing.T) {
	spec, err := NormalizeCliJSONSpec(&CliJSONSpec{
		Contract: CliJSONContractTranslate,
		Command:  "./translate.sh",
		Args:     []string{"--target", "{{targetLang}}", "--text", "{{text}}", "  ", "--json", "{{texts}}"},
	})
	require.NoError(t, err)
	require.Len(t, spec.Args, 6)
	require.Equal(t, "--json", spec.Args[4])
	require.Equal(t, "{{texts}}", spec.Args[5])
}

func TestResolveCliJSONArgs_PlaceholdersStaySingleArg(t *testing.T) {
	args := []string{"--text", "{{text}}", "--target", "{{targetLang}}", "--json", "{{texts}}"}
	values := CliJSONPlaceholderValues{
		"text":       `hello; world "quoted"`,
		"targetLang": "zh-CN",
		"texts":      `["a","b"]`,
	}
	out := ResolveCliJSONArgs(args, values)
	require.Len(t, out, 6)
	// 含空格 / 引号 / 分号的取值仍是单个 argv 元素，不被拆分。
	require.Equal(t, `hello; world "quoted"`, out[1])
	require.Equal(t, "zh-CN", out[3])
	require.Equal(t, `["a","b"]`, out[5])
}

func TestSafePluginRelPath(t *testing.T) {
	ok, err := SafePluginRelPath("./scripts/translate.py")
	require.NoError(t, err)
	require.Equal(t, "scripts/translate.py", ok)

	for _, bad := range []string{"/etc/passwd", "../x.sh", `..\x.sh`, "~/.x", "C:/x"} {
		_, err := SafePluginRelPath(bad)
		require.Error(t, err, "路径 %q 应被拒绝", bad)
	}
}
