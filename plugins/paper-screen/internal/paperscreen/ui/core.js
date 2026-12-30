/* 纸感屏幕面板的纯函数内核（无 DOM / 无 bridge 依赖，可在浏览器与 Node 复用）。
 *
 * 复刻 Papiro（https://github.com/jpdominguez/papiro）Screen 面板的色调语义：
 * 固定色调的 RGB 增益、自定义色相的通道曲线、Natural 永远彩色、纸纹颗粒 / 压暗 / 灰度。
 * 浏览器里挂在 `window.PaperScreenCore`（app.js 使用）；Node 里 `require` 后直接单测。
 */
(function (root, factory) {
  if (typeof module === "object" && module.exports) {
    module.exports = factory();
  } else {
    root.PaperScreenCore = factory();
  }
})(typeof globalThis !== "undefined" ? globalThis : this, function () {
  "use strict";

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

  function clone(v) {
    return JSON.parse(JSON.stringify(v));
  }

  function clamp01(v) {
    if (typeof v !== "number" || isNaN(v)) return 0;
    return Math.max(0, Math.min(1, v));
  }

  // 内部色调 id 是 custom，字典键沿用 Papiro 的 tone.color（「任意色 / Color」）。
  function toneLabelKey(id) {
    return "tone." + (id === "custom" ? "color" : id);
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

  // 按宿主已存的 tint 反推色调：五个固定 gains 四舍五入 hex 精确比对；
  // 否则在 360 步色相里找平方误差最小的自定义色相，误差足够小时回填。
  function identifyTone(tint, fallbackHue) {
    var rgb = hexToRgb(tint);
    if (!rgb) return null;
    var fallback =
      typeof fallbackHue === "number" && !isNaN(fallbackHue)
        ? fallbackHue
        : DEFAULT_LOOK.hue;
    var fixed = ["linen", "natural", "honey", "ember", "red"];
    for (var i = 0; i < fixed.length; i++) {
      if (rgbEqual(gainsToRgb(TONE_GAINS[fixed[i]]), rgb)) {
        return { tone: fixed[i], hue: fallback };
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

  /**
   * 用宿主已存的效果入参回填 look（纯函数，返回新 state，不修改入参）。
   * state: { look, prefGrayscale }；缺省按 DEFAULT_LOOK。
   */
  function restoreFromInput(input, state) {
    var current = state || {};
    var nextLook = clone(current.look || DEFAULT_LOOK);
    var prefGrayscale =
      typeof current.prefGrayscale === "boolean"
        ? current.prefGrayscale
        : Boolean(nextLook.grayscale);
    if (!input || input.enabled === false) {
      return { look: nextLook, prefGrayscale: prefGrayscale };
    }
    if (typeof input.intensity === "number") nextLook.strength = clamp01(input.intensity);
    if (typeof input.grain === "number") nextLook.grain = clamp01(input.grain);
    if (typeof input.dim === "number") {
      nextLook.dim = Math.max(0, Math.min(0.85, input.dim));
    }
    var identified = identifyTone(input.tint, nextLook.hue);
    if (identified) {
      nextLook.tone = identified.tone;
      if (nextLook.tone === "custom") nextLook.hue = identified.hue;
    }
    if (typeof input.grayscale === "boolean") {
      if (nextLook.tone === "natural") {
        // Natural 存的是有效灰度 false（强制彩色），不能覆盖用户灰度偏好；
        // 复选框按偏好显示但禁用，切回彩色色调时恢复。
        nextLook.grayscale = prefGrayscale;
      } else {
        nextLook.grayscale = input.grayscale;
        prefGrayscale = input.grayscale;
      }
    }
    return { look: nextLook, prefGrayscale: prefGrayscale };
  }

  return {
    TONE_IDS: TONE_IDS,
    TONE_GAINS: TONE_GAINS,
    DEFAULT_LOOK: DEFAULT_LOOK,
    DICT: DICT,
    clone: clone,
    clamp01: clamp01,
    toneLabelKey: toneLabelKey,
    customGains: customGains,
    gainsFor: gainsFor,
    gainsToRgb: gainsToRgb,
    rgbToHex: rgbToHex,
    gainsToHex: gainsToHex,
    hexToRgb: hexToRgb,
    rgbEqual: rgbEqual,
    toHostInput: toHostInput,
    identifyTone: identifyTone,
    restoreFromInput: restoreFromInput
  };
});