/*
 * 知乎评论详情页插件（zhihucomments）。
 *
 * 跑在 `sandbox="allow-scripts"` 的 iframe 里，只能用 window.krss 这一层能力：
 *   - krss.net.get           宿主代抓（知乎接口需要代抓，沙箱自己不能联网）
 *   - krss.settings.get/set  读写插件设置（缓存知乎 Cookie）
 *   - krss.actions.invoke    调插件自己的 login.start/login.poll 动作（二维码与轮询状态）
 *
 * 知乎评论接口（/api/v4/comment_v5/...）要求带签名头：
 *   x-zse-93 = 101_3_3.0
 *   x-zse-96 = "2.0_" + encryptZseV4(md5(signSource), 210)
 *   signSource = "101_3_3.0+" + pathname + "+" + d_c0
 * 这里内联了 ZseSigner 的字节级实现（见下方 ZHIHU ZSE CRYPTO 段）。
 *
 * 铁律：动态内容一律 textContent，绝不拼 innerHTML（知乎正文含 HTML，先剥标签再解码实体）。
 */
(function () {
  "use strict";

  var krss = window.krss;

  var appEl = document.getElementById("app");
  var statusEl = document.getElementById("status");
  var sortEl = document.getElementById("sort");
  var listEl = document.getElementById("list");
  var footerEl = document.getElementById("footer");

  var DESKTOP_UA =
    "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 " +
    "(KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36";
  var ZSE93 = "101_3_3.0";
  var POLL_INTERVAL = 1500;
  var MAX_POLL_FAIL = 5;

  var state = {
    locale: "zh-CN",
    entryUrl: "",
    kind: "", // articles | answers | pins
    id: "",
    order: "score", // score=最热 / ts=最新
    cookie: "",
    dc0: "",
    next: "",
    isEnd: false,
    loading: false,
    total: 0,
    count: 0,
  };

  var loadEpoch = 0;
  var cookieInput = null;
  var replyCache = {};

  /* ------------------------------------------------------------------ */
  /* 基础 DOM 工具                                                       */
  /* ------------------------------------------------------------------ */

  function make(tag, className, text) {
    var el = document.createElement(tag);
    if (className) el.className = className;
    if (text !== undefined && text !== null) el.textContent = String(text);
    return el;
  }

  function clear(node) {
    if (!node) return;
    while (node.firstChild) node.removeChild(node.firstChild);
  }

  function setState(name) {
    if (appEl) appEl.setAttribute("data-state", name);
  }

  function setStatus(text) {
    if (statusEl) statusEl.textContent = text || "";
  }

  function makeLink(url, text) {
    var a = make("a", "zh-link", text);
    a.href = url || "#";
    a.target = "_blank";
    a.rel = "noopener noreferrer";
    return a;
  }

  var countFormatter = null;
  function formatCount(n) {
    var num = Number(n) || 0;
    if (num <= 0) return "0";
    try {
      if (!countFormatter) {
        countFormatter = new Intl.NumberFormat(state.locale || "zh-CN", {
          notation: "compact",
          maximumFractionDigits: 1,
        });
      }
      return countFormatter.format(num);
    } catch (e) {
      return num >= 10000 ? Math.round(num / 1000) / 10 + "万" : String(num);
    }
  }

  // 知乎 created_time 是「秒」级时间戳。
  function formatTime(seconds) {
    var ts = Number(seconds);
    if (!ts || ts <= 0) return "";
    var ms = ts < 1e12 ? ts * 1000 : ts;
    var diff = Date.now() - ms;
    if (diff < 0) diff = 0;
    var minute = 60000;
    var hour = 3600000;
    var day = 86400000;
    if (diff < hour) return Math.max(1, Math.floor(diff / minute)) + "分钟前";
    if (diff < day) return Math.floor(diff / hour) + "小时前";
    if (diff < day * 30) return Math.floor(diff / day) + "天前";
    var d = new Date(ms);
    var pad = function (v) {
      return v < 10 ? "0" + v : String(v);
    };
    return d.getFullYear() + "-" + pad(d.getMonth() + 1) + "-" + pad(d.getDate());
  }

  // 知乎正文是 HTML：先剥标签，再手动解实体，最终走 textContent。
  function htmlToText(html) {
    var s = html === undefined || html === null ? "" : String(html);
    s = s.replace(/<\s*br\s*\/?>/gi, "\n");
    s = s.replace(/<\/(p|div|li|h[1-6]|blockquote)>/gi, "\n");
    s = s.replace(/<[^>]*>/g, "");
    s = s
      .replace(/&nbsp;/g, " ")
      .replace(/&lt;/g, "<")
      .replace(/&gt;/g, ">")
      .replace(/&quot;/g, '"')
      .replace(/&#39;/g, "'")
      .replace(/&#x27;/gi, "'")
      .replace(/&amp;/g, "&");
    s = s.replace(/\n{3,}/g, "\n\n").replace(/^\s+|\s+$/g, "");
    return s;
  }

  /* ------------------------------------------------------------------ */
  /* Cookie 解析                                                         */
  /* ------------------------------------------------------------------ */

  function normalizeCookie(raw) {
    var s = raw === undefined || raw === null ? "" : String(raw);
    s = s.replace(/^\s*cookie\s*:/i, "");
    s = s.replace(/[\r\n]+/g, "; ");
    s = s.replace(/;\s*;+/g, ";");
    s = s.trim();
    s = s.replace(/;$/, "");
    return s.trim();
  }

  // 从 Cookie 串里取某个键的原始值（不剥引号）。
  // 关键：x-zse-96 签名所用的 d_c0 必须与 Cookie 头里实际发送的字节完全一致，
  // 否则服务端按收到的 cookie 复算签名对不上会被 403。所以这里保留原样。
  function extractCookie(cookie, name) {
    var parts = String(cookie || "").split(";");
    var lower = name.toLowerCase();
    for (var i = 0; i < parts.length; i += 1) {
      var p = parts[i].trim();
      if (!p) continue;
      var eq = p.indexOf("=");
      if (eq < 0) continue;
      var key = p.substring(0, eq).trim();
      if (key.toLowerCase() !== lower) continue;
      return p.substring(eq + 1).trim();
    }
    return "";
  }

  /* ------------------------------------------------------------------ */
  /* 知乎 x-zse-96 签名（ZseSigner 字节级实现）                          */
  /* ------------------------------------------------------------------ */
  // === ZHIHU ZSE CRYPTO BEGIN ===
  var ZK = [
    1170614578, 1024848638, 1413669199, 3951632832, 3528873006, 2921909214,
    4151847688, 3997739139, 1933479194, 3323781115, 3888513386, 460404854,
    3747539722, 2403641034, 2615871395, 2119585428, 2265697227, 2035090028,
    2773447226, 4289380121, 4217216195, 2200601443, 3051914490, 1579901135,
    1321810770, 456816404, 2903323407, 4065664991, 330002838, 3506006750,
    363569021, 2347096187,
  ];
  var ZB = [
    20, 223, 245, 7, 248, 2, 194, 209, 87, 6, 227, 253, 240, 128, 222, 91, 237,
    9, 125, 157, 230, 93, 252, 205, 90, 79, 144, 199, 159, 197, 186, 167, 39,
    37, 156, 198, 38, 42, 43, 168, 217, 153, 15, 103, 80, 189, 71, 191, 97, 84,
    247, 95, 36, 69, 14, 35, 12, 171, 28, 114, 178, 148, 86, 182, 32, 83, 158,
    109, 22, 255, 94, 238, 151, 85, 77, 124, 254, 18, 4, 26, 123, 176, 232,
    193, 131, 172, 143, 142, 150, 30, 10, 146, 162, 62, 224, 218, 196, 229, 1,
    192, 213, 27, 110, 56, 231, 180, 138, 107, 242, 187, 54, 120, 19, 44, 117,
    228, 215, 203, 53, 239, 251, 127, 81, 11, 133, 96, 204, 132, 41, 115, 73,
    55, 249, 147, 102, 48, 122, 145, 106, 118, 74, 190, 29, 16, 174, 5, 177,
    129, 63, 113, 99, 31, 161, 76, 246, 34, 211, 13, 60, 68, 207, 160, 65, 111,
    82, 165, 67, 169, 225, 57, 112, 244, 155, 51, 236, 200, 233, 58, 61, 47,
    100, 137, 185, 64, 17, 70, 234, 163, 219, 108, 170, 166, 59, 149, 52, 105,
    24, 212, 78, 173, 45, 0, 116, 226, 119, 136, 206, 135, 175, 195, 25, 92,
    121, 208, 126, 139, 3, 75, 141, 21, 130, 98, 241, 40, 154, 66, 184, 49,
    181, 46, 243, 88, 101, 183, 8, 23, 72, 188, 104, 179, 210, 134, 250, 201,
    164, 89, 216, 202, 220, 50, 221, 152, 140, 33, 235, 214,
  ];
  var ALPHABET = "6fpLRqJO8M/c3jnYxFkUVC4ZIG12SiH=5v0mXDazWBTsuw7QetbKdoPyAl+hN9rgE";
  var KEY16 = Array.from(new TextEncoder().encode("059053f7d15e01d7"));

  function rotl(x, n) {
    return (x << n) | (x >>> (32 - n)) | 0;
  }

  function gTransform(tt) {
    var te0 = (tt >>> 24) & 0xff;
    var te1 = (tt >>> 16) & 0xff;
    var te2 = (tt >>> 8) & 0xff;
    var te3 = tt & 0xff;
    var ti =
      ((ZB[te0] & 0xff) << 24) |
      ((ZB[te1] & 0xff) << 16) |
      ((ZB[te2] & 0xff) << 8) |
      (ZB[te3] & 0xff);
    return (ti ^ rotl(ti, 2) ^ rotl(ti, 10) ^ rotl(ti, 18) ^ rotl(ti, 24)) | 0;
  }

  function readU32BE(b, o) {
    return (
      ((b[o] & 0xff) << 24) |
      ((b[o + 1] & 0xff) << 16) |
      ((b[o + 2] & 0xff) << 8) |
      (b[o + 3] & 0xff)
    );
  }

  function rBlock(input) {
    var tr = new Int32Array(36);
    tr[0] = readU32BE(input, 0);
    tr[1] = readU32BE(input, 4);
    tr[2] = readU32BE(input, 8);
    tr[3] = readU32BE(input, 12);
    for (var i = 0; i < 32; i += 1) {
      var ta = gTransform((tr[i + 1] ^ tr[i + 2] ^ tr[i + 3] ^ (ZK[i] | 0)) | 0);
      tr[i + 4] = (tr[i] ^ ta) | 0;
    }
    var out = [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0];
    var w = function (v, o) {
      out[o] = (v >>> 24) & 0xff;
      out[o + 1] = (v >>> 16) & 0xff;
      out[o + 2] = (v >>> 8) & 0xff;
      out[o + 3] = v & 0xff;
    };
    w(tr[35], 0);
    w(tr[34], 4);
    w(tr[33], 8);
    w(tr[32], 12);
    return out;
  }

  function xBlocks(data, iv0) {
    var iv = iv0.slice();
    var out = [];
    for (var off = 0; off < data.length; off += 16) {
      var mixed = [];
      for (var i = 0; i < 16; i += 1) {
        mixed.push((data[off + i] ^ iv[i]) & 0xff);
      }
      iv = rBlock(mixed);
      out.push.apply(out, iv);
    }
    return out;
  }

  function customEncode(bytesIn) {
    var bytes = bytesIn.slice();
    while (bytes.length % 3 !== 0) bytes.push(0);
    var out = "";
    var idx = 0;
    var p = bytes.length - 1;
    while (p >= 0) {
      var v = 0;
      v |= (bytes[p] & 0xff) ^ ((58 >>> (8 * (idx % 4))) & 0xff);
      idx += 1;
      v |= ((bytes[p - 1] & 0xff) ^ ((58 >>> (8 * (idx % 4))) & 0xff)) << 8;
      idx += 1;
      v |= ((bytes[p - 2] & 0xff) ^ ((58 >>> (8 * (idx % 4))) & 0xff)) << 16;
      idx += 1;
      out +=
        ALPHABET[v & 63] +
        ALPHABET[(v >>> 6) & 63] +
        ALPHABET[(v >>> 12) & 63] +
        ALPHABET[(v >>> 18) & 63];
      p -= 3;
    }
    return out;
  }

  function encryptZseV4(input, seed) {
    var s = seed === undefined ? 210 : seed;
    var plain = [s & 0xff, 0];
    var inputBytes = Array.from(new TextEncoder().encode(input));
    for (var j = 0; j < inputBytes.length; j += 1) plain.push(inputBytes[j]);
    var pad = 16 - (plain.length % 16);
    for (var k = 0; k < pad; k += 1) plain.push(pad & 0xff);
    var first = [];
    for (var i = 0; i < 16; i += 1) {
      first.push((plain[i] ^ KEY16[i] ^ 42) & 0xff);
    }
    var c0 = rBlock(first);
    var cipher = c0.slice();
    if (plain.length > 16) {
      var rest = xBlocks(plain.slice(16), c0);
      cipher.push.apply(cipher, rest);
    }
    return customEncode(cipher);
  }

  // 标准 MD5，输出小写十六进制。
  function md5LowerHex(input) {
    var msg = Array.from(new TextEncoder().encode(input));
    var bitLen = msg.length * 8;
    var padLen = ((msg.length + 8) / 64 | 0) * 64 + 64;
    var p = new Array(padLen);
    for (var z = 0; z < padLen; z += 1) p[z] = 0;
    for (var m = 0; m < msg.length; m += 1) p[m] = msg[m];
    p[msg.length] = 0x80;
    for (var bi = 0; bi < 4; bi += 1) {
      p[padLen - 8 + bi] = (bitLen >>> (8 * bi)) & 0xff;
      p[padLen - 4 + bi] =
        Math.floor(bitLen / 0x100000000 / Math.pow(2, 8 * bi)) & 0xff;
    }
    var a0 = 0x67452301;
    var b0 = 0xefcdab89 | 0;
    var c0 = 0x98badcfe | 0;
    var d0 = 0x10325476;
    var S = [
      7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22, 5, 9, 14, 20,
      5, 9, 14, 20, 5, 9, 14, 20, 5, 9, 14, 20, 4, 11, 16, 23, 4, 11, 16, 23,
      4, 11, 16, 23, 4, 11, 16, 23, 6, 10, 15, 21, 6, 10, 15, 21, 6, 10, 15, 21,
      6, 10, 15, 21,
    ];
    var K = [];
    for (var ki = 0; ki < 64; ki += 1) {
      K[ki] = Math.floor(Math.abs(Math.sin(ki + 1)) * 4294967296) | 0;
    }
    var r2 = function (x, n) {
      return (x << n) | (x >>> (32 - n)) | 0;
    };
    for (var off = 0; off < p.length; off += 64) {
      var w = [];
      for (var wi = 0; wi < 16; wi += 1) {
        w[wi] =
          p[off + wi * 4] |
          (p[off + wi * 4 + 1] << 8) |
          (p[off + wi * 4 + 2] << 16) |
          (p[off + wi * 4 + 3] << 24);
      }
      var a = a0;
      var b = b0;
      var c = c0;
      var d = d0;
      for (var i = 0; i < 64; i += 1) {
        var f;
        var g;
        if (i < 16) {
          f = (b & c) | (~b & d);
          g = i;
        } else if (i < 32) {
          f = (d & b) | (~d & c);
          g = (5 * i + 1) % 16;
        } else if (i < 48) {
          f = b ^ c ^ d;
          g = (3 * i + 5) % 16;
        } else {
          f = c ^ (b | ~d);
          g = (7 * i) % 16;
        }
        var tmp = d;
        d = c;
        c = b;
        b = (b + r2((a + f + K[i] + w[g]) | 0, S[i])) | 0;
        a = tmp;
      }
      a0 = (a0 + a) | 0;
      b0 = (b0 + b) | 0;
      c0 = (c0 + c) | 0;
      d0 = (d0 + d) | 0;
    }
    var le = function (v) {
      var out = "";
      for (var q = 0; q < 4; q += 1) {
        var byte = (v >>> (8 * q)) & 0xff;
        out += ("0" + byte.toString(16)).slice(-2);
      }
      return out;
    };
    return le(a0) + le(b0) + le(c0) + le(d0);
  }
  // === ZHIHU ZSE CRYPTO END ===

  // pathname = "/" + 去掉 "//" 及其前、再去掉首个 host 段（含 query 的全路径）
  function zsePathname(fullUrl) {
    var s = String(fullUrl);
    var i = s.indexOf("//");
    var rest = i >= 0 ? s.substring(i + 2) : s;
    var parts = rest.split("/");
    parts = parts.slice(1); // 去掉 host
    return "/" + parts.join("/");
  }

  function createZse96Header(fullUrl, dc0) {
    var pathname = zsePathname(fullUrl);
    var signSource = ZSE93 + "+" + pathname + "+" + dc0;
    return "2.0_" + encryptZseV4(md5LowerHex(signSource), 210);
  }

  function commentHeaders(fullUrl) {
    return {
      Cookie: state.cookie,
      "x-zse-93": ZSE93,
      "x-zse-96": createZse96Header(fullUrl, state.dc0),
      "x-requested-with": "fetch",
      Referer: state.entryUrl || "https://www.zhihu.com/",
      "User-Agent": DESKTOP_UA,
    };
  }

  /* ------------------------------------------------------------------ */
  /* 接口地址                                                            */
  /* ------------------------------------------------------------------ */

  function rootUrl() {
    // 注意：v5 root_comment 若显式带 limit/offset 会返回空 data（接口按 paging.next 自行分页），
    // 只传 order_by 才能拿到首屏列表；翻页一律走响应里的 paging.next。
    return (
      "https://www.zhihu.com/api/v4/comment_v5/" +
      state.kind +
      "/" +
      encodeURIComponent(state.id) +
      "/root_comment?order_by=" +
      encodeURIComponent(state.order)
    );
  }

  function childUrl(commentId) {
    // 同上：child_comment 也不显式带 limit/offset，靠 paging.next 翻页。
    return (
      "https://www.zhihu.com/api/v4/comment_v5/comment/" +
      encodeURIComponent(commentId) +
      "/child_comment"
    );
  }

  function makeApiError(errObj) {
    var e = new Error((errObj && errObj.message) || "api error");
    e.code = errObj && errObj.code;
    return e;
  }

  /* ------------------------------------------------------------------ */
  /* 渲染：骨架 / 空 / 兜底                                              */
  /* ------------------------------------------------------------------ */

  function renderSkeleton() {
    clear(listEl);
    clear(footerEl);
    setStatus("评论加载中…");
    setState("loading");
    for (var i = 0; i < 5; i += 1) {
      var li = make("li", "zh-item zh-skeleton");
      li.appendChild(make("div", "zh-avatar zh-sk-block"));
      var body = make("div", "zh-body");
      body.appendChild(make("div", "zh-sk-line zh-sk-40"));
      body.appendChild(make("div", "zh-sk-line zh-sk-90"));
      body.appendChild(make("div", "zh-sk-line zh-sk-70"));
      li.appendChild(body);
      listEl.appendChild(li);
    }
  }

  function renderFallback(url, msg) {
    clear(listEl);
    clear(footerEl);
    setState("error");
    setStatus("暂时取不到评论");
    var wrap = make("div", "zh-fallback");
    wrap.appendChild(
      make(
        "span",
        null,
        (msg ? msg + " " : "") + "可以前往原站查看完整评论。",
      ),
    );
    wrap.appendChild(makeLink(url, "去原站查看"));
    listEl.appendChild(wrap);
  }

  function renderUnsupported() {
    clear(listEl);
    clear(footerEl);
    setState("error");
    setStatus("");
    var wrap = make("div", "zh-fallback");
    wrap.appendChild(make("span", null, "该页面暂不支持知乎评论。"));
    listEl.appendChild(wrap);
  }

  function renderEmpty() {
    setState("ready");
    listEl.appendChild(make("div", "zh-empty", "还没有评论，去原站抢个沙发吧。"));
  }

  /* ------------------------------------------------------------------ */
  /* 渲染：评论条目                                                      */
  /* ------------------------------------------------------------------ */

  function renderComment(c) {
    var li = make("li", "zh-item");
    var author = (c && c.author) || {};

    var avatar = make("img", "zh-avatar");
    avatar.alt = "";
    avatar.loading = "lazy";
    if (author.avatar_url) {
      avatar.src = String(author.avatar_url);
      avatar.onerror = function () {
        avatar.style.visibility = "hidden";
      };
    } else {
      avatar.className = "zh-avatar zh-avatar-empty";
    }
    li.appendChild(avatar);

    var body = make("div", "zh-body");

    var head = make("div", "zh-head");
    head.appendChild(make("span", "zh-name", author.name || "匿名用户"));
    var meta = make("span", "zh-meta");
    var t = formatTime(c && c.created_time);
    if (t) meta.appendChild(make("span", "zh-time", t));
    var like = Number(c && c.like_count) || 0;
    if (like > 0) meta.appendChild(make("span", "zh-like", "赞 " + formatCount(like)));
    head.appendChild(meta);
    body.appendChild(head);

    var content = make("div", "zh-content");
    content.textContent = htmlToText(c && c.content);
    body.appendChild(content);

    var replyCount = Number(
      c && (c.child_comment_count != null ? c.child_comment_count : c.reply_count),
    ) || 0;
    if (replyCount > 0) body.appendChild(buildReplySection(c, replyCount));

    li.appendChild(body);
    return li;
  }

  /* ------------------------------------------------------------------ */
  /* 楼中楼回复（可选）                                                  */
  /* ------------------------------------------------------------------ */

  function getReplyEntry(cid, count) {
    var e = replyCache[cid];
    if (!e) {
      e = {
        cid: cid,
        total: count || 0,
        next: "",
        end: false,
        loading: false,
        loaded: false,
        expanded: false,
        view: null,
      };
      replyCache[cid] = e;
    }
    return e;
  }

  function renderReply(c) {
    var wrap = make("div", "zh-reply");
    var author = (c && c.author) || {};

    var avatar = make("img", "zh-reply-avatar");
    avatar.alt = "";
    avatar.loading = "lazy";
    if (author.avatar_url) {
      avatar.src = String(author.avatar_url);
      avatar.onerror = function () {
        avatar.style.visibility = "hidden";
      };
    }
    wrap.appendChild(avatar);

    var body = make("div", "zh-reply-body");
    var head = make("div", "zh-reply-head");
    head.appendChild(make("span", "zh-reply-name", author.name || "匿名用户"));
    var meta = make("span", "zh-reply-meta");
    var t = formatTime(c && c.created_time);
    if (t) meta.appendChild(make("span", "zh-reply-time", t));
    var like = Number(c && c.like_count) || 0;
    if (like > 0) meta.appendChild(make("span", "zh-reply-like", "赞 " + formatCount(like)));
    head.appendChild(meta);
    body.appendChild(head);

    var content = make("div", "zh-reply-content");
    content.textContent = htmlToText(c && c.content);
    body.appendChild(content);

    wrap.appendChild(body);
    return wrap;
  }

  function buildReplySection(c, count) {
    var cid = String(c && c.id);
    var entry = getReplyEntry(cid, count);
    var section = make("div", "zh-replies-section");
    var box = make("div", "zh-replies");
    box.style.display = entry.expanded ? "" : "none";
    var toggle = make(
      "button",
      "zh-reply-toggle",
      entry.expanded
        ? "收起回复"
        : "查看回复 (" + formatCount(entry.total || count) + ")",
    );
    toggle.type = "button";
    section.appendChild(toggle);
    section.appendChild(box);
    entry.view = { toggle: toggle, box: box };

    toggle.addEventListener("click", function () {
      if (entry.expanded) {
        entry.expanded = false;
        box.style.display = "none";
        toggle.textContent = "查看回复 (" + formatCount(entry.total || count) + ")";
        return;
      }
      entry.expanded = true;
      box.style.display = "";
      toggle.textContent = "收起回复";
      if (!entry.loaded && !entry.loading) loadReplies(entry, box, false);
    });
    return section;
  }

  function loadReplies(entry, box, more) {
    if (entry.loading) return;
    entry.loading = true;
    var url = more && entry.next ? entry.next : childUrl(entry.cid);
    var oldMore = box.querySelector(".zh-reply-more");
    if (oldMore && oldMore.parentNode) oldMore.parentNode.removeChild(oldMore);
    if (!more) clear(box);

    krss.net
      .get(url, { headers: commentHeaders(url) })
      .then(function (res) {
        if (!res || res.status < 200 || res.status >= 300) {
          throw new Error("http " + (res && res.status));
        }
        var json;
        try {
          json = JSON.parse(res.body);
        } catch (e) {
          throw new Error("bad json");
        }
        if (json && json.error) throw makeApiError(json.error);
        var data = Array.isArray(json.data) ? json.data : [];
        var paging = json.paging || {};
        data.forEach(function (rc) {
          box.appendChild(renderReply(rc));
        });
        var total =
          paging.total != null
            ? paging.total
            : paging.totals != null
              ? paging.totals
              : null;
        if (typeof total === "number") entry.total = total;
        entry.next = paging.next ? String(paging.next) : "";
        entry.end = paging.is_end === true || !entry.next;
        entry.loaded = true;
        entry.loading = false;
        if (!more && data.length === 0) {
          box.appendChild(make("div", "zh-reply", "暂无回复"));
        }
        if (!entry.end) {
          var moreBtn = make("button", "zh-reply-more", "查看更多回复");
          moreBtn.type = "button";
          moreBtn.addEventListener("click", function () {
            loadReplies(entry, box, true);
          });
          box.appendChild(moreBtn);
        }
        if (entry.view) entry.view.toggle.textContent = "收起回复";
      })
      .catch(function (err) {
        entry.loading = false;
        var msg = err && err.message ? String(err.message) : "回复加载失败";
        box.appendChild(make("div", "zh-reply", "回复加载失败：" + msg));
      });
  }

  /* ------------------------------------------------------------------ */
  /* 首屏 / 分页 / 排序                                                  */
  /* ------------------------------------------------------------------ */

  function updateStatus() {
    setStatus(state.total > 0 ? "评论 · " + formatCount(state.total) : "评论");
  }

  function renderFooter(error) {
    clear(footerEl);
    if (state.count === 0) return;
    if (state.isEnd) {
      footerEl.appendChild(make("span", "zh-more-end", "没有更多评论了"));
      return;
    }
    if (error) {
      var retry = make("button", "zh-more-btn", "加载失败，点击重试");
      retry.type = "button";
      retry.addEventListener("click", function () {
        fetchComments(state.next, true);
      });
      footerEl.appendChild(retry);
      return;
    }
    var btn = make("button", "zh-more-btn", "加载更多");
    btn.type = "button";
    btn.addEventListener("click", function () {
      if (state.next) fetchComments(state.next, true);
    });
    footerEl.appendChild(btn);
  }

  function renderFooterLoading() {
    clear(footerEl);
    footerEl.appendChild(make("span", "zh-more-loading", "加载中…"));
  }

  function handleError(err, append) {
    var code = err && err.code;
    var msg = err && err.message ? String(err.message) : "加载失败";
    var auth =
      code === 40362 ||
      code === 100 ||
      code === 401 ||
      /40362|风控|未登录|登录|失效|401|unauthor/.test(msg);
    if (!append && state.count === 0) {
      if (auth) {
        renderLoginPanel("Cookie 失效或触发知乎风控，请重新登录或粘贴完整 Cookie。");
      } else {
        renderFallback(state.entryUrl, msg);
      }
      return;
    }
    setStatus(auth ? "Cookie 失效，无法加载更多" : "加载失败：" + msg);
    renderFooter(true);
  }

  function fetchComments(url, append) {
    if (state.loading) return;
    state.loading = true;
    var epoch = loadEpoch;
    if (append) renderFooterLoading();
    else renderSkeleton();

    krss.net
      .get(url, { headers: commentHeaders(url) })
      .then(function (res) {
        if (epoch !== loadEpoch) return;
        if (!res || res.status < 200 || res.status >= 300) {
          throw new Error("http " + (res && res.status));
        }
        var json;
        try {
          json = JSON.parse(res.body);
        } catch (e) {
          throw new Error("bad json");
        }
        if (json && json.error) throw makeApiError(json.error);

        var data = Array.isArray(json.data) ? json.data : [];
        var paging = json.paging || {};
        state.loading = false;
        if (!append) {
          clear(listEl);
          setState("ready");
          replyCache = {};
        }
        var frag = document.createDocumentFragment();
        data.forEach(function (c) {
          frag.appendChild(renderComment(c));
        });
        listEl.appendChild(frag);
        state.count += data.length;

        var total =
          paging.total != null
            ? paging.total
            : paging.totals != null
              ? paging.totals
              : json.total != null
                ? json.total
                : null;
        if (typeof total === "number") state.total = total;

        state.next = paging.next ? String(paging.next) : "";
        state.isEnd = paging.is_end === true || !state.next;

        if (state.count === 0) renderEmpty();
        updateStatus();
        renderFooter();
      })
      .catch(function (err) {
        if (epoch !== loadEpoch) return;
        state.loading = false;
        handleError(err, append);
      });
  }

  function startLoad() {
    if (!state.kind || !state.id) {
      renderUnsupported();
      return;
    }
    if (!state.cookie || !state.dc0) {
      var hint = "";
      if (state.cookie && !state.dc0) {
        hint = "当前保存的 Cookie 缺少 d_c0，无法签名请求，请重新粘贴完整 Cookie。";
      }
      renderLoginPanel(hint);
      return;
    }
    loadEpoch += 1;
    state.next = "";
    state.isEnd = false;
    state.loading = false;
    state.total = 0;
    state.count = 0;
    replyCache = {};
    renderSortBar();
    fetchComments(rootUrl(), false);
  }

  function renderSortBar() {
    if (!sortEl) return;
    clear(sortEl);
    var opts = [
      { v: "score", t: "最热" },
      { v: "ts", t: "最新" },
    ];
    opts.forEach(function (opt) {
      var active = state.order === opt.v ? " zh-sort-btn-active" : "";
      var b = make("button", "zh-sort-btn" + active, opt.t);
      b.type = "button";
      b.addEventListener("click", function () {
        if (state.order === opt.v) return;
        state.order = opt.v;
        startLoad();
      });
      sortEl.appendChild(b);
    });
  }

  /* ------------------------------------------------------------------ */
  /* 登录：扫码 / 粘贴 Cookie                                            */
  /* ------------------------------------------------------------------ */

  function setFeedback(el, text, isError) {
    if (!el) return;
    el.textContent = text || "";
    el.style.color = isError ? "var(--danger, #e5484d)" : "";
  }

  function persistCookie(raw, feedbackEl, reload) {
    var v = normalizeCookie(raw);
    var z = extractCookie(v, "z_c0");
    var d = extractCookie(v, "d_c0");
    if (!z || !d) {
      setFeedback(
        feedbackEl,
        "Cookie 需包含 z_c0 与 d_c0（请从已登录知乎的浏览器复制完整 Cookie）",
        true,
      );
      return;
    }
    state.cookie = v;
    state.dc0 = d;
    setFeedback(feedbackEl, "已保存，正在加载评论…", false);
    if (krss && (krss.credentials || krss.settings)) {
      try {
        if (krss.credentials) krss.credentials.set("zhihu", { cookie: v }).catch(function () {});
        else krss.settings.set("zhihu_cookie", v).catch(function () {});
      } catch (e) {
        /* 旧宿主不支持也不影响本次会话 */
      }
    }
    if (reload) startLoad();
  }

  function renderLoginPanel(hint) {
    clear(listEl);
    clear(footerEl);
    setState("login");
    setStatus("");

    var details = make("details", "zh-settings");
    details.open = true;
    details.appendChild(
      make("summary", "zh-settings-summary", "登录知乎（查看评论需要 Cookie）"),
    );
    var body = make("div", "zh-settings-body");
    body.appendChild(
      make(
        "p",
        "zh-settings-hint",
        hint ||
          "知乎评论接口需要登录 Cookie 才能读取。可以扫码登录，或手动粘贴含 z_c0、d_c0 的完整 Cookie。",
      ),
    );

    var input = make("textarea", "zh-settings-input");
    input.placeholder = "粘贴知乎 Cookie（需含 z_c0 与 d_c0）";
    input.rows = 3;
    if (state.cookie) input.value = state.cookie;
    cookieInput = input;
    body.appendChild(input);

    var actions = make("div", "zh-settings-actions");
    var qrBtn = make("button", "zh-settings-qr", "扫码登录");
    qrBtn.type = "button";
    var saveBtn = make("button", "zh-settings-save", "保存");
    saveBtn.type = "button";
    var fb = make("span", "zh-settings-feedback", "");
    actions.appendChild(qrBtn);
    actions.appendChild(saveBtn);
    actions.appendChild(fb);
    body.appendChild(actions);

    details.appendChild(body);
    listEl.appendChild(details);

    qrBtn.addEventListener("click", function () {
      openQrLogin(function (cookie) {
        var fbk = details.querySelector(".zh-settings-feedback");
        persistCookie(cookie, fbk, true);
      });
    });
    saveBtn.addEventListener("click", function () {
      persistCookie(input.value, fb, true);
    });
  }

  // 扫码登录：插件自己的 login.start/login.poll 动作负责联网（iframe 不能联网），插件只展示。
  // 触发风控时，用宿主内嵌代理 iframe 完成安全验证（不打开新标签页）；验证通过后自动续扫新二维码、成功后自动保存凭证。
  function openQrLogin(onSuccess) {
    if (!krss || !krss.actions || typeof krss.actions.invoke !== "function") {
      if (krss && typeof krss.toast === "function") {
        krss.toast("当前环境不支持扫码登录，请手动粘贴 Cookie");
      }
      return;
    }
    var overlay = make("div", "zh-qr-overlay");
    var modal = make("div", "zh-qr-modal");
    modal.appendChild(make("div", "zh-qr-title", "扫描二维码登录知乎"));
    var hint = make("p", "zh-qr-hint", "请用知乎 App 扫码，扫码后在手机上确认。");
    modal.appendChild(hint);
    var img = make("img", "zh-qr-img");
    img.alt = "登录二维码";
    modal.appendChild(img);
    var statusText = make("div", "zh-qr-status", "正在获取二维码…");
    modal.appendChild(statusText);

    // 内嵌安全验证区域（默认隐藏）
    var verifyWrap = make("div", "zh-verify-wrap");
    verifyWrap.hidden = true;
    var verifyBar = make("div", "zh-verify-bar");
    var verifyOriginLabel = make("span", "zh-verify-origin", "安全验证");
    var verifyDot = make("span", "zh-verify-dot", "");
    verifyBar.appendChild(verifyOriginLabel);
    verifyBar.appendChild(verifyDot);
    verifyWrap.appendChild(verifyBar);
    var verifyFrame = document.createElement("iframe");
    verifyFrame.className = "zh-verify-frame";
    verifyFrame.title = "安全验证";
    // 仅允许脚本/表单/弹窗，不给 allow-same-origin：验证页 origin 保持 opaque，不能碰宿主存储。
    verifyFrame.setAttribute("sandbox", "allow-scripts allow-forms allow-popups");
    verifyWrap.appendChild(verifyFrame);
    modal.appendChild(verifyWrap);

    var verifyStatusRow = make("div", "zh-verify-status");
    verifyStatusRow.hidden = true;
    var verifySpinner = make("span", "zh-verify-spinner", "");
    var verifyStatusText = make("span", "zh-verify-status-text", "");
    var verifyManualBtn = make("button", "zh-verify-resume", "我已完成验证，继续扫码");
    verifyManualBtn.type = "button";
    verifyStatusRow.appendChild(verifySpinner);
    verifyStatusRow.appendChild(verifyStatusText);
    verifyStatusRow.appendChild(verifyManualBtn);
    modal.appendChild(verifyStatusRow);
    var verifyHelp = make(
      "div",
      "zh-verify-help",
      "验证在弹窗内嵌页面完成；通过后原二维码会自动作废并刷新为新码，扫码成功后将自动保存凭证。",
    );
    verifyHelp.hidden = true;
    modal.appendChild(verifyHelp);

    var closeBtn = make("button", "zh-qr-close", "关闭");
    closeBtn.type = "button";
    modal.appendChild(closeBtn);
    overlay.appendChild(modal);
    document.body.appendChild(overlay);

    var stopped = false;
    var timer = null;
    var fails = 0;
    var pollSpec = null;
    var verifyState = null;
    var resuming = false;

    function cleanup() {
      stopped = true;
      if (timer) {
        clearTimeout(timer);
        timer = null;
      }
      window.removeEventListener("message", onVerifyMessage);
      if (overlay.parentNode) overlay.parentNode.removeChild(overlay);
    }

    function onVerifyMessage(event) {
      if (stopped || !verifyState) return;
      // 只认内嵌验证 iframe 自己发来的消息（opaque origin 的 event.origin 是 "null"）
      if (!verifyFrame.contentWindow || event.source !== verifyFrame.contentWindow) return;
      var data = event.data || {};
      if (data.type !== "krss-login-verified") return;
      if (!verifyState.token || !data.token || String(data.token) !== String(verifyState.token)) return;
      doResume();
    }
    window.addEventListener("message", onVerifyMessage);

    function schedule() {
      if (stopped || !pollSpec || verifyState) return;
      timer = setTimeout(pollTick, pollSpec.intervalMs || 1500);
    }

    function stopPolling() {
      if (timer) {
        clearTimeout(timer);
        timer = null;
      }
    }

    function setVerifyStatus(text, isError) {
      verifyStatusText.textContent = text || "";
      verifyStatusText.style.color = isError ? "var(--danger, #e5484d)" : "";
    }

    function beginVerify(verify) {
      stopPolling();
      img.hidden = true;
      modal.classList.add("zh-qr-modal-wide");
      verifyWrap.hidden = false;
      verifyStatusRow.hidden = false;
      verifyHelp.hidden = false;
      verifyState = { token: "", descriptor: verify };
      resuming = false;
      verifyManualBtn.disabled = true;
      var originText = "安全验证";
      try {
        if (verify.origin) originText = String(new URL(String(verify.origin)).host);
      } catch (e) {
        /* 非法 origin 只显示兜底文案 */
      }
      verifyOriginLabel.textContent = originText + " · 安全验证";
      hint.textContent = "请先完成安全验证。验证通过后会自动生成新的二维码，直接扫码即可登录，不需要刷新页面。";
      statusText.hidden = true;
      setVerifyStatus("正在加载安全验证…", false);
      if (!krss.loginVerify || typeof krss.loginVerify.createSession !== "function") {
        setVerifyStatus("当前版本不支持内嵌安全验证，请升级 Krss 后重试，或手动粘贴 Cookie。", true);
        return;
      }
      krss.loginVerify
        .createSession(verify)
        .then(function (session) {
          if (stopped || !verifyState) return;
          var url = session && session.url ? String(session.url) : "";
          if (!url) throw new Error("验证会话地址为空");
          verifyState.token = session.token ? String(session.token) : "";
          verifyFrame.src = url;
          verifyManualBtn.disabled = false;
          setVerifyStatus("等待完成验证…", false);
        })
        .catch(function (err) {
          if (stopped || !verifyState) return;
          setVerifyStatus(
            "安全验证页加载失败：" + (err && err.message ? err.message : "未知错误"),
            true,
          );
        });
    }

    function doResume() {
      if (stopped || !verifyState || resuming) return;
      resuming = true;
      verifyManualBtn.disabled = true;
      setVerifyStatus("正在确认验证结果并刷新二维码…", false);
      krss.loginVerify
        .resume(verifyState.token)
        .then(function (res) {
          if (stopped || !verifyState) return;
          var result = res && res.result ? res.result : res;
          var qr = (result && result.payload) || {};
          if (!qr.image) throw new Error("二维码获取失败");
          pollSpec = qr.poll || { actionId: "login.poll", params: {}, intervalMs: 1500 };
          verifyState = null;
          verifyWrapperReset();
          img.src = String(qr.image);
          statusText.hidden = false;
          statusText.textContent = "等待扫码…";
          fails = 0;
          resuming = false;
          schedule();
        })
        .catch(function (err) {
          if (stopped) return;
          resuming = false;
          verifyManualBtn.disabled = false;
          setVerifyStatus(
            "继续登录失败：" +
              (err && err.message ? err.message : "未知错误") +
              "。完成验证后可再次点击「我已完成验证，继续扫码」。",
            true,
          );
        });
    }

    function verifyWrapperReset() {
      modal.classList.remove("zh-qr-modal-wide");
      verifyWrap.hidden = true;
      verifyStatusRow.hidden = true;
      verifyHelp.hidden = true;
      verifyFrame.removeAttribute("src");
      img.hidden = false;
      hint.textContent = "请用知乎 App 扫码，扫码后在手机上确认。";
    }

    function pollTick() {
      if (stopped || !pollSpec || verifyState) return;
      krss.actions
        .invoke({ actionId: pollSpec.actionId || "login.poll", params: pollSpec.params || {} })
        .then(function (res) {
          if (stopped || verifyState) return;
          fails = 0;
          var payload = (res && res.payload) || {};
          var status = payload.status ? String(payload.status) : "";
          if (status === "success") {
            statusText.textContent = "登录成功，正在保存…";
            var creds = payload.credentials && payload.credentials.values ? payload.credentials.values : {};
            var cookie = creds.cookie || "";
            cleanup();
            onSuccess(cookie);
            return;
          }
          if (status === "expired") {
            statusText.textContent = "二维码已过期，请关闭后重试。";
            return;
          }
          if (status === "risk_control") {
            statusText.textContent =
              payload.message || "知乎风控拦截：当前网络环境需要安全验证。";
            if (payload.verify) {
              beginVerify(payload.verify);
              return;
            }
            statusText.textContent += " 当前版本不支持内嵌安全验证，请手动粘贴 Cookie 完成登录。";
            return;
          }
          if (status === "error") {
            statusText.textContent = payload.message || "扫码登录失败，请重试。";
            return;
          }
          if (status === "scanned") {
            statusText.textContent = "已扫码，请在手机上确认…";
          } else {
            statusText.textContent = "等待扫码…";
          }
          schedule();
        })
        .catch(function () {
          if (stopped) return;
          fails += 1;
          if (fails >= MAX_POLL_FAIL) {
            statusText.textContent = "网络异常，请关闭后重试。";
            return;
          }
          schedule();
        });
    }

    closeBtn.addEventListener("click", cleanup);
    verifyManualBtn.addEventListener("click", doResume);

    krss.actions
      .invoke({ actionId: "login.start" })
      .then(function (res) {
        if (stopped) return;
        var qr = (res && res.payload) || {};
        if (!qr.image) throw new Error("二维码获取失败");
        pollSpec = qr.poll || { actionId: "login.poll", params: {}, intervalMs: 1500 };
        img.src = String(qr.image);
        statusText.textContent = "等待扫码…";
        schedule();
      })
      .catch(function (err) {
        if (stopped) return;
        statusText.textContent =
          "二维码获取失败：" + (err && err.message ? err.message : "未知错误");
      });
  }

  /* ------------------------------------------------------------------ */
  /* 设置读取 / 主题                                                     */
  /* ------------------------------------------------------------------ */

  function loadSavedCookie() {
    if (!krss || (!krss.credentials && !krss.settings)) return Promise.resolve();
    var loading = krss.credentials
      ? krss.credentials.get("zhihu").then(function (values) {
          if (values && values.cookie) return values;
          return krss.settings ? krss.settings.get() : {};
        })
      : krss.settings.get();
    return loading
      .then(function (values) {
        var v = normalizeCookie(values && (values.cookie || values.zhihu_cookie));
        state.cookie = v;
        state.dc0 = v ? extractCookie(v, "d_c0") : "";
        if (cookieInput) cookieInput.value = v;
      })
      .catch(function () {});
  }

  function applyTheme(theme) {
    if (!theme || typeof theme !== "object") return;
    var root = document.documentElement;
    if (!root || !root.style) return;
    var map = {
      background: "--zh-bg",
      bg: "--zh-bg",
      foreground: "--zh-fg",
      fg: "--zh-fg",
      card: "--zh-card",
      surface: "--zh-surface",
      border: "--zh-border",
      primary: "--zh-primary",
      muted: "--zh-muted",
    };
    Object.keys(theme).forEach(function (k) {
      var val = theme[k];
      if (typeof val !== "string") return;
      if (k.indexOf("--") === 0) {
        root.style.setProperty(k, val);
        return;
      }
      if (map[k]) root.style.setProperty(map[k], val);
    });
  }

  /* ------------------------------------------------------------------ */
  /* 移动端触摸滚动兜底（iframe 内原生 touch 会被宿主吞掉）              */
  /* ------------------------------------------------------------------ */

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
      { passive: true },
    );

    root.addEventListener(
      "touchmove",
      function (e) {
        if (!tracking || e.touches.length !== 1) return;
        var y = e.touches[0].clientY;
        var dy = y - startY;
        if (!moved && Math.abs(dy) < 4) return;
        moved = true;
        if (!handled && root.scrollTop !== startTop) return;
        var now = Date.now();
        var dt = Math.max(1, now - lastT);
        velocity = (y - lastY) / dt;
        lastY = y;
        lastT = now;
        if (e.cancelable) {
          e.preventDefault();
          root.scrollTop = startTop - dy;
          handled = true;
        }
      },
      { passive: false },
    );

    function endTouch() {
      if (!tracking) return;
      tracking = false;
      if (!moved || !handled) return;
      var v = velocity * 16;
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

  /* ------------------------------------------------------------------ */
  /* 入口                                                               */
  /* ------------------------------------------------------------------ */

  function parseZhihuUrl(url) {
    if (!url) return null;
    var u;
    try {
      u = new URL(String(url));
    } catch (e) {
      return null;
    }
    var host = String(u.hostname || "").toLowerCase();
    var path = String(u.pathname || "");
    var m;
    if (host === "zhuanlan.zhihu.com") {
      m = path.match(/^\/p\/(\d+)/);
      if (m) return { kind: "articles", id: m[1] };
    }
    if (host === "www.zhihu.com" || host === "zhihu.com") {
      m = path.match(/^\/question\/\d+\/answer\/(\d+)/);
      if (m) return { kind: "answers", id: m[1] };
      m = path.match(/^\/pin\/(\d+)/);
      if (m) return { kind: "pins", id: m[1] };
      m = path.match(/^\/article\/(\d+)/);
      if (m) return { kind: "articles", id: m[1] };
    }
    return null;
  }

  function boot() {
    enableTouchScroll();
    if (!krss || typeof krss.net !== "object") {
      renderFallback("", "插件 SDK 未加载");
      return;
    }
    try {
      krss.ready();
    } catch (e) {
      /* 握手失败不影响渲染 */
    }
    // 宿主换肤/换语言只发 host:event(type=theme)，这里只重新上色，不重跑首屏。
    if (typeof krss.onEvent === "function") {
      krss.onEvent(function (event) {
        if (!event || event.type !== "theme") return;
        state.locale = event.locale || state.locale;
        applyTheme(event.theme);
      });
    }
    if (typeof krss.onInit === "function") {
      var initialized = false;
      krss.onInit(function (p) {
        p = p || {};
        // 宿主会因 onLoad + ready 各发一次 host:init；主题/语言变化另走 host:event。
        // 主题/语言每次都跟上，加载评论这类重活只做第一次。
        state.locale = p.locale || "zh-CN";
        applyTheme(p.theme);
        if (initialized) return;
        initialized = true;
        state.entryUrl = p.entry && p.entry.url ? String(p.entry.url) : "";
        var parsed = parseZhihuUrl(state.entryUrl);
        if (!parsed) {
          renderUnsupported();
          return;
        }
        state.kind = parsed.kind;
        state.id = parsed.id;
        loadSavedCookie().then(function () {
          startLoad();
        });
      });
    } else {
      renderFallback("", "插件 SDK 未加载");
    }
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", boot);
  } else {
    boot();
  }
})();
