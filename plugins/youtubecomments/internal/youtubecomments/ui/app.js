/* YouTube 评论面板。
 *
 * 运行在沙箱 iframe 里：自身不能联网，出网一律走 krss.net（宿主代抓，需 network 权限）。
 * 取数走无鉴权的 InnerTube 内部接口（WEB client），**不需要 API key**（实测 2026-11-30）：
 *   POST youtubei/v1/next  {context:{client:{clientName:"WEB",clientVersion,hl,gl}}, videoId}
 *     → contents[].itemSectionRenderer(sectionIdentifier=comment-item-section)
 *       的内容里 continuationCommand.token
 *   POST youtubei/v1/next  {context, continuation:token}
 *     → onResponseReceivedEndpoints[].append|reloadContinuationItemsAction.continuationItems
 *       commentThreadRenderer.commentViewModel.commentKey
 *     + frameworkUpdates.entityBatchUpdate.mutations[].payload.commentEntityPayload（正文/作者/点赞）
 *   末尾 continuationItemRenderer 再给下一页 token（加载更多）。
 * 结构随 YouTube 版本会变：全部防御式查找，任何一步失败退化为「暂时取不到评论」+ 去原站。
 * 安全：正文一律 textContent 写入，绝不拼 innerHTML。
 */
(function () {
  "use strict";

  var krss = window.krss;
  var appEl = document.getElementById("app");
  var statusEl = document.getElementById("status");
  var listEl = document.getElementById("list");
  var footerEl = document.getElementById("footer");

  var CLIENT_VERSION = "2.20240726.00.00";

  var locale = "zh";
  var state = { vid: "", token: "", loaded: 0, loading: false, url: "", seen: Object.create(null), countText: "", sort: "top", sortTokens: { top: "", newest: "" } };
  var observer = null;
  var sortButtons = null;
  var loadEpoch = 0;
  /** 子回复缓存：按顶层评论 id 存已拉到的回复，收起再展开 / 切排序重绘都不重复请求。 */
  var replyCache = Object.create(null);

  function setState(s) {
    appEl.setAttribute("data-state", s);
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

  function getJSON(url, opts) {
    return krss.net.get(url, opts || {}).then(function (res) {
      if (!res || res.status < 200 || res.status >= 300) throw new Error("http " + (res && res.status));
      try {
        return JSON.parse(res.body);
      } catch (e) {
        throw new Error("bad json");
      }
    });
  }

  function clientContext() {
    return {
      client: {
        clientName: "WEB",
        clientVersion: CLIENT_VERSION,
        hl: locale === "en" ? "en" : "zh-CN",
        gl: "US",
      },
    };
  }

  function innertube(payload) {
    return getJSON("https://www.youtube.com/youtubei/v1/next?prettyPrint=false", {
      method: "POST",
      headers: {
        "content-type": "application/json",
        origin: "https://www.youtube.com",
        referer: "https://www.youtube.com/",
        "accept-language": locale === "en" ? "en-US,en;q=0.9" : "zh-CN,zh;q=0.9,en;q=0.6",
        "user-agent":
          "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36",
      },
      body: JSON.stringify(payload),
    });
  }

  // 从条目 URL 解析 videoId（v= / youtu.be / shorts / embed / live）。
  function parseYouTubeId(url) {
    if (!url) return "";
    var s = String(url);
    var m;
    m = s.match(/[?&]v=([A-Za-z0-9_-]{11})/);
    if (m) return m[1];
    m = s.match(/youtu\.be\/([A-Za-z0-9_-]{11})/);
    if (m) return m[1];
    m = s.match(/\/shorts\/([A-Za-z0-9_-]{11})/);
    if (m) return m[1];
    m = s.match(/\/embed\/([A-Za-z0-9_-]{11})/);
    if (m) return m[1];
    m = s.match(/\/live\/([A-Za-z0-9_-]{11})/);
    if (m) return m[1];
    return "";
  }

  // 深度遍历每个对象（数组/对象都下钻），visit 收到每个非数组对象。
  function deepWalk(node, visit) {
    if (!node || typeof node !== "object") return;
    if (Array.isArray(node)) {
      for (var i = 0; i < node.length; i++) deepWalk(node[i], visit);
      return;
    }
    visit(node);
    var keys = Object.keys(node);
    for (var j = 0; j < keys.length; j++) deepWalk(node[keys[j]], visit);
  }

  function runsText(obj) {
    if (!obj) return "";
    if (typeof obj.simpleText === "string") return obj.simpleText;
    if (Array.isArray(obj.runs)) {
      return obj.runs
        .map(function (r) {
          return r && typeof r.text === "string" ? r.text : "";
        })
        .join("");
    }
    return "";
  }

  // 评论区所在的 itemSectionRenderer（sectionIdentifier / targetId 含 comment 即认）。
  function findCommentsSection(root) {
    var found = null;
    deepWalk(root, function (o) {
      if (found) return;
      if (o.itemSectionRenderer) {
        var isr = o.itemSectionRenderer;
        var sid = isr.sectionIdentifier || "";
        var tid = isr.targetId || "";
        if (sid.indexOf("comment") !== -1 || tid.indexOf("comment") !== -1) found = isr;
      }
    });
    return found;
  }

  function findCountText(root) {
    var t = "";
    deepWalk(root, function (o) {
      if (t) return;
      if (o.commentsHeaderRenderer && o.commentsHeaderRenderer.countText) {
        t = runsText(o.commentsHeaderRenderer.countText);
      } else if (o.commentsEntryPointHeaderRenderer && o.commentsEntryPointHeaderRenderer.commentCount) {
        t = runsText(o.commentsEntryPointHeaderRenderer.commentCount);
      }
    });
    return t;
  }

  // YouTube 的表头里有时只给一个「评论」标签，有时给「1.2万条评论」。只有真的带数字才拿来当计数，
  // 否则会显示成「评论 · 评论」。
  function countLabel(raw) {
    var t = String(raw || "").trim();
    if (!/\d/.test(t)) return "";
    return t;
  }

  // 头部没给具体数字时退回「已加载条数」，别只写一个「评论」。
  function statusText() {
    return state.loaded > 0 ? "评论 · " + state.loaded : "评论";
  }

  // 从首屏数据里找「排序」菜单（sortFilterSubMenuRenderer）：Top=最热、Newest=最新，各带 continuation token。
  function findSortTokens(root) {
    var out = { top: "", newest: "" };
    deepWalk(root, function (o) {
      if (!o || !o.sortFilterSubMenuRenderer) return;
      var items = o.sortFilterSubMenuRenderer.subMenuItems || [];
      items.forEach(function (it, idx) {
        if (!it) return;
        var title = runsText(it.title);
        if (!title && typeof it.title === "string") title = it.title;
        var t = String(title || "").toLowerCase();
        var ep = it.serviceEndpoint || it.navigationEndpoint || {};
        var cmd = ep.continuationCommand || {};
        var token = cmd.token || "";
        if (!token) return;
        var key = "";
        if (/new|最新|最新/.test(t)) key = "newest";
        else if (/top|hot|最热|热门/.test(t)) key = "top";
        if (!key) key = idx === 0 ? "top" : idx === 1 ? "newest" : "";
        if (key && !out[key]) out[key] = token;
      });
    });
    return out;
  }

  function renderSortBar() {
    // 排序胶囊与「评论 · N」同一行（.kc-toolbar 里 space-between）。
    var host = document.getElementById("sort");
    if (!host) return;
    if (host.childElementCount) {
      updateSortBar();
      return;
    }
    var options = [
      { key: "top", label: "最热" },
      { key: "newest", label: "最新" },
    ];
    sortButtons = {};
    options.forEach(function (opt) {
      var btn = make("button", "kc-sort-btn" + (state.sort === opt.key ? " kc-sort-btn-active" : ""), opt.label);
      btn.type = "button";
      btn.setAttribute("data-sort", opt.key);
      btn.addEventListener("click", function () {
        switchSort(opt.key);
      });
      sortButtons[opt.key] = btn;
      host.appendChild(btn);
    });
  }

  function updateSortBar() {
    if (!sortButtons) return;
    Object.keys(sortButtons).forEach(function (k) {
      sortButtons[k].classList.toggle("kc-sort-btn-active", k === state.sort);
    });
  }

  // 切换排序：清空列表，用该排序的 token 重新拉第一页（loadEpoch 防止旧响应污染）。
  function switchSort(key) {
    if (state.sort === key || !state.sortTokens[key]) return;
    state.sort = key;
    updateSortBar();
    loadEpoch += 1;
    state.loading = false;
    state.loaded = 0;
    state.token = "";
    state.seen = Object.create(null);
    renderSkeleton();
    loadPage(state.sortTokens[key]);
  }

  // 一页响应里的评论项：优先取 continuationItems（顺序稳定），没有就深搜 commentThreadRenderer。
  function threadsFromPage(page) {
    var items = [];
    var endpoints = page && page.onResponseReceivedEndpoints;
    if (Array.isArray(endpoints)) {
      endpoints.forEach(function (ep) {
        var list =
          (ep.appendContinuationItemsAction && ep.appendContinuationItemsAction.continuationItems) ||
          (ep.reloadContinuationItemsCommand && ep.reloadContinuationItemsCommand.continuationItems);
        if (Array.isArray(list)) items = items.concat(list);
      });
    }
    var threads = [];
    items.forEach(function (it) {
      if (it && it.commentThreadRenderer) threads.push(it.commentThreadRenderer);
    });
    if (threads.length === 0) {
      deepWalk(page, function (o) {
        if (o.commentThreadRenderer) threads.push(o.commentThreadRenderer);
      });
    }
    return threads;
  }

  // 下一页 token：优先取 continuationItems 末尾的 continuationItemRenderer。
  function nextTokenFrom(page) {
    var items = [];
    var endpoints = page && page.onResponseReceivedEndpoints;
    if (Array.isArray(endpoints)) {
      endpoints.forEach(function (ep) {
        var list =
          (ep.appendContinuationItemsAction && ep.appendContinuationItemsAction.continuationItems) ||
          (ep.reloadContinuationItemsCommand && ep.reloadContinuationItemsCommand.continuationItems);
        if (Array.isArray(list)) items = items.concat(list);
      });
    }
    for (var i = items.length - 1; i >= 0; i--) {
      var cir = items[i] && items[i].continuationItemRenderer;
      var cmd = cir && cir.continuationEndpoint && cir.continuationEndpoint.continuationCommand;
      if (cmd && cmd.token) return cmd.token;
    }
    return "";
  }

  // 新版把正文放在 frameworkUpdates 的 commentEntityPayload 里，按 key 建索引。
  function payloadIndex(page) {
    var map = Object.create(null);
    var muts = page && page.frameworkUpdates && page.frameworkUpdates.entityBatchUpdate.mutations;
    if (!Array.isArray(muts)) return map;
    muts.forEach(function (m) {
      var p = m && m.payload && m.payload.commentEntityPayload;
      if (p && p.key) map[p.key] = p;
    });
    return map;
  }

  function legacyComment(cr) {
    if (!cr) return null;
    return {
      id: cr.commentId || "",
      author: runsText(cr.authorText) || "匿名用户",
      avatar: cr.authorThumbnail && cr.authorThumbnail.thumbnails && cr.authorThumbnail.thumbnails.length
        ? cr.authorThumbnail.thumbnails[cr.authorThumbnail.thumbnails.length - 1].url
        : "",
      text: runsText(cr.contentText),
      time: runsText(cr.publishedTimeText),
      like: runsText(cr.voteCount),
    };
  }

  function modernComment(vm, payload) {
    if (!payload || !payload.properties) return null;
    var pr = payload.properties;
    var a = payload.author || {};
    var tb = payload.toolbar || {};
    return {
      id: pr.commentId || "",
      author: a.displayName || "匿名用户",
      avatar: a.avatarThumbnailUrl || "",
      text: (pr.content && pr.content.content) || "",
      time: pr.publishedTime || "",
      like: tb.likeCountNotliked || tb.likeCountLiked || "",
    };
  }

  function commentsFromPage(page) {
    var payloads = payloadIndex(page);
    var threads = threadsFromPage(page);
    var out = [];
    threads.forEach(function (t) {
      var c = null;
      var vmHost = t && t.commentViewModel;
      var vm = vmHost && vmHost.commentViewModel;
      if (vm && vm.commentKey) {
        c = modernComment(vm, payloads[vm.commentKey]);
        if (!c) {
          // 个别情况下 payload 不在本页 frameworkUpdates：退回 VM 自带信息。
          c = { id: vm.commentId || "", author: "匿名用户", avatar: "", text: "", time: "", like: "" };
        }
      } else {
        c = legacyComment(t && t.comment && t.comment.commentRenderer);
      }
      if (!c) return;
      var key = c.id || vm.key || c.author + "|" + c.text;
      if (!key || state.seen[key]) return;
      if (!c.text) return; // 正文缺失（结构又变了）就别硬渲染半条
      var rinfo = replyInfoFromThread(t);
      c.replyToken = rinfo.token;
      c.replyCount = rinfo.count;
      state.seen[key] = true;
      out.push(c);
    });
    return out;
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
  // 从一条 commentThreadRenderer 里取「回复 continuation token」与回复数。
  // token 只从 t.replies（commentRepliesRenderer）子树里找，避免把「加载更多评论」误当回复 token。
  function replyInfoFromThread(t) {
    var info = { token: "", count: 0 };
    if (!t) return info;
    var host = t.replies;
    if (host) {
      deepWalk(host, function (o) {
        if (info.token) return;
        var cir = o.continuationItemRenderer;
        var cmd = cir && cir.continuationEndpoint && cir.continuationEndpoint.continuationCommand;
        if (cmd && cmd.token) info.token = cmd.token;
      });
    }
    // 回复数：优先数值字段，其次从「查看 N 条回复」按钮文字里抠。
    deepWalk(t, function (o) {
      if (info.count) return;
      if (o.commentViewModel) {
        var vm = o.commentViewModel.commentViewModel || o.commentViewModel;
        if (vm && typeof vm.replies === "number" && vm.replies > 0) info.count = vm.replies;
      }
    });
    if (!info.count && host) {
      var texts = [];
      deepWalk(host, function (o) {
        if (o.buttonRenderer && o.buttonRenderer.text) texts.push(runsText(o.buttonRenderer.text));
        if (o.moreText) texts.push(runsText(o.moreText));
      });
      for (var i = 0; i < texts.length; i++) {
        var m = String(texts[i]).match(/(\d[\d,]*)/);
        if (m) {
          info.count = parseInt(m[1].replace(/,/g, ""), 10) || 0;
          if (info.count) break;
        }
      }
    }
    return info;
  }

  // 一页响应里的 continuationItems（与 threadsFromPage / nextTokenFrom 同源）。
  function pageItems(page) {
    var items = [];
    var endpoints = page && page.onResponseReceivedEndpoints;
    if (Array.isArray(endpoints)) {
      endpoints.forEach(function (ep) {
        var list =
          (ep.appendContinuationItemsAction && ep.appendContinuationItemsAction.continuationItems) ||
          (ep.reloadContinuationItemsCommand && ep.reloadContinuationItemsCommand.continuationItems);
        if (Array.isArray(list)) items = items.concat(list);
      });
    }
    return items;
  }

  // 从「回复页」里解析回复评论。回复项可能是 commentRenderer（旧）、commentThreadRenderer 或
  // 直接 commentViewModel（新）；正文走 frameworkUpdates 的 commentEntityPayload 索引。
  function replyCommentsFromPage(page) {
    var payloads = payloadIndex(page);
    var out = [];
    var keys = Object.create(null);
    function push(c) {
      if (!c) return;
      var k = c.id || c.author + "|" + c.text;
      if (!k || keys[k]) return;
      keys[k] = true;
      out.push(c);
    }
    function fromThread(t) {
      if (!t) return;
      var vmHost = t.commentViewModel;
      var vm = vmHost && vmHost.commentViewModel;
      if (vm && vm.commentKey) {
        var c = modernComment(vm, payloads[vm.commentKey]);
        if (!c) c = { id: vm.commentId || "", author: "匿名用户", avatar: "", text: "", time: "", like: "" };
        push(c);
      } else {
        push(legacyComment(t.comment && t.comment.commentRenderer));
      }
    }
    pageItems(page).forEach(function (it) {
      if (!it) return;
      if (it.commentThreadRenderer) return fromThread(it.commentThreadRenderer);
      if (it.commentRenderer) return push(legacyComment(it.commentRenderer));
      if (it.commentViewModel) {
        var vm = it.commentViewModel.commentViewModel || it.commentViewModel;
        if (vm && vm.commentKey) push(modernComment(vm, payloads[vm.commentKey]));
      }
    });
    if (out.length === 0) {
      deepWalk(page, function (o) {
        if (o.commentRenderer) push(legacyComment(o.commentRenderer));
      });
    }
    return out.filter(function (c) {
      return c && c.text;
    });
  }

  // 缓存条目字段：replies 已加载回复；token 首次回复页 token；next 下一页 token；
  // total/count 回复数；loading/error/loaded/end 状态；expanded 展开态；view 当前 DOM 引用。
  function getReplyEntry(id, token, count) {
    var e = replyCache[id];
    if (!e) {
      e = {
        id: id,
        replies: [],
        token: token || "",
        next: "",
        total: count || 0,
        count: count || 0,
        loading: false,
        error: false,
        loaded: false,
        end: false,
        expanded: false,
        view: null,
      };
      replyCache[id] = e;
    } else {
      if (!e.token && token) e.token = token;
      if (!e.total && count) {
        e.total = count;
        e.count = count;
      }
    }
    return e;
  }

  function replyCountLabel(entry) {
    var n = entry.total || entry.count;
    return n > 0 ? " (" + n + ")" : "";
  }

  function updateReplyToggle(entry) {
    if (!entry.view) return;
    entry.view.toggle.textContent = entry.expanded ? "收起回复" : "查看回复" + replyCountLabel(entry);
  }

  function renderReplyItem(c) {
    var row = make("div", "kc-reply");
    var avatar = make("img", "kc-reply-avatar");
    avatar.alt = "";
    avatar.loading = "lazy";
    avatar.referrerPolicy = "no-referrer";
    if (c.avatar) avatar.src = c.avatar;
    else avatar.classList.add("kc-avatar-empty");
    avatar.addEventListener("error", function () {
      avatar.classList.add("kc-avatar-empty");
      avatar.removeAttribute("src");
    });
    var body = make("div", "kc-reply-body");
    var head = make("div", "kc-reply-head");
    head.appendChild(make("span", "kc-reply-name", c.author || "匿名用户"));
    var meta = make("span", "kc-reply-meta");
    if (c.time) meta.appendChild(make("span", "kc-reply-time", c.time));
    if (c.like) meta.appendChild(make("span", "kc-reply-like", "赞 " + c.like));
    head.appendChild(meta);
    body.appendChild(head);
    body.appendChild(make("div", "kc-reply-content", c.text || ""));
    row.appendChild(avatar);
    row.appendChild(body);
    return row;
  }

  function drawReplies(entry) {
    var v = entry.view;
    if (!v) return;
    clear(v.box);
    entry.replies.forEach(function (c) {
      v.box.appendChild(renderReplyItem(c));
    });
    if (entry.loading) {
      v.box.appendChild(make("div", "kc-reply-more kc-reply-loading", "加载中…"));
      return;
    }
    if (entry.error) {
      var errRow = make("div", "kc-reply-more");
      var canRetry = !!(entry.token || entry.next);
      errRow.appendChild(make("span", "kc-reply-error", canRetry ? "回复加载失败" : "暂无法加载回复，请去原站查看"));
      if (canRetry) {
        var retry = make("button", "kc-reply-more-btn", "重试");
        retry.type = "button";
        retry.addEventListener("click", function () {
          loadReplies(entry, entry.next || entry.token);
        });
        errRow.appendChild(retry);
      }
      v.box.appendChild(errRow);
      return;
    }
    if (!entry.end && (entry.next || (!entry.loaded && entry.token))) {
      var moreRow = make("div", "kc-reply-more");
      var moreBtn = make("button", "kc-reply-more-btn", "查看更多回复");
      moreBtn.type = "button";
      moreBtn.addEventListener("click", function () {
        loadReplies(entry, entry.next || entry.token);
      });
      moreRow.appendChild(moreBtn);
      v.box.appendChild(moreRow);
    }
  }

  function loadReplies(entry, token) {
    if (entry.loading || !token) return;
    entry.loading = true;
    entry.error = false;
    drawReplies(entry);
    innertube({ context: clientContext(), continuation: token })
      .then(function (page) {
        var list = replyCommentsFromPage(page);
        var seen = Object.create(null);
        entry.replies.forEach(function (x) {
          seen[x.id || x.author + "|" + x.text] = true;
        });
        list.forEach(function (x) {
          var k = x.id || x.author + "|" + x.text;
          if (!seen[k]) {
            entry.replies.push(x);
            seen[k] = true;
          }
        });
        entry.next = nextTokenFrom(page);
        entry.loaded = true;
        entry.loading = false;
        if (!entry.next) entry.end = true;
        if (entry.total && entry.replies.length >= entry.total) entry.end = true;
        if (list.length === 0) entry.end = true;
        drawReplies(entry);
        updateReplyToggle(entry);
      })
      .catch(function () {
        entry.loading = false;
        entry.error = true;
        drawReplies(entry);
      });
  }

  function buildReplies(c, body) {
    var id = c.id || c.author + "|" + c.text;
    var token = c.replyToken || "";
    var count = Number(c.replyCount) || 0;
    if (!id || (!token && count <= 0)) return;
    var entry = getReplyEntry(id, token, count);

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
        if (entry.token) loadReplies(entry, entry.token);
        else {
          entry.error = true;
          drawReplies(entry);
        }
      } else {
        drawReplies(entry);
      }
    });

    updateReplyToggle(entry);
    if (entry.expanded) {
      box.style.display = "";
      if (entry.loaded) drawReplies(entry);
    }

    section.appendChild(toggle);
    section.appendChild(box);
    body.appendChild(section);
  }

  function renderItem(c) {
    var li = make("li", "kc-item");

    var avatar = make("img", "kc-avatar");
    avatar.alt = "";
    avatar.loading = "lazy";
    avatar.referrerPolicy = "no-referrer";
    if (c.avatar) {
      avatar.src = c.avatar;
    } else {
      avatar.classList.add("kc-avatar-empty");
    }
    avatar.addEventListener("error", function () {
      avatar.classList.add("kc-avatar-empty");
      avatar.removeAttribute("src");
    });

    var body = make("div", "kc-body");
    var head = make("div", "kc-head");
    head.appendChild(make("span", "kc-name", c.author));
    var meta = make("span", "kc-meta");
    if (c.time) meta.appendChild(make("span", "kc-time", c.time));
    if (c.like) meta.appendChild(make("span", "kc-like", "赞 " + c.like));
    head.appendChild(meta);
    body.appendChild(head);
    body.appendChild(make("div", "kc-content", c.text || ""));

    // 有子回复就挂上「查看回复」开关（缓存按评论 id 命中，展开不重复拉取）。
    buildReplies(c, body);

    li.appendChild(avatar);
    li.appendChild(body);
    return li;
  }

  function renderFooter() {
    clear(footerEl);
    if (state.loading) {
      footerEl.appendChild(make("div", "kc-more kc-more-loading", "加载中…"));
      return;
    }
    if (state.token) {
      var wrap = make("div", "kc-more");
      var btn = make("button", "kc-more-btn", "加载更多评论");
      btn.type = "button";
      btn.addEventListener("click", function () {
        loadPage(state.token);
      });
      wrap.appendChild(btn);
      var sentinel = make("div", "kc-sentinel");
      wrap.appendChild(sentinel);
      footerEl.appendChild(wrap);
      observeSentinel(sentinel);
    } else if (state.loaded > 0) {
      footerEl.appendChild(make("div", "kc-more kc-more-end", "已显示全部 " + state.loaded + " 条评论"));
    }
    if (state.url) {
      // token 为空表示已经拿到最后一页；此时「查看全部评论」有歧义，改成打开原视频。
      var linkWrap = make("div", "kc-more");
      var allLoaded = !state.token && state.loaded > 0;
      linkWrap.appendChild(makeLink(state.url, allLoaded ? "去 YouTube 打开原视频" : "去 YouTube 查看全部评论"));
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
            loadPage(state.token);
            return;
          }
        }
      },
      { root: appEl, rootMargin: "120px" }
    );
    observer.observe(node);
  }

  function loadPage(token) {
    if (state.loading || !token) return;
    state.loading = true;
    var epoch = loadEpoch;
    renderFooter();
    innertube({ context: clientContext(), continuation: token })
      .then(function (page) {
        if (epoch !== loadEpoch) return; // 已切换排序 / 重载，丢弃这一页旧响应
        var comments = commentsFromPage(page);
        state.loaded += comments.length;
        if (state.loaded === comments.length) clear(listEl); // 第一页到达时清掉骨架
        comments.forEach(function (c) {
          listEl.appendChild(renderItem(c));
        });
        state.token = nextTokenFrom(page);
        setState("ready");
        statusEl.textContent = statusText();
        state.loading = false;
        if (state.loaded === 0) listEl.appendChild(make("div", "kc-empty", "还没有评论，去原站抢个沙发吧。"));
        renderFooter();
        if (comments.length === 0) {
          // 解析不出这一页：别让「加载更多」死循环。
          state.token = "";
          renderFooter();
        }
      })
      .catch(function () {
        if (epoch !== loadEpoch) return;
        state.loading = false;
        if (state.loaded === 0) renderFallback(state.url);
        else renderFooter();
      });
  }

  function load(url) {
    loadEpoch += 1;
    state = { vid: "", token: "", loaded: 0, loading: false, url: url || "", seen: Object.create(null), countText: "", sort: "top", sortTokens: { top: "", newest: "" } };
    if (observer) {
      observer.disconnect();
      observer = null;
    }
    renderSkeleton();
    var vid = parseYouTubeId(url);
    if (!vid) {
      renderFallback(url);
      return;
    }
    state.vid = vid;
    innertube({ context: clientContext(), videoId: vid })
      .then(function (data) {
        var section = findCommentsSection(data);
        state.countText = findCountText(data);
        // 提取「最新 / 最热」两个排序的 continuation token。
        state.sortTokens = findSortTokens(data);
        var token = "";
        if (section) {
          deepWalk(section, function (o) {
            if (token) return;
            var cir = o.continuationItemRenderer;
            var cmd = cir && cir.continuationEndpoint && cir.continuationEndpoint.continuationCommand;
            if (cmd && cmd.token) token = cmd.token;
          });
        }
        // 有些视频的评论区还没展开，token 挂在页首的「评论」入口上（commentsEntryPointHeaderRenderer）。
        if (!token) {
          deepWalk(data, function (o) {
            if (token) return;
            var h = o.commentsEntryPointHeaderRenderer;
            var cmd = h && h.continuationEndpoint && h.continuationEndpoint.continuationCommand;
            if (cmd && cmd.token) token = cmd.token;
          });
        }
        // 「最热(Top)」是默认排序：菜单没给 token 时用评论区首屏 token 兜底。
        if (!state.sortTokens.top && token) state.sortTokens.top = token;
        renderSortBar();
        // 少数视频首屏就带评论（无 continuation）：直接渲染 section 里的线程。
        var first = commentsFromPage({ contents: section || {} });
        if (first.length > 0) {
          state.loaded += first.length;
          clear(listEl);
          first.forEach(function (c) {
            listEl.appendChild(renderItem(c));
          });
          setState("ready");
          statusEl.textContent = statusText();
        }
        if (!token) {
          if (first.length === 0) renderFallback(url);
          else {
            state.loading = false;
            renderFooter();
          }
          return;
        }
        state.loading = false;
        loadPage(token);
      })
      .catch(function () {
        renderFallback(url);
      });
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
        var now = Date.now();
        var dt = Math.max(1, now - lastT);
        velocity = (y - lastY) / dt;
        lastY = y;
        lastT = now;
        root.scrollTop = startTop - dy;
        if (e.cancelable) e.preventDefault();
      },
      { passive: false }
    );

    function endTouch() {
      if (!tracking) return;
      tracking = false;
      if (!moved) return;
      var v = velocity * 16;
      if (Math.abs(v) < 0.4) return;
      function step() {
        v *= 0.95;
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
    if (!krss || typeof krss.net !== "object") {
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
        load(url);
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
