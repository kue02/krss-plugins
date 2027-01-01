<!doctype html>
<html lang="zh">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{.Name}}</title>
  <link rel="stylesheet" href="./plugin-ui.css">
</head>
<body>
  <main class="krss-plugin-page">
    <h1>{{.Name}}</h1>
    <p id="status">正在初始化…</p>
  </main>
  <script src="./bridge.js"></script>
  <script>
    krss.ready();
    krss.onInit(function (init) {
      // init = {version, pluginId, permissions, locale, theme, entry?, feed?, view?, context?}
      document.getElementById("status").textContent = "已连接宿主，插件：" + (init.pluginId || "");
    });
    krss.onTheme(function (theme) {
      // 主题变化回调；首屏主题已随 host:init 到达，这里不必重跑首屏。
    });
  </script>
</body>
</html>
