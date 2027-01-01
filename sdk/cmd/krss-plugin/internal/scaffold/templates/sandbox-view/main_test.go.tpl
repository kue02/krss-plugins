package main

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin/conformance"
)

// 契约自检：身份、权限词、视图声明等按宿主归一后的结果判。
func TestPluginConformance(t *testing.T) {
	report := conformance.Run(context.Background(), Plugin{}, conformance.Options{})
	require.True(t, report.OK(), "%s", report.Error())
}
