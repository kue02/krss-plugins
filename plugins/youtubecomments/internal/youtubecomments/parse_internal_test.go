package youtubecomments

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseVideoID(t *testing.T) {
	cases := map[string]string{
		"https://www.youtube.com/watch?v=abcdefghijk":       "abcdefghijk",
		"https://youtu.be/abcdefghijk":                      "abcdefghijk",
		"https://www.youtube.com/shorts/abcdefghijk":        "abcdefghijk",
		"https://www.youtube.com/embed/abcdefghijk":         "abcdefghijk",
		"https://www.youtube.com/live/abcdefghijk":          "abcdefghijk",
		"https://www.youtube.com/watch?v=abcdefghijk&t=120": "abcdefghijk",
	}
	for url, want := range cases {
		got, err := parseVideoID(url)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	_, err := parseVideoID("https://example.com/post/123")
	require.Error(t, err)
}
