package plugin_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
)

// TestView_ListDetailJSONRoundTrip 契约 v2 §5.2/§5.3：ListSpec / DetailSpec 要能原样
// 序列化给前端，未知字段值不拒绝、不裁剪（宿主渲染时再按 §5.5 回退）。
func TestView_ListDetailJSONRoundTrip(t *testing.T) {
	view := plugin.View{
		ID:     "bili.hot",
		Label:  "B站热门",
		Kind:   plugin.ViewKindDeclarative,
		Chrome: "badge",
		List: &plugin.ListSpec{
			Layout:  "grid",
			GroupBy: "date",
			Density: "compact",
			Card: &plugin.ListCard{
				Kind:       "video",
				Rows:       []string{"title", "media", "meta"},
				TitleLines: 2,
				Media:      &plugin.CardMedia{Position: "top", Aspect: "16:9"},
			},
			Sort:    &plugin.ListSort{Field: "date", Dir: "desc"},
			Filter:  &plugin.ListFilter{Types: []string{"video"}, FeedIDs: []int64{7}, Keyword: "前端"},
			Actions: []string{"read", "star", "open"},
			Toolbar: []string{"density"},
		},
		Detail: &plugin.DetailSpec{
			Header:  "title-meta",
			Actions: []string{"read", "star", "open"},
			Mode:    "host",
			Media:   &plugin.DetailMedia{Type: "video", Position: "top", Aspect: "16:9"},
			// P3 不渲染 panels，但要原样透传给 P4：
			Panels: json.RawMessage(`[{"slot":"entry.detail.footer","title":"评论"}]`),
		},
	}

	raw, err := json.Marshal(view)
	require.NoError(t, err)

	var back plugin.View
	require.NoError(t, json.Unmarshal(raw, &back))
	require.NotNil(t, back.List)
	require.Equal(t, "grid", back.List.Layout)
	require.Equal(t, "video", back.List.Card.Kind)
	require.Equal(t, "16:9", back.List.Card.Media.Aspect)
	require.Equal(t, "desc", back.List.Sort.Dir)
	require.Equal(t, []int64{7}, back.List.Filter.FeedIDs)
	require.NotNil(t, back.Detail)
	require.Equal(t, "title-meta", back.Detail.Header)
	require.Equal(t, "video", back.Detail.Media.Type)
	require.JSONEq(t, `[{"slot":"entry.detail.footer","title":"评论"}]`, string(back.Detail.Panels))
}

// TestView_UnknownValuesPassThrough 未知取值（如 layout:"masonry"、media.type:"hologram"）
// 后端不拒绝、原样透传，交由宿主按 §5.5 回退。
func TestView_UnknownValuesPassThrough(t *testing.T) {
	view := plugin.View{
		ID:    "weird",
		Label: "未知",
		Kind:  plugin.ViewKindDeclarative,
		List:  &plugin.ListSpec{Layout: "masonry"},
		Detail: &plugin.DetailSpec{
			Header: "cosmic",
			Media:  &plugin.DetailMedia{Type: "hologram"},
		},
	}
	raw, err := json.Marshal(view)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"layout":"masonry"`)
	require.Contains(t, string(raw), `"type":"hologram"`)
}
