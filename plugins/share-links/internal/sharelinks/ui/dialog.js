/* share-links 右键分享配置弹框：独立沙箱原生脚本，经 window.krss bridge 调 createLink，不直连宿主。 */
(function () {
  "use strict";

  var I18N = {
    zh: {
      expiry_label: "有效期",
      expiry_1: "1 天",
      expiry_7: "7 天",
      expiry_30: "30 天",
      expiry_0: "永久",
      web_label: "开放网页版",
      web_hint: "关闭后仍可用 JSON / Atom",
      retry: "重试",
      cancel: "取消",
      create: "生成分享链接",
      creating: "生成中…",
      created: "已生成分享链接",
      manage_hint: "可在 设置 → 插件管理 → 只读分享链接 中查看或撤销。",
      again: "再生成一条",
      done: "完成",
      copied: "已复制链接",
      copy_failed: "复制失败，请手动选择链接复制",
      copy_web: "复制网页",
      copy_json: "复制 JSON",
      copy_atom: "复制 Atom",
      type_folder: "文件夹",
      type_smart_folder: "智能文件夹",
      close: "关闭",
      error_prefix: "操作失败：",
      error_bridge: "插件桥接不可用：请从 Krss 的文件夹 / 智能文件夹右键菜单打开本弹框。",
      error_target: "缺少分享目标，请重新从右键菜单打开。",
      unknown_error: "未知错误"
    },
    en: {
      expiry_label: "Expires in",
      expiry_1: "1 day",
      expiry_7: "7 days",
      expiry_30: "30 days",
      expiry_0: "Never",
      web_label: "Enable web page",
      web_hint: "Atom / JSON still work when off",
      retry: "Retry",
      cancel: "Cancel",
      create: "Create share link",
      creating: "Creating…",
      created: "Share link created",
      manage_hint: "You can view or revoke it later under Settings → Plugins → Read-only share links.",
      again: "Create another",
      done: "Done",
      copied: "Link copied",
      copy_failed: "Copy failed — select the link and copy manually",
      copy_web: "Copy web",
      copy_json: "Copy JSON",
      copy_atom: "Copy Atom",
      type_folder: "Folder",
      type_smart_folder: "Smart folder",
      close: "Close",
      error_prefix: "Failed: ",
      error_bridge: "Plugin bridge unavailable. Open this dialog from the folder / smart folder context menu.",
      error_target: "Share target missing. Reopen it from the context menu.",
      unknown_error: "Unknown error"
    }
  };

  var state = {
    locale: "zh",
    context: null,
    busy: false,
    link: null,
    error: ""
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
      "config-view", "result-view", "dialog-target-name", "dialog-target-badge",
      "close-btn", "expiry-group", "web-enabled", "dialog-error", "retry-btn",
      "cancel-btn", "submit-btn", "submit-label", "result-links", "again-btn",
      "done-btn", "toast"
    ].forEach(function (id) {
      els[id] = document.getElementById(id);
    });
  }

  function applyStaticLabels() {
    document.documentElement.lang = state.locale === "en" ? "en" : "zh-CN";
    Array.prototype.forEach.call(document.querySelectorAll("[data-i18n]"), function (node) {
      var key = node.getAttribute("data-i18n");
      if (key && I18N[state.locale][key] !== undefined) {
        node.textContent = t(key);
      }
    });
    if (els["close-btn"]) {
      els["close-btn"].setAttribute("aria-label", t("close"));
      els["close-btn"].setAttribute("title", t("close"));
    }
  }

  function errorMessage(err) {
    if (!err) return t("unknown_error");
    var msg = err.message || String(err);
    msg = msg.trim();
    return msg || t("unknown_error");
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

  function selectedDays() {
    var checked = els["expiry-group"] && els["expiry-group"].querySelector("input[name=expiry]:checked");
    return checked ? parseInt(checked.value, 10) : 30;
  }

  function renderConfig() {
    var ready = !!state.context && !state.busy;
    if (els["submit-btn"]) els["submit-btn"].disabled = !ready;
    if (els["submit-label"]) els["submit-label"].textContent = state.busy ? t("creating") : t("create");
    if (els["web-enabled"]) els["web-enabled"].disabled = state.busy;
    Array.prototype.forEach.call(
      els["expiry-group"] ? els["expiry-group"].querySelectorAll("input[name=expiry]") : [],
      function (input) { input.disabled = state.busy; }
    );
    var visible = !!state.error;
    if (els["dialog-error"]) {
      els["dialog-error"].hidden = !visible;
      if (visible) {
        els["dialog-error"].querySelector(".sl-inline-error-text").textContent = t("error_prefix") + state.error;
      }
      if (els["retry-btn"]) els["retry-btn"].hidden = !visible;
    }
  }

  function resultRows(link) {
    var rows = [];
    if (link.webEnabled && link.webUrl) {
      rows.push({ label: t("copy_web"), url: link.webUrl, kind: "web" });
    }
    if (link.jsonUrl) rows.push({ label: t("copy_json"), url: link.jsonUrl, kind: "json" });
    if (link.atomUrl) rows.push({ label: t("copy_atom"), url: link.atomUrl, kind: "atom" });
    return rows;
  }

  function renderResult() {
    if (!els["result-links"] || !state.link) return;
    var rows = resultRows(state.link);
    els["result-links"].innerHTML = rows.map(function (row, index) {
      return '<li class="sl-result-row" data-kind="' + esc(row.kind) + '">' +
        '<div class="sl-result-row-head">' +
          '<span class="sl-result-label">' + esc(row.label) + "</span>" +
        "</div>" +
        '<input class="sl-url-input" data-url="' + esc(row.url) + '" type="text" readonly value="' +
          esc(row.url) + '" aria-label="' + esc(row.label) + '" />' +
        '<button type="button" class="sl-btn sl-btn-soft" data-copy="' + index + '">' +
          esc(row.label) + "</button>" +
      "</li>";
    }).join("");
  }

  function showResult() {
    renderResult();
    if (els["config-view"]) els["config-view"].hidden = true;
    if (els["result-view"]) els["result-view"].hidden = false;
  }

  function showConfig() {
    state.link = null;
    state.error = "";
    if (els["result-view"]) els["result-view"].hidden = true;
    if (els["config-view"]) els["config-view"].hidden = false;
    renderConfig();
  }

  function submitCreate() {
    if (state.busy) return;
    if (!state.context) {
      state.error = t("error_target");
      renderConfig();
      return;
    }
    var targetType = String(state.context.targetType || "");
    var targetId = state.context.targetId == null ? "" : String(state.context.targetId);
    if (targetType !== "folder" && targetType !== "smart_folder" || !targetId) {
      state.error = t("error_target");
      renderConfig();
      return;
    }
    var params = { targetType: targetType, targetId: targetId };
    params.webEnabled = !!(els["web-enabled"] && els["web-enabled"].checked);
    var days = selectedDays();
    if (days > 0) {
      params.expiresAt = new Date(Date.now() + days * 24 * 60 * 60 * 1000).toISOString();
    }
    state.busy = true;
    state.error = "";
    renderConfig();
    invokeAction("createLink", params).then(
      function (payload) {
        state.busy = false;
        state.link = payload && payload.link ? payload.link : null;
        if (!state.link) {
          state.error = t("unknown_error");
          renderConfig();
          return;
        }
        showResult();
      },
      function (err) {
        state.busy = false;
        state.error = errorMessage(err);
        renderConfig();
      }
    );
  }

  function bindEvents() {
    if (els["close-btn"]) els["close-btn"].addEventListener("click", closeDialog);
    if (els["cancel-btn"]) els["cancel-btn"].addEventListener("click", closeDialog);
    if (els["done-btn"]) els["done-btn"].addEventListener("click", closeDialog);
    if (els["again-btn"]) els["again-btn"].addEventListener("click", showConfig);
    if (els["submit-btn"]) els["submit-btn"].addEventListener("click", submitCreate);
    if (els["retry-btn"]) els["retry-btn"].addEventListener("click", submitCreate);
    if (els["result-links"]) {
      els["result-links"].addEventListener("click", function (event) {
        var button = event.target && event.target.closest ? event.target.closest("[data-copy]") : null;
        if (!button || button.disabled) return;
        var row = button.closest(".sl-result-row");
        var input = row && row.querySelector("[data-url]");
        var url = input ? input.getAttribute("data-url") : "";
        if (!url) return;
        copyText(url).then(function (ok) {
          toast(ok ? t("copied") : t("copy_failed"));
          if (!ok && input) {
            input.focus();
            input.select();
          }
        });
      });
    }
    document.addEventListener("keydown", function (event) {
      if (event.key === "Escape") closeDialog();
    });
  }

  function closeDialog() {
    if (window.krss && typeof window.krss.close === "function") {
      window.krss.close();
    }
  }

  function applyContext(context) {
    state.context = context && typeof context === "object" && !Array.isArray(context) ? context : null;
    if (els["dialog-target-name"]) {
      els["dialog-target-name"].textContent = state.context && state.context.targetName
        ? String(state.context.targetName)
        : "—";
    }
    if (els["dialog-target-badge"]) {
      var type = state.context && state.context.targetType;
      els["dialog-target-badge"].textContent = type === "smart_folder" ? t("type_smart_folder") : t("type_folder");
    }
  }

  function boot() {
    cacheEls();
    bindEvents();
    applyStaticLabels();
    if (!window.krss || !window.krss.actions || typeof window.krss.actions.invoke !== "function") {
      state.error = t("error_bridge");
      renderConfig();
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
            applyStaticLabels();
            renderConfig();
            if (state.link) renderResult();
          }
        }
      });
    }
    if (typeof window.krss.onInit === "function") {
      window.krss.onInit(function (payload) {
        payload = payload || {};
        state.locale = String(payload.locale || "zh").toLowerCase().indexOf("en") === 0 ? "en" : "zh";
        applyStaticLabels();
        applyContext(payload.context);
        renderConfig();
      });
    } else {
      applyContext(null);
      renderConfig();
    }
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", boot);
  } else {
    boot();
  }
})();
