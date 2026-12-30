/* 纸感屏幕面板（沙箱 iframe）。
 *
 * 复刻 Papiro（https://github.com/jpdominguez/papiro）Screen 面板的色调语义：
 * 固定色调的 RGB 增益、自定义色相的通道曲线、Natural 永远彩色、纸纹颗粒 / 压暗 / 灰度。
 * 交互结果经宿主通用整页效果能力 screen.write 下发；沙箱自身不能联网（connect-src 'none'），
 * 只用 bridge 与内联资源，不引第三方库或 CDN。
 *
 * 状态：内存 look；宿主侧持久化由 hostEffects.read 回填。首次打开宿主无已存状态时不自动
 * apply，避免一进面板就给整页上色；用户点击 / 拖动后才下发。
 */
(function () {
  "use strict";

  var krss = window.krss || null;
  // 纯函数内核单独放在 core.js（无 DOM / 无 bridge，Node 可直接单测）。
  var core = window.PaperScreenCore;

  var TONE_IDS = core.TONE_IDS;
  var DEFAULT_LOOK = core.DEFAULT_LOOK;
  var DICT = core.DICT;
  var look = core.clone(DEFAULT_LOOK);
  // 上次明确勾选的灰度值：切到 Natural（强制彩色）时记住，切回彩色色调时恢复。
  var prefGrayscale = DEFAULT_LOOK.grayscale;
  var locale = "zh";
  var applyTimer = null;

  // ---------- DOM ----------

  function $(id) {
    return document.getElementById(id);
  }

  var tonesEl = $("tones");
  var strengthEl = $("strength");
  var grainEl = $("grain");
  var dimEl = $("dim");
  var hueEl = $("hue");
  var rowHueEl = $("row-hue");
  var grayscaleEl = $("grayscale");
  var errorEl = $("error");

  // ---------- 工具（纯函数别名见 core.js） ----------

  var clamp01 = core.clamp01;
  var gainsFor = core.gainsFor;
  var gainsToHex = core.gainsToHex;

  function t(key) {
    var dict = DICT[locale] || DICT.zh;
    return dict[key] || DICT.zh[key] || key;
  }

  // ---------- 宿主效果 ----------

  function hostEffects() {
    if (
      krss &&
      typeof krss === "object" &&
      krss.hostEffects &&
      typeof krss.hostEffects.apply === "function" &&
      typeof krss.hostEffects.read === "function"
    ) {
      return krss.hostEffects;
    }
    return null;
  }

  // 下发给宿主的入参：tint 是未乘 intensity 的色调基色；灰度由插件算好最终布尔值。
  function toHostInput(l) {
    return core.toHostInput(l);
  }

  function scheduleApply() {
    var he = hostEffects();
    if (!he) return;
    // rAF 合并高频拖动；最后一帧保证把最终状态发出。
    if (applyTimer) window.cancelAnimationFrame(applyTimer);
    applyTimer = window.requestAnimationFrame(function () {
      applyTimer = null;
      doApply();
    });
  }

  function doApply() {
    var he = hostEffects();
    if (!he) return;
    he
      .apply("screen.write", toHostInput(look))
      .then(function () {
        setError("");
      })
      .catch(function (err) {
        setError(err && err.message ? err.message : String(err));
      });
  }

  function restoreFromInput(input) {
    var next = core.restoreFromInput(input, {
      look: look,
      prefGrayscale: prefGrayscale
    });
    look = next.look;
    prefGrayscale = next.prefGrayscale;
  }

  function loadSaved() {
    var he = hostEffects();
    if (!he) {
      setError(t("unsupported"));
      return;
    }
    he
      .read("screen.write")
      .then(function (input) {
        restoreFromInput(input);
        syncUI();
      })
      .catch(function () {
        // 旧宿主 / 未授权：不阻塞面板，保留默认 look。
      });
  }

  // ---------- 渲染 ----------

  function renderLabels() {
    $("strength-label").textContent = t("strength");
    $("grain-label").textContent = t("grain");
    $("dim-label").textContent = t("dim");
    $("hue-label").textContent = t("hue");
    $("grayscale-label").textContent = t("grayscale");
  }

  function renderTones() {
    tonesEl.textContent = "";
    TONE_IDS.forEach(function (id) {
      var btn = document.createElement("button");
      btn.type = "button";
      btn.className = "ps-tone";
      btn.setAttribute("aria-pressed", String(look.tone === id));

      var swatch = document.createElement("span");
      swatch.className = "ps-swatch";
      swatch.style.background = gainsToHex(gainsFor(id, look.hue));

      var label = document.createElement("span");
      label.className = "ps-tone-label";
      label.textContent = t(core.toneLabelKey(id));

      btn.appendChild(swatch);
      btn.appendChild(label);
      btn.addEventListener("click", function () {
        selectTone(id);
      });
      tonesEl.appendChild(btn);
    });
  }

  function pct(v) {
    return Math.round(v * 100) + "%";
  }

  function refreshValues() {
    $("strength-value").textContent = pct(look.strength);
    $("grain-value").textContent = pct(look.grain);
    $("dim-value").textContent = pct(look.dim);
    $("hue-value").textContent = Math.round(look.hue * 360) + "°";
    fillTrack(strengthEl);
    fillTrack(grainEl);
    fillTrack(dimEl);
  }

  // 非色相滑杆：轨道用宿主 accent 填到当前值，剩余部分走边框色。
  function fillTrack(el) {
    var min = Number(el.min) || 0;
    var max = Number(el.max) || 100;
    var pct = ((Number(el.value) - min) / (max - min)) * 100;
    el.style.background =
      "linear-gradient(90deg, var(--accent, #000000) " +
      pct +
      "%, var(--border, #e5e7eb) " +
      pct +
      "%)";
  }

  function syncUI() {
    renderTones();
    strengthEl.value = String(Math.round(look.strength * 100));
    grainEl.value = String(Math.round(look.grain * 100));
    dimEl.value = String(Math.round(look.dim * 100));
    hueEl.value = String(Math.round(look.hue * 360));
    refreshValues();

    var natural = look.tone === "natural";
    grayscaleEl.disabled = natural;
    grayscaleEl.checked = natural ? false : look.grayscale;
    rowHueEl.hidden = look.tone !== "custom";
  }

  function selectTone(id) {
    if (look.tone === id) return;
    if (look.tone === "natural") prefGrayscale = look.grayscale;
    look.tone = id;
    if (id !== "natural") look.grayscale = prefGrayscale;
    syncUI();
    scheduleApply();
  }

  // ---------- 事件 ----------

  function bindRange(el, setter, repaintTones) {
    el.addEventListener("input", function () {
      setter(Number(el.value));
      refreshValues();
      if (repaintTones) renderTones();
      scheduleApply();
    });
  }

  bindRange(strengthEl, function (v) {
    look.strength = clamp01(v / 100);
  }, false);
  bindRange(grainEl, function (v) {
    look.grain = clamp01(v / 100);
  }, false);
  bindRange(dimEl, function (v) {
    look.dim = Math.max(0, Math.min(0.85, v / 100));
  }, false);
  bindRange(hueEl, function (v) {
    look.hue = clamp01(v / 360);
  }, true);

  grayscaleEl.addEventListener("change", function () {
    if (look.tone === "natural") return;
    look.grayscale = grayscaleEl.checked;
    prefGrayscale = look.grayscale;
    scheduleApply();
  });

  function setError(msg) {
    if (!msg) {
      errorEl.textContent = "";
      return;
    }
    errorEl.textContent = t("error").replace("{{message}}", msg);
  }

  function applyTheme(theme) {
    if (!theme || typeof theme !== "object") return;
    var root = document.documentElement;
    Object.keys(theme).forEach(function (k) {
      var v = theme[k];
      if (typeof v === "string" && v) root.style.setProperty(k, v);
    });
  }

  function boot() {
    renderLabels();
    syncUI();

    if (!krss || typeof krss !== "object") {
      setError(t("unsupported"));
      return;
    }

    if (typeof krss.onInit === "function") {
      krss.onInit(function (init) {
        init = init || {};
        locale = init.locale === "en" ? "en" : "zh";
        applyTheme(init.theme);
        renderLabels();
        syncUI();
        loadSaved();
      });
    }
    if (typeof krss.onTheme === "function") {
      krss.onTheme(function (theme) {
        applyTheme(theme);
      });
    }
    if (typeof krss.onEvent === "function") {
      krss.onEvent(function (event) {
        if (!event) return;
        if (event.type === "theme") applyTheme(event.theme);
        if (event.locale) {
          locale = event.locale === "en" ? "en" : "zh";
          renderLabels();
          syncUI();
        }
      });
    }
    if (typeof krss.ready === "function") {
      try {
        krss.ready();
      } catch (e) {
        /* 握手失败不影响渲染 */
      }
    }
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", boot);
  } else {
    boot();
  }
})();
