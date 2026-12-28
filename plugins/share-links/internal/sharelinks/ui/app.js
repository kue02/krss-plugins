/* share-links 设置面板：独立沙箱原生脚本，所有数据经 window.krss.actions.invoke 走宿主校验。 */
(function () {
  "use strict";

  var I18N = {
    zh: {
      eyebrow: "只读分享",
      heading: "分享链接",
      intro: "把视图、文件夹或订阅组合成匿名只读页面，也可订阅 Atom / JSON。",
      refresh: "刷新",
      new_title: "新建分享",
      new_step: "选目标 · 设有效期 · 生成",
      target_label: "分享目标",
      target_placeholder: "选择视图或文件夹…",
      group_views: "内置视图",
      group_smart: "智能文件夹",
      group_folders: "订阅文件夹",
      feeds_title: "或选择订阅",
      feeds_hint: "与视图 / 文件夹互斥，可多选",
      feeds_search: "搜索订阅…",
      no_feeds: "没有匹配的订阅",
      no_feeds_all: "还没有可分享的订阅",
      remove_feed: "移除 {title}",
      expiry_label: "有效期",
      expiry_1: "1 天",
      expiry_7: "7 天",
      expiry_30: "30 天",
      expiry_0: "永久",
      web_label: "开放网页版",
      web_hint: "关闭后仍可用 Atom / JSON",
      create: "生成分享链接",
      creating: "生成中…",
      links_title: "已有链接",
      links_count: "{n} 条",
      empty_title: "还没有分享链接",
      empty_desc: "在上面选择视图、文件夹或订阅，生成的链接会出现在这里。",
      retry: "重试",
      status_active: "有效",
      status_expired: "已过期",
      status_missing: "目标已删除",
      status_data_only: "仅数据",
      type_view: "视图",
      type_folder: "文件夹",
      type_smart_folder: "智能文件夹",
      type_feeds: "订阅",
      never_expires: "永久有效",
      expires_at: "{time} 到期",
      expired_at: "{time} 已过期",
      web_off: "网页版已关闭",
      open: "打开",
      copy_web: "复制网页",
      copy_json: "JSON",
      copy_atom: "Atom",
      revoke: "撤销",
      revoke_yes: "确认撤销",
      revoke_confirm: "撤销后公开链接立即失效，确定撤销？",
      cancel: "取消",
      revoking: "撤销中…",
      copied: "已复制链接",
      copy_failed: "复制失败，请手动选择链接复制",
      created: "已生成分享链接",
      revoked: "已撤销",
      error_prefix: "操作失败：",
      error_bridge: "插件桥接不可用：请在 Krss 的「设置 → 插件」中打开本面板。",
      error_target: "请选择要分享的视图、文件夹或订阅",
      auth_hint: "若提示需要授权，请到插件授权面板授予读取订阅、文件夹、智能文件夹与条目的权限。",
      unknown_error: "未知错误",
      feed_fallback: "未命名订阅",
      web_url_label: "只读分享链接",
      views: {
        article: "文章",
        picture: "图片",
        notification: "通知",
        social: "社交",
        video: "视频",
        podcast: "播客",
        recommended: "推荐"
      }
    },
    en: {
      eyebrow: "Read-only sharing",
      heading: "Share links",
      intro: "Combine views, folders, or feeds into anonymous read-only pages — plus Atom and JSON feeds.",
      refresh: "Refresh",
      new_title: "New share",
      new_step: "Pick target · Set expiry · Create",
      target_label: "Share target",
      target_placeholder: "Choose a view or folder…",
      group_views: "Built-in views",
      group_smart: "Smart folders",
      group_folders: "Feed folders",
      feeds_title: "Or pick feeds",
      feeds_hint: "Exclusive with view / folder · multi-select",
      feeds_search: "Search feeds…",
      no_feeds: "No matching feeds",
      no_feeds_all: "No feeds available yet",
      remove_feed: "Remove {title}",
      expiry_label: "Expires in",
      expiry_1: "1 day",
      expiry_7: "7 days",
      expiry_30: "30 days",
      expiry_0: "Never",
      web_label: "Enable web page",
      web_hint: "Atom / JSON still work when off",
      create: "Create share link",
      creating: "Creating…",
      links_title: "Existing links",
      links_count: "{n} links",
      empty_title: "No share links yet",
      empty_desc: "Pick a view, folder, or feeds above — new links will show up here.",
      retry: "Retry",
      status_active: "Active",
      status_expired: "Expired",
      status_missing: "Target deleted",
      status_data_only: "Data only",
      type_view: "View",
      type_folder: "Folder",
      type_smart_folder: "Smart folder",
      type_feeds: "Feeds",
      never_expires: "Never expires",
      expires_at: "Expires {time}",
      expired_at: "Expired {time}",
      web_off: "Web page off",
      open: "Open",
      copy_web: "Copy web",
      copy_json: "JSON",
      copy_atom: "Atom",
      revoke: "Revoke",
      revoke_yes: "Revoke link",
      revoke_confirm: "The public link stops working immediately. Revoke it?",
      cancel: "Cancel",
      revoking: "Revoking…",
      copied: "Link copied",
      copy_failed: "Copy failed — select the link and copy manually",
      created: "Share link created",
      revoked: "Revoked",
      error_prefix: "Failed: ",
      error_bridge: "Plugin bridge unavailable. Open this panel from Settings → Plugins in Krss.",
      error_target: "Choose a view, folder, or at least one feed",
      auth_hint: "If permission is requested, grant feed, folder, smart folder, and entry read access in the plugin authorization panel.",
      unknown_error: "Unknown error",
      feed_fallback: "Untitled feed",
      web_url_label: "Read-only share link",
      views: {
        article: "Articles",
        picture: "Images",
        notification: "Notifications",
        social: "Social",
        video: "Videos",
        podcast: "Podcasts",
        recommended: "Recommended"
      }
    }
  };

  var state = {
    locale: "zh",
    baseUrl: "",
    permissions: [],
    initialized: false,
    loading: false,
    busy: false,
    revoking: "",
    confirming: "",
    loadError: "",
    createError: "",
    actionError: "",
    targetValue: "",
    selectedFeeds: [],
    feedQuery: "",
    data: { views: [], folders: [], smartFolders: [], feeds: [] },
    links: []
  };

  var els = {};
  var toastTimer = 0;

  function t(key, vars) {
    var dict = I18N[state.locale] || I18N.zh;
    var value = dict[key];
    if (value === undefined) value = I18N.zh[key];
    if (value === undefined) value = key;
    if (typeof value !== "string") return value;
    if (vars) {
      Object.keys(vars).forEach(function (name) {
        value = value.replace(new RegExp("\\{" + name + "\\}", "g"), String(vars[name]));
      });
    }
    return value;
  }

  var ESC_MAP = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };

  function esc(value) {
    return String(value == null ? "" : value).replace(/[&<>"']/g, function (ch) {
      return ESC_MAP[ch];
    });
  }

  function cacheEls() {
    [
      "app", "refresh-btn", "create-form", "target-select", "feeds-picker",
      "feeds-count", "feed-search", "feed-chips", "feed-options", "feed-empty",
      "expiry-select", "web-enabled", "create-error", "create-error-retry",
      "create-btn", "links-count-text", "links-skeleton", "links-error",
      "links-error-retry", "links-empty", "links-list", "toast"
    ].forEach(function (id) {
      els[id] = document.getElementById(id);
    });
    els.createBtnLabel = els["create-btn"] ? els["create-btn"].querySelector("span") : null;
  }

  function applyStaticLabels() {
    document.documentElement.lang = state.locale === "en" ? "en" : "zh-CN";
    document.title = t("heading") + " · Krss";
    Array.prototype.forEach.call(document.querySelectorAll("[data-i18n]"), function (node) {
      var key = node.getAttribute("data-i18n");
      if (key && I18N[state.locale][key] !== undefined) {
        node.textContent = t(key);
      }
    });
    if (els["refresh-btn"]) {
      els["refresh-btn"].setAttribute("aria-label", t("refresh"));
      els["refresh-btn"].setAttribute("title", t("refresh"));
    }
    if (els["feed-search"]) {
      els["feed-search"].setAttribute("placeholder", t("feeds_search"));
      els["feed-search"].setAttribute("aria-label", t("feeds_search"));
    }
    if (els["feed-options"]) {
      els["feed-options"].setAttribute("aria-label", t("feeds_title"));
    }
  }

  function viewLabel(key, fallback) {
    var views = I18N[state.locale].views || {};
    if (views[key]) return views[key];
    var zhViews = I18N.zh.views || {};
    return zhViews[key] || fallback || key || "";
  }

  function feedTitle(id) {
    for (var i = 0; i < state.data.feeds.length; i += 1) {
      if (String(state.data.feeds[i].id) === String(id)) {
        return state.data.feeds[i].title || t("feed_fallback");
      }
    }
    return t("feed_fallback");
  }

  function folderLabel(folder) {
    var byId = {};
    state.data.folders.forEach(function (item) {
      byId[String(item.id)] = item;
    });
    var names = [];
    var current = folder;
    var guard = 0;
    while (current && guard < 8) {
      names.unshift(current.name || ("#" + current.id));
      var parentId = current.parentId ? String(current.parentId) : "";
      if (!parentId || parentId === String(current.id)) break;
      current = byId[parentId];
      guard += 1;
    }
    return names.join(" / ");
  }

  function formatDateTime(raw) {
    if (!raw) return "";
    var date = new Date(raw);
    if (isNaN(date.getTime())) return String(raw).replace("T", " ").replace(/(\.\d+)?Z$/, "");
    function pad(n) {
      return n < 10 ? "0" + n : String(n);
    }
    return date.getFullYear() + "-" + pad(date.getMonth() + 1) + "-" + pad(date.getDate()) +
      " " + pad(date.getHours()) + ":" + pad(date.getMinutes());
  }

  function errorMessage(err) {
    if (!err) return t("unknown_error");
    var msg = err.message || String(err);
    msg = msg.trim();
    return msg || t("unknown_error");
  }

  function needsAuthHint(msg) {
    return /(授权|403|401|forbidden|permission|not granted|unauthori[sz]ed)/i.test(msg || "");
  }

  function errorDisplay(msg) {
    var text = t("error_prefix") + msg;
    if (needsAuthHint(msg)) text += "\n" + t("auth_hint");
    return text;
  }

  function invokeAction(actionId, params) {
    if (!window.krss || !krss.actions || typeof krss.actions.invoke !== "function") {
      return Promise.reject(new Error(t("error_bridge")));
    }
    return krss.actions.invoke({ actionId: actionId, params: params || {} }).then(
      function (res) {
        var payload = res && res.payload;
        if (typeof payload === "string") {
          try {
            payload = JSON.parse(payload);
          } catch (err) {
            payload = {};
          }
        }
        return payload && typeof payload === "object" ? payload : {};
      },
      function (err) {
        throw new Error(errorMessage(err));
      }
    );
  }

  function loadAll() {
    state.loading = true;
    state.loadError = "";
    state.createError = "";
    state.actionError = "";
    state.confirming = "";
    renderAll();
    Promise.all([invokeAction("listTargets"), invokeAction("listLinks")]).then(
      function (results) {
        var targets = results[0] || {};
        var linksResult = results[1] || {};
        state.data.views = Array.isArray(targets.views) ? targets.views : [];
        state.data.folders = Array.isArray(targets.folders) ? targets.folders : [];
        state.data.smartFolders = Array.isArray(targets.smartFolders) ? targets.smartFolders : [];
        state.data.feeds = Array.isArray(targets.feeds) ? targets.feeds : [];
        state.links = Array.isArray(linksResult.links) ? linksResult.links : [];
        // 只保留仍存在的已选订阅
        var existing = {};
        state.data.feeds.forEach(function (f) { existing[String(f.id)] = true; });
        state.selectedFeeds = state.selectedFeeds.filter(function (id) { return existing[String(id)]; });
        if (state.targetValue && !targetOptionExists(state.targetValue)) state.targetValue = "";
        state.loading = false;
        renderAll();
      },
      function (err) {
        state.loading = false;
        state.loadError = errorMessage(err);
        state.createError = state.loadError;
        renderAll();
      }
    );
  }

  function loadLinks() {
    return invokeAction("listLinks").then(
      function (payload) {
        state.links = Array.isArray(payload.links) ? payload.links : [];
        state.actionError = "";
        return true;
      },
      function (err) {
        state.actionError = errorMessage(err);
        return false;
      }
    );
  }

  function targetOptionExists(value) {
    var idx = value.indexOf(":");
    if (idx < 0) return false;
    var kind = value.slice(0, idx);
    var id = value.slice(idx + 1);
    if (kind === "view") return state.data.views.some(function (v) { return String(v.key) === id; });
    if (kind === "smart") return state.data.smartFolders.some(function (f) { return String(f.id) === id; });
    if (kind === "folder") return state.data.folders.some(function (f) { return String(f.id) === id; });
    return false;
  }

  function targetDisabled() {
    return state.loading || state.busy || !!state.loadError;
  }

  function renderTargetSelect() {
    if (!els["target-select"]) return;
    var html = '<option value="">' + esc(t("target_placeholder")) + "</option>";
    if (state.data.views.length) {
      html += '<optgroup label="' + esc(t("group_views")) + '">';
      state.data.views.forEach(function (v) {
        var value = "view:" + v.key;
        html += '<option value="' + esc(value) + '"' + (state.targetValue === value ? " selected" : "") + ">" +
          esc(viewLabel(v.key, v.name)) + "</option>";
      });
      html += "</optgroup>";
    }
    if (state.data.smartFolders.length) {
      html += '<optgroup label="' + esc(t("group_smart")) + '">';
      state.data.smartFolders.forEach(function (f) {
        var value = "smart:" + f.id;
        html += '<option value="' + esc(value) + '"' + (state.targetValue === value ? " selected" : "") + ">" +
          esc(f.name || ("#" + f.id)) + "</option>";
      });
      html += "</optgroup>";
    }
    if (state.data.folders.length) {
      html += '<optgroup label="' + esc(t("group_folders")) + '">';
      state.data.folders.forEach(function (f) {
        var value = "folder:" + f.id;
        html += '<option value="' + esc(value) + '"' + (state.targetValue === value ? " selected" : "") + ">" +
          esc(folderLabel(f)) + "</option>";
      });
      html += "</optgroup>";
    }
    els["target-select"].innerHTML = html;
    els["target-select"].disabled = targetDisabled() || state.selectedFeeds.length > 0;
    els["target-select"].value = state.targetValue || "";
  }

  function renderFeedOptions() {
    if (!els["feed-options"]) return;
    var query = state.feedQuery.trim().toLowerCase();
    var feeds = state.data.feeds.filter(function (f) {
      if (!query) return true;
      return String(f.title || t("feed_fallback")).toLowerCase().indexOf(query) >= 0;
    });
    var html = "";
    feeds.forEach(function (f) {
      var id = String(f.id);
      var checked = state.selectedFeeds.indexOf(id) >= 0;
      html += '<label class="sl-feed-option"><input type="checkbox" data-feed-id="' + esc(id) + '"' +
        (checked ? " checked" : "") + (state.busy ? " disabled" : "") + ' /><span class="sl-feed-title">' +
        esc(f.title || t("feed_fallback")) + "</span></label>";
    });
    els["feed-options"].innerHTML = html;
    els["feed-options"].hidden = feeds.length === 0;
    if (els["feed-empty"]) {
      els["feed-empty"].hidden = feeds.length > 0;
      els["feed-empty"].textContent = state.data.feeds.length === 0 ? t("no_feeds_all") : t("no_feeds");
    }
  }

  function renderFeedPicker() {
    if (!els["feeds-picker"]) return;
    var active = state.selectedFeeds.length > 0;
    els["feeds-picker"].classList.toggle("is-active", active);
    if (els["feeds-count"]) {
      els["feeds-count"].textContent = String(state.selectedFeeds.length);
      els["feeds-count"].setAttribute("aria-label", t("feeds_title") + " " + state.selectedFeeds.length);
    }
    var chips = "";
    state.selectedFeeds.forEach(function (id) {
      var title = feedTitle(id);
      chips += '<button type="button" class="sl-chip" data-remove-feed="' + esc(id) + '"' +
        (state.busy ? " disabled" : "") + ' aria-label="' + esc(t("remove_feed", { title: title })) + '">' +
        '<span class="sl-chip-text">' + esc(title) + '</span><span class="sl-chip-x" aria-hidden="true">×</span></button>';
    });
    if (els["feed-chips"]) els["feed-chips"].innerHTML = chips;
    if (els["feed-search"]) {
      els["feed-search"].disabled = targetDisabled();
      if (els["feed-search"].value !== state.feedQuery) els["feed-search"].value = state.feedQuery;
    }
    renderFeedOptions();
  }

  function renderCreateState() {
    if (els["create-btn"]) {
      els["create-btn"].disabled = targetDisabled();
      if (els.createBtnLabel) els.createBtnLabel.textContent = state.busy ? t("creating") : t("create");
    }
    if (els["refresh-btn"]) {
      els["refresh-btn"].disabled = state.loading;
      els["refresh-btn"].classList.toggle("is-loading", state.loading);
    }
    if (els["expiry-select"]) els["expiry-select"].disabled = state.busy;
    if (els["web-enabled"]) els["web-enabled"].disabled = state.busy;
    if (els["feed-search"]) els["feed-search"].disabled = targetDisabled();
    if (els["feed-options"]) {
      Array.prototype.forEach.call(els["feed-options"].querySelectorAll("input[type=checkbox]"), function (input) {
        input.disabled = state.busy;
      });
    }
    if (els["target-select"]) els["target-select"].disabled = targetDisabled() || state.selectedFeeds.length > 0;
    if (els["create-error"]) {
      var visible = !!state.createError;
      els["create-error"].hidden = !visible;
      if (visible) {
        els["create-error"].querySelector(".sl-inline-error-text").textContent = errorDisplay(state.createError);
      }
      if (els["create-error-retry"]) els["create-error-retry"].hidden = !(visible && state.loadError);
    }
  }

  function typeLabel(type) {
    var key = "type_" + type;
    var dict = I18N[state.locale];
    return dict[key] !== undefined ? t(key) : (type || "");
  }

  function statusOf(link) {
    if (link.targetMissing) return { label: t("status_missing"), cls: "sl-badge--danger" };
    if (link.expired) return { label: t("status_expired"), cls: "sl-badge--danger" };
    if (!link.webEnabled) return { label: t("status_data_only"), cls: "" };
    return { label: t("status_active"), cls: "sl-badge--ok" };
  }

  function renderLinkCard(link) {
    var active = !link.expired && !link.targetMissing;
    var webOn = !!link.webEnabled;
    var status = statusOf(link);
    var name = link.targetType === "view" ? viewLabel(link.targetKey, link.targetName) : (link.targetName || "—");
    var meta = "";
    if (link.expiresAt) {
      var when = formatDateTime(link.expiresAt);
      meta += '<span>' + esc(link.expired ? t("expired_at", { time: when }) : t("expires_at", { time: when })) + "</span>";
    } else {
      meta += "<span>" + esc(t("never_expires")) + "</span>";
    }
    if (!webOn) meta += "<span>" + esc(t("web_off")) + "</span>";

    var revoking = state.revoking === link.id;
    var confirming = state.confirming === link.id;

    return '<li class="sl-link-card" data-link-id="' + esc(link.id) + '">' +
      '<div class="sl-link-head">' +
        '<span class="sl-link-name">' + esc(name) + "</span>" +
        '<span class="sl-badge">' + esc(typeLabel(link.targetType)) + "</span>" +
        '<span class="sl-badge ' + status.cls + '">' + esc(status.label) + "</span>" +
      "</div>" +
      '<div class="sl-link-meta">' + meta + "</div>" +
      '<input class="sl-url-input" data-url-input="' + esc(link.id) + '" type="text" readonly value="' +
        esc(link.webUrl || "") + '" aria-label="' + esc(t("web_url_label")) + '" />' +
      '<div class="sl-link-actions">' +
        '<button type="button" class="sl-btn sl-btn-primary" data-action="copy-web"' +
          (!active || !webOn || revoking ? " disabled" : "") + ">" + esc(t("copy_web")) + "</button>" +
        '<button type="button" class="sl-btn" data-action="copy-json"' +
          (!active || revoking ? " disabled" : "") + ">" + esc(t("copy_json")) + "</button>" +
        '<button type="button" class="sl-btn" data-action="copy-atom"' +
          (!active || revoking ? " disabled" : "") + ">" + esc(t("copy_atom")) + "</button>" +
        '<button type="button" class="sl-btn" data-action="open"' +
          (!active || !webOn || revoking ? " disabled" : "") + ">" + esc(t("open")) + "</button>" +
        '<button type="button" class="sl-btn sl-btn-danger" data-action="revoke"' +
          (revoking ? " disabled" : "") + ">" + esc(revoking ? t("revoking") : t("revoke")) + "</button>" +
      "</div>" +
      (confirming
        ? '<div class="sl-confirm-bar"><span>' + esc(t("revoke_confirm")) + "</span>" +
          '<div class="sl-confirm-actions">' +
          '<button type="button" class="sl-btn sl-btn-soft" data-action="cancel-revoke">' + esc(t("cancel")) + "</button>" +
          '<button type="button" class="sl-btn sl-btn-confirm" data-action="confirm-revoke"' +
            (revoking ? " disabled" : "") + ">" + esc(revoking ? t("revoking") : t("revoke_yes")) + "</button>" +
          "</div></div>"
        : "") +
      "</li>";
  }

  function renderLinksSection() {
    var hasError = !!(state.loadError || state.actionError);
    if (els["links-skeleton"]) els["links-skeleton"].hidden = !state.loading;
    if (els["links-count-text"]) {
      els["links-count-text"].textContent = (!state.loading && !state.loadError)
        ? t("links_count", { n: state.links.length })
        : "";
    }
    if (els["links-empty"]) {
      els["links-empty"].hidden = state.loading || !!state.loadError || state.links.length > 0;
    }
    if (els["links-list"]) {
      els["links-list"].hidden = state.loading || hasError || state.links.length === 0;
      els["links-list"].innerHTML = state.loading ? "" : state.links.map(renderLinkCard).join("");
    }
    if (els["links-error"]) {
      els["links-error"].hidden = !hasError;
      if (hasError) {
        var msg = state.loadError || state.actionError;
        els["links-error"].querySelector(".sl-inline-error-text").textContent = errorDisplay(msg);
      }
      if (els["links-error-retry"]) els["links-error-retry"].hidden = !state.loadError;
    }
  }

  function renderAll() {
    applyStaticLabels();
    renderTargetSelect();
    renderFeedPicker();
    renderCreateState();
    renderLinksSection();
  }

  function toast(message) {
    if (!els["toast"]) return;
    els["toast"].textContent = message;
    els["toast"].classList.add("is-visible");
    if (toastTimer) window.clearTimeout(toastTimer);
    toastTimer = window.setTimeout(function () {
      els["toast"].classList.remove("is-visible");
    }, 2200);
  }

  function copyText(text) {
    if (navigator.clipboard && typeof navigator.clipboard.writeText === "function" && window.isSecureContext) {
      return navigator.clipboard.writeText(text).then(
        function () { return true; },
        function () { return legacyCopy(text); }
      );
    }
    return Promise.resolve(legacyCopy(text));
  }

  function legacyCopy(text) {
    var area = document.createElement("textarea");
    area.value = text;
    area.setAttribute("readonly", "");
    area.style.position = "fixed";
    area.style.top = "0";
    area.style.left = "-9999px";
    area.style.opacity = "0";
    document.body.appendChild(area);
    area.focus();
    area.select();
    var ok = false;
    try {
      ok = document.execCommand("copy");
    } catch (err) {
      ok = false;
    }
    document.body.removeChild(area);
    return ok;
  }

  function openLink(url) {
    if (!url) return;
    var anchor = document.createElement("a");
    anchor.href = url;
    anchor.target = "_blank";
    anchor.rel = "noopener noreferrer";
    anchor.style.display = "none";
    document.body.appendChild(anchor);
    anchor.click();
    document.body.removeChild(anchor);
  }

  function selectUrlInput(linkId) {
    var input = els["links-list"] && els["links-list"].querySelector('[data-url-input="' + cssEscape(linkId) + '"]');
    if (!input) return;
    input.focus();
    input.select();
  }

  function cssEscape(value) {
    if (window.CSS && typeof window.CSS.escape === "function") return window.CSS.escape(String(value));
    return String(value).replace(/["\\]/g, "\\$&");
  }

  function handleAction(link, action) {
    if (!link) return;
    if (action === "open") {
      if (!link.webEnabled || link.expired || link.targetMissing) return;
      openLink(link.webUrl);
      return;
    }
    if (action === "copy-web" || action === "copy-json" || action === "copy-atom") {
      var url = action === "copy-json" ? link.jsonUrl : action === "copy-atom" ? link.atomUrl : link.webUrl;
      copyText(url).then(function (ok) {
        toast(ok ? t("copied") : t("copy_failed"));
        if (!ok) selectUrlInput(link.id);
      });
      return;
    }
    if (action === "revoke") {
      state.confirming = link.id;
      state.actionError = "";
      renderLinksSection();
      return;
    }
    if (action === "cancel-revoke") {
      state.confirming = "";
      renderLinksSection();
      return;
    }
    if (action === "confirm-revoke") {
      revokeLink(link);
    }
  }

  function revokeLink(link) {
    if (!link || state.revoking) return;
    state.revoking = link.id;
    state.actionError = "";
    renderLinksSection();
    invokeAction("revokeLink", { id: link.id }).then(
      function () {
        state.revoking = "";
        state.confirming = "";
        state.links = state.links.filter(function (item) { return item.id !== link.id; });
        toast(t("revoked"));
        renderAll();
        loadLinks().then(function () { renderLinksSection(); });
      },
      function (err) {
        state.revoking = "";
        state.actionError = errorMessage(err);
        renderLinksSection();
      }
    );
  }

  function resetForm() {
    state.targetValue = "";
    state.selectedFeeds = [];
    state.feedQuery = "";
    if (els["feed-search"]) els["feed-search"].value = "";
    if (els["web-enabled"]) els["web-enabled"].checked = true;
    if (els["expiry-select"]) els["expiry-select"].value = "30";
  }

  function submitCreate(event) {
    if (event) event.preventDefault();
    if (state.busy || targetDisabled()) return;
    var params = null;
    if (state.selectedFeeds.length > 0) {
      params = { targetType: "feeds", feedIds: state.selectedFeeds.slice() };
    } else if (state.targetValue) {
      var idx = state.targetValue.indexOf(":");
      var kind = state.targetValue.slice(0, idx);
      var id = state.targetValue.slice(idx + 1);
      if (kind === "view") params = { targetType: "view", targetKey: id };
      else if (kind === "smart") params = { targetType: "smart_folder", targetId: id };
      else if (kind === "folder") params = { targetType: "folder", targetId: id };
    }
    if (!params) {
      state.createError = t("error_target");
      renderCreateState();
      return;
    }
    params.webEnabled = !!(els["web-enabled"] && els["web-enabled"].checked);
    var days = els["expiry-select"] ? parseInt(els["expiry-select"].value, 10) : 30;
    if (days > 0) {
      params.expiresAt = new Date(Date.now() + days * 24 * 60 * 60 * 1000).toISOString();
    }
    state.busy = true;
    state.createError = "";
    state.actionError = "";
    renderAll();
    invokeAction("createLink", params).then(
      function (payload) {
        state.busy = false;
        resetForm();
        if (payload && payload.link && payload.link.id) {
          state.links = [payload.link].concat(state.links.filter(function (item) {
            return item.id !== payload.link.id;
          }));
        }
        toast(t("created"));
        renderAll();
        loadLinks().then(function () { renderLinksSection(); });
      },
      function (err) {
        state.busy = false;
        state.createError = errorMessage(err);
        renderAll();
      }
    );
  }

  function bindEvents() {
    if (els["refresh-btn"]) {
      els["refresh-btn"].addEventListener("click", function () {
        if (!state.loading) loadAll();
      });
    }
    if (els["create-error-retry"]) els["create-error-retry"].addEventListener("click", loadAll);
    if (els["links-error-retry"]) els["links-error-retry"].addEventListener("click", loadAll);
    if (els["create-form"]) els["create-form"].addEventListener("submit", submitCreate);
    // 沙箱 iframe 可能未放行 allow-forms（宿主只放 allow-scripts）：提交按钮必须走 click，
    // 不能依赖原生 form submit，否则点击会被浏览器静默拦掉。
    if (els["create-btn"]) els["create-btn"].addEventListener("click", submitCreate);
    if (els["target-select"]) {
      els["target-select"].addEventListener("change", function () {
        state.targetValue = els["target-select"].value || "";
        if (state.targetValue && state.selectedFeeds.length > 0) {
          state.selectedFeeds = [];
        }
        state.createError = "";
        renderTargetSelect();
        renderFeedPicker();
        renderCreateState();
      });
    }
    if (els["feed-search"]) {
      els["feed-search"].addEventListener("input", function () {
        state.feedQuery = els["feed-search"].value || "";
        renderFeedOptions();
      });
    }
    if (els["feed-options"]) {
      els["feed-options"].addEventListener("change", function (event) {
        var input = event.target;
        if (!input || input.type !== "checkbox") return;
        var id = String(input.getAttribute("data-feed-id") || "");
        if (!id) return;
        if (input.checked) {
          if (state.selectedFeeds.indexOf(id) < 0) state.selectedFeeds.push(id);
          if (state.selectedFeeds.length > 0) state.targetValue = "";
        } else {
          state.selectedFeeds = state.selectedFeeds.filter(function (item) { return item !== id; });
        }
        state.createError = "";
        renderTargetSelect();
        renderFeedPicker();
        renderCreateState();
      });
    }
    if (els["feed-chips"]) {
      els["feed-chips"].addEventListener("click", function (event) {
        var button = event.target && event.target.closest ? event.target.closest("[data-remove-feed]") : null;
        if (!button) return;
        var id = String(button.getAttribute("data-remove-feed") || "");
        state.selectedFeeds = state.selectedFeeds.filter(function (item) { return item !== id; });
        state.createError = "";
        renderTargetSelect();
        renderFeedPicker();
        renderCreateState();
      });
    }
    if (els["links-list"]) {
      els["links-list"].addEventListener("click", function (event) {
        var target = event.target;
        var input = target && target.closest ? target.closest("[data-url-input]") : null;
        if (input) {
          input.focus();
          input.select();
          return;
        }
        var button = target && target.closest ? target.closest("[data-action]") : null;
        if (!button || button.disabled) return;
        var card = button.closest("[data-link-id]");
        if (!card) return;
        var linkId = card.getAttribute("data-link-id");
        var link = null;
        for (var i = 0; i < state.links.length; i += 1) {
          if (String(state.links[i].id) === String(linkId)) {
            link = state.links[i];
            break;
          }
        }
        handleAction(link, button.getAttribute("data-action"));
      });
    }
  }

  function boot() {
    cacheEls();
    bindEvents();
    applyStaticLabels();
    if (!window.krss || !window.krss.actions || typeof window.krss.actions.invoke !== "function") {
      state.loading = false;
      state.loadError = t("error_bridge");
      state.createError = state.loadError;
      renderAll();
      return;
    }
    try {
      if (typeof window.krss.ready === "function") window.krss.ready();
    } catch (err) {
      /* 握手失败不影响后续渲染 */
    }
    if (typeof window.krss.onEvent === "function") {
      window.krss.onEvent(function (event) {
        if (!event || event.type !== "theme") return;
        if (event.locale) {
          var next = String(event.locale).toLowerCase().indexOf("en") === 0 ? "en" : "zh";
          if (next !== state.locale) {
            state.locale = next;
            renderAll();
          }
        }
      });
    }
    if (typeof window.krss.onInit === "function") {
      window.krss.onInit(function (payload) {
        payload = payload || {};
        var next = String(payload.locale || "zh").toLowerCase().indexOf("en") === 0 ? "en" : "zh";
        var localeChanged = next !== state.locale;
        state.locale = next;
        state.baseUrl = typeof payload.baseUrl === "string" ? payload.baseUrl : "";
        state.permissions = Array.isArray(payload.permissions) ? payload.permissions : [];
        if (!state.initialized) {
          state.initialized = true;
          renderAll();
          loadAll();
        } else if (localeChanged) {
          renderAll();
        }
      });
    }
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", boot);
  } else {
    boot();
  }
})();