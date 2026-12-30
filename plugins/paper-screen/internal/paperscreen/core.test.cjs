"use strict";

// 运行：node --test plugins/paper-screen/internal/paperscreen/core.test.cjs
// 纯函数内核 core.js 不依赖 DOM / bridge，可直接在 Node 里验证。

const test = require("node:test");
const assert = require("node:assert/strict");
const core = require("./ui/core.js");

function assertClose(actual, expected, eps = 1e-9) {
  assert.ok(
    Math.abs(actual - expected) <= eps,
    `expected ${actual} ≈ ${expected} (eps ${eps})`
  );
}

test("customGains：hue 0.4 输出 Papiro 的 [0.1, 1, 0.46] → #1aff75", () => {
  const gains = core.customGains(0.4);
  assertClose(gains[0], 0.1);
  assertClose(gains[1], 1);
  assertClose(gains[2], 0.46);
  assert.deepEqual(core.gainsToRgb(gains), [26, 255, 117]);
  assert.equal(core.gainsToHex(gains), "#1aff75");
});

test("customGains：hue 0 三通道各自偏移得到 #ff1a1a，且与 hue 1 周期等价", () => {
  const zero = core.customGains(0);
  assertClose(zero[0], 1);
  assertClose(zero[1], 0.1);
  assertClose(zero[2], 0.1);
  assert.equal(core.gainsToHex(zero), "#ff1a1a");

  const one = core.customGains(1);
  assertClose(one[0], zero[0]);
  assertClose(one[1], zero[1]);
  assertClose(one[2], zero[2]);
});

test("gainsToRgb：25.5 浮点边界按半数上进（对齐 Papiro 取色）", () => {
  assert.deepEqual(core.gainsToRgb([0.1, 0.3, 1]), [26, 77, 255]);
});

test("固定色调 hex 与 Papiro 增益逐一对齐", () => {
  assert.equal(core.gainsToHex(core.gainsFor("linen", 0.4)), "#fff5e0");
  assert.equal(core.gainsToHex(core.gainsFor("natural", 0.4)), "#ffffff");
  assert.equal(core.gainsToHex(core.gainsFor("honey", 0.4)), "#ffcc85");
  assert.equal(core.gainsToHex(core.gainsFor("ember", 0.4)), "#ff9938");
  assert.equal(core.gainsToHex(core.gainsFor("red", 0.4)), "#ff1f05");
  // 未知色调回退亚麻。
  assert.equal(core.gainsToHex(core.gainsFor("mystery", 0.4)), "#fff5e0");
});

test("identifyTone：五个固定色精确命中并保留传入色相", () => {
  for (const tone of ["linen", "natural", "honey", "ember", "red"]) {
    const hex = core.gainsToHex(core.gainsFor(tone, 0.4));
    assert.deepEqual(core.identifyTone(hex, 0.7), { tone, hue: 0.7 });
  }
});

test("identifyTone：自定义色相反推（#1aff75 → custom hue 0.4）", () => {
  const hit = core.identifyTone("#1aff75", 0.1);
  assert.equal(hit.tone, "custom");
  assert.ok(Math.abs(hit.hue - 0.4) <= 1 / 360 + 1e-9, `hue=${hit.hue}`);
});

test("identifyTone：非法颜色 / 无法命中的颜色返回 null", () => {
  assert.equal(core.identifyTone("not-a-color", 0.4), null);
  assert.equal(core.identifyTone("#123456", 0.4), null);
  assert.equal(core.identifyTone(null, 0.4), null);
});

test("restoreFromInput：回填强度/纸纹/压暗（夹 0.85）、固定色与灰度", () => {
  const state = { look: core.clone(core.DEFAULT_LOOK), prefGrayscale: true };
  const next = core.restoreFromInput(
    {
      enabled: true,
      tint: "#ffcc85",
      intensity: 0.8,
      grain: 0.5,
      dim: 0.9,
      grayscale: false
    },
    state
  );
  assert.equal(next.look.tone, "honey");
  assert.equal(next.look.strength, 0.8);
  assert.equal(next.look.grain, 0.5);
  assert.equal(next.look.dim, 0.85);
  assert.equal(next.look.grayscale, false);
  assert.equal(next.prefGrayscale, false);
  // 原 state 不被修改（纯函数）。
  assert.equal(state.look.tone, "linen");
  assert.equal(state.look.dim, 0);
});

test("restoreFromInput：Natural 强制彩色时不覆盖用户灰度偏好", () => {
  const state = {
    look: { ...core.DEFAULT_LOOK, tone: "honey", grayscale: true },
    prefGrayscale: true
  };
  const natural = core.restoreFromInput(
    { enabled: true, tint: "#ffffff", intensity: 1, grain: 0.35, dim: 0, grayscale: false },
    state
  );
  assert.equal(natural.look.tone, "natural");
  // Natural 下框按偏好显示（勾选但禁用），偏好保留 true。
  assert.equal(natural.look.grayscale, true);
  assert.equal(natural.prefGrayscale, true);

  // 切回彩色色调并下发 grayscale:true → 恢复偏好。
  const restored = core.restoreFromInput(
    { enabled: true, tint: "#ffcc85", grayscale: true },
    natural
  );
  assert.equal(restored.look.tone, "honey");
  assert.equal(restored.look.grayscale, true);
  assert.equal(restored.prefGrayscale, true);
});

test("restoreFromInput：自定义色相回填与 disabled / 空入参忽略", () => {
  const state = { look: core.clone(core.DEFAULT_LOOK), prefGrayscale: true };
  const custom = core.restoreFromInput(
    { enabled: true, tint: "#1aff75", grayscale: true },
    state
  );
  assert.equal(custom.look.tone, "custom");
  assert.ok(Math.abs(custom.look.hue - 0.4) <= 1 / 360 + 1e-9);

  const disabled = core.restoreFromInput(
    { enabled: false, tint: "#1aff75", intensity: 0, grain: 0, dim: 0.5, grayscale: false },
    state
  );
  assert.deepEqual(disabled, { look: core.DEFAULT_LOOK, prefGrayscale: true });

  const empty = core.restoreFromInput(null, state);
  assert.deepEqual(empty, { look: core.DEFAULT_LOOK, prefGrayscale: true });
});

test("toHostInput：Natural 灰度永远 false，dim 夹 0.85，clamp01 处理强度/颗粒", () => {
  const natural = core.toHostInput({
    ...core.DEFAULT_LOOK,
    tone: "natural",
    grayscale: true,
    dim: 2
  });
  assert.deepEqual(natural, {
    enabled: true,
    tint: "#ffffff",
    intensity: 1,
    grain: 0.35,
    dim: 0.85,
    grayscale: false
  });

  const custom = core.toHostInput({
    ...core.DEFAULT_LOOK,
    tone: "custom",
    hue: 0.4,
    strength: 2,
    grain: -1,
    dim: -0.5,
    grayscale: false
  });
  assert.equal(custom.tint, "#1aff75");
  assert.equal(custom.intensity, 1);
  assert.equal(custom.grain, 0);
  assert.equal(custom.dim, 0);
  assert.equal(custom.grayscale, false);
});

test("字典：toneLabelKey 映射 custom→tone.color，中英键集合一致", () => {
  assert.equal(core.toneLabelKey("custom"), "tone.color");
  assert.equal(core.toneLabelKey("honey"), "tone.honey");
  for (const id of core.TONE_IDS) {
    const key = core.toneLabelKey(id);
    assert.ok(core.DICT.zh[key], `zh 缺 ${key}`);
    assert.ok(core.DICT.en[key], `en 缺 ${key}`);
  }
  const zhKeys = Object.keys(core.DICT.zh).sort();
  const enKeys = Object.keys(core.DICT.en).sort();
  assert.deepEqual(zhKeys, enKeys);
});