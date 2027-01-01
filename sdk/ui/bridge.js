/**
 * Krss 插件页面 bridge（SDK 侧，56-26）。
 *
 * 插件页面跑在 `sandbox="allow-scripts allow-popups allow-popups-to-escape-sandbox"` 的 iframe 里：origin 是 opaque，拿不到宿主的
 * DOM / cookie / localStorage，也不能 fetch 宿主接口（宿主 CSP 的 connect-src 'none'）。
 * 两侧唯一的通道是 postMessage —— 这个文件是**插件那一半**（宿主侧见
 * `frontend/src/plugins/bridge.ts`）。不引任何依赖、不给插件塞构建链：`<script src="./bridge.js">`
 * 之后直接用 `window.krss`。
 *
 * 协议（与宿主 bridge v2 一一对应）：
 *   插件 → 宿主  plugin:ready
 *               plugin:data.get|set|list|remove   {id, collection, key?, value?, prefix?}
 *               plugin:settings.get|set           {id, key?, value?}（读写自己的插件设置）
 *               plugin:entries.get                {id, entryId}
 *               plugin:entries.query              {id, filter?, limit?, offset?}
 *               plugin:entries.setRead            {id, entryId, read}
 *               plugin:entries.setStarred          {id, entryId, starred}
 *               plugin:feeds.list                 {id}
 *               plugin:panels.list                {id, entryId}
 *               plugin:actions.invoke             {id, actionId, params?}
 *               plugin:ui.toast                   {message}
 *               plugin:ui.confirm                 {id, title, body}
 *               plugin:ui.close                   {}（请求宿主关闭承载本页的模态框）
 *               plugin:navigate                   {viewId|entryId|settings:boolean}
 *               plugin:net.get                    {id, url, method?, headers?, body?}
 *               plugin:credentials.get            {id, site}
 *               plugin:credentials.set            {id, site, values}（只限本插件声明过的站点）
 *               plugin:loginVerify.createSession  {id, descriptor}（扫码风控内嵌安全验证）
 *               plugin:loginVerify.resume         {id, token}（验证完成后续扫，token 来自 createSession）
 *               plugin:hostEffects.apply         {id, effect, input?}（宿主效果通用通道，如整页显示效果）
 *               plugin:hostEffects.read          {id, effect}（读回某宿主效果当前持久化入参）
 *   宿主 → 插件  host:init                         {version, pluginId, permissions, locale, theme, entry?, feed?, view?, context?}
 *               host:theme                        {theme}（主题变化时主动推送，theme 与 host:init 的 theme 同形）
 *               host:data.result                  {id, value?, error?}
 *               host:entries.result               {id, entry?, error?}
 *               host:entries.query.result         {id, entries?, error?}
 *               host:feeds.result                 {id, feeds?, error?}
 *               host:panels.result                {id, panels?, error?}
 *               host:actions.result               {id, kind?, message?, error?}
 *               host:confirm.result               {id, confirmed, error?}
 *               host:settings.result              {id, values?, error?}
 *               host:net.result                   {id, status?, headers?, body?, error?}
 *               host:credentials.result           {id, values?, error?}
 *               host:loginVerify.result           {id, session? | result?, error?}
 *               host:hostEffects.result           {id, result? | input?, error?}
 *               host:export.result                {id, error?}
 *               host:event                        {type:"theme", theme, locale} 等（主题/语言变化；selection 等主动事件预留）
 *
 * 三条硬规矩：
 *   1. **只发 window.parent** —— 不往 top、不广播：插件数据只递给装它的那个窗口。
 *   2. **只收 host:* 且来自 window.parent** —— 别的窗口发来的 host:* 是冒名顶替宿主。
 *   3. **每条请求带自增 id + 10s 超时** —— 宿主卡住时插件能收尾（reject），不是永远转圈。
 */
(function () {
  "use strict";

  /** 协议版本（与宿主 BRIDGE_VERSION 对齐；插件可据此提示「SDK 太旧」） */
  var VERSION = 2;

  /** 单条请求超时：与宿主侧 BRIDGE_TIMEOUT_MS 同口径，两边同时兜底。 */
  var TIMEOUT_MS = 10000;

  /**
   * 大载荷请求（动作直调 / 网络代抓）的超时：5 分钟，与宿主侧 BRIDGE_INVOKE_TIMEOUT_MS /
   * BRIDGE_NET_TIMEOUT_MS 同口径。
   *
   * 为什么只有这两条放宽：动作直调与代抓是唯一可能带大载荷回来的调用 —— 主题商店导入要经宿主
   * 代抓下载最多 40MiB 的 VSIX（40MiB 按 512KiB/s 的慢链路要 ≈80s），宿主那两层现在都是
   * 5 分钟；沙箱这一侧不能比宿主短，否则「本来能成」的大包会先在这里被判超时。
   * 仍然是有界超时，不是永不超时。
   */
  var HEAVY_TIMEOUT_MS = 300000;

  /**
   * 目标 origin。沙箱 iframe 的 origin 是 opaque（宿主侧读到的 event.origin 恒为 "null"），
   * 给不出具体值，只能 "*"；安全性由「只发 window.parent」+ 宿主只认自己的 contentWindow 保证。
   */
  var TARGET_ORIGIN = "*";

  var seq = 0;
  /** id -> {resolve, reject, timer}（只在这条请求还没回执时存在） */
  var pending = Object.create(null);
  var initPayload = null;
  var initHandlers = [];
  var eventHandlers = [];
  /** 最近一次收到的主题（host:init / host:theme 都会更新）；未 init 时是空对象 */
  var themeValue = {};
  var themeHandlers = [];

  /**
   * 把宿主给的 `{变量名: 值}` 逐项写到 `<html>` 的 style 上。
   *
   * 契约 v2 §6.3：只写 setProperty，不拼整段 CSS、不碰别的内联样式；非法/非字符串值直接跳过，
   * 一个坏值不该把整套主题带崩。宿主是唯一来源，插件只负责落值。
   */
  function applyTheme(theme) {
    if (!theme || typeof theme !== "object" || Array.isArray(theme)) return;
    var root = document.documentElement;
    if (!root || !root.style) return;
    for (var name in theme) {
      if (!Object.prototype.hasOwnProperty.call(theme, name)) continue;
      var value = theme[name];
      if (typeof value !== "string" && typeof value !== "number") continue;
      root.style.setProperty(name, String(value));
    }
  }

  /**
   * 归一化主题载荷：兼容 `{theme:{…}}` 与直接一个 `{变量名:值}` 两种形状（host:theme 与 host:event 同口径）。
   * 非法/数组形状返回 null，调用方保留旧 themeValue。
   */
  function normalizeTheme(payload) {
    var next = payload && payload.theme && typeof payload.theme === "object" ? payload.theme : payload;
    if (next && typeof next === "object" && !Array.isArray(next)) return next;
    return null;
  }

  /** 落主题并通知全部订阅者：新主题有效才覆盖 themeValue，否则沿用旧值；订阅者始终拿到当前主题。 */
  function applyAndNotifyTheme(payload) {
    var next = normalizeTheme(payload);
    if (next) {
      themeValue = next;
      applyTheme(themeValue);
    }
    each(themeHandlers, themeValue);
  }

  /** 往宿主发一条消息（唯一出口：所有消息都经过这里，方便审计） */
  function post(type, payload) {
    window.parent.postMessage({ type: type, payload: payload || {} }, TARGET_ORIGIN);
  }

  function nextID() {
    seq += 1;
    return "r" + seq;
  }

  /**
   * 发一条要回执的请求：`id` 放进 payload（宿主 `requestIdOf` 先读 payload.id），
   * 超时后从 pending 里摘掉并 reject —— 迟到的回执不会二次结算。
   */
  function request(type, payload, timeoutMs) {
    var wait = timeoutMs || TIMEOUT_MS;
    return new Promise(function (resolve, reject) {
      var id = nextID();
      var body = { id: id };
      for (var key in payload) {
        if (Object.prototype.hasOwnProperty.call(payload, key)) body[key] = payload[key];
      }
      var timer = setTimeout(function () {
        delete pending[id];
        reject(new Error("bridge 超时：宿主 " + Math.round(wait / 1000) + " 秒没有回执（" + type + "）"));
      }, wait);
      pending[id] = { resolve: resolve, reject: reject, timer: timer };
      post(type, body);
    });
  }

  /** 结算一条回执；不认识的 id（超时后才回来的）直接丢。 */
  function settle(type, payload) {
    var id = payload.id;
    if (!id || !pending[id]) return;
    var waiter = pending[id];
    delete pending[id];
    clearTimeout(waiter.timer);
    if (payload.error) {
      waiter.reject(new Error(String(payload.error)));
      return;
    }
    if (type === "host:confirm.result") {
      waiter.resolve(payload.confirmed === true);
      return;
    }
    if (type === "host:entries.result") {
      waiter.resolve(payload.entry);
      return;
    }
    if (type === "host:settings.result") {
      // 设置回执：{values: {key: value}}
      waiter.resolve(payload.values || {});
      return;
    }
    if (type === "host:credentials.result") {
      // 站点凭证回执：{values: {field: value}}（站点未声明/出错时走上面的 payload.error）
      waiter.resolve(payload.values || {});
      return;
    }
    if (type === "host:entries.query.result") {
      // 列表查询回执：{entries: Entry[]}；后端空 slice 可能给 null，这里统一成 []
      waiter.resolve(Array.isArray(payload.entries) ? payload.entries : []);
      return;
    }
    if (type === "host:feeds.result") {
      waiter.resolve(Array.isArray(payload.feeds) ? payload.feeds : []);
      return;
    }
    if (type === "host:panels.result") {
      waiter.resolve(Array.isArray(payload.panels) ? payload.panels : []);
      return;
    }
    if (type === "host:tasks.result") {
      // 任务回执：list 回 {tasks: Task[]}，submit/get/cancel 回 {task: Task}；
      // 出错已在上面按 payload.error reject 掉。
      waiter.resolve(payload.tasks !== undefined
        ? (Array.isArray(payload.tasks) ? payload.tasks : [])
        : payload.task);
      return;
    }
    if (type === "host:actions.result") {
      // 动作回执：成功 {kind, message, payload}、失败走上面的 payload.error。
      // payload 必须原样带回：扫码登录的二维码在 payload.image 里，丢了插件就拿不到图。
      waiter.resolve({ kind: payload.kind, message: payload.message, payload: payload.payload });
      return;
    }
    if (type === "host:hostEffects.result") {
      // 宿主效果回执：apply 回 {result: {applied, skipped, failed}}，read 回 {input}（可空）；
      // 出错已在上面按 payload.error reject 掉。
      waiter.resolve(
        payload.result !== undefined
          ? payload.result
          : (payload.input === undefined ? null : payload.input)
      );
      return;
    }
    if (type === "host:net.result") {
      // 代抓回执：{status, headers, body}（错误已在上面按 payload.error reject 掉）。
      waiter.resolve({
        status: payload.status,
        headers: payload.headers || {},
        body: payload.body === undefined || payload.body === null ? "" : payload.body
      });
      return;
    }
    if (type === "host:loginVerify.result") {
      // 内嵌安全验证回执：createSession 回 {token,url,expiresAt}；resume 回 InvokeResult
      if (payload.session !== undefined) {
        waiter.resolve(payload.session);
        return;
      }
      waiter.resolve(payload.result);
      return;
    }
    waiter.resolve(payload.value);
  }

  function each(list, payload) {
    for (var i = 0; i < list.length; i += 1) {
      // 插件自己的回调抛错不该带走别的监听者（也不该把 bridge 弄挂）
      try {
        list[i](payload);
      } catch (err) {
        if (window.console && window.console.error) window.console.error(err);
      }
    }
  }

  window.addEventListener("message", function (event) {
    // ① 只认宿主：别的窗口（含同文档脚本）发 host:* 是冒名顶替，整条丢掉
    if (event.source !== window.parent) return;
    var data = event.data;
    if (!data || typeof data.type !== "string") return;
    // ② 只认 host: 前缀：插件自己发出去的 plugin:* 绝不会被当成回执
    if (data.type.indexOf("host:") !== 0) return;
    var payload = data.payload || {};

    if (data.type === "host:init") {
      initPayload = payload;
      if (payload.theme && typeof payload.theme === "object") {
        themeValue = payload.theme;
        applyTheme(themeValue);
      }
      each(initHandlers, payload);
      // 契约 v2 §6.3：init 已经带过一份主题，这里补发一次 onTheme 回调（不重复 setProperty 之外的动作）
      each(themeHandlers, themeValue);
      return;
    }
    if (data.type === "host:theme") {
      applyAndNotifyTheme(payload);
      return;
    }
    if (data.type === "host:event") {
      // 主题/语言变化走这里（宿主 sendTheme）：type==="theme" 时先按主题刷新，再照常派发事件订阅者；
      // 非 theme 事件只走 eventHandlers，不动主题状态。
      if (payload.type === "theme") {
        applyAndNotifyTheme(payload);
      }
      each(eventHandlers, payload);
      return;
    }
    settle(data.type, payload);
  });

  function dataRequest(action, payload) {
    return request("plugin:data." + action, payload);
  }

  function settingsRequest(action, payload) {
    return request("plugin:settings." + action, payload);
  }

  function credentialsRequest(action, payload) {
    // 读凭证时宿主可能在多账号站点上弹「选择账号」弹层，等用户操作的时间远超默认 10s；
    // 用与大载荷请求一致的 5 分钟超时，避免弹层还开着插件就先超时放弃。
    return request(
      "plugin:credentials." + action,
      payload,
      action === "get" ? HEAVY_TIMEOUT_MS : TIMEOUT_MS
    );
  }

  function requireText(name, value) {
    var text = value === undefined || value === null ? "" : String(value);
    if (!text) throw new Error(name + " 不能为空");
    return text;
  }

  /**
   * 站点必须是非空**字符串**：数字/对象/布尔一律本地抛错、不发宿主。
   * （requireText 会把任何值 String() 化，凭证的 site 不能这样宽容 —— 会把 `[object Object]` 当成站点。）
   */
  function requireSite(value) {
    if (typeof value !== "string") throw new Error("site 必须是字符串");
    return requireText("site", value);
  }

  /**
   * 插件的全部能力面。
   *
   * 数据值一律是**不透明字符串**（宿主一个字节都不改）：`set` 收对象时由这里 JSON 序列化，
   * `get` 原样返回字符串，要不要 parse 由插件自己决定。
   */
  window.krss = {
    version: VERSION,

    /** 通知宿主「我起来了」（宿主不依赖它，但排障时能看到握手） */
    ready: function () {
      post("plugin:ready", { version: VERSION });
    },

    /** 收 host:init；init 已经到过就立刻回调（页面晚挂脚本也不会错过） */
    onInit: function (fn) {
      if (typeof fn !== "function") return;
      if (initPayload) {
        fn(initPayload);
        return;
      }
      initHandlers.push(fn);
    },

    /** 收宿主主动事件（selection 等）；v1 宿主还没发，先留接口 */
    onEvent: function (fn) {
      if (typeof fn === "function") eventHandlers.push(fn);
    },

    /** 插件设置：与「设置 → 插件」里那张卡片共用同一份值（键 plugin.<id>.<key>） */
    settings: {
      get: function () {
        return settingsRequest("get", {});
      },
      set: function (key, value) {
        return settingsRequest("set", {
          key: requireText("key", key),
          value: typeof value === "string" ? value : JSON.stringify(value)
        });
      }
    },

    data: {
      get: function (collection, key) {
        return dataRequest("get", {
          collection: requireText("collection", collection),
          key: requireText("key", key)
        });
      },
      set: function (collection, key, value) {
        return dataRequest("set", {
          collection: requireText("collection", collection),
          key: requireText("key", key),
          // 宿主只收字符串：对象/数组在这里序列化，数字/布尔也转成字符串
          value: typeof value === "string" ? value : JSON.stringify(value)
        });
      },
      list: function (collection, prefix) {
        return dataRequest("list", {
          collection: requireText("collection", collection),
          prefix: prefix ? String(prefix) : ""
        });
      },
      remove: function (collection, key) {
        return dataRequest("remove", {
          collection: requireText("collection", collection),
          key: requireText("key", key)
        });
      }
    },

    entries: {
      /** 读一条条目（正文要不要得到看插件声明的 entries:read / entries:full） */
      get: function (id) {
        return request("plugin:entries.get", { entryId: requireText("entryId", id) });
      },
      /**
       * 查一批条目（契约 v2 §6.5）：filter 兼容 {types?,feedIds?,unread?,starred?,search?,sort?}，
       * limit 1..100（宿主兜底 30），offset >= 0。返回 Promise<Entry[]>（不带正文）。
       */
      query: function (options) {
        var opts = options || {};
        var payload = {
          filter: opts.filter && typeof opts.filter === "object" ? opts.filter : {}
        };
        if (opts.limit !== undefined && opts.limit !== null) payload.limit = opts.limit;
        if (opts.offset !== undefined && opts.offset !== null) payload.offset = opts.offset;
        return request("plugin:entries.query", payload);
      },
      /**
       * 标记已读 / 未读（需 entries:write 权限）。read=true 标已读，false 标未读；
       * 其余形状的值按 false 处理（与宿主布尔归一化同口径）。
       */
      setRead: function (entryId, read) {
        return request("plugin:entries.setRead", {
          entryId: requireText("entryId", entryId),
          read: read === true
        });
      },
      /** 星标 / 取消星标（需 entries:write 权限）；非 true 一律按 false。 */
      setStarred: function (entryId, starred) {
        return request("plugin:entries.setStarred", {
          entryId: requireText("entryId", entryId),
          starred: starred === true
        });
      }
    },

    /** 列订阅源（契约 v2 §6.5）：只回身份与展示字段，不含凭证 / 代理配置 */
    feeds: {
      list: function () {
        return request("plugin:feeds.list", {});
      }
    },

    /** 列某条目上命中的面板（契约 v2 §6.5） */
    panels: {
      list: function (options) {
        var opts = options || {};
        return request("plugin:panels.list", {
          entryId: requireText("entryId", opts.entryId)
        });
      }
    },

    /**
     * 后台任务通道：提交 / 查询 / 取消 / 列任务。
     * 复用宿主既有插件任务接口，归属校验与状态轮询在后端；bridge 只做 postMessage 转发。
     *   submit(handler, input?) → Promise<Task>
     *   get(taskId)             → Promise<Task>
     *   cancel(taskId)          → Promise<Task>
     *   list()                  → Promise<Task[]>
     */
    tasks: {
      submit: function (handler, input) {
        return request("plugin:tasks.submit", {
          handler: requireText("handler", handler),
          input: input === undefined || input === null ? null : input
        });
      },
      get: function (taskId) {
        return request("plugin:tasks.get", { taskId: requireText("taskId", taskId) });
      },
      cancel: function (taskId) {
        return request("plugin:tasks.cancel", { taskId: requireText("taskId", taskId) });
      },
      list: function () {
        return request("plugin:tasks.list", {});
      }
    },

    /** 调本插件自己声明的动作（契约 v2 §6.5）：只允许 manifest 里声明过的 actionId */
    actions: {
      invoke: function (options) {
        var opts = options || {};
        return request("plugin:actions.invoke", {
          actionId: requireText("actionId", opts.actionId),
          params: opts.params && typeof opts.params === "object" ? opts.params : {}
        }, HEAVY_TIMEOUT_MS);
      }
    },

    /**
     * 宿主效果通用通道：apply 把中性参数交给宿主写状态（如整页显示效果 `screen.write`），
     * read 读回某效果当前持久化入参。需要对应能力权限（如 `screen.write`）；未声明 / 未授权
     * 宿主回 `permission denied: <capability>`。
     *   apply(effect, input?) → Promise<{applied, skipped, failed}>
     *   read(effect)          → Promise<unknown | null>（执行器无读回能力时为 null）
     */
    hostEffects: {
      apply: function (effect, input) {
        return request("plugin:hostEffects.apply", {
          effect: requireText("effect", effect),
          input: input === undefined || input === null ? null : input
        });
      },
      read: function (effect) {
        return request("plugin:hostEffects.read", {
          effect: requireText("effect", effect)
        });
      }
    },

    /**
     * 宿主的网络代抓（视频评论插件用）。
     *
     * 沙箱页面自己不能联网（opaque origin + CSP connect-src 'none'），只能请宿主代抓。
     * 要声明 network 权限，否则宿主回 permission denied。返回 Promise<{status, headers, body}>。
     * 这条给 5 分钟超时（HEAVY_TIMEOUT_MS），与宿主侧 BRIDGE_NET_TIMEOUT_MS 一致：
     * 一次代抓最多 40MiB，按 512KiB/s 的慢链路要 ≈80s。
     */
    net: {
      get: function (url, opts) {
        var options = opts || {};
        return request(
          "plugin:net.get",
          {
            url: requireText("url", url),
            method: options.method ? String(options.method) : "",
            headers: options.headers || {},
            body: options.body === undefined || options.body === null ? "" : String(options.body)
          },
          HEAVY_TIMEOUT_MS
        );
      }
    },

    /**
     * 站点共享凭证（契约 v2）：按站点存、跨插件共享，插件只能碰 manifest.credentialSites
     * 声明过的站点（否则宿主拒绝）。值是真值，插件要拿它去拼登录态。
     *   get(site) → Promise<{field: value}>（没填过就是空对象）
     *   set(site, values) → Promise<{field: value}>（空串 = 删该字段）
     */
    credentials: {
      get: function (site) {
        return credentialsRequest("get", { site: requireSite(site) });
      },
      set: function (site, values) {
        return credentialsRequest("set", {
          site: requireSite(site),
          values: values || {}
        });
      }
    },

    /**
     * 内嵌登录安全验证（扫码遇到风控时用）：
     *   createSession(descriptor) → Promise<{token, url, expiresAt}>（宿主签发短期代理会话，iframe 加载 url）
     *   resume(token) → Promise<InvokeResult>（验证完成后凭 createSession 返回的 token 续扫，重新拉起二维码）
     * 需要 credentials 权限；descriptor 结构由插件 manifest 的二维码轮询结果给出。
     */
    loginVerify: {
      createSession: function (descriptor) {
        var d = descriptor && typeof descriptor === "object" && !Array.isArray(descriptor) ? descriptor : {};
        return request("plugin:loginVerify.createSession", { descriptor: d });
      },
      resume: function (token) {
        return request(
          "plugin:loginVerify.resume",
          { token: requireText("token", token) },
          HEAVY_TIMEOUT_MS
        );
      }
    },

    /** 宿主提示条（不等回执） */
    toast: function (message) {
      post("plugin:ui.toast", { message: message === undefined ? "" : String(message) });
    },

    /** 宿主用 HeroUI Modal 画的确认框；没接确认能力的宿主一律回 false */
    confirm: function (title, body) {
      return request("plugin:ui.confirm", {
        title: title === undefined ? "" : String(title),
        body: body === undefined ? "" : String(body)
      });
    },

    /** 请求宿主关闭承载本页的模态框（pageModal 的取消/完成按钮用；设置页里无效果） */
    close: function () {
      post("plugin:ui.close", {});
    },

    /**
     * 把文本写进系统剪贴板：Promise<true>。优先 navigator.clipboard，被拒时宿主用
     * execCommand("copy") 回退；文本上限 1 MiB，超限或宿主拒绝时 reject。
     */
    copyText: function (text) {
      return request("plugin:clipboard.write", {
        text: text === undefined || text === null ? "" : String(text)
      });
    },

    /**
     * 用系统浏览器打开外部链接：Promise<true>。只接受 http/https 绝对地址，
     * 宿主以 noopener,noreferrer 打开新标签；非法 scheme 时 reject（浏览器拦截弹窗不报错）。
     */
    openExternal: function (url) {
      return request("plugin:external.open", { url: requireText("url", url) });
    },

    /**
     * 让宿主把文本存成文件（触发浏览器下载）：Promise<true>。
     *   saveFile(filename, content, mime?)
     * 文件名由宿主清洗（去路径/控制字符、限长 200），内容上限 10 MiB，mime 缺省 text/plain。
     */
    saveFile: function (filename, content, mime) {
      var payload = {
        filename: filename === undefined || filename === null ? "" : String(filename),
        content: content === undefined || content === null ? "" : String(content)
      };
      if (mime) payload.mime = String(mime);
      return request("plugin:file.save", payload);
    },

    /**
     * 只允许「切视图 / 打开条目 / 打开宿主设置」三种，其余键丢掉（沙箱不能揣任意 URL 进宿主路由）。
     * settings: true 打开宿主设置弹窗（插件标签页）；与 viewId / entryId 互斥，宿主按 viewId → entryId → settings 取首个命中。
     */
    navigate: function (target) {
      var options = target || {};
      var payload = {};
      if (options.viewId) payload.viewId = String(options.viewId);
      if (options.entryId) payload.entryId = String(options.entryId);
      if (options.settings === true) payload.settings = true;
      post("plugin:navigate", payload);
    },

    /**
     * 订阅主题变化（契约 v2 §6.3）：host:init / host:theme / host:event(theme) 到达时都会回调。
     * 始终登记在册：已 init 过再注册也立刻拿到当前主题，晚注册的回调随后也能收到后续主题变化。
     */
    onTheme: function (fn) {
      if (typeof fn !== "function") return;
      themeHandlers.push(fn);
      if (initPayload) fn(themeValue);
    },

    /** 当前主题 CSS 变量（未 init 时给空对象，调用方 `??` 兜底） */
    theme: function () {
      return themeValue || {};
    }
  };
})();
