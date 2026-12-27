/* B 站评论面板。
 *
 * 运行在沙箱 iframe 里：自身不能联网，出网一律走 krss.net（宿主代理，需 network 权限）。
 * 取数接口（匿名可用，无需 wbi 签名，实测 2026-11）：
 *   x/web-interface/view?bvid=  → data.aid
 *   x/v2/reply/main?type=1&oid=<aid>&mode=2&ps=20&next=<cursor> → data.replies + data.cursor
 *   （老接口 x/v2/reply 未登录只回 3 条热评、翻不动，故用 reply/main 游标分页）
 * 安全：正文一律 textContent 写入，绝不拼 innerHTML，避免 XSS。
 */
(function () {
  "use strict";

  var krss = window.krss;
  var appEl = document.getElementById("app");
  var statusEl = document.getElementById("status");
  var listEl = document.getElementById("list");
  var footerEl = document.getElementById("footer");

  // 实测完整 Chrome UA 会被 B 站风控（-352）；简短的 Mozilla/5.0 反而稳定返回评论。
  var BILI_UA = "Mozilla/5.0";

  // B 站接口对无 buvid 的请求会偶发 -352 风控；先领一对匿名 buvid 放进 Cookie。
  // 只用于插件自身的匿名请求，绝不带宿主登录态。
  function biliHeaders() {
    var h = { referer: "https://www.bilibili.com/", "user-agent": BILI_UA };
    var parts = [];
    if (state.cookie) parts.push(state.cookie);
    if (state.userCookie) parts.push(state.userCookie);
    if (parts.length) h.cookie = parts.join("; ");
    return h;
  }

  // 用户在面板里粘贴的 B 站 Cookie（含 SESSDATA）。只存本机插件数据，
  // 只随代抓请求发往 bilibili.com，宿主不会读取也不会外传。
  function normalizeCookie(raw) {
    return String(raw || "")
      .replace(/^\s*cookie\s*:\s*/i, "")
      .replace(/[\r\n]+/g, "; ")
      .trim();
  }

  var locale = "zh";

  // 分页状态：pn 当前页、total 总条数、loaded 已渲染条数；loading 防重复请求。
  // mode：2=最新、3=最热（两者匿名都能翻完，实测 2026-11）。
  var state = { aid: "", pn: 0, total: 0, loaded: 0, loading: false, end: false, next: 0, offset: "", cookie: "", userCookie: "", url: "", mode: 3, buvidRetried: false };
  /** 设置折叠框里的 textarea；加载已存 Cookie 后要回填它（state 有值 ≠ 界面有值） */
  var cookieInput = null;
  var observer = null;
  /** 滚动到底自动加载是否已绑定（只绑一次）。 */
  var scrollBound = false;
  /** 排序切换按钮：{ 2: 最新按钮, 3: 最热按钮 } */
  var sortButtons = null;
  /**
   * 重载代号：每次 load() 自增。切排序/换条目时上一模式的请求可能还在飞，
   * 回来若发现代号已变就丢弃，避免旧数据 clear+append 污染新列表（krss.net 无 abort）。
   */
  var loadEpoch = 0;
  /** 子回复缓存：按父评论 rpid 存已拉到的回复，收起再展开 / 切排序重绘都不会重复请求。 */
  var replyCache = Object.create(null);

  function setState(s) {
    appEl.setAttribute("data-state", s);
  }

  // 登录 B 站（可选）：评论匿名即可完整加载（实测可翻完全部），登录真正的作用是让
  // 应用内原生播放器拿到更高清晰度（匿名最高 720P，登录/VIP 档位更高），见 bilibili_play_service.go。
  function renderSettings() {
    if (appEl.querySelector(".kc-settings")) return;
    var details = make("details", "kc-settings");
    var summary = make("summary", "kc-settings-summary", "登录 B 站（可选，解锁更高画质）");
    details.appendChild(summary);
    var body = make("div", "kc-settings-body");
    var hint = make(
      "p",
      "kc-settings-hint",
      "登录只用于让应用内播放器拿到更高清晰度（匿名最高 720P），不会多出评论。可粘贴浏览器里的 B 站 Cookie（需包含 SESSDATA），只存本机插件数据，仅随请求发往 bilibili.com。"
    );
    var input = make("textarea", "kc-settings-input");
    input.rows = 2;
    input.placeholder = "SESSDATA=...; bili_jct=...";
    input.value = state.userCookie || "";
    cookieInput = input;
    var actions = make("div", "kc-settings-actions");
    var save = make("button", "kc-settings-save", "保存并刷新");
    save.type = "button";
    var clearBtn = make("button", "kc-settings-clear", "清除");
    clearBtn.type = "button";
    var feedback = make("span", "kc-settings-feedback", "");
    var qrBtn = make("button", "kc-settings-qr", "扫码登录");
    qrBtn.type = "button";
    actions.appendChild(qrBtn);
    actions.appendChild(save);
    actions.appendChild(clearBtn);
    actions.appendChild(feedback);
    body.appendChild(hint);
    body.appendChild(input);
    body.appendChild(actions);
    details.appendChild(body);
    appEl.insertBefore(details, statusEl);

    function persist(value, label) {
      var v = normalizeCookie(value);
      if (!krss || (!krss.credentials && !krss.settings)) {
        feedback.textContent = "当前环境不支持保存";
        return;
      }
      var saving = krss.credentials
        ? krss.credentials.set("bilibili", { cookie: v })
        : krss.settings.set("bili_cookie", v);
      saving
        .then(function () {
          state.userCookie = v;
          input.value = v;
          feedback.textContent = label;
          if (state.url) load(state.url, state.mode);
        })
        .catch(function () {
          feedback.textContent = "保存失败";
        });
    }

    save.addEventListener("click", function () {
      persist(input.value, "已保存");
    });
    clearBtn.addEventListener("click", function () {
      persist("", "已清除");
    });
    qrBtn.addEventListener("click", function () {
      openQrLogin(persist);
    });
  }

  // 排序切换：最新(mode=2) / 最热(mode=3)。切换时从第 1 页重载。
  function renderSortBar() {
    // 排序胶囊放在 #sort 里，与「评论 · N」同处 .kc-toolbar 一行（不另起一行）。
    var host = document.getElementById("sort");
    if (!host || host.childElementCount) return;
    var options = [
      { mode: 3, label: "最热" },
      { mode: 2, label: "最新" },
    ];
    sortButtons = {};
    options.forEach(function (opt) {
      var btn = make("button", "kc-sort-btn" + (state.mode === opt.mode ? " kc-sort-btn-active" : ""), opt.label);
      btn.type = "button";
      btn.setAttribute("data-mode", String(opt.mode));
      btn.addEventListener("click", function () {
        if (state.mode === opt.mode) return;
        state.mode = opt.mode;
        updateSortBar();
        if (state.url) load(state.url, opt.mode);
      });
      sortButtons[opt.mode] = btn;
      host.appendChild(btn);
    });
  }

  function updateSortBar() {
    if (!sortButtons) return;
    Object.keys(sortButtons).forEach(function (m) {
      sortButtons[m].classList.toggle("kc-sort-btn-active", Number(m) === state.mode);
    });
  }

  // 扫码登录：二维码与轮询都由宿主代劳（插件 iframe 不能联网），插件只负责展示。
  // 扫码登录：插件自己的 login.start/login.poll 动作负责联网（iframe 不能联网），插件只展示。
  function openQrLogin(onLoggedIn) {
    if (!krss || !krss.actions || typeof krss.actions.invoke !== "function") {
      window.alert("当前环境不支持扫码登录");
      return;
    }
    var overlay = make("div", "kc-qr-overlay");
    var modal = make("div", "kc-qr-modal");
    var title = make("div", "kc-qr-title", "扫码登录 B 站");
    var hint = make(
      "p",
      "kc-qr-hint",
      "用另一台设备扫码，或截图后用 B 站 App 从相册识别；成功后会自动保存登录 Cookie。"
    );
    var img = make("img", "kc-qr-img");
    img.alt = "B 站登录二维码";
    var status = make("p", "kc-qr-status", "二维码生成中…");
    var close = make("button", "kc-qr-close", "关闭");
    close.type = "button";
    modal.appendChild(title);
    modal.appendChild(hint);
    modal.appendChild(img);
    modal.appendChild(status);
    modal.appendChild(close);
    overlay.appendChild(modal);
    document.body.appendChild(overlay);

    var timer = null;
    var stopped = false;
    function stop() {
      stopped = true;
      if (timer) {
        window.clearInterval(timer);
        timer = null;
      }
    }
    function dismiss() {
      stop();
      if (overlay.parentNode) overlay.parentNode.removeChild(overlay);
    }
    close.addEventListener("click", dismiss);

    krss.actions
      .invoke({ actionId: "login.start" })
      .then(function (res) {
        if (stopped) return;
        var qr = (res && res.payload) || {};
        if (!qr.image) throw new Error("empty qr");
        img.src = qr.image;
        status.textContent = qr.statusMap && qr.statusMap.not_scanned ? qr.statusMap.not_scanned : "等待扫码…";
        var poll = qr.poll || {};
        var pollAction = poll.actionId || "login.poll";
        var pollParams = poll.params || {};
        var pollBusy = false;
        var pollFail = 0;
        timer = window.setInterval(function () {
          if (pollBusy) return;
          pollBusy = true;
          krss.actions
            .invoke({ actionId: pollAction, params: pollParams })
            .then(function (pollRes) {
              pollFail = 0;
              if (stopped) return;
              var payload = (pollRes && pollRes.payload) || {};
              var st = payload.status || "";
              if (st === "scanned") {
                status.textContent = (qr.statusMap && qr.statusMap.scanned) || "已扫码，请在手机上确认";
              } else if (st === "expired") {
                status.textContent = (qr.statusMap && qr.statusMap.expired) || "二维码已过期，请关闭后重试";
                stop();
              } else if (st === "success") {
                status.textContent = "登录成功，正在保存…";
                stop();
                var cookie = "";
                try {
                  var creds = payload.credentials && payload.credentials.values ? payload.credentials.values : {};
                  cookie = creds.cookie || (pollRes && pollRes.cookie) || "";
                } catch (e) {
                  cookie = "";
                }
                onLoggedIn(cookie, "已保存登录 Cookie");
                dismiss();
              } else if (st === "error" || st === "risk_control") {
                status.textContent = payload.message || "登录失败，请关闭后重试";
                if (st === "error") stop();
              }
            })
            .catch(function () {
              pollFail += 1;
              if (!stopped) {
                status.textContent =
                  pollFail >= 5 ? "状态查询失败，请关闭后重试" : "状态获取失败，正在重试…";
              }
              if (pollFail >= 5) stop();
            })
            .then(function () {
              pollBusy = false;
            });
        }, poll.intervalMs || 1500);
      })
      .catch(function () {
        status.textContent = "二维码生成失败，请稍后重试";
      });
  }

  function applyTheme(theme) {
    if (!theme) return;
    var root = document.documentElement;
    Object.keys(theme).forEach(function (k) {
      var v = theme[k];
      if (typeof v === "string" && v) root.style.setProperty(k, v);
    });
  }

  function clear(node) {
    while (node.firstChild) node.removeChild(node.firstChild);
  }

  function make(tag, cls, text) {
    var n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text !== undefined && text !== null) n.textContent = String(text);
    return n;
  }

  function formatCount(n) {
    var num = Number(n) || 0;
    try {
      return new Intl.NumberFormat(locale === "en" ? "en-US" : "zh-CN").format(num);
    } catch (e) {
      return String(num);
    }
  }

  function formatTime(sec) {
    var t = Number(sec);
    if (!t || t <= 0) return "";
    var ms = t * 1000;
    var diff = Date.now() - ms;
    var min = 60 * 1000;
    var hour = 60 * min;
    var day = 24 * hour;
    if (diff < min) return "刚刚";
    if (diff < hour) return Math.floor(diff / min) + " 分钟前";
    if (diff < day) return Math.floor(diff / hour) + " 小时前";
    if (diff < 30 * day) return Math.floor(diff / day) + " 天前";
    var d = new Date(ms);
    var pad = function (x) {
      return x < 10 ? "0" + x : "" + x;
    };
    return d.getFullYear() + "-" + pad(d.getMonth() + 1) + "-" + pad(d.getDate());
  }

  // 从条目 URL 解析 BV 号或 av 号；解析不到返回 null。
  function parseBili(url) {
    if (!url) return null;
    var s = String(url);
    var bv = s.match(/BV[0-9A-Za-z]{10}/);
    var av = s.match(/\/av(\d+)/i) || s.match(/[?&]aid=(\d+)/);
    var out = { bvid: bv ? bv[0] : "", aid: av ? av[1] : "" };
    if (!out.bvid && !out.aid) return null;
    return out;
  }

  function getJSON(url, opts) {
    return krss.net.get(url, opts || {}).then(function (res) {
      if (!res || res.status < 200 || res.status >= 300) {
        throw new Error("http " + (res && res.status));
      }
      try {
        return JSON.parse(res.body);
      } catch (e) {
        throw new Error("bad json");
      }
    });
  }

  function renderSkeleton() {
    clear(listEl);
    clear(footerEl);
    statusEl.textContent = "评论加载中…";
    setState("loading");
    for (var i = 0; i < 5; i++) {
      var li = make("li", "kc-item kc-skeleton");
      li.appendChild(make("div", "kc-avatar kc-sk-block"));
      var body = make("div", "kc-body");
      body.appendChild(make("div", "kc-sk-line kc-sk-40"));
      body.appendChild(make("div", "kc-sk-line kc-sk-90"));
      body.appendChild(make("div", "kc-sk-line kc-sk-70"));
      li.appendChild(body);
      listEl.appendChild(li);
    }
  }

  function makeLink(url, text) {
    var a = make("a", "kc-link", text);
    a.href = url || "#";
    a.target = "_blank";
    a.rel = "noopener noreferrer";
    return a;
  }

  function renderFallback(url) {
    clear(listEl);
    clear(footerEl);
    setState("error");
    statusEl.textContent = "暂时取不到评论";
    var wrap = make("div", "kc-fallback");
    wrap.appendChild(make("span", null, "可以前往原站查看完整评论。"));
    wrap.appendChild(makeLink(url, "去原站查看"));
    listEl.appendChild(wrap);
  }

  // ---- 子回复（楼中楼）----
  // 缓存条目字段：replies 已加载回复；preview 接口内嵌预览（请求失败时兜底）；
  // total 总回复数；count 顶层 rcount；page 已加载页；end 是否到底；
  // loading/error 请求状态；loaded 是否成功拉过；expanded 展开态；view 当前 DOM 引用。
  function getReplyEntry(rpid, preview, count) {
    var e = replyCache[rpid];
    if (!e) {
      e = {
        rpid: rpid,
        replies: [],
        preview: preview || [],
        total: count > 0 ? count : null,
        count: count || 0,
        page: 0,
        end: false,
        loading: false,
        error: false,
        loaded: false,
        expanded: false,
        view: null,
      };
      replyCache[rpid] = e;
    }
    return e;
  }

  function replyCountLabel(entry) {
    var n = entry.total != null ? entry.total : entry.count;
    return n > 0 ? " (" + formatCount(n) + ")" : "";
  }

  function updateReplyToggle(entry) {
    if (!entry.view) return;
    entry.view.toggle.textContent = entry.expanded ? "收起回复" : "查看回复" + replyCountLabel(entry);
  }

  function renderReplyItem(rep) {
    var member = rep.member || {};
    var row = make("div", "kc-reply");
    var avatar = make("img", "kc-reply-avatar");
    avatar.alt = "";
    avatar.loading = "lazy";
    avatar.referrerPolicy = "no-referrer";
    if (member.avatar) avatar.src = member.avatar;
    else avatar.classList.add("kc-avatar-empty");
    avatar.addEventListener("error", function () {
      avatar.classList.add("kc-avatar-empty");
      avatar.removeAttribute("src");
    });
    var body = make("div", "kc-reply-body");
    var head = make("div", "kc-reply-head");
    head.appendChild(make("span", "kc-reply-name", member.uname || "匿名用户"));
    var meta = make("span", "kc-reply-meta");
    var t = formatTime(rep.ctime);
    if (t) meta.appendChild(make("span", "kc-reply-time", t));
    var like = Number(rep.like) || 0;
    if (like > 0) meta.appendChild(make("span", "kc-reply-like", "赞 " + formatCount(like)));
    head.appendChild(meta);
    body.appendChild(head);
    var content = make("div", "kc-reply-content");
    content.textContent = rep.content && rep.content.message ? String(rep.content.message) : "";
    body.appendChild(content);
    row.appendChild(avatar);
    row.appendChild(body);
    return row;
  }

  // 把缓存里的回复重绘进当前 DOM（切排序后会换成新节点，因此始终读 entry.view 的最新引用）。
  function drawReplies(entry) {
    var v = entry.view;
    if (!v) return;
    clear(v.box);
    entry.replies.forEach(function (rep) {
      v.box.appendChild(renderReplyItem(rep));
    });
    if (entry.loading) {
      v.box.appendChild(make("div", "kc-reply-more kc-reply-loading", "加载中…"));
      return;
    }
    if (entry.error) {
      var errRow = make("div", "kc-reply-more");
      errRow.appendChild(make("span", "kc-reply-error", "回复加载失败"));
      var retry = make("button", "kc-reply-more-btn", "重试");
      retry.type = "button";
      retry.addEventListener("click", function () {
        loadReplies(entry, Math.max(1, entry.page + 1));
      });
      errRow.appendChild(retry);
      v.box.appendChild(errRow);
      return;
    }
    if (!entry.end && (entry.total == null || entry.replies.length < entry.total)) {
      var moreRow = make("div", "kc-reply-more");
      var moreBtn = make("button", "kc-reply-more-btn", "查看更多回复");
      moreBtn.type = "button";
      moreBtn.addEventListener("click", function () {
        loadReplies(entry, entry.page + 1);
      });
      moreRow.appendChild(moreBtn);
      v.box.appendChild(moreRow);
    }
  }

  function loadReplies(entry, pn) {
    if (entry.loading || !state.aid) return;
    entry.loading = true;
    entry.error = false;
    drawReplies(entry);
    var url =
      "https://api.bilibili.com/x/v2/reply/reply?type=1&oid=" +
      encodeURIComponent(state.aid) +
      "&root=" +
      encodeURIComponent(entry.rpid) +
      "&ps=20&pn=" +
      encodeURIComponent(String(pn)) +
      "&mode=" +
      encodeURIComponent(String(state.mode || 3));
    getJSON(url, { headers: biliHeaders() })
      .then(function (rep) {
        if (!rep || rep.code !== 0 || !rep.data) throw new Error("reply page failed");
        var list = Array.isArray(rep.data.replies) ? rep.data.replies : [];
        var seen = Object.create(null);
        entry.replies.forEach(function (x) {
          seen[String(x.rpid)] = true;
        });
        list.forEach(function (x) {
          var k = String(x.rpid);
          if (!seen[k]) {
            entry.replies.push(x);
            seen[k] = true;
          }
        });
        if (rep.data.page && typeof rep.data.page.count === "number") entry.total = rep.data.page.count;
        entry.page = pn;
        entry.loaded = true;
        entry.loading = false;
        if (list.length < 20) entry.end = true;
        if (entry.total != null && entry.replies.length >= entry.total) entry.end = true;
        drawReplies(entry);
        updateReplyToggle(entry);
      })
      .catch(function () {
        entry.loading = false;
        // 首次就失败且接口内嵌了预览：先展示预览兜底，仍保留「重试」补全。
        if (!entry.loaded && entry.replies.length === 0 && entry.preview.length > 0) {
          entry.replies = entry.preview.slice();
          entry.loaded = true;
          entry.page = 0;
          if (entry.total != null && entry.replies.length >= entry.total) entry.end = true;
          drawReplies(entry);
          updateReplyToggle(entry);
          return;
        }
        entry.error = true;
        drawReplies(entry);
      });
  }

  // 给一条顶层评论挂上「查看回复」开关与子回复容器。
  function buildReplies(r, body) {
    var rpid = r.rpid != null ? String(r.rpid) : "";
    var count = Number(r.rcount) || 0;
    var preview = Array.isArray(r.replies) ? r.replies : [];
    if (!rpid || (count <= 0 && preview.length === 0)) return;
    var entry = getReplyEntry(rpid, preview, count);

    var section = make("div", "kc-replies-section");
    var toggle = make("button", "kc-reply-toggle", "");
    toggle.type = "button";
    var box = make("div", "kc-replies");
    box.style.display = "none";
    entry.view = { toggle: toggle, box: box };

    toggle.addEventListener("click", function () {
      if (entry.expanded) {
        entry.expanded = false;
        box.style.display = "none";
        updateReplyToggle(entry);
        return;
      }
      entry.expanded = true;
      box.style.display = "";
      updateReplyToggle(entry);
      if (!entry.loaded && !entry.loading) {
        loadReplies(entry, 1);
      } else {
        drawReplies(entry);
      }
    });

    updateReplyToggle(entry);
    // 恢复展开态（切排序重绘时 entry.expanded 仍保留）。
    if (entry.expanded) {
      box.style.display = "";
      if (entry.loaded) drawReplies(entry);
    }

    section.appendChild(toggle);
    section.appendChild(box);
    body.appendChild(section);
  }

  function renderItem(r) {
    var member = r.member || {};
    var li = make("li", "kc-item");

    var avatar = make("img", "kc-avatar");
    avatar.alt = "";
    avatar.loading = "lazy";
    avatar.referrerPolicy = "no-referrer";
    if (member.avatar) {
      avatar.src = member.avatar;
    } else {
      avatar.classList.add("kc-avatar-empty");
    }
    avatar.addEventListener("error", function () {
      avatar.classList.add("kc-avatar-empty");
      avatar.removeAttribute("src");
    });

    var body = make("div", "kc-body");

    var head = make("div", "kc-head");
    head.appendChild(make("span", "kc-name", member.uname || "匿名用户"));
    var meta = make("span", "kc-meta");
    var t = formatTime(r.ctime);
    if (t) meta.appendChild(make("span", "kc-time", t));
    var like = Number(r.like) || 0;
    if (like > 0) meta.appendChild(make("span", "kc-like", "赞 " + formatCount(like)));
    head.appendChild(meta);
    body.appendChild(head);

    var content = make("div", "kc-content");
    var msg = r.content && r.content.message ? String(r.content.message) : "";
    content.textContent = msg;
    body.appendChild(content);

    // 有子回复就挂上「查看回复」开关（缓存按 rpid 命中，展开不重复拉取）。
    buildReplies(r, body);

    li.appendChild(avatar);
    li.appendChild(body);
    return li;
  }

  function footerLink(url, text) {
    var wrap = make("div", "kc-more");
    if (url) wrap.appendChild(makeLink(url, text));
    footerEl.appendChild(wrap);
  }

  function renderFooter() {
    clear(footerEl);
    if (state.loading) {
      footerEl.appendChild(make("div", "kc-more kc-more-loading", "加载中…"));
      return;
    }
    if (!state.end && state.loaded < state.total) {
      var wrap = make("div", "kc-more");
      var btn = make("button", "kc-more-btn", "加载更多（已显示 " + formatCount(state.loaded) + " / " + formatCount(state.total) + "）");
      btn.type = "button";
      btn.addEventListener("click", function () {
        loadPage(state.pn + 1);
      });
      wrap.appendChild(btn);
      // 滚动到这块时自动加载下一页（触屏/滚轮都适用）。
      var sentinel = make("div", "kc-sentinel");
      wrap.appendChild(sentinel);
      footerEl.appendChild(wrap);
      observeSentinel(sentinel);
    } else {
      var endText = "";
      if (state.loaded > 0) {
        endText = "已显示全部 " + formatCount(state.loaded) + " 条评论";
        if (state.total > state.loaded) {
          endText += "（共 " + formatCount(state.total) + " 条，其余请去原站查看）";
        }
      }
      footerEl.appendChild(make("div", "kc-more kc-more-end", endText));
    }
    if (state.url) {
      // 已经翻到底且拿到了全部评论时，再写「查看全部评论」会让人以为还有没显示的；
      // 改成「打开原视频」，仍能回原站，但不暗示还有评论。
      var allShown = state.end && state.loaded > 0 && (state.total === 0 || state.loaded >= state.total);
      var linkWrap = make("div", "kc-more");
      linkWrap.appendChild(makeLink(state.url, allShown ? "去 B 站打开原视频" : "去 B 站查看全部评论"));
      footerEl.appendChild(linkWrap);
    }
  }

  function observeSentinel(node) {
    if (typeof IntersectionObserver !== "function") return;
    if (observer) observer.disconnect();
    observer = new IntersectionObserver(
      function (entries) {
        for (var i = 0; i < entries.length; i += 1) {
          if (entries[i].isIntersecting) {
            observer.disconnect();
            observer = null;
            loadPage(state.pn + 1);
            return;
          }
        }
      },
      { root: appEl, rootMargin: "120px" }
    );
    observer.observe(node);
  }

  // 滚到底部附近就加载下一页。
  // 比 IntersectionObserver 更可靠：iOS 跨域沙箱 iframe 里 IO 经常不触发、原生滚动也不派发
  // touchmove，改成监听 scroll 位置作为「加载更多」的主通道，用户滑到底就会续上。
  function maybeLoadMore() {
    if (state.loading || state.end || !state.aid) return;
    var remain = appEl.scrollHeight - appEl.scrollTop - appEl.clientHeight;
    if (remain <= 240) loadPage(state.pn + 1);
  }

  function bindScrollLoad() {
    if (scrollBound) return;
    scrollBound = true;
    var ticking = false;
    appEl.addEventListener(
      "scroll",
      function () {
        if (ticking) return;
        ticking = true;
        requestAnimationFrame(function () {
          ticking = false;
          maybeLoadMore();
        });
      },
      { passive: true }
    );
  }

  function appendItems(replies) {
    replies.forEach(function (r) {
      listEl.appendChild(renderItem(r));
    });
  }

  function loadPage(pn) {
    if (state.loading || !state.aid) return;
    var epoch = loadEpoch;
    state.loading = true;
    if (state.loaded === 0) renderSkeleton();
    renderFooter();
    // 新版评论主接口：无需 wbi 签名，游标分页（老接口 x/v2/reply 未登录只回前 3 条热评，翻不动）。
    //   mode=3 热门评论 / 2 最新评论；首页 next=0，之后带上一页 cursor.next + pagination_str.offset。
    var url =
      "https://api.bilibili.com/x/v2/reply/main?type=1&oid=" +
      encodeURIComponent(state.aid) +
      "&mode=" +
      encodeURIComponent(String(state.mode || 3)) +
      "&ps=20&next=" +
      encodeURIComponent(String(state.next || 0));
    if (state.offset) {
      url += "&pagination_str=" + encodeURIComponent(JSON.stringify({ offset: state.offset }));
    }
    getJSON(url, { headers: biliHeaders() })
      .then(function (rep) {
        // 期间发生过 load()（切排序/换条目），本次响应作废，别再动新列表。
        if (epoch !== loadEpoch) return;
        if (rep && rep.code === -352 && !state.buvidRetried) {
          state.buvidRetried = true;
          state.loading = false;
          ensureBuvid().then(function () {
            loadPage(pn);
          });
          return;
        }
        if (!rep || rep.code !== 0 || !rep.data) throw new Error("reply failed");
        var replies = Array.isArray(rep.data.replies) ? rep.data.replies : [];
        var cursor = rep.data.cursor || {};
        if (pn === 1) {
          clear(listEl);
          setState("ready");
        }
        if (typeof cursor.all_count === "number" && cursor.all_count > 0) {
          state.total = cursor.all_count;
        }
        state.pn = pn;
        if (cursor.next === 0 || cursor.is_end === true) state.end = true;
        state.next = typeof cursor.next === "number" ? cursor.next : 0;
        state.offset =
          cursor.pagination_reply && cursor.pagination_reply.next_offset
            ? String(cursor.pagination_reply.next_offset)
            : "";
        if (replies.length === 0) {
          if (pn > 1) state.end = true;
        } else {
          state.loaded += replies.length;
          appendItems(replies);
        }
        if (state.total === 0) state.total = state.loaded;
        if (state.loaded === 0) {
          listEl.appendChild(make("div", "kc-empty", "还没有评论，去原站抢个沙发吧。"));
        }
        statusEl.textContent = state.total > 0 ? "评论 · " + formatCount(state.total) : "评论";
        state.loading = false;
        renderFooter();
        // 首屏若一屏没填满（或已经贴底），继续补一页，避免「滑到底也不加载」。
        window.setTimeout(maybeLoadMore, 60);
      })
      .catch(function () {
        if (epoch !== loadEpoch) return;
        state.loading = false;
        if (state.loaded === 0) {
          renderFallback(state.url);
        } else {
          state.end = true;
          renderFooter();
        }
      });
  }

  function load(url, mode) {
    var wantMode = mode === 2 ? 2 : 3;
    loadEpoch += 1;
    state = { aid: "", pn: 0, total: 0, loaded: 0, loading: false, end: false, next: 0, offset: "", cookie: "", userCookie: state.userCookie, url: url || "", mode: wantMode, buvidRetried: false };
    updateSortBar();
    if (observer) {
      observer.disconnect();
      observer = null;
    }
    renderSkeleton();
    var ids = parseBili(url);
    if (!ids) {
      renderFallback(url);
      return;
    }
    var start = function () {
      if (ids.aid) {
        state.aid = ids.aid;
        loadPage(1);
        return;
      }
      getJSON("https://api.bilibili.com/x/web-interface/view?bvid=" + encodeURIComponent(ids.bvid), {
        headers: biliHeaders(),
      })
        .then(function (view) {
          if (!view || view.code !== 0 || !view.data || !view.data.aid) throw new Error("view failed");
          state.aid = String(view.data.aid);
          loadPage(1);
        })
        .catch(function () {
          renderFallback(url);
        });
    };
    // 默认不带 buvid：实测带匿名 buvid 的 reply/main 只回 3 条且 is_end=true；
    // 只有偶发 -352 风控时才领匿名 buvid 重试一次。
    start();
  }

  function ensureBuvid() {
    return getJSON("https://api.bilibili.com/x/frontend/finger/spi", { headers: { "user-agent": BILI_UA } })
      .then(function (spi) {
        if (spi && spi.code === 0 && spi.data && spi.data.b_3) {
          state.cookie = "buvid3=" + spi.data.b_3 + (spi.data.b_4 ? "; buvid4=" + spi.data.b_4 : "");
        }
      })
      .catch(function () {});
  }

  function loadSavedCookie() {
    if (!krss || (!krss.credentials && !krss.settings)) return Promise.resolve();
    var loading = krss.credentials
      ? krss.credentials.get("bilibili").then(function (values) {
          if (values && values.cookie) return values;
          return krss.settings ? krss.settings.get() : {};
        })
      : krss.settings.get();
    return loading
      .then(function (values) {
        state.userCookie = normalizeCookie(values && (values.cookie || values.bili_cookie));
        if (cookieInput) cookieInput.value = state.userCookie;
      })
      .catch(function () {});
  }

  /**
   * 沙箱 iframe 内的触摸滚动兜底。
   *
   * 实测：桌面滚轮能滚 `.kc-root`，但移动端在 iframe 里的原生 touch 滚动会被宿主页面吞掉
   * （手指滑动页面不动）。这里自己接管单指上下滑动，直接改 scrollTop，并做一点惯性。
   * 点击/链接不受影响：位移小于 4px 时不拦截，也不改 scrollTop。
   */
  function enableTouchScroll() {
    var root = document.getElementById("app");
    if (!root) return;
    var tracking = false;
    var startY = 0;
    var startTop = 0;
    var lastY = 0;
    var lastT = 0;
    var velocity = 0;
    var moved = false;
    // 本次触摸是否由我们手动接管过（touchmove 可取消）。只有接管过才在松手时补惯性，
    // 否则浏览器原生 pan-y 已有自己的惯性，再叠加会双倍滚动/抖动。
    var handled = false;
    var momentum = 0;

    function stopMomentum() {
      if (momentum) {
        cancelAnimationFrame(momentum);
        momentum = 0;
      }
    }

    root.addEventListener(
      "touchstart",
      function (e) {
        if (e.touches.length !== 1) return;
        stopMomentum();
        tracking = true;
        moved = false;
        handled = false;
        startY = lastY = e.touches[0].clientY;
        startTop = root.scrollTop;
        lastT = Date.now();
        velocity = 0;
      },
      { passive: true }
    );

    root.addEventListener(
      "touchmove",
      function (e) {
        if (!tracking || e.touches.length !== 1) return;
        var y = e.touches[0].clientY;
        var dy = y - startY;
        if (!moved && Math.abs(dy) < 4) return;
        moved = true;
        // 浏览器已经在原生滚动（scrollTop 相对起点变了）：本次手势整个交给原生，
        // 不 preventDefault，避免把手感顺滑的原生惯性换成下面手写的 0.95 衰减（用户报「黏」）。
        if (!handled && root.scrollTop !== startTop) {
          return;
        }
        var now = Date.now();
        var dt = Math.max(1, now - lastT);
        velocity = (y - lastY) / dt;
        lastY = y;
        lastT = now;
        // 能取消（由我们完全接管）才手动改 scrollTop；不能取消说明浏览器在用原生 pan-y 滚动，
        // 这时别再叠加手动位移，否则会双倍滚动。
        if (e.cancelable) {
          e.preventDefault();
          root.scrollTop = startTop - dy;
          handled = true;
        }
      },
      { passive: false }
    );

    function endTouch() {
      if (!tracking) return;
      tracking = false;
      // 未手动接管（原生滚动）就交给原生惯性，别再叠加。
      if (!moved || !handled) return;
      // 惯性：按最后一帧速度衰减，滚动到边界或速度足够小就停。
      var v = velocity * 16;
      // 夹一下初速度，避免长距离快速甩动后惯性太长、像「黏住」一样停不下来。
      if (v > 40) v = 40;
      if (v < -40) v = -40;
      if (Math.abs(v) < 0.4) return;
      function step() {
        v *= 0.92;
        var before = root.scrollTop;
        root.scrollTop = before - v;
        if (root.scrollTop === before || Math.abs(v) < 0.4) {
          momentum = 0;
          return;
        }
        momentum = requestAnimationFrame(step);
      }
      momentum = requestAnimationFrame(step);
    }

    root.addEventListener("touchend", endTouch, { passive: true });
    root.addEventListener("touchcancel", endTouch, { passive: true });
  }

  function boot() {
    enableTouchScroll();
    bindScrollLoad();
    if (!krss || typeof krss.net !== "object") {
      // 没有 SDK（非沙箱直开）：给兜底，避免白屏。
      renderFallback("");
      return;
    }
    try {
      krss.ready();
    } catch (e) {
      /* 忽略：握手失败不影响渲染 */
    }
    // 宿主换肤/换语言只发 host:event(type=theme)，这里只重新上色，不重跑首屏。
    if (typeof krss.onEvent === "function") {
      krss.onEvent(function (event) {
        if (!event || event.type !== "theme") return;
        locale = event.locale || locale;
        applyTheme(event.theme);
      });
    }
    if (typeof krss.onInit === "function") {
      var initialized = false;
      krss.onInit(function (p) {
        p = p || {};
        // 宿主会因 onLoad + ready 各发一次 host:init；主题/语言变化另走 host:event。
        // 主题/语言每次都跟上，加载评论这类重活只做第一次。
        locale = p.locale || "zh";
        applyTheme(p.theme);
        if (initialized) return;
        initialized = true;
        var url = p.entry && p.entry.url ? String(p.entry.url) : "";
        renderSortBar();
        loadSavedCookie().then(function () {
          load(url, state.mode);
        });
      });
    } else {
      renderFallback("");
    }
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", boot);
  } else {
    boot();
  }
})();
