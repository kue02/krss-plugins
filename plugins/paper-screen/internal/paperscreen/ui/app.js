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

  // 色调 id 与 Papiro Core.swift 的 RGBGains 对齐。
  var TONE_IDS = ["linen", "natural", "honey", "ember", "red", "custom"];
  var TONE_GAINS = {
    linen: [1, 0.96, 0.88],
    natural: [1, 1, 1],
    honey: [1, 0.8, 0.52],
    ember: [1, 0.6, 0.22],
    red: [1, 0.12, 0.02]
  };

  // Papiro 默认 Look：tone=linen、hue=0.4、strength=1、grain=0.35、dim=0、grayscale=true。
  var DEFAULT_LOOK = {
    tone: "linen",
    hue: 0.4,
    strength: 1,
    grain: 0.35,
    dim: 0,
    grayscale: true
  };

  var DICT = {
    zh: {
      "tone.linen": "亚麻",
      "tone.natural": "自然",
      "tone.honey": "蜂蜜",
      "tone.ember": "琥珀",
      "tone.red": "朱红",
      "tone.color": "任意色",
      strength: "强度",
      grain: "纸纹颗粒",
      dim: "压暗",
      grayscale: "灰度",
      hue: "色相",
      error: "效果应用失败：{{message}}",
      unsupported: "当前宿主版本不支持纸感屏幕效果，请升级 Krss。"
    },
    en: {
      "tone.linen": "Linen",
      "tone.natural": "Natural",
      "tone.honey": "Honey",
      "tone.ember": "Ember",
      "tone.red": "Red",
      "tone.color": "Color",
      strength: "Intensity",
      grain: "Paper grain",
      dim: "Dim",
      grayscale: "Grayscale",
      hue: "Hue",
      error: "Failed to apply: {{message}}",
      unsupported: "This host version does not support the paper screen effect. Please upgrade Krss."
    }
  };

  var look = clone(DEFAULT_LOOK);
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

  // ---------- 工具 ----------

  function clone(v) {
    return JSON.parse(JSON.stringify(v));
  }

  function clamp01(v) {
    if (typeof v !== "number" || isNaN(v)) return 0;
    return Math.max(0, Math.min(1, v));
  }

  function t(key) {
    var dict = DICT[locale] || DICT.zh;
    return dict[key] || DICT.zh[key] || key;
  }

  // Papiro 自定义色相增益：每个通道带各自偏移 off 算 k = ((off + hue*6) % 6 + 6) % 6；
  // channel(off) = 1 - 0.9 * max(0, min(k, 4-k, 1))；gains = [channel(5), channel(3), channel(1)]。
  function customGains(hue) {
    function channel(off) {
      var k = (((off + hue * 6) % 6) + 6) % 6;
      return 1 - 0.9 * Math.max(0, Math.min(k, 4 - k, 1));
    }
    return [channel(5), channel(3), channel(1)];
  }

  function gainsFor(tone, hue) {
    if (tone === "custom") return customGains(hue);
    return TONE_GAINS[tone] || TONE_GAINS.linen;
  }

  function gainsToRgb(gains) {
    // 加 1e-9 抵消浮点误差：0.1*255 这类 25.5 边界值按半数上进（对齐 Papiro 取色）。
    return [
      Math.round(gains[0] * 255 + 1e-9),
      Math.round(gains[1] * 255 + 1e-9),
      Math.round(gains[2] * 255 + 1e-9)
    ];
  }

  function rgbToHex(rgb) {
    return (
      "#" +
      rgb
        .map(function (c) {
          return Math.max(0, Math.min(255, c)).toString(16).padStart(2, "0");
        })
        .join("")
    );
  }

  function gainsToHex(gains) {
    return rgbToHex(gainsToRgb(gains));
  }

  function hexToRgb(hex) {
    if (typeof hex !== "string") return null;
    var m = /^#?([0-9a-f]{6})$/i.exec(hex.trim());
    if (!m) return null;
    var v = m[1];
    return [
      parseInt(v.slice(0, 2), 16),
      parseInt(v.slice(2, 4), 16),
      parseInt(v.slice(4, 6), 16)
    ];
  }

  function rgbEqual(a, b) {
    return a[0] === b[0] && a[1] === b[1] && a[2] === b[2];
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
    return {
      enabled: true,
      tint: gainsToHex(gainsFor(l.tone, l.hue)),
      intensity: clamp01(l.strength),
      grain: clamp01(l.grain),
      dim: Math.max(0, Math.min(0.85, l.dim)),
      grayscale: Boolean(l.grayscale) && l.tone !== "natural"
    };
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

  // 按宿主已存的 tint 反推色调：五个固定 gains 四舍五入 hex 精确比对；
  // 否则在 360 步色相里找平方误差最小的自定义色相，误差足够小时回填。
  function identifyTone(tint) {
    var rgb = hexToRgb(tint);
    if (!rgb) return null;
    var fixed = ["linen", "natural", "honey", "ember", "red"];
    for (var i = 0; i < fixed.length; i++) {
      if (rgbEqual(gainsToRgb(TONE_GAINS[fixed[i]]), rgb)) {
        return { tone: fixed[i], hue: look.hue };
      }
    }
    var bestHue = 0.4;
    var bestErr = Infinity;
    for (var s = 0; s < 360; s++) {
      var hue = s / 360;
      var g = gainsToRgb(customGains(hue));
      var err =
        Math.pow(g[0] - rgb[0], 2) +
        Math.pow(g[1] - rgb[1], 2) +
        Math.pow(g[2] - rgb[2], 2);
      if (err < bestErr) {
        bestErr = err;
        bestHue = hue;
      }
    }
    // 每通道约 10/255 以内视为命中自定义色相。
    if (bestErr <= 3 * 100) return { tone: "custom", hue: bestHue };
    return null;
  }

  function restoreFromInput(input) {
    if (!input || input.enabled === false) return;
    if (typeof input.intensity === "number") look.strength = clamp01(input.intensity);
    if (typeof input.grain === "number") look.grain = clamp01(input.grain);
    if (typeof input.dim === "number") {
      look.dim = Math.max(0, Math.min(0.85, input.dim));
    }
    var identified = identifyTone(input.tint);
    if (identified) {
      look.tone = identified.tone;
      if (look.tone === "custom") look.hue = identified.hue;
    }
    if (typeof input.grayscale === "boolean") {
      if (look.tone === "natural") {
        // Natural 存的是有效灰度 false（强制彩色），不能覆盖用户灰度偏好；
        // 复选框按偏好显示但禁用，切回彩色色调时恢复。
        look.grayscale = prefGrayscale;
      } else {
        look.grayscale = input.grayscale;
        prefGrayscale = input.grayscale;
      }
    }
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
      // 内部色调 id 是 custom，字典键沿用 Papiro 的 tone.color（「任意色 / Color」）
      label.textContent = t("tone." + (id === "custom" ? "color" : id));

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
