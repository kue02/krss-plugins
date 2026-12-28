package plugin

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// 登录动作（契约 v2 §4.4）的最小元数据：schema 动作上的 loginSite 字段与 IsLoginAction 判定。

func TestSchemaAction_LoginSite_Unmarshal(t *testing.T) {
	var s SettingsSchema
	require.NoError(t, json.Unmarshal([]byte(`{"groups":[{"id":"login","actions":[{"id":"start","result":"qr","pollAction":"poll","loginSite":"bilibili","label":"扫码登录"}]}]}`), &s))

	require.Len(t, s.Groups, 1)
	action := s.Groups[0].Actions[0]
	require.Equal(t, "bilibili", action.LoginSite)
	require.Equal(t, "poll", action.PollAction)
	require.True(t, action.IsLoginAction())
}

func TestSchemaAction_IsLoginAction(t *testing.T) {
	cases := []struct {
		name   string
		action SchemaAction
		want   bool
	}{
		{"qr + loginSite = 登录动作", SchemaAction{Result: ResultKindQR, LoginSite: "bilibili"}, true},
		{"qr 但未声明 loginSite = 宿主无法归类", SchemaAction{Result: ResultKindQR, LoginSite: ""}, false},
		{"loginSite 纯空白 = 未声明", SchemaAction{Result: ResultKindQR, LoginSite: "   "}, false},
		{"非 qr 结果即使带 loginSite 也不算", SchemaAction{Result: "toast", LoginSite: "bilibili"}, false},
		{"空动作不算", SchemaAction{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, tc.action.IsLoginAction())
		})
	}
}
