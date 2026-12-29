/* OpenClash for fnOS — 管理界面（原生 JS，无构建依赖） */
(function () {
  'use strict';

  const BASE = typeof window.__OC_BASE__ === 'string' ? window.__OC_BASE__ : '';
  const $ = (sel, root) => (root || document).querySelector(sel);
  const $$ = (sel, root) => Array.from((root || document).querySelectorAll(sel));

  // ---------- 小工具 ----------

  function esc(value) {
    return String(value == null ? '' : value).replace(/[&<>"']/g, function (c) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
    });
  }

  // 问号说明图标：悬停 / 聚焦显示说明气泡，点击可固定显示、点击外部或 Esc 关闭
  function helpHTML(text, mark) {
    const tip = esc(text);
    return '<button type="button" class="help-tip" aria-label="说明：' + tip + '" data-help="' + tip + '">' + esc(mark || '?') + '</button>';
  }

  let helpTipBtn = null;

  function helpTipPopEl() {
    let el = document.getElementById('help-tip-pop');
    if (!el) {
      el = document.createElement('div');
      el.id = 'help-tip-pop';
      el.className = 'help-tip-pop';
      el.setAttribute('role', 'tooltip');
      document.body.appendChild(el);
    }
    return el;
  }

  function hideHelpTip() {
    helpTipBtn = null;
    const pop = document.getElementById('help-tip-pop');
    if (pop) pop.classList.remove('is-visible');
  }

  function closeHelpTips(except) {
    $$('.help-tip.is-open').forEach(function (el) {
      if (el !== except) el.classList.remove('is-open');
    });
    if (helpTipBtn && helpTipBtn !== except) hideHelpTip();
  }

  // 使用 fixed 浮层显示说明气泡，避免被滚动容器 / 卡片 overflow 裁剪
  function adjustHelpTip(btn) {
    if (!btn || !btn.isConnected) return;
    const text = btn.getAttribute('data-help') || '';
    if (!text) return;
    helpTipBtn = btn;
    const pop = helpTipPopEl();
    pop.textContent = text;
    pop.classList.add('is-visible');
    const vw = window.innerWidth || document.documentElement.clientWidth || 390;
    const vh = window.innerHeight || document.documentElement.clientHeight || 640;
    const margin = 10;
    const rect = btn.getBoundingClientRect();
    const pr = pop.getBoundingClientRect();
    let left = rect.left - 8;
    if (left + pr.width > vw - margin) left = vw - margin - pr.width;
    if (left < margin) left = margin;
    let top = rect.bottom + 8;
    if (top + pr.height > vh - margin) {
      const above = rect.top - 8 - pr.height;
      top = above >= margin ? above : Math.max(margin, vh - margin - pr.height);
    }
    pop.style.left = Math.round(left) + 'px';
    pop.style.top = Math.round(top) + 'px';
  }

  function profileDisplayName(name) {
    const text = String(name == null ? '' : name);
    return text.replace(/\.(ya?ml)$/i, '') || text;
  }

  function fmtBytes(n) {
    if (!Number.isFinite(n)) return '—';
    if (n < 1024) return n + ' B';
    const units = ['KB', 'MB', 'GB', 'TB'];
    let v = n;
    let i = -1;
    do { v /= 1024; i++; } while (v >= 1024 && i < units.length - 1);
    const fixed = v >= 100 ? 0 : v >= 10 ? 1 : 2;
    return v.toFixed(fixed) + ' ' + units[i];
  }

  function fmtTime(iso) {
    if (!iso) return '—';
    const d = new Date(iso);
    if (isNaN(d.getTime())) return '—';
    return d.toLocaleString('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false });
  }

  function fmtRelative(iso) {
    if (!iso) return '—';
    const d = new Date(iso);
    if (isNaN(d.getTime())) return '—';
    const sec = Math.floor((Date.now() - d.getTime()) / 1000);
    if (sec < 45) return '刚刚';
    if (sec < 3600) return Math.floor(sec / 60) + ' 分钟前';
    if (sec < 86400) return Math.floor(sec / 3600) + ' 小时前';
    if (sec < 86400 * 30) return Math.floor(sec / 86400) + ' 天前';
    return fmtTime(iso);
  }

  function fmtDuration(iso) {
    if (!iso) return '';
    const start = new Date(iso).getTime();
    if (isNaN(start)) return '';
    let sec = Math.max(0, Math.floor((Date.now() - start) / 1000));
    const d = Math.floor(sec / 86400); sec -= d * 86400;
    const h = Math.floor(sec / 3600); sec -= h * 3600;
    const m = Math.floor(sec / 60);
    if (d > 0) return d + ' 天 ' + h + ' 小时';
    if (h > 0) return h + ' 小时 ' + m + ' 分钟';
    if (m > 0) return m + ' 分钟';
    return '不到 1 分钟';
  }

  function fmtClock(ts) {
    const d = new Date(ts || Date.now());
    if (isNaN(d.getTime())) return '—';
    const p = function (n) { return String(n).padStart(2, '0'); };
    return p(d.getHours()) + ':' + p(d.getMinutes()) + ':' + p(d.getSeconds());
  }

  // 取“好看”的纵轴最大值（1 / 2 / 5 × 10^n）
  function trafficNiceMax(v) {
    if (!(v > 0)) return 1024;
    const exp = Math.floor(Math.log10(v));
    const base = Math.pow(10, exp);
    const n = v / base;
    const step = n <= 1 ? 1 : n <= 2 ? 2 : n <= 5 ? 5 : 10;
    return step * base;
  }

  // Catmull-Rom 转三次贝塞尔，生成平滑曲线路径
  function trafficSmoothPath(points) {
    if (!points || !points.length) return '';
    if (points.length === 1) return 'M' + points[0].x.toFixed(2) + ',' + points[0].y.toFixed(2);
    const clampY = function (y) { return Math.max(3, Math.min(35.6, y)); };
    let d = 'M' + points[0].x.toFixed(2) + ',' + points[0].y.toFixed(2);
    for (let i = 0; i < points.length - 1; i++) {
      const p0 = points[i - 1] || points[i];
      const p1 = points[i];
      const p2 = points[i + 1];
      const p3 = points[i + 2] || p2;
      const c1x = p1.x + (p2.x - p0.x) / 6;
      const c1y = clampY(p1.y + (p2.y - p0.y) / 6);
      const c2x = p2.x - (p3.x - p1.x) / 6;
      const c2y = clampY(p2.y - (p3.y - p1.y) / 6);
      d += ' C' + c1x.toFixed(2) + ',' + c1y.toFixed(2) + ' ' + c2x.toFixed(2) + ',' + c2y.toFixed(2) + ' ' + p2.x.toFixed(2) + ',' + p2.y.toFixed(2);
    }
    return d;
  }

  function fmtTimezone(tz) {
    const name = String(tz || '').trim();
    if (!name) return '';
    try {
      const parts = new Intl.DateTimeFormat('en-US', { timeZone: name, timeZoneName: 'shortOffset' }).formatToParts(new Date());
      const off = (parts.find(function (x) { return x.type === 'timeZoneName'; }) || {}).value || '';
      const m = off.match(/GMT([+-]\d+(?::\d+)?)?/);
      if (m) {
        if (!m[1] || m[1] === '+0' || m[1] === '-0' || m[1] === '+00:00' || m[1] === '-00:00') return name + ' · UTC';
        return name + ' · UTC' + m[1];
      }
    } catch (e) { /* 浏览器不支持短时区偏移时退化为仅显示时区名 */ }
    return name;
  }

  function fmtDateUnix(sec) {
    const n = Number(sec);
    if (!Number.isFinite(n) || n <= 0) return '';
    const d = new Date(n * 1000);
    if (isNaN(d.getTime())) return '';
    return d.toLocaleDateString('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit' });
  }

  function fmtNumber(n) {
    if (!Number.isFinite(n)) return '—';
    return n.toLocaleString('zh-CN');
  }

  function fmtPercent(v) {
    if (!Number.isFinite(v)) return '—';
    return (v * 100).toFixed(1) + '%';
  }

  const ACCESS_SERVICES = [
    { id: 'baidu', name: '百度搜索', icon: 'baidu', favicon: 'https://www.baidu.com/favicon.ico' },
    { id: '163', name: '网易云音乐', icon: 'netease', favicon: 'https://music.163.com/favicon.ico' },
    { id: 'github', name: 'GitHub', icon: 'github', favicon: 'https://github.com/favicon.ico' },
    { id: 'youtube', name: 'YouTube', icon: 'youtube', favicon: 'https://www.youtube.com/favicon.ico' }
  ];
  const UNLOCK_SERVICES = [
    { id: 'prime_video', name: 'Amazon Prime Video' },
    { id: 'bahamut', name: 'Bahamut Anime' },
    { id: 'bilibili', name: 'Bilibili' },
    { id: 'claude', name: 'Claude' },
    { id: 'dazn', name: 'DAZN' },
    { id: 'discovery', name: 'Discovery Plus' },
    { id: 'disney', name: 'Disney+' },
    { id: 'gemini', name: 'Gemini' },
    { id: 'google', name: 'Google' },
    { id: 'hbo_max', name: 'HBO Max' },
    { id: 'netflix', name: 'Netflix' },
    { id: 'openai', name: 'OpenAI' },
    { id: 'paramount', name: 'Paramount+' },
    { id: 'spotify', name: 'Spotify' },
    { id: 'steam', name: 'Steam' },
    { id: 'tvb', name: 'TVB Anywhere+' },
    { id: 'ytb', name: 'YouTube Premium' }
  ];
  const DEFAULT_UNLOCK_SERVICES = ['netflix', 'ytb', 'openai', 'claude'];
  const UI_THEME_OPTIONS = [
    { value: 'system', label: '跟随系统' },
    { value: 'light', label: '浅色' },
    { value: 'dark', label: '深色' }
  ];
  const EDITOR_THEME_OPTIONS = [
    { value: 'auto', label: '跟随界面主题' },
    { value: 'light', label: '浅色高亮' },
    { value: 'dark', label: '深色高亮' },
    { value: 'contrast', label: '高对比度高亮' }
  ];
  const EDITOR_SYNTAX_OPTIONS = [
    { value: 'auto', label: '跟随编辑器默认' },
    { value: 'github-dark', label: 'GitHub Dark' },
    { value: 'one-dark', label: 'One Dark' },
    { value: 'monokai', label: 'Monokai' },
    { value: 'dracula', label: 'Dracula' },
    { value: 'solarized-light', label: 'Solarized Light' }
  ];
  const MODE_LABELS = { rule: '规则分流', global: '全局代理', direct: '直连' };
  const LOG_LEVEL_NAMES = { debug: '调试', info: '信息', warning: '警告', error: '错误', silent: '静默' };
  const LOG_LEVEL_LABELS = { debug: '调试（debug）', info: '信息（info）', warning: '警告（warning）', error: '错误（error）', silent: '静默（silent）' };
  const DNS_MODE_LABELS = { '': '跟随配置文件', 'fake-ip': 'fake-ip', 'redir-host': 'redir-host' };
  const OVERVIEW_IP_REFRESH_MS = 5 * 60 * 1000;
  const TRAFFIC_RANGES = [1, 5, 10];

  // ---------- 图标 ----------

  const ICONS = {
    overview: '<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>',
    profiles: '<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6"/><path d="M8 13h8M8 17h5"/>',
    subscriptions: '<path d="M21 12a9 9 0 0 1-15.5 6.2L3 16"/><path d="M3 21v-5h5"/><path d="M3 12a9 9 0 0 1 15.5-6.2L21 8"/><path d="M21 3v5h-5"/>',
    panel: '<rect x="3" y="3" width="18" height="18" rx="2"/><path d="M3 9h18"/><path d="M9 21V9"/>',
    logs: '<path d="m4 17 6-6-6-6"/><path d="M12 19h8"/>',
    settings: '<path d="M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3"/><path d="M1 14h6M9 8h6M17 16h6"/>',
    play: '<path d="m6 4 14 8-14 8z" fill="currentColor" stroke="none"/>',
    pause: '<rect x="6" y="4" width="4" height="16" rx="1" fill="currentColor" stroke="none"/><rect x="14" y="4" width="4" height="16" rx="1" fill="currentColor" stroke="none"/>',
    stop: '<rect x="5" y="5" width="14" height="14" rx="2" fill="currentColor" stroke="none"/>',
    restart: '<path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/>',
    copy: '<rect x="9" y="9" width="12" height="12" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>',
    plus: '<path d="M12 5v14M5 12h14"/>',
    upload: '<path d="M12 16V4"/><path d="m6 9 6-6 6 6"/><path d="M4 20h16"/>',
    edit: '<path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4z"/>',
    trash: '<path d="M3 6h18"/><path d="M8 6V4h8v2"/><path d="M19 6l-1 14H6L5 6"/><path d="M10 11v5M14 11v5"/>',
    download: '<path d="M12 4v12"/><path d="m6 11 6 6 6-6"/><path d="M4 20h16"/>',
    back: '<path d="M19 12H5"/><path d="m11 18-6-6 6-6"/>',
    external: '<path d="M14 3h7v7"/><path d="M10 14 21 3"/><path d="M21 14v5a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5"/>',
    x: '<path d="M18 6 6 18M6 6l12 12"/>',
    refresh: '<path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/>',
    chevron: '<path d="m6 9 6 6 6-6"/>',
    locate: '<circle cx="12" cy="12" r="7"/><circle cx="12" cy="12" r="2.4" fill="currentColor" stroke="none"/><path d="M12 2v3M12 19v3M2 12h3M19 12h3"/>',
    sort: '<path d="M4 6h11M4 12h8M4 18h5"/><path d="m17 5 3 3-3 3M20 8v11"/>',
    arrowDown: '<path d="M12 5v14"/><path d="m6 13 6 6 6-6"/>',
    arrowUp: '<path d="M12 19V5"/><path d="m6 11 6-6 6 6"/>',
    arrowRight: '<path d="M5 12h14"/><path d="m13 6 6 6-6 6"/>',
    check: '<path d="m5 12 4 4L19 6"/>',
    cpu: '<rect x="6" y="6" width="12" height="12" rx="2"/><rect x="10" y="10" width="4" height="4" rx="1"/><path d="M9 2v4M15 2v4M9 18v4M15 18v4M2 9h4M2 15h4M18 9h4M18 15h4"/>',
    traffic: '<path d="M7 4v16M7 20l-3-3M7 20l3-3"/><path d="M17 20V4M17 4l-3 3M17 4l3 3"/>',
    proxy: '<circle cx="12" cy="5" r="2.5"/><circle cx="5" cy="19" r="2.5"/><circle cx="19" cy="19" r="2.5"/><path d="M12 7.5v3.2M10.2 12.4 6.4 16.8M13.8 12.4l3.8 4.4"/>',
    rules: '<path d="M8 6h13M8 12h13M8 18h13"/><circle cx="3.5" cy="6" r="1" fill="currentColor" stroke="none"/><circle cx="3.5" cy="12" r="1" fill="currentColor" stroke="none"/><circle cx="3.5" cy="18" r="1" fill="currentColor" stroke="none"/>',
    connections: '<path d="M10 13a5 5 0 0 0 7.5.5l3-3a5 5 0 0 0-7-7l-1.7 1.7"/><path d="M14 11a5 5 0 0 0-7.5-.5l-3 3a5 5 0 0 0 7 7l1.7-1.7"/>',
    activity: '<path d="M22 12h-4l-3 9L9 3l-3 9H2"/>',
    shield: '<path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/>',
    alert: '<path d="M12 9v4"/><path d="M12 17h.01"/><path d="M10.3 3.9 2.4 18a2 2 0 0 0 1.7 3h15.8a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z"/>',
    collapse: '<path d="m17 11-5-5-5 5"/><path d="m7 13 5 5 5-5"/>',
    expand: '<path d="m7 15 5 5 5-5"/><path d="m17 9-5-5-5 5"/>',
    wrap: '<path d="M3 6h18"/><path d="M3 12h14a3 3 0 1 1 0 6h-4"/><path d="m15 16-2 2 2 2"/><path d="M3 18h6"/>',
    clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
    bug: '<path d="M8 2l1.88 1.88"/><path d="M14.12 3.88 16 2"/><path d="M9 7.13v-1a3.003 3.003 0 1 1 6 0v1"/><path d="M12 20c-3.3 0-6-2.7-6-6v-3a4 4 0 0 1 4-4h4a4 4 0 0 1 4 4v3c0 3.3-2.7 6-6 6"/><path d="M12 20v-9"/><path d="M6.53 9C4.6 8.8 3 7.1 3 5"/><path d="M6 13H2"/><path d="M3 21c0-2.1 1.7-3.9 3.8-4"/><path d="M20.97 5c0 2.1-1.6 3.8-3.5 4"/><path d="M22 13h-4"/><path d="M17.2 17c2.1.1 3.8 1.9 3.8 4"/>',
    cloudUp: '<path d="M12 13v8"/><path d="m8 17 4-4 4 4"/><path d="M4 14.899A7 7 0 1 1 15.71 8h1.79a4.5 4.5 0 0 1 2.5 8.242"/>',
    cloudDown: '<path d="M12 13v8l-4-4"/><path d="m12 21 4-4"/><path d="M4 14.899A7 7 0 1 1 15.71 8h1.79a4.5 4.5 0 0 1 2.5 8.242"/>',
    baidu: '<circle cx="7" cy="9.5" r="2"/><circle cx="12" cy="5.5" r="2"/><circle cx="17" cy="9.5" r="2"/><circle cx="4.8" cy="14.5" r="1.6"/><path d="M12 11.5c-3.1 0-5.6 2.2-5.6 5 0 1.8 1.5 3 3.4 3h4.4c1.9 0 3.4-1.2 3.4-3 0-2.8-2.5-5-5.6-5z"/>',
    netease: '<circle cx="12" cy="12" r="9"/><path d="M14.5 15.5V8l4-1v7"/><circle cx="12.6" cy="15.5" r="2"/>',
    github: '<path d="M9 19c-4.5 1.4-4.5-2.2-6.3-2.7M15 22v-3.6a3.1 3.1 0 0 0-.9-2.4c3-.4 6.1-1.5 6.1-6.6a5.1 5.1 0 0 0-1.4-3.6 4.7 4.7 0 0 0-.1-3.6s-1.1-.4-3.6 1.4a12.4 12.4 0 0 0-6.4 0C6.2 1.8 5.1 2.2 5.1 2.2a4.7 4.7 0 0 0-.1 3.6A5.1 5.1 0 0 0 3.6 9.4c0 5.1 3.1 6.2 6.1 6.6a3.1 3.1 0 0 0-.9 2.4V22"/>',
    youtube: '<rect x="2.5" y="5.5" width="19" height="13" rx="4"/><path d="m10 9.5 5 2.5-5 2.5z" fill="currentColor" stroke="none"/>',
    router: '<rect x="3" y="13" width="18" height="7" rx="1.6"/><path d="M7 16.5h4M16 16.5h.01"/><path d="M7 13V4M17 13V4"/>',
    globeCheck: '<path d="M20.9 12.99a9 9 0 1 0-9.46 7.995"/><path d="M3.6 9h16.8M3.6 15h13.9"/><path d="M11.5 3a17 17 0 0 0 0 18M12.5 3a17 17 0 0 1 2.3 12"/><path d="m15 19 2 2 4-4"/>',
    sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41"/>',
    moon: '<path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/>',
    themeAuto: '<circle cx="12" cy="12" r="9"/><path d="M12 3a9 9 0 0 1 0 18z" fill="currentColor" stroke="none"/>',
    sidebarCollapse: '<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M9 4v16"/><path d="m15 9-3 3 3 3"/>',
    sidebarExpand: '<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M9 4v16"/><path d="m13 9 3 3-3 3"/>',
    dns: '<circle cx="12" cy="12" r="9"/><path d="M3 12h18"/><path d="M12 3a15 15 0 0 1 0 18"/><path d="M12 3a15 15 0 0 0 0 18"/>',
    tproxy: '<path d="M12 3 4 6v6c0 5 3.4 8 8 9 4.6-1 8-4 8-9V6z"/><path d="M8.5 12h7"/><path d="m13 9 3 3-3 3"/>'
  };

  function icon(name, cls) {
    return '<svg class="ico ' + (cls || '') + '" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' + (ICONS[name] || '') + '</svg>';
  }

  const BRAND_SVG = '<svg viewBox="0 0 64 64" aria-hidden="true"><g fill="none" stroke="currentColor" stroke-width="5.5" stroke-linecap="round"><path d="M15 32h9"/><path d="M24 32c7 0 9-11 18-11h5"/><path d="M24 32c7 0 9 11 18 11h5"/><path d="M24 32h23"/></g><g fill="currentColor"><circle cx="15" cy="32" r="5"/><circle cx="49" cy="21" r="4"/><circle cx="49" cy="32" r="4"/><circle cx="49" cy="43" r="4"/></g></svg>';

  // ---------- 路由与状态 ----------

  const NAV = [
    { id: 'overview', label: '概览', icon: 'overview' },
    { id: 'proxies', label: '代理', icon: 'proxy' },
    { id: 'subscriptions', label: '订阅', icon: 'subscriptions' },
    { id: 'connections', label: '连接', icon: 'connections' },
    { id: 'rules', label: '规则', icon: 'rules' },
    { id: 'logs', label: '日志', icon: 'logs' },
    { id: 'settings', label: '设置', icon: 'settings' }
  ];
  const PAGE_TITLES = { overview: '概览', proxies: '代理', rules: '规则', connections: '连接', 'profile-edit': '编辑配置', subscriptions: '订阅', overwrite: '覆写', logs: '日志', settings: '设置' };

  const state = {
    status: null,
    statusError: '',
    lastStatusError: '',
    settings: null,
    profiles: [],
    profilesDir: '',
    subscriptions: [],
    editing: null,
    modalEditor: null,
    modalEditorDisposables: [],
    overviewExtra: null,
    overviewStatsLoading: false,
    overviewSig: '',
    busy: {}
  };

  function parseRoute() {
    const raw = (location.hash || '#/overview').replace(/^#\/?/, '');
    const parts = raw.split('/');
    const page = parts[0] || 'overview';
    if ((page === 'profiles' || page === 'subscriptions') && parts[1] === 'edit' && parts[2]) {
      let name = parts.slice(2).join('/');
      try { name = decodeURIComponent(name); } catch (e) { /* 保留原始值 */ }
      return { page: 'profile-edit', base: 'subscriptions', name: name };
    }
    if (page === 'profiles') {
      return { page: 'subscriptions', base: 'subscriptions' };
    }
    if (page === 'overwrite') {
      return { page: 'settings', base: 'settings', tab: 'overwrite' };
    }
    if (page === 'panel' || page === 'proxies' || page === 'rules' || page === 'connections') {
      let tab = (page === 'panel') ? ((parts[1] === 'rules' || parts[1] === 'connections') ? parts[1] : 'proxies') : page;
      if (tab !== 'rules' && tab !== 'connections') tab = 'proxies';
      const base = tab === 'rules' ? 'rules' : tab === 'connections' ? 'connections' : 'proxies';
      return { page: 'panel', base: base, tab: tab };
    }
    if (PAGE_TITLES[page] && page !== 'profile-edit') {
      return { page: page, base: page };
    }
    return { page: 'overview', base: 'overview' };
  }

  let route = parseRoute();

  // ---------- API ----------

  async function api(path, options) {
    const opts = options || {};
    const init = { method: opts.method || 'GET', headers: { Accept: 'application/json' } };
    if (opts.body !== undefined) {
      init.headers['Content-Type'] = 'application/json';
      init.body = JSON.stringify(opts.body);
    }
    let res;
    try {
      res = await fetch(BASE + path, init);
    } catch (err) {
      throw new Error('无法连接 OpenClash 服务，请确认应用正在运行');
    }
    let data = null;
    const text = await res.text();
    if (text) {
      try { data = JSON.parse(text); } catch (err) { data = null; }
    }
    if (!res.ok) {
      let msg;
      if (res.status === 403) msg = (data && data.error) || '需要管理员权限';
      else if (res.status === 404 && !data) msg = '请求的内容不存在';
      else msg = (data && data.error) || (data && data.message) || ('请求失败（HTTP ' + res.status + '）');
      const err = new Error(msg);
      err.status = res.status;
      throw err;
    }
    return data;
  }

  // ---------- Toast ----------

  function toast(message, type, duration) {
    const box = $('#toasts');
    if (!box) return;
    const kind = type || 'info';
    const el = document.createElement('div');
    el.className = 'toast ' + kind;
    el.setAttribute('role', kind === 'error' ? 'alert' : 'status');
    const body = document.createElement('div');
    body.className = 'toast-body';
    body.textContent = message;
    const close = document.createElement('button');
    close.type = 'button';
    close.className = 'icon-btn';
    close.setAttribute('aria-label', '关闭提示');
    close.innerHTML = icon('x', 'sm');
    close.addEventListener('click', function () { dismissToast(el); });
    el.appendChild(body);
    el.appendChild(close);
    box.appendChild(el);
    requestAnimationFrame(function () { el.classList.add('show'); });
    const ttl = duration || (kind === 'error' ? 8000 : kind === 'warn' ? 7000 : 3500);
    setTimeout(function () { dismissToast(el); }, ttl);
  }

  function dismissToast(el) {
    if (!el || !el.parentNode || el.classList.contains('leaving')) return;
    el.classList.add('leaving');
    const remove = function () { if (el.parentNode) el.remove(); };
    el.addEventListener('transitionend', remove, { once: true });
    setTimeout(remove, 260);
  }

  function showWarnings(warnings) {
    if (!Array.isArray(warnings)) return;
    warnings.forEach(function (w) { toast(String(w), 'warn', 9000); });
  }

  async function copyText(text) {
    let ok = false;
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(text);
        ok = true;
      }
    } catch (err) { ok = false; }
    if (!ok) {
      try {
        const ta = document.createElement('textarea');
        ta.value = text;
        ta.setAttribute('readonly', '');
        ta.style.position = 'fixed';
        ta.style.left = '-9999px';
        document.body.appendChild(ta);
        ta.select();
        ok = document.execCommand('copy');
        ta.remove();
      } catch (err) { ok = false; }
    }
    toast(ok ? '已复制：' + text : '复制失败，请手动选择文本复制', ok ? 'ok' : 'error', 2600);
  }

  function saveTextFile(filename, text, mime) {
    const blob = new Blob([text], { type: mime || 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = filename;
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(function () { URL.revokeObjectURL(url); }, 1000);
  }

  function hostAddress() {
    const h = location.hostname || '127.0.0.1';
    return h;
  }

  // ---------- 对话框 ----------

  let dialogState = null;

  function openDialog(opts) {
    const dlg = $('#modal');
    if (!dlg) return;
    closeOcSelect();
    dialogState = opts;
    dlg.className = 'modal' + (opts.wide ? ' wide' : '') + (opts.xl ? ' xl' : '');
    dlg.innerHTML =
      '<form id="modal-form" class="modal-form" novalidate>' +
        '<div class="modal-head"><h2>' + esc(opts.title || '') + '</h2>' + (opts.sub ? '<p class="modal-sub">' + opts.sub + '</p>' : '') + '</div>' +
        '<div class="modal-body">' + (opts.body || '') + '<div class="dialog-error" id="dialog-error" role="alert"></div></div>' +
        '<div class="modal-foot">' +
          (opts.extraFoot || '') +
          '<button type="button" class="btn" data-action="dialog-close">' + esc(opts.cancelText || '取消') + '</button>' +
          (opts.hideConfirm ? '' : '<button type="submit" class="btn ' + (opts.danger ? 'danger' : 'primary') + '" id="dialog-confirm">' + esc(opts.confirmText || '确定') + '</button>') +
        '</div>' +
      '</form>';
    if (typeof dlg.showModal === 'function') {
      if (!dlg.open) dlg.showModal();
    } else {
      dlg.setAttribute('open', '');
    }
    if (typeof opts.onOpen === 'function') opts.onOpen(dlg);
  }

  function closeDialog() {
    closeOcSelect();
    disposeModalEditor();
    const dlg = $('#modal');
    if (dlg && dlg.open && typeof dlg.close === 'function') dlg.close();
    dialogState = null;
  }

  async function runDialogConfirm() {
    if (!dialogState || typeof dialogState.onConfirm !== 'function') return;
    const btn = $('#dialog-confirm');
    if (btn && btn.disabled) return;
    const errEl = $('#dialog-error');
    if (errEl) errEl.textContent = '';
    const original = btn ? btn.textContent : '';
    if (btn) {
      btn.disabled = true;
      btn.textContent = dialogState.busyText || '处理中…';
    }
    try {
      const result = await dialogState.onConfirm();
      if (result !== false) closeDialog();
    } catch (err) {
      if (errEl) errEl.textContent = (err && err.message) ? err.message : String(err);
    } finally {
      if (btn && document.body.contains(btn)) {
        btn.disabled = false;
        btn.textContent = original;
      }
    }
  }

  function confirmDialog(opts) {
    openDialog({
      title: opts.title,
      body: '<p style="margin:0;font-size:.9rem;color:var(--ink-2);line-height:1.65">' + opts.message + '</p>',
      confirmText: opts.confirmText || '确定',
      cancelText: opts.cancelText || '取消',
      danger: !!opts.danger,
      busyText: opts.busyText,
      onConfirm: opts.onConfirm
    });
  }

  // ---------- 通用自定义下拉（模态表单复用，与概览下拉一致的视觉与交互） ----------

  let ocSelectOpen = null;

  function closeOcSelect() {
    if (!ocSelectOpen) return;
    const o = ocSelectOpen;
    ocSelectOpen = null;
    if (o.onClose) window.removeEventListener('resize', o.onClose);
    if (o.onScroll) window.removeEventListener('scroll', o.onScroll, true);
    if (o.menu && o.menu.parentNode) o.menu.parentNode.removeChild(o.menu);
    if (o.wrap) o.wrap.classList.remove('open');
    if (o.trigger) o.trigger.setAttribute('aria-expanded', 'false');
  }

  function ocSelectHTML(id, value, options, ariaLabelledby, ariaLabel) {
    const opt = options.find(function (o) { return o.value === value; }) || options[0] || { value: '', label: '' };
    const aria = ariaLabelledby ? ' aria-labelledby="' + esc(ariaLabelledby) + '"' : (ariaLabel ? ' aria-label="' + esc(ariaLabel) + '"' : '');
    return '<div class="oc-select oc-select-form" id="' + esc(id) + '" data-oc-value="' + esc(opt.value) + '">' +
      '<button type="button" class="oc-select-trigger" data-oc-trigger aria-haspopup="listbox" aria-expanded="false"' + aria + '>' +
        '<span class="oc-select-value">' + esc(opt.label) + '</span>' +
        '<span class="oc-select-chevron">' + icon('chevron', 'sm') + '</span>' +
      '</button>' +
    '</div>';
  }

  function initOcSelect(dlg, id, options, onChange) {
    const wrap = $('#' + id, dlg);
    if (!wrap) return null;
    const trigger = wrap.querySelector('[data-oc-trigger]');
    const valueEl = wrap.querySelector('.oc-select-value');
    let opts = options || [];
    let value = wrap.dataset.ocValue || (opts[0] && opts[0].value) || '';
    const syncLabel = function () {
      const opt = opts.find(function (o) { return o.value === value; }) || opts[0];
      if (opt) {
        value = opt.value;
        valueEl.textContent = opt.label;
        wrap.dataset.ocValue = value;
      }
    };
    wrap._ocSetValue = function (next) {
      if (!opts.some(function (o) { return o.value === next; })) return;
      value = next;
      syncLabel();
    };
    const openMenu = function () {
      closeOcSelect();
      const host = wrap.closest('dialog') || document.body;
      const menu = document.createElement('div');
      menu.className = 'oc-select-menu oc-select-fixed';
      menu.setAttribute('role', 'listbox');
      menu.innerHTML = opts.map(function (o) {
        const sel = o.value === value;
        return '<button type="button" class="oc-select-option' + (sel ? ' selected' : '') + '" role="option" aria-selected="' + (sel ? 'true' : 'false') + '" data-value="' + esc(o.value) + '">' +
          '<span class="oc-option-label">' + esc(o.label) + '</span>' +
          '<span class="oc-option-check">' + icon('check', 'sm') + '</span>' +
        '</button>';
      }).join('');
      host.appendChild(menu);
      const r = trigger.getBoundingClientRect();
      const margin = 8;
      const width = Math.min(Math.max(r.width, 200), window.innerWidth - margin * 2);
      menu.style.position = 'fixed';
      menu.style.width = width + 'px';
      menu.style.left = Math.max(margin, Math.min(r.left, window.innerWidth - width - margin)) + 'px';
      menu.style.top = '0px';
      const contentH = menu.scrollHeight;
      const below = window.innerHeight - r.bottom - 4 - margin;
      const above = r.top - 4 - margin;
      const placeAbove = contentH > below && above > below;
      const avail = Math.max(140, placeAbove ? above : below);
      const shownH = Math.min(contentH, avail);
      menu.style.maxHeight = Math.min(540, avail) + 'px';
      menu.style.top = (placeAbove ? Math.max(margin, r.top - 4 - shownH) : r.bottom + 4) + 'px';
      menu.style.transformOrigin = placeAbove ? 'bottom' : 'top';
      menu.style.setProperty('--oc-menu-from-y', placeAbove ? '4px' : '-4px');
      wrap.classList.add('open');
      trigger.setAttribute('aria-expanded', 'true');
      const onClose = function () { closeOcSelect(); };
      const onScroll = function (ev) {
        const t = ev && ev.target;
        if (t && (t === menu || (t.nodeType === 1 && menu.contains(t)))) return;
        closeOcSelect();
      };
      window.addEventListener('resize', onClose);
      window.addEventListener('scroll', onScroll, true);
      ocSelectOpen = { wrap: wrap, trigger: trigger, menu: menu, onClose: onClose, onScroll: onScroll };
      menu.addEventListener('click', function (ev) {
        const btn = ev.target.closest('.oc-select-option');
        if (!btn) return;
        ev.preventDefault();
        value = btn.dataset.value || '';
        syncLabel();
        closeOcSelect();
        if (onChange) onChange(value);
      });
      menu.addEventListener('keydown', function (ev) {
        const items = $$('.oc-select-option', menu);
        const idx = items.indexOf(document.activeElement);
        if (ev.key === 'ArrowDown') { ev.preventDefault(); if (items.length) items[Math.min(items.length - 1, idx + 1)].focus(); }
        else if (ev.key === 'ArrowUp') { ev.preventDefault(); if (items.length) items[Math.max(0, idx - 1)].focus(); }
        else if (ev.key === 'Home') { ev.preventDefault(); if (items.length) items[0].focus(); }
        else if (ev.key === 'End') { ev.preventDefault(); if (items.length) items[items.length - 1].focus(); }
        else if (ev.key === 'Tab') { closeOcSelect(); }
      });
      const selected = menu.querySelector('.oc-select-option.selected') || menu.querySelector('.oc-select-option');
      if (selected) selected.focus({ preventScroll: true });
    };
    trigger.addEventListener('click', function (ev) {
      ev.preventDefault();
      ev.stopPropagation();
      if (trigger.disabled) return;
      if (ocSelectOpen && ocSelectOpen.wrap === wrap) { closeOcSelect(); return; }
      openMenu();
    });
    trigger.addEventListener('keydown', function (ev) {
      if (ev.key === 'ArrowDown' || ev.key === 'ArrowUp' || ev.key === 'Enter' || ev.key === ' ') {
        if (trigger.disabled) return;
        ev.preventDefault();
        ev.stopPropagation();
        openMenu();
      }
    });
    syncLabel();
    const api = {
      wrap: wrap,
      getValue: function () { return value; },
      setValue: function (v) { value = v; syncLabel(); },
      setOptions: function (list) { opts = list || []; syncLabel(); },
      setDisabled: function (d) { trigger.disabled = !!d; }
    };
    wrap._ocApi = api;
    return api;
  }

  function ocMultiSelectHTML(id, values, options, ariaLabel, placeholder) {
    const selected = (values || []).map(String);
    const labels = [];
    selected.forEach(function (v) {
      const opt = (options || []).find(function (o) { return String(o.value) === v; });
      labels.push(opt ? opt.label : v);
    });
    const text = labels.length ? labels.join(', ') : (placeholder || '请选择');
    const disabled = !options || !options.length;
    return '<div class="oc-select oc-select-form oc-multi" id="' + esc(id) + '">' +
      '<button type="button" class="oc-select-trigger" data-oc-trigger aria-haspopup="listbox" aria-expanded="false" aria-label="' + esc(ariaLabel || '') + '"' + (disabled ? ' disabled' : '') + '>' +
        '<span class="oc-select-value' + (labels.length ? '' : ' oc-placeholder') + '">' + esc(text) + '</span>' +
        '<span class="oc-select-chevron">' + icon('chevron', 'sm') + '</span>' +
      '</button>' +
    '</div>';
  }

  function initOcMultiSelect(dlg, id, options, initialValues, onChange, placeholder) {
    const wrap = $('#' + id, dlg);
    if (!wrap) return null;
    const trigger = wrap.querySelector('[data-oc-trigger]');
    const valueEl = wrap.querySelector('.oc-select-value');
    let opts = (options || []).slice();
    let values = (initialValues || []).map(String).filter(Boolean);
    values.forEach(function (v) {
      if (!opts.some(function (o) { return String(o.value) === v; })) opts.push({ value: v, label: v });
    });
    const sync = function () {
      const labels = [];
      values.forEach(function (v) {
        const opt = opts.find(function (o) { return String(o.value) === v; });
        labels.push(opt ? opt.label : v);
      });
      valueEl.textContent = labels.length ? labels.join(', ') : (placeholder || '请选择');
      valueEl.classList.toggle('oc-placeholder', !labels.length);
      trigger.disabled = !opts.length;
      trigger.title = labels.join(', ');
      wrap.dataset.ocValues = values.join('\u001f');
    };
    const openMenu = function () {
      closeOcSelect();
      const host = wrap.closest('dialog') || document.body;
      const menu = document.createElement('div');
      menu.className = 'oc-select-menu oc-select-fixed oc-multi-menu';
      menu.setAttribute('role', 'listbox');
      menu.setAttribute('aria-multiselectable', 'true');
      const renderOptions = function () {
        menu.innerHTML = opts.map(function (o) {
          const sel = values.indexOf(String(o.value)) >= 0;
          return '<button type="button" class="oc-select-option' + (sel ? ' selected' : '') + '" role="option" aria-selected="' + (sel ? 'true' : 'false') + '" data-value="' + esc(o.value) + '">' +
            '<span class="oc-option-label">' + esc(o.label) + '</span>' +
            '<span class="oc-option-check">' + icon('check', 'sm') + '</span>' +
          '</button>';
        }).join('');
      };
      renderOptions();
      host.appendChild(menu);
      const r = trigger.getBoundingClientRect();
      const margin = 8;
      const width = Math.min(Math.max(r.width, 220), window.innerWidth - margin * 2);
      menu.style.position = 'fixed';
      menu.style.width = width + 'px';
      menu.style.left = Math.max(margin, Math.min(r.left, window.innerWidth - width - margin)) + 'px';
      menu.style.top = '0px';
      const contentH = menu.scrollHeight;
      const below = window.innerHeight - r.bottom - 4 - margin;
      const above = r.top - 4 - margin;
      const placeAbove = contentH > below && above > below;
      const avail = Math.max(140, placeAbove ? above : below);
      const shownH = Math.min(contentH, avail);
      menu.style.maxHeight = Math.min(540, avail) + 'px';
      menu.style.top = (placeAbove ? Math.max(margin, r.top - 4 - shownH) : r.bottom + 4) + 'px';
      menu.style.transformOrigin = placeAbove ? 'bottom' : 'top';
      menu.style.setProperty('--oc-menu-from-y', placeAbove ? '4px' : '-4px');
      wrap.classList.add('open');
      trigger.setAttribute('aria-expanded', 'true');
      const onClose = function () { closeOcSelect(); };
      const onScroll = function (ev) {
        const t = ev && ev.target;
        if (t && (t === menu || (t.nodeType === 1 && menu.contains(t)))) return;
        closeOcSelect();
      };
      window.addEventListener('resize', onClose);
      window.addEventListener('scroll', onScroll, true);
      ocSelectOpen = { wrap: wrap, trigger: trigger, menu: menu, onClose: onClose, onScroll: onScroll };
      menu.addEventListener('click', function (ev) {
        const btn = ev.target.closest('.oc-select-option');
        if (!btn) return;
        ev.preventDefault();
        ev.stopPropagation();
        const val = btn.dataset.value || '';
        const idx = values.indexOf(val);
        if (idx >= 0) values.splice(idx, 1);
        else values.push(val);
        const sel = values.indexOf(val) >= 0;
        btn.classList.toggle('selected', sel);
        btn.setAttribute('aria-selected', sel ? 'true' : 'false');
        sync();
        if (onChange) onChange(values.slice());
      });
      menu.addEventListener('keydown', function (ev) {
        const items = $$('.oc-select-option', menu);
        const idx = items.indexOf(document.activeElement);
        if (ev.key === 'ArrowDown') { ev.preventDefault(); if (items.length) items[Math.min(items.length - 1, idx + 1)].focus(); }
        else if (ev.key === 'ArrowUp') { ev.preventDefault(); if (items.length) items[Math.max(0, idx - 1)].focus(); }
        else if (ev.key === 'Home') { ev.preventDefault(); if (items.length) items[0].focus(); }
        else if (ev.key === 'End') { ev.preventDefault(); if (items.length) items[items.length - 1].focus(); }
        else if (ev.key === 'Enter' || ev.key === ' ') { ev.preventDefault(); if (items[idx]) items[idx].click(); }
        else if (ev.key === 'Tab') { closeOcSelect(); }
      });
      const selectedOpt = menu.querySelector('.oc-select-option.selected') || menu.querySelector('.oc-select-option');
      if (selectedOpt) selectedOpt.focus({ preventScroll: true });
    };
    trigger.addEventListener('click', function (ev) {
      ev.preventDefault();
      ev.stopPropagation();
      if (trigger.disabled) return;
      if (ocSelectOpen && ocSelectOpen.wrap === wrap) { closeOcSelect(); return; }
      openMenu();
    });
    sync();
    const api = {
      wrap: wrap,
      getValue: function () { return values.slice(); },
      setValue: function (list) { values = (list || []).map(String).filter(Boolean); sync(); },
      setOptions: function (list) {
        opts = (list || []).slice();
        values.forEach(function (v) {
          if (!opts.some(function (o) { return String(o.value) === v; })) opts.push({ value: v, label: v });
        });
        sync();
      },
      setDisabled: function (d) { trigger.disabled = !!d || !opts.length; }
    };
    wrap._ocApi = api;
    return api;
  }

  function formFieldValue(id) {
    const el = document.getElementById(id);
    if (!el) return '';
    if (el._ocApi) return el._ocApi.getValue();
    return el.value || '';
  }

  // ---------- 状态同步 ----------

  function coreState() {
    const st = state.status;
    if (!st) return { running: false, label: state.statusError ? '服务不可达' : '读取中…', cls: state.statusError ? 'err' : '', exists: false };
    const c = st.core;
    if (!c.core_exists) return { running: false, label: '内核缺失', cls: 'err', exists: false };
    if (c.running) return { running: true, label: '运行中', cls: 'ok', exists: true };
    return { running: false, label: '已停止', cls: '', exists: true };
  }

  function uiThemeSetting() {
    const s = state.settings || (state.status && state.status.settings) || {};
    const v = s.ui_theme || 'system';
    return (v === 'light' || v === 'dark') ? v : 'system';
  }

  function resolvedUITheme() {
    const t = uiThemeSetting();
    if (t === 'light' || t === 'dark') return t;
    return (window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches) ? 'dark' : 'light';
  }

  function monacoThemeName() { return 'oc-active'; }

  function refreshMonacoThemes() {
    const monaco = window.monaco;
    if (!monaco || !monaco.editor) return;
    ensureMonacoThemes(monaco);
    try { monaco.editor.setTheme(monacoThemeName()); } catch (e) { /* 忽略主题切换失败 */ }
  }

  function applyUITheme(theme) {
    const t = theme || uiThemeSetting();
    if (t === 'light' || t === 'dark') document.documentElement.setAttribute('data-theme', t);
    else document.documentElement.removeAttribute('data-theme');
    refreshMonacoThemes();
  }

  function applyMenuIconMode() {
    const s = state.settings || (state.status && state.status.settings) || {};
    document.documentElement.classList.toggle('menu-icon-only', !!s.menu_icon_only);
  }

  async function refreshStatus(silent) {
    try {
      const st = await api('/api/status');
      state.status = st;
      state.settings = st.settings;
      applyUITheme();
      applyMenuIconMode();
      state.statusError = '';
      state.lastStatusError = '';
      return st;
    } catch (err) {
      if (!silent) {
        state.statusError = err.message || String(err);
        throw err;
      }
      state.lastStatusError = err.message || String(err);
      return null;
    }
  }

  async function loadProfiles() {
    const data = await api('/api/profiles');
    state.profiles = (data && data.profiles) || [];
    state.profilesDir = (data && data.profiles_dir) || '';
    return data;
  }

  async function loadSubscriptions() {
    const data = await api('/api/subscriptions');
    state.subscriptions = (data && data.subscriptions) || [];
    return data;
  }

  // ---------- 外壳 ----------

  function renderShell() {
    const navHtml = NAV.map(function (n) {
      return '<li><a href="#/' + n.id + '" data-nav="' + n.id + '" title="' + esc(n.label) + '" aria-label="' + esc(n.label) + '">' + icon(n.icon) + '<span>' + esc(n.label) + '</span></a></li>';
    }).join('');
    $('#app').innerHTML =
      '<div class="app">' +
        '<aside class="sidebar">' +
          '<div class="brand"><div class="brand-mark">' + BRAND_SVG + '</div>' +
            '<div class="brand-text"><span class="brand-name">OpenClash</span><span class="brand-sub">for 飞牛 fnOS</span></div></div>' +
          '<nav aria-label="主导航"><ul class="nav">' + navHtml + '</ul></nav>' +
          '<div class="sidebar-foot">' +
            '<div class="foot-card" id="side-foot-card" aria-label="内核信息"></div>' +
            '<div class="foot-status" tabindex="0" role="button" aria-label="内核状态"><span class="foot-ico" id="side-status-ico" aria-hidden="true">' + icon('cpu', 'sm') + '</span><span id="side-status-text">正在读取状态…</span><div class="side-pop" id="side-status-pop" role="tooltip"></div></div>' +
          '</div>' +
        '</aside>' +
        '<div class="app-main">' +
          '<header class="topbar">' +
            '<h1 class="topbar-title" id="topbar-title">概览</h1>' +
            '<div class="topbar-status">' +
              '<span class="badge" id="core-badge"><span class="dot"></span><span class="status-text">读取中…</span></span>' +
              '<button class="btn icon primary small" id="core-toggle-btn" type="button" data-action="core-toggle" aria-label="启动内核" title="启动内核" disabled>' + icon('play', 'sm') + '</button>' +
              '<button class="icon-btn" id="core-restart-btn" type="button" data-action="core-restart" aria-label="重启内核" title="重启内核" disabled>' + icon('restart') + '</button>' +
              '<button class="icon-btn" id="theme-toggle-btn" type="button" data-action="theme-toggle" aria-label="切换界面主题" title="切换界面主题">' + icon('themeAuto') + '</button>' +
            '</div>' +
          '</header>' +
          '<main class="content" id="page" tabindex="-1"></main>' +
        '</div>' +
      '</div>' +
      '<dialog id="modal" class="modal" aria-modal="true"></dialog>';

    const dlg = $('#modal');
    dlg.addEventListener('click', function (ev) { if (ev.target === dlg) closeDialog(); });
    dlg.addEventListener('close', function () { disposeModalEditor(); dialogState = null; });
  }

  function updateChrome() {
    const cs = coreState();
    const st = state.status;

    const title = $('#topbar-title');
    if (title) title.textContent = (route.page === 'panel' ? PAGE_TITLES[route.tab || 'proxies'] : PAGE_TITLES[route.page]) || 'OpenClash';

    $$('.nav a').forEach(function (a) {
      a.classList.toggle('active', a.dataset.nav === route.base);
    });

    const badge = $('#core-badge');
    if (badge) {
      badge.className = 'badge ' + (cs.cls || '');
      badge.innerHTML = '<span class="dot' + (cs.running ? ' pulse' : '') + '"></span><span class="status-text">' + esc(cs.label) + '</span>';
    }

    const toggle = $('#core-toggle-btn');
    if (toggle) {
      const toggleLabel = cs.running ? '停止内核' : '启动内核';
      toggle.innerHTML = icon(cs.running ? 'stop' : 'play', 'sm');
      toggle.className = 'btn icon small ' + (cs.running ? 'core-stop' : 'primary');
      toggle.title = toggleLabel;
      toggle.setAttribute('aria-label', toggleLabel);
      toggle.disabled = !!state.busy.core || !st || (!cs.running && !cs.exists);
    }
    const restart = $('#core-restart-btn');
    if (restart) restart.disabled = !cs.running || !!state.busy.core;

    const themeBtn = $('#theme-toggle-btn');
    if (themeBtn) {
      const t = uiThemeSetting();
      const curLabel = t === 'light' ? '浅色' : (t === 'dark' ? '深色' : '跟随系统');
      const nextLabel = t === 'system' ? '浅色' : (t === 'light' ? '深色' : '跟随系统');
      themeBtn.innerHTML = icon(t === 'light' ? 'sun' : (t === 'dark' ? 'moon' : 'themeAuto'));
      themeBtn.title = '界面主题：' + curLabel + '（点击切换为' + nextLabel + '）';
      themeBtn.setAttribute('aria-label', '界面主题：' + curLabel + '，点击切换为' + nextLabel);
    }

    const sideIco = $('#side-status-ico');
    const sideText = $('#side-status-text');
    if (sideText) {
      const icoColor = cs.cls === 'ok' ? 'var(--ok)' : cs.cls === 'err' ? 'var(--danger)' : 'var(--ink-3)';
      if (sideIco) sideIco.style.color = icoColor;
      if (cs.running && st && st.core.version) sideText.textContent = 'mihomo ' + st.core.version;
      else sideText.textContent = cs.label;
      const footStatus = document.querySelector('.sidebar-foot .foot-status');
      if (footStatus) {
        const tip = cs.running ? ('mihomo ' + ((st && st.core.version) || '') + ' · 运行中').replace(/\s+/g, ' ').trim() : cs.label;
        footStatus.title = '';
        footStatus.setAttribute('aria-label', tip);
      }
      const sidePop = $('#side-status-pop');
      if (sidePop) {
        const s = (st && st.settings) || {};
        const c = (st && st.core) || {};
        const row = function (k, v) {
          return '<div class="side-pop-row"><span class="side-pop-k">' + esc(k) + '</span><span class="side-pop-v" title="' + esc(v) + '">' + esc(v) + '</span></div>';
        };
        const mode = s.mode || 'rule';
        const portText = s.mixed_port_enabled === false ? '已关闭' : ('127.0.0.1:' + (s.mixed_port || 7890));
        const appVer = (st && st.app_version) ? 'v' + st.app_version : 'for 飞牛 fnOS';
        const kernelVer = c.version || (cs.exists ? '未检测到' : '内核缺失');
        const menuIconMode = !!(state.settings && state.settings.menu_icon_only);
        const menuToggleLabel = menuIconMode ? '切换为完整菜单' : '切换为图标菜单';
        const menuToggleHtml = '<button class="side-pop-badge kc-menu-toggle" type="button" data-action="menu-icon-mode-toggle" aria-label="' + menuToggleLabel + '" title="' + menuToggleLabel + '">' + icon(menuIconMode ? 'sidebarExpand' : 'sidebarCollapse', 'sm') + '</button>';
        // 图标模式弹出层：保持原有完整信息展示
        const popRows = [];
        popRows.push(row('内核版本', c.version ? 'mihomo ' + c.version : kernelVer));
        popRows.push(row('代理模式', (MODE_LABELS[mode] || mode) + ' · ' + mode));
        popRows.push(row('混合端口', portText));
        if (cs.running && c.started_at) popRows.push(row('运行时长', fmtDuration(c.started_at)));
        if (cs.running && c.pid) popRows.push(row('进程 PID', String(c.pid)));
        if (!cs.running && c.last_exit) popRows.push(row('最近退出', c.last_exit));
        if (!cs.running && c.last_error) popRows.push(row('最近错误', c.last_error));
        const popFoot = cs.running
          ? ('运行中' + (c.started_at ? ' · 已运行 ' + fmtDuration(c.started_at) : ''))
          : cs.label;
        sidePop.innerHTML =
          '<div class="side-pop-head">' +
            '<span class="side-pop-mark" aria-hidden="true">' + BRAND_SVG + '</span>' +
            '<span class="side-pop-title-wrap">' +
              '<span class="side-pop-title">OpenClash</span>' +
              '<span class="side-pop-sub">' + esc(appVer) + '</span>' +
            '</span>' +
            menuToggleHtml +
          '</div>' +
          '<div class="side-pop-body">' + popRows.join('') + '</div>' +
          '<div class="side-pop-foot"><span class="side-pop-dot ' + esc(cs.cls || '') + '"></span><span>' + esc(popFoot) + '</span></div>';
        // 普通模式左下角卡片：内核图标 + 内核名称 / 版本号 + 系统 / 架构
        const footCard = $('#side-foot-card');
        if (footCard) {
          const cardRows = [];
          cardRows.push(row('系统', (st && st.system) || '—'));
          cardRows.push(row('架构', (st && st.arch) || '—'));
          const cardFoot = cs.running
            ? ('运行中' + (c.started_at ? ' · ' + fmtDuration(c.started_at) : ''))
            : cs.label;
          footCard.innerHTML =
            '<div class="side-pop-head">' +
              '<span class="side-pop-mark" aria-hidden="true">' + icon('cpu') + '</span>' +
              '<span class="side-pop-title-wrap">' +
                '<span class="side-pop-title">mihomo</span>' +
                '<span class="side-pop-sub">' + esc(kernelVer) + '</span>' +
              '</span>' +
              '<button class="side-pop-badge kc-menu-toggle" type="button" data-action="menu-icon-mode-toggle" aria-label="切换为图标菜单" title="切换为图标菜单">' + icon('sidebarCollapse', 'sm') + '</button>' +
            '</div>' +
            '<div class="side-pop-body">' + cardRows.join('') + '</div>' +
            '<div class="side-pop-foot"><span class="side-pop-dot ' + esc(cs.cls || '') + '"></span><span>' + esc(cardFoot) + '</span></div>';
        }
      }
    }
    const sideVersion = $('#side-version');
    if (sideVersion) sideVersion.textContent = st && st.app_version ? 'v' + st.app_version : '';
  }

  // ---------- 路由渲染 ----------

  async function handleRoute() {
    disposeOverwriteEditors();
    const next = parseRoute();
    const prevPage = route.page;
    route = next;
    const pageEl = $('#page');
    if (pageEl) pageEl.dataset.page = route.page === 'panel' ? 'panel-' + (route.tab || 'proxies') : route.page;
    closeDialog();
    if (route.page !== 'profile-edit') state.editing = null;
    if (prevPage === 'logs' && route.page !== 'logs') stopLogsTimer();
    if (prevPage === 'panel' && route.page !== 'panel') stopPanelLive();
    if (prevPage === 'overview' && route.page !== 'overview') { stopOverviewLive(); clearOverviewIPAutoTimer(); }
    if (route.page === 'panel' && prevPage !== 'panel') {
      // 每次进入面板都重新加载数据（期间可能切换过配置或重启过内核）
      state.panel.proxiesLoaded = false;
      state.panel.rulesLoaded = false;
      state.panel.connectionsLoaded = false;
      state.panel.error = '';
    }
    state.overviewSig = '';
    updateChrome();
    try {
      await renderRoute();
    } catch (err) {
      toast((err && err.message) || String(err), 'error');
    }
  }

  async function renderRoute() {
    const pageEl = $('#page');
    if (pageEl) pageEl.dataset.page = route.page === 'panel' ? 'panel-' + (route.tab || 'proxies') : route.page;
    switch (route.page) {
      case 'overview':
        await Promise.all([
          loadSubscriptions().catch(function () {}),
          loadProfiles().catch(function () {})
        ]);
        renderOverview();
        loadOverviewStats();
        loadOverviewEgress(true);
        loadOverviewSysProxy();
        loadOverviewIP(false);
        break;
      case 'profiles':
      case 'subscriptions':
        await Promise.all([loadSubscriptions(), loadProfiles()]);
        renderSubscriptions();
        break;
      case 'profile-edit':
        await openProfileEditor(route.name);
        break;
      case 'panel':
        renderPanel();
        break;
      case 'logs':
        renderLogs();
        break;
      case 'settings':
        state.coreCheck = null;
        if (route.tab === 'overwrite') {
          state.settingsTab = 'overwrite';
          delete route.tab;
        }
        if (state.settingsTab === 'core') state.settingsTab = 'basic';
        if ((state.settingsTab || 'basic') === 'overwrite') {
          await loadOverwrite().catch(function () {});
          renderSettings();
        } else {
          renderSettings();
          if ((state.settingsTab || 'basic') === 'basic') loadCoreInfo();
          else if (state.settingsTab === 'tun') loadTunStatus();
          else if (state.settingsTab === 'tproxy') loadTProxyStatus();
          else if (state.settingsTab === 'sysproxy') loadSysProxyStatus();
        }
        break;
      default:
        location.hash = '#/overview';
    }
    playPageEnter();
  }

  let settingsAnimTab = '';

  function playPageEnter() {
    const page = $('#page');
    if (!page) return;
    if (route.page !== 'settings') settingsAnimTab = '';
    page.classList.remove('page-enter');
    void page.offsetWidth;
    page.classList.add('page-enter');
  }

  // ---------- 概览 ----------

  function overviewSignature(st) {
    if (!st) return 'none';
    const s = st.settings, c = st.core;
    return [c.running, c.version || '', c.last_error || '', c.core_exists, s.selected_profile, s.mixed_port, s.dns_port,
      s.allow_lan, s.mode, s.log_level, s.dns_mode, s.ipv6, s.unified_delay, st.active_profile_exists, st.subscription_errors, st.profiles_count, state.statusError].join('|');
  }

  function proxyHint(s) {
    const local = '<span class="port-line"><span class="port-line-label">本机</span><code>127.0.0.1:' + esc(s.mixed_port) + '</code></span>';
    if (s.allow_lan) {
      return local + '<span class="port-line"><span class="port-line-label">局域网</span><code>' + esc(hostAddress()) + ':' + esc(s.mixed_port) + '</code></span>';
    }
    return local + '<span class="port-line"><span class="port-line-label">局域网</span><span class="port-off">未开放</span></span>';
  }

  function proxyAddress(s) {
    if (s.allow_lan && location.hostname) return 'http://' + location.hostname + ':' + s.mixed_port;
    return 'http://127.0.0.1:' + s.mixed_port;
  }

  // ---------- 概览页：当前出口摘要 ----------

  function overviewDelayHTML(name, map) {
    const item = map && map[name];
    const t = item && String(item.type || '').toLowerCase();
    if (t === 'reject' || t === 'rejectdrop' || t === 'pass' || t === 'dns') return '<span class="pc-delay none">—</span>';
    let ms = null;
    if (item && Array.isArray(item.history) && item.history.length) {
      const last = item.history[item.history.length - 1];
      if (last && last.delay !== undefined) ms = Number(last.delay) || 0;
    }
    if (ms === null) return '<span class="pc-delay none">未测速</span>';
    if (!ms || ms <= 0) return '<span class="pc-delay bad">超时</span>';
    const cls = ms < 200 ? 'ok' : ms < 500 ? 'mid' : 'bad';
    return '<span class="pc-delay ' + cls + '">' + Math.round(ms) + ' ms</span>';
  }

  function computeEgressChain(mode, map, rules) {
    if (mode === 'direct') return ['DIRECT'];
    if (mode === 'global') {
      const c = resolveChainInMap('GLOBAL', map);
      return c.length ? c : ['GLOBAL'];
    }
    const target = matchTargetFromRules(rules);
    if (!target) return [];
    const c = resolveChainInMap(target, map);
    return c.length ? c : [target];
  }

  function overviewSelectorGroups(chain, map) {
    const all = Object.keys(map || {}).filter(function (n) {
      const g = map[n];
      return g && Array.isArray(g.all) && String(g.type || '').toLowerCase() === 'selector';
    });
    const ordered = [];
    (chain || []).forEach(function (n) { if (all.indexOf(n) >= 0 && ordered.indexOf(n) < 0) ordered.push(n); });
    all.sort(function (a, b) { return String(a).localeCompare(String(b), 'zh-Hans-CN'); });
    all.forEach(function (n) { if (ordered.indexOf(n) < 0) ordered.push(n); });
    return ordered;
  }

  function closeOverviewSelects() {
    ['group', 'node'].forEach(function (kind) {
      const menu = $('#overview-' + kind + '-menu');
      const trigger = $('#overview-' + kind + '-trigger');
      const wrap = $('#overview-' + kind + '-select-wrap');
      if (menu) menu.hidden = true;
      if (trigger) trigger.setAttribute('aria-expanded', 'false');
      if (wrap) wrap.classList.remove('open');
    });
  }

  function toggleOverviewSelect(kind) {
    const wrap = $('#overview-' + kind + '-select-wrap');
    const trigger = $('#overview-' + kind + '-trigger');
    const menu = $('#overview-' + kind + '-menu');
    if (!wrap || !trigger || !menu || trigger.disabled) return;
    const wasOpen = !menu.hidden;
    closeOverviewSelects();
    if (wasOpen) return;
    menu.hidden = false;
    trigger.setAttribute('aria-expanded', 'true');
    wrap.classList.add('open');
    const selected = menu.querySelector('.oc-select-option.selected');
    if (selected && selected.scrollIntoView) selected.scrollIntoView({ block: 'nearest' });
  }

  function overviewNodeDelayMeta(ms) {
    if (ms === undefined || ms === null) return null;
    const n = Number(ms);
    if (!n || n <= 0) return { text: '超时', cls: 'bad' };
    return { text: Math.round(n) + ' ms', cls: n < 200 ? 'ok' : n < 500 ? 'mid' : 'bad' };
  }

  function updateOverviewEgressSwitcher() {
    const groupTrigger = $('#overview-group-trigger');
    const groupValue = $('#overview-group-value');
    const groupMenu = $('#overview-group-menu');
    const nodeTrigger = $('#overview-node-trigger');
    const nodeValue = $('#overview-node-value');
    const nodeDelay = $('#overview-node-delay');
    const nodeMenu = $('#overview-node-menu');
    if (!groupTrigger || !nodeTrigger || !groupValue || !nodeValue || !groupMenu || !nodeMenu) return;
    const st = state.status;
    const running = !!(st && st.core.running);
    const mode = (st && st.settings && st.settings.mode) || 'rule';
    const e = state.overviewEgress || {};
    const map = e.map || {};
    const busy = !!state.busy['overview-node'];
    const testBtn = $('#overview-node-test-btn');
    const sortBtn = $('#overview-node-sort-btn');
    const sortMode = e.sort || 'default';
    const sortTitle = sortMode === 'delay'
      ? '排序：延迟 · 点击切换为按名称排序'
      : sortMode === 'name'
        ? '排序：名称 · 点击恢复默认顺序'
        : '排序：默认 · 点击按延迟排序';
    const setActions = function (enabled, title) {
      [testBtn, sortBtn].forEach(function (btn) {
        if (!btn) return;
        btn.disabled = !enabled || !!state.busy['overview-node-test'] || !!state.busy['overview-node'];
        btn.classList.remove('is-active', 'is-busy');
      });
      if (sortBtn) {
        sortBtn.title = enabled ? sortTitle : (title || '排序：无可用分组');
        sortBtn.setAttribute('aria-label', sortBtn.title);
        if (enabled && sortMode !== 'default') sortBtn.classList.add('is-active');
      }
      if (testBtn) {
        testBtn.title = enabled ? '测试当前分组节点延迟' : (title || '暂无可测试的代理分组');
        testBtn.setAttribute('aria-label', testBtn.title);
      }
    };
    const setDisabled = function (gMsg, nMsg) {
      closeOverviewSelects();
      groupTrigger.disabled = true;
      groupTrigger.title = gMsg;
      groupValue.textContent = gMsg;
      groupMenu.innerHTML = '';
      nodeTrigger.disabled = true;
      nodeTrigger.title = nMsg;
      nodeValue.textContent = nMsg;
      nodeMenu.innerHTML = '';
      if (nodeDelay) nodeDelay.hidden = true;
      setActions(false, gMsg);
    };
    if (!running) { setDisabled('内核未运行', '—'); return; }
    if (mode === 'direct') { setDisabled('直连模式不经过代理组', '—'); return; }
    if (e.error) { setDisabled(e.error, '—'); return; }
    if (!e.map || !e.chain) { setDisabled('正在解析当前出口…', '读取中…'); return; }
    const groups = overviewSelectorGroups(e.chain, map);
    if (!groups.length) { setDisabled('无可切换代理组', '—'); return; }
    let pick = e.pickGroup;
    if (pick && groups.indexOf(pick) < 0) { e.pickGroup = ''; pick = ''; }
    if (!pick) {
      pick = '';
      (e.chain || []).forEach(function (n) { if (groups.indexOf(n) >= 0) pick = n; });
      if (!pick) pick = groups[0];
    }
    // activeGroup 是当前展示分组（未手动选择时跟随出口链默认分组），不写回 pickGroup
    e.activeGroup = pick;
    groupTrigger.disabled = busy;
    groupTrigger.title = '选择要切换的代理分组';
    groupValue.textContent = pick;
    groupMenu.innerHTML = groups.map(function (n) {
      const sel = n === pick;
      return '<button type="button" class="oc-select-option' + (sel ? ' selected' : '') + '" role="option" aria-selected="' + (sel ? 'true' : 'false') + '" data-action="overview-pick-group" data-value="' + esc(n) + '">' +
        '<span class="oc-option-label" title="' + esc(n) + '">' + esc(n) + '</span>' +
      '</button>';
    }).join('');
    const g = map[pick] || {};
    const members = Array.isArray(g.all) ? g.all.slice() : [];
    const now = g.now || '';
    if (!members.length) {
      nodeTrigger.disabled = true;
      nodeTrigger.title = '该分组没有可切换的节点';
      nodeValue.textContent = '无可用节点';
      nodeMenu.innerHTML = '';
      if (nodeDelay) nodeDelay.hidden = true;
      setActions(false, '该分组没有可切换的节点');
      return;
    }
    if (!e.latency) e.latency = {};
    const latency = e.latency;
    const sorted = members.slice();
    if (sortMode === 'name') {
      sorted.sort(function (a, b) { return String(a).localeCompare(String(b), 'zh-Hans-CN'); });
    } else if (sortMode === 'delay') {
      const rank = function (m) {
        const v = latency[m];
        if (v === undefined || v === null) return 10000000;
        if (!v || v <= 0) return 1000000;
        return Number(v);
      };
      sorted.sort(function (a, b) { return rank(a) - rank(b) || String(a).localeCompare(String(b), 'zh-Hans-CN'); });
    }
    nodeTrigger.disabled = busy;
    nodeTrigger.title = '切换「' + pick + '」的当前节点：' + now;
    nodeValue.textContent = now || '请选择节点';
    const nowMeta = overviewNodeDelayMeta(latency[now]);
    if (nodeDelay) {
      if (nowMeta) {
        nodeDelay.hidden = false;
        nodeDelay.textContent = nowMeta.text;
        nodeDelay.className = 'oc-select-delay ' + nowMeta.cls;
      } else {
        nodeDelay.hidden = true;
      }
    }
    nodeMenu.innerHTML = sorted.map(function (m) {
      const sel = m === now;
      const meta = overviewNodeDelayMeta(latency[m]);
      return '<button type="button" class="oc-select-option' + (sel ? ' selected' : '') + '" role="option" aria-selected="' + (sel ? 'true' : 'false') + '" data-action="overview-pick-node" data-value="' + esc(m) + '">' +
        '<span class="oc-option-label" title="' + esc(m) + '">' + esc(m) + '</span>' +
        (meta ? '<span class="oc-delay ' + meta.cls + '">' + esc(meta.text) + '</span>' : '') +
      '</button>';
    }).join('');
    setActions(true);
    const testing = !!state.busy['overview-node-test'];
    if (testBtn) {
      testBtn.disabled = busy || testing;
      testBtn.classList.toggle('is-busy', testing);
      testBtn.title = testing ? '正在测试延迟…' : '测试当前分组节点延迟';
      testBtn.setAttribute('aria-label', testBtn.title);
    }
  }

  function updateOverviewEgressDOM() {
    updateOverviewEgressSwitcher();
  }

  // 加载概览页的当前出口：force=true 时重新拉取代理组；规则仅在模式 / 配置 / 内核实例变化时重新拉取
  async function loadOverviewEgress(force) {
    const st = state.status;
    if (!st || !st.core.running) {
      state.overviewEgress.chain = null;
      updateOverviewEgressDOM();
      return;
    }
    const e = state.overviewEgress;
    const mode = st.settings.mode || 'rule';
    const key = [mode, st.settings.selected_profile, st.core.pid || 0, st.core.started_at || ''].join('|');
    const needRules = mode === 'rule';
    const rulesKey = key;
    if (e.key && e.key !== key && e.key.split('|')[0] !== mode) {
      e.pickGroup = '';
      e.activeGroup = '';
    }
    if (!force && e.map && e.key === key && (!needRules || e.rulesKey === rulesKey)) {
      updateOverviewEgressDOM();
      return;
    }
    if (e.loading) return;
    e.loading = true;
    if (force) e.chain = null;
    updateOverviewEgressDOM();
    try {
      const wantRules = needRules && (force || e.rulesKey !== rulesKey || !e.rules);
      const results = await Promise.all([
        api('/clash/proxies'),
        wantRules ? api('/clash/rules') : Promise.resolve(null)
      ]);
      const pdata = results[0];
      const rdata = results[1];
      const map = (pdata && pdata.proxies) || {};
      const rules = rdata ? ((rdata && rdata.rules) || []) : (e.rules || []);
      e.map = map;
      e.rules = rules;
      if (rdata) e.rulesKey = rulesKey;
      e.key = key;
      e.error = '';
      e.chain = computeEgressChain(mode, map, rules);
    } catch (err) {
      e.error = (err && err.message) || '读取当前出口失败';
      e.chain = null;
      e.key = '';
    } finally {
      e.loading = false;
      if (route.page === 'overview') {
        updateOverviewEgressDOM();
        updateOverviewQuickDOM();
      }
    }
  }

  function renderOverview() {
    const page = $('#page');
    if (!page) return;
    const st = state.status;
    if (!st) {
      state.overviewSig = overviewSignature(null);
      if (state.statusError) {
        page.innerHTML =
          '<div class="banner err"><div class="banner-body"><strong>无法读取 OpenClash 状态。</strong><br>' + esc(state.statusError) + '</div>' +
          '<button class="btn small" type="button" data-action="retry-status">重试</button></div>';
      } else {
        page.innerHTML = '<div class="loading-row">正在读取状态…</div>';
      }
      return;
    }

    const s = st.settings;
    const c = st.core;
    const running = !!c.running;
    const active = s.selected_profile;
    const hasActive = !!active && st.active_profile_exists;
    state.overviewSig = overviewSignature(st);

    let banners = '';
    if (!hasActive) {
      banners += '<div class="banner warn" style="margin-bottom:14px"><div class="banner-body"><strong>尚未选择配置文件。</strong> 请先在配置文件页导入或创建一份 YAML 配置。</div>' +
        '<button class="btn small" type="button" data-action="goto-profiles">选择配置</button></div>';
    }
    if (!running && c.last_error) {
      banners += '<div class="banner err" style="margin-bottom:14px"><div class="banner-body"><strong>上次内核启动失败：</strong>' + esc(c.last_error) + '</div>' +
        '<button class="btn small" type="button" data-action="goto-logs">查看日志</button></div>';
    }
    if (st.subscription_errors > 0) {
      banners += '<div class="banner warn" style="margin-bottom:14px"><div class="banner-body"><strong>' + st.subscription_errors + ' 个订阅更新失败。</strong> 可到订阅页查看错误并重试。</div>' +
        '<button class="btn small" type="button" data-action="goto-subscriptions">查看订阅</button></div>';
    }
    if (!c.core_exists) {
      banners += '<div class="banner err" style="margin-bottom:14px"><div class="banner-body"><strong>未找到 mihomo 内核。</strong> 应用包可能不完整，请尝试重新安装或升级应用。</div></div>';
    }

    const subLine = running
      ? '<span class="dot" style="color:var(--ok)"></span>内核运行中' + (c.version ? ' · mihomo ' + esc(c.version) : '') + (c.started_at ? ' · <span style="white-space:nowrap">已运行 ' + esc(fmtDuration(c.started_at)) + '</span>' : '')
      : (c.core_exists ? '内核未运行' : '内核不可用');
    const trafficRange = overviewTrafficRangeMin();

    const dnsMode = s.dns_mode ? DNS_MODE_LABELS[s.dns_mode] : '跟随配置';
    const dnsText = '127.0.0.1:' + s.dns_port + ' · ' + dnsMode;
    const modeNow = s.mode || 'rule';
    const modeBtns = PANEL_MODE_OPTIONS.map(function (m) {
      return '<button type="button" class="' + (modeNow === m.id ? 'on' : '') + '" data-action="overview-set-mode" data-mode="' + m.id + '"' + (state.busy['overview-mode'] ? ' disabled' : '') + '>' + esc(m.label) + '</button>';
    }).join('');

    const activeProfile = (state.profiles || []).find(function (p) { return p.name === active; }) || null;
    const activeSub = activeProfile && activeProfile.subscription_id
      ? (state.subscriptions || []).find(function (sub) { return sub.id === activeProfile.subscription_id; }) || null
      : null;
    const subKicker = activeSub ? '当前订阅' : (hasActive ? '本地配置' : '当前配置');
    const subTitle = !hasActive ? '未选择配置文件' : (activeSub ? (activeSub.name || active) : profileDisplayName(active));
    const subUpdated = activeSub
      ? (activeSub.updated_at ? fmtTime(activeSub.updated_at) : '尚未更新')
      : (activeProfile && activeProfile.updated_at ? fmtTime(activeProfile.updated_at) : '—');
    const expireRaw = activeSub ? Number(activeSub.expire) || 0 : 0;
    const expireText = expireRaw > 0 ? fmtDateUnix(expireRaw) : '未提供';
    const expireExpired = expireRaw > 0 && expireRaw * 1000 < Date.now();
    const usedBytes = activeSub ? (Number(activeSub.upload) || 0) + (Number(activeSub.download) || 0) : 0;
    const totalBytes = activeSub ? Math.max(0, Number(activeSub.total) || 0) : 0;
    const hasTraffic = !!activeSub && totalBytes > 0;
    const remainBytes = hasTraffic ? Math.max(0, totalBytes - usedBytes) : 0;
    const pctRaw = hasTraffic ? Math.min(100, usedBytes / totalBytes * 100) : 0;
    const pctText = hasTraffic ? (pctRaw >= 10 ? pctRaw.toFixed(0) : pctRaw.toFixed(1)) + '%' : '—';
    const usageCls = pctRaw >= 90 ? ' danger' : pctRaw >= 75 ? ' warn' : '';
    const usageEmpty = !hasTraffic
      ? (activeSub ? '该订阅源未返回流量信息' : (hasActive ? '本地配置不包含订阅流量信息' : '尚未选择配置'))
      : '';
    const usageHTML =
      '<div class="sub-usage">' +
        '<div class="sub-usage-head"><span>流量使用</span><strong>' + esc(pctText) + '</strong></div>' +
        '<div class="usage-bar' + usageCls + '" role="progressbar" aria-label="订阅流量使用率" aria-valuemin="0" aria-valuemax="100" aria-valuenow="' + (hasTraffic ? Math.round(pctRaw) : 0) + '"><span style="width:' + (hasTraffic ? pctRaw.toFixed(1) : '0') + '%"></span></div>' +
        '<div class="usage-stats">' +
          '<div><span>已使用</span><strong>' + (hasTraffic ? fmtBytes(usedBytes) : '—') + '</strong></div>' +
          '<div><span>剩余</span><strong>' + (hasTraffic ? fmtBytes(remainBytes) : '—') + '</strong></div>' +
          '<div><span>总量</span><strong>' + (hasTraffic ? fmtBytes(totalBytes) : '—') + '</strong></div>' +
        '</div>' +
        (usageEmpty ? '<div class="usage-empty">' + esc(usageEmpty) + '</div>' : '') +
      '</div>';

    page.innerHTML =
      banners +
      '<section class="hero overview-runtime" aria-label="运行状态">' +
        '<div class="hero-main">' +
          '<div class="card-head overview-card-head"><h3>运行状态</h3></div>' +
          '<p class="hero-sub">' + subLine + '</p>' +
          '<dl class="runtime-facts">' +
            '<div><dt>代理模式</dt><dd>' + esc(MODE_LABELS[s.mode] || s.mode) + ' <span class="unit">' + esc(s.mode) + '</span></dd></div>' +
            '<div><dt>DNS 监听</dt><dd class="mono">' + esc(dnsText) + '</dd></div>' +
          '</dl>' +
        '</div>' +
        '<div class="port-block">' +
          '<span class="port-label">HTTP / SOCKS 混合代理端口</span>' +
          '<div class="port-number-row">' +
            '<span class="port-value' + (running ? '' : ' stopped') + '">' + esc(s.mixed_port) + '</span>' +
            '<div class="port-inline-actions">' +
              '<button class="icon-btn port-action-btn" type="button" data-action="copy-proxy" title="复制代理地址" aria-label="复制代理地址">' + icon('copy', 'sm') + '</button>' +
              '<button class="icon-btn port-action-btn" type="button" data-action="goto-settings" title="修改端口" aria-label="修改端口">' + icon('settings', 'sm') + '</button>' +
            '</div>' +
          '</div>' +
          '<span class="port-hint port-hint-lines">' + proxyHint(s) + '</span>' +
        '</div>' +
      '</section>' +
      '<section class="overview-sub-card" aria-labelledby="hero-title">' +
        '<div class="sub-card-info">' +
          '<div class="card-head overview-card-head"><h3>' + esc(subKicker) + '</h3></div>' +
          '<div class="sub-title-row">' +
            '<h1 id="hero-title">' + esc(subTitle) + '</h1>' +
            '<button class="icon-btn sub-update-btn' + (state.busy['overview-sub-update'] ? ' is-busy' : '') + '" type="button" data-action="overview-update-sub"' +
              (activeSub && !state.busy['overview-sub-update'] ? '' : ' disabled') +
              ' title="' + esc(activeSub ? '更新订阅并应用（拉取最新订阅并应用到当前配置，内核运行中自动重启）' : '当前配置不是由订阅生成，暂无订阅可更新') + '"' +
              ' aria-label="' + esc(state.busy['overview-sub-update'] ? '正在更新订阅' : '更新订阅并应用') + '">' +
              icon('refresh', 'sm') +
            '</button>' +
          '</div>' +
          '<dl class="sub-meta">' +
            '<div><dt>更新时间</dt><dd><span class="ellipsis-text" title="' + esc(subUpdated) + '">' + esc(subUpdated) + '</span></dd></div>' +
            '<div><dt>到期时间</dt><dd><span class="ellipsis-text" title="' + esc(expireText) + '">' + esc(expireText) + '</span>' + (expireExpired ? '<span class="badge err">已过期</span>' : '') + '</dd></div>' +
          '</dl>' +
        '</div>' +
        usageHTML +
      '</section>' +
      '<div class="overview-dashboard">' +
        '<section class="card overview-quick" aria-label="快捷控制">' +
          '<div class="quick-bar">' +
            '<div class="quick-seg">' +
              '<span class="quick-title">系统代理</span>' +
              '<div class="quick-control">' +
                '<input class="switch quick-switch" type="checkbox" id="overview-sysproxy-toggle" aria-label="系统代理">' +
              '</div>' +
            '</div>' +
            '<div class="quick-seg">' +
              '<span class="quick-title">TUN代理</span>' +
              '<div class="quick-control">' +
                '<input class="switch quick-switch" type="checkbox" id="overview-tun-toggle" aria-label="TUN代理">' +
              '</div>' +
            '</div>' +
            '<div class="quick-seg">' +
              '<span class="quick-title">TProxy代理</span>' +
              '<div class="quick-control">' +
                '<input class="switch quick-switch" type="checkbox" id="overview-tproxy-toggle" aria-label="TProxy代理">' +
              '</div>' +
            '</div>' +
            '<div class="quick-seg quick-seg-mode">' +
              '<span class="quick-title">代理模式</span>' +
              '<div class="quick-control">' +
                '<div class="btn-group" id="overview-mode-group" role="group" aria-label="代理模式">' + modeBtns + '</div>' +
              '</div>' +
            '</div>' +
          '</div>' +
        '</section>' +
      '</div>' +
      '<section class="overview-egress-card" aria-label="当前出口与代理信息">' +
        '<div class="overview-egress-pane">' +
          '<div class="egress-switcher">' +
            '<div class="egress-select-field"><span>代理分组</span>' +
              '<div class="oc-select" id="overview-group-select-wrap">' +
                '<button class="oc-select-trigger" type="button" id="overview-group-trigger" data-action="overview-open-select" data-select="group" aria-haspopup="listbox" aria-expanded="false" aria-label="快速切换代理分组" disabled>' +
                  '<span class="oc-select-value" id="overview-group-value">读取中…</span>' +
                  '<span class="oc-select-chevron">' + icon('chevron', 'sm') + '</span>' +
                '</button>' +
                '<div class="oc-select-menu" id="overview-group-menu" role="listbox" aria-label="代理分组" hidden></div>' +
              '</div>' +
            '</div>' +
            '<div class="egress-node-row">' +
              '<div class="egress-select-field"><span>节点</span>' +
                '<div class="oc-select" id="overview-node-select-wrap">' +
                  '<button class="oc-select-trigger" type="button" id="overview-node-trigger" data-action="overview-open-select" data-select="node" aria-haspopup="listbox" aria-expanded="false" aria-label="快速切换当前节点" disabled>' +
                    '<span class="oc-select-value" id="overview-node-value">读取中…</span>' +
                    '<span class="oc-select-delay" id="overview-node-delay" hidden></span>' +
                    '<span class="oc-select-chevron">' + icon('chevron', 'sm') + '</span>' +
                  '</button>' +
                  '<div class="oc-select-menu" id="overview-node-menu" role="listbox" aria-label="节点" hidden></div>' +
                '</div>' +
              '</div>' +
              '<div class="egress-node-actions">' +
                '<button class="icon-btn egress-action-btn" id="overview-node-test-btn" type="button" data-action="overview-test-group" title="测试当前分组节点延迟" aria-label="测试当前分组节点延迟" disabled>' + icon('activity', 'sm') + '</button>' +
                '<button class="icon-btn egress-action-btn egress-sort-btn" id="overview-node-sort-btn" type="button" data-action="overview-node-sort" title="排序：默认 · 点击按延迟排序" aria-label="排序节点" disabled>' + icon('sort', 'sm') + '</button>' +
                '<a class="icon-btn egress-action-btn egress-link-icon" href="#/proxies" title="代理与规则" aria-label="代理与规则">' + icon('arrowRight', 'sm') + '</a>' +
              '</div>' +
            '</div>' +
          '</div>' +
        '</div>' +
        '<div class="overview-egress-ip" aria-label="当前代理信息">' +
          '<div class="overview-ip-row-wrap">' +
            '<div id="overview-ip-box"><div class="loading-row">正在通过代理检测出口 IP…</div></div>' +
            '<label class="ip-auto-refresh" title="每 5 分钟自动刷新当前代理信息"><span>自动刷新</span><input class="switch" type="checkbox" id="overview-ip-auto"' + (state.overviewIPAuto ? ' checked' : '') + ' aria-label="自动刷新当前代理信息"></label>' +
            '<button class="icon-btn overview-ip-refresh" type="button" data-action="overview-refresh-ip" title="刷新当前代理信息" aria-label="刷新当前代理信息">' + icon('refresh', 'sm') + '</button>' +
          '</div>' +
        '</div>' +
      '</section>' +
      '<div class="live-strip overview-live" aria-label="流量统计">' +
        '<div class="live-chart">' +
          '<div class="live-chart-head">' +
            '<span class="live-chart-title">实时流量</span>' +
            '<div class="live-chart-tools">' +
              '<div class="btn-group live-range-group" role="group" aria-label="流量时间范围">' +
                TRAFFIC_RANGES.map(function (m) {
                  const on = trafficRange === m;
                  return '<button type="button" class="' + (on ? 'on' : '') + '" data-action="overview-traffic-range" data-range="' + m + '" aria-pressed="' + (on ? 'true' : 'false') + '" title="最近 ' + m + ' 分钟流量">' + m + '分</button>';
                }).join('') +
              '</div>' +
              '<div class="live-legend"><span class="key"><span class="swatch down"></span>下载</span><span class="key"><span class="swatch up"></span>上传</span></div>' +
            '</div>' +
          '</div>' +
          '<div class="traffic-plot">' +
            '<div class="traffic-axis" aria-hidden="true">' +
              '<span id="overview-axis-max">—</span>' +
              '<span id="overview-axis-mid">—</span>' +
              '<span id="overview-axis-min">0 B/s</span>' +
            '</div>' +
            '<div class="traffic-canvas" id="overview-traffic-canvas">' +
              '<svg class="spark" viewBox="0 0 120 36" preserveAspectRatio="none" aria-hidden="true">' +
                '<defs>' +
                  '<linearGradient id="overview-fill-down" x1="0" y1="0" x2="0" y2="1"><stop offset="0%" style="stop-color:var(--accent);stop-opacity:.22"/><stop offset="100%" style="stop-color:var(--accent);stop-opacity:0"/></linearGradient>' +
                  '<linearGradient id="overview-fill-up" x1="0" y1="0" x2="0" y2="1"><stop offset="0%" style="stop-color:var(--warn);stop-opacity:.18"/><stop offset="100%" style="stop-color:var(--warn);stop-opacity:0"/></linearGradient>' +
                '</defs>' +
                '<line class="grid" x1="0" y1="4" x2="120" y2="4"/><line class="grid" x1="0" y1="19.75" x2="120" y2="19.75"/><line class="base" x1="0" y1="35.5" x2="120" y2="35.5"/>' +
                '<path id="overview-area-down" class="area s-down-area" d=""></path>' +
                '<path id="overview-area-up" class="area s-up-area" d=""></path>' +
                '<path id="overview-spark-up" class="line s-up" d=""></path>' +
                '<path id="overview-spark-down" class="line s-down" d=""></path>' +
              '</svg>' +
              '<div id="overview-hover-line" class="chart-hover-line" hidden></div>' +
              '<div id="overview-hover-down" class="chart-dot down" hidden></div>' +
              '<div id="overview-hover-up" class="chart-dot up" hidden></div>' +
              '<div id="overview-chart-tip" class="chart-tip" hidden></div>' +
            '</div>' +
          '</div>' +
          '<div class="traffic-xaxis" aria-hidden="true">' +
            '<span class="traffic-xaxis-spacer"></span>' +
            '<div class="traffic-xaxis-labels">' +
              '<span id="overview-time-start">—</span>' +
              '<span id="overview-time-mid">—</span>' +
              '<span id="overview-time-end">—</span>' +
            '</div>' +
          '</div>' +
        '</div>' +
        '<div class="live-metrics overview-metrics">' +
          '<div class="live-stat metric-up-speed">' +
            '<span class="live-metric-ico">' + icon('arrowUp') + '</span>' +
            '<span class="live-metric-body"><span class="live-label">上传速度</span><span class="live-value"><span class="live-num" id="overview-rate-up">—</span></span></span>' +
          '</div>' +
          '<div class="live-stat metric-down-speed">' +
            '<span class="live-metric-ico">' + icon('arrowDown') + '</span>' +
            '<span class="live-metric-body"><span class="live-label">下载速度</span><span class="live-value"><span class="live-num" id="overview-rate-down">—</span></span></span>' +
          '</div>' +
          '<div class="live-stat metric-conn">' +
            '<span class="live-metric-ico">' + icon('connections') + '</span>' +
            '<span class="live-metric-body"><span class="live-label">活跃连接</span><span class="live-value"><span class="live-num" id="overview-conn-count">—</span></span></span>' +
          '</div>' +
          '<div class="live-stat metric-up-total">' +
            '<span class="live-metric-ico">' + icon('cloudUp') + '</span>' +
            '<span class="live-metric-body"><span class="live-label">上传量</span><span class="live-value"><span class="live-num" id="overview-total-up">—</span></span></span>' +
          '</div>' +
          '<div class="live-stat metric-down-total">' +
            '<span class="live-metric-ico">' + icon('cloudDown') + '</span>' +
            '<span class="live-metric-body"><span class="live-label">下载量</span><span class="live-value"><span class="live-num" id="overview-total-down">—</span></span></span>' +
          '</div>' +
          '<div class="live-stat metric-mem">' +
            '<span class="live-metric-ico">' + icon('cpu') + '</span>' +
            '<span class="live-metric-body"><span class="live-label">内核占用</span><span class="live-value"><span class="live-num" id="overview-mem">—</span></span></span>' +
          '</div>' +
        '</div>' +
      '</div>' +
      '<section class="card access-card" id="access-card" aria-label="访问检查">' +
        '<div class="access-head">' +
          '<div class="access-head-text"><h3 id="access-title">访问检查</h3><span class="hint" id="access-hint">通过当前代理检测常用网站访问延迟（每 30 秒自动刷新）</span></div>' +
          '<div class="access-toolbar" role="toolbar" aria-label="访问检查工具栏">' +
            '<button class="icon-btn access-mode" type="button" data-action="overview-access-mode" title="路由器模式（通过当前代理检测）" aria-label="切换检测模式">' + icon('router', 'sm') + '</button>' +
            '<button class="icon-btn access-unlock-btn" type="button" data-action="overview-access-view" title="切换到解锁检测" aria-label="切换到解锁检测">' + icon('globeCheck', 'sm') + '</button>' +
            '<button class="icon-btn access-unlock-config" type="button" data-action="overview-unlock-config" title="解锁服务选择" aria-label="解锁服务选择" hidden>' + icon('settings', 'sm') + '</button>' +
            '<button class="icon-btn access-refresh" type="button" data-action="overview-access-refresh" title="重新检测访问延迟" aria-label="重新检测访问延迟">' + icon('refresh', 'sm') + '</button>' +
          '</div>' +
        '</div>' +
        '<div class="access-grid" id="access-grid">' +
          ACCESS_SERVICES.map(function (svc) {
            return '<div class="access-item" data-access-svc="' + svc.id + '">' +
              '<div class="access-name"><span class="access-brand brand-' + svc.id + '">' + icon(svc.icon, 'sm') + '</span><span>' + esc(svc.name) + '</span></div>' +
              '<div class="access-latency-row"><span class="access-latency" id="access-latency-' + svc.id + '">--</span><span class="access-unit">ms</span><span class="access-dot testing" id="access-dot-' + svc.id + '" title="等待检测"></span></div>' +
              '<div class="access-spark" id="access-spark-' + svc.id + '"></div>' +
            '</div>';
          }).join('') +
        '</div>' +
        '<div class="unlock-grid" id="unlock-grid" hidden>' +
          UNLOCK_SERVICES.map(function (svc) {
            return '<div class="unlock-item" data-unlock-svc="' + svc.id + '">' +
              '<div class="unlock-name"><span class="unlock-dot testing" data-unlock-dot></span><span>' + esc(svc.name) + '</span></div>' +
              '<div class="unlock-status testing" data-unlock-status>检测中…</div>' +
              '<div class="unlock-region" data-unlock-region></div>' +
              '<div class="unlock-detail" data-unlock-detail></div>' +
            '</div>';
          }).join('') +
        '</div>' +
        '<div class="access-foot" id="access-foot">通过当前代理检测常用网站连通性与延迟</div>' +
      '</section>' +
      '<div class="overview-note">' +
        '<span>' + (st.profiles_count ? '配置文件目录共有 ' + st.profiles_count + ' 个 YAML 配置' : '还没有配置文件') + (st.subscription_count ? ' · ' + st.subscription_count + ' 个订阅' : '') + '</span>' +
        '<span class="links"><a href="#/logs">查看内核日志</a><a href="#/subscriptions">订阅与配置</a></span>' +
      '</div>';

    updateChrome();
    updateOverviewStats();
    updateOverviewLiveDOM();
    updateOverviewIPDOM();
    updateOverviewQuickDOM();
    updateOverviewEgressDOM();
    bindOverviewChartHover();
    if (running) {
      startOverviewLive();
      if (state.overviewIPAuto && !state.overviewIPTimer) scheduleOverviewIPAutoTimer();
    } else {
      stopOverviewLive();
      clearOverviewIPAutoTimer();
    }
    initOverviewAccess();
  }

  function updateOverviewStats() {
    updateOverviewLiveDOM();
  }

  async function loadOverviewStats() {
    if (!state.status || !state.status.core.running) {
      state.overviewExtra = null;
      updateOverviewLiveDOM();
      return;
    }
    if (state.overviewStatsLoading) return;
    state.overviewStatsLoading = true;
    try {
      const data = await api('/clash/connections');
      state.overviewExtra = {
        connections: Array.isArray(data && data.connections) ? data.connections.length : 0,
        downloadTotal: Number(data && data.downloadTotal) || 0,
        uploadTotal: Number(data && data.uploadTotal) || 0
      };
    } catch (err) {
      state.overviewExtra = { error: (err && err.message) || '读取失败' };
    } finally {
      state.overviewStatsLoading = false;
      updateOverviewLiveDOM();
    }
  }

  // ---------- 概览页：实时流量 / 快捷控制 / 当前代理 IP ----------

  function overviewWSURL(path) {
    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    return proto + '//' + location.host + BASE + '/clash/' + path;
  }

  function startOverviewLive() {
    const live = state.overviewLive;
    if (!live) return;
    if (!live.wsTraffic) {
      try {
        const ws = new WebSocket(overviewWSURL('traffic'));
        live.wsTraffic = ws;
        ws.onmessage = function (ev) {
          let d;
          try { d = JSON.parse(ev.data); } catch (e) { return; }
          live.up = Number(d.up) || 0;
          live.down = Number(d.down) || 0;
          live.samples.push({ up: live.up, down: live.down, t: Date.now() });
          while (live.samples.length > live.maxSamples) live.samples.shift();
          updateOverviewLiveDOM();
        };
        ws.onclose = function () {
          if (live.wsTraffic === ws) live.wsTraffic = null;
          if (route.page === 'overview' && state.status && state.status.core.running) {
            live.trafficRetry = setTimeout(function () { if (route.page === 'overview') startOverviewLive(); }, 3000);
          }
        };
        ws.onerror = function () { try { ws.close(); } catch (e) { /* 忽略 */ } };
      } catch (e) { live.wsTraffic = null; }
    }
    if (!live.wsMemory) {
      try {
        const ws = new WebSocket(overviewWSURL('memory'));
        live.wsMemory = ws;
        ws.onmessage = function (ev) {
          let d;
          try { d = JSON.parse(ev.data); } catch (e) { return; }
          live.mem = Number(d.inuse) || 0;
          updateOverviewLiveDOM();
        };
        ws.onclose = function () {
          if (live.wsMemory === ws) live.wsMemory = null;
          if (route.page === 'overview' && state.status && state.status.core.running) {
            live.memRetry = setTimeout(function () { if (route.page === 'overview') startOverviewLive(); }, 3000);
          }
        };
        ws.onerror = function () { try { ws.close(); } catch (e) { /* 忽略 */ } };
      } catch (e) { live.wsMemory = null; }
    }
  }

  function stopOverviewLive() {
    const live = state.overviewLive;
    if (!live) return;
    if (live.trafficRetry) { clearTimeout(live.trafficRetry); live.trafficRetry = null; }
    if (live.memRetry) { clearTimeout(live.memRetry); live.memRetry = null; }
    if (live.wsTraffic) { const ws = live.wsTraffic; live.wsTraffic = null; ws.onclose = null; ws.onmessage = null; ws.onerror = null; try { ws.close(); } catch (e) { /* 忽略 */ } }
    if (live.wsMemory) { const ws = live.wsMemory; live.wsMemory = null; ws.onclose = null; ws.onmessage = null; ws.onerror = null; try { ws.close(); } catch (e) { /* 忽略 */ } }
    stopOverviewAccessTimer();
  }

  // ---------- 概览页：访问检查（参考 OpenClash 常用网站延迟检测） ----------

  function accessLatencyClass(ms) {
    if (ms <= 500) return 'fast';
    if (ms <= 1000) return 'mid';
    return 'slow';
  }

  function accessSparkHTML(svcId) {
    const a = state.overviewAccess || {};
    const hist = (a.history && a.history[svcId]) || [];
    const w = 120, h = 28, pad = 5;
    if (hist.length < 2) {
      return '<svg class="access-spark-svg ghost" viewBox="0 0 120 28" aria-hidden="true"><path d="M18 18 C28 10, 36 22, 48 14 S70 10, 82 16 S102 8, 108 13"/></svg>';
    }
    const min = Math.min.apply(null, hist);
    const max = Math.max.apply(null, hist);
    const range = (max - min) || 1;
    const step = (w - pad * 2) / (hist.length - 1);
    const pts = hist.map(function (v, i) {
      return { x: pad + i * step, y: h - pad - ((v - min) / range) * (h - pad * 2) };
    });
    let d = 'M' + pts[0].x.toFixed(1) + ',' + pts[0].y.toFixed(1);
    for (let i = 1; i < pts.length; i++) {
      const p0 = pts[i - 1], p1 = pts[i];
      const cx = ((p0.x + p1.x) / 2).toFixed(1);
      d += ' C' + cx + ',' + p0.y.toFixed(1) + ' ' + cx + ',' + p1.y.toFixed(1) + ' ' + p1.x.toFixed(1) + ',' + p1.y.toFixed(1);
    }
    const last = pts[pts.length - 1];
    return '<svg class="access-spark-svg" viewBox="0 0 120 28" aria-hidden="true"><path d="' + d + '"/><circle cx="' + last.x.toFixed(1) + '" cy="' + last.y.toFixed(1) + '" r="2.4"/></svg>';
  }

  function storedAccessChoice(key, allowed, fallback) {
    try {
      const v = localStorage.getItem(key);
      return allowed.indexOf(v) >= 0 ? v : fallback;
    } catch (e) { return fallback; }
  }

  function storedUnlockServices() {
    try {
      const raw = localStorage.getItem('oc_unlock_services');
      if (!raw) return DEFAULT_UNLOCK_SERVICES.slice();
      const arr = JSON.parse(raw);
      if (!Array.isArray(arr)) return DEFAULT_UNLOCK_SERVICES.slice();
      const ids = UNLOCK_SERVICES.map(function (s) { return s.id; });
      const picked = arr.filter(function (id) { return ids.indexOf(id) >= 0; });
      return picked.length ? picked : DEFAULT_UNLOCK_SERVICES.slice();
    } catch (e) { return DEFAULT_UNLOCK_SERVICES.slice(); }
  }

  function saveUnlockServices(ids) {
    try { localStorage.setItem('oc_unlock_services', JSON.stringify(ids)); } catch (e) { /* 忽略存储失败 */ }
  }

  function openUnlockServicesDialog() {
    const a = state.overviewAccess;
    if (!a) return;
    const selected = (a.unlockServices && a.unlockServices.length ? a.unlockServices : DEFAULT_UNLOCK_SERVICES).slice();
    const rows = UNLOCK_SERVICES.map(function (svc) {
      const on = selected.indexOf(svc.id) >= 0;
      return '<label class="unlock-pick-row" data-pick-svc="' + esc(svc.id) + '">' +
        '<input type="checkbox" value="' + esc(svc.id) + '"' + (on ? ' checked' : '') + '>' +
        '<span class="unlock-pick-name">' + esc(svc.name) + '</span>' +
      '</label>';
    }).join('');
    openDialog({
      title: '解锁服务选择',
      body: '<div class="unlock-pick-list" id="unlock-pick-list" role="group" aria-label="解锁服务选择">' + rows + '</div>',
      extraFoot: '<span class="unlock-pick-count" id="unlock-pick-count">已选择 ' + selected.length + ' 个服务</span>',
      confirmText: '确定',
      cancelText: '取消',
      onOpen: function (dlg) {
        const list = $('#unlock-pick-list', dlg);
        const countEl = $('#unlock-pick-count', dlg);
        if (list) {
          list.addEventListener('change', function () {
            const n = list.querySelectorAll('input[type="checkbox"]:checked').length;
            if (countEl) countEl.textContent = '已选择 ' + n + ' 个服务';
          });
        }
      },
      onConfirm: function () {
        const list = $('#unlock-pick-list');
        if (!list) return false;
        const picked = Array.prototype.slice.call(list.querySelectorAll('input[type="checkbox"]:checked')).map(function (el) { return el.value; });
        if (!picked.length) throw new Error('请至少选择 1 个解锁检测服务');
        const ordered = UNLOCK_SERVICES.map(function (s) { return s.id; }).filter(function (id) { return picked.indexOf(id) >= 0; });
        a.unlockServices = ordered;
        saveUnlockServices(ordered);
        renderOverviewAccess();
        loadOverviewUnlock(true);
      }
    });
  }

  function renderOverviewAccess() {
    if (route.page !== 'overview') return;
    const grid = $('#access-grid');
    const ugrid = $('#unlock-grid');
    if (!grid || !ugrid) return;
    const a = state.overviewAccess || {};
    const st = state.status;
    const running = !!(st && st.core.running);
    const view = a.view === 'unlock' ? 'unlock' : 'access';
    const browserMode = a.mode === 'browser';
    const title = $('#access-title');
    const hint = $('#access-hint');
    grid.hidden = view !== 'access';
    ugrid.hidden = view !== 'unlock';
    if (title) title.textContent = view === 'unlock' ? '解锁检测' : '访问检查';
    if (hint) {
      hint.textContent = view === 'unlock'
        ? '通过当前代理检测流媒体与 AI 服务的地区解锁情况（每 30 秒自动刷新）'
        : (browserMode
          ? '由当前浏览器直连加载各站图标测速（浏览器模式，每 30 秒自动刷新）'
          : '通过当前代理检测常用网站访问延迟（路由器模式，每 30 秒自动刷新）');
    }
    const modeBtn = document.querySelector('.access-mode');
    if (modeBtn) {
      modeBtn.classList.toggle('is-browser', browserMode);
      const modeTitle = browserMode ? '当前：浏览器模式（点击切换为路由器模式）' : '当前：路由器模式（点击切换为浏览器模式）';
      modeBtn.title = modeTitle;
      modeBtn.setAttribute('aria-label', modeTitle);
    }
    const viewBtn = document.querySelector('.access-unlock-btn');
    if (viewBtn) {
      viewBtn.classList.toggle('is-on', view === 'unlock');
      const viewTitle = view === 'unlock' ? '返回访问检查' : '切换到解锁检测';
      viewBtn.title = viewTitle;
      viewBtn.setAttribute('aria-label', viewTitle);
    }
    const cfgBtn = document.querySelector('.access-unlock-config');
    if (cfgBtn) cfgBtn.hidden = view !== 'unlock';
    const loading = view === 'unlock' ? !!a.unlockLoading : !!a.loading;
    const btn = document.querySelector('.access-refresh');
    if (btn) {
      btn.disabled = !running || loading;
      btn.classList.toggle('is-busy', loading);
      const busyTitle = view === 'unlock' ? '重新检测解锁状态' : '重新检测访问延迟';
      btn.title = busyTitle;
      btn.setAttribute('aria-label', busyTitle);
    }
    const foot = $('#access-foot');
    if (view === 'unlock') {
      const uitems = Array.isArray(a.unlockItems) ? a.unlockItems : [];
      const ubyId = {};
      uitems.forEach(function (it) { if (it && it.id) ubyId[it.id] = it; });
      const selectedIds = (a.unlockServices && a.unlockServices.length ? a.unlockServices : DEFAULT_UNLOCK_SERVICES);
      UNLOCK_SERVICES.forEach(function (svc) {
        const el = ugrid.querySelector('[data-unlock-svc="' + svc.id + '"]');
        if (!el) return;
        const picked = selectedIds.indexOf(svc.id) >= 0;
        el.hidden = !picked;
        if (!picked) return;
        const item = ubyId[svc.id];
        const dot = el.querySelector('[data-unlock-dot]');
        const statusEl = el.querySelector('[data-unlock-status]');
        const regionEl = el.querySelector('[data-unlock-region]');
        const detailEl = el.querySelector('[data-unlock-detail]');
        let stateCls = 'testing';
        let label = '检测中…';
        let region = '';
        let detail = '';
        if (!running) {
          stateCls = 'idle';
          label = '内核未运行';
        } else if (a.unlockLoading && !item) {
          stateCls = 'testing';
          label = '检测中…';
        } else if (a.unlockError && !item) {
          stateCls = 'error';
          label = '检测失败';
          detail = a.unlockError;
        } else if (item) {
          stateCls = item.status || 'error';
          if (item.status === 'unlocked') label = '已解锁';
          else if (item.status === 'partial') label = '部分可用';
          else if (item.status === 'blocked') label = '未解锁';
          else { stateCls = 'error'; label = '检测失败'; }
          region = item.region || '';
          detail = item.detail || '';
        }
        el.classList.remove('unlocked', 'partial', 'blocked', 'error', 'testing', 'idle');
        el.classList.add(stateCls);
        if (dot) dot.className = 'unlock-dot ' + stateCls;
        if (statusEl) { statusEl.textContent = label; statusEl.className = 'unlock-status ' + stateCls; }
        if (regionEl) regionEl.textContent = region ? ('地区 ' + region) : '';
        if (detailEl) { detailEl.textContent = detail; detailEl.title = detail; }
      });
      if (foot) {
        if (!running) foot.textContent = '内核未运行，启动后可进行解锁检测';
        else if (a.unlockError) foot.textContent = '解锁检测失败：' + a.unlockError;
        else if (a.unlockLoading) foot.textContent = '正在通过当前代理检测服务解锁状态…';
        else if (a.unlockLastAt) foot.textContent = '最近检测：' + fmtTime(a.unlockLastAt) + ' · 通过当前代理检测流媒体与 AI 服务解锁状态';
        else foot.textContent = '通过当前代理检测流媒体与 AI 服务解锁状态';
      }
      return;
    }
    const items = Array.isArray(a.items) ? a.items : [];
    const byId = {};
    items.forEach(function (it) { if (it && it.id) byId[it.id] = it; });
    ACCESS_SERVICES.forEach(function (svc) {
      const el = grid.querySelector('[data-access-svc="' + svc.id + '"]');
      if (!el) return;
      const item = byId[svc.id];
      const latEl = el.querySelector('.access-latency');
      const dotEl = el.querySelector('.access-dot');
      const sparkEl = el.querySelector('.access-spark');
      let grade = 'testing';
      let latText = '--';
      let dotTitle = '等待检测';
      if (!running) {
        dotTitle = '内核未运行';
      } else if (a.loading && !item) {
        dotTitle = '正在检测…';
      } else if (a.error && !item) {
        grade = 'err';
        dotTitle = a.error;
      } else if (item) {
        if (item.status === 'ok' && item.latency_ms > 0) {
          grade = accessLatencyClass(item.latency_ms);
          latText = String(Math.round(item.latency_ms));
          dotTitle = '访问正常（' + latText + ' ms）';
        } else if (item.status === 'timeout') {
          grade = 'err';
          dotTitle = '访问超时';
        } else {
          grade = 'err';
          dotTitle = item.error ? ('访问失败：' + item.error) : '访问失败';
        }
      }
      el.classList.toggle('is-err', grade === 'err');
      if (latEl) { latEl.textContent = latText; latEl.className = 'access-latency ' + grade; }
      if (dotEl) { dotEl.className = 'access-dot ' + grade; dotEl.title = dotTitle; }
      if (sparkEl) {
        sparkEl.className = 'access-spark ' + (grade === 'err' ? 'slow' : grade);
        if (item && item.status && item.status !== 'ok') {
          sparkEl.innerHTML = '<span class="access-spark-err">' + esc(item.status === 'timeout' ? '访问超时' : '访问失败') + '</span>';
        } else {
          sparkEl.innerHTML = accessSparkHTML(svc.id);
        }
      }
    });
    if (foot) {
      const via = browserMode ? '当前浏览器直连加载各站图标测速' : '当前代理检测常用网站连通性与延迟';
      if (!running) foot.textContent = '内核未运行，启动后自动检测常用网站访问延迟';
      else if (a.error) foot.textContent = '访问检查失败：' + a.error;
      else if (a.loading) foot.textContent = browserMode ? '正在通过浏览器直连检测常用网站访问速度…' : '正在通过当前代理检测常用网站访问延迟…';
      else if (a.lastAt) foot.textContent = '最近检测：' + fmtTime(a.lastAt) + ' · 通过' + via;
      else foot.textContent = '通过' + via;
    }
  }

  function probeAccessInBrowser() {
    return Promise.all(ACCESS_SERVICES.map(function (svc) {
      return new Promise(function (resolve) {
        const nowFn = (window.performance && performance.now) ? function () { return performance.now(); } : function () { return Date.now(); };
        const start = nowFn();
        let done = false;
        let timer = null;
        const finish = function (item) {
          if (done) return;
          done = true;
          if (timer) clearTimeout(timer);
          resolve(item);
        };
        timer = setTimeout(function () {
          finish({ id: svc.id, name: svc.name, status: 'timeout', error: '加载超时' });
        }, 6000);
        const img = new Image();
        img.onload = function () {
          finish({ id: svc.id, name: svc.name, status: 'ok', latency_ms: Math.max(1, Math.round(nowFn() - start)) });
        };
        img.onerror = function () {
          finish({ id: svc.id, name: svc.name, status: 'denied', error: '加载失败' });
        };
        img.src = svc.favicon + '?_oc=' + Date.now();
      });
    }));
  }

  async function loadOverviewAccess(force) {
    const a = state.overviewAccess;
    if (!a) return;
    if (a.view === 'unlock') { await loadOverviewUnlock(force); return; }
    const st = state.status;
    if (!st || !st.core.running) { renderOverviewAccess(); return; }
    if (a.loading) return;
    if (!force && a.lastAt && Date.now() - a.lastAt < 15000) return;
    const mode = a.mode === 'browser' ? 'browser' : 'router';
    a.loading = true;
    a.error = '';
    renderOverviewAccess();
    try {
      let items;
      if (mode === 'browser') {
        items = await probeAccessInBrowser();
      } else {
        const res = await fetch(BASE + '/api/access/check', { headers: { Accept: 'application/json' } });
        const data = await res.json().catch(function () { return null; });
        if (!res.ok) throw new Error((data && (data.error || data.message)) || ('访问检查失败（HTTP ' + res.status + '）'));
        items = Array.isArray(data && data.items) ? data.items : [];
      }
      if (a.mode !== mode || a.view !== 'access') return;
      a.items = items;
      a.lastAt = Date.now();
      a.items.forEach(function (item) {
        if (item && item.id && item.status === 'ok' && item.latency_ms > 0) {
          const hist = a.history[item.id] || (a.history[item.id] = []);
          hist.push(Math.round(item.latency_ms));
          if (hist.length > 10) hist.shift();
        }
      });
    } catch (err) {
      if (a.mode === mode && a.view === 'access') a.error = (err && err.message) || '访问检查失败';
    } finally {
      a.loading = false;
      renderOverviewAccess();
    }
  }

  async function loadOverviewUnlock(force) {
    const a = state.overviewAccess;
    if (!a) return;
    const st = state.status;
    if (!st || !st.core.running) { renderOverviewAccess(); return; }
    if (a.unlockLoading) { a.unlockReload = true; return; }
    if (!force && a.unlockLastAt && Date.now() - a.unlockLastAt < 15000) return;
    const selected = (a.unlockServices && a.unlockServices.length ? a.unlockServices : DEFAULT_UNLOCK_SERVICES).slice();
    const sig = selected.join(',');
    a.unlockLoading = true;
    a.unlockError = '';
    renderOverviewAccess();
    try {
      const res = await fetch(BASE + '/api/access/unlock?services=' + encodeURIComponent(sig), { headers: { Accept: 'application/json' } });
      const data = await res.json().catch(function () { return null; });
      if (!res.ok) throw new Error((data && (data.error || data.message)) || ('解锁检测失败（HTTP ' + res.status + '）'));
      const nowSig = (a.unlockServices && a.unlockServices.length ? a.unlockServices : DEFAULT_UNLOCK_SERVICES).join(',');
      if (nowSig !== sig) { a.unlockReload = true; return; }
      a.unlockItems = Array.isArray(data && data.items) ? data.items : [];
      a.unlockLastAt = Date.now();
    } catch (err) {
      a.unlockError = (err && err.message) || '解锁检测失败';
    } finally {
      a.unlockLoading = false;
      renderOverviewAccess();
      if (a.unlockReload) { a.unlockReload = false; loadOverviewUnlock(true); }
    }
  }

  function stopOverviewAccessTimer() {
    const a = state.overviewAccess;
    if (a && a.timer) { clearInterval(a.timer); a.timer = null; }
  }

  function initOverviewAccess() {
    const a = state.overviewAccess;
    if (!a) return;
    if (a.timer) { clearInterval(a.timer); a.timer = null; }
    renderOverviewAccess();
    const st = state.status;
    const running = !!(st && st.core.running);
    if (!running) return;
    if (a.view === 'unlock') {
      if (!a.unlockLoading && (!a.unlockItems || (a.unlockLastAt && Date.now() - a.unlockLastAt > 60000))) loadOverviewUnlock(false);
    } else if (!a.loading && (!a.items || (a.lastAt && Date.now() - a.lastAt > 60000))) {
      loadOverviewAccess(false);
    }
    a.timer = setInterval(function () {
      if (document.hidden || route.page !== 'overview') return;
      if (a.view === 'unlock') loadOverviewUnlock(false);
      else loadOverviewAccess(false);
    }, 30000);
  }

  function toggleOverviewAccessMode() {
    const a = state.overviewAccess;
    if (!a) return;
    a.mode = a.mode === 'browser' ? 'router' : 'browser';
    try { localStorage.setItem('oc_access_mode', a.mode); } catch (e) { /* 忽略存储失败 */ }
    a.lastAt = 0;
    a.items = null;
    a.history = {};
    a.error = '';
    renderOverviewAccess();
    loadOverviewAccess(true);
  }

  function toggleOverviewAccessView() {
    const a = state.overviewAccess;
    if (!a) return;
    a.view = a.view === 'unlock' ? 'access' : 'unlock';
    try { localStorage.setItem('oc_access_view', a.view); } catch (e) { /* 忽略存储失败 */ }
    renderOverviewAccess();
    if (a.view === 'unlock') loadOverviewUnlock(false);
    else loadOverviewAccess(false);
  }

  function overviewTrafficRangeMin() {
    return TRAFFIC_RANGES.indexOf(state.overviewTrafficRange) >= 0 ? state.overviewTrafficRange : 1;
  }

  function overviewTrafficWindowN() {
    return overviewTrafficRangeMin() * 60;
  }

  function updateOverviewLiveDOM() {
    if (route.page !== 'overview') return;
    const live = state.overviewLive || {};
    const st = state.status;
    const running = !!(st && st.core.running);
    const setText = function (id, text) { const el = $('#' + id); if (el) el.textContent = text; };
    setText('overview-rate-down', running ? fmtBytes(Number(live.down) || 0) + '/s' : '—');
    setText('overview-rate-up', running ? fmtBytes(Number(live.up) || 0) + '/s' : '—');
    setText('overview-mem', running && live.mem > 0 ? fmtBytes(live.mem) : '—');
    const ex = state.overviewExtra;
    const connCount = running && ex && !ex.error && ex.connections != null ? ex.connections : null;
    setText('overview-conn-count', !running ? '—' : (connCount === null ? '—' : String(connCount)));
    setText('overview-total-down', running && ex && !ex.error ? fmtBytes(Number(ex.downloadTotal) || 0) : '—');
    setText('overview-total-up', running && ex && !ex.error ? fmtBytes(Number(ex.uploadTotal) || 0) : '—');

    // 横坐标时间标签：按采样间隔推算当前图表时间窗口的起点 / 中点 / 终点
    const timeLabel = function (ts) {
      const d = new Date(ts);
      const p = function (n) { return String(n).padStart(2, '0'); };
      return p(d.getHours()) + ':' + p(d.getMinutes()) + ':' + p(d.getSeconds());
    };
    const maxN = overviewTrafficWindowN();
    const axisSamples = running ? (live.samples || []).slice(-maxN) : [];
    if (!running || !axisSamples.length) {
      setText('overview-time-start', '—');
      setText('overview-time-mid', '—');
      setText('overview-time-end', '—');
    } else {
      const lastT = axisSamples[axisSamples.length - 1].t || Date.now();
      let intervalMs = 1000;
      if (axisSamples.length > 1) {
        const span = lastT - (axisSamples[0].t || lastT);
        if (span > 0) intervalMs = span / (axisSamples.length - 1);
      }
      const startT = lastT - intervalMs * (maxN - 1);
      const midT = lastT - intervalMs * (maxN - 1) / 2;
      setText('overview-time-start', timeLabel(startT));
      setText('overview-time-mid', timeLabel(midT));
      setText('overview-time-end', timeLabel(lastT));
    }

    const downEl = $('#overview-spark-down');
    const upEl = $('#overview-spark-up');
    if (downEl && upEl) {
      const samples = running ? (live.samples || []).slice(-maxN) : [];
      let peak = 0;
      samples.forEach(function (s) { if (s.down > peak) peak = s.down; if (s.up > peak) peak = s.up; });
      const scaleMax = trafficNiceMax(peak);
      live.scaleMax = scaleMax;
      setText('overview-axis-max', fmtBytes(scaleMax) + '/s');
      setText('overview-axis-mid', fmtBytes(scaleMax / 2) + '/s');
      setText('overview-axis-min', '0 B/s');
      const offset = maxN - samples.length;
      const series = function (key) {
        const pts = samples.map(function (s, i) {
          const x = ((offset + i) / (maxN - 1)) * 120;
          const ratio = Math.min(1, (Number(s[key]) || 0) / scaleMax);
          return { x: x, y: 35.5 - ratio * 31.5 };
        });
        const line = trafficSmoothPath(pts);
        const area = pts.length
          ? line + ' L' + pts[pts.length - 1].x.toFixed(2) + ',35.5 L' + pts[0].x.toFixed(2) + ',35.5 Z'
          : '';
        return { line: line, area: area };
      };
      const downSeries = series('down');
      const upSeries = series('up');
      downEl.setAttribute('d', downSeries.line);
      upEl.setAttribute('d', upSeries.line);
      const areaDown = $('#overview-area-down');
      const areaUp = $('#overview-area-up');
      if (areaDown) areaDown.setAttribute('d', downSeries.area);
      if (areaUp) areaUp.setAttribute('d', upSeries.area);
    }
    if (live.hoverRatio != null) renderOverviewTrafficHover();
    else hideOverviewTrafficHover();
  }

  function hideOverviewTrafficHover() {
    ['overview-hover-line', 'overview-hover-down', 'overview-hover-up', 'overview-chart-tip'].forEach(function (id) {
      const el = $('#' + id);
      if (el) el.hidden = true;
    });
  }

  function renderOverviewTrafficHover() {
    const live = state.overviewLive || {};
    const st = state.status;
    const running = !!(st && st.core.running);
    const maxN = overviewTrafficWindowN();
    const samples = running ? (live.samples || []).slice(-maxN) : [];
    const canvas = $('#overview-traffic-canvas');
    if (!canvas || !samples.length || live.hoverRatio == null) {
      hideOverviewTrafficHover();
      return;
    }
    const offset = maxN - samples.length;
    const idx = Math.max(0, Math.min(samples.length - 1, Math.round(live.hoverRatio * (maxN - 1) - offset)));
    const s = samples[idx];
    const xPct = ((offset + idx) / (maxN - 1)) * 100;
    const scaleMax = live.scaleMax || 1024;
    const yPct = function (v) {
      const ratio = Math.min(1, (Number(v) || 0) / scaleMax);
      return ((4 + (1 - ratio) * 31.5) / 36) * 100;
    };
    const line = $('#overview-hover-line');
    const dotDown = $('#overview-hover-down');
    const dotUp = $('#overview-hover-up');
    const tip = $('#overview-chart-tip');
    if (line) {
      line.hidden = false;
      line.style.left = xPct.toFixed(2) + '%';
    }
    if (dotDown) {
      dotDown.hidden = false;
      dotDown.style.left = xPct.toFixed(2) + '%';
      dotDown.style.top = yPct(s.down).toFixed(2) + '%';
    }
    if (dotUp) {
      dotUp.hidden = false;
      dotUp.style.left = xPct.toFixed(2) + '%';
      dotUp.style.top = yPct(s.up).toFixed(2) + '%';
    }
    if (tip) {
      tip.hidden = false;
      tip.innerHTML =
        '<div class="chart-tip-time">' + esc(fmtClock(s.t)) + '</div>' +
        '<div class="chart-tip-row"><span class="swatch down"></span><span class="chart-tip-label">下载</span><strong>' + esc(fmtBytes(Number(s.down) || 0) + '/s') + '</strong></div>' +
        '<div class="chart-tip-row"><span class="swatch up"></span><span class="chart-tip-label">上传</span><strong>' + esc(fmtBytes(Number(s.up) || 0) + '/s') + '</strong></div>';
      const rect = canvas.getBoundingClientRect();
      const xPx = (xPct / 100) * rect.width;
      const flip = xPct > 64;
      tip.classList.toggle('flip', flip);
      tip.style.left = Math.max(0, Math.min(rect.width, xPx + (flip ? -10 : 10))) + 'px';
    }
  }

  function bindOverviewChartHover() {
    const canvas = $('#overview-traffic-canvas');
    if (!canvas) return;
    const move = function (ev) {
      const rect = canvas.getBoundingClientRect();
      if (!rect.width) return;
      const ratio = Math.max(0, Math.min(1, (ev.clientX - rect.left) / rect.width));
      state.overviewLive.hoverRatio = ratio;
      renderOverviewTrafficHover();
    };
    const leave = function () {
      state.overviewLive.hoverRatio = null;
      hideOverviewTrafficHover();
    };
    canvas.addEventListener('pointermove', move);
    canvas.addEventListener('pointerleave', leave);
    canvas.addEventListener('pointercancel', leave);
    if (state.overviewLive && state.overviewLive.hoverRatio != null) renderOverviewTrafficHover();
  }

  async function loadOverviewSysProxy() {
    if (!state.status) return;
    try {
      state.overviewSysProxy = await api('/api/system-proxy');
    } catch (err) {
      state.overviewSysProxy = { available: false, helper_error: (err && err.message) || '读取系统代理状态失败' };
    }
    if (route.page === 'overview') updateOverviewQuickDOM();
  }

  function updateOverviewIPDOM() {
    const box = $('#overview-ip-box');
    if (!box) return;
    const st = state.status;
    const running = !!(st && st.core.running);
    const ip = state.overviewIP || { loading: false, data: null, error: '' };
    const refreshBtn = $('.overview-ip-refresh');
    if (refreshBtn) refreshBtn.classList.toggle('is-busy', !!ip.loading);
    if (!running) {
      box.innerHTML = '<div class="ip-empty">内核未运行，启动后显示当前代理出口 IP。</div>';
      return;
    }
    if (ip.loading && !ip.data) {
      box.innerHTML = '<div class="loading-row">正在通过代理检测出口 IP…</div>';
      return;
    }
    if (ip.error && !ip.data) {
      box.innerHTML =
        '<div class="ip-unavailable">' +
          '<span class="ip-unavailable-title">' + icon('alert', 'sm') + '无法获取出口 IP</span>' +
          '<span class="ip-unavailable-sub" title="' + esc(ip.error) + '">当前节点可能不可用，或查询服务暂不可达；请稍后点击右侧刷新重试</span>' +
        '</div>';
      return;
    }
    if (!ip.data) {
      box.innerHTML = '<div class="loading-row">正在通过代理检测出口 IP…</div>';
      return;
    }
    const d = ip.data;
    const locParts = [];
    [d.region || '', d.city || ''].forEach(function (v) {
      v = String(v || '').trim();
      if (v && locParts.indexOf(v) < 0) locParts.push(v);
    });
    const country = String(d.country || d.country_code || '').trim();
    const ispTitle = d.isp ? (d.isp + (d.asn ? ' · ' + d.asn : '')) : '';
    const sourceTitle = [d.source, d.updated_at ? fmtTime(d.updated_at) : '', d.cached ? '缓存' : '', ip.loading ? '刷新中…' : ''].filter(Boolean).join(' · ');
    const ipVal = d.ip || '—';
    const countryVal = country || '—';
    const locVal = locParts.length ? locParts.join(' · ') : '—';
    const tzVal = fmtTimezone(d.timezone) || '—';
    box.innerHTML =
      '<div class="ip-row">' +
        '<div class="ip-col"><span class="ip-col-label">查询出口 IP</span><span class="ip-col-value mono" title="' + esc(ipVal + (sourceTitle ? ' · ' + sourceTitle : '')) + '">' + esc(ipVal) + '</span></div>' +
        '<div class="ip-col"><span class="ip-col-label">国家/地区</span><span class="ip-col-value" title="' + esc(countryVal + (ispTitle ? ' · ' + ispTitle : '')) + '">' + esc(countryVal) + '</span></div>' +
        '<div class="ip-col"><span class="ip-col-label">位置</span><span class="ip-col-value" title="' + esc(locVal + (ispTitle ? ' · ' + ispTitle : '')) + '">' + esc(locVal) + '</span></div>' +
        '<div class="ip-col"><span class="ip-col-label">时区</span><span class="ip-col-value" title="' + esc(tzVal + (sourceTitle ? ' · ' + sourceTitle : '')) + '">' + esc(tzVal) + '</span></div>' +
      '</div>' +
      (ip.error ? '<div class="ip-unavailable-sub ip-refresh-warn" title="' + esc(ip.error) + '">刷新失败，显示上次结果</div>' : '');
  }

  function clearOverviewIPAutoTimer() {
    if (state.overviewIPTimer) {
      clearTimeout(state.overviewIPTimer);
      state.overviewIPTimer = null;
    }
  }

  function scheduleOverviewIPAutoTimer() {
    clearOverviewIPAutoTimer();
    if (!state.overviewIPAuto || route.page !== 'overview') return;
    const st = state.status;
    if (!st || !st.core.running) return;
    state.overviewIPTimer = setTimeout(function () {
      state.overviewIPTimer = null;
      if (route.page !== 'overview' || !state.overviewIPAuto) return;
      const cur = state.status;
      if (!cur || !cur.core.running) return;
      if (document.hidden) { scheduleOverviewIPAutoTimer(); return; }
      loadOverviewIP(true).then(function () {}, function () {}).then(function () {
        scheduleOverviewIPAutoTimer();
      });
    }, OVERVIEW_IP_REFRESH_MS);
  }

  async function loadOverviewIP(force) {
    const st = state.status;
    const running = !!(st && st.core.running);
    if (!running) {
      state.overviewIP = { loading: false, data: null, error: '' };
      clearOverviewIPAutoTimer();
      if (route.page === 'overview') updateOverviewIPDOM();
      return;
    }
    const cur = state.overviewIP || { loading: false, data: null, error: '' };
    if (cur.loading) return;
    state.overviewIP = { loading: true, data: force ? null : cur.data, error: '' };
    updateOverviewIPDOM();
    try {
      const data = await api('/api/egress/ip' + (force ? '?refresh=1' : ''));
      if (data && data.error) {
        state.overviewIP = { loading: false, data: force ? null : cur.data, error: data.error };
      } else {
        state.overviewIP = { loading: false, data: data || null, error: '' };
      }
    } catch (err) {
      state.overviewIP = { loading: false, data: force ? null : cur.data, error: (err && err.message) || '获取出口 IP 失败' };
    } finally {
      if (route.page === 'overview') {
        updateOverviewIPDOM();
        scheduleOverviewIPAutoTimer();
      }
    }
  }

  function overviewQuickNodeInfo() {
    const st = state.status;
    if (!st || !st.core.running) return { hint: '内核未运行' };
    const mode = (st.settings && st.settings.mode) || 'rule';
    if (mode === 'direct') return { hint: '直连模式不经过代理组' };
    const e = state.overviewEgress || {};
    if (!e.map || !e.chain) return { hint: e.error ? e.error : '正在解析当前出口…' };
    const map = e.map;
    let deepest = '';
    (e.chain || []).forEach(function (n) {
      if (map[n] && Array.isArray(map[n].all)) deepest = n;
    });
    if (!deepest) return { hint: '当前出口不是可切换的代理组' };
    const g = map[deepest];
    const type = String(g.type || '').toLowerCase();
    if (type !== 'selector') return { hint: '当前分组「' + deepest + '」不支持手动切换' };
    return { group: deepest, now: g.now || '', members: Array.isArray(g.all) ? g.all.slice() : [] };
  }

  function updateOverviewQuickDOM() {
    if (route.page !== 'overview') return;
    const st = state.status;
    const s = (st && st.settings) || state.settings || {};
    const modeNow = s.mode || 'rule';
    $$('#overview-mode-group [data-action="overview-set-mode"]').forEach(function (btn) {
      btn.classList.toggle('on', btn.dataset.mode === modeNow);
      btn.disabled = !!state.busy['overview-mode'];
    });

    const tunOn = !!s.tun_enable;
    const tunToggle = $('#overview-tun-toggle');
    if (tunToggle) {
      tunToggle.checked = tunOn;
      tunToggle.disabled = !!state.busy['overview-tun'];
      tunToggle.title = tunOn ? 'TUN代理已开启' : 'TUN代理未开启';
    }

    const tproxyOn = !!s.tproxy_enable;
    const tproxyToggle = $('#overview-tproxy-toggle');
    if (tproxyToggle) {
      tproxyToggle.checked = tproxyOn;
      tproxyToggle.disabled = !!state.busy['overview-tproxy'];
      tproxyToggle.title = tproxyOn ? 'TProxy代理已开启' : 'TProxy代理未开启';
    }

    const sp = state.overviewSysProxy;
    const spToggle = $('#overview-sysproxy-toggle');
    if (spToggle) {
      const busy = !!state.busy['overview-sysproxy'];
      if (!sp) {
        spToggle.title = '系统代理读取中…';
        spToggle.checked = false;
        spToggle.disabled = true;
      } else if (!sp.available) {
        spToggle.title = sp.helper_error || '系统代理不可用';
        spToggle.checked = false;
        spToggle.disabled = true;
      } else {
        spToggle.title = sp.proxy_url || (sp.enabled ? '系统代理已开启' : '系统代理未开启');
        spToggle.checked = !!sp.enabled;
        spToggle.disabled = busy;
      }
    }
  }

  async function overviewSetMode(mode) {
    const st = state.status;
    if (!st || state.busy['overview-mode']) return;
    if (((st.settings && st.settings.mode) || 'rule') === mode) return;
    state.busy['overview-mode'] = true;
    updateOverviewQuickDOM();
    try {
      const res = await api('/api/settings', { method: 'PUT', body: { mode: mode } });
      if (res && res.settings) {
        state.settings = res.settings;
        if (state.status) state.status.settings = res.settings;
      }
      showWarnings(res && res.warnings);
      toast('代理模式已切换为「' + (MODE_LABELS[mode] || mode) + '」', 'ok', 2200);
      await refreshStatus(true);
      state.overviewEgress.key = '';
      state.overviewEgress.pickGroup = '';
      state.overviewEgress.activeGroup = '';
      // 先清空旧出口链，避免模式切换期间沿用上一模式的默认分组
      state.overviewEgress.chain = null;
      if (route.page === 'overview') {
        renderOverview();
        await loadOverviewEgress(true);
        await loadOverviewIP(true);
      }
    } catch (err) {
      toast((err && err.message) || '切换代理模式失败', 'error');
    } finally {
      delete state.busy['overview-mode'];
      if (route.page === 'overview') updateOverviewQuickDOM();
    }
  }

  async function overviewToggleTun() {
    const st = state.status;
    if (!st || state.busy['overview-tun']) return;
    const cur = !!(st.settings && st.settings.tun_enable);
    state.busy['overview-tun'] = true;
    updateOverviewQuickDOM();
    try {
      const res = await api('/api/tun', { method: 'PUT', body: { enable: !cur } });
      if (res && res.settings) {
        state.settings = res.settings;
        if (state.status) state.status.settings = res.settings;
      }
      showWarnings(res && res.warnings);
      toast(!cur ? 'TUN代理已开启' : 'TUN代理已关闭', 'ok', 2400);
      await refreshStatus(true);
      if (route.page === 'overview') {
        renderOverview();
        loadOverviewStats();
        await loadOverviewEgress(true);
        await loadOverviewIP(true);
      }
    } catch (err) {
      toast((err && err.message) || '切换 TUN 失败', 'error', 9000);
    } finally {
      delete state.busy['overview-tun'];
      if (route.page === 'overview') updateOverviewQuickDOM();
    }
  }

  async function overviewToggleTproxy() {
    const st = state.status;
    if (!st || state.busy['overview-tproxy']) return;
    const cur = !!(st.settings && st.settings.tproxy_enable);
    state.busy['overview-tproxy'] = true;
    updateOverviewQuickDOM();
    try {
      const res = await api('/api/tproxy', { method: 'PUT', body: { enable: !cur } });
      if (res && res.settings) {
        state.settings = res.settings;
        if (state.status) state.status.settings = res.settings;
      }
      showWarnings(res && res.warnings);
      toast(!cur ? 'TProxy代理已开启' : 'TProxy代理已关闭', 'ok', 2400);
      await refreshStatus(true);
      if (route.page === 'overview') {
        renderOverview();
        loadOverviewStats();
        await loadOverviewEgress(true);
        await loadOverviewIP(true);
      }
    } catch (err) {
      toast((err && err.message) || '切换 TProxy 失败', 'error', 9000);
      await refreshStatus(true).catch(function () {});
    } finally {
      delete state.busy['overview-tproxy'];
      if (route.page === 'overview') updateOverviewQuickDOM();
    }
  }

  async function overviewToggleSysProxy() {
    if (state.busy['overview-sysproxy']) return;
    let sp = state.overviewSysProxy;
    if (!sp) {
      await loadOverviewSysProxy();
      sp = state.overviewSysProxy;
    }
    if (!sp) return;
    if (!sp.available) {
      toast(sp.helper_error || '系统代理不可用', 'error', 7000);
      return;
    }
    state.busy['overview-sysproxy'] = true;
    updateOverviewQuickDOM();
    try {
      const res = await api('/api/system-proxy', { method: 'PUT', body: { enable: !sp.enabled } });
      if (res && res.system) state.overviewSysProxy = res.system;
      toast(!sp.enabled ? '系统代理已开启（新会话生效）' : '系统代理已关闭', 'ok', 2400);
    } catch (err) {
      toast((err && err.message) || '切换系统代理失败', 'error', 9000);
      await loadOverviewSysProxy();
    } finally {
      delete state.busy['overview-sysproxy'];
      if (route.page === 'overview') updateOverviewQuickDOM();
    }
  }

  async function overviewUpdateSubscription() {
    if (state.busy['overview-sub-update']) return;
    const st = state.status;
    const active = st && st.settings && st.settings.selected_profile;
    const activeProfile = (state.profiles || []).find(function (p) { return p.name === active; }) || null;
    const activeSub = activeProfile && activeProfile.subscription_id
      ? (state.subscriptions || []).find(function (sub) { return sub.id === activeProfile.subscription_id; }) || null
      : null;
    if (!activeSub) {
      toast('当前配置不是由订阅生成，暂无订阅可更新', 'info', 2600);
      return;
    }
    state.busy['overview-sub-update'] = true;
    if (route.page === 'overview') renderOverview();
    try {
      const res = await api('/api/subscriptions/' + encodeURIComponent(activeSub.id) + '/update', { method: 'POST' });
      if (res && res.ok) {
        const status = res.subscription && res.subscription.last_status;
        toast(status === 'not_modified' ? '订阅内容已是最新，配置已保持应用' : '订阅已更新并应用到当前配置', 'ok', 3000);
        showWarnings(res.warnings);
      } else {
        toast((res && res.error) || '更新订阅失败', 'error', 9000);
      }
    } catch (err) {
      toast((err && err.message) || '更新订阅失败', 'error', 9000);
    }
    try {
      await Promise.all([
        loadSubscriptions().catch(function () {}),
        loadProfiles().catch(function () {}),
        refreshStatus(true).catch(function () {})
      ]);
      updateChrome();
    } catch (err) { /* 状态刷新失败不覆盖更新结果提示 */ }
    delete state.busy['overview-sub-update'];
    if (route.page === 'overview') {
      renderOverview();
      loadOverviewStats();
      loadOverviewEgress(true);
      loadOverviewIP(true);
    }
  }

  async function overviewTestSelectedGroup() {
    if (state.busy['overview-node-test'] || state.busy['overview-node']) return;
    const st = state.status;
    if (!st || !st.core.running) { toast('内核未运行，无法测速', 'info', 2400); return; }
    const e = state.overviewEgress || {};
    const pick = e.activeGroup || e.pickGroup;
    if (!pick) { toast('请先选择可切换的代理分组', 'info', 2400); return; }
    const map = e.map || {};
    const g = map[pick] || {};
    const members = Array.isArray(g.all) ? g.all.slice() : [];
    if (!members.length) { toast('该分组没有可测试的节点', 'info', 2400); return; }
    state.busy['overview-node-test'] = true;
    updateOverviewEgressSwitcher();
    try {
      const data = await api('/clash/group/' + encodeURIComponent(pick) + '/delay?url=' + encodeURIComponent(panelTestURL()) + '&timeout=5000');
      if (!e.latency) e.latency = {};
      let okCount = 0;
      members.forEach(function (m) {
        const v = data && typeof data === 'object' ? data[m] : undefined;
        const ms = (typeof v === 'number' && v > 0) ? v : 0;
        e.latency[m] = ms;
        if (ms > 0) okCount++;
      });
      toast('测速完成：' + okCount + ' 个可用 / ' + members.length + ' 个节点', okCount ? 'ok' : 'warn', 2600);
    } catch (err) {
      if (err && err.status === 504) {
        if (!e.latency) e.latency = {};
        members.forEach(function (m) { e.latency[m] = 0; });
        toast('测速完成：0 个可用 / ' + members.length + ' 个节点', 'warn', 2600);
      } else {
        toast((err && err.message) || '测速失败', 'error');
      }
    } finally {
      delete state.busy['overview-node-test'];
      if (route.page === 'overview') updateOverviewEgressSwitcher();
    }
  }

  function overviewCycleNodeSort() {
    const e = state.overviewEgress || {};
    if (!e.activeGroup && !e.pickGroup) return;
    const order = ['default', 'delay', 'name'];
    const cur = order.indexOf(e.sort || 'default');
    e.sort = order[(cur + 1) % order.length];
    updateOverviewEgressSwitcher();
    toast('节点排序：' + (e.sort === 'delay' ? '延迟优先' : e.sort === 'name' ? '名称顺序' : '默认顺序'), 'info', 1800);
  }

  async function overviewSelectNode(group, name) {
    if (!group || !name || state.busy['overview-node']) return;
    state.busy['overview-node'] = true;
    updateOverviewQuickDOM();
    updateOverviewEgressSwitcher();
    try {
      await api('/clash/proxies/' + encodeURIComponent(group), { method: 'PUT', body: { name: name } });
      toast('已切换 ' + group + ' → ' + name, 'ok', 2200);
      await loadOverviewEgress(true);
      await loadOverviewIP(true);
    } catch (err) {
      toast((err && err.message) || '切换节点失败', 'error');
      await loadOverviewEgress(true);
    } finally {
      delete state.busy['overview-node'];
      if (route.page === 'overview') {
        updateOverviewQuickDOM();
        updateOverviewEgressDOM();
      }
    }
  }

  // ---------- 配置文件 ----------

  function profileBadges(p) {
    let html = '';
    if (p.active) html += '<span class="badge accent"><span class="dot"></span>当前使用</span>';
    if (p.subscription_id) html += '<span class="badge outline">订阅自动更新</span>';
    return html;
  }

  function renderProfiles() {
    const page = $('#page');
    if (!page) return;
    const items = state.profiles || [];
    const head =
      '<div class="page-head">' +
        '<div class="page-head-actions">' +
          '<button class="btn" type="button" data-action="profile-refresh">' + icon('refresh', 'sm') + '刷新</button>' +
          '<button class="btn" type="button" data-action="profile-upload">' + icon('upload', 'sm') + '上传文件</button>' +
        '</div>' +
      '</div>';

    let body;
    if (!items.length) {
      body =
        '<div class="empty">' +
          '<div class="empty-mark">' + icon('profiles') + '</div>' +
          '<p class="empty-title">还没有配置文件</p>' +
          '<p>上传本地的 YAML 配置，或到订阅页点击“添加”创建远程订阅 / 本地配置。</p>' +
          '<div style="display:flex;gap:8px;flex-wrap:wrap;justify-content:center">' +
            '<button class="btn primary" type="button" data-action="profile-upload">' + icon('upload', 'sm') + '上传文件</button>' +
          '</div>' +
        '</div>';
    } else {
      const rows = items.map(function (p) {
        return '<tr class="' + (p.active ? 'active' : '') + '">' +
          '<td><div class="name-cell"><span class="name">' + esc(p.name) + '</span>' + profileBadges(p) + '</div></td>' +
          '<td data-label="大小" class="cell-mono">' + fmtBytes(p.size) + '</td>' +
          '<td data-label="修改时间" class="cell-sub" title="' + esc(fmtTime(p.updated_at)) + '">' + esc(fmtRelative(p.updated_at)) + '</td>' +
          '<td class="col-actions"><div class="cell-actions">' +
            (p.active
              ? '<span class="cell-sub" style="padding:0 4px">使用中</span>'
              : '<button class="btn small" type="button" data-action="profile-activate" data-name="' + esc(p.name) + '">设为当前</button>') +
            '<button class="icon-btn" type="button" data-action="profile-edit" data-name="' + esc(p.name) + '" title="编辑" aria-label="编辑 ' + esc(p.name) + '">' + icon('edit', 'sm') + '</button>' +
            '<button class="icon-btn" type="button" data-action="profile-download" data-name="' + esc(p.name) + '" title="下载" aria-label="下载 ' + esc(p.name) + '">' + icon('download', 'sm') + '</button>' +
            '<button class="icon-btn danger" type="button" data-action="profile-delete" data-name="' + esc(p.name) + '" title="删除" aria-label="删除 ' + esc(p.name) + '">' + icon('trash', 'sm') + '</button>' +
          '</div></td>' +
        '</tr>';
      }).join('');
      body =
        '<div class="table-wrap"><table class="rows responsive">' +
          '<thead><tr><th>文件名</th><th>大小</th><th>修改时间</th><th class="col-actions">操作</th></tr></thead>' +
          '<tbody>' + rows + '</tbody>' +
        '</table></div>';
    }
    page.innerHTML = head + body;
  }

  async function openProfileEditor(name) {
    if (state.editing && state.editing.name === name) {
      renderProfileEditor();
      return;
    }
    let data;
    try {
      data = await api('/api/profiles/' + encodeURIComponent(name));
    } catch (err) {
      toast((err && err.message) || '读取配置文件失败', 'error');
      location.hash = '#/subscriptions';
      return;
    }
    state.editing = { name: name, content: data.content || '', original: data.content || '', dirty: false, saving: false };
    try { await loadProfiles(); } catch (err) { /* 列表信息仅用于徽标，失败无妨 */ }
    renderProfileEditor();
  }

  function editorMetaText(text) {
    const lines = text.split('\n').length;
    return lines + ' 行 · ' + text.length + ' 字符';
  }

  function renderProfileEditor() {
    const page = $('#page');
    const ed = state.editing;
    if (!page || !ed) return;
    const info = (state.profiles || []).find(function (p) { return p.name === ed.name; }) || {};
    const active = !!info.active;
    const subBound = !!info.subscription_id;

    page.innerHTML =
      '<div class="page-head">' +
        '<div class="page-head-actions"><button class="btn ghost" type="button" data-action="profile-back">' + icon('back', 'sm') + '返回列表</button></div>' +
      '</div>' +
      '<div class="editor-bar">' +
        '<span class="name-cell"><span class="name">' + esc(ed.name) + '</span>' +
          (active ? '<span class="badge accent"><span class="dot"></span>当前使用</span>' : '') +
          (subBound ? '<span class="badge outline">订阅自动更新</span>' : '') +
          '<span class="editor-meta" id="editor-dirty"></span>' +
        '</span>' +
        '<span class="spacer"></span>' +
        '<span class="editor-meta" id="editor-meta"></span>' +
        '<button class="btn small ghost" type="button" data-action="profile-rename" data-name="' + esc(ed.name) + '">重命名</button>' +
        '<button class="btn small" type="button" data-action="editor-cancel">取消</button>' +
        '<button class="btn small primary" type="button" data-action="editor-save">保存</button>' +
      '</div>' +
      (subBound ? '<p class="panel-hint">该文件由订阅自动更新，手动保存的内容会在下次订阅更新时被覆盖。</p>' : '') +
      '<textarea id="code-editor" class="code-editor" spellcheck="false" autocapitalize="off" autocomplete="off" wrap="off" aria-label="配置文件内容"></textarea>';

    const ta = $('#code-editor');
    ta.value = ed.content;
    updateEditorMeta();
  }

  function updateEditorMeta() {
    const ed = state.editing;
    if (!ed) return;
    const meta = $('#editor-meta');
    if (meta) meta.textContent = editorMetaText(ed.content);
    const dirty = $('#editor-dirty');
    if (dirty) dirty.innerHTML = ed.dirty ? '<span class="dirty-dot"></span>未保存修改' : '';
  }

  async function saveEditor() {
    const ed = state.editing;
    if (!ed || ed.saving) return;
    if (!ed.dirty) { toast('没有需要保存的修改', 'info', 2000); return; }
    ed.saving = true;
    try {
      const res = await api('/api/profiles/' + encodeURIComponent(ed.name), { method: 'PUT', body: { content: ed.content } });
      ed.original = ed.content;
      ed.dirty = false;
      updateEditorMeta();
      toast('已保存 ' + ed.name, 'ok');
      showWarnings(res && res.warnings);
      await refreshStatus(true).catch(function () {});
      try { await loadProfiles(); } catch (err) { /* 忽略 */ }
      const active = (state.profiles || []).some(function (p) { return p.name === ed.name && p.active; });
      if (!active && route.page === 'profile-edit') renderProfileEditor();
    } catch (err) {
      toast((err && err.message) || '保存失败', 'error');
    } finally {
      ed.saving = false;
    }
  }

  function afterProfilesChanged() {
    const jobs = [refreshStatus(true).catch(function () {}), loadProfiles().catch(function () {})];
    return Promise.all(jobs).then(function () {
      updateChrome();
      if (route.page === 'subscriptions') renderSubscriptions();
    });
  }

  function openNewProfileDialog() {
    const tpl = '# OpenClash 配置文件\n# 在此添加代理节点、策略组与规则，或粘贴完整配置。\nmixed-port: 7890\nmode: rule\nlog-level: info\n\nproxies: []\nproxy-groups: []\nrules:\n  - MATCH,DIRECT\n';
    openDialog({
      title: '新建配置文件',
      body:
        '<div class="field"><label for="np-name">文件名</label><input id="np-name" type="text" value="my-config.yaml" autocomplete="off" spellcheck="false"><span class="hint">需以 .yaml 或 .yml 结尾。</span></div>' +
        '<div class="field"><label for="np-content">初始内容</label><textarea id="np-content" class="code-editor" style="min-height:220px" spellcheck="false" autocapitalize="off" autocomplete="off"></textarea></div>',
      confirmText: '创建',
      onOpen: function (dlg) {
        $('#np-content', dlg).value = tpl;
        const inp = $('#np-name', dlg);
        inp.focus();
        inp.select();
      },
      onConfirm: async function () {
        const name = $('#np-name').value.trim();
        const content = $('#np-content').value;
        await api('/api/profiles', { method: 'POST', body: { name: name, content: content } });
        toast('已创建 ' + name, 'ok');
        await afterProfilesChanged();
        return true;
      }
    });
  }

  function openRenameDialog(name) {
    openDialog({
      title: '重命名配置文件',
      body: '<div class="field"><label for="rn-name">新文件名</label><input id="rn-name" type="text" value="' + esc(name) + '" autocomplete="off" spellcheck="false">' +
        '<span class="hint">需以 .yaml 或 .yml 结尾。当前使用中的配置和绑定的订阅会同步更新为新名称。</span></div>',
      confirmText: '重命名',
      onOpen: function (dlg) {
        const inp = $('#rn-name', dlg);
        inp.focus();
        const dot = inp.value.lastIndexOf('.');
        inp.setSelectionRange(0, dot > 0 ? dot : inp.value.length);
      },
      onConfirm: async function () {
        const newName = $('#rn-name').value.trim();
        if (newName === name) return true;
        const res = await api('/api/profiles/' + encodeURIComponent(name), { method: 'PUT', body: { new_name: newName } });
        toast('已重命名为 ' + newName, 'ok');
        showWarnings(res && res.warnings);
        if (state.editing && state.editing.name === name) {
          state.editing.name = newName;
        }
        await afterProfilesChanged();
        if (route.page === 'profile-edit' && state.editing && state.editing.name === newName) {
          const nextHash = '#/subscriptions/edit/' + encodeURIComponent(newName);
          if (location.hash !== nextHash) {
            history.replaceState(null, '', nextHash);
            route = parseRoute();
          }
          updateChrome();
          renderProfileEditor();
        }
        return true;
      }
    });
  }

  function openDeleteProfileDialog(name) {
    const st = state.status;
    const isActive = !!(st && st.settings.selected_profile === name);
    const running = !!(st && st.core.running);
    let note = '';
    if (isActive && running) note = '<p style="margin:10px 0 0;color:var(--warn);font-size:.84rem">这是当前使用中的配置，删除后内核会停止运行。</p>';
    else if (isActive) note = '<p style="margin:10px 0 0;color:var(--warn);font-size:.84rem">这是当前选中的配置，删除后将没有当前配置。</p>';
    confirmDialog({
      title: '删除配置文件',
      message: '确定删除配置文件 <strong>' + esc(name) + '</strong> 吗？此操作不可撤销。' + note,
      confirmText: '删除',
      danger: true,
      busyText: '删除中…',
      onConfirm: async function () {
        const res = await api('/api/profiles/' + encodeURIComponent(name), { method: 'DELETE' });
        toast('已删除 ' + name, 'ok');
        showWarnings(res && res.warnings);
        await afterProfilesChanged();
        return true;
      }
    });
  }

  function pickFile() {
    const input = document.createElement('input');
    input.type = 'file';
    input.accept = '.yaml,.yml,.txt,text/yaml,text/plain';
    input.style.display = 'none';
    document.body.appendChild(input);
    input.addEventListener('change', function () {
      const f = input.files && input.files[0];
      input.remove();
      if (f) handleUploadedFile(f);
    });
    input.click();
  }

  const PROFILE_NAME_RE = /^[\p{L}\p{N}_][\p{L}\p{N} ._()\-]{0,96}\.(yaml|yml)$/u;

  async function handleUploadedFile(file) {
    if (file.size > 20 * 1024 * 1024) { toast('文件超过 20MB 上限', 'error'); return; }
    let text;
    try { text = await file.text(); } catch (err) { toast('读取文件失败', 'error'); return; }
    let name = (file.name || '').trim();
    name = name.replace(/[\u0000-\u001f\\/:*?"<>|]/g, '-').replace(/^\.+/, '').trim();
    if (!/\.(ya?ml)$/i.test(name)) {
      name = name.replace(/\.(txt|conf|config)$/i, '');
      name = (name || 'upload') + '.yaml';
    }
    if (name.length > 100) {
      const dot = name.lastIndexOf('.');
      name = name.slice(0, 90) + name.slice(dot);
    }
    if (!PROFILE_NAME_RE.test(name)) {
      toast('文件名不符合要求（不能包含特殊字符），请先重命名文件后再上传', 'error', 6000);
      return;
    }
    const exists = (state.profiles || []).some(function (p) { return p.name === name; });
    if (exists) {
      confirmDialog({
        title: '覆盖已有配置文件',
        message: '配置 <strong>' + esc(name) + '</strong> 已存在，是否用上传的内容覆盖它？',
        confirmText: '覆盖',
        danger: true,
        busyText: '保存中…',
        onConfirm: async function () {
          const res = await api('/api/profiles/' + encodeURIComponent(name), { method: 'PUT', body: { content: text } });
          toast('已更新 ' + name, 'ok');
          showWarnings(res && res.warnings);
          await afterProfilesChanged();
          return true;
        }
      });
      return;
    }
    try {
      await api('/api/profiles', { method: 'POST', body: { name: name, content: text } });
      toast('已上传 ' + name, 'ok');
      await afterProfilesChanged();
    } catch (err) {
      toast((err && err.message) || '上传失败', 'error');
    }
  }

  async function downloadProfile(name) {
    try {
      const data = await api('/api/profiles/' + encodeURIComponent(name));
      const blob = new Blob([data.content || ''], { type: 'text/yaml;charset=utf-8' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = name;
      document.body.appendChild(a);
      a.click();
      a.remove();
      setTimeout(function () { URL.revokeObjectURL(url); }, 2000);
    } catch (err) {
      toast((err && err.message) || '下载失败', 'error');
    }
  }

  async function activateProfile(name) {
    try {
      const res = await api('/api/profiles/' + encodeURIComponent(name) + '/activate', { method: 'POST' });
      const st = state.status;
      const wasRunning = !!(st && st.core.running);
      if (res && res.restarted) toast('已切换到 ' + name + '，内核已重启', 'ok');
      else if (wasRunning) toast('已切换到 ' + name, 'ok');
      else toast('已切换当前配置为 ' + name, 'ok');
      showWarnings(res && res.warnings);
      await afterProfilesChanged();
    } catch (err) {
      toast((err && err.message) || '切换配置失败', 'error');
    }
  }

  // ---------- 订阅 ----------

  function intervalLabel(hours) {
    const h = Number(hours) || 0;
    if (h <= 0) return '仅手动';
    return '每 ' + h + ' 小时';
  }

  function subStatusHtml(s) {
    if (s.last_status === 'error') return '<span class="badge err"><span class="dot"></span>更新失败</span>';
    if (s.last_status === 'ok') return '<span class="badge ok"><span class="dot"></span>已更新</span>';
    if (s.last_status === 'not_modified') return '<span class="badge"><span class="dot"></span>已是最新</span>';
    return '<span class="badge"><span class="dot"></span>尚未更新</span>';
  }

  function subFind(id) {
    return (state.subscriptions || []).find(function (s) { return s.id === id; }) || null;
  }

  function closeSubMenus() {
    state.subMoreOpen = null;
    $$('.sub-more.open').forEach(function (wrap) {
      wrap.classList.remove('open');
      const btn = wrap.querySelector('[data-action="sub-more"]');
      if (btn) btn.setAttribute('aria-expanded', 'false');
      const menu = wrap.querySelector('.sub-menu');
      if (menu) {
        menu.hidden = true;
        menu.classList.remove('sub-menu-fixed');
        menu.style.top = '';
        menu.style.left = '';
        menu.style.maxHeight = '';
        menu.style.overflowY = '';
      }
    });
  }

  // 计算卡片“更多”菜单的固定定位，确保菜单始终位于顶栏下方且不超出视口；空间不足时菜单内部滚动
  function positionSubMenu(btn, menu) {
    if (!btn || !menu) return;
    const margin = 8;
    const gap = 6;
    const topbar = document.querySelector('.topbar');
    const topbarRect = topbar ? topbar.getBoundingClientRect() : null;
    const safeTop = Math.max(margin, topbarRect ? topbarRect.bottom + margin : margin);
    const safeBottom = window.innerHeight - margin;
    const btnRect = btn.getBoundingClientRect();
    menu.classList.add('sub-menu-fixed');
    menu.style.maxHeight = 'none';
    menu.style.overflowY = 'visible';
    const menuW = Math.min(menu.offsetWidth || 168, window.innerWidth - margin * 2);
    const naturalH = Math.max(menu.scrollHeight, menu.offsetHeight);
    const spaceBelow = safeBottom - (btnRect.bottom + gap);
    const spaceAbove = (btnRect.top - gap) - safeTop;
    let placeBelow = spaceBelow >= naturalH;
    if (!placeBelow && spaceAbove < naturalH) placeBelow = spaceBelow >= spaceAbove;
    const maxH = Math.max(80, Math.min(naturalH, placeBelow ? spaceBelow : spaceAbove));
    let top = placeBelow ? btnRect.bottom + gap : btnRect.top - gap - maxH;
    top = Math.max(safeTop, Math.min(top, safeBottom - maxH));
    let left = btnRect.right - menuW;
    left = Math.max(margin, Math.min(left, window.innerWidth - margin - menuW));
    menu.style.top = Math.round(top) + 'px';
    menu.style.left = Math.round(left) + 'px';
    menu.style.maxHeight = Math.round(maxH) + 'px';
    menu.style.overflowY = naturalH > maxH ? 'auto' : 'visible';
  }

  function subscriptionExpiryText(sub) {
    const expire = Number(sub && sub.expire) || 0;
    if (!expire) return '到期时间未提供';
    const d = new Date(expire * 1000);
    if (isNaN(d.getTime())) return '到期时间未提供';
    const dateText = d.toLocaleDateString('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit' });
    const days = Math.ceil((expire * 1000 - Date.now()) / 86400000);
    if (days < 0) return '到期 ' + dateText + ' · 已过期';
    if (days === 0) return '到期 ' + dateText + ' · 今天到期';
    return '到期 ' + dateText + ' · 剩余 ' + days + ' 天';
  }

  function subscriptionUsage(sub) {
    const used = (Number(sub.upload) || 0) + (Number(sub.download) || 0);
    const total = Math.max(0, Number(sub.total) || 0);
    const remain = total > 0 ? Math.max(0, total - used) : 0;
    const pct = total > 0 ? Math.min(100, used / total * 100) : 0;
    const pctText = total > 0 ? (pct >= 10 ? pct.toFixed(0) : pct.toFixed(1)) + '%' : '—';
    const cls = pct >= 90 ? ' danger' : pct >= 75 ? ' warn' : '';
    return { used: used, total: total, remain: remain, pct: pct, pctText: pctText, cls: cls };
  }

  function subscriptionStatusText(sub) {
    if (sub.last_status === 'ok') return '下载成功';
    if (sub.last_status === 'not_modified') return '内容已是最新';
    if (sub.last_status === 'error') return '下载失败';
    return '尚未下载';
  }

  function advancedSectionHTML() {
    const item = function (iconText, title, desc, badge, action) {
      return '<article class="adv-card">' +
        '<div class="adv-icon" aria-hidden="true">' + esc(iconText) + '</div>' +
        '<div class="adv-main"><h4>' + esc(title) + '</h4><p>' + esc(desc) + '</p></div>' +
        '<div class="adv-side">' +
          (badge ? '<span class="adv-badge">' + esc(badge) + '</span>' : '') +
          '<button class="btn small" type="button" data-action="' + action + '">编辑</button>' +
        '</div>' +
      '</article>';
    };
    return '<section class="subs-section adv-section" aria-label="高级选项">' +
      '<div class="section-head"><div><h3>高级选项</h3><span class="cell-sub">全局规则、全局覆写与全局脚本会应用到所有订阅与配置</span></div></div>' +
      '<div class="adv-list">' +
        item('R', '全局规则', '所有订阅共用，支持前置、后置与排除', '', 'global-rules-edit') +
        item('M', '全局扩展覆写配置', '应用到所有配置，先递归合并', 'Merge', 'global-merge-edit') +
        item('JS', '全局扩展脚本', '全局覆写后、单配置增强前执行', 'Script', 'global-script-edit') +
      '</div>' +
    '</section>';
  }

  function renderSubscriptions() {
    const page = $('#page');
    if (!page) return;
    const items = state.subscriptions || [];
    const profiles = state.profiles || [];
    const localProfiles = profiles.filter(function (p) { return !p.subscription_id; });
    let subBody;
    if (!items.length && !localProfiles.length) {
      subBody =
        '<div class="empty compact">' +
          '<div class="empty-mark">' + icon('subscriptions') + '</div>' +
          '<p class="empty-title">还没有订阅或配置</p>' +
          '<p>点击“添加”创建远程订阅（下载 YAML 配置）或本地模式配置，也可以上传一份本地配置文件。</p>' +
          '<div class="empty-actions">' +
            '<button class="btn primary" type="button" data-action="sub-add">' + icon('plus', 'sm') + '添加</button>' +
            '<button class="btn" type="button" data-action="profile-upload">' + icon('upload', 'sm') + '上传文件</button>' +
          '</div>' +
        '</div>';
    } else {
      const cards = items.map(function (s) {
        const busy = !!state.busy['sub:' + s.id];
        const boundProfile = profiles.find(function (p) { return p.name === s.profile; }) || null;
        const active = !!(boundProfile && boundProfile.active);
        const usage = subscriptionUsage(s);
        const updatedText = s.updated_at ? fmtTime(s.updated_at) : '从未';
        const pillText = '远程订阅 · 更新：' + updatedText;
        const pillTitle = pillText + ' · 更新间隔：' + intervalLabel(s.interval_hours) + ' · 最近下载：' + subscriptionStatusText(s) + ' · ' + s.url;
        const menuOpen = state.subMoreOpen === s.id;
        const menuBtn = function (action, label, cls) {
          return '<button type="button" class="sub-menu-item' + (cls ? ' ' + cls : '') + '" role="menuitem" data-action="' + action + '" data-id="' + esc(s.id) + '" data-profile="' + esc(s.profile) + '">' + esc(label) + '</button>';
        };
        const menu =
          '<div class="sub-more' + (menuOpen ? ' open' : '') + '">' +
            '<button class="btn small sub-more-btn" type="button" data-action="sub-more" data-id="' + esc(s.id) + '" aria-haspopup="menu" aria-expanded="' + (menuOpen ? 'true' : 'false') + '">更多' + icon('chevron', 'sm') + '</button>' +
            '<div class="sub-menu" role="menu"' + (menuOpen ? '' : ' hidden') + '>' +
              menuBtn('sub-edit', '编辑信息') +
              menuBtn('sub-edit-file', '编辑文件') +
              menuBtn('sub-edit-rules', '编辑规则') +
              menuBtn('sub-edit-nodes', '编辑节点') +
              menuBtn('sub-edit-groups', '编辑代理组') +
              menuBtn('sub-extend-overwrite', '扩展覆写配置') +
              menuBtn('sub-extend-script', '扩展脚本') +
              menuBtn('sub-info', '订阅信息') +
              '<div class="sub-menu-sep"></div>' +
              menuBtn('sub-delete', '删除', 'danger') +
            '</div>' +
          '</div>';
        const usageHTML = usage.total > 0
          ? '<div class="sub-usage-top"><span>已用 <strong>' + fmtBytes(usage.used) + '</strong></span><span>剩余 <strong>' + fmtBytes(usage.remain) + '</strong> / ' + fmtBytes(usage.total) + '</span></div>' +
            '<div class="usage-bar' + usage.cls + '"><span style="width:' + usage.pct.toFixed(1) + '%"></span></div>' +
            '<div class="sub-usage-bottom"><span>使用率 ' + esc(usage.pctText) + '</span><span>' + esc(subscriptionExpiryText(s)) + '</span></div>'
          : '<div class="sub-usage-top"><span>流量信息</span><span>未提供</span></div>' +
            '<div class="usage-bar"><span style="width:0%"></span></div>' +
            '<div class="sub-usage-bottom"><span>未返回 Subscription-Userinfo</span><span>' + esc(subscriptionExpiryText(s)) + '</span></div>';
        return '<article class="sub-card' + (active ? ' active' : '') + (s.last_status === 'error' ? ' failed' : '') + '" data-sub-id="' + esc(s.id) + '">' +
          '<div class="sub-card-main">' +
            '<div class="sub-card-title"><h3>' + esc(s.name) + '</h3>' +
              (active ? '<span class="badge accent"><span class="dot"></span>当前使用</span>' : '') +
              subStatusHtml(s) +
              (s.last_status === 'error' && s.last_error ? helpHTML('更新失败：' + s.last_error, '!') : '') +
            '</div>' +
            '<div class="sub-card-meta"><span class="sub-pill" title="' + esc(pillTitle) + '">' + esc(pillText) + '</span></div>' +
          '</div>' +
          '<div class="sub-card-usage">' + usageHTML + '</div>' +
          '<div class="sub-card-actions">' +
            '<button class="btn small" type="button" data-action="sub-update" data-id="' + esc(s.id) + '"' + (busy ? ' disabled' : '') + '>' + (busy ? '更新中…' : '更新') + '</button>' +
            '<button class="btn small ' + (active ? 'primary' : 'soft') + '" type="button" data-action="sub-reapply" data-id="' + esc(s.id) + '"' + (boundProfile ? '' : ' disabled') + ' title="' + esc(boundProfile ? (active ? '重新应用该订阅绑定的配置（重启内核生效）' : '应用该订阅绑定的配置为当前使用') : '绑定的配置文件不存在，请先更新订阅') + '">' + (active ? '重新应用' : '应用') + '</button>' +
            menu +
          '</div>' +
        '</article>';
      }).join('');
      const localCards = localProfiles.map(function (p) {
        const localKey = 'profile:' + p.name;
        const menuOpen = state.subMoreOpen === localKey;
        const menuBtn = function (action, label, cls) {
          return '<button type="button" class="sub-menu-item' + (cls ? ' ' + cls : '') + '" role="menuitem" data-action="' + action + '" data-name="' + esc(p.name) + '" data-profile="' + esc(p.name) + '">' + esc(label) + '</button>';
        };
        const menu =
          '<div class="sub-more' + (menuOpen ? ' open' : '') + '">' +
            '<button class="btn small sub-more-btn" type="button" data-action="sub-more" data-id="' + esc(localKey) + '" aria-haspopup="menu" aria-expanded="' + (menuOpen ? 'true' : 'false') + '">更多' + icon('chevron', 'sm') + '</button>' +
            '<div class="sub-menu" role="menu"' + (menuOpen ? '' : ' hidden') + '>' +
              menuBtn('profile-rename', '编辑信息') +
              menuBtn('sub-edit-file', '编辑文件') +
              menuBtn('sub-edit-rules', '编辑规则') +
              menuBtn('sub-edit-nodes', '编辑节点') +
              menuBtn('sub-edit-groups', '编辑代理组') +
              menuBtn('sub-extend-overwrite', '扩展覆写配置') +
              menuBtn('sub-extend-script', '扩展脚本') +
              menuBtn('sub-local-info', '配置信息') +
              '<div class="sub-menu-sep"></div>' +
              menuBtn('profile-delete', '删除', 'danger') +
            '</div>' +
          '</div>';
        return '<article class="sub-card local-card' + (p.active ? ' active' : '') + '" data-local-profile="' + esc(p.name) + '">' +
          '<div class="sub-card-main">' +
            '<div class="sub-card-title"><h3 title="' + esc(p.name) + '">' + esc(profileDisplayName(p.name)) + '</h3>' +
              (p.active ? '<span class="badge accent"><span class="dot"></span>当前使用</span>' : '') +
            '</div>' +
            '<div class="sub-card-meta">' +
              '<span title="大小 ' + esc(fmtBytes(p.size)) + ' · 修改时间 ' + esc(fmtTime(p.updated_at)) + '">本地配置 · 更新：' + esc(fmtTime(p.updated_at)) + '</span>' +
            '</div>' +
          '</div>' +
          '<div class="sub-card-kind">本地导入</div>' +
          '<div class="sub-card-actions">' +
            '<button class="btn small ' + (p.active ? 'primary' : 'soft') + '" type="button" data-action="profile-reapply" data-name="' + esc(p.name) + '" title="' + esc(p.active ? '重新应用该本地配置（重启内核生效）' : '应用该本地配置为当前使用') + '">' + (p.active ? '重新应用' : '应用') + '</button>' +
            menu +
          '</div>' +
        '</article>';
      }).join('');
      subBody = '<div class="sub-cards">' + cards + localCards + '</div>';
    }

    page.innerHTML =
      '<section class="subs-section" aria-label="订阅与配置">' +
        '<div class="section-head">' +
          '<div><h3>订阅与配置</h3><span class="cell-sub">' + items.length + ' 个订阅源 · ' + localProfiles.length + ' 个本地配置' + (state.profilesDir ? ' · 目录 <code>' + esc(state.profilesDir) + '</code>' : '') + '</span></div>' +
          '<div class="section-head-actions">' +
            '<button class="btn icon" type="button" data-action="profile-refresh" title="刷新订阅与配置" aria-label="刷新订阅与配置">' + icon('refresh', 'sm') + '</button>' +
            '<button class="btn icon" type="button" data-action="profile-upload" title="上传文件" aria-label="上传文件">' + icon('upload', 'sm') + '</button>' +
            '<button class="btn icon primary" type="button" data-action="sub-add" title="添加订阅或配置" aria-label="添加订阅或配置">' + icon('plus', 'sm') + '</button>' +
          '</div>' +
        '</div>' +
        subBody +
      '</section>' + advancedSectionHTML();
  }

  async function reapplySubscription(id) {
    if (state.busy['sub-reapply:' + id]) return;
    const sub = subFind(id);
    if (!sub) return;
    const prof = (state.profiles || []).find(function (p) { return p.name === sub.profile; });
    if (!prof) { toast('绑定的配置文件不存在，请先更新订阅', 'error', 7000); return; }
    state.busy['sub-reapply:' + id] = true;
    closeSubMenus();
    try {
      if (prof.active) {
        const running = !!(state.status && state.status.core.running);
        await api('/api/core/' + (running ? 'restart' : 'start'), { method: 'POST' });
        toast(running ? '已重新应用配置 ' + sub.profile : '已启动内核并应用 ' + sub.profile, 'ok', 3000);
      } else {
        const res = await api('/api/profiles/' + encodeURIComponent(sub.profile) + '/activate', { method: 'POST' });
        toast('已应用配置 ' + sub.profile + (res && res.restarted ? '，内核已重启' : ''), 'ok', 3000);
        showWarnings(res && res.warnings);
      }
      await Promise.all([
        refreshStatus(true).catch(function () {}),
        loadProfiles().catch(function () {}),
        loadSubscriptions().catch(function () {})
      ]);
      updateChrome();
    } catch (err) {
      toast((err && err.message) || '重新应用失败', 'error', 8000);
    } finally {
      delete state.busy['sub-reapply:' + id];
      if (route.page === 'subscriptions') renderSubscriptions();
    }
  }

  async function reapplyLocalProfile(name) {
    if (!name || state.busy['profile-reapply:' + name]) return;
    const prof = (state.profiles || []).find(function (p) { return p.name === name; });
    if (!prof) { toast('配置文件不存在，请刷新列表', 'error', 6000); return; }
    state.busy['profile-reapply:' + name] = true;
    closeSubMenus();
    try {
      if (prof.active) {
        const running = !!(state.status && state.status.core.running);
        await api('/api/core/' + (running ? 'restart' : 'start'), { method: 'POST' });
        toast(running ? '已应用配置 ' + name : '已启动内核并应用 ' + name, 'ok', 3000);
      } else {
        const res = await api('/api/profiles/' + encodeURIComponent(name) + '/activate', { method: 'POST' });
        toast('已应用配置 ' + name + (res && res.restarted ? '，内核已重启' : ''), 'ok', 3000);
        showWarnings(res && res.warnings);
      }
      await Promise.all([
        refreshStatus(true).catch(function () {}),
        loadProfiles().catch(function () {}),
        loadSubscriptions().catch(function () {})
      ]);
      updateChrome();
    } catch (err) {
      toast((err && err.message) || '重新应用失败', 'error', 8000);
    } finally {
      delete state.busy['profile-reapply:' + name];
      if (route.page === 'subscriptions') renderSubscriptions();
    }
  }

  function openLocalProfileInfoDialog(name) {
    const p = (state.profiles || []).find(function (x) { return x.name === name; });
    if (!p) return;
    const rows = [
      ['名称', p.name],
      ['类型', '本地配置（无网络更新）'],
      ['当前使用', p.active ? '是' : '否'],
      ['大小', fmtBytes(p.size)],
      ['修改时间', fmtTime(p.updated_at)],
      ['保存目录', state.profilesDir || '（未知路径）']
    ];
    openDialog({
      title: '配置信息',
      sub: '本地模式配置不通过网络订阅更新，仅保存在配置文件目录中。',
      body: '<dl class="sub-info-list">' + rows.map(function (r) {
        return '<div><dt>' + esc(r[0]) + '</dt><dd' + (r[0] === '名称' || r[0] === '保存目录' ? ' class="mono"' : '') + '>' + esc(r[1]) + '</dd></div>';
      }).join('') + '</dl>',
      cancelText: '关闭',
      hideConfirm: true,
      wide: true
    });
  }

  function openSubscriptionInfoDialog(sub) {
    if (!sub) return;
    const prof = (state.profiles || []).find(function (p) { return p.name === sub.profile; });
    const usage = subscriptionUsage(sub);
    const active = !!(prof && prof.active);
    const badge = subStatusHtml(sub);
    const usageCard = usage.total > 0
      ? '<div class="sub-info-usage-top"><div><span>已用</span><strong>' + fmtBytes(usage.used) + '</strong></div><div><span>剩余</span><strong>' + fmtBytes(usage.remain) + '</strong><span class="sub-info-total">/ ' + fmtBytes(usage.total) + '</span></div></div>' +
        '<div class="usage-bar ' + usage.cls + '"><span style="width:' + Math.max(0, Math.min(100, usage.pct)).toFixed(1) + '%"></span></div>' +
        '<div class="sub-info-usage-bottom"><span>使用率 ' + esc(usage.pctText) + '</span><span>' + esc(subscriptionExpiryText(sub)) + '</span></div>'
      : '<div class="sub-info-empty">订阅源未返回 Subscription-Userinfo 流量信息</div>';
    const kv = function (label, value, cls) {
      return '<div><dt>' + esc(label) + '</dt><dd' + (cls ? ' class="' + cls + '"' : '') + '>' + esc(value) + '</dd></div>';
    };
    const body =
      '<div class="sub-info-hero">' +
        '<div class="sub-info-hero-main">' +
          '<div class="sub-info-name-row"><h4 class="sub-info-name">' + esc(sub.name) + '</h4>' +
            '<div class="sub-info-badges">' +
              (active ? '<span class="badge accent"><span class="dot"></span>当前使用</span>' : '') +
              badge +
            '</div>' +
          '</div>' +
          '<div class="sub-info-url"><span class="sub-info-url-label">订阅链接</span><code class="sub-info-url-text">' + esc(sub.url || '') + '</code></div>' +
        '</div>' +
      '</div>' +
      '<div class="sub-info-grid">' +
        '<div class="sub-info-card">' +
          '<div class="sub-info-card-title">基本信息</div>' +
          '<dl class="sub-info-kv">' +
            kv('绑定配置', sub.profile + (active ? '（当前使用）' : '') + (prof ? '' : '（文件不存在）'), 'mono') +
            kv('更新间隔', intervalLabel(sub.interval_hours)) +
            kv('上次更新', sub.updated_at ? fmtTime(sub.updated_at) : '从未') +
            kv('到期时间', subscriptionExpiryText(sub)) +
            kv('User-Agent', sub.user_agent || '默认（clash-verge/v2.2.3）') +
          '</dl>' +
        '</div>' +
        '<div class="sub-info-card">' +
          '<div class="sub-info-card-title">流量使用</div>' +
          usageCard +
        '</div>' +
      '</div>' +
      (sub.last_status === 'error' && sub.last_error
        ? '<div class="sub-info-error-card"><span class="sub-info-error-icon">!</span><div class="sub-info-error-body"><strong>最近一次更新失败</strong><p>' + esc(sub.last_error) + '</p></div></div>'
        : '');
    openDialog({
      title: '订阅信息',
      sub: '订阅源、绑定配置与流量到期信息。',
      body: body,
      cancelText: '关闭',
      hideConfirm: true,
      wide: true
    });
  }

  // ---------- Monaco 编辑器 ----------

  let monacoLoaderPromise = null;

  function loadMonacoEditor() {
    if (window.monaco && window.monaco.editor) {
      configureMonacoLanguages(window.monaco);
      return Promise.resolve(window.monaco);
    }
    if (monacoLoaderPromise) return monacoLoaderPromise;
    monacoLoaderPromise = new Promise(function (resolve, reject) {
      const vsRoot = new URL(BASE + '/vendor/monaco/', location.href).href;
      const vsBase = vsRoot + 'vs';
      window.MonacoEnvironment = {
        getWorkerUrl: function () {
          const code = "self.MonacoEnvironment = { baseUrl: '" + vsRoot + "' }; importScripts('" + vsBase + "/base/worker/workerMain.js');";
          return URL.createObjectURL(new Blob([code], { type: 'text/javascript' }));
        }
      };
      if (!document.getElementById('monaco-editor-css')) {
        const link = document.createElement('link');
        link.id = 'monaco-editor-css';
        link.rel = 'stylesheet';
        link.href = vsBase + '/editor/editor.main.css';
        document.head.appendChild(link);
      }
      const start = function () {
        try {
          // 应用界面统一为中文，Monaco 强制使用简体中文语言包（vs/nls.messages.zh-cn.js）
          window.require.config({
            paths: { vs: vsBase },
            'vs/nls': { availableLanguages: { '*': 'zh-cn' } }
          });
          window.require(['vs/editor/editor.main'], function () { configureMonacoLanguages(window.monaco); resolve(window.monaco); }, function (err) { reject(err); });
        } catch (err) { reject(err); }
      };
      if (window.require && window.require.config) { start(); return; }
      const script = document.createElement('script');
      script.src = vsBase + '/loader.js';
      script.onload = start;
      script.onerror = function () { reject(new Error('加载 Monaco 资源失败')); };
      document.head.appendChild(script);
    });
    return monacoLoaderPromise;
  }

  function disposeModalEditor() {
    if (Array.isArray(state.modalEditorDisposables)) {
      state.modalEditorDisposables.forEach(function (d) { try { d.dispose(); } catch (e) { /* 忽略 */ } });
      state.modalEditorDisposables = [];
    }
    if (state.modalEditor) {
      try { state.modalEditor.dispose(); } catch (e) { /* 忽略 */ }
      state.modalEditor = null;
    }
  }

  let monacoLanguagesConfigured = false;

  // 配置 Monaco 的语言服务：为 JavaScript 启用语法校验、智能提示、参数提示与自动补全
  function configureMonacoLanguages(monaco) {
    if (!monaco || monacoLanguagesConfigured) return;
    monacoLanguagesConfigured = true;
    const ts = monaco.languages && monaco.languages.typescript;
    if (!ts) return;
    try {
      const st = ts.ScriptTarget || {};
      const mk = ts.ModuleKind || {};
      const opts = {
        target: st.ES2022 != null ? st.ES2022 : (st.ES2020 != null ? st.ES2020 : (st.ES2019 != null ? st.ES2019 : 7)),
        allowNonTsExtensions: true,
        allowJs: true,
        checkJs: false,
        noEmit: true,
        noUnusedLocals: false,
        noUnusedParameters: false
      };
      if (mk.ESNext != null) opts.module = mk.ESNext;
      else if (mk.ES2015 != null) opts.module = mk.ES2015;
      if (ts.javascriptDefaults) {
        ts.javascriptDefaults.setEagerModelSync(true);
        ts.javascriptDefaults.setCompilerOptions(opts);
        ts.javascriptDefaults.setDiagnosticsOptions({
          noSemanticValidation: false,
          noSyntaxValidation: false,
          diagnosticCodesToIgnore: [6133, 6138, 6196, 80001]
        });
      }
    } catch (err) { /* 语言服务配置失败时仍保留基础语法高亮 */ }
  }

  // 按当前文件名与内容推断 Monaco 语言，避免所有编辑器都固定为 YAML / plaintext
  function monacoLanguageFor(name, content) {
    const lower = String(name || '').toLowerCase();
    if (/\.(ya?ml)$/.test(lower)) return 'yaml';
    if (/\.json$/.test(lower)) return 'json';
    if (/\.(mjs|cjs|js|jsx)$/.test(lower)) return 'javascript';
    if (/\.(ts|tsx)$/.test(lower)) return 'typescript';
    if (/\.(ini|conf|cfg|toml)$/.test(lower)) return 'ini';
    if (/\.(sh|bash)$/.test(lower)) return 'shell';
    if (/\.(css|scss|less)$/.test(lower)) return 'css';
    if (/\.(html?|xml)$/.test(lower)) return 'html';
    if (/\.md$/.test(lower)) return 'markdown';
    const text = String(content || '');
    if (/^\s*(#!|function\s+[\w$]+\s*\(|(const|let|var)\s+[\w$]+\s*=|export\s+|import\s+)/m.test(text)) return 'javascript';
    if (/^\s*[[{]/.test(text)) return 'json';
    return 'yaml';
  }

  function monacoLanguageLabel(lang) {
    const map = { yaml: 'YAML', json: 'JSON', javascript: 'JavaScript', typescript: 'TypeScript', ini: 'INI', shell: 'Shell', css: 'CSS', html: 'HTML', markdown: 'Markdown', plaintext: '纯文本' };
    return map[lang] || String(lang || '').toUpperCase();
  }

  function attachMonacoDiagnostics(monaco, editor, dlg, statusId) {
    const update = function () {
      const el = $('#' + statusId, dlg);
      if (!el) return;
      const model = editor.getModel();
      if (!model) return;
      const markers = monaco.editor.getModelMarkers({ resource: model.uri }) || [];
      const errors = markers.filter(function (m) { return m.severity >= 8; }).length;
      const warnings = markers.filter(function (m) { return m.severity >= 4 && m.severity < 8; }).length;
      el.classList.remove('ok', 'warn', 'err');
      if (errors > 0) {
        el.classList.add('err');
        el.textContent = '发现 ' + errors + ' 个语法错误';
      } else if (warnings > 0) {
        el.classList.add('warn');
        el.textContent = warnings + ' 个提示';
      } else {
        el.classList.add('ok');
        el.textContent = '语法检查通过';
      }
    };
    try {
      state.modalEditorDisposables.push(monaco.editor.onDidChangeMarkers(update));
    } catch (err) { /* 忽略 */ }
    update();
    setTimeout(update, 700);
  }

  // YAML 编辑器实时语法校验：调用后端 /api/yaml/validate，并在 Monaco 中显示错误标记与状态。
  function attachYamlValidation(monaco, editor, dlg, statusId, mode, disposables) {
    const targetDisposables = disposables || state.modalEditorDisposables;
    const setStatus = function (cls, text) {
      const el = $('#' + statusId, dlg);
      if (!el) return;
      el.classList.remove('ok', 'warn', 'err');
      if (cls) el.classList.add(cls);
      el.textContent = text;
    };
    const applyMarkers = function (err) {
      const model = editor.getModel();
      if (!model) return;
      if (!err) {
        monaco.editor.setModelMarkers(model, 'oc-yaml', []);
        setStatus('ok', '语法检查通过');
        return;
      }
      const msg = (err && err.message) ? err.message : String(err);
      const m = msg.match(/line\s+(\d+)/i) || msg.match(/第\s*(\d+)\s*行/);
      const line = m ? Math.max(1, Math.min(model.getLineCount(), Number(m[1]))) : 1;
      const col = (model.getLineLength(line) || 0) + 1;
      monaco.editor.setModelMarkers(model, 'oc-yaml', [{
        severity: 8,
        message: msg,
        startLineNumber: line,
        startColumn: 1,
        endLineNumber: line,
        endColumn: col
      }]);
      setStatus('err', '发现语法错误');
    };
    const model = editor.getModel();
    if (!model) return;
    let timer = null;
    let seq = 0;
    const run = async function () {
      const mySeq = ++seq;
      const current = editor.getModel();
      if (!current) return;
      setStatus('', '语法检查中…');
      try {
        const res = await api('/api/yaml/validate', { method: 'POST', body: { content: current.getValue(), mode: mode } });
        if (mySeq !== seq || editor.getModel() !== current) return;
        if (res && res.ok === false) applyMarkers(new Error(res.error || 'YAML 语法错误'));
        else applyMarkers(null);
      } catch (err) {
        if (mySeq !== seq || editor.getModel() !== current) return;
        applyMarkers(err || new Error('YAML 语法错误'));
      }
    };
    const sub = model.onDidChangeContent(function () {
      if (timer) clearTimeout(timer);
      timer = setTimeout(run, 550);
    });
    targetDisposables.push({
      dispose: function () {
        if (timer) clearTimeout(timer);
        try { sub.dispose(); } catch (err) { /* 忽略 */ }
      }
    });
    run();
  }

  function yamlToolbarHTML(hint) {
    return '<div class="file-modal-bar">' +
      '<div class="btn-group" role="group" aria-label="YAML 格式工具"><button type="button" class="btn small" id="merge-format">格式化</button></div>' +
      '<span class="lang-badge">YAML</span>' +
      '<span class="monaco-status" id="monaco-status">语法检查中…</span>' +
      '<span class="hint">' + esc(hint || '对象递归合并，数组和标量整体替换') + '</span>' +
    '</div>';
  }

  function scriptToolbarHTML() {
    return '<div class="file-modal-bar">' +
      '<div class="btn-group" role="group" aria-label="JavaScript 编辑工具"><button type="button" class="btn small" id="script-format">格式化</button></div>' +
      '<span class="lang-badge">JavaScript</span>' +
      '<span class="monaco-status" id="monaco-status">语法检查中…</span>' +
      '<span class="spacer"></span>' +
      '<span class="hint">支持语法校验、智能提示与自动补全</span>' +
    '</div>';
  }

  function bindYamlFormatButton(dlg, btnId, getEditor) {
    const btn = $('#' + btnId, dlg);
    if (!btn) return;
    btn.addEventListener('click', async function () {
      const ed = getEditor();
      if (!ed) return;
      try {
        const res = await api('/api/yaml/format', { method: 'POST', body: { content: ed.getValue(), mode: 'pretty' } });
        const model = ed.getModel();
        if (model && res && typeof res.content === 'string') {
          model.pushEditOperations([], [{ range: model.getFullModelRange(), text: res.content }], function () { return null; });
        }
      } catch (err) {
        toast((err && err.message) || '格式化失败', 'error');
      }
    });
  }

  function bindJsFormatButton(dlg, btnId, getEditor) {
    const btn = $('#' + btnId, dlg);
    if (!btn) return;
    btn.addEventListener('click', async function () {
      const ed = getEditor();
      if (!ed) return;
      try {
        const act = ed.getAction('editor.action.formatDocument');
        if (act) await act.run();
        else toast('当前编辑器不支持格式化', 'info', 2400);
      } catch (err) {
        toast((err && err.message) || '格式化失败', 'error');
      }
    });
  }

  const MONACO_EDITOR_THEMES = {
    light: {
      base: 'vs',
      colors: {
        'editor.background': '#ffffff',
        'editor.foreground': '#0f172a',
        'editor.lineHighlightBackground': '#f3f6fa',
        'editor.selectionBackground': '#0f766e2e',
        'editor.inactiveSelectionBackground': '#0f766e18',
        'editorCursor.foreground': '#0f766e',
        'editorLineNumber.foreground': '#8b99ad',
        'editorLineNumber.activeForeground': '#0f766e',
        'editorIndentGuide.background1': '#e3e8ef',
        'editorGutter.background': '#ffffff',
        'scrollbarSlider.background': '#cbd5e180'
      }
    },
    dark: {
      base: 'vs-dark',
      colors: {
        'editor.background': '#0f1726',
        'editor.foreground': '#e6edf7',
        'editor.lineHighlightBackground': '#172234',
        'editor.selectionBackground': '#2dd4bf38',
        'editor.inactiveSelectionBackground': '#2dd4bf20',
        'editorCursor.foreground': '#2dd4bf',
        'editorLineNumber.foreground': '#5f7088',
        'editorLineNumber.activeForeground': '#2dd4bf',
        'editorIndentGuide.background1': '#1d2a3d',
        'editorGutter.background': '#0f1726',
        'scrollbarSlider.background': '#2c3c5480'
      }
    },
    contrast: {
      base: 'hc-black',
      colors: {
        'editor.background': '#000000',
        'editor.foreground': '#ffffff',
        'editor.lineHighlightBackground': '#111827',
        'editor.selectionBackground': '#38bdf866',
        'editor.inactiveSelectionBackground': '#38bdf833',
        'editorCursor.foreground': '#facc15',
        'editorLineNumber.foreground': '#cbd5e1',
        'editorLineNumber.activeForeground': '#facc15',
        'editorIndentGuide.background1': '#334155',
        'editorGutter.background': '#000000',
        'scrollbarSlider.background': '#64748b99'
      }
    }
  };

  const MONACO_SYNTAX_RULES = {
    'auto': [],
    'github-dark': [
      { token: 'comment', foreground: '8b949e', fontStyle: 'italic' },
      { token: 'keyword', foreground: 'ff7b72' },
      { token: 'string', foreground: 'a5d6ff' },
      { token: 'number', foreground: '79c0ff' },
      { token: 'regexp', foreground: '7ee787' },
      { token: 'type', foreground: 'ffa657' },
      { token: 'function', foreground: 'd2a8ff' },
      { token: 'variable', foreground: 'ffa657' },
      { token: 'constant', foreground: '79c0ff' },
      { token: 'tag', foreground: '7ee787' },
      { token: 'attribute', foreground: '79c0ff' }
    ],
    'one-dark': [
      { token: 'comment', foreground: '5c6370', fontStyle: 'italic' },
      { token: 'keyword', foreground: 'c678dd' },
      { token: 'string', foreground: '98c379' },
      { token: 'number', foreground: 'd19a66' },
      { token: 'regexp', foreground: '56b6c2' },
      { token: 'type', foreground: 'e5c07b' },
      { token: 'function', foreground: '61afef' },
      { token: 'variable', foreground: 'e06c75' },
      { token: 'constant', foreground: 'd19a66' },
      { token: 'tag', foreground: 'e06c75' },
      { token: 'attribute', foreground: 'd19a66' }
    ],
    'monokai': [
      { token: 'comment', foreground: '75715e', fontStyle: 'italic' },
      { token: 'keyword', foreground: 'f92672' },
      { token: 'string', foreground: 'e6db74' },
      { token: 'number', foreground: 'ae81ff' },
      { token: 'regexp', foreground: 'e6db74' },
      { token: 'type', foreground: '66d9ef' },
      { token: 'function', foreground: 'a6e22e' },
      { token: 'variable', foreground: 'fd971f' },
      { token: 'constant', foreground: 'ae81ff' },
      { token: 'tag', foreground: 'f92672' },
      { token: 'attribute', foreground: 'a6e22e' }
    ],
    'dracula': [
      { token: 'comment', foreground: '6272a4', fontStyle: 'italic' },
      { token: 'keyword', foreground: 'ff79c6' },
      { token: 'string', foreground: 'f1fa8c' },
      { token: 'number', foreground: 'bd93f9' },
      { token: 'regexp', foreground: 'ff79c6' },
      { token: 'type', foreground: '8be9fd' },
      { token: 'function', foreground: '50fa7b' },
      { token: 'variable', foreground: 'f8f8f2' },
      { token: 'constant', foreground: 'bd93f9' },
      { token: 'tag', foreground: 'ff79c6' },
      { token: 'attribute', foreground: '50fa7b' }
    ],
    'solarized-light': [
      { token: 'comment', foreground: '93a1a1', fontStyle: 'italic' },
      { token: 'keyword', foreground: '859900' },
      { token: 'string', foreground: '2aa198' },
      { token: 'number', foreground: 'd33682' },
      { token: 'regexp', foreground: 'dc322f' },
      { token: 'type', foreground: '268bd2' },
      { token: 'function', foreground: '268bd2' },
      { token: 'variable', foreground: '657b83' },
      { token: 'constant', foreground: 'd33682' },
      { token: 'tag', foreground: '268bd2' },
      { token: 'attribute', foreground: 'b58900' }
    ]
  };

  function monacoEditorBaseKey() {
    const s = state.settings || (state.status && state.status.settings) || {};
    const pref = s.editor_theme || 'auto';
    if (pref === 'light' || pref === 'dark' || pref === 'contrast') return pref;
    return resolvedUITheme() === 'dark' ? 'dark' : 'light';
  }

  function ensureMonacoThemes(monaco) {
    if (!monaco || !monaco.editor) return;
    const base = MONACO_EDITOR_THEMES[monacoEditorBaseKey()] || MONACO_EDITOR_THEMES.light;
    const s = state.settings || (state.status && state.status.settings) || {};
    const syntax = s.editor_syntax_theme || 'auto';
    monaco.editor.defineTheme('oc-active', {
      base: base.base,
      inherit: true,
      rules: MONACO_SYNTAX_RULES[syntax] || [],
      colors: base.colors
    });
  }

  function createMonaco(monaco, host, value, language, opts) {
    opts = opts || {};
    const readOnly = !!opts.readOnly;
    configureMonacoLanguages(monaco);
    ensureMonacoThemes(monaco);
    return monaco.editor.create(host, {
      value: value,
      language: language || 'yaml',
      readOnly: readOnly,
      domReadOnly: readOnly,
      cursorStyle: readOnly ? 'line-thin' : 'line',
      renderValidationDecorations: readOnly ? 'off' : 'on',
      theme: monacoThemeName(),
      automaticLayout: true,
      minimap: { enabled: false },
      fontSize: 13,
      lineHeight: 20,
      scrollBeyondLastLine: false,
      tabSize: 2,
      insertSpaces: true,
      wordWrap: opts.wordWrap || 'off',
      folding: true,
      renderLineHighlight: readOnly ? 'none' : 'line',
      quickSuggestions: readOnly ? false : { other: true, comments: false, strings: false },
      suggestOnTriggerCharacters: !readOnly,
      acceptSuggestionOnEnter: readOnly ? 'off' : 'on',
      tabCompletion: readOnly ? 'off' : 'on',
      parameterHints: { enabled: !readOnly },
      bracketPairColorization: { enabled: true },
      autoClosingBrackets: 'languageDefined',
      autoClosingQuotes: 'languageDefined',
      autoIndent: readOnly ? 'none' : 'full',
      formatOnPaste: !readOnly,
      padding: { top: 8 },
      scrollbar: { verticalScrollbarSize: 10, horizontalScrollbarSize: 10 }
    });
  }

  async function openFileEditorModal(name) {
    if (!name) return;
    let data;
    try {
      data = await api('/api/profiles/' + encodeURIComponent(name));
    } catch (err) {
      toast((err && err.message) || '读取配置文件失败', 'error');
      return;
    }
    const dir = (state.profilesDir || '').replace(/\/+$/, '');
    const pathText = (dir ? dir + '/' : '') + name;
    const lang = monacoLanguageFor(name, data.content || '');
    let editor = null;
    openDialog({
      title: '编辑文件 · ' + name,
      sub: '修改当前启动 YAML，保存时会校验、备份并应用；若内核运行中会自动重启一次。',
      xl: true,
      body:
        '<div class="file-modal-bar">' +
          '<div class="btn-group" role="group" aria-label="YAML 格式工具">' +
            '<button type="button" class="btn small" id="fe-format">格式化</button>' +
            '<button type="button" class="btn small" id="fe-compact">压缩</button>' +
          '</div>' +
          '<span class="lang-badge">' + esc(monacoLanguageLabel(lang)) + '</span>' +
          '<span class="monaco-status" id="monaco-status">语法检查中…</span>' +
          '<span class="hint">格式调整可撤销，保存后生效</span>' +
          '<span class="spacer"></span>' +
          '<code class="fe-path" title="' + esc(pathText) + '">' + esc(pathText) + '</code>' +
        '</div>' +
        '<div id="monaco-host" class="monaco-host"><div class="loading-row">正在加载 Monaco 编辑器…</div></div>',
      confirmText: '保存并应用',
      cancelText: '关闭',
      busyText: '正在保存…',
      onOpen: async function (dlg) {
        const confirm = $('#dialog-confirm', dlg);
        if (confirm) confirm.disabled = true;
        const applyFormat = async function (mode) {
          if (!editor) return;
          try {
            const res = await api('/api/yaml/format', { method: 'POST', body: { content: editor.getValue(), mode: mode } });
            const model = editor.getModel();
            if (model && res && typeof res.content === 'string') {
              model.pushEditOperations([], [{ range: model.getFullModelRange(), text: res.content }], function () { return null; });
            }
          } catch (err) {
            toast((err && err.message) || '格式化失败', 'error');
          }
        };
        const fmt = $('#fe-format', dlg);
        if (fmt) fmt.addEventListener('click', function () { applyFormat('pretty'); });
        const cmp = $('#fe-compact', dlg);
        if (cmp) cmp.addEventListener('click', function () { applyFormat('compact'); });
        try {
          const monaco = await loadMonacoEditor();
          if (!dlg.open) return;
          const host = $('#monaco-host', dlg);
          if (!host) return;
          host.innerHTML = '';
          editor = createMonaco(monaco, host, data.content || '', lang);
          state.modalEditor = editor;
          attachYamlValidation(monaco, editor, dlg, 'monaco-status', 'config');
          if (confirm) confirm.disabled = false;
        } catch (err) {
          const host = $('#monaco-host', dlg);
          if (host) host.innerHTML = '<div class="ip-error">编辑器加载失败：' + esc((err && err.message) || String(err)) + '</div>';
          toast('Monaco 编辑器加载失败', 'error', 8000);
        }
      },
      onConfirm: async function () {
        if (!editor) throw new Error('编辑器尚未就绪，请稍候');
        const res = await api('/api/profiles/' + encodeURIComponent(name), { method: 'PUT', body: { content: editor.getValue() } });
        toast('已保存并应用 ' + name, 'ok');
        showWarnings(res && res.warnings);
        await Promise.all([
          refreshStatus(true).catch(function () {}),
          loadProfiles().catch(function () {}),
          loadSubscriptions().catch(function () {})
        ]);
        updateChrome();
        return true;
      }
    });
  }

  // ---------- 订阅 / 配置增强（节点、代理组、规则、覆写、脚本） ----------

  function emptyEnhancement() {
    return {
      proxies_prepend: [], proxies_append: [], proxies_delete: [],
      groups_prepend: [], groups_append: [], groups_delete: [],
      rules_prepend: [], rules_append: [], rules_delete: [],
      rule_sets: [],
      merge_yaml: '', script: ''
    };
  }

  function normalizeEnhancement(e) {
    const out = emptyEnhancement();
    if (!e || typeof e !== 'object') return out;
    ['proxies_prepend', 'proxies_append', 'groups_prepend', 'groups_append'].forEach(function (k) {
      if (Array.isArray(e[k])) out[k] = e[k].filter(function (x) { return x && typeof x === 'object'; });
    });
    ['proxies_delete', 'groups_delete', 'rules_prepend', 'rules_append', 'rules_delete'].forEach(function (k) {
      if (Array.isArray(e[k])) out[k] = e[k].map(String).filter(Boolean);
    });
    out.rule_sets = Array.isArray(e.rule_sets) ? e.rule_sets.filter(function (rs) { return rs && typeof rs === 'object' && Array.isArray(rs.rules); }).map(function (rs) {
      return {
        name: String(rs.name || 'Imported'),
        behavior: typeof rs.behavior === 'string' ? rs.behavior : '',
        format: typeof rs.format === 'string' ? rs.format : '',
        mode: rs.mode === 'append' ? 'append' : 'prepend',
        source: typeof rs.source === 'string' ? rs.source : '',
        rules: rs.rules.map(String).filter(Boolean),
        created_at: typeof rs.created_at === 'string' ? rs.created_at : ''
      };
    }) : [];
    out.merge_yaml = typeof e.merge_yaml === 'string' ? e.merge_yaml : '';
    out.script = typeof e.script === 'string' ? e.script : '';
    return out;
  }

  function enhancementHasContent(e) {
    if (!e) return false;
    return ['proxies_prepend', 'proxies_append', 'proxies_delete', 'groups_prepend', 'groups_append', 'groups_delete', 'rules_prepend', 'rules_append', 'rules_delete'].some(function (k) { return Array.isArray(e[k]) && e[k].length > 0; }) ||
      (Array.isArray(e.rule_sets) && e.rule_sets.length > 0) ||
      String(e.merge_yaml || '').trim() !== '' || String(e.script || '').trim() !== '';
  }

  async function fetchEnhancementData(name) {
    return await api('/api/profiles/' + encodeURIComponent(name) + '/enhancement');
  }

  async function putEnhancement(name, enh) {
    const res = await api('/api/profiles/' + encodeURIComponent(name) + '/enhancement', { method: 'PUT', body: enh });
    toast('已保存并应用订阅增强', 'ok', 3000);
    showWarnings(res && res.warnings);
    await Promise.all([
      refreshStatus(true).catch(function () {}),
      loadProfiles().catch(function () {}),
      loadSubscriptions().catch(function () {})
    ]);
    updateChrome();
    return res;
  }

  function enhFootHTML(name, empty) {
    return '<div class="enh-foot">' +
      '<span class="hint">修改仅作用于当前订阅 / 配置，更新订阅后保留。</span>' +
      '<div class="enh-foot-actions">' +
        '<span class="cell-sub" id="enh-count"></span>' +
        '<button type="button" class="btn small ghost" id="enh-reset-btn" title="清空本订阅的全部增强并重新应用">重置本订阅增强</button>' +
      '</div>' +
    '</div>';
  }

  function bindEnhancementFooter(dlg, name, hasExisting) {
    const reset = $('#enh-reset-btn', dlg);
    if (!reset) return;
    reset.addEventListener('click', async function () {
      if (!hasExisting) { toast('当前没有订阅增强', 'info', 2200); return; }
      reset.disabled = true;
      try {
        const res = await api('/api/profiles/' + encodeURIComponent(name) + '/enhancement', { method: 'DELETE' });
        toast('已重置本订阅增强并应用', 'ok');
        showWarnings(res && res.warnings);
        closeDialog();
        await Promise.all([
          refreshStatus(true).catch(function () {}),
          loadProfiles().catch(function () {}),
          loadSubscriptions().catch(function () {})
        ]);
        updateChrome();
      } catch (err) {
        reset.disabled = false;
        toast((err && err.message) || '重置失败', 'error', 7000);
      }
    });
  }

  function b64DecodeUtf8(s) {
    try {
      const bin = atob(String(s || '').replace(/\s+/g, '').replace(/-/g, '+').replace(/_/g, '/'));
      const bytes = Uint8Array.from(bin, function (c) { return c.charCodeAt(0); });
      return new TextDecoder('utf-8').decode(bytes);
    } catch (e) {
      return '';
    }
  }

  function parseProxyUri(rawLine) {
    const line = String(rawLine || '').trim();
    if (!line) return { error: '空行' };
    if (line.indexOf('://') < 0) return { error: '缺少协议前缀（如 socks5:// 或 trojan://）' };
    const scheme = line.slice(0, line.indexOf('://')).toLowerCase();
    const body = line.slice(line.indexOf('://') + 3);
    const fragIdx = body.indexOf('#');
    let name = fragIdx >= 0 ? body.slice(fragIdx + 1) : '';
    try { name = decodeURIComponent(name); } catch (e) { /* 保留原文 */ }
    const main = fragIdx >= 0 ? body.slice(0, fragIdx) : body;
    if (scheme === 'vmess') {
      const jsonText = b64DecodeUtf8(main);
      if (!jsonText) return { error: 'vmess 内容不是有效的 Base64 JSON' };
      let j;
      try { j = JSON.parse(jsonText); } catch (e) { return { error: 'vmess JSON 解析失败' }; }
      const server = String(j.add || '').trim();
      const port = Number(j.port);
      if (!server || !port) return { error: 'vmess 缺少服务器或端口' };
      const proxy = {
        name: name || String(j.ps || '').trim() || (server + ':' + port),
        type: 'vmess', server: server, port: port, uuid: String(j.id || '').trim(),
        alterId: Number(j.aid) || 0, cipher: String(j.scy || 'auto'), udp: true
      };
      if (String(j.tls || '') === 'tls') proxy.tls = true;
      if (j.sni) proxy.servername = String(j.sni);
      if (String(j.net || '') === 'ws') {
        proxy.network = 'ws';
        proxy['ws-opts'] = { path: String(j.path || '/'), headers: j.host ? { Host: String(j.host) } : undefined };
        if (!proxy['ws-opts'].headers) delete proxy['ws-opts'].headers;
      }
      return { proxy: proxy };
    }
    let u;
    try { u = new URL(line); } catch (e) { return { error: 'URI 格式无效' }; }
    const server = u.hostname;
    const port = Number(u.port) || (scheme === 'https' ? 443 : scheme === 'http' ? 80 : 0);
    if (!server || !port) return { error: 'URI 缺少服务器或端口' };
    const user = (function () { try { return decodeURIComponent(u.username || ''); } catch (e) { return u.username || ''; } })();
    const pass = (function () { try { return decodeURIComponent(u.password || ''); } catch (e) { return u.password || ''; } })();
    const displayName = name || (server + ':' + port);
    if (scheme === 'ss') {
      // 支持 SIP002（userinfo 为 Base64(method:password)）或明文 method:password
      let userinfo = u.username || '';
      let method = '', password = pass;
      if (u.password) {
        try { method = decodeURIComponent(userinfo); } catch (e) { method = userinfo; }
      } else {
        const decoded = b64DecodeUtf8(userinfo);
        const text = decoded || (function () { try { return decodeURIComponent(userinfo); } catch (e) { return userinfo; } })();
        const idx = text.indexOf(':');
        if (idx <= 0) return { error: 'ss 链接缺少加密方式或密码' };
        method = text.slice(0, idx);
        password = text.slice(idx + 1);
      }
      if (!method || !password) return { error: 'ss 链接缺少加密方式或密码' };
      const proxy = { name: displayName, type: 'ss', server: server, port: port, cipher: method, password: password, udp: true };
      const plugin = u.searchParams.get('plugin');
      if (plugin) {
        const parts = plugin.split(';');
        if (parts[0] === 'obfs-local' || parts[0] === 'simple-obfs') {
          proxy.plugin = 'obfs';
          proxy['plugin-opts'] = { mode: 'http' };
          parts.slice(1).forEach(function (kv) {
            const p = kv.split('=');
            if (p[0] === 'obfs') proxy['plugin-opts'].mode = p[1] || 'http';
            if (p[0] === 'obfs-host') proxy['plugin-opts'].host = p[1] || '';
          });
        }
      }
      return { proxy: proxy };
    }
    if (scheme === 'socks5' || scheme === 'socks' || scheme === 'socks5h') {
      const proxy = { name: displayName, type: 'socks5', server: server, port: port, udp: true };
      if (user) proxy.username = user;
      if (pass) proxy.password = pass;
      if (scheme === 'socks5h') proxy.tls = false;
      return { proxy: proxy };
    }
    if (scheme === 'http' || scheme === 'https') {
      const proxy = { name: displayName, type: 'http', server: server, port: port };
      if (user) proxy.username = user;
      if (pass) proxy.password = pass;
      if (scheme === 'https') proxy.tls = true;
      const sni = u.searchParams.get('sni');
      if (sni) proxy.sni = sni;
      return { proxy: proxy };
    }
    if (scheme === 'trojan') {
      const proxy = { name: displayName, type: 'trojan', server: server, port: port, password: user || pass, udp: true };
      const sni = u.searchParams.get('sni') || u.searchParams.get('peer');
      if (sni) proxy.sni = sni;
      if (u.searchParams.get('allowInsecure') === '1' || u.searchParams.get('skip-cert-verify') === 'true') proxy['skip-cert-verify'] = true;
      return { proxy: proxy };
    }
    if (scheme === 'vless') {
      const proxy = { name: displayName, type: 'vless', server: server, port: port, uuid: user, udp: true };
      const security = u.searchParams.get('security');
      if (security === 'tls' || security === 'reality') {
        proxy.tls = true;
        const sni = u.searchParams.get('sni') || u.searchParams.get('peer');
        if (sni) proxy.servername = sni;
      }
      const network = u.searchParams.get('type');
      if (network === 'ws') {
        proxy.network = 'ws';
        proxy['ws-opts'] = { path: u.searchParams.get('path') || '/', headers: u.searchParams.get('host') ? { Host: u.searchParams.get('host') } : undefined };
        if (!proxy['ws-opts'].headers) delete proxy['ws-opts'].headers;
      }
      if (u.searchParams.get('flow')) proxy.flow = u.searchParams.get('flow');
      return { proxy: proxy };
    }
    if (scheme === 'hysteria2' || scheme === 'hy2') {
      const proxy = { name: displayName, type: 'hysteria2', server: server, port: port, password: user || pass };
      const sni = u.searchParams.get('sni') || u.searchParams.get('peer');
      if (sni) proxy.sni = sni;
      if (u.searchParams.get('insecure') === '1') proxy['skip-cert-verify'] = true;
      return { proxy: proxy };
    }
    return { error: '暂不支持的协议：' + scheme };
  }

  function parseProxyUris(text) {
    let lines = String(text || '').split(/\r?\n/).map(function (s) { return s.trim(); }).filter(Boolean);
    if (lines.length === 1 && lines[0].indexOf('://') < 0) {
      const decoded = b64DecodeUtf8(lines[0]);
      if (decoded && decoded.indexOf('://') >= 0) {
        lines = decoded.split(/\r?\n/).map(function (s) { return s.trim(); }).filter(Boolean);
      }
    }
    const proxies = [];
    const errors = [];
    lines.forEach(function (line, i) {
      const res = parseProxyUri(line);
      if (res.error) errors.push('第 ' + (i + 1) + ' 行：' + res.error);
      else proxies.push(res.proxy);
    });
    return { proxies: proxies, errors: errors };
  }

  async function openNodeEnhancementModal(name) {
    if (!name) return;
    let data;
    try { data = await fetchEnhancementData(name); } catch (err) { toast((err && err.message) || '读取节点增强失败', 'error'); return; }
    const base = (data.base && data.base.proxies) || [];
    const draft = normalizeEnhancement(data.enhancement);
    const hadExisting = enhancementHasContent(draft);
    let position = 'prepend';
    let query = '';
    let typeFilter = '';
    const rowType = function (p) { return String((p && (p.type || p.Type)) || ''); };
    const rowName = function (p) { return String((p && (p.name || p.Name)) || ''); };
    const rowServer = function (p) {
      const s = p && (p.server || p.Server);
      const port = p && (p.port || p.Port);
      return s ? (port ? s + ':' + port : String(s)) : '—';
    };
    const allTypes = function () {
      const set = {};
      base.concat(draft.proxies_prepend || [], draft.proxies_append || []).forEach(function (p) { const t = rowType(p); if (t) set[t] = true; });
      return Object.keys(set).sort();
    };
    const renderList = function (dlg) {
      const rows = [];
      base.forEach(function (p) {
        const n = rowName(p);
        const excluded = (draft.proxies_delete || []).indexOf(n) >= 0;
        rows.push({ kind: 'base', name: n, type: rowType(p), server: rowServer(p), source: '订阅原始', excluded: excluded, raw: p });
      });
      [['proxies_prepend', '新增前置'], ['proxies_append', '新增后置']].forEach(function (pair) {
        (draft[pair[0]] || []).forEach(function (p, idx) {
          rows.push({ kind: 'add', list: pair[0], idx: idx, name: rowName(p), type: rowType(p), server: rowServer(p), source: pair[1], raw: p });
        });
      });
      const q = query.trim().toLowerCase();
      const filtered = rows.filter(function (r) {
        if (typeFilter && r.type !== typeFilter) return false;
        if (!q) return true;
        return (r.name + ' ' + r.type + ' ' + r.server + ' ' + r.source).toLowerCase().indexOf(q) >= 0;
      });
      const list = $('#enh-list', dlg);
      if (!list) return;
      if (!filtered.length) {
        list.innerHTML = '<div class="enh-empty">没有匹配的节点</div>';
      } else {
        list.innerHTML = '<div class="table-wrap"><table class="rows enh-table"><thead><tr><th class="col-idx">#</th><th>节点名称</th><th>类型</th><th>服务器</th><th>来源</th><th>操作</th></tr></thead><tbody>' +
          filtered.map(function (r, i) {
            const action = r.kind === 'base'
              ? '<button type="button" class="enh-link-btn' + (r.excluded ? '' : ' danger') + '" data-enh-act="' + (r.excluded ? 'restore' : 'exclude') + '" data-name="' + esc(r.name) + '">' + (r.excluded ? '恢复' : '排除') + '</button>'
              : '<button type="button" class="enh-link-btn danger" data-enh-act="remove-add" data-list="' + r.list + '" data-index="' + r.idx + '">移除</button>';
            return '<tr' + (r.excluded ? ' class="enh-excluded"' : '') + '><td class="col-idx">' + (i + 1) + '</td><td><span class="enh-name">' + esc(r.name || '—') + '</span>' + (r.excluded ? ' <span class="badge outline">已排除</span>' : '') + '</td><td><span class="mono">' + esc(r.type || '—') + '</span></td><td class="mono">' + esc(r.server) + '</td><td class="cell-sub">' + esc(r.source) + '</td><td>' + action + '</td></tr>';
          }).join('') + '</tbody></table></div>';
      }
      const count = $('#enh-count', dlg);
      if (count) count.textContent = rows.length + ' 个节点 · 已排除 ' + (draft.proxies_delete || []).length + ' 条';
    };
    openDialog({
      title: '编辑节点 · ' + name,
      xl: true,
      body:
        '<div class="enh-node-add">' +
          '<div class="field"><label for="enh-node-input">节点链接</label><textarea id="enh-node-input" class="code-editor enh-textarea" spellcheck="false" autocapitalize="off" autocomplete="off" wrap="off" placeholder="每行一条 URI，也可粘贴 Base64 编码的节点列表&#10;示例：trojan://password@example.com:443#Trojan&#10;socks5://user:password@example.com:1080#SOCKS5"></textarea></div>' +
          '<div class="enh-add-row"><span class="enh-add-label">添加位置</span><div class="btn-group" id="enh-node-pos" role="group" aria-label="添加位置"><button type="button" data-pos="prepend">前置</button><button type="button" data-pos="append">后置</button></div><button type="button" class="btn primary" id="enh-node-add-btn">添加节点</button></div>' +
        '</div>' +
        '<div class="enh-toolbar"><input id="enh-search" class="filter-input" type="search" placeholder="搜索节点名称或类型" aria-label="搜索节点名称或类型" autocomplete="off">' + ocSelectHTML('enh-type-filter', '', [{ value: '', label: '全部类型' }], null, '按类型筛选') + '</div>' +
        '<div id="enh-list" class="enh-list"><div class="loading-row">正在读取节点…</div></div>' +
        enhFootHTML(name, hadExisting),
      confirmText: '保存并应用',
      cancelText: '取消',
      busyText: '正在保存并应用…',
      onOpen: function (dlg) {
        const typeOptions = function () {
          return [{ value: '', label: '全部类型' }].concat(allTypes().map(function (t) { return { value: t, label: t }; }));
        };
        const typeSel = initOcSelect(dlg, 'enh-type-filter', typeOptions(), function (val) { typeFilter = val || ''; renderList(dlg); });
        const posBtns = $$('#enh-node-pos button', dlg);
        const setPos = function (val) {
          position = val;
          posBtns.forEach(function (b) { b.classList.toggle('on', b.dataset.pos === position); });
        };
        setPos('prepend');
        posBtns.forEach(function (b) { b.addEventListener('click', function () { setPos(b.dataset.pos === 'append' ? 'append' : 'prepend'); }); });
        const search = $('#enh-search', dlg);
        if (search) search.addEventListener('input', function () { query = search.value || ''; renderList(dlg); });
        const addBtn = $('#enh-node-add-btn', dlg);
        if (addBtn) addBtn.addEventListener('click', function () {
          const input = $('#enh-node-input', dlg);
          const parsed = parseProxyUris(input ? input.value : '');
          if (parsed.errors.length) toast(parsed.errors.slice(0, 2).join('；'), 'error', 8000);
          if (!parsed.proxies.length) {
            if (!parsed.errors.length) toast('请粘贴至少一条节点链接', 'info', 2400);
            return;
          }
          const key = position === 'append' ? 'proxies_append' : 'proxies_prepend';
          draft[key] = (draft[key] || []).concat(parsed.proxies);
          if (input) input.value = '';
          if (typeSel) typeSel.setOptions(typeOptions());
          renderList(dlg);
          toast('已添加 ' + parsed.proxies.length + ' 个节点' + (parsed.errors.length ? '，' + parsed.errors.length + ' 行解析失败' : ''), parsed.errors.length ? 'warn' : 'ok', 2600);
        });
        const list = $('#enh-list', dlg);
        if (list) list.addEventListener('click', function (ev) {
          const btn = ev.target.closest('[data-enh-act]');
          if (!btn) return;
          const act = btn.dataset.enhAct;
          if (act === 'exclude') {
            const n = btn.dataset.name || '';
            if (n && draft.proxies_delete.indexOf(n) < 0) draft.proxies_delete.push(n);
          } else if (act === 'restore') {
            const n = btn.dataset.name || '';
            draft.proxies_delete = draft.proxies_delete.filter(function (x) { return x !== n; });
          } else if (act === 'remove-add') {
            const listKey = btn.dataset.list;
            const idx = Number(btn.dataset.index);
            if (Array.isArray(draft[listKey]) && idx >= 0) draft[listKey].splice(idx, 1);
          }
          renderList(dlg);
        });
        bindEnhancementFooter(dlg, name, hadExisting);
        renderList(dlg);
      },
      onConfirm: async function () {
        await putEnhancement(name, draft);
        return true;
      }
    });
  }

  async function openGroupEnhancementModal(name) {
    if (!name) return;
    let data;
    try { data = await fetchEnhancementData(name); } catch (err) { toast((err && err.message) || '读取代理组增强失败', 'error'); return; }
    const base = (data.base && data.base.groups) || [];
    const baseProxies = (data.base && data.base.proxies) || [];
    const providers = (data.base && data.base.providers) || [];
    const draft = normalizeEnhancement(data.enhancement);
    const hadExisting = enhancementHasContent(draft);
    let query = '';
    let typeFilter = '';
    const gName = function (g) { return String((g && g.name) || ''); };
    const gType = function (g) { return String((g && g.type) || ''); };
    const splitList = function (v) {
      if (Array.isArray(v)) return v.map(String).map(function (x) { return x.trim(); }).filter(Boolean);
      return String(v == null ? '' : v).split(/[,，]+/).map(function (s) { return s.trim(); }).filter(Boolean);
    };
    const splitPipe = function (v) {
      if (Array.isArray(v)) return v.map(String).map(function (x) { return x.trim(); }).filter(Boolean);
      return String(v == null ? '' : v).split(/[|,，\s]+/).map(function (s) { return s.trim(); }).filter(Boolean);
    };
    const gMembers = function (g) {
      if (!g) return '—';
      const parts = [];
      const ps = splitList(g.proxies);
      if (ps.length) parts.push('引入代理: ' + ps.join(', '));
      const us = splitList(g.use);
      if (us.length) parts.push('代理集合: ' + us.join(', '));
      if (g['include-all']) parts.push('include-all');
      else {
        if (g['include-all-proxies']) parts.push('include-all-proxies');
        if (g['include-all-providers']) parts.push('include-all-providers');
      }
      const attrs = [];
      if (g.url) attrs.push('url');
      if (g.interval != null) attrs.push('interval ' + g.interval + 's');
      if (g.timeout != null) attrs.push('timeout ' + g.timeout + 'ms');
      if (g.filter) attrs.push('filter');
      if (g['exclude-filter']) attrs.push('exclude-filter');
      if (g['exclude-type']) attrs.push('exclude-type');
      if (g.strategy) attrs.push('strategy ' + g.strategy);
      if (g.hidden) attrs.push('hidden');
      if (g['disable-udp']) attrs.push('disable-udp');
      if (g.lazy === false) attrs.push('lazy=false');
      if (attrs.length) parts.push(attrs.join(' / '));
      return parts.join(' · ') || '—';
    };
    const allTypes = function () {
      const set = {};
      base.concat(draft.groups_prepend || [], draft.groups_append || []).forEach(function (g) { const t = gType(g); if (t) set[t] = true; });
      return Object.keys(set).sort();
    };
    const proxyOptions = function () {
      const out = [];
      const seen = {};
      const add = function (n) {
        n = String(n || '').trim();
        if (!n || seen[n]) return;
        seen[n] = true;
        out.push({ value: n, label: n });
      };
      baseProxies.forEach(function (pr) { add(pr && pr.name); });
      base.forEach(function (g) { add(gName(g)); });
      (draft.groups_prepend || []).concat(draft.groups_append || []).forEach(function (g) { add(gName(g)); });
      add('DIRECT');
      add('REJECT');
      return out;
    };
    const providerOptions = function () { return providers.map(function (p) { return { value: String(p), label: String(p) }; }); };
    const renderList = function (dlg) {
      const rows = [];
      base.forEach(function (g) {
        const n = gName(g);
        const excluded = (draft.groups_delete || []).indexOf(n) >= 0;
        rows.push({ kind: 'base', name: n, type: gType(g), members: gMembers(g), source: '订阅原始', excluded: excluded, raw: g });
      });
      [['groups_prepend', '新增前置'], ['groups_append', '新增后置']].forEach(function (pair) {
        (draft[pair[0]] || []).forEach(function (g, idx) {
          rows.push({ kind: 'add', list: pair[0], idx: idx, name: gName(g), type: gType(g), members: gMembers(g), source: pair[1], raw: g });
        });
      });
      const q = query.trim().toLowerCase();
      const filtered = rows.filter(function (r) {
        if (typeFilter && r.type !== typeFilter) return false;
        if (!q) return true;
        return (r.name + ' ' + r.type + ' ' + r.members + ' ' + r.source).toLowerCase().indexOf(q) >= 0;
      });
      const list = $('#enh-list', dlg);
      if (!list) return;
      if (!filtered.length) {
        list.innerHTML = '<div class="enh-empty">没有匹配的代理组</div>';
      } else {
        list.innerHTML = '<div class="table-wrap"><table class="rows enh-table"><thead><tr><th class="col-idx">#</th><th>代理组名称</th><th>类型</th><th>引入代理 / 集合 / 属性</th><th>来源</th><th>操作</th></tr></thead><tbody>' +
          filtered.map(function (r, i) {
            let action = r.kind === 'base'
              ? '<button type="button" class="enh-link-btn' + (r.excluded ? '' : ' danger') + '" data-enh-act="' + (r.excluded ? 'restore' : 'exclude') + '" data-name="' + esc(r.name) + '">' + (r.excluded ? '恢复' : '排除') + '</button>'
              : '<button type="button" class="enh-link-btn danger" data-enh-act="remove-add" data-list="' + r.list + '" data-index="' + r.idx + '">移除</button>';
            if (r.kind === 'base' && !r.excluded) action += ' <button type="button" class="enh-link-btn" data-enh-act="clone" data-name="' + esc(r.name) + '">在此新建</button>';
            return '<tr' + (r.excluded ? ' class="enh-excluded"' : '') + '><td class="col-idx">' + (i + 1) + '</td><td><span class="enh-name">' + esc(r.name || '—') + '</span>' + (r.excluded ? ' <span class="badge outline">已排除</span>' : '') + '</td><td><span class="mono">' + esc(r.type || '—') + '</span></td><td class="enh-members" title="' + esc(r.members) + '">' + esc(r.members || '—') + '</td><td class="cell-sub">' + esc(r.source) + '</td><td class="enh-actions">' + action + '</td></tr>';
          }).join('') + '</tbody></table></div>';
      }
      const count = $('#enh-count', dlg);
      if (count) count.textContent = rows.length + ' 个代理组 · 已排除 ' + (draft.groups_delete || []).length + ' 条';
    };
    openDialog({
      title: '编辑代理组 · ' + name,
      sub: '新增、克隆或排除代理组；支持引入代理（节点 / 其他策略组）、引入代理集合（proxy-providers）以及健康检查、筛选、显示等完整属性。',
      xl: true,
      body:
        '<div class="enh-node-add enh-group-add">' +
          '<div class="enh-group-card">' +
            '<div class="enh-group-card-title">基础信息</div>' +
            '<div class="enh-form-grid">' +
              '<div class="field"><label id="enh-group-type-label">代理组类型</label>' + ocSelectHTML('enh-group-type', 'select', GROUP_TYPE_OPTIONS, 'enh-group-type-label') + '</div>' +
              '<div class="field"><label for="enh-group-name">代理组名称</label><input id="enh-group-name" type="text" placeholder="我的代理组" autocomplete="off"></div>' +
              '<div class="field"><label id="enh-group-proxies-label">引入代理（proxies）</label>' + ocMultiSelectHTML('enh-group-proxies', [], proxyOptions(), '引入代理（节点或其他策略组）', '选择节点或策略组') + '<span class="hint">引入出站代理节点或其他策略组（可多选）。</span></div>' +
              '<div class="field"><label id="enh-group-use-label">引入代理集合（use）</label>' + ocMultiSelectHTML('enh-group-use', [], providerOptions(), '引入代理集合', providers.length ? '选择代理集合' : '当前配置未定义 proxy-providers') + '<span class="hint">' + (providers.length ? '当前配置可用的代理集合：' + esc(providers.join('、')) : '当前配置未定义 proxy-providers；可先编辑配置文件添加代理集合。') + '</span></div>' +
            '</div>' +
            '<div id="enh-group-health-common" class="enh-group-health-common" hidden>' +
              '<div class="enh-form-grid">' +
                '<div class="field"><label for="enh-group-url">健康检查测试地址（url）</label><input id="enh-group-url" type="text" placeholder="默认 http://www.gstatic.com/generate_204" autocomplete="off" spellcheck="false"></div>' +
                '<div class="field"><label for="enh-group-interval">检查间隔（秒，interval）</label><input id="enh-group-interval" type="number" min="0" step="1" placeholder="默认 300" autocomplete="off"></div>' +
              '</div>' +
              '<span class="hint">自动选择 / 故障转移 / 负载均衡默认使用 http://www.gstatic.com/generate_204、间隔 300 秒，可在此修改。</span>' +
            '</div>' +
            '<div class="enh-switch-list">' +
              '<label class="enh-switch-row" for="enh-group-include-all"><span>引入所有出站代理、代理集合 <small>include-all</small></span><input type="checkbox" class="switch" id="enh-group-include-all"></label>' +
            '</div>' +
          '</div>' +
          '<div class="enh-group-more-head">' +
            '<button type="button" class="btn small enh-group-more-btn" id="enh-group-more-btn" aria-expanded="false" aria-controls="enh-group-advanced">更多设置' + icon('chevron', 'sm') + '<span class="enh-group-more-badge" id="enh-group-more-badge" hidden></span></button>' +
            '<span class="hint">健康检查高级项、成员筛选、引入范围、显示与其他属性（不常用项默认折叠）</span>' +
          '</div>' +
          '<div id="enh-group-advanced" class="enh-group-advanced" hidden>' +
            '<div class="enh-group-card">' +
              '<div class="enh-group-card-title">健康检查与策略</div>' +
              '<div class="enh-form-grid">' +
                '<div class="field"><label for="enh-group-expected-status">期望状态码（expected-status）</label><input id="enh-group-expected-status" type="text" placeholder="* 或 204 / 200/302/400-503" autocomplete="off" spellcheck="false"></div>' +
                '<div class="field"><label for="enh-group-timeout">超时（毫秒，timeout）</label><input id="enh-group-timeout" type="number" min="0" step="1" placeholder="5000" autocomplete="off"></div>' +
                '<div class="field"><label for="enh-group-max-failed-times">最大失败次数（max-failed-times）</label><input id="enh-group-max-failed-times" type="number" min="0" step="1" placeholder="5" autocomplete="off"></div>' +
                '<div class="field"><label for="enh-group-tolerance">容差（毫秒，tolerance）</label><input id="enh-group-tolerance" type="number" min="0" step="1" placeholder="50" autocomplete="off"></div>' +
                '<div class="field"><label id="enh-group-strategy-label">负载均衡策略（strategy）</label>' + ocSelectHTML('enh-group-strategy', '', GROUP_STRATEGY_OPTIONS, 'enh-group-strategy-label') + '</div>' +
              '</div>' +
              '<div class="enh-switch-list">' +
                '<label class="enh-switch-row" for="enh-group-lazy"><span>懒惰状态 <small>lazy</small><span class="enh-switch-hint">未选择到当前策略组时跳过健康检查</span></span><input type="checkbox" class="switch" id="enh-group-lazy" checked></label>' +
              '</div>' +
            '</div>' +
            '<div class="enh-group-card">' +
              '<div class="enh-group-card-title">成员筛选与引入范围</div>' +
              '<div class="enh-form-grid">' +
                '<div class="field"><label for="enh-group-filter">过滤节点（filter）</label><input id="enh-group-filter" type="text" placeholder="正则表达式，如 (?i)港|香港" autocomplete="off" spellcheck="false"></div>' +
                '<div class="field"><label for="enh-group-exclude-filter">排除节点（exclude-filter）</label><input id="enh-group-exclude-filter" type="text" placeholder="正则表达式，如 (?i)美|日" autocomplete="off" spellcheck="false"></div>' +
                '<div class="field"><label id="enh-group-exclude-type-label">排除节点类型（exclude-type）</label>' + ocMultiSelectHTML('enh-group-exclude-type', [], EXCLUDE_TYPE_OPTIONS, '排除节点类型', '选择要排除的节点类型') + '<span class="hint">按节点类型排除（仅作用于引入的出站代理），可多选。</span></div>' +
              '</div>' +
              '<div class="enh-switch-list">' +
                '<label class="enh-switch-row" for="enh-group-include-all-proxies"><span>引入所有出站代理 <small>include-all-proxies</small></span><input type="checkbox" class="switch" id="enh-group-include-all-proxies"></label>' +
                '<label class="enh-switch-row" for="enh-group-include-all-providers"><span>引入所有代理集合 <small>include-all-providers</small><span class="enh-switch-hint">会使“引入代理集合（use）”失效</span></span><input type="checkbox" class="switch" id="enh-group-include-all-providers"></label>' +
              '</div>' +
            '</div>' +
            '<div class="enh-group-card">' +
              '<div class="enh-group-card-title">显示与其他属性</div>' +
              '<div class="enh-form-grid">' +
                '<div class="field"><label for="enh-group-icon">代理组图标（icon，URL 可选）</label><input id="enh-group-icon" type="text" placeholder="https://example.com/icon.png" autocomplete="off" spellcheck="false"></div>' +
                '<div class="field"><label for="enh-group-default-selected">默认选择节点（default-selected）</label><input id="enh-group-default-selected" type="text" placeholder="默认选中的节点名" autocomplete="off"></div>' +
                '<div class="field"><label for="enh-group-empty-fallback">空组回退（empty-fallback）</label><input id="enh-group-empty-fallback" type="text" placeholder="COMPATIBLE" autocomplete="off"></div>' +
              '</div>' +
              '<div class="enh-switch-list">' +
                '<label class="enh-switch-row" for="enh-group-disable-udp"><span>禁用 UDP <small>disable-udp</small></span><input type="checkbox" class="switch" id="enh-group-disable-udp"></label>' +
                '<label class="enh-switch-row" for="enh-group-hidden"><span>隐藏代理组 <small>hidden</small></span><input type="checkbox" class="switch" id="enh-group-hidden"></label>' +
              '</div>' +
            '</div>' +
          '</div>' +
          '<div class="enh-group-actions">' +
            '<button type="button" class="btn primary" id="enh-group-add-prepend">' + icon('arrowUp', 'sm') + '添加前置代理组</button>' +
            '<button type="button" class="btn primary" id="enh-group-add-append">' + icon('arrowDown', 'sm') + '添加后置代理组</button>' +
          '</div>' +
        '</div>' +
        '<div class="enh-toolbar"><input id="enh-search" class="filter-input" type="search" placeholder="搜索代理组名称、类型或属性" aria-label="搜索代理组名称或类型" autocomplete="off">' + ocSelectHTML('enh-type-filter', '', [{ value: '', label: '全部类型' }], null, '按类型筛选') + '</div>' +
        '<div id="enh-list" class="enh-list"><div class="loading-row">正在读取代理组…</div></div>' +
        enhFootHTML(name, hadExisting),
      confirmText: '保存并应用',
      cancelText: '取消',
      busyText: '正在保存并应用…',
      onOpen: function (dlg) {
        const fieldEl = function (id) { return $('#' + id, dlg); };
        const valOf = function (id) { const el = fieldEl(id); return el ? String(el.value || '').trim() : ''; };
        const setVal = function (id, v) { const el = fieldEl(id); if (el) el.value = v == null ? '' : String(v); };
        const checked = function (id) { const el = fieldEl(id); return !!(el && el.checked); };
        const setChecked = function (id, v) { const el = fieldEl(id); if (el) el.checked = !!v; };
        const customVal = function (id) { const el = fieldEl(id); return el ? String(el.dataset.ocValue || '') : ''; };
        const multiVals = function (id) {
          const el = fieldEl(id);
          const raw = el ? String(el.dataset.ocValues || '') : '';
          return raw ? raw.split('\u001f').filter(Boolean) : [];
        };
        const advEl = fieldEl('enh-group-advanced');
        const moreBtn = fieldEl('enh-group-more-btn');
        const moreBadge = fieldEl('enh-group-more-badge');
        const setMoreOpen = function (open) {
          if (advEl) advEl.hidden = !open;
          if (moreBtn) {
            moreBtn.setAttribute('aria-expanded', open ? 'true' : 'false');
            moreBtn.classList.toggle('open', !!open);
          }
        };
        const countAdvanced = function () {
          let n = 0;
          ['enh-group-expected-status', 'enh-group-timeout', 'enh-group-max-failed-times', 'enh-group-tolerance', 'enh-group-filter', 'enh-group-exclude-filter', 'enh-group-icon', 'enh-group-default-selected', 'enh-group-empty-fallback'].forEach(function (id) { if (valOf(id) !== '') n++; });
          if (customVal('enh-group-strategy')) n++;
          if (multiVals('enh-group-exclude-type').length) n++;
          if (checked('enh-group-include-all-proxies')) n++;
          if (checked('enh-group-include-all-providers')) n++;
          if (checked('enh-group-disable-udp')) n++;
          if (checked('enh-group-hidden')) n++;
          if (!checked('enh-group-lazy')) n++;
          return n;
        };
        const updateBadge = function () {
          if (!moreBadge) return;
          const n = countAdvanced();
          moreBadge.hidden = n === 0;
          moreBadge.textContent = '已设置 ' + n + ' 项';
        };
        const typeOptions = function () {
          return [{ value: '', label: '全部类型' }].concat(allTypes().map(function (t) { return { value: t, label: t }; }));
        };
        const typeSel = initOcSelect(dlg, 'enh-type-filter', typeOptions(), function (val) { typeFilter = val || ''; renderList(dlg); });
        const syncTypeCommon = function () {
          const t = groupTypeSel ? groupTypeSel.getValue() : 'select';
          const auto = t === 'url-test' || t === 'fallback' || t === 'load-balance';
          const common = fieldEl('enh-group-health-common');
          if (common) common.hidden = !auto;
        };
        const groupTypeSel = initOcSelect(dlg, 'enh-group-type', GROUP_TYPE_OPTIONS, function () { syncTypeCommon(); });
        const strategySel = initOcSelect(dlg, 'enh-group-strategy', GROUP_STRATEGY_OPTIONS, function () { updateBadge(); });
        let proxySel = initOcMultiSelect(dlg, 'enh-group-proxies', proxyOptions(), [], null, '选择节点或策略组');
        const useSel = initOcMultiSelect(dlg, 'enh-group-use', providerOptions(), [], null, providers.length ? '选择代理集合' : '当前配置未定义 proxy-providers');
        const excludeTypeSel = initOcMultiSelect(dlg, 'enh-group-exclude-type', EXCLUDE_TYPE_OPTIONS, [], function () { updateBadge(); }, '选择要排除的节点类型');
        syncTypeCommon();
        const resetGroupForm = function () {
          if (groupTypeSel) groupTypeSel.setValue('select');
          if (strategySel) strategySel.setValue('');
          if (proxySel) proxySel.setValue([]);
          if (useSel) useSel.setValue([]);
          if (excludeTypeSel) excludeTypeSel.setValue([]);
          ['enh-group-name', 'enh-group-url', 'enh-group-interval', 'enh-group-expected-status', 'enh-group-timeout', 'enh-group-max-failed-times', 'enh-group-tolerance', 'enh-group-filter', 'enh-group-exclude-filter', 'enh-group-icon', 'enh-group-default-selected', 'enh-group-empty-fallback'].forEach(function (id) { setVal(id, ''); });
          ['enh-group-include-all', 'enh-group-include-all-proxies', 'enh-group-include-all-providers', 'enh-group-disable-udp', 'enh-group-hidden'].forEach(function (id) { setChecked(id, false); });
          setChecked('enh-group-lazy', true);
          const nameEl = fieldEl('enh-group-name');
          if (nameEl) nameEl.classList.remove('invalid');
          syncTypeCommon();
          setMoreOpen(false);
          updateBadge();
        };
        const nameInput = fieldEl('enh-group-name');
        if (nameInput) nameInput.addEventListener('input', function () { if (nameInput.value.trim()) nameInput.classList.remove('invalid'); });
        if (moreBtn) moreBtn.addEventListener('click', function () { setMoreOpen(advEl ? advEl.hidden : false); });
        if (advEl) {
          advEl.addEventListener('input', updateBadge);
          advEl.addEventListener('change', updateBadge);
        }
        const search = $('#enh-search', dlg);
        if (search) search.addEventListener('input', function () { query = search.value || ''; renderList(dlg); });
        const addGroup = function (pos) {
          const gtype = groupTypeSel ? groupTypeSel.getValue() : 'select';
          const gname = valOf('enh-group-name');
          if (!gname) {
            if (nameInput) { nameInput.classList.add('invalid'); nameInput.focus(); }
            toast('请填写代理组名称', 'error');
            return;
          }
          const exists = base.some(function (g) { return gName(g) === gname; }) ||
            (draft.groups_prepend || []).concat(draft.groups_append || []).some(function (g) { return gName(g) === gname; });
          if (exists) { toast('已存在同名代理组：' + gname, 'error'); return; }
          const proxies = proxySel ? proxySel.getValue() : [];
          const useList = useSel ? useSel.getValue() : [];
          const includeAll = checked('enh-group-include-all');
          const includeAllProxies = checked('enh-group-include-all-proxies');
          const includeAllProviders = checked('enh-group-include-all-providers');
          if (!proxies.length && !useList.length && !includeAll && !includeAllProxies && !includeAllProviders) {
            toast('请选择引入代理 / 代理集合，或在“更多设置”中开启引入所有代理 / 代理集合', 'error', 5200);
            return;
          }
          const isAuto = gtype === 'url-test' || gtype === 'fallback' || gtype === 'load-balance';
          const numSpecs = [
            ['enh-group-interval', 'interval', '检查间隔'],
            ['enh-group-timeout', 'timeout', '超时'],
            ['enh-group-max-failed-times', 'max-failed-times', '最大失败次数'],
            ['enh-group-tolerance', 'tolerance', '容差']
          ];
          const nums = {};
          for (let i = 0; i < numSpecs.length; i++) {
            let raw = valOf(numSpecs[i][0]);
            if (numSpecs[i][0] === 'enh-group-interval' && isAuto && raw === '') raw = '300';
            if (raw === '') continue;
            const n = Number(raw);
            if (!Number.isFinite(n) || n < 0) { toast(numSpecs[i][2] + ' 必须是非负数字', 'error'); return; }
            nums[numSpecs[i][1]] = n;
          }
          const group = { name: gname, type: gtype };
          if (proxies.length) group.proxies = proxies;
          if (useList.length) group.use = useList;
          if (includeAll) group['include-all'] = true;
          if (includeAllProxies) group['include-all-proxies'] = true;
          if (includeAllProviders) group['include-all-providers'] = true;
          Object.keys(nums).forEach(function (k) { group[k] = nums[k]; });
          const textSpecs = [
            ['enh-group-url', 'url'],
            ['enh-group-expected-status', 'expected-status'],
            ['enh-group-default-selected', 'default-selected'],
            ['enh-group-empty-fallback', 'empty-fallback'],
            ['enh-group-filter', 'filter'],
            ['enh-group-exclude-filter', 'exclude-filter'],
            ['enh-group-icon', 'icon']
          ];
          textSpecs.forEach(function (pair) { const v = valOf(pair[0]); if (v !== '') group[pair[1]] = v; });
          if (isAuto && !group.url) group.url = 'http://www.gstatic.com/generate_204';
          const strategy = strategySel ? strategySel.getValue() : '';
          if (strategy) group.strategy = strategy;
          const excludeTypes = excludeTypeSel ? excludeTypeSel.getValue() : [];
          if (excludeTypes.length) group['exclude-type'] = excludeTypes.join('|');
          if (!checked('enh-group-lazy')) group.lazy = false;
          if (checked('enh-group-disable-udp')) group['disable-udp'] = true;
          if (checked('enh-group-hidden')) group.hidden = true;
          const key = pos === 'append' ? 'groups_append' : 'groups_prepend';
          draft[key] = (draft[key] || []).concat([group]);
          resetGroupForm();
          if (typeSel) typeSel.setOptions(typeOptions());
          if (proxySel) proxySel.setOptions(proxyOptions());
          renderList(dlg);
          toast('已添加' + (pos === 'append' ? '后置' : '前置') + '代理组 ' + gname, 'ok', 2600);
        };
        const addPre = $('#enh-group-add-prepend', dlg);
        if (addPre) addPre.addEventListener('click', function () { addGroup('prepend'); });
        const addApp = $('#enh-group-add-append', dlg);
        if (addApp) addApp.addEventListener('click', function () { addGroup('append'); });
        const list = $('#enh-list', dlg);
        if (list) list.addEventListener('click', function (ev) {
          const btn = ev.target.closest('[data-enh-act]');
          if (!btn) return;
          const act = btn.dataset.enhAct;
          if (act === 'exclude') {
            const n = btn.dataset.name || '';
            if (n && draft.groups_delete.indexOf(n) < 0) draft.groups_delete.push(n);
          } else if (act === 'restore') {
            const n = btn.dataset.name || '';
            draft.groups_delete = draft.groups_delete.filter(function (x) { return x !== n; });
          } else if (act === 'remove-add') {
            const listKey = btn.dataset.list;
            const idx = Number(btn.dataset.index);
            if (Array.isArray(draft[listKey]) && idx >= 0) draft[listKey].splice(idx, 1);
          } else if (act === 'clone') {
            const n = btn.dataset.name || '';
            const orig = base.find(function (g) { return gName(g) === n; });
            if (orig) {
              resetGroupForm();
              setVal('enh-group-name', n + '-copy');
              if (groupTypeSel) groupTypeSel.setValue(gType(orig) || 'select');
              syncTypeCommon();
              if (strategySel) strategySel.setValue(orig.strategy || '');
              if (proxySel) proxySel.setValue(splitList(orig.proxies));
              if (useSel) useSel.setValue(splitList(orig.use));
              if (excludeTypeSel) excludeTypeSel.setValue(splitPipe(orig['exclude-type']));
              setVal('enh-group-icon', orig.icon || '');
              setVal('enh-group-url', orig.url || '');
              setVal('enh-group-expected-status', orig['expected-status'] || '');
              setVal('enh-group-interval', orig.interval != null ? orig.interval : '');
              setVal('enh-group-timeout', orig.timeout != null ? orig.timeout : '');
              setVal('enh-group-max-failed-times', orig['max-failed-times'] != null ? orig['max-failed-times'] : '');
              setVal('enh-group-tolerance', orig.tolerance != null ? orig.tolerance : '');
              setVal('enh-group-filter', orig.filter || '');
              setVal('enh-group-exclude-filter', orig['exclude-filter'] || '');
              setVal('enh-group-default-selected', orig['default-selected'] || '');
              setVal('enh-group-empty-fallback', orig['empty-fallback'] || '');
              setChecked('enh-group-include-all', !!orig['include-all']);
              setChecked('enh-group-include-all-proxies', !!orig['include-all-proxies']);
              setChecked('enh-group-include-all-providers', !!orig['include-all-providers']);
              setChecked('enh-group-lazy', orig.lazy !== false);
              setChecked('enh-group-disable-udp', !!orig['disable-udp']);
              setChecked('enh-group-hidden', !!orig.hidden);
              updateBadge();
              setMoreOpen(countAdvanced() > 0);
              const ni = fieldEl('enh-group-name');
              if (ni) { ni.focus(); ni.select && ni.select(); }
            }
            return;
          }
          renderList(dlg);
        });
        bindEnhancementFooter(dlg, name, hadExisting);
        renderList(dlg);
      },
      onConfirm: async function () {
        await putEnhancement(name, draft);
        return true;
      }
    });
  }

  async function openRulesEnhancementModal(name) {
    if (!name) return;
    let data;
    try { data = await fetchEnhancementData(name); } catch (err) { toast((err && err.message) || '读取规则增强失败', 'error'); return; }
    const base = (data.base && data.base.rules) || [];
    const draft = normalizeEnhancement(data.enhancement);
    const hadExisting = enhancementHasContent(draft);
    let position = 'prepend';
    let query = '';
    const RULE_TYPES = [
      { value: 'DOMAIN', label: '匹配完整域名 (DOMAIN)', ph: 'example.com' },
      { value: 'DOMAIN-SUFFIX', label: '匹配域名后缀 (DOMAIN-SUFFIX)', ph: 'example.com' },
      { value: 'DOMAIN-KEYWORD', label: '匹配域名关键字 (DOMAIN-KEYWORD)', ph: 'google' },
      { value: 'DOMAIN-WILDCARD', label: '匹配域名通配符 (DOMAIN-WILDCARD)', ph: '*.example.com' },
      { value: 'IP-CIDR', label: '匹配 IPv4 网段 (IP-CIDR)', ph: '192.168.0.0/16', noResolve: true },
      { value: 'IP-CIDR6', label: '匹配 IPv6 网段 (IP-CIDR6)', ph: '2001:db8::/32', noResolve: true },
      { value: 'GEOIP', label: '匹配 IP 归属地 (GEOIP)', ph: 'CN', noResolve: true },
      { value: 'GEOSITE', label: '匹配域名集合 (GEOSITE)', ph: 'cn' },
      { value: 'PROCESS-NAME', label: '匹配进程名 (PROCESS-NAME)', ph: 'chrome' },
      { value: 'DST-PORT', label: '匹配目标端口 (DST-PORT)', ph: '443' },
      { value: 'SRC-PORT', label: '匹配源端口 (SRC-PORT)', ph: '6881' },
      { value: 'NETWORK', label: '匹配网络类型 (NETWORK)', ph: 'tcp' },
      { value: 'RULE-SET', label: '匹配规则集 (RULE-SET)', ph: '规则集名称' },
      { value: 'MATCH', label: '匹配全部流量 (MATCH)', ph: '', matchAll: true }
    ];
    const ruleTypeInfo = function (val) {
      return RULE_TYPES.find(function (t) { return t.value === val; }) || RULE_TYPES[0];
    };
    const policyList = [];
    const policySeen = {};
    const addPolicy = function (val, label) {
      if (!val || policySeen[val]) return;
      policySeen[val] = true;
      policyList.push({ value: val, label: label || val });
    };
    addPolicy('DIRECT', '直接连接 (DIRECT)');
    addPolicy('REJECT', '拒绝连接 (REJECT)');
    addPolicy('REJECT-DROP', '丢弃 (REJECT-DROP)');
    addPolicy('PASS', '绕过 (PASS)');
    ((data.base && data.base.groups) || []).forEach(function (g) { addPolicy(String((g && g.name) || '')); });
    (draft.groups_prepend || []).concat(draft.groups_append || []).forEach(function (g) { addPolicy(String((g && g.name) || '')); });
    addRulePolicyNames(data.base && data.base.rules, addPolicy);
    addRulePolicyNames((draft.rules_prepend || []).concat(draft.rules_append || []), addPolicy);
    const renderList = function (dlg) {
      const rows = [];
      base.forEach(function (r) { rows.push({ kind: 'base', rule: String(r), source: '订阅原始', excluded: (draft.rules_delete || []).indexOf(String(r)) >= 0 }); });
      [['rules_prepend', '新增前置'], ['rules_append', '新增后置']].forEach(function (pair) {
        (draft[pair[0]] || []).forEach(function (r, idx) { rows.push({ kind: 'add', list: pair[0], idx: idx, rule: String(r), source: pair[1] }); });
      });
      const q = query.trim().toLowerCase();
      const filtered = rows.filter(function (r) { return !q || (r.rule + ' ' + r.source).toLowerCase().indexOf(q) >= 0; });
      const list = $('#enh-list', dlg);
      if (!list) return;
      if (!filtered.length) {
        list.innerHTML = '<div class="enh-empty">没有匹配的规则</div>';
      } else {
        list.innerHTML = '<div class="table-wrap"><table class="rows enh-table"><thead><tr><th class="col-idx">#</th><th>规则</th><th>来源</th><th>操作</th></tr></thead><tbody>' +
          filtered.map(function (r, i) {
            const action = r.kind === 'base'
              ? '<button type="button" class="enh-link-btn' + (r.excluded ? '' : ' danger') + '" data-enh-act="' + (r.excluded ? 'restore' : 'exclude') + '" data-rule="' + esc(r.rule) + '">' + (r.excluded ? '恢复' : '排除') + '</button>'
              : '<button type="button" class="enh-link-btn danger" data-enh-act="remove-add" data-list="' + r.list + '" data-index="' + r.idx + '">移除</button>';
            return '<tr' + (r.excluded ? ' class="enh-excluded"' : '') + '><td class="col-idx">' + (i + 1) + '</td><td class="mono enh-rule-text">' + esc(r.rule) + (r.excluded ? ' <span class="badge outline">已排除</span>' : '') + '</td><td class="cell-sub">' + esc(r.source) + '</td><td>' + action + '</td></tr>';
          }).join('') + '</tbody></table></div>';
      }
      const count = $('#enh-count', dlg);
      if (count) count.textContent = rows.length + ' 条规则 · 已排除 ' + (draft.rules_delete || []).length + ' 条';
    };
    openDialog({
      title: '编辑规则 · ' + name,
      xl: true,
      body:
        '<div class="enh-node-add enh-rule-add">' +
          '<div class="enh-rule-form-row">' +
            '<div class="enh-rule-col"><label id="enh-rule-type-label">规则类型</label>' +
              ocSelectHTML('enh-rule-type', 'DOMAIN', RULE_TYPES.map(function (t) { return { value: t.value, label: t.label }; }), 'enh-rule-type-label') +
            '</div>' +
            '<div class="enh-rule-col"><label for="enh-rule-input">规则内容</label>' +
              '<input id="enh-rule-input" type="text" placeholder="example.com" autocomplete="off" spellcheck="false">' +
            '</div>' +
            '<div class="enh-rule-col"><label id="enh-rule-policy-label">代理策略</label>' +
              ocSelectHTML('enh-rule-policy', 'DIRECT', policyList, 'enh-rule-policy-label') +
            '</div>' +
            '<div class="enh-rule-col enh-rule-col-pos"><span class="enh-rule-label">添加位置</span>' +
              '<div class="btn-group" id="enh-rule-pos" role="group" aria-label="添加位置"><button type="button" data-pos="prepend">前置</button><button type="button" data-pos="append">后置</button></div>' +
            '</div>' +
            '<div class="enh-rule-col enh-rule-col-submit"><button type="button" class="btn primary" id="enh-rule-add-btn">添加规则</button></div>' +
          '</div>' +
          '<label class="inline-check enh-rule-noresolve" id="enh-rule-noresolve-wrap" hidden><input type="checkbox" class="check" id="enh-rule-no-resolve"> 附加 no-resolve</label>' +
          '<div class="enh-rule-error" id="enh-rule-error" role="alert"></div>' +
        '</div>' +
        '<div class="enh-toolbar"><input id="enh-search" class="filter-input" type="search" placeholder="搜索规则内容" aria-label="搜索规则内容" autocomplete="off"></div>' +
        '<div id="enh-list" class="enh-list"><div class="loading-row">正在读取规则…</div></div>' +
        enhFootHTML(name, hadExisting),
      confirmText: '保存并应用',
      cancelText: '取消',
      busyText: '正在保存并应用…',
      onOpen: function (dlg) {
        const typeSel = initOcSelect(dlg, 'enh-rule-type', RULE_TYPES.map(function (t) { return { value: t.value, label: t.label }; }), function () { syncType(); });
        const contentInput = $('#enh-rule-input', dlg);
        const policySel = initOcSelect(dlg, 'enh-rule-policy', policyList, null);
        const noResolveWrap = $('#enh-rule-noresolve-wrap', dlg);
        const noResolve = $('#enh-rule-no-resolve', dlg);
        const errEl = $('#enh-rule-error', dlg);
        const setError = function (msg) {
          if (errEl) errEl.textContent = msg || '';
          if (contentInput) {
            contentInput.classList.toggle('invalid', !!msg);
            if (msg) contentInput.setAttribute('aria-invalid', 'true'); else contentInput.removeAttribute('aria-invalid');
          }
        };
        const syncType = function () {
          const info = ruleTypeInfo(typeSel ? typeSel.getValue() : 'DOMAIN');
          if (contentInput) {
            contentInput.placeholder = info.matchAll ? '无需填写' : (info.ph || '请输入规则内容');
            contentInput.disabled = !!info.matchAll;
            if (info.matchAll) contentInput.value = '';
          }
          if (noResolveWrap) noResolveWrap.hidden = !info.noResolve;
          if (info.noResolve && noResolve && !noResolve.dataset.touched) noResolve.checked = true;
          setError('');
        };
        syncType();
        const posBtns = $$('#enh-rule-pos button', dlg);
        const setPos = function (val) { position = val; posBtns.forEach(function (b) { b.classList.toggle('on', b.dataset.pos === position); }); };
        setPos('prepend');
        posBtns.forEach(function (b) { b.addEventListener('click', function () { setPos(b.dataset.pos === 'append' ? 'append' : 'prepend'); }); });
        if (contentInput) contentInput.addEventListener('input', function () { if (contentInput.value.trim()) setError(''); });
        if (noResolve) noResolve.addEventListener('change', function () { noResolve.dataset.touched = '1'; });
        const search = $('#enh-search', dlg);
        if (search) search.addEventListener('input', function () { query = search.value || ''; renderList(dlg); });
        const doAdd = function () {
          const type = typeSel ? typeSel.getValue() : 'DOMAIN';
          const info = ruleTypeInfo(type);
          const content = info.matchAll ? '' : String(contentInput ? contentInput.value : '').trim();
          const policy = policySel ? policySel.getValue() : 'DIRECT';
          if (!info.matchAll && !content) {
            setError('请填写规则内容');
            if (contentInput) contentInput.focus();
            return;
          }
          if (!info.matchAll && contentInput) contentInput.value = content;
          if (/\s/.test(content)) {
            setError('规则内容不能包含空格');
            if (contentInput) contentInput.focus();
            return;
          }
          let rule;
          if (info.matchAll) {
            rule = 'MATCH,' + policy;
          } else {
            rule = type + ',' + content + ',' + policy;
            if (info.noResolve && noResolve && noResolve.checked) rule += ',no-resolve';
          }
          const key = position === 'append' ? 'rules_append' : 'rules_prepend';
          if ((draft[key] || []).indexOf(rule) >= 0 || base.indexOf(rule) >= 0) {
            toast('规则已存在：' + rule, 'info', 2600);
            return;
          }
          draft[key] = (draft[key] || []).concat([rule]);
          if (contentInput && !info.matchAll) contentInput.value = '';
          setError('');
          renderList(dlg);
          toast('已添加规则：' + rule, 'ok', 2600);
        };
        const addBtn = $('#enh-rule-add-btn', dlg);
        if (addBtn) addBtn.addEventListener('click', doAdd);
        if (contentInput) contentInput.addEventListener('keydown', function (ev) {
          if (ev.key === 'Enter') { ev.preventDefault(); doAdd(); }
        });
        const list = $('#enh-list', dlg);
        if (list) list.addEventListener('click', function (ev) {
          const btn = ev.target.closest('[data-enh-act]');
          if (!btn) return;
          const act = btn.dataset.enhAct;
          if (act === 'exclude') {
            const r = btn.dataset.rule || '';
            if (r && draft.rules_delete.indexOf(r) < 0) draft.rules_delete.push(r);
          } else if (act === 'restore') {
            const r = btn.dataset.rule || '';
            draft.rules_delete = draft.rules_delete.filter(function (x) { return x !== r; });
          } else if (act === 'remove-add') {
            const listKey = btn.dataset.list;
            const idx = Number(btn.dataset.index);
            if (Array.isArray(draft[listKey]) && idx >= 0) draft[listKey].splice(idx, 1);
          }
          renderList(dlg);
        });
        bindEnhancementFooter(dlg, name, hadExisting);
        renderList(dlg);
        if (contentInput) contentInput.focus();
      },
      onConfirm: async function () {
        await putEnhancement(name, draft);
        return true;
      }
    });
  }

  async function openMergeEnhancementModal(name) {
    if (!name) return;
    let data;
    try { data = await fetchEnhancementData(name); } catch (err) { toast((err && err.message) || '读取订阅增强失败', 'error'); return; }
    const draft = normalizeEnhancement(data.enhancement);
    const hadExisting = enhancementHasContent(draft);
    const defaultMerge = MERGE_TEMPLATE;
    let editor = null;
    openDialog({
      title: '扩展覆写配置 · ' + name,
      sub: '以 YAML 映射形式合并到有效配置；对象递归合并，数组和标量整体替换。',
      xl: true,
      body:
        yamlToolbarHTML('对象递归合并，数组和标量整体替换') +
        '<div id="monaco-host" class="monaco-host"><div class="loading-row">正在加载 Monaco 编辑器…</div></div>' +
        enhFootHTML(name, hadExisting),
      confirmText: '保存并应用',
      cancelText: '取消',
      busyText: '正在保存并应用…',
      onOpen: async function (dlg) {
        const confirm = $('#dialog-confirm', dlg);
        if (confirm) confirm.disabled = true;
        bindEnhancementFooter(dlg, name, hadExisting);
        bindYamlFormatButton(dlg, 'merge-format', function () { return editor; });
        try {
          const monaco = await loadMonacoEditor();
          if (!dlg.open) return;
          const host = $('#monaco-host', dlg);
          if (!host) return;
          host.innerHTML = '';
          editor = createMonaco(monaco, host, draft.merge_yaml || defaultMerge, 'yaml');
          state.modalEditor = editor;
          attachYamlValidation(monaco, editor, dlg, 'monaco-status', 'merge');
          if (confirm) confirm.disabled = false;
        } catch (err) {
          const host = $('#monaco-host', dlg);
          if (host) host.innerHTML = '<div class="ip-error">编辑器加载失败：' + esc((err && err.message) || String(err)) + '</div>';
          toast('Monaco 编辑器加载失败', 'error', 8000);
        }
      },
      onConfirm: async function () {
        if (!editor) throw new Error('编辑器尚未就绪，请稍候');
        draft.merge_yaml = editor.getValue().trim();
        if (draft.merge_yaml === '{}' || draft.merge_yaml === '' || draft.merge_yaml === defaultMerge.trim()) draft.merge_yaml = '';
        await putEnhancement(name, draft);
        return true;
      }
    });
  }

  async function openScriptEnhancementModal(name) {
    if (!name) return;
    let data;
    try { data = await fetchEnhancementData(name); } catch (err) { toast((err && err.message) || '读取订阅增强失败', 'error'); return; }
    const draft = normalizeEnhancement(data.enhancement);
    const hadExisting = enhancementHasContent(draft);
    const defaultScript = '/**\n * main 接收有效配置与订阅名称，必须返回配置对象\n * @param {Record<string, any>} config 全局覆写后的配置对象\n * @param {string} profileName 当前订阅 / 配置名称\n * @returns {Record<string, any>}\n */\nfunction main(config, profileName) {\n  return config;\n}';
    let editor = null;
    openDialog({
      title: '扩展脚本 · ' + name,
      sub: '使用 JavaScript 编写 main(config, profileName) 函数，返回最终配置对象；执行超时 3 秒。',
      xl: true,
      body:
        scriptToolbarHTML() +
        '<div id="monaco-host" class="monaco-host"><div class="loading-row">正在加载 Monaco 编辑器…</div></div>' +
        enhFootHTML(name, hadExisting),
      confirmText: '保存并应用',
      cancelText: '取消',
      busyText: '正在保存并应用…',
      onOpen: async function (dlg) {
        const confirm = $('#dialog-confirm', dlg);
        if (confirm) confirm.disabled = true;
        bindEnhancementFooter(dlg, name, hadExisting);
        bindJsFormatButton(dlg, 'script-format', function () { return editor; });
        try {
          const monaco = await loadMonacoEditor();
          if (!dlg.open) return;
          const host = $('#monaco-host', dlg);
          if (!host) return;
          host.innerHTML = '';
          editor = createMonaco(monaco, host, draft.script || defaultScript, 'javascript');
          state.modalEditor = editor;
          attachMonacoDiagnostics(monaco, editor, dlg, 'monaco-status');
          if (confirm) confirm.disabled = false;
        } catch (err) {
          const host = $('#monaco-host', dlg);
          if (host) host.innerHTML = '<div class="ip-error">编辑器加载失败：' + esc((err && err.message) || String(err)) + '</div>';
          toast('Monaco 编辑器加载失败', 'error', 8000);
        }
      },
      onConfirm: async function () {
        if (!editor) throw new Error('编辑器尚未就绪，请稍候');
        draft.script = editor.getValue().trim();
        if (draft.script === defaultScript.trim()) draft.script = '';
        await putEnhancement(name, draft);
        return true;
      }
    });
  }

  // ---------- 全局增强（高级选项：全局规则 / 全局扩展覆写配置 / 全局扩展脚本） ----------

  function normalizeGlobalEnhancement(g) {
    const out = { rules_prepend: [], rules_append: [], rules_delete: [], merge_yaml: '', script: '' };
    if (!g || typeof g !== 'object') return out;
    ['rules_prepend', 'rules_append', 'rules_delete'].forEach(function (k) {
      if (Array.isArray(g[k])) out[k] = g[k].map(String).filter(Boolean);
    });
    out.merge_yaml = typeof g.merge_yaml === 'string' ? g.merge_yaml : '';
    out.script = typeof g.script === 'string' ? g.script : '';
    return out;
  }

  async function fetchGlobalEnhancement() {
    const data = await api('/api/global-enhancement');
    return normalizeGlobalEnhancement(data && data.global);
  }

  async function afterGlobalEnhancementChange() {
    await Promise.all([
      refreshStatus(true).catch(function () {}),
      loadProfiles().catch(function () {}),
      loadSubscriptions().catch(function () {})
    ]);
    updateChrome();
  }

  async function putGlobalEnhancement(g, okMsg) {
    const res = await api('/api/global-enhancement', { method: 'PUT', body: g });
    toast(okMsg, 'ok', 3200);
    showWarnings(res && res.warnings);
    await afterGlobalEnhancementChange();
    return res;
  }

  function globalEnhFootHTML(resetLabel) {
    return '<div class="enh-foot">' +
      '<span class="hint">执行顺序：全局规则 → 全局覆写 → 全局脚本 → 单配置增强；保存后内核运行中会自动重启。</span>' +
      '<div class="enh-foot-actions">' +
        '<span class="cell-sub" id="genh-count"></span>' +
        '<button type="button" class="btn small ghost" id="genh-reset-btn" title="清空本项全局配置">' + esc(resetLabel) + '</button>' +
      '</div>' +
    '</div>';
  }

  function bindGlobalReset(dlg, field, hasExisting, label) {
    const reset = $('#genh-reset-btn', dlg);
    if (!reset) return;
    if (!hasExisting) reset.disabled = true;
    reset.addEventListener('click', async function () {
      if (!hasExisting) { toast('当前没有可重置的内容', 'info', 2400); return; }
      reset.disabled = true;
      try {
        const cur = await fetchGlobalEnhancement();
        if (field === 'rules') {
          cur.rules_prepend = [];
          cur.rules_append = [];
          cur.rules_delete = [];
        } else if (field === 'merge_yaml') {
          cur.merge_yaml = '';
        } else if (field === 'script') {
          cur.script = '';
        }
        const res = await api('/api/global-enhancement', { method: 'PUT', body: cur });
        toast('已重置' + label, 'ok', 3200);
        showWarnings(res && res.warnings);
        closeDialog();
        await afterGlobalEnhancementChange();
      } catch (err) {
        reset.disabled = false;
        toast((err && err.message) || '重置失败', 'error', 7000);
      }
    });
  }

  const GROUP_TYPE_OPTIONS = [
    { value: 'select', label: '手动选择代理 · select' },
    { value: 'url-test', label: '自动选择 · url-test' },
    { value: 'fallback', label: '故障转移 · fallback' },
    { value: 'load-balance', label: '负载均衡 · load-balance' },
    { value: 'relay', label: '链式代理 · relay' }
  ];
  const GROUP_STRATEGY_OPTIONS = [
    { value: '', label: '默认（不设置）' },
    { value: 'consistent-hashing', label: 'consistent-hashing（一致性哈希）' },
    { value: 'round-robin', label: 'round-robin（轮询）' },
    { value: 'sticky-sessions', label: 'sticky-sessions（会话保持）' }
  ];
  const EXCLUDE_TYPE_OPTIONS = ['direct', 'reject', 'reject-drop', 'compatible', 'pass', 'dns', 'socks5', 'http', 'shadowsocks', 'ss', 'ssr', 'vmess', 'vless', 'trojan', 'hysteria', 'hysteria2', 'tuic', 'wireguard', 'snell', 'ssh', 'anytls', 'mieru'].map(function (t) {
    return { value: t, label: t };
  });

  const MERGE_TEMPLATE = '# Profile Enhancement Merge Template for OpenClash\n# 合并规则：对象递归合并，数组与标量整体替换；保持默认模板不修改则不会写入任何覆写。\n\nprofile:\n  store-selected: true\n\ndns:\n  use-system-hosts: false';

  // 从已有规则中提取引用的策略名称，避免在代理策略下拉中罗列全部节点，同时保留已有策略可选项。
  function addRulePolicyNames(rules, addPolicy) {
    (rules || []).forEach(function (raw) {
      const rule = String(raw || '').trim();
      if (!rule) return;
      const parts = rule.split(',');
      const type = String(parts[0] || '').trim().toUpperCase();
      let policy = '';
      if (type === 'MATCH') policy = String(parts[1] || '').trim();
      else if (type === 'AND' || type === 'OR' || type === 'NOT') policy = String(parts[parts.length - 1] || '').trim();
      else policy = String(parts[2] || '').trim();
      if (!policy || /^(no-resolve|src|dport|sport)$/i.test(policy)) return;
      addPolicy(policy);
    });
  }

  const GLOBAL_RULE_TYPES = [
    { value: 'DOMAIN', label: '匹配完整域名 (DOMAIN)', ph: 'example.com' },
    { value: 'DOMAIN-SUFFIX', label: '匹配域名后缀 (DOMAIN-SUFFIX)', ph: 'example.com' },
    { value: 'DOMAIN-KEYWORD', label: '匹配域名关键字 (DOMAIN-KEYWORD)', ph: 'google' },
    { value: 'DOMAIN-WILDCARD', label: '匹配域名通配符 (DOMAIN-WILDCARD)', ph: '*.example.com' },
    { value: 'IP-CIDR', label: '匹配 IPv4 网段 (IP-CIDR)', ph: '192.168.0.0/16', noResolve: true },
    { value: 'IP-CIDR6', label: '匹配 IPv6 网段 (IP-CIDR6)', ph: '2001:db8::/32', noResolve: true },
    { value: 'GEOIP', label: '匹配 IP 归属地 (GEOIP)', ph: 'CN', noResolve: true },
    { value: 'GEOSITE', label: '匹配域名集合 (GEOSITE)', ph: 'cn' },
    { value: 'PROCESS-NAME', label: '匹配进程名 (PROCESS-NAME)', ph: 'chrome' },
    { value: 'DST-PORT', label: '匹配目标端口 (DST-PORT)', ph: '443' },
    { value: 'SRC-PORT', label: '匹配源端口 (SRC-PORT)', ph: '6881' },
    { value: 'NETWORK', label: '匹配网络类型 (NETWORK)', ph: 'tcp' },
    { value: 'RULE-SET', label: '匹配规则集 (RULE-SET)', ph: '规则集名称' },
    { value: 'MATCH', label: '匹配全部流量 (MATCH)', ph: '', matchAll: true }
  ];

  function globalRuleTypeInfo(val) {
    return GLOBAL_RULE_TYPES.find(function (t) { return t.value === val; }) || GLOBAL_RULE_TYPES[0];
  }

  async function openGlobalRulesModal() {
    let cur;
    try { cur = await fetchGlobalEnhancement(); } catch (err) { toast((err && err.message) || '读取全局规则失败', 'error'); return; }
    const draft = normalizeGlobalEnhancement(cur);
    const hadExisting = draft.rules_prepend.length + draft.rules_append.length + draft.rules_delete.length > 0;
    const policyList = [];
    const policySeen = {};
    const addPolicy = function (val, label) {
      val = String(val || '').trim();
      if (!val || policySeen[val]) return;
      policySeen[val] = true;
      policyList.push({ value: val, label: label || val });
    };
    addPolicy('DIRECT', '直接连接 (DIRECT)');
    addPolicy('REJECT', '拒绝连接 (REJECT)');
    addPolicy('REJECT-DROP', '丢弃 (REJECT-DROP)');
    addPolicy('PASS', '绕过 (PASS)');
    const activeName = (state.settings && state.settings.selected_profile) || '';
    if (activeName) {
      try {
        const baseData = await fetchEnhancementData(activeName);
        ((baseData.base && baseData.base.groups) || []).forEach(function (g) { addPolicy(g && g.name); });
        const activeEnh = normalizeEnhancement(baseData.enhancement);
        (activeEnh.groups_prepend || []).concat(activeEnh.groups_append || []).forEach(function (g) { addPolicy(g && g.name); });
        addRulePolicyNames(baseData.base && baseData.base.rules, addPolicy);
        addRulePolicyNames((activeEnh.rules_prepend || []).concat(activeEnh.rules_append || []), addPolicy);
      } catch (err) { /* 没有当前配置时仅使用内置策略 */ }
    }
    addRulePolicyNames((draft.rules_prepend || []).concat(draft.rules_append || [], draft.rules_delete || []), addPolicy);
    let position = 'prepend';
    let query = '';
    const renderList = function (dlg) {
      const rows = [];
      [['rules_prepend', '前置', 'prepend'], ['rules_append', '后置', 'append'], ['rules_delete', '排除', 'delete']].forEach(function (pair) {
        (draft[pair[0]] || []).forEach(function (r, idx) { rows.push({ list: pair[0], idx: idx, rule: String(r), source: pair[1], kind: pair[2] }); });
      });
      const q = query.trim().toLowerCase();
      const filtered = rows.filter(function (r) { return !q || (r.rule + ' ' + r.source).toLowerCase().indexOf(q) >= 0; });
      const list = $('#enh-list', dlg);
      if (!list) return;
      if (!filtered.length) {
        list.innerHTML = '<div class="enh-empty">还没有全局规则，使用上方表单添加前置、后置或排除规则</div>';
      } else {
        list.innerHTML = '<div class="table-wrap"><table class="rows enh-table"><thead><tr><th class="col-idx">#</th><th>规则</th><th>来源</th><th>操作</th></tr></thead><tbody>' +
          filtered.map(function (r, i) {
            return '<tr><td class="col-idx">' + (i + 1) + '</td><td class="mono enh-rule-text">' + esc(r.rule) + '</td><td class="cell-sub">' + esc(r.source) + '</td><td><button type="button" class="enh-link-btn danger" data-enh-act="remove-add" data-list="' + r.list + '" data-index="' + r.idx + '">移除</button></td></tr>';
          }).join('') + '</tbody></table></div>';
      }
      const count = $('#genh-count', dlg);
      if (count) count.textContent = '前置 ' + draft.rules_prepend.length + ' 条 · 后置 ' + draft.rules_append.length + ' 条 · 排除 ' + draft.rules_delete.length + ' 条';
    };
    openDialog({
      title: '全局规则',
      sub: '所有订阅与配置共用：前置规则插入到规则列表头部，后置规则追加到尾部，排除规则会从配置中移除同名规则。',
      xl: true,
      body:
        '<div class="enh-node-add enh-rule-add">' +
          '<div class="enh-rule-form-row">' +
            '<div class="enh-rule-col"><label id="enh-rule-type-label">规则类型</label>' +
              ocSelectHTML('enh-rule-type', 'DOMAIN', GLOBAL_RULE_TYPES.map(function (t) { return { value: t.value, label: t.label }; }), 'enh-rule-type-label') +
            '</div>' +
            '<div class="enh-rule-col"><label for="enh-rule-input">规则内容</label>' +
              '<input id="enh-rule-input" type="text" placeholder="example.com" autocomplete="off" spellcheck="false">' +
            '</div>' +
            '<div class="enh-rule-col"><label id="enh-rule-policy-label">代理策略</label>' +
              ocSelectHTML('enh-rule-policy', 'DIRECT', policyList, 'enh-rule-policy-label') +
            '</div>' +
            '<div class="enh-rule-col enh-rule-col-pos"><span class="enh-rule-label">添加位置</span>' +
              '<div class="btn-group" id="enh-rule-pos" role="group" aria-label="添加位置"><button type="button" data-pos="prepend">前置</button><button type="button" data-pos="append">后置</button><button type="button" data-pos="delete">排除</button></div>' +
            '</div>' +
            '<div class="enh-rule-col enh-rule-col-submit"><button type="button" class="btn primary" id="enh-rule-add-btn">添加规则</button></div>' +
          '</div>' +
          '<label class="inline-check enh-rule-noresolve" id="enh-rule-noresolve-wrap" hidden><input type="checkbox" class="check" id="enh-rule-no-resolve"> 附加 no-resolve</label>' +
          '<div class="enh-rule-error" id="enh-rule-error" role="alert"></div>' +
        '</div>' +
        '<div class="enh-toolbar"><input id="enh-search" class="filter-input" type="search" placeholder="搜索全局规则" aria-label="搜索全局规则" autocomplete="off"></div>' +
        '<div id="enh-list" class="enh-list"><div class="loading-row">正在读取全局规则…</div></div>' +
        globalEnhFootHTML('重置全局规则'),
      confirmText: '保存并应用',
      cancelText: '取消',
      busyText: '正在保存并应用…',
      onOpen: function (dlg) {
        const typeSel = initOcSelect(dlg, 'enh-rule-type', GLOBAL_RULE_TYPES.map(function (t) { return { value: t.value, label: t.label }; }), function () { syncType(); });
        const contentInput = $('#enh-rule-input', dlg);
        const policySel = initOcSelect(dlg, 'enh-rule-policy', policyList, null);
        const noResolveWrap = $('#enh-rule-noresolve-wrap', dlg);
        const noResolve = $('#enh-rule-no-resolve', dlg);
        const errEl = $('#enh-rule-error', dlg);
        const setError = function (msg) {
          if (errEl) errEl.textContent = msg || '';
          if (contentInput) {
            contentInput.classList.toggle('invalid', !!msg);
            if (msg) contentInput.setAttribute('aria-invalid', 'true'); else contentInput.removeAttribute('aria-invalid');
          }
        };
        const syncType = function () {
          const info = globalRuleTypeInfo(typeSel ? typeSel.getValue() : 'DOMAIN');
          if (contentInput) {
            contentInput.placeholder = info.matchAll ? '无需填写' : (info.ph || '请输入规则内容');
            contentInput.disabled = !!info.matchAll;
            if (info.matchAll) contentInput.value = '';
          }
          if (noResolveWrap) noResolveWrap.hidden = !info.noResolve;
          if (info.noResolve && noResolve && !noResolve.dataset.touched) noResolve.checked = true;
          setError('');
        };
        syncType();
        const posBtns = $$('#enh-rule-pos button', dlg);
        const setPos = function (val) { position = val; posBtns.forEach(function (b) { b.classList.toggle('on', b.dataset.pos === position); }); };
        setPos('prepend');
        posBtns.forEach(function (b) { b.addEventListener('click', function () { setPos(b.dataset.pos === 'append' ? 'append' : b.dataset.pos === 'delete' ? 'delete' : 'prepend'); }); });
        if (contentInput) contentInput.addEventListener('input', function () { if (contentInput.value.trim()) setError(''); });
        if (noResolve) noResolve.addEventListener('change', function () { noResolve.dataset.touched = '1'; });
        const search = $('#enh-search', dlg);
        if (search) search.addEventListener('input', function () { query = search.value || ''; renderList(dlg); });
        const doAdd = function () {
          const type = typeSel ? typeSel.getValue() : 'DOMAIN';
          const info = globalRuleTypeInfo(type);
          const content = info.matchAll ? '' : String(contentInput ? contentInput.value : '').trim();
          const policy = policySel ? policySel.getValue() : 'DIRECT';
          if (!info.matchAll && !content) {
            setError('请填写规则内容');
            if (contentInput) contentInput.focus();
            return;
          }
          if (!info.matchAll && contentInput) contentInput.value = content;
          if (/\s/.test(content)) {
            setError('规则内容不能包含空格');
            if (contentInput) contentInput.focus();
            return;
          }
          let rule;
          if (info.matchAll) {
            rule = 'MATCH,' + policy;
          } else {
            rule = type + ',' + content + ',' + policy;
            if (info.noResolve && noResolve && noResolve.checked) rule += ',no-resolve';
          }
          const key = position === 'append' ? 'rules_append' : position === 'delete' ? 'rules_delete' : 'rules_prepend';
          if ((draft[key] || []).indexOf(rule) >= 0) {
            toast('规则已存在：' + rule, 'info', 2600);
            return;
          }
          draft[key] = (draft[key] || []).concat([rule]);
          if (contentInput && !info.matchAll) contentInput.value = '';
          setError('');
          renderList(dlg);
          toast('已添加规则：' + rule, 'ok', 2600);
        };
        const addBtn = $('#enh-rule-add-btn', dlg);
        if (addBtn) addBtn.addEventListener('click', doAdd);
        if (contentInput) contentInput.addEventListener('keydown', function (ev) {
          if (ev.key === 'Enter') { ev.preventDefault(); doAdd(); }
        });
        const list = $('#enh-list', dlg);
        if (list) list.addEventListener('click', function (ev) {
          const btn = ev.target.closest('[data-enh-act]');
          if (!btn) return;
          if (btn.dataset.enhAct === 'remove-add') {
            const listKey = btn.dataset.list;
            const idx = Number(btn.dataset.index);
            if (Array.isArray(draft[listKey]) && idx >= 0) draft[listKey].splice(idx, 1);
          }
          renderList(dlg);
        });
        bindGlobalReset(dlg, 'rules', hadExisting, '全局规则');
        renderList(dlg);
        if (contentInput) contentInput.focus();
      },
      onConfirm: async function () {
        const payload = normalizeGlobalEnhancement(draft);
        await putGlobalEnhancement(payload, '已保存全局规则');
        return true;
      }
    });
  }

  async function openGlobalMergeModal() {
    let cur;
    try { cur = await fetchGlobalEnhancement(); } catch (err) { toast((err && err.message) || '读取全局扩展覆写配置失败', 'error'); return; }
    const draft = normalizeGlobalEnhancement(cur);
    const hadExisting = String(draft.merge_yaml || '').trim() !== '';
    const defaultMerge = MERGE_TEMPLATE;
    let editor = null;
    openDialog({
      title: '全局扩展覆写配置',
      sub: '应用到所有配置的 YAML 覆写；先递归合并，再执行全局扩展脚本与单配置增强。',
      xl: true,
      body:
        yamlToolbarHTML('应用到所有配置，先递归合并，数组和标量整体替换') +
        '<div id="monaco-host" class="monaco-host"><div class="loading-row">正在加载 Monaco 编辑器…</div></div>' +
        globalEnhFootHTML('重置全局覆写'),
      confirmText: '保存并应用',
      cancelText: '取消',
      busyText: '正在保存并应用…',
      onOpen: async function (dlg) {
        const confirm = $('#dialog-confirm', dlg);
        if (confirm) confirm.disabled = true;
        bindGlobalReset(dlg, 'merge_yaml', hadExisting, '全局扩展覆写');
        bindYamlFormatButton(dlg, 'merge-format', function () { return editor; });
        try {
          const monaco = await loadMonacoEditor();
          if (!dlg.open) return;
          const host = $('#monaco-host', dlg);
          if (!host) return;
          host.innerHTML = '';
          editor = createMonaco(monaco, host, draft.merge_yaml || defaultMerge, 'yaml');
          state.modalEditor = editor;
          attachYamlValidation(monaco, editor, dlg, 'monaco-status', 'merge');
          if (confirm) confirm.disabled = false;
        } catch (err) {
          const host = $('#monaco-host', dlg);
          if (host) host.innerHTML = '<div class="ip-error">编辑器加载失败：' + esc((err && err.message) || String(err)) + '</div>';
          toast('Monaco 编辑器加载失败', 'error', 8000);
        }
      },
      onConfirm: async function () {
        if (!editor) throw new Error('编辑器尚未就绪，请稍候');
        draft.merge_yaml = editor.getValue().trim();
        if (draft.merge_yaml === '{}' || draft.merge_yaml === '' || draft.merge_yaml === defaultMerge.trim()) draft.merge_yaml = '';
        await putGlobalEnhancement(normalizeGlobalEnhancement(draft), '已保存全局扩展覆写配置');
        return true;
      }
    });
  }

  async function openGlobalScriptModal() {
    let cur;
    try { cur = await fetchGlobalEnhancement(); } catch (err) { toast((err && err.message) || '读取全局扩展脚本失败', 'error'); return; }
    const draft = normalizeGlobalEnhancement(cur);
    const hadExisting = String(draft.script || '').trim() !== '';
    const defaultScript = '/**\n * main 接收全局覆写后的配置与配置名称，必须返回配置对象\n * @param {Record<string, any>} config 全局覆写后的配置对象\n * @param {string} profileName 当前订阅 / 配置名称\n * @returns {Record<string, any>}\n */\nfunction main(config, profileName) {\n  return config;\n}';
    let editor = null;
    openDialog({
      title: '全局扩展脚本',
      sub: '在全局扩展覆写之后、单配置增强之前执行；定义 main(config, profileName) 返回配置对象，执行超时 3 秒。',
      xl: true,
      body:
        scriptToolbarHTML() +
        '<div id="monaco-host" class="monaco-host"><div class="loading-row">正在加载 Monaco 编辑器…</div></div>' +
        globalEnhFootHTML('重置全局脚本'),
      confirmText: '保存并应用',
      cancelText: '取消',
      busyText: '正在保存并应用…',
      onOpen: async function (dlg) {
        const confirm = $('#dialog-confirm', dlg);
        if (confirm) confirm.disabled = true;
        bindGlobalReset(dlg, 'script', hadExisting, '全局扩展脚本');
        bindJsFormatButton(dlg, 'script-format', function () { return editor; });
        try {
          const monaco = await loadMonacoEditor();
          if (!dlg.open) return;
          const host = $('#monaco-host', dlg);
          if (!host) return;
          host.innerHTML = '';
          editor = createMonaco(monaco, host, draft.script || defaultScript, 'javascript');
          state.modalEditor = editor;
          attachMonacoDiagnostics(monaco, editor, dlg, 'monaco-status');
          if (confirm) confirm.disabled = false;
        } catch (err) {
          const host = $('#monaco-host', dlg);
          if (host) host.innerHTML = '<div class="ip-error">编辑器加载失败：' + esc((err && err.message) || String(err)) + '</div>';
          toast('Monaco 编辑器加载失败', 'error', 7000);
        }
      },
      onConfirm: async function () {
        if (!editor) throw new Error('编辑器尚未就绪，请稍候');
        draft.script = editor.getValue().trim();
        if (draft.script === defaultScript.trim()) draft.script = '';
        await putGlobalEnhancement(normalizeGlobalEnhancement(draft), '已保存全局扩展脚本');
        return true;
      }
    });
  }

  function profileNameFromEl(el) {
    if (!el) return '';
    if (el.dataset.profile) return el.dataset.profile;
    if (el.dataset.name) return el.dataset.name;
    if (el.dataset.id) {
      const sub = subFind(el.dataset.id);
      if (sub) return sub.profile;
    }
    return '';
  }

  const SUB_LOCAL_TEMPLATE = '# OpenClash 本地配置\n# 在此添加代理节点、策略组与规则，或粘贴完整配置。\nmixed-port: 7890\nmode: rule\nlog-level: info\n\nproxies: []\nproxy-groups: []\nrules:\n  - MATCH,DIRECT\n';

  function localProfileFileName(name) {
    let s = String(name || '').trim().replace(/\.[^.]+$/, '');
    s = s.replace(/[\\/:*?"<>|\u0000-\u001f]+/g, ' ').trim().replace(/[\s.()]+/g, '-').replace(/^-+|-+$/g, '');
    if (!s) s = 'local-config';
    if (s.length > 60) s = s.slice(0, 60);
    return s + '.yaml';
  }

  function openSubscriptionDialog(sub) {
    const editing = !!sub;
    const s = sub || { name: '', url: '', profile: '', user_agent: '', interval_hours: 24 };
    const intervalValue = String(s.interval_hours == null ? 24 : s.interval_hours);
    const intervalOptions = [0, 6, 12, 24, 48, 72].map(function (h) {
      return { value: String(h), label: h === 0 ? '仅手动更新' : '每 ' + h + ' 小时' };
    });
    if (editing && ![0, 6, 12, 24, 48, 72].includes(Number(s.interval_hours))) {
      // 保留自定义间隔（例如通过旧版本或手工编辑写入的值）
      intervalOptions.push({ value: intervalValue, label: '每 ' + s.interval_hours + ' 小时' });
    }
    let intervalSel = null;
    const remoteFields =
      '<div id="sub-remote-fields">' +
        '<div class="field"><label for="sub-name">名称</label><input id="sub-name" type="text" value="' + esc(s.name) + '" placeholder="例如：机场订阅" autocomplete="off"></div>' +
        '<div class="field"><label for="sub-url">订阅链接</label><input id="sub-url" type="url" value="' + esc(s.url) + '" placeholder="https://example.com/subscribe?token=…" autocomplete="off" spellcheck="false"></div>' +
        '<div class="field-row">' +
          '<div class="field"><label for="sub-profile">保存为配置</label><input id="sub-profile" type="text" value="' + esc(s.profile) + '" placeholder="留空自动生成" autocomplete="off" spellcheck="false"><span class="hint">配置文件目录中的 YAML 文件名。</span></div>' +
          '<div class="field"><label id="sub-interval-label">自动更新</label>' + ocSelectHTML('sub-interval', intervalValue, intervalOptions, 'sub-interval-label') + '</div>' +
        '</div>' +
        '<div class="field"><label for="sub-ua">User-Agent（可选）</label><input id="sub-ua" type="text" value="' + esc(s.user_agent || '') + '" placeholder="留空使用默认：clash-verge/v2.2.3" autocomplete="off" spellcheck="false" list="sub-ua-presets">' +
          '<datalist id="sub-ua-presets"><option value="clash-verge/v2.2.3"></option><option value="mihomo/1.19.36"></option><option value="ClashforWindows/0.20.39"></option><option value="clash.meta"></option></datalist>' +
          '<span class="hint">部分订阅源会限制 User-Agent（例如拒绝 clash.meta 并返回 403），可按订阅源要求切换；留空使用默认值。</span></div>' +
      '</div>';
    const localFields = editing ? '' :
      '<div id="sub-local-fields" hidden>' +
        '<div class="field"><label for="sub-local-name">配置名称</label><input id="sub-local-name" type="text" placeholder="例如：家庭本地配置" autocomplete="off"></div>' +
        '<div class="field"><label for="sub-local-profile">保存为配置</label><input id="sub-local-profile" type="text" placeholder="留空自动生成，如 local-config.yaml" autocomplete="off" spellcheck="false"><span class="hint">本地模式不下载远程链接，直接在配置文件目录创建一份可编辑的本地 YAML 配置。</span></div>' +
        '<div class="field"><label for="sub-local-content">初始内容</label><textarea id="sub-local-content" class="code-editor" style="min-height:190px" spellcheck="false" autocapitalize="off" autocomplete="off"></textarea></div>' +
      '</div>';
    const modeField = editing ? '' :
      '<div class="field"><label>添加方式</label>' +
        '<div class="btn-group" id="sub-mode-group" role="group" aria-label="添加方式">' +
          '<button type="button" class="on" data-sub-mode="remote">远程订阅</button>' +
          '<button type="button" data-sub-mode="local">本地模式</button>' +
        '</div>' +
        '<span class="hint">远程订阅按间隔自动更新；本地模式创建仅保存在本机的配置文件，适合手动编辑或导入的配置。</span>' +
      '</div>';

    openDialog({
      title: editing ? '编辑订阅' : '添加订阅',
      sub: editing ? '修改后如需立即拉取新内容，请保存后点击“立即更新”。' : '远程订阅保存后会立即尝试下载一次；本地模式会直接在下方配置文件列表中创建一份可编辑的 YAML 配置。',
      body: modeField + remoteFields + localFields,
      confirmText: editing ? '保存' : '添加并下载',
      busyText: editing ? '保存中…' : '正在下载订阅…',
      onOpen: function (dlg) {
        intervalSel = initOcSelect(dlg, 'sub-interval', intervalOptions, null);
        if (!editing) {
          const localContent = $('#sub-local-content', dlg);
          if (localContent) localContent.value = SUB_LOCAL_TEMPLATE;
          const modeButtons = $$('#sub-mode-group [data-sub-mode]', dlg);
          const setMode = function (mode) {
            modeButtons.forEach(function (b) { b.classList.toggle('on', b.dataset.subMode === mode); });
            const rf = $('#sub-remote-fields', dlg);
            const lf = $('#sub-local-fields', dlg);
            if (rf) rf.hidden = mode === 'local';
            if (lf) lf.hidden = mode !== 'local';
            const confirm = $('#dialog-confirm', dlg);
            if (confirm) confirm.textContent = mode === 'local' ? '创建本地配置' : '添加并下载';
            if (dialogState) dialogState.busyText = mode === 'local' ? '正在创建…' : '正在下载订阅…';
            const nameInput = mode === 'local' ? $('#sub-local-name', dlg) : $('#sub-name', dlg);
            if (nameInput) nameInput.focus();
          };
          modeButtons.forEach(function (b) {
            b.addEventListener('click', function () { setMode(b.dataset.subMode === 'local' ? 'local' : 'remote'); });
          });
        }
        const focusEl = $('#sub-name', dlg) || $('#sub-local-name', dlg);
        if (focusEl) focusEl.focus();
      },
      onConfirm: async function () {
        const activeMode = $('#sub-mode-group [data-sub-mode].on');
        const isLocal = !editing && activeMode && activeMode.dataset.subMode === 'local';
        if (isLocal) {
          const name = $('#sub-local-name').value.trim();
          let profile = $('#sub-local-profile').value.trim();
          const content = $('#sub-local-content').value;
          if (!name) throw new Error('请填写配置名称');
          if (!profile) profile = localProfileFileName(name);
          const created = await api('/api/profiles', { method: 'POST', body: { name: profile, content: content || SUB_LOCAL_TEMPLATE } });
          toast('已创建本地配置 ' + profile, 'ok');
          showWarnings(created && created.warnings);
          await afterSubscriptionChange();
          return true;
        }
        const payload = {
          name: $('#sub-name').value.trim(),
          url: $('#sub-url').value.trim(),
          profile: $('#sub-profile').value.trim(),
          interval_hours: Number(intervalSel ? intervalSel.getValue() : intervalValue),
          user_agent: $('#sub-ua').value.trim()
        };
        if (!payload.url) throw new Error('请填写订阅链接');
        if (editing) {
          await api('/api/subscriptions/' + encodeURIComponent(sub.id), { method: 'PUT', body: payload });
          toast('订阅已保存', 'ok');
        } else {
          const res = await api('/api/subscriptions', { method: 'POST', body: payload });
          const created = (res && res.subscription) || {};
          if (created.last_error) toast('订阅已添加，但首次下载失败：' + created.last_error, 'warn', 10000);
          else toast('订阅已添加并完成首次下载', 'ok');
        }
        await afterSubscriptionChange();
        return true;
      }
    });
  }

  function openDeleteSubscriptionDialog(sub) {
    confirmDialog({
      title: '删除订阅',
      message: '确定删除订阅 <strong>' + esc(sub.name) + '</strong> 吗？订阅记录将被移除，之后不再自动更新。' +
        '<label class="check-row" style="margin-top:12px"><input type="checkbox" class="check" id="sub-del-profile"><span>同时删除对应的配置文件 <code>' + esc(sub.profile) + '</code>（如果它没有被其他订阅使用）</span></label>',
      confirmText: '删除',
      danger: true,
      busyText: '删除中…',
      onConfirm: async function () {
        const delProfile = $('#sub-del-profile') && $('#sub-del-profile').checked;
        const res = await api('/api/subscriptions/' + encodeURIComponent(sub.id) + '?delete_profile=' + (delProfile ? '1' : '0'), { method: 'DELETE' });
        toast('已删除订阅 ' + sub.name, 'ok');
        showWarnings(res && res.warnings);
        await afterSubscriptionChange();
        return true;
      }
    });
  }

  async function afterSubscriptionChange() {
    state.subMoreOpen = null;
    await Promise.all([
      loadSubscriptions().catch(function () {}),
      refreshStatus(true).catch(function () {}),
      loadProfiles().catch(function () {})
    ]);
    updateChrome();
    if (route.page === 'subscriptions') renderSubscriptions();
  }

  async function updateSubscriptionNow(id) {
    if (state.busy['sub:' + id]) return;
    state.busy['sub:' + id] = true;
    if (route.page === 'subscriptions') renderSubscriptions();
    try {
      const res = await api('/api/subscriptions/' + encodeURIComponent(id) + '/update', { method: 'POST' });
      if (res && res.ok) {
        const status = res.subscription && res.subscription.last_status;
        toast(status === 'not_modified' ? '订阅内容已是最新' : '订阅已更新', 'ok');
        showWarnings(res.warnings);
      } else {
        toast((res && res.error) || '更新订阅失败', 'error', 8000);
      }
    } catch (err) {
      toast((err && err.message) || '更新订阅失败', 'error', 8000);
    } finally {
      delete state.busy['sub:' + id];
      await afterSubscriptionChange();
    }
  }

  // ---------- 面板（自研：模式切换 / 代理组与节点测速 / 规则 / 连接 / 实时流量） ----------

  const PANEL_TEST_DEFAULT = 'https://www.gstatic.com/generate_204';
  const PANEL_TEST_OPTIONS = [
    { url: 'https://www.gstatic.com/generate_204', label: 'gstatic（默认）' },
    { url: 'https://cp.cloudflare.com/generate_204', label: 'Cloudflare' },
    { url: 'http://connect.rom.miui.com/generate_204', label: '小米（国内 204）' },
    { url: 'https://www.baidu.com', label: '百度' }
  ];
  const PANEL_MODE_OPTIONS = [
    { id: 'rule', label: '规则' },
    { id: 'global', label: '全局' },
    { id: 'direct', label: '直连' }
  ];
  const PANEL_GROUP_LABELS = { selector: '手动选择', urltest: '自动选择', fallback: '故障转移', loadbalance: '负载均衡', relay: '链式代理', smart: '智能选择' };
  const PANEL_NODE_LABELS = { direct: '直连', reject: '拒绝', rejectdrop: '丢弃', compatible: '兼容', pass: '绕过', dns: 'DNS', selector: '手动选择', urltest: '自动选择', fallback: '故障转移', loadbalance: '负载均衡', relay: '链式代理', smart: '智能选择' };

  function panelTestURL() {
    const p = state.panel;
    if (!p.testURL) {
      let saved = '';
      try { saved = localStorage.getItem('openclash.panel.testURL') || ''; } catch (e) { saved = ''; }
      p.testURL = saved || PANEL_TEST_DEFAULT;
    }
    return p.testURL;
  }

  function setPanelTestURL(url) {
    state.panel.testURL = url;
    try { localStorage.setItem('openclash.panel.testURL', url); } catch (e) { /* 忽略存储失败 */ }
  }

  function panelBusy() {
    return Object.keys(state.busy).some(function (k) { return k.indexOf('panel-') === 0; });
  }

  function panelWSURL(path) {
    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    return proto + '//' + location.host + BASE + '/clash/' + path;
  }

  // ---------- 面板数据 ----------

  async function loadProxiesData() {
    const p = await api('/clash/proxies');
    let providers = {};
    try {
      const pr = await api('/clash/providers/proxies');
      if (pr && pr.providers) providers = pr.providers;
    } catch (e) { /* 代理提供者接口不可用时忽略 */ }
    const map = {};
    Object.keys(providers).forEach(function (k) {
      const pv = providers[k];
      ((pv && pv.proxies) || []).forEach(function (item) { if (item && item.name) map[item.name] = item; });
    });
    const proxies = (p && p.proxies) || {};
    Object.keys(proxies).forEach(function (k) { const item = proxies[k]; if (item && item.name) map[item.name] = item; });
    state.panel.proxyMap = map;
    state.panel.proxiesLoaded = true;
  }

  async function loadRulesData() {
    const data = await api('/clash/rules');
    state.panel.rules = (data && data.rules) || [];
    state.panel.rulesLoaded = true;
    let providers = [];
    try {
      const pr = await api('/clash/providers/rules');
      if (pr && pr.providers) providers = Object.keys(pr.providers).map(function (k) { return pr.providers[k]; });
    } catch (e) { /* 规则提供者接口不可用时忽略 */ }
    state.panel.ruleProviders = providers;
    await loadImportedRuleSets();
  }

  async function loadImportedRuleSets() {
    const active = (state.settings && state.settings.selected_profile) || (state.status && state.status.settings && state.status.settings.selected_profile) || '';
    let sets = [];
    if (active) {
      try {
        const data = await fetchEnhancementData(active);
        sets = normalizeEnhancement(data && data.enhancement).rule_sets || [];
      } catch (e) { /* 没有当前配置或增强读取失败时视为空 */ }
    }
    state.panel.importedRuleSets = sets;
    state.panel.importedRuleSetsProfile = active;
  }

  async function loadConnectionsData() {
    const data = await api('/clash/connections');
    state.panel.connections = data || { connections: [], downloadTotal: 0, uploadTotal: 0 };
    state.panel.connectionsLoaded = true;
    updatePanelLiveDOM();
  }

  async function refreshPanelTab(tab, silent) {
    try {
      if (tab === 'proxies') await loadProxiesData();
      else if (tab === 'rules') {
        // 规则页需要代理组数据来解析每条规则的实际出口节点
        const res = await Promise.allSettled([loadRulesData(), loadProxiesData()]);
        if (res[0].status === 'rejected') throw res[0].reason;
      } else await loadConnectionsData();
      state.panel.error = '';
    } catch (err) {
      if (!silent) state.panel.error = (err && err.message) || '读取数据失败';
    }
    if (route.page === 'panel' && (route.tab || 'proxies') === tab) renderPanelBody();
  }

  // ---------- 面板实时数据（WebSocket） ----------

  function startPanelLive() {
    const live = state.panel.live;
    if (!live.wsTraffic) {
      try {
        const ws = new WebSocket(panelWSURL('traffic'));
        live.wsTraffic = ws;
        ws.onmessage = function (ev) {
          let d;
          try { d = JSON.parse(ev.data); } catch (e) { return; }
          live.up = Number(d.up) || 0;
          live.down = Number(d.down) || 0;
          live.samples.push({ up: live.up, down: live.down, t: Date.now() });
          while (live.samples.length > live.maxSamples) live.samples.shift();
          updatePanelLiveDOM();
        };
        ws.onclose = function () {
          if (live.wsTraffic === ws) live.wsTraffic = null;
          if (route.page === 'panel' && state.status && state.status.core.running) {
            live.trafficRetry = setTimeout(function () { if (route.page === 'panel') startPanelLive(); }, 3000);
          }
        };
        ws.onerror = function () { try { ws.close(); } catch (e) { /* 忽略 */ } };
      } catch (e) { live.wsTraffic = null; }
    }
    if (!live.wsMemory) {
      try {
        const ws = new WebSocket(panelWSURL('memory'));
        live.wsMemory = ws;
        ws.onmessage = function (ev) {
          let d;
          try { d = JSON.parse(ev.data); } catch (e) { return; }
          live.mem = Number(d.inuse) || 0;
          updatePanelLiveDOM();
        };
        ws.onclose = function () {
          if (live.wsMemory === ws) live.wsMemory = null;
          if (route.page === 'panel' && state.status && state.status.core.running) {
            live.memRetry = setTimeout(function () { if (route.page === 'panel') startPanelLive(); }, 3000);
          }
        };
        ws.onerror = function () { try { ws.close(); } catch (e) { /* 忽略 */ } };
      } catch (e) { live.wsMemory = null; }
    }
  }

  function stopPanelTimers() {
    if (state.panel.timer) { clearInterval(state.panel.timer); state.panel.timer = null; }
  }

  function stopPanelLive() {
    const live = state.panel.live;
    if (live.trafficRetry) { clearTimeout(live.trafficRetry); live.trafficRetry = null; }
    if (live.memRetry) { clearTimeout(live.memRetry); live.memRetry = null; }
    if (live.wsTraffic) { const ws = live.wsTraffic; live.wsTraffic = null; ws.onclose = null; ws.onmessage = null; ws.onerror = null; try { ws.close(); } catch (e) { /* 忽略 */ } }
    if (live.wsMemory) { const ws = live.wsMemory; live.wsMemory = null; ws.onclose = null; ws.onmessage = null; ws.onerror = null; try { ws.close(); } catch (e) { /* 忽略 */ } }
    stopPanelTimers();
  }

  function startPanelTimers() {
    stopPanelTimers();
    let tick = 0;
    state.panel.timer = setInterval(function () {
      if (route.page !== 'panel' || document.hidden) return;
      if (!state.status || !state.status.core.running) return;
      if (panelBusy()) return;
      tick++;
      const tab = route.tab || 'proxies';
      const run = async function () {
        try {
          if (tab === 'connections') {
            if (state.panel.connPaused) {
              if (tick % 4 === 0) await loadConnectionsData();
              return;
            }
            await loadConnectionsData();
            if (route.page === 'panel' && (route.tab || 'proxies') === 'connections') renderPanelBody();
          } else if (tab === 'proxies') {
            if (tick % 2 === 0) {
              await loadProxiesData();
              await loadConnectionsData();
              if (route.page === 'panel' && (route.tab || 'proxies') === 'proxies') renderPanelBody();
            }
          } else if (tick % 3 === 0) {
            await loadConnectionsData();
          }
        } catch (e) { /* 自动刷新失败保持现有界面，等待下次重试 */ }
      };
      run();
    }, 3000);
  }

  function fmtElapsed(ms) {
    if (!Number.isFinite(ms) || ms < 0) return '—';
    let sec = Math.floor(ms / 1000);
    if (sec < 60) return sec + ' 秒';
    const m = Math.floor(sec / 60); sec -= m * 60;
    if (m < 60) return m + ' 分 ' + sec + ' 秒';
    const h = Math.floor(m / 60); const mm = m % 60;
    if (h < 24) return h + ' 小时 ' + mm + ' 分';
    return Math.floor(h / 24) + ' 天 ' + (h % 24) + ' 小时';
  }

  function connAgeText(iso, now) {
    const start = new Date(iso || 0).getTime();
    if (!Number.isFinite(start)) return '—';
    const sec = Math.max(0, Math.floor((now - start) / 1000));
    if (sec < 10) return '几秒前';
    if (sec < 60) return sec + ' 秒前';
    const m = Math.floor(sec / 60);
    if (m < 60) return m + ' 分钟前';
    const h = Math.floor(m / 60);
    if (h < 24) return h + ' 小时前';
    return Math.floor(h / 24) + ' 天前';
  }

  function updatePanelLiveDOM() {
    const live = state.panel.live;
    const setText = function (id, text) { const el = $('#' + id); if (el) el.textContent = text; };
    setText('panel-rate-down', fmtBytes(live.down) + '/s');
    setText('panel-rate-up', fmtBytes(live.up) + '/s');
    setText('panel-mem', live.mem > 0 ? fmtBytes(live.mem) : '—');
    const conn = state.panel.connections;
    const connCount = conn && Array.isArray(conn.connections) ? conn.connections.length : null;
    setText('panel-conn-count', connCount === null ? '活动连接 —' : '活动连接 ' + connCount);
    setText('panel-total-down', conn ? '↓ ' + fmtBytes(Number(conn.downloadTotal) || 0) : '—');
    setText('panel-total-up', conn ? '↑ ' + fmtBytes(Number(conn.uploadTotal) || 0) : '—');

    const downEl = $('#panel-spark-down');
    const upEl = $('#panel-spark-up');
    if (downEl && upEl) {
      const samples = live.samples || [];
      const maxN = live.maxSamples || 60;
      let maxVal = 1024;
      samples.forEach(function (s) { if (s.down > maxVal) maxVal = s.down; if (s.up > maxVal) maxVal = s.up; });
      const offset = maxN - samples.length;
      const points = function (key) {
        return samples.map(function (s, i) {
          const x = ((offset + i) / (maxN - 1)) * 120;
          const y = 35 - Math.min(1, s[key] / maxVal) * 32;
          return x.toFixed(2) + ',' + y.toFixed(2);
        }).join(' ');
      };
      downEl.setAttribute('points', points('down'));
      upEl.setAttribute('points', points('up'));
    }
  }

  // ---------- 面板渲染 ----------

  // 订阅信息节点（“剩余流量 / 到期时间 / 官网”等）不是真实代理出口，用于提示用户
  const PANEL_INFO_NODE_RE = /剩余流量|已用流量|流量|到期|过期|套餐|官网|网址|客服|重置|expire|reset|traffic/i;

  function panelIsInfoNode(name) {
    return !!name && PANEL_INFO_NODE_RE.test(String(name));
  }

  // 解析嵌套代理组的实际出口链路：从给定名称开始沿每层的 now 一直走到最终节点（防止循环）
  function resolveChainInMap(name, map) {
    const groups = map || {};
    const chain = [];
    const seen = {};
    let cur = name;
    let guard = 0;
    while (cur && guard < 12) {
      if (seen[cur]) break;
      seen[cur] = true;
      chain.push(cur);
      const item = groups[cur];
      if (!item || !Array.isArray(item.all)) break;
      const next = item.now;
      if (!next || next === cur) break;
      cur = next;
      guard++;
    }
    return chain;
  }

  function panelResolveChain(name) {
    return resolveChainInMap(name, state.panel.proxyMap || {});
  }

  function panelChainHTML(chain, withDelay) {
    if (!chain || !chain.length) return '<span class="cell-sub">—</span>';
    return chain.map(function (name, i) {
      const last = i === chain.length - 1;
      const cls = 'egress-chip' + (last ? ' final' : '') + (panelIsInfoNode(name) ? ' info' : '');
      let html = '<span class="' + cls + '" title="' + esc(name) + '">' + esc(name) + '</span>';
      if (!last) html += '<span class="egress-arrow" aria-hidden="true">→</span>';
      if (last && withDelay) html += ' ' + panelDelayHTML(name);
      if (last && panelIsInfoNode(name)) html += ' <span class="badge warn">疑似信息节点</span>';
      return html;
    }).join('');
  }

  // 更新“当前出口”摘要：规则模式下取 MATCH 规则的出站策略，全局模式取 GLOBAL 组，再沿嵌套组解析到实际节点
  function updatePanelEgress() {
    const chainEl = $('#panel-egress-chain');
    if (!chainEl) return;
    const st = state.status;
    if (!st || !st.core.running) return;
    const mode = (st.settings && st.settings.mode) || 'rule';
    const modeEl = $('#panel-egress-mode');
    if (modeEl) modeEl.textContent = mode === 'global' ? '全局模式' : mode === 'direct' ? '直连模式' : '规则模式';
    let chain = [];
    if (mode === 'direct') {
      chain = ['DIRECT'];
    } else if (mode === 'global') {
      chain = panelResolveChain('GLOBAL');
      if (!chain.length) chain = ['GLOBAL'];
    } else {
      if (!state.panel.rulesLoaded) {
        chainEl.innerHTML = '<span class="cell-sub">正在读取规则出口…</span>';
        return;
      }
      const rules = state.panel.rules || [];
      let target = '';
      for (let i = rules.length - 1; i >= 0; i--) {
        if (String(rules[i].type || '').toLowerCase() === 'match') { target = rules[i].proxy || ''; break; }
      }
      if (!target) { chainEl.innerHTML = '<span class="cell-sub">未找到 MATCH 规则</span>'; return; }
      chain = panelResolveChain(target);
      if (!chain.length) chain = [target];
    }
    chainEl.innerHTML = panelChainHTML(chain, true);
  }

  function panelLatency(name) {
    const p = state.panel;
    if (Object.prototype.hasOwnProperty.call(p.latency, name)) {
      const v = p.latency[name];
      return (v === null || v === undefined) ? null : Number(v);
    }
    const item = p.proxyMap && p.proxyMap[name];
    if (item && Array.isArray(item.history) && item.history.length) {
      const last = item.history[item.history.length - 1];
      if (last && last.delay !== undefined) return Number(last.delay) || 0;
    }
    return null;
  }

  function panelDelayHTML(name) {
    const item = state.panel.proxyMap && state.panel.proxyMap[name];
    const t = item && String(item.type || '').toLowerCase();
    if (t === 'reject' || t === 'rejectdrop' || t === 'pass' || t === 'dns') {
      return '<span class="pc-delay none">—</span>';
    }
    const ms = panelLatency(name);
    if (ms === null) return '<span class="pc-delay none">未测速</span>';
    if (!ms || ms <= 0) return '<span class="pc-delay bad">超时</span>';
    const cls = ms < 200 ? 'ok' : ms < 500 ? 'mid' : 'bad';
    return '<span class="pc-delay ' + cls + '">' + Math.round(ms) + ' ms</span>';
  }

  function matchTargetFromRules(rules) {
    const list = rules || [];
    for (let i = list.length - 1; i >= 0; i--) {
      if (String(list[i].type || '').toLowerCase() === 'match') return list[i].proxy || '';
    }
    return '';
  }

  function panelMatchTarget() {
    return matchTargetFromRules(state.panel.rules || []);
  }

  // 按当前代理模式决定代理组的展示优先级：
  //   全局模式：GLOBAL 置顶并标注
  //   规则模式：MATCH 规则链路（含嵌套组）优先，其次其他规则引用的代理组，GLOBAL 置底，其余按名称排序
  //   直连模式：不涉及代理组，仅按名称排序
  function panelSortGroups(groups) {
    const mode = (state.status && state.status.settings && state.status.settings.mode) || 'rule';
    const cmp = function (a, b) { return String(a).localeCompare(String(b), 'zh-Hans-CN'); };
    const list = groups.slice();
    if (mode === 'global') {
      list.sort(function (a, b) {
        if (a === 'GLOBAL' && b !== 'GLOBAL') return -1;
        if (b === 'GLOBAL' && a !== 'GLOBAL') return 1;
        return cmp(a, b);
      });
      return list;
    }
    if (mode !== 'rule') return list.sort(cmp);
    const map = state.panel.proxyMap || {};
    const priority = [];
    const push = function (n) {
      if (n && map[n] && Array.isArray(map[n].all) && priority.indexOf(n) < 0) priority.push(n);
    };
    const matchTarget = panelMatchTarget();
    if (matchTarget) panelResolveChain(matchTarget).forEach(push);
    (state.panel.rules || []).forEach(function (r) {
      if (r.proxy && map[r.proxy] && Array.isArray(map[r.proxy].all)) push(r.proxy);
    });
    const rank = function (n) {
      const i = priority.indexOf(n);
      if (i >= 0) return i;
      if (n === 'GLOBAL') return 100000;
      return 50000;
    };
    list.sort(function (a, b) {
      const ra = rank(a), rb = rank(b);
      if (ra !== rb) return ra - rb;
      return cmp(a, b);
    });
    return list;
  }

  function panelMemberSortRank(name, map) {
    const item = map[name];
    const t = item && String(item.type || '').toLowerCase();
    if (t === 'reject' || t === 'rejectdrop' || t === 'pass' || t === 'dns') return 3000000;
    const ms = panelLatency(name);
    if (ms === null || ms === undefined) return 2000000;
    if (!ms || ms <= 0) return 1000000;
    return ms;
  }

  function panelSortedMembers(gname, members, map) {
    const mode = (state.panel.sort && state.panel.sort[gname]) || 'default';
    const list = members.slice();
    const byName = function (a, b) { return String(a).localeCompare(String(b), 'zh-Hans-CN'); };
    if (mode === 'name') {
      list.sort(byName);
    } else if (mode === 'delay') {
      list.sort(function (a, b) {
        const ra = panelMemberSortRank(a, map);
        const rb = panelMemberSortRank(b, map);
        if (ra !== rb) return ra - rb;
        return byName(a, b);
      });
    }
    return list;
  }

  let panelStickyObserver = null;

  function syncPanelStickyOffset() {
    const el = document.getElementById('panel-top-sticky');
    const h = el ? Math.ceil(el.getBoundingClientRect().height) : 0;
    document.documentElement.style.setProperty('--panel-top-h', h + 'px');
  }

  function observePanelStickyTop() {
    const el = document.getElementById('panel-top-sticky');
    if (panelStickyObserver) {
      try { panelStickyObserver.disconnect(); } catch (e) { /* 忽略 */ }
      panelStickyObserver = null;
    }
    if (el && typeof ResizeObserver === 'function') {
      panelStickyObserver = new ResizeObserver(function () { syncPanelStickyOffset(); });
      panelStickyObserver.observe(el);
    }
    syncPanelStickyOffset();
  }

  function renderProxyGroups() {
    const p = state.panel;
    if (!p.proxiesLoaded) return '<div class="loading-row">正在读取代理组…</div>';
    const map = p.proxyMap || {};
    const groups = Object.keys(map).filter(function (n) { return Array.isArray(map[n].all); });
    if (!groups.length) {
      return '<div class="empty"><div class="empty-mark">' + icon('panel') + '</div><p class="empty-title">当前配置没有代理组</p><p>请在配置文件中定义 proxy-groups 后重新启动内核。</p></div>';
    }
    const mode = (state.status && state.status.settings && state.status.settings.mode) || 'rule';
    const matchTarget = panelMatchTarget();
    const ordered = panelSortGroups(groups);
    const sections = ordered.map(function (gname) {
      const g = map[gname];
      const typeKey = String(g.type || '').toLowerCase();
      const selectable = typeKey === 'selector';
      let prioBadge = '';
      if (mode === 'rule' && matchTarget && gname === matchTarget) {
        prioBadge = '<span class="badge accent" title="MATCH 规则指向的代理组">MATCH 出站</span>';
      } else if (mode === 'global' && gname === 'GLOBAL') {
        prioBadge = '<span class="badge accent" title="全局模式下所有流量都经由此组">全局模式使用</span>';
      }
      const testing = !!state.busy['panel-test-group:' + gname];
      const members = Array.isArray(g.all) ? g.all : [];
      const sortedMembers = panelSortedMembers(gname, members, map);
      const now = g.now || '';
      const groupChain = panelResolveChain(gname);
      const exitNode = groupChain.length ? groupChain[groupChain.length - 1] : now;
      const cards = sortedMembers.map(function (mname) {
        const item = map[mname] || { name: mname };
        const isNow = mname === now;
        const nodeType = String(item.type || '').toLowerCase();
        const typeLabel = PANEL_NODE_LABELS[nodeType] || item.type || '';
        const testingNode = !!state.busy['panel-test-proxy:' + mname];
        const isGroupMember = Array.isArray(item.all);
        const infoNode = !isGroupMember && panelIsInfoNode(mname);
        let metaExtra = '';
        if (isGroupMember) {
          const sub = panelResolveChain(mname);
          if (sub.length > 1) {
            const subExit = sub[sub.length - 1];
            metaExtra = '<span class="pc-target">→ ' + esc(subExit) + '</span>' + (panelIsInfoNode(subExit) ? '<span class="pc-info">信息节点</span>' : '') + panelDelayHTML(subExit);
          } else {
            metaExtra = panelDelayHTML(mname);
          }
        } else {
          metaExtra = (infoNode ? '<span class="pc-info">信息节点</span>' : '') + panelDelayHTML(mname);
        }
        const cls = 'proxy-card' + (isNow ? ' active' : '');
        let mainTag = 'div';
        let mainAttrs = '';
        let mainClass = 'pc-main static';
        if (selectable) {
          mainTag = 'button';
          mainClass = 'pc-main';
          mainAttrs = ' type="button" data-action="panel-select-proxy" data-group="' + esc(gname) + '" data-proxy="' + esc(mname) + '" aria-pressed="' + (isNow ? 'true' : 'false') + '"' + (state.busy['panel-select-proxy'] ? ' disabled' : '');
        }
        return '<div class="' + cls + '" data-proxy="' + esc(mname) + '">' +
          '<' + mainTag + ' class="' + mainClass + '"' + mainAttrs + '>' +
            '<span class="pc-name">' + esc(item.name || mname) + '</span>' +
            '<span class="pc-meta"><span class="pc-type">' + esc(typeLabel) + '</span>' + metaExtra + '</span>' +
          '</' + mainTag + '>' +
          '<button class="icon-btn pc-test" type="button" data-action="panel-test-proxy" data-proxy="' + esc(mname) + '" title="测速该节点" aria-label="测速 ' + esc(mname) + '"' + (testingNode ? ' disabled' : '') + '>' + icon('activity', 'sm') + '</button>' +
        '</div>';
      }).join('');
      let nowHTML = '';
      if (now) {
        if (groupChain.length > 2) {
          nowHTML = '<span class="pg-now">当前 <span class="mono">' + esc(now) + '</span> <span class="pg-exit">→ 实际出口 <span class="mono">' + esc(exitNode) + '</span></span></span>';
        } else {
          nowHTML = '<span class="pg-now">当前 <span class="mono">' + esc(now) + '</span></span>';
        }
        if (panelIsInfoNode(exitNode)) {
          nowHTML += '<span class="badge warn" title="该名称看起来是订阅提供的流量/到期信息节点，通常不是真实代理出口">疑似信息节点</span>';
        }
      }
      const collapsed = !!(p.collapsed && p.collapsed[gname]);
      const sortMode = (p.sort && p.sort[gname]) || 'default';
      const sortTitle = sortMode === 'delay'
        ? '排序：延迟 · 点击切换为按名称排序'
        : sortMode === 'name'
          ? '排序：名称 · 点击恢复默认顺序'
          : '排序：默认 · 点击按延迟从低到高排序';
      return '<section class="proxy-group' + (collapsed ? ' collapsed' : '') + '" data-group="' + esc(gname) + '" aria-label="' + esc(gname) + '">' +
        '<header class="proxy-group-head" data-group="' + esc(gname) + '">' +
          '<button class="icon-btn pg-collapse" type="button" data-action="panel-toggle-group" data-group="' + esc(gname) + '" aria-expanded="' + (collapsed ? 'false' : 'true') + '" aria-label="' + (collapsed ? '展开' : '折叠') + '分组 ' + esc(gname) + '" title="' + (collapsed ? '展开' : '折叠') + '">' + icon('chevron', 'sm') + '</button>' +
          '<h3>' + esc(gname) + '</h3>' +
          '<span class="badge outline" title="代理组类型：' + esc(g.type || typeKey || '分组') + '">' + esc(g.type || typeKey || '分组') + '</span>' +
          prioBadge +
          nowHTML +
          '<div class="pg-actions">' +
            '<button class="icon-btn pg-action-btn" type="button" data-action="panel-locate-current" data-group="' + esc(gname) + '" title="定位到当前节点" aria-label="定位到当前节点">' + icon('locate', 'sm') + '</button>' +
            '<button class="icon-btn pg-action-btn pg-sort-btn' + (sortMode !== 'default' ? ' is-active' : '') + '" type="button" data-action="panel-sort-group" data-group="' + esc(gname) + '" title="' + esc(sortTitle) + '" aria-label="' + esc(sortTitle) + '">' + icon('sort', 'sm') + '</button>' +
            '<button class="icon-btn pg-action-btn' + (testing ? ' is-busy' : '') + '" type="button" data-action="panel-test-group" data-group="' + esc(gname) + '" title="' + (testing ? '测速中…' : '测速') + '" aria-label="测速分组 ' + esc(gname) + '"' + (testing ? ' disabled aria-busy="true"' : '') + '>' + icon('activity', 'sm') + '</button>' +
          '</div>' +
        '</header>' +
        (collapsed ? '' : '<div class="proxy-grid">' + cards + '</div>') +
      '</section>';
    }).join('');
    const notice = mode === 'direct'
      ? '<div class="banner" style="margin-bottom:12px"><div class="banner-body">当前为<strong>直连模式</strong>：所有流量不经过代理组，直接出站。切换回“规则”或“全局”后代理组才会生效。</div></div>'
      : '';
    return notice + '<div class="proxy-groups">' + sections + '</div>';
  }

  function panelLoopSortMode(gname) {
    const p = state.panel;
    if (!p.sort) p.sort = {};
    const order = ['default', 'delay', 'name'];
    const cur = p.sort[gname] || 'default';
    const next = order[(order.indexOf(cur) + 1) % order.length];
    p.sort[gname] = next;
    renderPanelBody();
    toast('「' + gname + '」' + (next === 'delay' ? '按延迟从低到高排序' : next === 'name' ? '按名称排序' : '恢复默认顺序'), 'info', 2000);
  }

  function panelLocateCurrentGroup(gname) {
    if (!gname) return;
    const p = state.panel;
    if (p.collapsed && p.collapsed[gname]) {
      delete p.collapsed[gname];
      renderPanelBody();
    }
    const run = function () {
      const secs = $$('.proxy-group');
      const sec = secs.find(function (el) { return el.dataset.group === gname; });
      const card = sec && sec.querySelector('.proxy-card.active');
      if (!card) {
        toast('分组「' + gname + '」当前没有选中的节点', 'info', 2400);
        return;
      }
      card.scrollIntoView({ behavior: 'smooth', block: 'center' });
      card.classList.remove('locate-flash');
      void card.offsetWidth;
      card.classList.add('locate-flash');
      setTimeout(function () { card.classList.remove('locate-flash'); }, 1700);
    };
    requestAnimationFrame(function () { requestAnimationFrame(run); });
  }

  function panelGroupNames() {
    const map = state.panel.proxyMap || {};
    return Object.keys(map).filter(function (n) { return Array.isArray(map[n].all); });
  }

  function panelAllGroupsCollapsed() {
    const names = panelGroupNames();
    return names.length > 0 && names.every(function (n) { return !!(state.panel.collapsed && state.panel.collapsed[n]); });
  }

  function panelToggleGroup(gname) {
    if (!gname) return;
    const p = state.panel;
    if (!p.collapsed) p.collapsed = {};
    if (p.collapsed[gname]) delete p.collapsed[gname];
    else p.collapsed[gname] = true;
    renderPanelBody();
    syncPanelAllGroupsBtn();
  }

  function syncPanelAllGroupsBtn() {
    const allBtn = document.querySelector('[data-action="panel-toggle-all-groups"]');
    if (!allBtn) return;
    const collapsed = panelAllGroupsCollapsed();
    const label = collapsed ? '展开全部分组' : '折叠全部分组';
    allBtn.innerHTML = icon(collapsed ? 'expand' : 'collapse', 'sm');
    allBtn.title = label;
    allBtn.setAttribute('aria-label', label);
  }

  function panelToggleAllGroups() {
    const names = panelGroupNames();
    if (!names.length) return;
    const p = state.panel;
    if (!p.collapsed) p.collapsed = {};
    const collapseAll = !panelAllGroupsCollapsed();
    names.forEach(function (n) {
      if (collapseAll) p.collapsed[n] = true;
      else delete p.collapsed[n];
    });
    renderPanelBody();
    syncPanelAllGroupsBtn();
  }

  function filteredRules() {
    const p = state.panel;
    const all = p.rules || [];
    const q = (p.ruleFilter || '').trim().toLowerCase();
    if (!q) return all;
    return all.filter(function (r) {
      return ((r.type || '') + ' ' + (r.payload || '') + ' ' + (r.proxy || '')).toLowerCase().indexOf(q) >= 0;
    });
  }

  function renderRulesBody() {
    const p = state.panel;
    if (!p.rulesLoaded) return '<div class="loading-row">正在读取规则…</div>';
    let html = '';
    const all = p.rules || [];
    if (!all.length) {
      html += '<div class="empty"><div class="empty-mark">' + icon('logs') + '</div><p class="empty-title">当前配置没有规则</p><p>请在配置文件中添加 rules 后重新启动内核。</p></div>';
      return html;
    }
    const matched = filteredRules();
    const limit = Math.max(200, p.ruleLimit || 200);
    const shown = matched.slice(0, limit);
    if (!matched.length) {
      return html + '<div class="empty"><p class="empty-title">没有匹配的规则</p><p>换个关键词试试，或清空过滤条件。</p></div>';
    }
    const rows = shown.map(function (r, i) {
      const chain = r.proxy ? panelResolveChain(r.proxy) : [];
      const exit = chain.length > 1 ? chain[chain.length - 1] : '';
      const policy = r.proxy || '—';
      const exitText = exit ? ('→ ' + exit + (panelIsInfoNode(exit) ? '（疑似信息节点）' : '')) : '';
      return '<tr>' +
        '<td class="cell-mono col-idx" data-label="#">' + (i + 1) + '</td>' +
        '<td data-label="类型"><span class="badge outline">' + esc(r.type || '—') + '</span></td>' +
        '<td class="rule-payload" data-label="匹配内容" title="' + esc(r.payload || '') + '">' + esc(r.payload || '—') + '</td>' +
        '<td class="rule-out-cell" data-label="出站策略 / 实际出口" title="' + esc(policy + (exitText ? ' ' + exitText : '')) + '"><div class="rule-out"><span class="cell-mono rule-policy">' + esc(policy) + '</span>' +
          (exitText ? '<span class="cell-sub rule-exit">' + esc(exitText) + '</span>' : '') +
        '</div></td>' +
      '</tr>';
    }).join('');
    html += '<div class="table-wrap rules-table-wrap"><table class="rows rules-table">' +
      '<thead><tr><th class="col-idx">#</th><th>类型</th><th>匹配内容</th><th>出站策略 / 实际出口</th></tr></thead>' +
      '<tbody>' + rows + '</tbody></table></div>';
    if (matched.length > shown.length) {
      html += '<div class="load-more"><button class="btn" type="button" data-action="panel-rules-more">显示更多（剩余 ' + (matched.length - shown.length) + ' 条）</button></div>';
    }
    return html;
  }

  function connDisplayTarget(c) {
    const m = c.metadata || {};
    const host = m.host || m.sniffHost || '';
    const dest = (m.destinationIP || '') + (m.destinationPort ? ':' + m.destinationPort : '');
    if (!host) return { primary: dest || '(未知目标)', extra: '' };
    if (dest && host === m.destinationIP && m.destinationPort) return { primary: host + ':' + m.destinationPort, extra: '' };
    if (dest && dest !== host && m.destinationIP && host !== m.destinationIP) return { primary: host, extra: dest };
    return { primary: host, extra: '' };
  }

  function renderConnectionsBody() {
    const p = state.panel;
    if (!p.connectionsLoaded) return '<div class="loading-row">正在读取活动连接…</div>';
    const data = p.connections || { connections: [] };
    const list = Array.isArray(data.connections) ? data.connections.slice() : [];
    const q = (p.connFilter || '').trim().toLowerCase();
    const filtered = q ? list.filter(function (c) {
      const m = c.metadata || {};
      const hay = [m.host || '', m.sniffHost || '', m.destinationIP || '', m.sourceIP || '', m.processPath || '', c.rule || '', c.rulePayload || '', (c.chains || []).join(' ')].join(' ').toLowerCase();
      return hay.indexOf(q) >= 0;
    }) : list;
    filtered.sort(function (a, b) { return new Date(b.start || 0).getTime() - new Date(a.start || 0).getTime(); });
    if (!list.length) {
      return '<div class="empty"><div class="empty-mark">' + icon('overview') + '</div><p class="empty-title">当前没有活动连接</p><p>当有程序通过代理端口发起请求时，活动连接会在这里实时显示，可查看链路并单独关闭。</p></div>';
    }
    if (!filtered.length) {
      return '<div class="empty"><p class="empty-title">没有匹配的连接</p><p>换个关键词试试，或清空过滤条件。</p></div>';
    }
    const now = Date.now();
    const rows = filtered.slice(0, 400).map(function (c) {
      const m = c.metadata || {};
      const tgt = connDisplayTarget(c);
      const proc = (m.processPath || '').split(/[\\/]/).pop();
      const net = String(m.network || '').toLowerCase();
      const typ = m.type || '';
      const src = (m.sourceIP || '') + (m.sourcePort ? ':' + m.sourcePort : '');
      // mihomo 返回的 chains 顺序为「实际节点 → 内层组 → 外层组」，反转为「出站组 → … → 实际节点」
      const chains = (c.chains || []).slice().reverse().join(' / ');
      const elapsed = fmtElapsed(now - new Date(c.start || 0).getTime());
      const ruleText = c.rule ? String(c.rule) + (c.rulePayload ? ' · ' + String(c.rulePayload) : '') : '—';
      return '<tr>' +
        '<td data-label="目标 / 进程"><div class="conn-target">' +
          '<div class="conn-target-main">' +
            '<span class="name" title="' + esc(tgt.primary) + '">' + esc(tgt.primary) + '</span>' +
            (proc ? '<span class="conn-proc" title="进程：' + esc(proc) + '">' + esc(proc) + '</span>' : '') +
            (tgt.extra ? '<span class="cell-sub mono" title="目标地址">→ ' + esc(tgt.extra) + '</span>' : '') +
          '</div>' +
          '<div class="conn-tags">' +
            (net ? '<span class="conn-pill net" title="网络类型">' + esc(net) + '</span>' : '') +
            (typ ? '<span class="conn-pill type" title="连接类型">' + esc(typ) + '</span>' : '') +
            '<span class="conn-pill rule" title="规则：' + esc(ruleText) + '">' + esc(ruleText) + '</span>' +
            (chains ? '<span class="conn-pill chain" title="链路：' + esc(chains) + '">' + esc(chains) + '</span>' : '') +
            '<span class="conn-pill traffic" title="流量">↓ ' + fmtBytes(Number(c.download) || 0) + ' ↑ ' + fmtBytes(Number(c.upload) || 0) + '</span>' +
            '<span class="conn-pill age" title="时长：' + esc(elapsed) + '">' + esc(connAgeText(c.start, now)) + '</span>' +
          '</div>' +
        '</div></td>' +
        '<td data-label="来源" class="cell-sub mono">' + esc(src || '—') + '</td>' +
        '<td class="col-actions"><div class="cell-actions"><button class="icon-btn danger" type="button" data-action="panel-close-conn" data-id="' + esc(c.id) + '" title="关闭连接" aria-label="关闭连接"' + (state.busy['panel-close-conn'] ? ' disabled' : '') + '>' + icon('x', 'sm') + '</button></div></td>' +
      '</tr>';
    }).join('');
    const more = filtered.length > 400 ? '<p class="cell-sub" style="margin:10px 0 0">仅显示最新 400 条连接；可使用过滤缩小范围。</p>' : '';
    return '<div class="table-wrap conn-table-wrap"><table class="rows responsive conn-table">' +
      '<thead><tr><th>目标 / 进程</th><th>来源</th><th class="col-actions">操作</th></tr></thead>' +
      '<tbody>' + rows + '</tbody>' +
    '</table></div>' + more;
  }

  function renderPanelBody() {
    const body = $('#panel-body');
    if (!body) return;
    const tab = route.tab || 'proxies';
    if (state.panel.error) {
      body.innerHTML = '<div class="banner err"><div class="banner-body"><strong>数据读取失败：</strong>' + esc(state.panel.error) + '</div><button class="btn small" type="button" data-action="panel-refresh">重试</button></div>';
      return;
    }
    if (tab === 'proxies') {
      body.innerHTML = renderProxyGroups();
    } else if (tab === 'rules') {
      body.innerHTML = renderRulesBody();
      const count = $('#rules-count');
      if (count) {
        const all = (state.panel.rules || []).length;
        const q = (state.panel.ruleFilter || '').trim();
        count.textContent = q ? ('匹配 ' + filteredRules().length + ' / ' + all + ' 条') : ('共 ' + all + ' 条规则');
      }
    } else {
      body.innerHTML = renderConnectionsBody();
    }
    updatePanelEgress();
  }

  function panelModeSwitchHTML(mode) {
    return '<div class="btn-group" role="group" aria-label="代理模式">' + PANEL_MODE_OPTIONS.map(function (m) {
      return '<button type="button" class="' + (mode === m.id ? 'on' : '') + '" data-action="panel-set-mode" data-mode="' + m.id + '"' + (state.busy['panel-mode'] ? ' disabled' : '') + '>' + esc(m.label) + '</button>';
    }).join('') + '</div>';
  }

  function renderPanel() {
    const page = $('#page');
    if (!page) return;
    const st = state.status;
    if (!st) {
      page.innerHTML = '<div class="loading-row">正在读取状态…</div>';
      return;
    }
    const tab = route.tab || 'proxies';
    const heading = tab === 'rules'
      ? { title: '规则', sub: '查看当前配置生效的分流规则，并将出站策略解析到实际出口节点；支持按类型、内容或策略过滤。' }
      : tab === 'connections'
        ? { title: '连接', sub: '实时查看活动连接的目标、命中规则、链路与流量，可按关键词过滤或单独、全部关闭。' }
        : { title: '代理', sub: '以卡片方式展示代理组与节点：点击节点切换，支持定位当前节点、按延迟或名称排序与节点测速。' };
    if (!st.core.running) {
      stopPanelLive();
      state.panel.proxiesLoaded = false;
      state.panel.rulesLoaded = false;
      state.panel.connectionsLoaded = false;
      page.innerHTML =
        '<div class="empty">' +
          '<div class="empty-mark">' + icon('panel') + '</div>' +
          '<p class="empty-title">内核未运行</p>' +
          '<p>启动 mihomo 内核后，这里会显示代理组与节点延迟、分流规则、活动连接以及实时流量。</p>' +
          '<button class="btn primary" type="button" data-action="core-start">' + icon('play', 'sm') + '启动内核</button>' +
        '</div>';
      return;
    }
    const s = st.settings;
    const testURL = panelTestURL();
    const listed = PANEL_TEST_OPTIONS.some(function (o) { return o.url === testURL; });
    const urlOptions = (listed ? PANEL_TEST_OPTIONS : [{ url: testURL, label: testURL }].concat(PANEL_TEST_OPTIONS)).map(function (o) {
      return { value: o.url, label: o.label };
    });

    let toolbar = '';
    if (tab === 'proxies') {
      toolbar = '<div class="panel-bar"><span class="bar-label">代理模式</span>' + panelModeSwitchHTML(s.mode) +
        '<span class="inline-field"><span>测速地址</span>' + ocSelectHTML('panel-test-url', testURL, urlOptions, null, '测速地址') + '</span>' +
        '<span class="cell-sub">超时 5 秒</span><span class="spacer"></span>' +
        '<button class="btn icon small" type="button" data-action="panel-toggle-all-groups" title="' + (panelAllGroupsCollapsed() ? '展开全部分组' : '折叠全部分组') + '" aria-label="' + (panelAllGroupsCollapsed() ? '展开全部分组' : '折叠全部分组') + '">' + icon(panelAllGroupsCollapsed() ? 'expand' : 'collapse', 'sm') + '</button>' +
        '<button class="btn icon small' + (state.busy['panel-test-all'] ? ' busy' : '') + '" type="button" data-action="panel-test-all" title="' + (state.busy['panel-test-all'] ? '测速中…' : '全部测速') + '" aria-label="' + (state.busy['panel-test-all'] ? '测速中…' : '全部测速') + '"' + (state.busy['panel-test-all'] ? ' disabled' : '') + '>' + icon('activity', 'sm') + '</button></div>';
    } else if (tab === 'rules') {
      toolbar = '<div class="panel-bar"><input id="rules-filter" class="filter-input" type="search" placeholder="过滤规则：类型、内容或出站策略" aria-label="过滤规则" value="' + esc(state.panel.ruleFilter) + '" autocomplete="off"><span class="spacer"></span>' +
        '<button class="btn small" type="button" data-action="panel-rule-providers">' + icon('rules', 'sm') + '规则集<span class="badge outline" id="rule-providers-count">' + ((state.panel.ruleProviders || []).length + (state.panel.importedRuleSets || []).length) + '</span></button>' +
        '<span class="cell-sub" id="rules-count"></span></div>';
    } else {
      toolbar = '<div class="panel-bar"><input id="conn-filter" class="filter-input" type="search" placeholder="过滤连接：主机、规则、链路或进程" aria-label="过滤连接" value="' + esc(state.panel.connFilter) + '" autocomplete="off">' +
        '<button class="btn small conn-pause-btn' + (state.panel.connPaused ? ' soft' : '') + '" type="button" id="conn-paused" data-action="panel-toggle-pause" aria-pressed="' + (state.panel.connPaused ? 'true' : 'false') + '" title="' + (state.panel.connPaused ? '继续自动刷新活动连接' : '暂停自动刷新活动连接') + '">' + icon(state.panel.connPaused ? 'play' : 'pause', 'sm') + '<span>' + (state.panel.connPaused ? '继续刷新' : '暂停刷新') + '</span></button><span class="spacer"></span>' +
        '<button class="btn icon small danger" type="button" data-action="panel-close-all" title="关闭全部连接" aria-label="关闭全部连接">' + icon('x', 'sm') + '</button></div>';
    }

    const egressHTML = '<div class="egress-bar" aria-live="polite">' +
      '<span class="egress-label">当前出口</span>' +
      '<span class="badge accent" id="panel-egress-mode">规则模式</span>' +
      '<span class="egress-chain" id="panel-egress-chain"><span class="cell-sub">读取中…</span></span>' +
    '</div>';

    page.innerHTML =
      '<div class="panel-top-sticky" id="panel-top-sticky">' +
        '<section class="console-head" aria-label="' + esc(heading.title) + '状态">' +
          '<div class="console-bar">' +
            egressHTML +
            '<button class="btn icon small" type="button" data-action="panel-refresh" title="刷新" aria-label="刷新">' + icon('refresh', 'sm') + '</button>' +
          '</div>' +
        '</section>' + toolbar +
      '</div>' +
      '<div id="panel-body"><div class="loading-row">正在读取…</div></div>';

    if (document.getElementById('panel-test-url')) {
      initOcSelect(page, 'panel-test-url', urlOptions, function (val) { setPanelTestURL(val); });
    }
    observePanelStickyTop();
    updatePanelLiveDOM();
    renderPanelBody();
    startPanelTimers();
    refreshPanelTab(tab, false);
    if (tab !== 'rules' && !state.panel.rulesLoaded) {
      // 后台读取规则，用于解析 MATCH 规则的默认出口（不阻塞当前视图）
      loadRulesData().then(function () {
        if (route.page === 'panel') renderPanelBody();
      }).catch(function () { /* 规则读取失败时出口栏保持未解析，稍后刷新重试 */ });
    }
  }

  // ---------- 面板操作 ----------

  async function panelSetMode(mode) {
    if (state.busy['panel-mode']) return;
    const st = state.status;
    if (!st || !st.settings || st.settings.mode === mode) return;
    state.busy['panel-mode'] = true;
    renderPanel();
    try {
      const res = await api('/api/settings', { method: 'PUT', body: { mode: mode } });
      if (res && res.settings) {
        state.settings = res.settings;
        if (state.status) state.status.settings = res.settings;
      }
      showWarnings(res && res.warnings);
      toast('代理模式已切换为「' + (MODE_LABELS[mode] || mode) + '」', 'ok', 2200);
    } catch (err) {
      toast((err && err.message) || '切换代理模式失败', 'error');
    } finally {
      delete state.busy['panel-mode'];
      if (route.page === 'panel') renderPanel();
    }
  }

  async function panelTestGroup(group) {
    const key = 'panel-test-group:' + group;
    if (state.busy[key]) return;
    state.busy[key] = true;
    renderPanelBody();
    try {
      const data = await api('/clash/group/' + encodeURIComponent(group) + '/delay?url=' + encodeURIComponent(panelTestURL()) + '&timeout=5000');
      const map = state.panel.proxyMap || {};
      const g = map[group];
      const members = g && Array.isArray(g.all) ? g.all : [];
      let okCount = 0;
      members.forEach(function (mname) {
        const v = data && typeof data === 'object' ? data[mname] : undefined;
        const ms = (typeof v === 'number' && v > 0) ? v : 0;
        state.panel.latency[mname] = ms;
        if (ms > 0) okCount++;
      });
      if (!members.length && data && typeof data === 'object') {
        Object.keys(data).forEach(function (k) { if (typeof data[k] === 'number') { state.panel.latency[k] = data[k]; if (data[k] > 0) okCount++; } });
      }
      toast('测速完成：' + okCount + ' 个可用' + (members.length ? ' / ' + members.length + ' 个节点' : ''), okCount ? 'ok' : 'warn', 2400);
    } catch (err) {
      if (err && err.status === 504) {
        // 组内节点全部超时：mihomo 返回 504，按全部超时展示
        const map = state.panel.proxyMap || {};
        const g = map[group];
        const members = g && Array.isArray(g.all) ? g.all : [];
        members.forEach(function (mname) { state.panel.latency[mname] = 0; });
        toast('测速完成：0 个可用' + (members.length ? ' / ' + members.length + ' 个节点' : ''), 'warn', 2600);
      } else {
        toast((err && err.message) || '测速失败', 'error');
      }
    } finally {
      delete state.busy[key];
      if (route.page === 'panel') renderPanelBody();
    }
  }

  async function panelTestProxy(name) {
    const key = 'panel-test-proxy:' + name;
    if (state.busy[key]) return;
    state.busy[key] = true;
    renderPanelBody();
    try {
      const data = await api('/clash/proxies/' + encodeURIComponent(name) + '/delay?url=' + encodeURIComponent(panelTestURL()) + '&timeout=5000');
      state.panel.latency[name] = (data && typeof data.delay === 'number') ? data.delay : 0;
    } catch (err) {
      state.panel.latency[name] = 0;
      if (err && err.status === 504) toast('测速超时：' + name, 'warn', 2400);
      else toast((err && err.message) || '测速失败', 'error', 2600);
    } finally {
      delete state.busy[key];
      if (route.page === 'panel') renderPanelBody();
    }
  }

  async function panelTestAllGroups() {
    if (state.busy['panel-test-all']) return;
    const map = state.panel.proxyMap || {};
    const groups = Object.keys(map).filter(function (n) { return Array.isArray(map[n].all) && String(map[n].type || '').toLowerCase() !== 'relay'; });
    if (!groups.length) { toast('没有可测速的代理组', 'info', 2000); return; }
    state.busy['panel-test-all'] = true;
    renderPanel();
    try {
      const url = panelTestURL();
      const results = await Promise.allSettled(groups.map(function (gname) {
        return api('/clash/group/' + encodeURIComponent(gname) + '/delay?url=' + encodeURIComponent(url) + '&timeout=5000').then(
          function (data) { return { gname: gname, data: data }; },
          function (err) { if (err) err.groupName = gname; throw err; }
        );
      }));
      let okCount = 0;
      results.forEach(function (r) {
        if (r.status === 'fulfilled') {
          const gname = r.value.gname;
          const data = r.value.data;
          const g = map[gname];
          const members = g && Array.isArray(g.all) ? g.all : [];
          members.forEach(function (mname) {
            const v = data && typeof data === 'object' ? data[mname] : undefined;
            const ms = (typeof v === 'number' && v > 0) ? v : 0;
            state.panel.latency[mname] = ms;
            if (ms > 0) okCount++;
          });
        } else if (r.reason && r.reason.status === 504) {
          // 该组全部超时：mihomo 返回 504，对应成员标记为超时
          const g = map[r.reason.groupName || ''];
          if (g && Array.isArray(g.all)) g.all.forEach(function (mname) { state.panel.latency[mname] = 0; });
        }
      });
      toast('全部测速完成：' + okCount + ' 个节点可用', okCount ? 'ok' : 'warn', 2600);
    } catch (err) {
      toast((err && err.message) || '全部测速失败', 'error');
    } finally {
      delete state.busy['panel-test-all'];
      if (route.page === 'panel') renderPanel();
    }
  }

  async function panelSelectProxy(group, name) {
    if (state.busy['panel-select-proxy']) return;
    state.busy['panel-select-proxy'] = true;
    renderPanelBody();
    try {
      await api('/clash/proxies/' + encodeURIComponent(group), { method: 'PUT', body: { name: name } });
      await loadProxiesData();
      toast('已切换 ' + group + ' → ' + name, 'ok', 2200);
    } catch (err) {
      toast((err && err.message) || '切换节点失败', 'error');
    } finally {
      delete state.busy['panel-select-proxy'];
      if (route.page === 'panel') renderPanelBody();
    }
  }

  async function panelCloseConnection(id) {
    if (state.busy['panel-close-conn']) return;
    state.busy['panel-close-conn'] = true;
    try {
      await api('/clash/connections/' + encodeURIComponent(id), { method: 'DELETE' });
      toast('连接已关闭', 'ok', 1800);
      await loadConnectionsData();
    } catch (err) {
      toast((err && err.message) || '关闭连接失败', 'error');
    } finally {
      delete state.busy['panel-close-conn'];
      if (route.page === 'panel') renderPanelBody();
    }
  }

  function openCloseAllConnections() {
    const conn = state.panel.connections;
    const n = conn && Array.isArray(conn.connections) ? conn.connections.length : 0;
    if (!n) { toast('当前没有活动连接', 'info', 2000); return; }
    confirmDialog({
      title: '关闭全部连接',
      message: '确定关闭全部 <strong>' + n + '</strong> 个活动连接吗？已建立的连接会立即断开。',
      confirmText: '全部关闭',
      danger: true,
      busyText: '正在关闭…',
      onConfirm: async function () {
        await api('/clash/connections', { method: 'DELETE' });
        toast('已关闭全部连接', 'ok');
        await loadConnectionsData();
        if (route.page === 'panel') renderPanelBody();
        return true;
      }
    });
  }

  function ruleProvidersDialogOpen() {
    const dlg = $('#modal');
    return !!(dlg && dlg.open && dialogState && dialogState.kind === 'rule-providers');
  }

  function renderRuleProvidersDialog() {
    const providers = state.panel.ruleProviders || [];
    const imported = state.panel.importedRuleSets || [];
    const total = providers.length + imported.length;
    const busyAll = !!state.busy['panel-provider-all'];
    const importedCards = imported.map(function (rs, idx) {
      const modeLabel = rs.mode === 'append' ? '后置' : '前置';
      return '<article class="rp-card imported">' +
        '<div class="rp-main">' +
          '<div class="rp-name">' + esc(rs.name || 'Imported') + '</div>' +
          '<div class="rp-meta">已导入 · ' + esc(rs.behavior || '规则') + ' · ' + (rs.rules ? rs.rules.length : 0) + ' 条 · ' + modeLabel + '</div>' +
        '</div>' +
        '<div class="rp-side">' +
          '<span class="rp-time" title="' + esc(rs.created_at || '') + '">' + esc(rs.created_at ? fmtTime(rs.created_at) : '已保存到订阅增强') + '</span>' +
          '<button class="btn small danger" type="button" data-rule-set-delete="' + idx + '">删除</button>' +
        '</div>' +
      '</article>';
    }).join('');
    const providerCards = providers.map(function (pv) {
      const busy = busyAll || !!state.busy['panel-provider:' + pv.name];
      const updated = pv.updatedAt || '';
      return '<article class="rp-card">' +
        '<div class="rp-main">' +
          '<div class="rp-name">' + esc(pv.name || '—') + '</div>' +
          '<div class="rp-meta">' + esc(pv.behavior || '—') + ' · ' + esc(pv.ruleCount != null ? pv.ruleCount : '?') + ' 条</div>' +
        '</div>' +
        '<div class="rp-side">' +
          '<span class="rp-time" title="' + esc(updated) + '">' + esc(updated || '未更新') + '</span>' +
          '<button class="btn small" type="button" data-provider-update="' + esc(pv.name) + '"' + (busy ? ' disabled' : '') + '>' + (busy ? '更新中…' : '更新') + '</button>' +
        '</div>' +
      '</article>';
    }).join('');
    let listHTML = '';
    if (imported.length) listHTML += '<div class="rp-section-title">已导入规则集</div><div class="rp-list">' + importedCards + '</div>';
    if (providers.length) listHTML += '<div class="rp-section-title">Rule Providers</div><div class="rp-list">' + providerCards + '</div>';
    if (!listHTML) listHTML = '<div class="empty compact"><div class="empty-mark">' + icon('rules') + '</div><p class="empty-title">当前配置没有规则集</p><p>点击“导入规则集”将规则保存到当前配置的订阅增强。</p></div>';
    openDialog({
      kind: 'rule-providers',
      title: '规则集 · ' + total,
      sub: '管理当前配置中的 Rule Providers 与已导入规则集；更新后会同步刷新生效规则。',
      xl: true,
      hideConfirm: true,
      cancelText: '关闭',
      body:
        '<div class="rp-toolbar">' +
          '<button class="btn small" type="button" id="rp-import-btn">' + icon('plus', 'sm') + '导入规则集</button>' +
          '<button class="btn small" type="button" id="rp-update-all-btn"' + (providers.length && !busyAll ? '' : ' disabled') + '>' + icon('refresh', 'sm') + (busyAll ? '更新中…' : '全部更新') + '</button>' +
        '</div>' + listHTML,
      onOpen: function (dlg) {
        const imp = $('#rp-import-btn', dlg);
        if (imp) imp.addEventListener('click', function () { Promise.resolve(openRuleProviderImportDialog()).catch(function (err) { toast((err && err.message) || '打开导入规则集失败', 'error'); }); });
        const all = $('#rp-update-all-btn', dlg);
        if (all) all.addEventListener('click', function () { updateAllRuleProviders(); });
        const lists = $$('.rp-list', dlg);
        lists.forEach(function (list) {
          list.addEventListener('click', function (ev) {
            const upd = ev.target.closest('[data-provider-update]');
            if (upd) { updateRuleProvider(upd.dataset.providerUpdate || ''); return; }
            const del = ev.target.closest('[data-rule-set-delete]');
            if (del) { deleteImportedRuleSet(Number(del.dataset.ruleSetDelete)); }
          });
        });
      }
    });
  }

  async function openRuleProvidersModal() {
    try { await loadRulesData(); } catch (err) { toast((err && err.message) || '读取规则集失败', 'error'); return; }
    if (route.page === 'panel') renderPanelBody();
    renderRuleProvidersDialog();
  }

  async function updateRuleProvider(name) {
    if (!name) return;
    const key = 'panel-provider:' + name;
    if (state.busy[key] || state.busy['panel-provider-all']) return;
    state.busy[key] = true;
    if (ruleProvidersDialogOpen()) renderRuleProvidersDialog(); else renderPanelBody();
    try {
      await api('/clash/providers/rules/' + encodeURIComponent(name), { method: 'PUT' });
      toast('已更新规则集 ' + name, 'ok', 2200);
      await loadRulesData();
    } catch (err) {
      toast((err && err.message) || '更新规则集失败', 'error');
    } finally {
      delete state.busy[key];
      if (route.page === 'panel') renderPanelBody();
      if (ruleProvidersDialogOpen()) renderRuleProvidersDialog();
    }
  }

  async function panelUpdateProvider(name) {
    return updateRuleProvider(name);
  }

  async function updateAllRuleProviders() {
    const providers = state.panel.ruleProviders || [];
    if (!providers.length || state.busy['panel-provider-all']) return;
    state.busy['panel-provider-all'] = true;
    providers.forEach(function (pv) { state.busy['panel-provider:' + pv.name] = true; });
    if (ruleProvidersDialogOpen()) renderRuleProvidersDialog(); else renderPanelBody();
    let ok = 0; let fail = 0;
    for (let i = 0; i < providers.length; i++) {
      try {
        await api('/clash/providers/rules/' + encodeURIComponent(providers[i].name), { method: 'PUT' });
        ok++;
      } catch (e) { fail++; }
    }
    delete state.busy['panel-provider-all'];
    providers.forEach(function (pv) { delete state.busy['panel-provider:' + pv.name]; });
    try { await loadRulesData(); } catch (e) { /* 忽略 */ }
    if (route.page === 'panel') renderPanelBody();
    toast(fail ? ('规则集更新完成：成功 ' + ok + '，失败 ' + fail) : ('已更新全部规则集（' + ok + ' 个）'), fail ? 'warn' : 'ok', 3200);
    if (ruleProvidersDialogOpen()) renderRuleProvidersDialog();
  }

  function deleteImportedRuleSet(index) {
    const profile = state.panel.importedRuleSetsProfile || '';
    const rs = (state.panel.importedRuleSets || [])[index];
    if (!profile || !rs) return;
    confirmDialog({
      title: '删除导入规则集',
      message: '确定删除导入的规则集 <strong>' + esc(rs.name) + '</strong>（' + (rs.rules ? rs.rules.length : 0) + ' 条规则）吗？删除后会从订阅增强中移除对应规则。',
      confirmText: '删除',
      danger: true,
      busyText: '删除中…',
      onConfirm: async function () {
        try {
          const data = await fetchEnhancementData(profile);
          const draft = normalizeEnhancement(data && data.enhancement);
          draft.rule_sets = (draft.rule_sets || []).filter(function (x) { return x.name !== rs.name || x.created_at !== rs.created_at; });
          await api('/api/profiles/' + encodeURIComponent(profile) + '/enhancement', { method: 'PUT', body: draft });
          toast('已删除导入规则集 ' + rs.name, 'ok', 3000);
          await Promise.all([refreshStatus(true).catch(function () {}), loadProfiles().catch(function () {})]);
          updateChrome();
          await loadRulesData().catch(function () {});
          if (route.page === 'panel') renderPanelBody();
          renderRuleProvidersDialog();
          return false;
        } catch (err) {
          toast((err && err.message) || '删除规则集失败', 'error', 7000);
          return false;
        }
      }
    });
  }

  const RULE_SET_RULE_TYPES = /^(DOMAIN|DOMAIN-SUFFIX|DOMAIN-KEYWORD|DOMAIN-WILDCARD|IP-CIDR|IP-CIDR6|GEOIP|GEOSITE|PROCESS-NAME|PROCESS-PATH|DST-PORT|SRC-PORT|NETWORK|IP-ASN|RULE-SET|AND|OR|NOT|MATCH|SRC-GEOIP|DST-GEOIP|IN-USER|IN-NAME)$/i;

  function looksLikeCidr(text) {
    return /^(\d{1,3}\.){3}\d{1,3}(\/\d{1,2})?$/.test(text) || /^[0-9a-f:]+\/\d{1,3}$/i.test(text);
  }

  function parseImportedRuleContent(content, opts) {
    opts = opts || {};
    const fileName = String(opts.fileName || '');
    let text = String(content || '').replace(/^\uFEFF/, '').replace(/\r\n?/g, '\n');
    if (text.indexOf('\u0000') >= 0 || /\.mrs$/i.test(fileName)) {
      throw new Error('MRS 为二进制规则集，当前请转换为 YAML、文本列表或 ACL4SSR INI 后再导入');
    }
    const explicit = opts.ruleType || 'auto';
    const policy = opts.policy || 'DIRECT';
    const warnings = [];
    const rawLines = [];
    const isYaml = /^\s*(payload|rules)\s*:/m.test(text) || /^\s*behavior\s*:/m.test(text);
    const isIni = !isYaml && /(^|\n)\s*\[[^\]\r\n]+\]\s*(?=\n|$)/.test(text);
    let format = isYaml ? 'yaml' : isIni ? 'ini' : 'text';
    let behaviorHint = '';
    if (isYaml) {
      const lines = text.split('\n');
      let inList = false;
      let baseIndent = 0;
      lines.forEach(function (line) {
        const trim = line.trim();
        if (!trim || trim.startsWith('#')) return;
        const bm = line.match(/^\s*behavior\s*:\s*["']?([\w-]+)["']?/i);
        if (bm) { behaviorHint = bm[1].toLowerCase(); return; }
        if (/^\s*(payload|rules)\s*:\s*$/i.test(line)) { inList = true; baseIndent = (line.match(/^\s*/) || [''])[0].length; return; }
        if (inList && /^\s*-\s+/.test(line) && (line.match(/^\s*/) || [''])[0].length >= baseIndent) {
          let item = trim.replace(/^-\s+/, '').trim();
          if ((item.startsWith("'") && item.endsWith("'")) || (item.startsWith('"') && item.endsWith('"'))) item = item.slice(1, -1);
          rawLines.push({ text: item, full: true });
        } else if (inList && !/^\s*-\s+/.test(line) && (line.match(/^\s*/) || [''])[0].length <= baseIndent) {
          inList = false;
        }
      });
      if (!rawLines.length) throw new Error('YAML 中未找到 payload / rules 列表');
    } else if (isIni) {
      text.split('\n').forEach(function (line) {
        const trim = line.trim();
        if (!trim || trim.startsWith('#') || trim.startsWith(';') || /^\[.+\]$/.test(trim)) return;
        if (/^[\w.-]+\s*=/.test(trim)) {
          if (/^ruleset\s*=/i.test(trim)) warnings.push('已跳过 ruleset 引用：' + trim.slice(0, 70));
          return;
        }
        rawLines.push({ text: trim, full: true });
      });
    } else {
      text.split('\n').forEach(function (line) {
        const trim = line.trim();
        if (!trim || trim.startsWith('#') || trim.startsWith('//') || trim.startsWith(';')) return;
        rawLines.push({ text: trim, full: false });
      });
    }
    const rules = [];
    const seen = {};
    let skipped = 0;
    rawLines.forEach(function (entry) {
      let line = entry.text.trim();
      if (!line) return;
      let rule = '';
      const comma = line.indexOf(',');
      const head = comma >= 0 ? line.slice(0, comma).trim().toUpperCase() : '';
      if (comma >= 0 && RULE_SET_RULE_TYPES.test(head)) {
        const parts = line.split(',').map(function (x) { return x.trim(); });
        const type = parts[0].toUpperCase();
        if (type === 'MATCH') {
          if (parts.length >= 2 && parts[1]) rule = 'MATCH,' + parts[1];
        } else if (parts.length >= 3 && parts[2]) {
          rule = type + ',' + parts[1] + ',' + parts.slice(2).join(',');
        } else if (parts.length === 2 && parts[1]) {
          rule = type + ',' + parts[1] + ',' + policy;
        }
      } else if (isIni) {
        skipped++;
        return;
      } else {
        const b = explicit === 'auto' ? (looksLikeCidr(line) ? 'ipcidr' : 'domain') : explicit;
        if (b === 'ipcidr') {
          if (!looksLikeCidr(line)) { skipped++; return; }
          const isV6 = line.indexOf(':') >= 0 && !/^\d{1,3}(\.\d{1,3}){3}/.test(line);
          rule = (isV6 ? 'IP-CIDR6,' : 'IP-CIDR,') + line + ',' + policy + ',no-resolve';
        } else if (b === 'domain') {
          const clean = line.replace(/^(DOMAIN-SUFFIX:|domain:|\.|\*\.|\+\.)/i, '').trim();
          if (!clean || /\s/.test(clean)) { skipped++; return; }
          rule = 'DOMAIN-SUFFIX,' + clean + ',' + policy;
        } else {
          skipped++;
          return;
        }
      }
      if (!rule) { skipped++; return; }
      if (seen[rule]) return;
      seen[rule] = true;
      rules.push(rule);
    });
    if (skipped > 0) warnings.push('已忽略 ' + skipped + ' 行无法识别的内容');
    if (!rules.length) throw new Error('未识别到可导入的规则，请检查内容格式或规则类型');
    const inferred = rules.every(function (r) { return /^IP-CIDR6?,/.test(r); }) ? 'ipcidr' : (rules.every(function (r) { return /^DOMAIN-SUFFIX,/.test(r); }) ? 'domain' : 'classical');
    const behavior = explicit !== 'auto' ? explicit : (behaviorHint || inferred);
    return { format: format, behavior: behavior, rules: rules, warnings: warnings };
  }

  async function loadRulePolicyList(profileName) {
    const list = [];
    const seen = {};
    const add = function (val, label) {
      val = String(val || '').trim();
      if (!val || seen[val]) return;
      seen[val] = true;
      list.push({ value: val, label: label || val });
    };
    add('DIRECT', '直接连接 (DIRECT)');
    add('REJECT', '拒绝连接 (REJECT)');
    add('REJECT-DROP', '丢弃 (REJECT-DROP)');
    add('PASS', '绕过 (PASS)');
    if (profileName) {
      try {
        const baseData = await fetchEnhancementData(profileName);
        const enh = normalizeEnhancement(baseData && baseData.enhancement);
        ((baseData.base && baseData.base.groups) || []).forEach(function (g) { add(g && g.name); });
        (enh.groups_prepend || []).concat(enh.groups_append || []).forEach(function (g) { add(g && g.name); });
        addRulePolicyNames(baseData.base && baseData.base.rules, add);
        addRulePolicyNames((enh.rules_prepend || []).concat(enh.rules_append || []), add);
      } catch (e) { /* 忽略，使用内置策略 */ }
    }
    return list;
  }

  async function openRuleProviderImportDialog() {
    if (!state.profiles || !state.profiles.length) {
      try { await loadProfiles(); } catch (err) { /* 忽略，下面统一提示 */ }
    }
    const profiles = state.profiles || [];
    if (!profiles.length) { toast('当前没有可用配置，请先添加订阅或上传配置', 'info', 3000); return; }
    const active = (state.settings && state.settings.selected_profile) || (state.status && state.status.settings && state.status.settings.selected_profile) || '';
    const targetDefault = profiles.some(function (p) { return p.name === active; }) ? active : profiles[0].name;
    const targetOptions = profiles.map(function (p) {
      return { value: p.name, label: profileDisplayName(p.name) + (p.name === active ? ' · 当前使用' : '') };
    });
    openDialog({
      kind: 'rule-provider-import',
      title: '导入规则集',
      sub: '支持 YAML、文本列表与 ACL4SSR INI；预览后保存到所选订阅增强，订阅更新后保留。MRS 二进制请先转换为 YAML / 文本。',
      xl: true,
      hideConfirm: true,
      cancelText: '取消',
      extraFoot: '<button type="button" class="btn rp-import-back" id="rp-import-back">' + icon('back', 'sm') + '返回</button>' +
        '<button type="button" class="btn" id="rp-import-save" disabled>保存到订阅</button>' +
        '<button type="button" class="btn primary" id="rp-import-save-apply" disabled>保存并应用</button>',
      body:
        '<div id="rp-import-error" class="dialog-error" role="alert"></div>' +
        '<div class="enh-form-grid rp-import-top">' +
          '<div class="field"><label id="rp-import-target-label">目标订阅</label>' + ocSelectHTML('rp-import-target', targetDefault, targetOptions, 'rp-import-target-label') + '</div>' +
          '<div class="field"><label for="rp-import-name">规则集名称 / INI 名称前缀</label><input id="rp-import-name" type="text" value="Imported" placeholder="Imported" autocomplete="off"></div>' +
        '</div>' +
        '<div class="btn-group rp-src-tabs" id="rp-import-src-tabs" role="group" aria-label="规则来源">' +
          '<button type="button" class="on" data-src="file">文件</button>' +
          '<button type="button" data-src="link">链接</button>' +
          '<button type="button" data-src="text">粘贴文本</button>' +
        '</div>' +
        '<div id="rp-src-file" class="rp-src-pane">' +
          '<div class="field"><label for="rp-import-file">选择规则文件</label><input id="rp-import-file" type="file" accept=".yaml,.yml,.txt,.list,.ini,.conf,.mrs"><span class="hint">按内容识别格式（YAML / 文本列表 / ACL4SSR INI），单个文件最多 8 MiB。</span></div>' +
        '</div>' +
        '<div id="rp-src-link" class="rp-src-pane" hidden>' +
          '<div class="field"><label for="rp-import-url">规则集链接</label><input id="rp-import-url" type="url" placeholder="https://example.com/rules.yaml" autocomplete="off" spellcheck="false"><span class="hint">由后端代取，单个文件最多 8 MiB。</span></div>' +
        '</div>' +
        '<div id="rp-src-text" class="rp-src-pane" hidden>' +
          '<div class="field"><label for="rp-import-text">粘贴规则内容</label><textarea id="rp-import-text" class="code-editor rp-import-textarea" spellcheck="false" autocapitalize="off" autocomplete="off" placeholder="每行一条规则（DOMAIN-SUFFIX,example.com,DIRECT）或 YAML / ACL4SSR INI 内容"></textarea></div>' +
        '</div>' +
        '<div class="enh-form-grid rp-import-opts">' +
          '<div class="field"><label id="rp-import-policy-label">目标策略</label>' + ocSelectHTML('rp-import-policy', 'DIRECT', [{ value: 'DIRECT', label: '直接连接 (DIRECT)' }], 'rp-import-policy-label') + '</div>' +
          '<div class="field"><label id="rp-import-type-label">规则类型</label>' + ocSelectHTML('rp-import-type', 'auto', [{ value: 'auto', label: '自动识别' }, { value: 'domain', label: 'DOMAIN（域名列表）' }, { value: 'ipcidr', label: 'IPCIDR（网段列表）' }, { value: 'classical', label: 'Classical（完整规则）' }], 'rp-import-type-label') + '</div>' +
          '<div class="field"><label id="rp-import-mode-label">导入方式</label>' + ocSelectHTML('rp-import-mode', 'prepend', [{ value: 'prepend', label: '默认前置' }, { value: 'append', label: '追加到后置' }], 'rp-import-mode-label') + '</div>' +
        '</div>' +
        '<div class="rp-import-hint"><span class="hint">目标策略用于单个规则集（域名 / IP 网段列表）；完整规则和 INI 保留各自的策略。</span>' +
          '<button type="button" class="btn small primary" id="rp-import-preview-btn">' + icon('activity', 'sm') + '识别并预览</button></div>' +
        '<div id="rp-import-preview" class="rp-preview" hidden></div>',
      onOpen: function (dlg) {
        let sourceType = 'file';
        let preview = null;
        const backBtn = $('#rp-import-back', dlg);
        if (backBtn) backBtn.addEventListener('click', function () { renderRuleProvidersDialog(); });
        const errEl = $('#rp-import-error', dlg);
        const saveBtn = $('#rp-import-save', dlg);
        const saveApplyBtn = $('#rp-import-save-apply', dlg);
        const previewEl = $('#rp-import-preview', dlg);
        const setError = function (msg) {
          if (errEl) errEl.textContent = msg || '';
        };
        const resetPreview = function () {
          preview = null;
          if (previewEl) { previewEl.hidden = true; previewEl.innerHTML = ''; }
          if (saveBtn) saveBtn.disabled = true;
          if (saveApplyBtn) saveApplyBtn.disabled = true;
        };
        const optChanged = function () { resetPreview(); setError(''); };
        const targetSel = initOcSelect(dlg, 'rp-import-target', targetOptions, async function (val) {
          resetPreview();
          const list = await loadRulePolicyList(val);
          if (policySel) policySel.setOptions(list);
        });
        const policySel = initOcSelect(dlg, 'rp-import-policy', [{ value: 'DIRECT', label: '直接连接 (DIRECT)' }], optChanged);
        const typeSel = initOcSelect(dlg, 'rp-import-type', [{ value: 'auto', label: '自动识别' }, { value: 'domain', label: 'DOMAIN（域名列表）' }, { value: 'ipcidr', label: 'IPCIDR（网段列表）' }, { value: 'classical', label: 'Classical（完整规则）' }], optChanged);
        const modeSel = initOcSelect(dlg, 'rp-import-mode', [{ value: 'prepend', label: '默认前置' }, { value: 'append', label: '追加到后置' }], optChanged);
        loadRulePolicyList(targetDefault).then(function (list) { if (policySel) policySel.setOptions(list); });
        const tabs = $$('#rp-import-src-tabs [data-src]', dlg);
        const panes = { file: $('#rp-src-file', dlg), link: $('#rp-src-link', dlg), text: $('#rp-src-text', dlg) };
        const setSource = function (src) {
          sourceType = src === 'link' ? 'link' : src === 'text' ? 'text' : 'file';
          tabs.forEach(function (b) { b.classList.toggle('on', b.dataset.src === sourceType); });
          Object.keys(panes).forEach(function (k) { if (panes[k]) panes[k].hidden = k !== sourceType; });
          resetPreview();
        };
        tabs.forEach(function (b) { b.addEventListener('click', function () { setSource(b.dataset.src); }); });
        ['rp-import-name', 'rp-import-file', 'rp-import-url', 'rp-import-text'].forEach(function (id) {
          const el = $('#' + id, dlg);
          if (el) {
            el.addEventListener('input', function () { resetPreview(); setError(''); });
            el.addEventListener('change', function () { resetPreview(); setError(''); });
          }
        });
        const rerenderPreview = function () {
          if (!preview || !previewEl) return;
          const modeLabel = modeSel ? (modeSel.getValue() === 'append' ? '追加到后置' : '前置') : '前置';
          const lines = preview.rules.slice(0, 80);
          previewEl.hidden = false;
          previewEl.innerHTML =
            '<div class="rp-preview-head"><span class="lang-badge">' + esc(preview.format.toUpperCase()) + '</span><strong>' + preview.rules.length + ' 条规则</strong><span class="cell-sub">' + esc(preview.behavior) + ' · ' + esc(modeLabel) + '</span></div>' +
            (preview.warnings.length ? '<div class="rp-preview-warn">' + preview.warnings.map(esc).join('<br>') + '</div>' : '') +
            '<pre class="rp-preview-code">' + esc(lines.join('\n')) + (preview.rules.length > lines.length ? '\n… 其余 ' + (preview.rules.length - lines.length) + ' 条将在保存时一并导入' : '') + '</pre>';
        };
        const doPreview = async function () {
          setError('');
          resetPreview();
          const btn = $('#rp-import-preview-btn', dlg);
          if (btn) btn.disabled = true;
          try {
            let content = '';
            let fileName = '';
            if (sourceType === 'file') {
              const input = $('#rp-import-file', dlg);
              const file = input && input.files && input.files[0];
              if (!file) throw new Error('请选择规则文件');
              if (file.size > 8 * 1024 * 1024) throw new Error('规则文件不能超过 8 MiB');
              fileName = file.name || '';
              content = await file.text();
            } else if (sourceType === 'link') {
              const url = ($('#rp-import-url', dlg) || {}).value.trim();
              if (!url) throw new Error('请填写规则集链接');
              const res = await api('/api/rule-providers/fetch', { method: 'POST', body: { url: url } });
              content = (res && res.content) || '';
              try { fileName = new URL(url).pathname.split('/').pop() || ''; } catch (e) { fileName = ''; }
            } else {
              content = ($('#rp-import-text', dlg) || {}).value || '';
              if (!content.trim()) throw new Error('请粘贴规则内容');
            }
            preview = parseImportedRuleContent(content, {
              fileName: fileName,
              policy: policySel ? policySel.getValue() : 'DIRECT',
              ruleType: typeSel ? typeSel.getValue() : 'auto'
            });
            rerenderPreview();
            if (saveBtn) saveBtn.disabled = false;
            if (saveApplyBtn) saveApplyBtn.disabled = false;
          } catch (err) {
            setError((err && err.message) || '识别规则集失败');
          } finally {
            if (btn) btn.disabled = false;
          }
        };
        const previewBtn = $('#rp-import-preview-btn', dlg);
        if (previewBtn) previewBtn.addEventListener('click', doPreview);
        const saveImport = async function (apply) {
          if (!preview) return;
          const name = (($('#rp-import-name', dlg) || {}).value || '').trim();
          if (!name) { setError('请填写规则集名称'); return; }
          const profile = targetSel ? targetSel.getValue() : targetDefault;
          const mode = modeSel ? modeSel.getValue() : 'prepend';
          if (saveBtn) saveBtn.disabled = true;
          if (saveApplyBtn) saveApplyBtn.disabled = true;
          setError('');
          try {
            const data = await fetchEnhancementData(profile);
            const draft = normalizeEnhancement(data && data.enhancement);
            if ((draft.rule_sets || []).some(function (rs) { return rs.name === name; })) {
              throw new Error('已存在同名导入规则集「' + name + '」，请更换名称或先删除原规则集');
            }
            draft.rule_sets = (draft.rule_sets || []).concat([{
              name: name, behavior: preview.behavior, format: preview.format, mode: mode,
              source: sourceType, rules: preview.rules, created_at: new Date().toISOString()
            }]);
            const res = await api('/api/profiles/' + encodeURIComponent(profile) + '/enhancement', { method: 'PUT', body: draft });
            showWarnings(res && res.warnings);
            if (apply) {
              const act = await api('/api/profiles/' + encodeURIComponent(profile) + '/activate', { method: 'POST' });
              showWarnings(act && act.warnings);
              toast('已导入规则集「' + name + '」并应用 ' + profileDisplayName(profile), 'ok', 3200);
            } else {
              toast('已保存规则集「' + name + '」到订阅增强 ' + profileDisplayName(profile), 'ok', 3200);
            }
            await Promise.all([
              refreshStatus(true).catch(function () {}),
              loadProfiles().catch(function () {}),
              loadSubscriptions().catch(function () {})
            ]);
            updateChrome();
            await loadRulesData().catch(function () {});
            if (route.page === 'panel') renderPanelBody();
            renderRuleProvidersDialog();
          } catch (err) {
            setError((err && err.message) || '保存规则集失败');
            if (saveBtn) saveBtn.disabled = false;
            if (saveApplyBtn) saveApplyBtn.disabled = false;
          }
        };
        if (saveBtn) saveBtn.addEventListener('click', function () { saveImport(false); });
        if (saveApplyBtn) saveApplyBtn.addEventListener('click', function () { saveImport(true); });
      }
    });
  }


  // ---------- 日志 ----------

  let logsTimer = null;
  let logsLoading = false;

  function stopLogsTimer() {
    if (logsTimer) { clearInterval(logsTimer); logsTimer = null; }
  }

  // 日志词法高亮：按 URL / 域名 / IP / 协议标签 / 方法 / 路径 / 耗时 / 关键字 / 策略着色
  const LOG_TOKEN_RE = /https?:\/\/[^\s"'<>]+|(?:[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z]{2,24}(?::\d{1,5})?|(?:\d{1,3}\.){3}\d{1,3}(?::\d{1,5})?|\[(?:TCP|UDP|DNS|TUN|HTTP|HTTPS|SOCKS5?)\]|-->|\b(?:GET|POST|PUT|DELETE|PATCH|HEAD|OPTIONS)\b|\b\d+(?:\.\d+)?\s?(?:ms|µs|us|ns|s)\b|\b(?:error|failed|failure|fatal|panic|timeout|refused|warn|warning)\b|失败|错误|异常|超时|拒绝|警告|\b(?:match|using)\b|\b(?:DIRECT|REJECT|REJECT-DROP|REJECT-TINYGIF|PASS)\b|\/api\/[A-Za-z0-9_\/\-]+/gi;

  function logTokenClass(tok) {
    if (/^https?:\/\//i.test(tok)) return 'lg-url';
    if (tok.charAt(0) === '[') return 'lg-proto';
    if (tok === '-->') return 'lg-arrow';
    if (/^(GET|POST|PUT|DELETE|PATCH|HEAD|OPTIONS)$/i.test(tok)) return 'lg-method';
    if (/^\d+(?:\.\d+)?\s?(?:ms|µs|us|ns|s)$/i.test(tok)) return 'lg-dur';
    if (/^(error|failed|failure|fatal|panic|timeout|refused)$/i.test(tok) || /^(失败|错误|异常|超时|拒绝)$/.test(tok)) return 'lg-bad';
    if (/^(warn|warning)$/i.test(tok) || tok === '警告') return 'lg-warnkw';
    if (/^(match|using)$/i.test(tok)) return 'lg-kw';
    if (/^(DIRECT|REJECT|REJECT-DROP|REJECT-TINYGIF|PASS)$/.test(tok)) return /^REJECT/.test(tok) ? 'lg-policy reject' : 'lg-policy';
    if (/^\/api\//.test(tok)) return 'lg-path';
    if (/^\d{1,3}(?:\.\d{1,3}){3}/.test(tok)) return 'lg-ip';
    // 配置 / 日志 / 数据文件名不做域名高亮
    if (/\.(?:log|yaml|yml|json|dat|mmdb|mrs|conf|sock|pid|sh|go|txt|out)(?::\d+)?$/i.test(tok)) return '';
    return 'lg-host';
  }

  function logHighlightText(text) {
    let out = '';
    let last = 0;
    let m;
    LOG_TOKEN_RE.lastIndex = 0;
    while ((m = LOG_TOKEN_RE.exec(text))) {
      if (m.index > last) out += esc(text.slice(last, m.index));
      const cls = logTokenClass(m[0]);
      out += cls ? '<span class="' + cls + '">' + esc(m[0]) + '</span>' : esc(m[0]);
      last = m.index + m[0].length;
    }
    if (last < text.length) out += esc(text.slice(last));
    return out;
  }

  function fmtLogTime(ts) {
    // 2026-12-28T22:46:26.897878407+08:00 → 2026-12-28 22:46:26.897
    const m = /^(\d{4}-\d{2}-\d{2})T(\d{2}:\d{2}:\d{2})(?:\.(\d+))?/.exec(ts);
    if (!m) return ts;
    return m[1] + ' ' + m[2] + (m[3] ? '.' + m[3].slice(0, 3) : '');
  }

  function logLineHTML(line) {
    const raw = String(line == null ? '' : line);
    // mihomo logfmt：time="..." level=info msg="..."
    let m = /^time="([^"]+)"\s+level=([A-Za-z]+)\s+msg="([\s\S]*)"$/.exec(raw);
    if (m) {
      const lv = m[2].toLowerCase();
      const lvCls = (lv === 'warning' || lv === 'warn') ? 'warn' : ((lv === 'error' || lv === 'fatal' || lv === 'panic') ? 'err' : (lv === 'debug' ? 'debug' : 'info'));
      const lvText = lv === 'warning' ? 'WARN' : lv.toUpperCase();
      return '<span class="lg-ts" title="' + esc(m[1]) + '">' + esc(fmtLogTime(m[1])) + '</span>' +
        '<span class="lg-lvl ' + lvCls + '">' + esc(lvText) + '</span>' +
        '<span class="lg-msg">' + logHighlightText(m[3]) + '</span>';
    }
    // 服务日志 / 生命周期脚本：2026/12/28 22:41:10 或 2026-12-28 22:41:10 [main] ...
    let prefix = '';
    let body = raw;
    m = /^(\d{4}[\/-]\d{2}[\/-]\d{2}[ T]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?)\s+([\s\S]*)$/.exec(raw);
    if (m) {
      prefix = '<span class="lg-ts">' + esc(m[1]) + '</span>';
      body = m[2];
    }
    const tag = /^(\[[^\]]+\])\s+([\s\S]*)$/.exec(body);
    if (tag) {
      prefix += '<span class="lg-tag">' + esc(tag[1]) + '</span> ';
      body = tag[2];
    }
    return prefix + '<span class="lg-msg">' + logHighlightText(body) + '</span>';
  }

  function logLineLevel(line) {
    const raw = String(line == null ? '' : line);
    const lf = /^time="[^"]+"\s+level=([A-Za-z]+)/.exec(raw);
    if (lf) {
      const lv = lf[1].toLowerCase();
      if (lv === 'error' || lv === 'fatal' || lv === 'panic') return 'err';
      if (lv === 'warning' || lv === 'warn') return 'warn';
      return '';
    }
    if (/\b(ERROR|FATAL|PANIC)\b/i.test(raw)) return 'err';
    if (/\b(WARN|WARNING)\b/i.test(raw)) return 'warn';
    if (/\b(error|fatal|panic|failed|failure|refused|timeout)\b/i.test(raw) || /失败|错误|异常|超时|拒绝/.test(raw)) return 'err';
    if (/\b(warn|warning)\b/i.test(raw) || /警告|重试/.test(raw)) return 'warn';
    return '';
  }

  function playLogViewEnter() {
    const view = $('#log-view');
    if (!view) return;
    view.classList.remove('view-enter');
    void view.offsetWidth;
    view.classList.add('view-enter');
  }

  function renderLogs() {
    const page = $('#page');
    if (!page) return;
    const lineOptions = [100, 200, 500, 1000].map(function (n) {
      return { value: String(n), label: n + ' 行' };
    });
    page.innerHTML =
      '<div class="log-toolbar">' +
        '<div class="btn-group icons" role="group" aria-label="日志来源">' +
          '<button type="button" class="' + (state.logsSource === 'core' ? 'on' : '') + '" data-action="logs-source" data-source="core" title="内核日志" aria-label="内核日志" aria-pressed="' + (state.logsSource === 'core') + '">' + icon('cpu', 'sm') + '</button>' +
          '<button type="button" class="' + (state.logsSource === 'server' ? 'on' : '') + '" data-action="logs-source" data-source="server" title="服务日志" aria-label="服务日志" aria-pressed="' + (state.logsSource === 'server') + '">' + icon('profiles', 'sm') + '</button>' +
        '</div>' +
        '<span class="inline-field"><span>行数</span>' + ocSelectHTML('logs-lines', String(state.logsLines), lineOptions, null, '日志行数') + '</span>' +
        '<div class="btn-group icons" role="group" aria-label="日志显示选项">' +
          '<button type="button" class="' + (state.logsWrap !== false ? 'on' : '') + '" data-action="logs-wrap" aria-pressed="' + (state.logsWrap !== false) + '" title="自动换行：开启后自动折行显示长日志，关闭后单行显示并可横向滚动" aria-label="自动换行">' + icon('wrap', 'sm') + '</button>' +
          '<button type="button" class="' + (state.logsAuto ? 'on' : '') + '" data-action="logs-auto" aria-pressed="' + (state.logsAuto) + '" title="自动刷新：每 2 秒自动刷新日志" aria-label="自动刷新">' + icon('clock', 'sm') + '</button>' +
        '</div>' +
        '<span class="spacer"></span>' +
        '<button class="btn icon small" type="button" data-action="logs-download" title="下载日志（合并内核 / 服务 / 辅助组件日志）" aria-label="下载日志">' + icon('download', 'sm') + '</button>' +
        '<button class="btn icon small" type="button" data-action="logs-generate" id="logs-generate-btn" title="生成调试日志（系统环境 / 配置 / 内核 / GEO / 最近日志）" aria-label="生成调试日志">' + icon('bug', 'sm') + '</button>' +
        '<button class="btn icon small" type="button" data-action="logs-refresh" title="刷新日志" aria-label="刷新日志">' + icon('refresh', 'sm') + '</button>' +
      '</div>' +
      '<div class="log-view' + (state.logsWrap === false ? ' nowrap' : '') + '" id="log-view" role="log" aria-live="off" tabindex="0"><div class="log-line dim">正在加载日志…</div></div>';

    const view = $('#log-view');
    if (view) {
      view.addEventListener('scroll', function () {
        const nearBottom = view.scrollHeight - view.scrollTop - view.clientHeight < 48;
        state.logsFollow = nearBottom;
      });
    }
    initOcSelect(page, 'logs-lines', lineOptions, function (val) {
      state.logsLines = Number(val) || 200;
      state.logsFollow = true;
      if (route.page === 'logs') loadLogs();
    });
    loadLogs();
    stopLogsTimer();
    logsTimer = setInterval(function () {
      if (document.hidden || !state.logsAuto || route.page !== 'logs') return;
      loadLogs();
    }, 2000);
  }

  function fileStampNow() {
    const d = new Date();
    const p = function (n) { return String(n).padStart(2, '0'); };
    return d.getFullYear() + p(d.getMonth() + 1) + p(d.getDate()) + '-' + p(d.getHours()) + p(d.getMinutes()) + p(d.getSeconds());
  }

  async function downloadLogs() {
    try {
      const res = await fetch(BASE + '/api/logs/download?lines=' + encodeURIComponent(state.logsLines), { headers: { Accept: 'text/plain' } });
      const text = await res.text();
      if (!res.ok) {
        let msg = '下载日志失败（HTTP ' + res.status + '）';
        try {
          const d = JSON.parse(text);
          if (d && (d.error || d.message)) msg = d.error || d.message;
        } catch (e) { /* 非 JSON 错误响应 */ }
        throw new Error(msg);
      }
      let filename = 'openclash-logs-' + fileStampNow() + '.log';
      const cd = res.headers.get('Content-Disposition') || '';
      const m = /filename="?([^";]+)"?/i.exec(cd);
      if (m) filename = m[1];
      saveTextFile(filename, text, 'text/plain;charset=utf-8');
      toast('日志已开始下载：' + filename, 'ok', 2600);
    } catch (err) {
      toast((err && err.message) || '下载日志失败', 'error', 9000);
    }
  }

  async function generateDebugLogs() {
    const btn = $('#logs-generate-btn');
    if (btn) {
      btn.disabled = true;
      btn.classList.add('busy');
    }
    try {
      const res = await fetch(BASE + '/api/logs/debug', { method: 'POST', headers: { Accept: 'application/json' } });
      const data = await res.json().catch(function () { return null; });
      if (!res.ok) throw new Error((data && (data.error || data.message)) || ('生成调试日志失败（HTTP ' + res.status + '）'));
      const content = (data && data.content) || '';
      const filename = (data && data.filename) || ('openclash-debug-' + fileStampNow() + '.md');
      openDialog({
        title: '生成的调试日志',
        sub: '已汇总系统环境、应用设置、内核 / GEO / TUN / 系统代理状态与最近日志；代理节点、订阅提供者与密钥已过滤，IPv4 地址已部分脱敏。',
        xl: true,
        body:
          '<div class="file-modal-bar">' +
            '<span class="lang-badge">Markdown</span>' +
            '<span class="monaco-status">只读预览</span>' +
            '<span class="hint">' + esc(filename) + ' · ' + esc(fmtBytes((data && data.size) || content.length)) + '</span>' +
          '</div>' +
          '<div id="monaco-host" class="monaco-host"><div class="loading-row">正在加载 Monaco 编辑器…</div></div>',
        extraFoot: '<button type="button" class="btn" id="debug-log-download">' + icon('download', 'sm') + '下载调试日志</button>',
        cancelText: '关闭',
        hideConfirm: true,
        onOpen: async function (dlg) {
          const dl = $('#debug-log-download', dlg);
          if (dl) dl.addEventListener('click', function () { saveTextFile(filename, content, 'text/markdown;charset=utf-8'); });
          const host = $('#monaco-host', dlg);
          try {
            const monaco = await loadMonacoEditor();
            if (!dlg.open || !host || !document.body.contains(host)) return;
            host.innerHTML = '';
            state.modalEditor = createMonaco(monaco, host, content, 'markdown', { readOnly: true });
          } catch (err) {
            if (host) host.innerHTML = '<pre class="modal-pre" style="margin:0;border:0;height:100%;max-height:none">' + esc(content) + '</pre>';
            toast('Monaco 编辑器加载失败，已使用纯文本预览', 'error', 8000);
          }
        }
      });
    } catch (err) {
      toast((err && err.message) || '生成调试日志失败', 'error', 9000);
    } finally {
      if (btn) {
        btn.disabled = false;
        btn.classList.remove('busy');
      }
    }
  }

  async function loadLogs() {
    if (logsLoading || route.page !== 'logs') return;
    logsLoading = true;
    try {
      const data = await api('/api/logs?source=' + encodeURIComponent(state.logsSource) + '&lines=' + encodeURIComponent(state.logsLines));
      const view = $('#log-view');
      if (!view || route.page !== 'logs') return;
      const lines = (data && data.lines) || [];
      const nearBottom = view.scrollHeight - view.scrollTop - view.clientHeight < 48;
      const shouldFollow = state.logsFollow || nearBottom;
      view.textContent = '';
      if (!lines.length) {
        const empty = document.createElement('div');
        empty.className = 'log-line dim';
        empty.textContent = '暂无日志';
        view.appendChild(empty);
      } else {
        const frag = document.createDocumentFragment();
        lines.forEach(function (line) {
          const div = document.createElement('div');
          const lv = logLineLevel(line);
          div.className = 'log-line' + (lv ? ' ' + lv : '');
          div.innerHTML = logLineHTML(line);
          frag.appendChild(div);
        });
        view.appendChild(frag);
      }
      if (shouldFollow) view.scrollTop = view.scrollHeight;
    } catch (err) {
      const view = $('#log-view');
      if (view) {
        view.textContent = '';
        const div = document.createElement('div');
        div.className = 'log-line err';
        div.innerHTML = logHighlightText((err && err.message) || '读取日志失败');
        view.appendChild(div);
      }
    } finally {
      logsLoading = false;
    }
  }

  // ---------- 覆写 ----------

  const OW_DNS_GROUPS = ['nameserver', 'fallback', 'default-nameserver', 'proxy-server-nameserver'];
  const OW_DNS_GROUP_OPTIONS = [
    { value: 'nameserver', label: '主 DNS（nameserver）' },
    { value: 'fallback', label: '回退 DNS（fallback）' },
    { value: 'default-nameserver', label: '默认 DNS（default-nameserver）' },
    { value: 'proxy-server-nameserver', label: '代理服务器 DNS（proxy-server-nameserver）' }
  ];

  function owDnsGroupLabel(group) {
    const item = OW_DNS_GROUP_OPTIONS.find(function (o) { return o.value === group; });
    return item ? item.label : group;
  }
  const OW_DNS_TYPE_OPTIONS = [
    { value: 'udp', label: 'UDP' },
    { value: 'tcp', label: 'TCP' },
    { value: 'tls', label: 'TLS' },
    { value: 'https', label: 'HTTPS' },
    { value: 'quic', label: 'QUIC' },
    { value: 'h3', label: 'H3' },
    { value: 'raw', label: '保持原样' }
  ];

  function owFindDnsRow(id) {
    return (state.overwrite.servers || []).find(function (s) { return s._id === id; });
  }

  function owRenderDnsTabs() {
    const tabs = $('#ow-dns-tabs');
    if (!tabs) return;
    const servers = state.overwrite.servers || [];
    const active = state.overwrite.activeGroup || 'nameserver';
    tabs.innerHTML = OW_DNS_GROUPS.map(function (g) {
      const count = servers.filter(function (x) { return (x.group || 'nameserver') === g; }).length;
      const on = g === active;
      return '<button type="button" role="tab" aria-selected="' + (on ? 'true' : 'false') + '" class="ow-dns-tab' + (on ? ' active' : '') + '" data-ow-dns-group="' + g + '">' + esc(owDnsGroupLabel(g)) + '<span class="ow-dns-tab-count">' + count + '</span></button>';
    }).join('');
  }

  function owRenderDnsTable() {
    const tbody = $('#ow-dns-tbody');
    if (!tbody) return;
    const group = state.overwrite.activeGroup || 'nameserver';
    const rows = (state.overwrite.servers || []).filter(function (x) { return (x.group || 'nameserver') === group; });
    if (!rows.length) {
      tbody.innerHTML = '<tr class="ow-dns-empty"><td colspan="10">当前分组暂无 DNS 服务器，点击“新增服务器”添加；留空则保持配置原值。</td></tr>';
    } else {
      tbody.innerHTML = rows.map(function (row, idx) {
        const typ = row.type || 'udp';
        const typeOpts = OW_DNS_TYPE_OPTIONS.some(function (o) { return o.value === typ; }) ? OW_DNS_TYPE_OPTIONS : OW_DNS_TYPE_OPTIONS.concat([{ value: typ, label: typ }]);
        return '<tr data-ow-dns-id="' + row._id + '">' +
          '<td class="ow-dns-idx" data-label="序号">' + (idx + 1) + '</td>' +
          '<td class="ow-dns-center" data-label="启用"><input type="checkbox" class="check" data-ow-dns-field="enabled" aria-label="启用"' + (row.enabled ? ' checked' : '') + '></td>' +
          '<td data-label="服务器分组">' + ocSelectHTML('ow-dns-group-' + row._id, row.group || group, OW_DNS_GROUP_OPTIONS, null, '服务器分组') + '</td>' +
          '<td data-label="服务器地址"><input type="text" data-ow-dns-field="address" value="' + esc(row.address || '') + '" placeholder="114.114.114.114 / doh.pub/dns-query" autocomplete="off" spellcheck="false"></td>' +
          '<td data-label="服务器端口"><input type="text" data-ow-dns-field="port" value="' + esc(row.port || '') + '" placeholder="可选" inputmode="numeric" autocomplete="off"></td>' +
          '<td data-label="服务器类型">' + ocSelectHTML('ow-dns-type-' + row._id, typ, typeOpts, null, '服务器类型') + '</td>' +
          '<td class="ow-dns-center" data-label="禁用 IPv6"><input type="checkbox" class="check" data-ow-dns-field="disable_ipv6" aria-label="禁用 IPv6"' + (row.disable_ipv6 ? ' checked' : '') + '></td>' +
          '<td data-label="排序"><div class="ow-dns-sort">' +
            '<button type="button" class="icon-btn" data-ow-dns-action="up" title="上移" aria-label="上移"' + (idx === 0 ? ' disabled' : '') + '>' + icon('arrowUp', 'sm') + '</button>' +
            '<button type="button" class="icon-btn" data-ow-dns-action="down" title="下移" aria-label="下移"' + (idx === rows.length - 1 ? ' disabled' : '') + '>' + icon('arrowDown', 'sm') + '</button>' +
          '</div></td>' +
          '<td data-label="编辑"><button type="button" class="btn small" data-ow-dns-action="edit">编辑</button></td>' +
          '<td data-label="删除"><button type="button" class="btn small danger" data-ow-dns-action="delete">删除</button></td>' +
        '</tr>';
      }).join('');
      rows.forEach(function (row) {
        initOcSelect(tbody, 'ow-dns-group-' + row._id, OW_DNS_GROUP_OPTIONS, function (val) {
          const target = owFindDnsRow(row._id);
          if (!target) return;
          target.group = val;
          owRenderDnsTable();
          if (val !== state.overwrite.activeGroup) toast('已移动到分组 ' + owDnsGroupLabel(val), 'info', 2000);
        });
        const typ = row.type || 'udp';
        const typeOpts = OW_DNS_TYPE_OPTIONS.some(function (o) { return o.value === typ; }) ? OW_DNS_TYPE_OPTIONS : OW_DNS_TYPE_OPTIONS.concat([{ value: typ, label: typ }]);
        initOcSelect(tbody, 'ow-dns-type-' + row._id, typeOpts, function (val) {
          const target = owFindDnsRow(row._id);
          if (target) target.type = val;
        });
      });
    }
    owRenderDnsTabs();
  }

  async function loadOverwrite() {
    const data = await api('/api/overwrite');
    state.overwrite.data = data || {};
    state.overwrite.servers = ((data && data.dns_servers) || []).map(function (s) {
      return Object.assign({ _id: ++state.overwrite.dnsSeq }, s);
    });
    if (OW_DNS_GROUPS.indexOf(state.overwrite.activeGroup) < 0) state.overwrite.activeGroup = 'nameserver';
    return state.overwrite.data;
  }

  function renderOverwrite() {
    const page = $('#page');
    if (!page) return;
    page.innerHTML =
      '<div class="page-head">' +
        '<div class="page-head-actions"><button class="btn" type="button" data-action="runtime-preview">' + icon('profiles', 'sm') + '运行配置预览</button></div>' +
      '</div>' +
      overwriteFormHTML();
    initOverwriteForm();
  }

  function disposeOverwriteEditors() {
    const ow = state.overwrite;
    if (!ow) return;
    ow.yamlLoadSeq = (ow.yamlLoadSeq || 0) + 1;
    if (Array.isArray(ow.editorDisposables)) {
      ow.editorDisposables.forEach(function (d) { try { d.dispose(); } catch (e) { /* 忽略 */ } });
      ow.editorDisposables = [];
    }
    if (ow.editors) {
      Object.keys(ow.editors).forEach(function (id) {
        try { ow.editors[id].dispose(); } catch (e) { /* 忽略 */ }
      });
      ow.editors = {};
    }
  }

  async function initOverwriteYamlEditors() {
    const page = $('#page');
    const mounts = page ? $$('.ow-yaml-mount', page) : [];
    if (!mounts.length) return;
    const seq = (state.overwrite.yamlLoadSeq || 0) + 1;
    state.overwrite.yamlLoadSeq = seq;
    let monaco;
    try {
      monaco = await loadMonacoEditor();
    } catch (err) {
      if (seq !== state.overwrite.yamlLoadSeq) return;
      mounts.forEach(function (mount) {
        const id = mount.dataset.owYamlMount;
        const status = $('#ow-yaml-status-' + id);
        if (status) { status.classList.remove('ok', 'warn'); status.classList.add('err'); status.textContent = '编辑器加载失败，使用普通文本框'; }
      });
      toast('Monaco 编辑器加载失败，已回退为普通文本框', 'error', 6000);
      return;
    }
    if (seq !== state.overwrite.yamlLoadSeq) return;
    mounts.forEach(function (mount) {
      if ($('.monaco-host', mount)) return;
      const id = mount.dataset.owYamlMount;
      const ta = $('#' + id, mount);
      if (!ta) return;
      const host = document.createElement('div');
      host.className = 'monaco-host ow-yaml-host';
      mount.appendChild(host);
      ta.style.display = 'none';
      const editor = createMonaco(monaco, host, ta.value || '', 'yaml');
      editor.updateOptions({ scrollBeyondLastLine: false, fontSize: 13, lineHeight: 20, padding: { top: 8, bottom: 8 } });
      state.overwrite.editors[id] = editor;
      attachYamlValidation(monaco, editor, document, 'ow-yaml-status-' + id, mount.dataset.owYamlMode || 'dns-policy', state.overwrite.editorDisposables);
    });
    $$('[data-ow-yaml-format]', page).forEach(function (btn) {
      if (btn.dataset.owYamlBound) return;
      btn.dataset.owYamlBound = '1';
      btn.addEventListener('click', async function () {
        const id = btn.dataset.owYamlFormat;
        const ed = state.overwrite.editors && state.overwrite.editors[id];
        const ta = document.getElementById(id);
        const content = ed ? String(ed.getValue() || '') : (ta ? ta.value : '');
        if (!content.trim()) { toast('内容为空，无需格式化', 'info', 2200); return; }
        try {
          const res = await api('/api/yaml/format', { method: 'POST', body: { content: content, mode: 'pretty' } });
          const text = (res && typeof res.content === 'string') ? res.content : content;
          if (ed) {
            const model = ed.getModel();
            if (model) model.pushEditOperations([], [{ range: model.getFullModelRange(), text: text }], function () { return null; });
          } else if (ta) ta.value = text;
        } catch (err) {
          toast((err && err.message) || '格式化失败', 'error', 6000);
        }
      });
    });
  }

  function initOverwriteForm() {
    const page = $('#page');
    if (!page) return;
    const modeSel = initOcSelect(page, 'ow-fake-filter-mode', [
      { value: 'blacklist', label: '黑名单（列表内域名不使用 Fake-IP）' },
      { value: 'whitelist', label: '白名单（仅列表内域名使用 Fake-IP）' },
      { value: 'rule', label: '规则模式（按规则表达式匹配）' }
    ], null);
    initOcSelect(page, 'ow-dns-enhanced', [
      { value: '', label: '跟随配置' },
      { value: 'fake-ip', label: 'Fake IP（fake-ip）' },
      { value: 'redir-host', label: 'redir-host' }
    ], null);
    const masterSwitch = $('#ow-dns-enable');
    if (masterSwitch) masterSwitch.addEventListener('change', function () {
      const on = !!masterSwitch.checked;
      const card = masterSwitch.closest('.ow-master-card');
      if (card) card.classList.toggle('is-on', on);
      const badge = $('#ow-dns-enable-badge');
      if (badge) {
        badge.textContent = on ? '已开启 · 写入运行配置' : '已关闭 · 仅保存模板';
        badge.classList.toggle('on', on);
      }
    });
    initOverwriteYamlEditors();
    const mainTabs = $('#ow-dns-main-tabs');
    const panes = $$('.ow-dns-pane', page);
    const setDnsPane = function (name) {
      const valid = ['basic', 'servers', 'fakeip', 'fallback', 'hosts'];
      const tab = valid.indexOf(name) >= 0 ? name : 'basic';
      state.overwrite.dnsTab = tab;
      if (mainTabs) $$('[data-ow-dns-pane-tab]', mainTabs).forEach(function (b) {
        const on = b.dataset.owDnsPaneTab === tab;
        b.classList.toggle('active', on);
        b.setAttribute('aria-selected', on ? 'true' : 'false');
      });
      setTimeout(function () {
        Object.keys(state.overwrite.editors || {}).forEach(function (id) {
          try { state.overwrite.editors[id].layout(); } catch (e) { /* 忽略 */ }
        });
      }, 30);
      panes.forEach(function (p) {
        if (p.dataset.owDnsPane === 'basic') {
          p.hidden = tab !== 'basic';
        } else if (p.dataset.owDnsPane === 'servers') {
          p.hidden = tab !== 'servers';
        } else if (p.dataset.owDnsPane === 'fakeip') {
          p.hidden = tab !== 'fakeip';
        } else if (p.dataset.owDnsPane === 'fallback') {
          p.hidden = tab !== 'fallback';
        } else if (p.dataset.owDnsPane === 'hosts') {
          p.hidden = tab !== 'hosts';
        }
      });
    };
    if (mainTabs) mainTabs.addEventListener('click', function (ev) {
      const btn = ev.target.closest('[data-ow-dns-pane-tab]');
      if (!btn) return;
      setDnsPane(btn.dataset.owDnsPaneTab || 'basic');
    });
    setDnsPane(state.overwrite.dnsTab || 'basic');
    // DNS 覆写总开关只控制是否写入运行配置，关闭时仍可编辑并保存 DNS 模板
    owRenderDnsTabs();
    owRenderDnsTable();
    const tabs = $('#ow-dns-tabs');
    if (tabs) tabs.addEventListener('click', function (ev) {
      const btn = ev.target.closest('[data-ow-dns-group]');
      if (!btn) return;
      state.overwrite.activeGroup = btn.dataset.owDnsGroup || 'nameserver';
      owRenderDnsTable();
    });
    const addBtn = $('#ow-dns-add-btn');
    if (addBtn) addBtn.addEventListener('click', function () {
      const group = state.overwrite.activeGroup || 'nameserver';
      const row = { _id: ++state.overwrite.dnsSeq, enabled: true, group: group, address: '', port: '', type: 'udp', disable_ipv6: false };
      state.overwrite.servers = state.overwrite.servers || [];
      state.overwrite.servers.push(row);
      owRenderDnsTable();
      const input = document.querySelector('#ow-dns-tbody tr[data-ow-dns-id="' + row._id + '"] input[data-ow-dns-field="address"]');
      if (input) input.focus();
    });
    const tbody = $('#ow-dns-tbody');
    if (tbody) {
      tbody.addEventListener('input', function (ev) {
        const field = ev.target.dataset && ev.target.dataset.owDnsField;
        if (!field || field === 'enabled' || field === 'disable_ipv6') return;
        const tr = ev.target.closest('tr[data-ow-dns-id]');
        if (!tr) return;
        const row = owFindDnsRow(Number(tr.dataset.owDnsId));
        if (row) row[field] = ev.target.value;
      });
      tbody.addEventListener('change', function (ev) {
        const field = ev.target.dataset && ev.target.dataset.owDnsField;
        if (field !== 'enabled' && field !== 'disable_ipv6') return;
        const tr = ev.target.closest('tr[data-ow-dns-id]');
        if (!tr) return;
        const row = owFindDnsRow(Number(tr.dataset.owDnsId));
        if (row) row[field] = ev.target.checked;
      });
      tbody.addEventListener('click', function (ev) {
        const btn = ev.target.closest('[data-ow-dns-action]');
        if (!btn) return;
        const tr = btn.closest('tr[data-ow-dns-id]');
        if (!tr) return;
        const id = Number(tr.dataset.owDnsId);
        const row = owFindDnsRow(id);
        if (!row) return;
        const act = btn.dataset.owDnsAction;
        if (act === 'delete') {
          state.overwrite.servers = (state.overwrite.servers || []).filter(function (x) { return x._id !== id; });
          owRenderDnsTable();
          return;
        }
        if (act === 'edit') {
          const input = tr.querySelector('input[data-ow-dns-field="address"]');
          if (input) {
            input.focus();
            input.select();
            tr.classList.add('editing');
            setTimeout(function () { tr.classList.remove('editing'); }, 1300);
          }
          return;
        }
        if (act === 'up' || act === 'down') {
          const group = state.overwrite.activeGroup || 'nameserver';
          const all = state.overwrite.servers || [];
          const same = all.filter(function (x) { return (x.group || 'nameserver') === group; });
          const idx = same.indexOf(row);
          const other = same[idx + (act === 'up' ? -1 : 1)];
          if (!other) return;
          const ai = all.indexOf(row);
          const bi = all.indexOf(other);
          all[ai] = other;
          all[bi] = row;
          owRenderDnsTable();
        }
      });
    }
  }

  function overwriteFormHTML() {
    const d = state.overwrite.data || {};
    const joinLines = function (v) { return Array.isArray(v) ? v.join('\n') : ''; };
    const filterMode = d.dns_fake_ip_filter_mode === 'whitelist' ? 'whitelist' : d.dns_fake_ip_filter_mode === 'rule' ? 'rule' : 'blacklist';
    const filterModeOptions = [
      { value: 'blacklist', label: '黑名单（列表内域名不使用 Fake-IP）' },
      { value: 'whitelist', label: '白名单（仅列表内域名使用 Fake-IP）' },
      { value: 'rule', label: '规则模式（按规则表达式匹配）' }
    ];
    const dnsTabs = [
      ['basic', '基础设置'],
      ['servers', '解析服务器'],
      ['fakeip', 'Fake IP 与域名策略'],
      ['fallback', '回退过滤'],
      ['hosts', 'Hosts 映射']
    ];
    const flag = function (id, title, hint, checked) {
      return '<label class="ow-flag-card" for="' + id + '">' +
        '<span class="ow-flag-text"><strong>' + esc(title) + helpHTML(hint) + '</strong></span>' +
        '<input class="switch" id="' + id + '" type="checkbox"' + (checked ? ' checked' : '') + '>' +
      '</label>';
    };
    const yamlField = function (id, labelHtml, value, placeholder, cls) {
      return '<div class="field' + (cls ? ' ' + cls : '') + '">' +
        '<div class="ow-yaml-head"><label for="' + id + '">' + labelHtml + '</label>' +
          '<span class="ow-yaml-tools"><span class="lang-badge">YAML</span>' +
            '<button type="button" class="btn small" data-ow-yaml-format="' + id + '">格式化</button>' +
            '<span class="monaco-status" id="ow-yaml-status-' + id + '">语法检查中…</span>' +
          '</span>' +
        '</div>' +
        '<div class="ow-yaml-mount" data-ow-yaml-mount="' + id + '" data-ow-yaml-mode="dns-policy">' +
          '<textarea id="' + id + '" class="code-editor ow-textarea" spellcheck="false" autocomplete="off" wrap="off" placeholder="' + placeholder + '">' + esc(value || '') + '</textarea>' +
        '</div>' +
      '</div>';
    };
    const dnsPort = (state.settings && state.settings.dns_port) || 1053;
    return '<form id="overwrite-form" novalidate>' +
        '<section class="card ow-master-card' + (d.dns_enable ? ' is-on' : '') + '" id="ow-master-card">' +
          '<label class="ow-master-bar" for="ow-dns-enable">' +
            '<span class="switch-text">' +
              '<span class="ow-master-title">DNS 覆写总开关' + helpHTML('总开关控制下方全部 DNS 覆写项（基础设置、解析服务器、Fake IP 与域名策略、回退过滤、Hosts 映射）是否写入当前启动配置；关闭时只保存 DNS 模板，不写入运行配置。') +
                '<span class="ow-master-badge' + (d.dns_enable ? ' on' : '') + '" id="ow-dns-enable-badge">' + (d.dns_enable ? '已开启 · 写入运行配置' : '已关闭 · 仅保存模板') + '</span>' +
              '</span>' +
            '</span>' +
            '<input class="switch" id="ow-dns-enable" type="checkbox"' + (d.dns_enable ? ' checked' : '') + '>' +
          '</label>' +
        '</section>' +
        '<section class="card ow-card ow-dns-card">' +
          '<div class="ow-dns-main-tabs" id="ow-dns-main-tabs" role="tablist" aria-label="DNS 覆写分类">' +
            dnsTabs.map(function (t) {
              const on = (state.overwrite.dnsTab || 'basic') === t[0];
              return '<button type="button" role="tab" aria-selected="' + (on ? 'true' : 'false') + '" class="ow-dns-main-tab' + (on ? ' active' : '') + '" data-ow-dns-pane-tab="' + t[0] + '">' + esc(t[1]) + '</button>';
            }).join('') +
          '</div>' +
          '<div class="ow-dns-panes">' +
            '<div class="ow-dns-pane" data-ow-dns-pane="basic">' +
              '<div class="ow-grid">' +
                '<div class="field"><label for="ow-dns-listen">DNS 监听地址' + helpHTML('留空使用默认监听 127.0.0.1:' + dnsPort + '；开启 DNS 覆写后生效。') + '</label><input id="ow-dns-listen" type="text" value="' + esc(d.dns_listen || '') + '" placeholder="留空使用默认 127.0.0.1:' + esc(dnsPort) + '" autocomplete="off" spellcheck="false"></div>' +
                '<div class="field"><label id="ow-dns-enhanced-label">增强模式' + helpHTML('覆盖运行配置中的 DNS 增强模式；留空跟随当前配置（缺省 fake-ip）。') + '</label>' + ocSelectHTML('ow-dns-enhanced', d.dns_enhanced_mode || '', [{ value: '', label: '跟随配置' }, { value: 'fake-ip', label: 'Fake IP（fake-ip）' }, { value: 'redir-host', label: 'redir-host' }], 'ow-dns-enhanced-label') + '</div>' +
              '</div>' +
              '<div class="ow-flag-grid">' +
                flag('ow-dns-ipv6', 'IPv6 DNS 解析', '是否返回 AAAA 记录；与全局 IPv6 开关不同', d.dns_ipv6 !== false) +
                flag('ow-dns-prefer-h3', '优先使用 HTTP/3', 'DoH 优先尝试 HTTP/3', !!d.dns_prefer_h3) +
                flag('ow-dns-respect-rules', 'DNS 遵循路由规则', 'DNS 请求遵循路由规则（respect-rules）；开启时必须填写“代理服务器 DNS”（proxy-server-nameserver），避免解析循环', !!d.dns_respect_rules) +
              '</div>' +
            '</div>' +
            '<div class="ow-dns-pane" data-ow-dns-pane="servers" hidden>' +
              '<div class="ow-alert" role="note"><span class="ow-alert-icon">i</span><span>只注入“启用”的服务器；留空分组保持配置原值。支持 UDP / TCP / TLS / HTTPS / QUIC / H3，禁用 IPv6 会附加 <code>#disable-ipv6=true</code>；<code>proxy-server-nameserver</code> 分组用于解析代理节点 / 代理服务器域名。</span></div>' +
              '<div class="ow-dns-tabs-bar">' +
                '<div class="ow-dns-tabs" id="ow-dns-tabs" role="tablist" aria-label="DNS 服务器分组"></div>' +
                '<button type="button" class="btn small" id="ow-dns-add-btn">' + icon('plus', 'sm') + '新增服务器</button>' +
              '</div>' +
              '<div class="ow-dns-table-wrap" id="ow-dns-table-wrap">' +
                '<div class="table-wrap"><table class="rows ow-dns-table">' +
                  '<thead><tr><th>序号</th><th>启用</th><th>服务器分组</th><th>服务器地址</th><th>服务器端口</th><th>服务器类型</th><th>禁用 IPv6</th><th>排序</th><th>编辑</th><th>删除</th></tr></thead>' +
                  '<tbody id="ow-dns-tbody"></tbody>' +
                '</table></div>' +
              '</div>' +
            '</div>' +
            '<div class="ow-dns-pane" data-ow-dns-pane="fakeip" hidden>' +
              '<div class="ow-grid">' +
                '<div class="field"><label for="ow-dns-fakerange">Fake IP IPv4 范围（fake-ip-range）' + helpHTML('Fake-IP IPv4 地址池，mihomo 从该网段为域名分配虚拟 IP；留空保持原配置。') + '</label><input id="ow-dns-fakerange" type="text" value="' + esc(d.dns_fake_ip_range || '') + '" placeholder="198.18.0.1/16" autocomplete="off" spellcheck="false"></div>' +
                '<div class="field"><label for="ow-dns-fakerange6">Fake IP IPv6 范围（fake-ip-range6）' + helpHTML('Fake-IP IPv6 地址池，仅在使用 fake-ip 增强模式时生效；留空保持原配置。') + '</label><input id="ow-dns-fakerange6" type="text" value="' + esc(d.dns_fake_ip_range6 || '') + '" placeholder="fdfe:dcba:9876::1/64" autocomplete="off" spellcheck="false"></div>' +
              '</div>' +
              '<div class="ow-filter-box">' +
                '<div class="ow-filter-bar">' +
                  '<label class="ow-inline-switch" for="ow-fake-filter-enable">' +
                    '<input class="switch" id="ow-fake-filter-enable" type="checkbox"' + (d.dns_fake_ip_filter_enable ? ' checked' : '') + '>' +
                    '<span class="switch-text"><span>启用 Fake-IP 过滤' + helpHTML('控制 fake-ip-filter 与过滤模式是否注入；关闭时不修改配置中的过滤设置。') + '</span></span>' +
                  '</label>' +
                  '<div class="ow-filter-mode">' +
                    '<label id="ow-fake-filter-mode-label">过滤模式' + helpHTML('黑名单：列表内域名不使用 Fake-IP；白名单：仅列表内域名使用 Fake-IP；规则模式（rule）：列表按 mihomo 规则表达式匹配（fake-ip-filter-mode）。') + '</label>' +
                    ocSelectHTML('ow-fake-filter-mode', filterMode, filterModeOptions, 'ow-fake-filter-mode-label') +
                  '</div>' +
                '</div>' +
                '<div id="ow-filter-fields" class="ow-filter-fields">' +
                  '<div class="field"><label for="ow-dns-fakefilter">Fake-IP 过滤列表（追加并去重）' + helpHTML('按过滤模式生效：黑名单 / 白名单支持域名通配与 geosite 等写法，例如 +.lan、+.local、geosite:cn；规则模式填写规则表达式，例如 DOMAIN-SUFFIX,example.com、GEOSITE,cn。') + '</label><textarea id="ow-dns-fakefilter" class="code-editor ow-textarea" spellcheck="false" autocomplete="off" wrap="off" placeholder="+.lan&#10;+.local&#10;geosite:cn">' + esc(joinLines(d.dns_fake_ip_filter)) + '</textarea></div>' +
                '</div>' +
              '</div>' +
              '<div class="ow-filter-box">' +
                '<div class="ow-filter-bar">' +
                  '<label class="ow-inline-switch" for="ow-dns-direct-follow-policy">' +
                    '<input class="switch" id="ow-dns-direct-follow-policy" type="checkbox"' + (d.dns_direct_follow_policy ? ' checked' : '') + '>' +
                    '<span class="switch-text"><span>直连 DNS 遵循策略' + helpHTML('直连域名解析遵循 nameserver-policy（direct-nameserver-follow-policy）；需同时配置直连域名服务器。') + '</span></span>' +
                  '</label>' +
                '</div>' +
                '<div class="field"><label for="ow-dns-direct-ns">直连域名服务器' + helpHTML('直连出口域名解析服务器，支持 system 关键字，用逗号或换行分隔，例如 system, 223.6.6.6；写入 direct-nameserver。') + '</label><textarea id="ow-dns-direct-ns" class="code-editor ow-textarea" style="min-height:76px" spellcheck="false" autocomplete="off" wrap="off" placeholder="system, 223.6.6.6">' + esc((Array.isArray(d.dns_direct_nameserver) ? d.dns_direct_nameserver : []).join(', ')) + '</textarea></div>' +
                yamlField('ow-dns-nameserver-policy', '域名解析策略（nameserver-policy，YAML 映射）' + helpHTML('按域名 / geosite / rule-set 指定 DNS 服务器；值为单个地址或地址列表，例如 \'geosite:cn\': [223.5.5.5, 119.29.29.29]。'), d.dns_nameserver_policy || '', "&#x27;geosite:cn&#x27;:&#10;  - 223.5.5.5&#10;&#x27;+.example.com&#x27;: 1.1.1.1", '') +
              '</div>' +
              '<div class="ow-filter-box">' +
                '<div class="ow-filter-bar">' +
                  '<label class="ow-inline-switch" for="ow-dns-proxy-policy-enable">' +
                    '<input class="switch" id="ow-dns-proxy-policy-enable" type="checkbox"' + (d.dns_proxy_server_policy_enable ? ' checked' : '') + '>' +
                    '<span class="switch-text"><span>启用代理服务器 DNS 策略' + helpHTML('开启时才会把下方映射注入为 proxy-server-nameserver-policy；关闭时仅保存映射内容，不写入运行配置。开启前需在“解析服务器 → proxy-server-nameserver”配置代理服务器 DNS。') + '</span></span>' +
                  '</label>' +
                '</div>' +
                yamlField('ow-dns-proxy-policy', '代理服务器 DNS 策略（proxy-server-nameserver-policy，YAML 映射）' + helpHTML('为代理服务器域名解析按域名 / geosite / rule-set 指定 DNS 服务器，格式同 nameserver-policy；代理服务器 DNS 服务器列表请在“解析服务器 → proxy-server-nameserver”中配置。'), d.dns_proxy_server_policy || '', "&#x27;+.proxy.example&#x27;:&#10;  - 223.5.5.5", '') +
              '</div>' +
            '</div>' +
            '<div class="ow-dns-pane" data-ow-dns-pane="fallback" hidden>' +
              '<div class="ow-flag-grid">' +
                flag('ow-dns-fallback-enable', '启用回退过滤', '被判定为污染的解析结果改用 fallback DNS 重新解析', !!d.dns_fallback_filter_enable) +
                flag('ow-dns-fallback-lazy', '回退延迟查询', '先判断 nameserver 结果是否满足回退条件，再查询 fallback', !!d.dns_fallback_lazy_query) +
              '</div>' +
              '<label class="ow-flag-card ow-flag-wide" for="ow-dns-fallback-geoip">' +
                '<span class="ow-flag-text"><strong>启用 GeoIP 过滤</strong><span class="hint">结果不属于指定国家 IP 时采用 fallback DNS 重新解析</span></span>' +
                '<input class="switch" id="ow-dns-fallback-geoip" type="checkbox"' + (d.dns_fallback_filter_geoip !== false ? ' checked' : '') + '>' +
              '</label>' +
              '<div class="ow-inline-field">' +
                '<label for="ow-dns-fallback-geoip-code">GeoIP 国家代码' + helpHTML('GeoIP 过滤使用的国家代码，非该国家 IP 视为污染；默认 CN。') + '</label>' +
                '<input id="ow-dns-fallback-geoip-code" type="text" value="' + esc(d.dns_fallback_filter_geoip_code || 'CN') + '" placeholder="CN" autocomplete="off" spellcheck="false">' +
              '</div>' +
              '<div class="ow-grid">' +
                '<div class="field"><label for="ow-dns-fallback-ipcidr">污染结果 IP CIDR（ipcidr，每行一个）' + helpHTML('当解析结果落在这些网段内时视为污染，改用 fallback DNS 重新解析；每行一个 CIDR。') + '</label><textarea id="ow-dns-fallback-ipcidr" class="code-editor ow-textarea" spellcheck="false" autocomplete="off" wrap="off" placeholder="240.0.0.0/4&#10;0.0.0.0/8">' + esc(joinLines(d.dns_fallback_filter_ipcidr)) + '</textarea></div>' +
                '<div class="field"><label for="ow-dns-fallback-domain">直接使用 fallback 的域名（domain，每行一个）' + helpHTML('这些域名的解析结果将直接使用 fallback 的解析结果；每行一个域名。') + '</label><textarea id="ow-dns-fallback-domain" class="code-editor ow-textarea" spellcheck="false" autocomplete="off" wrap="off" placeholder="example.com&#10;+.google.com">' + esc(joinLines(d.dns_fallback_filter_domain)) + '</textarea></div>' +
              '</div>' +
            '</div>' +
            '<div class="ow-dns-pane" data-ow-dns-pane="hosts" hidden>' +
              '<div class="ow-flag-grid">' +
                flag('ow-dns-use-hosts', '使用配置 Hosts', '使用 Mihomo 配置中的 hosts 映射', !!d.dns_use_hosts) +
                flag('ow-dns-use-system-hosts', '使用系统 Hosts', '读取 fnOS 的系统 hosts 文件', !!d.dns_use_system_hosts) +
              '</div>' +
              '<div class="field ow-mt"><label for="ow-hosts">Hosts 映射' + helpHTML('每行一条“域名 IP”，合并到配置文件的 hosts 中（同名覆盖），例如 nas.home 192.168.1.10。') + '</label><textarea id="ow-hosts" class="code-editor ow-textarea" spellcheck="false" autocapitalize="off" autocomplete="off" wrap="off" placeholder="nas.home 192.168.1.10">' + esc(d.hosts || '') + '</textarea></div>' +
            '</div>' +
          '</div>' +
        '</section>' +
        '<section class="card ow-card">' +
          '<div class="card-head"><h3>Sniffer 域名嗅探</h3></div>' +
          '<label class="switch-row" for="ow-sniffer">' +
            '<input class="switch" id="ow-sniffer" type="checkbox"' + (d.sniffer_enable ? ' checked' : '') + '>' +
            '<span class="switch-text"><span>启用 Sniffer</span><span class="hint">开启后启用 TLS / HTTP / QUIC 域名嗅探（配置中已有 sniffer 时仅启用它，没有时补全默认嗅探端口与协议），让基于域名的规则在 IP 直连场景下也能命中。关闭时不修改配置文件中的 sniffer。</span></span>' +
          '</label>' +
        '</section>' +
        '<div class="form-top-bar">' +
          '<span class="hint">修改后点击保存生效；保存后立即写入运行配置，若内核正在运行会自动重启一次 mihomo。</span>' +
          '<div class="form-top-bar-actions">' +
            '<button class="btn" type="button" data-action="runtime-preview" title="查看当前配置经过设置与覆写注入后交给 mihomo 的最终 YAML（密钥已隐藏）">' + icon('profiles', 'sm') + '运行配置预览</button>' +
            '<button type="submit" class="btn primary">保存覆写</button>' +
          '</div>' +
        '</div>' +
      '</form>';
  }

  async function saveOverwriteForm(form) {
    const text = function (id) {
      const ed = state.overwrite.editors && state.overwrite.editors[id];
      if (ed) { try { return String(ed.getValue() || '').trim(); } catch (e) { /* 回退到 textarea */ } }
      const el = $('#' + id); return el ? el.value.trim() : '';
    };
    const lines = function (id) {
      const el = $('#' + id);
      return el ? el.value.split('\n').map(function (s) { return s.trim(); }).filter(Boolean) : [];
    };
    const csv = function (id) {
      const el = $('#' + id);
      return el ? el.value.split(/[,\n]+/).map(function (s) { return s.trim(); }).filter(Boolean) : [];
    };
    const checkedId = function (id) { const el = document.getElementById(id); return !!(el && el.checked); };
    const body = {
      dns_enable: checkedId('ow-dns-enable'),
      dns_listen: text('ow-dns-listen'),
      dns_enhanced_mode: formFieldValue('ow-dns-enhanced') || '',
      dns_ipv6: checkedId('ow-dns-ipv6'),
      dns_prefer_h3: checkedId('ow-dns-prefer-h3'),
      dns_respect_rules: checkedId('ow-dns-respect-rules'),
      dns_use_hosts: checkedId('ow-dns-use-hosts'),
      dns_use_system_hosts: checkedId('ow-dns-use-system-hosts'),
      dns_direct_follow_policy: checkedId('ow-dns-direct-follow-policy'),
      dns_direct_nameserver: csv('ow-dns-direct-ns'),
      dns_proxy_server_policy_enable: checkedId('ow-dns-proxy-policy-enable'),
      dns_proxy_server_policy: text('ow-dns-proxy-policy'),
      dns_servers: (state.overwrite.servers || []).map(function (s) {
        return { enabled: !!s.enabled, group: s.group || 'nameserver', address: String(s.address || '').trim(), port: String(s.port || '').trim(), type: s.type || 'udp', disable_ipv6: !!s.disable_ipv6 };
      }),
      dns_fake_ip_filter_enable: checkedId('ow-fake-filter-enable'),
      dns_fake_ip_filter_mode: formFieldValue('ow-fake-filter-mode') || 'blacklist',
      dns_fake_ip_filter: lines('ow-dns-fakefilter'),
      dns_fake_ip_range: text('ow-dns-fakerange'),
      dns_fake_ip_range6: text('ow-dns-fakerange6'),
      dns_nameserver_policy: text('ow-dns-nameserver-policy'),
      dns_fallback_filter_enable: checkedId('ow-dns-fallback-enable'),
      dns_fallback_lazy_query: checkedId('ow-dns-fallback-lazy'),
      dns_fallback_filter_geoip: checkedId('ow-dns-fallback-geoip'),
      dns_fallback_filter_geoip_code: text('ow-dns-fallback-geoip-code'),
      dns_fallback_filter_ipcidr: lines('ow-dns-fallback-ipcidr'),
      dns_fallback_filter_domain: lines('ow-dns-fallback-domain'),
      hosts: text('ow-hosts'),
      sniffer_enable: checkedId('ow-sniffer')
    };
    const submit = form.querySelector('button[type="submit"]');
    if (submit) submit.disabled = true;
    try {
      const res = await api('/api/overwrite', { method: 'PUT', body: body });
      if (res && res.overwrite) {
        state.overwrite.data = res.overwrite;
        state.overwrite.servers = (res.overwrite.dns_servers || []).map(function (s) {
          return Object.assign({ _id: ++state.overwrite.dnsSeq }, s);
        });
        if (route.page === 'settings' && state.settingsTab === 'overwrite') owRenderDnsTable();
      }
      toast('覆写配置已保存', 'ok');
      showWarnings(res && res.warnings);
      await refreshStatus(true).catch(function () {});
      updateChrome();
    } catch (err) {
      toast((err && err.message) || '保存覆写配置失败', 'error', 9000);
    } finally {
      if (submit && document.body.contains(submit)) submit.disabled = false;
    }
  }

  // ---------- GEO 数据库 ----------

  const GEO_DISPLAY = [
    { name: 'GeoIP.dat', title: 'GeoIP' },
    { name: 'GeoSite.dat', title: 'GeoSite' },
    { name: 'Country.mmdb', title: 'Country MMDB' },
    { name: 'ASN.mmdb', title: 'ASN MMDB' }
  ];

  async function loadGeoInfo() {
    try {
      const info = await api('/api/geo/info');
      state.geoInfo = info || {};
    } catch (err) {
      state.geoInfo = { error: (err && err.message) || '读取 GEO 数据信息失败', files: [] };
    }
    renderGeoInfoBox();
    return state.geoInfo;
  }

  function geoFileBySpec(info, name) {
    const files = (info && Array.isArray(info.files)) ? info.files : [];
    return files.find(function (f) { return f.name === name; }) || null;
  }

  function renderGeoInfoBox() {
    const box = $('#geo-info-box');
    if (!box) return;
    const info = state.geoInfo;
    if (!info) {
      box.innerHTML = '<div class="loading-row">正在读取 GEO 数据信息…</div>';
      return;
    }
    if (info.error) {
      box.innerHTML = '<div class="core-update-note err">读取 GEO 数据信息失败：' + esc(info.error) + '</div>' +
        '<div class="core-actions"><button type="button" class="btn small" data-action="geo-refresh">' + icon('refresh', 'sm') + '重试</button></div>';
      return;
    }
    const busy = !!state.geoBusy;
    const busyFiles = Array.isArray(state.geoBusyFiles) ? state.geoBusyFiles : [];
    const updateBtn = $('#geo-update-btn');
    if (updateBtn) {
      updateBtn.disabled = busy;
      updateBtn.classList.toggle('busy', busy);
      updateBtn.innerHTML = icon('download', 'sm');
      const label = busy ? '正在更新 GEO 数据…' : '立即更新 GEO 数据库';
      updateBtn.title = label;
      updateBtn.setAttribute('aria-label', label);
    }
    const sourceCfgBtn = document.querySelector('.geo-controls [data-action="geo-source-config"]');
    if (sourceCfgBtn) sourceCfgBtn.disabled = busy;
    const rows = GEO_DISPLAY.map(function (d) {
      const f = geoFileBySpec(info, d.name) || { name: d.name, exists: false, size: 0, mod_time: 0, source: 'missing' };
      const exists = !!f.exists;
      const rowBusy = busy && (!busyFiles.length || busyFiles.indexOf(f.name) >= 0);
      const stateBadge = rowBusy
        ? '<span class="badge accent geo-state-busy"><span class="geo-spinner" aria-hidden="true"></span>' + (exists ? '更新中' : '下载中') + '</span>'
        : (exists ? '<span class="badge ok">可用</span>' : '<span class="badge warn">缺失</span>');
      const busyLabel = (exists ? '正在更新 ' : '正在下载 ') + f.name + '…';
      let downloadBtn = '';
      if (!exists) {
        downloadBtn = rowBusy
          ? '<button type="button" class="btn icon small geo-download-btn is-busy" data-action="geo-download" data-name="' + esc(f.name) + '" disabled title="' + esc(busyLabel) + '" aria-label="' + esc(busyLabel) + '"><span class="geo-spinner" aria-hidden="true"></span></button>'
          : '<button type="button" class="btn icon small geo-download-btn" data-action="geo-download" data-name="' + esc(f.name) + '"' + (busy ? ' disabled' : '') + ' title="下载 ' + esc(f.name) + '" aria-label="下载 ' + esc(f.name) + '">' + icon('download', 'sm') + '</button>';
      }
      return '<div class="geo-row' + (exists ? '' : ' is-missing') + (rowBusy ? ' is-downloading' : '') + '">' +
        '<div class="geo-name"><strong>' + esc(d.title) + '</strong><span class="geo-file">' + esc(f.name) + '</span></div>' +
        '<div class="geo-size">' + (rowBusy ? (exists ? '正在更新…' : '下载中…') : (exists ? esc(fmtBytes(f.size)) : '未下载')) + '</div>' +
        '<div class="geo-time">' + (exists && f.mod_time ? esc(fmtTime(f.mod_time * 1000)) : (rowBusy ? '下载中' : '--')) + '</div>' +
        '<div class="geo-state">' + stateBadge + '</div>' +
        '<div class="geo-actions">' +
          downloadBtn +
          '<button type="button" class="geo-link-btn" data-action="geo-source" data-name="' + esc(f.name) + '">来源</button>' +
        '</div>' +
      '</div>';
    }).join('');
    box.innerHTML = rows;
  }

  async function saveGeoConfig() {
    const autoEl = document.getElementById('geo-auto-update');
    const auto = !!(autoEl && autoEl.checked);
    const interval = Number(formFieldValue('geo-interval') || 24);
    const ind = document.getElementById('geo-autosave-state');
    if (ind) { ind.textContent = '保存中…'; ind.className = 'autosave-state'; }
    try {
      const res = await api('/api/geo/config', { method: 'PUT', body: { auto_update: auto, interval_hours: interval } });
      if (res && res.info) state.geoInfo = res.info;
      if (ind) { ind.textContent = '已自动保存'; ind.className = 'autosave-state ok'; }
      await refreshStatus(true).catch(function () {});
      renderGeoInfoBox();
    } catch (err) {
      if (ind) { ind.textContent = '保存失败'; ind.className = 'autosave-state err'; }
      toast((err && err.message) || '保存 GEO 设置失败', 'error', 8000);
    }
  }

  async function updateGeoFiles(files) {
    if (state.geoBusy) return false;
    state.geoBusyFiles = Array.isArray(files) ? files.filter(Boolean) : [];
    state.geoBusy = true;
    renderGeoInfoBox();
    try {
      const body = Array.isArray(files) && files.length ? { files: files } : {};
      const res = await api('/api/geo/update', { method: 'POST', body: body });
      if (res && res.info) state.geoInfo = res.info;
      const list = Array.isArray(res && res.updated) ? res.updated : [];
      toast(list.length ? ('GEO 数据已更新：' + list.join('、')) : 'GEO 数据已是最新', 'ok', 6000);
      showWarnings(res && res.warnings);
      await refreshStatus(true).catch(function () {});
      updateChrome();
      return true;
    } catch (err) {
      toast((err && err.message) || 'GEO 数据更新失败', 'error', 10000);
      return false;
    } finally {
      state.geoBusy = false;
      state.geoBusyFiles = [];
      renderGeoInfoBox();
      await loadGeoInfo();
    }
  }

  function openGeoUpdateDialog() {
    confirmDialog({
      title: '立即更新 GEO 数据？',
      message: '将从当前 GEO 更新来源（<code>' + esc(geoSourcePresetLabel((state.geoInfo && state.geoInfo.source_preset) || 'verge')) + '</code>）下载最新的 GeoIP / GeoSite / Country MMDB / ASN MMDB 数据到数据目录；下载全部成功后再原子替换文件，若内核正在运行会自动重启一次以加载新数据。可在“来源”中切换预设或自定义地址。',
      confirmText: '立即更新',
      busyText: '正在下载更新…',
      onConfirm: function () { return updateGeoFiles([]); }
    });
  }

  const GEO_SOURCE_OPTIONS = [
    { value: 'verge', label: '默认（Clash Verge 镜像）' },
    { value: 'github', label: 'GitHub 官方' },
    { value: 'custom', label: '自定义地址' }
  ];
  const GEO_SOURCE_FILES = [
    { name: 'Country.mmdb', label: 'Country MMDB' },
    { name: 'GeoSite.dat', label: 'GeoSite' },
    { name: 'GeoIP.dat', label: 'GeoIP' },
    { name: 'ASN.mmdb', label: 'ASN MMDB' }
  ];

  function geoSourcePresetLabel(preset) {
    const item = GEO_SOURCE_OPTIONS.find(function (o) { return o.value === preset; });
    return item ? item.label : '默认（Clash Verge 镜像）';
  }

  function openGeoSourceConfigDialog() {
    const info = state.geoInfo || {};
    const presets = info.presets || {};
    const current = info.source_preset || 'verge';
    const effective = info.source_urls || {};
    const customSaved = info.source_custom_urls || {};
    const customHas = Object.keys(customSaved).length > 0;
    const fields = GEO_SOURCE_FILES.map(function (f) {
      const id = 'geo-src-' + f.name.replace(/[^A-Za-z0-9]/g, '-');
      const val = current === 'custom'
        ? (customSaved[f.name] || effective[f.name] || ((presets.verge || {})[f.name]) || '')
        : (effective[f.name] || ((presets[current] || {})[f.name]) || '');
      return '<div class="field"><label for="' + id + '">' + esc(f.label) + ' <code>' + esc(f.name) + '</code></label>' +
        '<input type="url" id="' + id + '" data-geo-src-file="' + esc(f.name) + '" value="' + esc(val) + '" placeholder="https://..." autocomplete="off" spellcheck="false"></div>';
    }).join('');
    let sel = null;
    openDialog({
      title: 'GEO 数据来源配置',
      sub: '默认使用 Clash Verge Rev 同款下载地址；如地址失效，可切换预设或逐项填写自定义地址。',
      wide: true,
      body: '<div class="field"><label>更新来源</label>' + ocSelectHTML('geo-src-preset', current, GEO_SOURCE_OPTIONS, null, 'GEO 更新来源') +
          '<span class="hint">默认：Country / GeoSite / GeoIP 使用 jsDelivr 镜像，ASN 使用 xishang0128/geoip；GitHub 官方：全部走 GitHub Releases；自定义：可逐项填写任意 http(s) 下载地址。</span></div>' +
        '<div id="geo-src-urls">' + fields + '</div>',
      confirmText: '保存来源配置',
      busyText: '保存中…',
      onOpen: function (dlg) {
        const inputs = $$('#geo-src-urls [data-geo-src-file]', dlg);
        const fill = function (preset) {
          const saved = (preset === 'custom' && customHas) ? customSaved : (presets[preset] || presets.verge || {});
          inputs.forEach(function (el) { el.value = saved[el.dataset.geoSrcFile] || ''; });
        };
        sel = initOcSelect(dlg, 'geo-src-preset', GEO_SOURCE_OPTIONS, fill);
        inputs.forEach(function (el) {
          el.addEventListener('input', function () {
            if (sel && sel.getValue() !== 'custom') sel.setValue('custom');
          });
        });
      },
      onConfirm: async function () {
        const preset = sel ? sel.getValue() : current;
        const urls = {};
        $$('#geo-src-urls [data-geo-src-file]').forEach(function (el) { urls[el.dataset.geoSrcFile] = (el.value || '').trim(); });
        const body = { source: preset };
        if (preset === 'custom') {
          for (let i = 0; i < GEO_SOURCE_FILES.length; i++) {
            const f = GEO_SOURCE_FILES[i];
            if (!urls[f.name] || !/^https?:\/\//i.test(urls[f.name])) {
              throw new Error(f.label + '（' + f.name + '）下载地址必须以 http:// 或 https:// 开头');
            }
          }
          body.urls = urls;
        }
        const res = await api('/api/geo/config', { method: 'PUT', body: body });
        if (res && res.info) state.geoInfo = res.info;
        else await loadGeoInfo().catch(function () {});
        renderGeoInfoBox();
        toast('GEO 更新来源已保存：' + geoSourcePresetLabel(preset), 'ok', 2600);
      }
    });
  }

  function openGeoSourceDialog(name) {
    const info = state.geoInfo || {};
    const f = geoFileBySpec(info, name) || {};
    const sourceMap = { bundled: '随应用包内置（assets）', online: '在线更新（数据目录）', missing: '尚未下载' };
    const rows = [
      ['文件', f.name || name],
      ['状态', f.exists ? '可用' : '缺失'],
      ['来源', sourceMap[f.source] || f.source || '未知'],
      ['数据目录', (info.dir || '') + '/' + (f.name || name)],
      ['在线仓库', info.repo || 'MetaCubeX/meta-rules-dat'],
      ['更新来源', geoSourcePresetLabel(info.source_preset)],
      ['下载地址', (info.source_urls && info.source_urls[f.name || name]) || info.mirror || '']
    ].map(function (r) {
      return '<div class="core-info-row"><span class="core-info-key">' + esc(r[0]) + '</span><span class="core-info-val mono">' + esc(r[1]) + '</span></div>';
    }).join('');
    openDialog({
      title: 'GEO 数据来源 · ' + (f.name || name),
      body: '<div class="core-info geo-source-info">' + rows + '</div>',
      cancelText: '关闭',
      hideConfirm: true
    });
  }

  // ---------- 内核在线升级 ----------

  async function loadCoreInfo() {
    try {
      const info = await api('/api/core/info');
      state.coreInfo = info || {};
    } catch (err) {
      state.coreInfo = { error: (err && err.message) || '读取内核信息失败' };
    }
    renderCoreUpgradeBox();
    return state.coreInfo;
  }

  function coreSourceLabel(source) {
    return source === 'managed' ? '在线更新' : '应用包内置';
  }

  function renderCoreUpgradeBox() {
    const box = $('#core-upgrade-box');
    if (!box) return;
    const info = state.coreInfo;
    const chk = state.coreCheck;
    const busy = state.coreBusy;
    if (!info) {
      box.innerHTML = '<div class="loading-row">正在读取内核信息…</div>';
      return;
    }
    if (info.error) {
      box.innerHTML = '<div class="core-update-note err">读取内核信息失败：' + esc(info.error) + '</div>' +
        '<div class="core-actions"><button type="button" class="btn" data-action="core-info-refresh">' + icon('refresh', 'sm') + '重试</button></div>';
      return;
    }
    const managed = info.source === 'managed';
    const infoHtml = '<div class="core-info">' +
      '<div class="core-info-row"><span class="core-info-key">当前版本</span><span class="core-info-val"><strong>' + esc(info.version || '未知') + '</strong> <span class="badge ' + (managed ? 'accent' : '') + '">' + esc(coreSourceLabel(info.source)) + '</span></span></div>' +
      '<div class="core-info-row"><span class="core-info-key">内置版本</span><span class="core-info-val">' + esc(info.bundled_version || '未知') + '</span></div>' +
      (info.managed_version ? '<div class="core-info-row"><span class="core-info-key">在线更新版本</span><span class="core-info-val">' + esc(info.managed_version) + (info.managed_installed_at ? ' · ' + esc(fmtTime(info.managed_installed_at)) : '') + '</span></div>' : '') +
      (info.managed_asset ? '<div class="core-info-row"><span class="core-info-key">更新包</span><span class="core-info-val mono">' + esc(info.managed_asset) + '</span></div>' : '') +
      (info.managed_sha256 ? '<div class="core-info-row"><span class="core-info-key">SHA-256</span><span class="core-info-val mono" title="' + esc(info.managed_sha256) + '">' + esc(String(info.managed_sha256).slice(0, 16)) + '…</span></div>' : '') +
      '<div class="core-info-row"><span class="core-info-key">更新来源</span><span class="core-info-val" title="' + esc(coreUpdateSourceLabel(info.update_source || 'auto')) + '">' + esc(coreUpdateSourceShortLabel(info.update_source || 'auto')) + ((info.update_source === 'custom' && info.update_prefixes && info.update_prefixes.length) ? '<span class="mono" title="' + esc(info.update_prefixes.join(' ; ')) + '"> · ' + esc(info.update_prefixes.join('、')) + '</span>' : '') + '</span></div>' +
      '</div>';
    const checkLabel = busy === 'check' ? '检查中…' : '检查更新';
    const applyLabel = busy === 'update' ? '正在更新…' : '下载并更新';
    const resetLabel = busy === 'reset' ? '恢复中…' : '恢复内置内核';
    const actionsHtml = '<div class="core-actions">' +
      '<button type="button" class="btn icon" data-action="core-source-config" title="更新来源配置" aria-label="更新来源配置"' + (busy ? ' disabled' : '') + '>' + icon('connections', 'sm') + '</button>' +
      '<button type="button" class="btn icon' + (busy === 'check' ? ' busy' : '') + '" data-action="core-check-update" title="' + checkLabel + '" aria-label="' + checkLabel + '"' + (busy ? ' disabled' : '') + '>' + icon('refresh', 'sm') + '</button>' +
      '<button type="button" class="btn icon primary' + (busy === 'update' ? ' busy' : '') + '" data-action="core-apply-update" title="' + applyLabel + '" aria-label="' + applyLabel + '"' + (busy || !chk || chk.error || !chk.has_update ? ' disabled' : '') + '>' + icon('download', 'sm') + '</button>' +
      (managed ? '<button type="button" class="btn icon danger' + (busy === 'reset' ? ' busy' : '') + '" data-action="core-reset-core" title="' + resetLabel + '" aria-label="' + resetLabel + '"' + (busy ? ' disabled' : '') + '>' + icon('restart', 'sm') + '</button>' : '') +
      '</div>';
    let html = '<div class="core-bar">' + infoHtml + actionsHtml + '</div>';
    if (chk) {
      if (chk.error) {
        html += '<div class="core-update-note err">检查更新失败：' + esc(chk.error) + '</div>';
      } else if (chk.has_update) {
        html += '<div class="core-update-note accent">发现新版本 <strong>' + esc(chk.latest_version) + '</strong>（当前 ' + esc(chk.current_version || info.version || '未知') + '，' + esc(chk.asset_name) + (chk.asset_size ? '，约 ' + esc(fmtBytes(chk.asset_size)) : '') + '）。点击“下载并更新”开始升级。</div>';
      } else {
        html += '<div class="core-update-note ok">已是最新版本（' + esc(chk.current_version || info.version || '') + '，最新 ' + esc(chk.latest_version) + '）。</div>';
      }
    }
    box.innerHTML = html;
  }

  async function checkCoreUpdate() {
    if (state.coreBusy) return;
    state.coreBusy = 'check';
    renderCoreUpgradeBox();
    try {
      const res = await api('/api/core/update/check');
      state.coreCheck = res || {};
      if (res && res.has_update) toast('发现新版本 mihomo ' + res.latest_version, 'ok');
      else toast('当前已是最新版本（' + ((res && res.latest_version) || '') + '）', 'ok');
    } catch (err) {
      const msg = (err && err.message) || '检查更新失败';
      state.coreCheck = { error: msg };
      toast(msg, 'error', 9000);
    } finally {
      state.coreBusy = '';
      renderCoreUpgradeBox();
    }
  }

  const CORE_SOURCE_OPTIONS = [
    { value: 'auto', label: '自动多线路（GitHub → gh-proxy → hwdns）' },
    { value: 'github', label: 'GitHub 官方直连' },
    { value: 'custom', label: '自定义线路前缀' }
  ];

  function coreUpdateSourceLabel(source) {
    const item = CORE_SOURCE_OPTIONS.find(function (o) { return o.value === source; });
    return item ? item.label : CORE_SOURCE_OPTIONS[0].label;
  }

  function coreUpdateSourceShortLabel(source) {
    if (source === 'github') return 'GitHub 官方';
    if (source === 'custom') return '自定义线路';
    return '自动多线路';
  }

  function openCoreSourceConfigDialog() {
    const info = state.coreInfo || {};
    const current = info.update_source || 'auto';
    const prefixes = Array.isArray(info.update_prefixes) ? info.update_prefixes : [];
    const defaultCustom = 'https://gh-proxy.org/\nhttps://update.hwdns.net/';
    let sel = null;
    openDialog({
      title: '内核更新来源配置',
      sub: '内核更新默认自动尝试多条线路；如 GitHub 或某条线路失效，可切换或自定义线路前缀。',
      body: '<div class="field"><label>更新来源模式</label>' + ocSelectHTML('core-src-mode', current, CORE_SOURCE_OPTIONS, null, '内核更新来源模式') +
          '<span class="hint">自动多线路：依次尝试 GitHub 原始地址、gh-proxy.org、update.hwdns.net；GitHub 官方直连：仅使用 GitHub 原始地址；自定义：按填写的线路前缀依次尝试，全部失败后回退 GitHub 直连。</span></div>' +
        '<div class="field" id="core-src-prefix-field"><label for="core-src-prefixes">自定义线路前缀（每行一个）</label>' +
          '<textarea id="core-src-prefixes" class="ow-textarea" rows="4" placeholder="https://gh-proxy.org/&#10;https://update.hwdns.net/" spellcheck="false">' + esc(prefixes.join('\n')) + '</textarea>' +
          '<span class="hint">前缀会拼接到 GitHub 原始地址前（如 https://gh-proxy.org/ + https://github.com/...）；每行一个，末尾自动补 /；仅在“自定义线路前缀”模式生效。</span></div>',
      confirmText: '保存来源配置',
      busyText: '保存中…',
      onOpen: function (dlg) {
        const field = $('#core-src-prefix-field', dlg);
        const ta = $('#core-src-prefixes', dlg);
        const sync = function (val) {
          const custom = val === 'custom';
          if (field) field.hidden = !custom;
          if (custom && ta && !ta.value.trim()) ta.value = defaultCustom;
        };
        sel = initOcSelect(dlg, 'core-src-mode', CORE_SOURCE_OPTIONS, sync);
        sync(sel ? sel.getValue() : current);
      },
      onConfirm: async function () {
        const source = sel ? sel.getValue() : current;
        const lines = (($('#core-src-prefixes') || {}).value || '').split(/\r?\n/).map(function (v) { return v.trim(); }).filter(Boolean);
        if (source === 'custom') {
          if (!lines.length) throw new Error('请至少填写一个线路前缀，例如 https://gh-proxy.org/');
          for (let i = 0; i < lines.length; i++) {
            if (!/^https?:\/\//i.test(lines[i])) throw new Error('线路前缀必须以 http:// 或 https:// 开头：' + lines[i]);
          }
        }
        const res = await api('/api/core/source', { method: 'PUT', body: { source: source, prefixes: lines } });
        if (res && res.info) state.coreInfo = res.info;
        else await loadCoreInfo().catch(function () {});
        state.coreCheck = null;
        if (route.page === 'settings' && state.settingsTab === 'basic') renderCoreUpgradeBox();
        toast('内核更新来源已保存：' + coreUpdateSourceLabel(source), 'ok', 2600);
      }
    });
  }

  function openCoreUpdateDialog() {
    const chk = state.coreCheck;
    if (!chk || !chk.has_update) return;
    confirmDialog({
      title: '更新 mihomo 内核到 ' + chk.latest_version + '？',
      message: '将通过当前内核更新来源（<strong>' + esc(coreUpdateSourceLabel((state.coreInfo && state.coreInfo.update_source) || 'auto')) + '</strong>）下载 <strong>' + esc(chk.asset_name) + '</strong> 到数据目录并替换当前内核。更新过程中若内核正在运行会短暂停止，更新完成后自动重启；若新内核无法启动将自动回滚到之前的版本。',
      confirmText: '下载并更新',
      busyText: '正在下载并更新…',
      onConfirm: applyCoreUpdate
    });
  }

  async function applyCoreUpdate() {
    state.coreBusy = 'update';
    renderCoreUpgradeBox();
    try {
      const res = await api('/api/core/update', { method: 'POST' });
      state.coreCheck = null;
      if (res && res.updated) toast('内核已更新到 ' + res.version + (res.restarted ? '，内核已重启' : ''), 'ok', 6000);
      else toast('当前已是最新版本', 'ok');
      showWarnings(res && res.warnings);
      await refreshStatus(true).catch(function () {});
      updateChrome();
      return true;
    } catch (err) {
      toast((err && err.message) || '内核更新失败', 'error', 10000);
      return false;
    } finally {
      state.coreBusy = '';
      if (typeof loadCoreInfo === 'function') await loadCoreInfo();
    }
  }

  function openCoreResetDialog() {
    confirmDialog({
      title: '恢复内置内核？',
      message: '将删除数据目录中在线更新的 mihomo 内核并改回应用包自带的内核。若内核正在运行会自动重启一次；内置版本较旧，恢复后如需新版本可再次点击“检查更新”。',
      confirmText: '恢复内置',
      danger: true,
      busyText: '正在恢复…',
      onConfirm: async function () {
        state.coreBusy = 'reset';
        renderCoreUpgradeBox();
        try {
          const res = await api('/api/core/update/reset', { method: 'POST' });
          state.coreCheck = null;
          toast(res && res.removed ? '已恢复内置内核' : '当前已在使用内置内核', 'ok');
          showWarnings(res && res.warnings);
          await refreshStatus(true).catch(function () {});
          updateChrome();
          return true;
        } catch (err) {
          toast((err && err.message) || '恢复内置内核失败', 'error', 9000);
          return false;
        } finally {
          state.coreBusy = '';
          loadCoreInfo();
        }
      }
    });
  }

  // ---------- 设置 ----------

  function portSettingRowHTML(inputId, switchId, title, desc, value, enabled) {
    return '<div class="port-row' + (enabled ? '' : ' is-off') + '">' +
      '<div class="port-row-text"><strong>' + esc(title) + '</strong><span>' + esc(desc) + '</span></div>' +
      '<input type="number" id="' + inputId + '" min="1" max="65535" step="1" required value="' + esc(value) + '" aria-label="' + esc(title) + '" autocomplete="off">' +
      '<input type="checkbox" class="switch" id="' + switchId + '" aria-label="启用' + esc(title) + '"' + (enabled ? ' checked' : '') + '>' +
    '</div>';
  }

  function proxyPortsCardHTML(s) {
    return '<section class="card" id="proxy-ports-card">' +
      '<div class="card-head"><h3>代理端口</h3></div>' +
      '<div class="port-list">' +
        portSettingRowHTML('set-mixed', 'set-mixed-enabled', '混合代理端口', '同时接受 HTTP 与 SOCKS5 代理', s.mixed_port, s.mixed_port_enabled !== false) +
        portSettingRowHTML('set-socks-port', 'set-socks-enabled', 'SOCKS5 代理端口', '单独提供 SOCKS5 入站', s.socks_port || 7898, !!s.socks_port_enabled) +
        portSettingRowHTML('set-http-port', 'set-http-enabled', 'HTTP(S) 代理端口', '单独提供 HTTP CONNECT / HTTP 代理', s.http_port || 7899, !!s.http_port_enabled) +
      '</div>' +
      '<div class="card-foot settings-autosave-foot">' +
        '<span class="hint">修改后自动保存；端口或开关变化后若内核运行中会自动重启以应用（关闭的端口写入 0 不再监听）</span>' +
        '<span class="autosave-state" id="ports-autosave-state">修改后自动保存</span>' +
      '</div>' +
    '</section>';
  }

  function renderSettings() {
    const page = $('#page');
    if (!page) return;
    disposeOverwriteEditors();
    const st = state.status;
    const s = (st && st.settings) || state.settings;
    if (!s) {
      page.innerHTML = '<div class="loading-row">正在读取设置…</div>';
      return;
    }
    let tab = state.settingsTab || 'basic';
    if (tab === 'core') { tab = 'basic'; state.settingsTab = 'basic'; }
    const levelOptions = ['debug', 'info', 'warning', 'error', 'silent'].map(function (l) {
      return { value: l, label: LOG_LEVEL_NAMES[l], desc: LOG_LEVEL_LABELS[l] };
    });
    const dnsOptions = [['', '跟随配置'], ['fake-ip', 'fake-ip'], ['redir-host', 'redir-host']].map(function (pair) {
      return { value: pair[0], label: pair[1] };
    });
    const tproxy = {
      enable: !!(s.tproxy_enable),
      port: Number(s.tproxy_port) || 7895,
      udp: s.tproxy_udp !== false,
      bypass_cidrs: Array.isArray(s.tproxy_bypass_cidrs) ? s.tproxy_bypass_cidrs : []
    };
    const tun = {
      enable: !!(s.tun_enable),
      stack: s.tun_stack || 'mixed',
      congestion_controller: s.tun_congestion_controller || '',
      mtu: Number(s.tun_mtu) || 1500,
      auto_route: s.tun_auto_route !== false,
      auto_redirect: !!s.tun_auto_redirect,
      auto_detect_interface: s.tun_auto_detect_interface !== false,
      dns_hijack: s.tun_dns_hijack !== false,
      strict_route: !!s.tun_strict_route,
      bypass_cidrs: Array.isArray(s.tun_bypass_cidrs) ? s.tun_bypass_cidrs : []
    };
    const stackOptions = [['mixed', 'mixed（推荐）'], ['mips', 'mips'], ['system', 'system'], ['gvisor', 'gVisor']].map(function (pair) {
      return { value: pair[0], label: pair[1] };
    });
    const congestionOptions = [['', '内核默认'], ['bbr', 'bbr'], ['cubic', 'cubic'], ['reno', 'reno']].map(function (pair) {
      return { value: pair[0], label: pair[1] };
    });
    const geoIntervalOptions = [6, 12, 24, 48, 72].map(function (n) {
      return { value: String(n), label: n + ' 小时' };
    });
    const tunFlag = function (id, title, hint, checked) {
      return '<label class="ow-flag-card" for="' + id + '">' +
        '<span class="ow-flag-text"><strong>' + esc(title) + helpHTML(hint) + '</strong></span>' +
        '<input class="switch" id="' + id + '" type="checkbox"' + (checked ? ' checked' : '') + '>' +
      '</label>';
    };
    const tproxyFlag = tunFlag;

    const tabs = [
      ['basic', '基础设置', 'settings'],
      ['overwrite', 'DNS 覆写', 'dns'],
      ['tun', 'TUN代理', 'router'],
      ['tproxy', 'TProxy代理', 'tproxy'],
      ['sysproxy', '系统代理', 'activity']
    ];
    const tabsHtml = tabs.map(function (t) {
      const on = t[0] === tab;
      return '<button type="button" class="settings-tab' + (on ? ' active' : '') + '" role="tab" aria-selected="' + (on ? 'true' : 'false') + '" data-action="settings-tab" data-tab="' + t[0] + '">' + icon(t[2], 'sm') + '<span>' + esc(t[1]) + '</span></button>';
    }).join('');

    let body = '';
    if (tab === 'basic') {
      body =
        '<form id="settings-form" novalidate>' +
          proxyPortsCardHTML(s) +
          '<section class="card" style="margin-top:14px">' +
            '<div class="card-head"><h3>基础设置</h3></div>' +
            '<div class="ow-flag-card ow-flag-top log-level-row log-level-card">' +
              '<div class="log-level-info">' +
                '<label id="set-log-level-label">日志等级</label>' +
                '<span class="hint" id="set-log-level-desc">' + esc(LOG_LEVEL_LABELS[s.log_level] || s.log_level || '信息（info）') + '</span>' +
              '</div>' +
              '<input type="hidden" id="set-log-level" value="' + esc(s.log_level) + '">' +
              '<div class="btn-group log-level-group" id="set-log-level-group" role="radiogroup" aria-labelledby="set-log-level-label">' +
                levelOptions.map(function (opt) {
                  const on = s.log_level === opt.value;
                  return '<button type="button" role="radio" aria-checked="' + (on ? 'true' : 'false') + '" class="' + (on ? 'on' : '') + '" data-log-level="' + esc(opt.value) + '" title="' + esc(opt.desc) + '">' + esc(opt.label) + '</button>';
                }).join('') +
              '</div>' +
            '</div>' +
            '<div class="basic-toggle-list">' +
              '<label class="ow-flag-card ow-flag-top" for="set-lan">' +
                '<span class="ow-flag-text"><strong>允许局域网连接' + helpHTML('监听所有网卡，允许其他设备访问已启用的代理端口；关闭时仅监听 127.0.0.1。') + '</strong></span>' +
                '<input class="switch" id="set-lan" type="checkbox"' + (s.allow_lan ? ' checked' : '') + '>' +
              '</label>' +
              '<label class="ow-flag-card ow-flag-top" for="set-ipv6">' +
                '<span class="ow-flag-text"><strong>全局 IPv6' + helpHTML('允许 Mihomo 接收和处理 IPv6 流量（ipv6: true / false）。与 DNS 覆写中的 IPv6 DNS 解析开关不同。') + '</strong></span>' +
                '<input class="switch" id="set-ipv6" type="checkbox"' + (s.ipv6 ? ' checked' : '') + '>' +
              '</label>' +
              '<label class="ow-flag-card ow-flag-top" for="set-unified-delay">' +
                '<span class="ow-flag-text"><strong>统一延迟' + helpHTML('使用统一 RTT 算法，使不同协议的测速更便于比较（unified-delay: true / false）。') + '</strong></span>' +
                '<input class="switch" id="set-unified-delay" type="checkbox"' + (s.unified_delay ? ' checked' : '') + '>' +
              '</label>' +
            '</div>' +
            '<div class="card-foot settings-autosave-foot">' +
              '<span class="hint">修改后自动保存；DNS 监听 / 增强模式等已移至“覆写 → DNS 覆写”；若内核运行中会自动重启</span>' +
              '<span class="autosave-state" id="settings-autosave-state">修改后自动保存</span>' +
            '</div>' +
          '</section>' +
          '<section class="card" style="margin-top:14px" id="appearance-card">' +
            '<div class="card-head"><h3>外观与编辑器</h3></div>' +
            '<div class="form-grid-3">' +
              '<div class="field"><label id="set-ui-theme-label">界面主题</label>' + ocSelectHTML('set-ui-theme', s.ui_theme || 'system', UI_THEME_OPTIONS, 'set-ui-theme-label') + '</div>' +
              '<div class="field"><label id="set-editor-theme-label">Monaco 编辑器高亮</label>' + ocSelectHTML('set-editor-theme', s.editor_theme || 'auto', EDITOR_THEME_OPTIONS, 'set-editor-theme-label') + '</div>' +
              '<div class="field"><label id="set-editor-syntax-label">Monaco 语法高亮主题' + helpHTML('选择代码语法着色主题（关键词 / 字符串 / 注释 / 类型等配色）；跟随编辑器默认时使用上方编辑器高亮基础主题自带的语法配色。') + '</label>' +
                ocSelectHTML('set-editor-syntax', s.editor_syntax_theme || 'auto', EDITOR_SYNTAX_OPTIONS, 'set-editor-syntax-label') + '</div>' +
            '</div>' +
            '<label class="ow-flag-card ow-flag-top" for="set-menu-icon-only" style="margin-top:12px">' +
              '<span class="ow-flag-text"><strong>菜单图标模式' + helpHTML('开启后左侧导航菜单仅显示图标并隐藏文字标签，鼠标悬停图标会显示菜单名称；关闭后显示图标与文字。') + '</strong></span>' +
              '<input class="switch" id="set-menu-icon-only" type="checkbox"' + (s.menu_icon_only ? ' checked' : '') + '>' +
            '</label>' +
            '<div class="card-foot settings-autosave-foot">' +
              '<span class="hint">修改后自动保存并立即生效</span>' +
              '<span class="autosave-state" id="appearance-autosave-state">修改后自动保存</span>' +
            '</div>' +
          '</section>' +
        '</form>' +
        '<section class="card" style="margin-top:14px">' +
          '<div class="card-head"><h3>内核与在线升级' + helpHTML('查看当前 mihomo 内核版本、检查更新与恢复内置内核。') + '</h3></div>' +
          '<div id="core-upgrade-box"><div class="loading-row">正在读取内核信息…</div></div>' +
        '</section>' +
        '<section class="card" style="margin-top:14px" id="geo-card">' +
          '<div class="geo-head">' +
            '<div class="card-head"><h3>GEO 数据库' + helpHTML('GEO 数据由 Mihomo 管理，用于 GEOIP / GEOSITE 等规则匹配；默认随应用包内置，可在线更新。') + '</h3></div>' +
            '<div class="geo-controls">' +
              '<label class="geo-auto" for="geo-auto-update"><input type="checkbox" class="check" id="geo-auto-update"' + (s.geo_auto_update ? ' checked' : '') + '> 自动更新</label>' +
              '<span class="geo-period"><span>周期</span>' + ocSelectHTML('geo-interval', String(s.geo_update_interval_hours || 24), geoIntervalOptions, null, 'GEO 自动更新周期') + '</span>' +
              '<span class="autosave-state" id="geo-autosave-state">修改后自动保存</span>' +
              '<button type="button" class="btn icon small" data-action="geo-source-config" title="配置 GEO 数据下载来源" aria-label="配置 GEO 数据下载来源">' + icon('connections', 'sm') + '</button>' +
              '<button type="button" class="btn icon small primary" data-action="geo-update" id="geo-update-btn" title="立即更新 GEO 数据库" aria-label="立即更新 GEO 数据库">' + icon('download', 'sm') + '</button>' +
            '</div>' +
          '</div>' +
          '<div id="geo-info-box"><div class="loading-row">正在读取 GEO 数据信息…</div></div>' +
        '</section>';
    } else if (tab === 'overwrite') {
      body = state.overwrite.data
        ? overwriteFormHTML()
        : '<section class="card"><div class="loading-row">正在读取覆写配置…</div></section>';
    } else if (tab === 'tun') {
      body =
        '<form id="tun-form" novalidate>' +
          '<section class="card ow-master-card' + (tun.enable ? ' is-on' : '') + '" id="tun-master-card">' +
            '<label class="ow-master-bar" for="tun-enable">' +
              '<span class="switch-text">' +
                '<span class="ow-master-title">TUN代理总开关' + helpHTML('由内置 opencode-helper 授予内核能力，mihomo 接管 IPv4 流量；私网与回环默认直连。开启并保存后若内核运行中会自动重启以生效；关闭时停止创建 TUN 并清除内核文件能力。') +
                  '<span class="ow-master-badge' + (tun.enable ? ' on' : '') + '" id="tun-enable-badge">' + (tun.enable ? '已开启 · 接管 IPv4 流量' : '已关闭 · 仅保存配置') + '</span>' +
                '</span>' +
              '</span>' +
              '<input class="switch" id="tun-enable" type="checkbox"' + (tun.enable ? ' checked' : '') + '>' +
            '</label>' +
          '</section>' +
          '<section class="card ow-tun-status-card" data-action="tun-detail-toggle" title="点击展开 / 收起环境自检明细">' +
            '<div id="tun-status-box" class="status-panel"><div class="loading-row">正在读取 TUN 状态…</div></div>' +
          '</section>' +
          '<section class="card ow-tun-card">' +
            '<div class="tun-grid-3">' +
              '<div class="field"><label id="tun-stack-label">TUN 协议栈' + helpHTML('TUN 协议栈：mixed（推荐）/ mips / system / gVisor。') + '</label>' + ocSelectHTML('tun-stack', tun.stack, stackOptions, 'tun-stack-label') + '</div>' +
              '<div class="field"><label id="tun-congestion-label">TCP 拥塞控制' + helpHTML('TUN TCP 拥塞控制算法：内核默认 / bbr / cubic / reno。') + '</label>' + ocSelectHTML('tun-congestion', tun.congestion_controller, congestionOptions, 'tun-congestion-label') + '</div>' +
              '<div class="field"><label for="tun-mtu">MTU' + helpHTML('TUN 网卡 MTU，取值范围 1280-65535，默认 1500。') + '</label><input id="tun-mtu" type="number" min="1280" max="65535" step="1" required value="' + esc(tun.mtu) + '" placeholder="1500"></div>' +
            '</div>' +
            '<div class="ow-flag-grid">' +
              tunFlag('tun-auto-route', '自动路由', '自动把系统流量路由到 TUN', tun.auto_route) +
              tunFlag('tun-auto-redirect', 'Auto Redirect', 'Linux 自动配置 nftables/iptables TCP 重定向（需开启自动路由）', tun.auto_redirect) +
              tunFlag('tun-auto-detect-interface', '自动检测出口网卡', '自动选择实际的外网出口接口', tun.auto_detect_interface) +
              tunFlag('tun-dns', '劫持 DNS', '劫持 UDP/TCP 53 到 Mihomo DNS 模块', tun.dns_hijack) +
              tunFlag('tun-strict-route', '严格路由', '减少流量 / DNS 泄漏；复杂网络可能影响其他虚拟网卡', tun.strict_route) +
            '</div>' +
            '<div class="field"><label for="tun-bypass-cidrs">排除自定义网段' + helpHTML('每行一个 IPv4 / IPv6 CIDR；留空表示不额外排除（私网与回环仍默认直连）。') + '</label><textarea id="tun-bypass-cidrs" class="code-editor ow-textarea" spellcheck="false" autocomplete="off" wrap="off" placeholder="192.168.0.0/16&#10;10.0.0.0/8&#10;fc00::/7">' + esc(tun.bypass_cidrs.join('\n')) + '</textarea></div>' +
            '<div class="ow-alert ow-alert-warn" role="note"><span class="ow-alert-icon">!</span><span>注意：TUN 会修改 fnOS 的系统路由与 DNS 流向。默认关闭；配置不可用时可能影响访问互联网。</span></div>' +
          '</section>' +
          '<div class="form-top-bar">' +
            '<span class="hint">修改后点击保存生效；若内核正在运行会自动重启一次 mihomo。</span>' +
            '<div class="form-top-bar-actions">' +
              '<button type="submit" class="btn primary">保存 TUN</button>' +
            '</div>' +
          '</div>' +
        '</form>';
    } else if (tab === 'tproxy') {
      body =
        '<form id="tproxy-form" novalidate>' +
          '<section class="card ow-master-card' + (tproxy.enable ? ' is-on' : '') + '" id="tproxy-master-card">' +
            '<label class="ow-master-bar" for="tproxy-enable">' +
              '<span class="switch-text">' +
                '<span class="ow-master-title">TProxy代理总开关' + helpHTML('由内置 opencode-helper 写入 nftables TProxy 规则与策略路由，mihomo 监听 tproxy-port 接管 IPv4 流量；与 TUN 互斥，开启并保存会自动关闭 TUN；关闭时清理规则。开启并保存后若内核运行中会自动重启以生效。') +
                  '<span class="ow-master-badge' + (tproxy.enable ? ' on' : '') + '" id="tproxy-enable-badge">' + (tproxy.enable ? '已开启 · 接管 IPv4 流量' : '已关闭 · 仅保存配置') + '</span>' +
                '</span>' +
              '</span>' +
              '<input class="switch" id="tproxy-enable" type="checkbox"' + (tproxy.enable ? ' checked' : '') + '>' +
            '</label>' +
          '</section>' +
          '<section class="card ow-tun-status-card" data-action="tproxy-detail-toggle" title="点击展开 / 收起环境自检明细">' +
            '<div id="tproxy-status-box" class="status-panel"><div class="loading-row">正在读取 TProxy 状态…</div></div>' +
          '</section>' +
          '<section class="card ow-tun-card">' +
            '<div class="tun-grid-3">' +
              '<div class="field"><label for="tproxy-port">TProxy 监听端口' + helpHTML('mihomo tproxy-port 监听端口（TCP / UDP），默认 7895；必须与已启用代理端口及 DNS 端口不同。') + '</label><input id="tproxy-port" type="number" min="1" max="65535" step="1" required value="' + esc(tproxy.port) + '" placeholder="7895"></div>' +
              '<div class="field"><label>TProxy 转发范围' + helpHTML('nftables 规则仅处理 IPv4 流量；TCP 始终接管，UDP 由下方开关控制。') + '</label><div class="cell-sub">IPv4 · TCP' + (tproxy.udp ? ' / UDP' : '') + '（由 nftables 规则接管）</div></div>' +
              '<div class="field"><label>与 TUN 互斥' + helpHTML('同一时间只能启用 TUN 或 TProxy 其中一种透明代理方式；开启 TProxy 会自动关闭 TUN，反之亦然。') + '</label><div class="cell-sub">开启 TProxy 自动关闭 TUN</div></div>' +
            '</div>' +
            '<div class="ow-flag-grid">' +
              tproxyFlag('tproxy-udp', '转发 UDP', '开启后同时通过 TProxy 接管 UDP 流量；关闭时仅接管 TCP 流量。', tproxy.udp) +
            '</div>' +
            '<div class="field"><label for="tproxy-bypass-cidrs">排除自定义网段' + helpHTML('每行一个 IPv4 CIDR；留空表示不额外排除（私网与回环仍默认直连）。') + '</label><textarea id="tproxy-bypass-cidrs" class="code-editor ow-textarea" spellcheck="false" autocomplete="off" wrap="off" placeholder="192.168.0.0/16&#10;10.0.0.0/8">' + esc(tproxy.bypass_cidrs.join('\n')) + '</textarea></div>' +
            '<div class="ow-alert ow-alert-warn" role="note"><span class="ow-alert-icon">!</span><span>注意：TProxy 会通过 nftables 与策略路由接管本机及转发流量，且与 TUN 互斥。默认关闭；配置不可用时可能影响访问互联网。</span></div>' +
          '</section>' +
          '<div class="form-top-bar">' +
            '<span class="hint">修改后点击保存生效；若内核正在运行会自动重启一次 mihomo。开启 TProxy 会自动关闭 TUN。</span>' +
            '<div class="form-top-bar-actions">' +
              '<button type="submit" class="btn primary">保存 TProxy</button>' +
            '</div>' +
          '</div>' +
        '</form>';
    } else if (tab === 'sysproxy') {
      body =
        '<form id="sysproxy-form" novalidate>' +
          '<div class="sp-top-grid">' +
            '<label class="ow-flag-card ow-flag-top" for="sp-enable">' +
              '<span class="ow-flag-text"><strong>启用代理环境变量' + helpHTML('写入系统代理环境变量受管块，仅影响读取环境变量的新会话；关闭时仅移除本应用管理的配置块。') + '</strong><span class="hint">关闭时仅移除本应用管理的配置块</span></span>' +
              '<input class="switch" id="sp-enable" type="checkbox">' +
            '</label>' +
            '<label class="ow-flag-card ow-flag-top" for="sp-auto-follow">' +
              '<span class="ow-flag-text"><strong>自动跟随 Mixed Port' + helpHTML('混合代理端口变化时自动同步系统代理环境变量中的端口；关闭后仅在保存系统代理时更新端口。') + '</strong><span class="hint">端口变化时自动同步</span></span>' +
              '<input class="switch" id="sp-auto-follow" type="checkbox">' +
            '</label>' +
          '</div>' +
          '<section class="card ow-sysproxy-card">' +
            '<div class="card-head"><h3>代理绕过设置</h3></div>' +
            '<div class="sp-tags" id="sp-noproxy-tags"></div>' +
            '<div class="hint sp-field-hint">保存为 NO_PROXY；多个条目会以英文逗号分隔。</div>' +
          '</section>' +
          '<section class="card ow-sysproxy-card">' +
            '<div class="card-head"><h3>应用范围</h3></div>' +
            '<div class="sp-scope-grid">' +
              '<label class="sp-scope-card" for="sp-file-env"><span><strong>系统登录环境</strong><span class="sp-path">/etc/environment</span></span><input class="switch" id="sp-file-env" type="checkbox" value="/etc/environment"></label>' +
              '<label class="sp-scope-card" for="sp-file-profile"><span><strong>登录 Shell</strong><span class="sp-path">/etc/profile</span></span><input class="switch" id="sp-file-profile" type="checkbox" value="/etc/profile"></label>' +
              '<label class="sp-scope-card" for="sp-file-bashrc"><span><strong>Bash 交互环境</strong><span class="sp-path">/etc/bash.bashrc</span></span><input class="switch" id="sp-file-bashrc" type="checkbox" value="/etc/bash.bashrc"></label>' +
            '</div>' +
            '<div class="hint sp-field-hint">修改前会保留原文件其余内容，写入失败自动回滚；关闭后只移除本应用管理的配置块。新值主要对新登录会话生效。</div>' +
          '</section>' +
          '<div class="sp-detect-title">当前检测结果</div>' +
          '<div id="sysproxy-status-box" class="sp-detect-list"><div class="loading-row">正在读取系统代理状态…</div></div>' +
          '<div class="form-top-bar">' +
            '<span class="hint">修改后点击保存生效：开启写入、关闭清理受管块；新值主要对新登录会话生效。</span>' +
            '<div class="form-top-bar-actions">' +
              '<button type="submit" class="btn primary">保存系统代理</button>' +
            '</div>' +
          '</div>' +
        '</form>';
    }

    page.innerHTML =
      '<div class="settings-wrap">' +
        '<div class="settings-tabs" role="tablist" aria-label="设置分类">' + tabsHtml + '</div>' +
        '<div class="settings-panel" id="settings-panel">' + body + '</div>' +
      '</div>';
    const settingsContentReady = !(tab === 'overwrite' && !state.overwrite.data);
    if (settingsContentReady && settingsAnimTab !== tab) {
      settingsAnimTab = tab;
      const panel = $('#settings-panel');
      if (panel) panel.classList.add('is-entering');
    }

    if (tab === 'basic') {
      $$('#set-log-level-group [data-log-level]', page).forEach(function (btn) {
        btn.addEventListener('click', function () {
          const val = btn.dataset.logLevel || 'info';
          $$('#set-log-level-group [data-log-level]', page).forEach(function (b) {
            const on = b === btn;
            b.classList.toggle('on', on);
            b.setAttribute('aria-checked', on ? 'true' : 'false');
          });
          const hidden = $('#set-log-level');
          if (hidden) hidden.value = val;
          const desc = $('#set-log-level-desc');
          if (desc) desc.textContent = LOG_LEVEL_LABELS[val] || val;
          saveSettingsAuto(false);
        });
      });
      initOcSelect(page, 'geo-interval', geoIntervalOptions, function () { saveGeoConfig(); });
      initOcSelect(page, 'set-ui-theme', UI_THEME_OPTIONS, function (val) { saveAppearanceSetting({ ui_theme: val || 'system' }); });
      initOcSelect(page, 'set-editor-theme', EDITOR_THEME_OPTIONS, function (val) { saveAppearanceSetting({ editor_theme: val || 'auto' }); });
      initOcSelect(page, 'set-editor-syntax', EDITOR_SYNTAX_OPTIONS, function (val) { saveAppearanceSetting({ editor_syntax_theme: val || 'auto' }); });
      const menuIconSwitch = $('#set-menu-icon-only');
      if (menuIconSwitch) menuIconSwitch.addEventListener('change', function () { saveAppearanceSetting({ menu_icon_only: menuIconSwitch.checked }); });
      loadCoreInfo();
      loadGeoInfo();
      const syncPortRows = function () {
        ['set-mixed-enabled', 'set-socks-enabled', 'set-http-enabled'].forEach(function (id) {
          const sw = document.getElementById(id);
          if (!sw) return;
          const row = sw.closest('.port-row');
          if (row) row.classList.toggle('is-off', !sw.checked);
        });
      };
      const mixed = $('#set-mixed');
      if (mixed) {
        mixed.addEventListener('input', function () {
          const lan = $('#lan-addr');
          if (lan) lan.textContent = hostAddress() + ':' + (mixed.value || '');
        });
      }
      ['set-mixed', 'set-socks-port', 'set-http-port'].forEach(function (id) {
        const el = document.getElementById(id);
        if (el) el.addEventListener('change', function () { saveSettingsAuto(true); });
      });
      ['set-mixed-enabled', 'set-socks-enabled', 'set-http-enabled'].forEach(function (id) {
        const el = document.getElementById(id);
        if (el) el.addEventListener('change', function () { syncPortRows(); saveSettingsAuto(false); });
      });
      syncPortRows();
      ['set-lan', 'set-ipv6', 'set-unified-delay'].forEach(function (id) {
        const el = document.getElementById(id);
        if (el) el.addEventListener('change', function () { scheduleSettingsAutoSave(120, false); });
      });
      const geoAuto = $('#geo-auto-update');
      if (geoAuto) geoAuto.addEventListener('change', function () { saveGeoConfig(); });
    } else if (tab === 'overwrite') {
      if (state.overwrite.data) initOverwriteForm();
    } else if (tab === 'tun') {
      state.tun.detailOpen = false;
      initOcSelect(page, 'tun-stack', stackOptions, null);
      initOcSelect(page, 'tun-congestion', congestionOptions, null);
      const tunEnable = $('#tun-enable');
      if (tunEnable) tunEnable.addEventListener('change', function () { updateTunMasterCard(); });
    } else if (tab === 'tproxy') {
      state.tproxy.detailOpen = false;
      const tpEnable = $('#tproxy-enable');
      if (tpEnable) tpEnable.addEventListener('change', function () { updateTProxyMasterCard(); });
      loadTProxyStatus();
    } else if (tab === 'sysproxy') {
      state.spNoProxyTags = [];
      renderSpNoProxyTags();
      // 应用范围开关与下方“当前检测结果”卡片联动显示 / 隐藏
      $$('.sp-scope-card input[type="checkbox"]', page).forEach(function (input) {
        input.addEventListener('change', function () { renderSysProxyStatusBox(); });
      });
    }
  }

  async function toggleMenuIconMode() {
    const cur = !!(state.settings && state.settings.menu_icon_only);
    const next = !cur;
    if (state.settings) state.settings.menu_icon_only = next;
    if (state.status && state.status.settings) state.status.settings.menu_icon_only = next;
    const sw = document.getElementById('set-menu-icon-only');
    if (sw) sw.checked = next;
    applyMenuIconMode();
    updateChrome();
    await saveAppearanceSetting({ menu_icon_only: next });
  }

  async function cycleUITheme() {
    const cur = uiThemeSetting();
    const next = cur === 'system' ? 'light' : (cur === 'light' ? 'dark' : 'system');
    if (state.settings) state.settings.ui_theme = next;
    if (state.status && state.status.settings) state.status.settings.ui_theme = next;
    const sel = document.getElementById('set-ui-theme');
    if (sel && typeof sel._ocSetValue === 'function') sel._ocSetValue(next);
    applyUITheme();
    updateChrome();
    await saveAppearanceSetting({ ui_theme: next });
  }

  async function saveAppearanceSetting(patch) {
    const ind = document.getElementById('appearance-autosave-state');
    if (ind) { ind.textContent = '保存中…'; ind.className = 'autosave-state'; }
    try {
      const res = await api('/api/settings', { method: 'PUT', body: patch });
      if (res && res.settings) {
        state.settings = res.settings;
        if (state.status) state.status.settings = res.settings;
      }
      applyUITheme();
      applyMenuIconMode();
      const miSwitch = document.getElementById('set-menu-icon-only');
      if (miSwitch) miSwitch.checked = !!(state.settings && state.settings.menu_icon_only);
      refreshMonacoThemes();
      if (ind) { ind.textContent = '已自动保存'; ind.className = 'autosave-state ok'; }
      updateChrome();
    } catch (err) {
      if (ind) { ind.textContent = '保存失败'; ind.className = 'autosave-state err'; }
      toast((err && err.message) || '保存外观设置失败', 'error');
    }
  }

  let settingsAutoTimer = null;
  let settingsAutoSaving = false;

  function scheduleSettingsAutoSave(delay, notifyInvalid) {
    if (settingsAutoTimer) clearTimeout(settingsAutoTimer);
    settingsAutoTimer = setTimeout(function () {
      settingsAutoTimer = null;
      saveSettingsAuto(notifyInvalid);
    }, typeof delay === 'number' ? delay : 150);
  }

  async function saveSettingsAuto(notifyInvalid) {
    const form = $('#settings-form');
    if (!form) return;
    const inds = [$('#settings-autosave-state'), $('#ports-autosave-state')].filter(Boolean);
    const setInd = function (text, cls) {
      inds.forEach(function (el) { el.textContent = text; el.className = 'autosave-state' + (cls ? ' ' + cls : ''); });
    };
    const readPort = function (id, label, inputId) {
      const el = document.getElementById(id);
      const n = Number(el ? el.value : '');
      if (!Number.isInteger(n) || n < 1 || n > 65535) {
        if (notifyInvalid) {
          toast(label + '必须是 1-65535 之间的整数', 'error');
          if (el) { el.focus(); el.select && el.select(); }
        }
        return null;
      }
      return n;
    };
    const mixed = readPort('set-mixed', '混合代理端口', 'set-mixed');
    if (mixed === null) return;
    const socks = readPort('set-socks-port', 'SOCKS5 代理端口', 'set-socks-port');
    if (socks === null) return;
    const httpPort = readPort('set-http-port', 'HTTP(S) 代理端口', 'set-http-port');
    if (httpPort === null) return;
    if (settingsAutoSaving) {
      scheduleSettingsAutoSave(250, false);
      return;
    }
    settingsAutoSaving = true;
    setInd('保存中…', '');
    const checked = function (id) { const el = document.getElementById(id); return !!(el && el.checked); };
    const body = {
      mixed_port: mixed,
      mixed_port_enabled: checked('set-mixed-enabled'),
      socks_port: socks,
      socks_port_enabled: checked('set-socks-enabled'),
      http_port: httpPort,
      http_port_enabled: checked('set-http-enabled'),
      allow_lan: checked('set-lan'),
      log_level: formFieldValue('set-log-level'),
      ipv6: checked('set-ipv6'),
      unified_delay: checked('set-unified-delay')
    };
    try {
      const res = await api('/api/settings', { method: 'PUT', body: body });
      if (res && res.settings) {
        state.settings = res.settings;
        if (state.status) state.status.settings = res.settings;
      }
      setInd('已自动保存', 'ok');
      showWarnings(res && res.warnings);
      await refreshStatus(true).catch(function () {});
      updateChrome();
    } catch (err) {
      setInd('保存失败', 'err');
      toast((err && err.message) || '保存设置失败', 'error');
    } finally {
      settingsAutoSaving = false;
    }
  }

  async function saveSettingsForm(form) {
    const val = function (id) { const el = $('#' + id); return el ? el.value : ''; };
    const mixed = Number(val('set-mixed'));
    if (!Number.isInteger(mixed) || mixed < 1 || mixed > 65535) {
      toast('代理端口必须是 1-65535 之间的整数', 'error');
      const el = $('#set-mixed');
      if (el) { el.focus(); el.select && el.select(); }
      return;
    }
    const body = {
      mixed_port: mixed,
      allow_lan: !!(document.getElementById('set-lan') && document.getElementById('set-lan').checked),
      log_level: formFieldValue('set-log-level'),
      ipv6: !!(document.getElementById('set-ipv6') && document.getElementById('set-ipv6').checked),
      unified_delay: !!(document.getElementById('set-unified-delay') && document.getElementById('set-unified-delay').checked)
    };
    const submit = form.querySelector('button[type="submit"]');
    if (submit) submit.disabled = true;
    try {
      const res = await api('/api/settings', { method: 'PUT', body: body });
      if (res && res.settings) {
        state.settings = res.settings;
        if (state.status) state.status.settings = res.settings;
      }
      toast('设置已保存', 'ok');
      showWarnings(res && res.warnings);
      await refreshStatus(true).catch(function () {});
      updateChrome();
    } catch (err) {
      toast((err && err.message) || '保存设置失败', 'error');
    } finally {
      if (submit && document.body.contains(submit)) submit.disabled = false;
    }
  }

  async function openRuntimePreview() {
    try {
      const res = await api('/api/runtime-config');
      const config = res.config || '';
      let editor = null;
      openDialog({
        title: '运行配置预览',
        sub: '以下是当前配置文件经过设置与覆写注入后交给 mihomo 的最终配置（密钥已隐藏）。',
        xl: true,
        body:
          '<div class="file-modal-bar">' +
            '<span class="lang-badge">' + esc(monacoLanguageLabel('yaml')) + '</span>' +
            '<span class="monaco-status">只读预览</span>' +
            '<span class="hint">使用 Monaco 只读模式，支持语法高亮、折叠与 Ctrl/⌘ + F 搜索，内容不可编辑</span>' +
          '</div>' +
          '<div id="monaco-host" class="monaco-host"><div class="loading-row">正在加载 Monaco 编辑器…</div></div>',
        cancelText: '关闭',
        hideConfirm: true,
        onOpen: async function (dlg) {
          const host = $('#monaco-host', dlg);
          try {
            const monaco = await loadMonacoEditor();
            if (!dlg.open || !host || !document.body.contains(host)) return;
            host.innerHTML = '';
            editor = createMonaco(monaco, host, config, 'yaml', { readOnly: true });
            state.modalEditor = editor;
          } catch (err) {
            if (host) host.innerHTML = '<pre class="modal-pre" style="margin:0;border:0;height:100%;max-height:none">' + esc(config) + '</pre>';
            toast('Monaco 编辑器加载失败，已使用纯文本预览', 'error', 8000);
          }
        }
      });
    } catch (err) {
      toast((err && err.message) || '获取运行配置失败', 'error');
    }
  }

  // ---------- TUN 透明代理（可选本地 helper） ----------

  async function loadTunStatus() {
    try {
      const res = await api('/api/tun/status');
      state.tun.status = res || {};
    } catch (err) {
      state.tun.status = { installed: false, available: false, helper_error: (err && err.message) || '读取 TUN 状态失败' };
    }
    renderTunStatusBox();
    updateTunControls();
    return state.tun.status;
  }

  function updateTunControls() {
    const st = state.tun.status || {};
    const enable = document.getElementById('tun-enable');
    if (!enable) return;
    const savedEnabled = !!(state.status && state.status.settings && state.status.settings.tun_enable);
    if ((!st.available || !st.tun_device) && !savedEnabled) {
      enable.disabled = true;
      enable.checked = false;
      enable.title = !st.available ? 'opencode-helper 辅助组件未运行，请重启应用或查看应用日志' : '未检测到 /dev/net/tun，当前环境不支持 TUN';
    } else {
      enable.disabled = false;
      enable.title = '';
    }
    updateTunMasterCard();
  }

  function updateTunMasterCard() {
    const enable = document.getElementById('tun-enable');
    if (!enable) return;
    const card = document.getElementById('tun-master-card');
    const badge = document.getElementById('tun-enable-badge');
    const unavailable = !!enable.disabled;
    const on = !!enable.checked;
    if (card) card.classList.toggle('is-on', on && !unavailable);
    if (badge) {
      badge.textContent = unavailable ? '当前环境不可用' : on ? '已开启 · 接管 IPv4 流量' : '已关闭 · 仅保存配置';
      badge.classList.toggle('on', on && !unavailable);
    }
  }

  function renderTunStatusBox() {
    const box = document.getElementById('tun-status-box');
    if (!box) return;
    const st = state.tun.status;
    if (!st) {
      box.innerHTML = '<div class="loading-row">正在读取 TUN 状态…</div>';
      return;
    }
    const row = function (label, statusHtml, desc) {
      return '<tr><td>' + esc(label) + '</td><td class="tun-st-status">' + statusHtml + '</td><td class="tun-st-desc">' + desc + '</td></tr>';
    };
    const rows = [];
    const h = st.helper || {};
    const paths = Array.isArray(st.core_paths) ? st.core_paths : [];
    const caps = st.core_caps || {};
    let summaryCls = 'ok';
    let summaryBadge = '可用';
    let summaryText = '当前 Mihomo 具备 TUN 所需权限，可直接启用';
    if (!st.available) {
      summaryCls = 'err';
      summaryBadge = '不可用';
      summaryText = st.installed ? 'opencode-helper 辅助组件不可用，请重启应用或查看 opencode-helper.log' : 'opencode-helper 未运行，请重启应用或查看 opencode-helper.log';
    } else if (!st.tun_device) {
      summaryCls = 'err';
      summaryBadge = '不可用';
      summaryText = '未检测到 /dev/net/tun，当前环境无法启用 TUN';
    }
    const open = !!state.tun.detailOpen;
    let html = '<div class="tun-summary">' +
      '<span class="badge ' + summaryCls + '">' + esc(summaryBadge) + '</span>' +
      '<span class="tun-summary-text">' + esc(summaryText) + '</span>' +
      '<button type="button" class="btn small" data-action="tun-detail-toggle" aria-expanded="' + (open ? 'true' : 'false') + '">' + esc(open ? '收起明细' : '环境自检') + icon(open ? 'arrowUp' : 'arrowDown', 'sm') + '</button>' +
      '</div>';
    if (open) {
      if (st.available) {
        rows.push(row('opencode-helper',
          '<span class="badge ok">可用</span> <span class="mono">' + esc('v' + String(h.version || '?').replace(/^v/, '')) + '</span>',
          '随包内置的受限 root 辅助组件，用于授予内核 TUN 文件能力'));
      } else {
        const label = st.installed ? '不可用' : '未运行';
        rows.push(row('opencode-helper',
          '<span class="badge ' + (st.installed ? 'warn' : 'err') + '">' + esc(label) + '</span>',
          '随包内置的受限 root 辅助组件，用于授予内核 TUN 文件能力；' + esc(st.helper_error || '未检测到 opencode-helper，可尝试重启应用或查看 opencode-helper.log')));
      }
      rows.push(row('/dev/net/tun',
        '<span class="badge ' + (st.tun_device ? 'ok' : 'err') + '">' + (st.tun_device ? '存在' : '缺失') + '</span>',
        'TUN 设备节点；缺失时当前环境无法创建 TUN'));
      if (paths.length) {
        const capped = paths.filter(function (p) { return !!caps[p]; }).length;
        let capBadge = '<span class="badge">尚未授予</span>';
        if (capped === paths.length) capBadge = '<span class="badge ok">已具备</span>';
        else if (capped > 0) capBadge = '<span class="badge warn">部分具备（' + capped + '/' + paths.length + '）</span>';
        rows.push(row('内核文件能力', capBadge, '需要 <code>CAP_NET_ADMIN</code> / <code>CAP_NET_RAW</code> 文件能力；开启 TUN 并保存后由 opencode-helper 自动授予'));
      } else {
        rows.push(row('内核文件能力', '<span class="badge err">未找到内核</span>', '未找到 mihomo 内核文件，请检查应用安装完整性'));
      }
      const tunOn = !!(st.tun_settings && st.tun_settings.enable);
      let tunDesc = '启用后 mihomo 接管 IPv4 流量，私网与回环默认直连';
      if (st.core_running === false) tunDesc = '内核未运行，启动内核后才会创建 TUN';
      rows.push(row('TUN 状态',
        '<span class="badge ' + (tunOn ? 'accent' : '') + '">' + (tunOn ? '已开启' : '未开启') + '</span>',
        tunDesc));
      html += '<div class="tun-detail-box"><table class="tun-status-table"><thead><tr><th>项目</th><th>状态</th><th>说明</th></tr></thead><tbody>' + rows.join('') + '</tbody></table>';
      (h.warnings || []).forEach(function (w) { html += '<div class="tun-warn">' + esc(w) + '</div>'; });
      if (st.caps_error) html += '<div class="tun-warn">' + esc(st.caps_error) + '</div>';
      if (st.last_error) html += '<div class="tun-warn">' + esc(st.last_error) + '</div>';
      html += '</div>';
    }
    box.innerHTML = html;
  }

  function renderPreflightBody(pf) {
    const checks = (pf && pf.checks) || [];
    let html = '';
    if (pf && pf.helper_error) html += '<div class="tun-warn" style="margin: 0 0 10px">' + esc(pf.helper_error) + '</div>';
    if (!checks.length) html += '<div class="loading-row">没有检查结果</div>';
    checks.forEach(function (c) {
      const cls = c.ok ? 'ok' : (c.required ? 'err' : 'warn');
      const label = c.ok ? '通过' : (c.required ? '必需' : '提示');
      html += '<div class="pf-row"><span class="pf-name">' + esc(c.name) + ' <span class="badge ' + cls + '">' + label + '</span></span><span class="pf-detail">' + esc(c.detail || '') + '</span></div>';
    });
    return html;
  }

  async function tunPreflight() {
    try {
      const res = await api('/api/tun/preflight', { method: 'POST' });
      openDialog({
        title: 'TUN 环境自检',
        sub: '以下检查均为只读操作（不会修改内核文件能力、路由或系统配置）。如需在真机收集更完整信息，请以管理员身份执行 <code>scripts/tun-helper/preflight.sh</code>。',
        body: renderPreflightBody(res),
        cancelText: '关闭',
        hideConfirm: true,
        wide: true
      });
    } catch (err) {
      toast((err && err.message) || '环境自检失败', 'error', 9000);
    }
  }

  async function saveTunForm(form) {
    const lines = function (id) {
      const el = $('#' + id);
      return el ? el.value.split('\n').map(function (s) { return s.trim(); }).filter(Boolean) : [];
    };
    const checked = function (id) { return !!(document.getElementById(id) && document.getElementById(id).checked); };
    const mtu = Number(formFieldValue('tun-mtu'));
    if (!Number.isInteger(mtu) || mtu < 1280 || mtu > 65535) {
      toast('TUN MTU 必须是 1280-65535 之间的整数', 'error');
      const el = document.getElementById('tun-mtu');
      if (el) { el.focus(); el.select && el.select(); }
      return;
    }
    const body = {
      enable: checked('tun-enable'),
      stack: formFieldValue('tun-stack') || 'mixed',
      congestion_controller: formFieldValue('tun-congestion') || '',
      mtu: mtu,
      auto_route: checked('tun-auto-route'),
      auto_redirect: checked('tun-auto-redirect'),
      auto_detect_interface: checked('tun-auto-detect-interface'),
      dns_hijack: checked('tun-dns'),
      strict_route: checked('tun-strict-route'),
      bypass_cidrs: lines('tun-bypass-cidrs')
    };
    const submit = form.querySelector('button[type="submit"]');
    if (submit) submit.disabled = true;
    try {
      const res = await api('/api/tun', { method: 'PUT', body: body });
      if (res && res.settings) {
        state.settings = res.settings;
        if (state.status) state.status.settings = res.settings;
      }
      toast('TUN 设置已保存', 'ok');
      showWarnings(res && res.warnings);
      await refreshStatus(true).catch(function () {});
      updateChrome();
      if (route.page === 'settings') {
        renderSettings();
        await loadTunStatus();
      }
    } catch (err) {
      toast((err && err.message) || '保存 TUN 设置失败', 'error', 9000);
      if (route.page === 'settings') {
        await refreshStatus(true).catch(function () {});
        renderSettings();
        await loadTunStatus();
      }
    } finally {
      if (submit && document.body.contains(submit)) submit.disabled = false;
    }
  }

  // ---------- TProxy 透明代理（nftables + 策略路由，与 TUN 互斥） ----------

  async function loadTProxyStatus() {
    try {
      const res = await api('/api/tproxy/status');
      state.tproxy.status = res || {};
    } catch (err) {
      state.tproxy.status = { installed: false, available: false, supported: false, helper_error: (err && err.message) || '读取 TProxy 状态失败' };
    }
    renderTProxyStatusBox();
    updateTProxyControls();
    return state.tproxy.status;
  }

  function updateTProxyControls() {
    const st = state.tproxy.status || {};
    const enable = document.getElementById('tproxy-enable');
    if (!enable) return;
    const savedEnabled = !!(state.status && state.status.settings && state.status.settings.tproxy_enable);
    if ((!st.available || !st.supported) && !savedEnabled) {
      enable.disabled = true;
      enable.checked = false;
      enable.title = !st.available ? 'opencode-helper 辅助组件未运行，请重启应用或查看应用日志' : '需要 nftables（nft）与 iproute2（ip）命令，当前环境不支持 TProxy';
    } else {
      enable.disabled = false;
      enable.title = '';
    }
    updateTProxyMasterCard();
  }

  function updateTProxyMasterCard() {
    const enable = document.getElementById('tproxy-enable');
    if (!enable) return;
    const card = document.getElementById('tproxy-master-card');
    const badge = document.getElementById('tproxy-enable-badge');
    const unavailable = !!enable.disabled;
    const on = !!enable.checked;
    if (card) card.classList.toggle('is-on', on && !unavailable);
    if (badge) {
      badge.textContent = unavailable ? '当前环境不可用' : on ? '已开启 · 接管 IPv4 流量' : '已关闭 · 仅保存配置';
      badge.classList.toggle('on', on && !unavailable);
    }
  }

  function renderTProxyStatusBox() {
    const box = document.getElementById('tproxy-status-box');
    if (!box) return;
    const st = state.tproxy.status;
    if (!st) {
      box.innerHTML = '<div class="loading-row">正在读取 TProxy 状态…</div>';
      return;
    }
    const checks = Array.isArray(st.checks) ? st.checks : [];
    let summaryCls = 'ok';
    let summaryBadge = '可用';
    let summaryText = '当前环境支持 nftables TProxy，可直接启用';
    if (!st.available) {
      summaryCls = 'err';
      summaryBadge = '不可用';
      summaryText = st.installed ? 'opencode-helper 辅助组件不可用，请重启应用或查看 opencode-helper.log' : 'opencode-helper 未运行，请重启应用或查看 opencode-helper.log';
    } else if (!st.supported) {
      summaryCls = 'err';
      summaryBadge = '不可用';
      summaryText = '缺少 nftables（nft）或 iproute2（ip）命令，当前环境无法启用 TProxy';
    }
    const open = !!state.tproxy.detailOpen;
    let html = '<div class="tun-summary">' +
      '<span class="badge ' + summaryCls + '">' + esc(summaryBadge) + '</span>' +
      '<span class="tun-summary-text">' + esc(summaryText) + '</span>' +
      '<button type="button" class="btn small" data-action="tproxy-detail-toggle" aria-expanded="' + (open ? 'true' : 'false') + '">' + esc(open ? '收起明细' : '环境自检') + icon(open ? 'arrowUp' : 'arrowDown', 'sm') + '</button>' +
      '</div>';
    if (open) {
      const rows = checks.map(function (c) {
        const badge = c.ok ? '<span class="badge ok">通过</span>' : '<span class="badge ' + (c.required ? 'err' : 'warn') + '">' + (c.required ? '必需' : '提示') + '</span>';
        return '<tr><td>' + esc(c.name || '') + '</td><td class="tun-st-status">' + badge + '</td><td class="tun-st-desc">' + esc(c.detail || '') + '</td></tr>';
      }).join('');
      html += '<div class="tun-detail-box"><table class="tun-status-table"><thead><tr><th>项目</th><th>状态</th><th>说明</th></tr></thead><tbody>' + rows + '</tbody></table>';
      const h = st.helper || {};
      (h.warnings || []).forEach(function (w) { html += '<div class="tun-warn">' + esc(w) + '</div>'; });
      if (st.last_error) html += '<div class="tun-warn">' + esc(st.last_error) + '</div>';
      html += '</div>';
    }
    box.innerHTML = html;
  }

  async function saveTProxyForm(form) {
    const lines = function (id) {
      const el = $('#' + id);
      return el ? el.value.split('\n').map(function (s) { return s.trim(); }).filter(Boolean) : [];
    };
    const checked = function (id) { return !!(document.getElementById(id) && document.getElementById(id).checked); };
    const port = Number(formFieldValue('tproxy-port'));
    if (!Number.isInteger(port) || port < 1 || port > 65535) {
      toast('TProxy 端口必须是 1-65535 之间的整数', 'error');
      const el = document.getElementById('tproxy-port');
      if (el) { el.focus(); el.select && el.select(); }
      return;
    }
    const body = {
      enable: checked('tproxy-enable'),
      port: port,
      udp: checked('tproxy-udp'),
      bypass_cidrs: lines('tproxy-bypass-cidrs')
    };
    const submit = form.querySelector('button[type="submit"]');
    if (submit) submit.disabled = true;
    try {
      const res = await api('/api/tproxy', { method: 'PUT', body: body });
      if (res && res.settings) {
        state.settings = res.settings;
        if (state.status) state.status.settings = res.settings;
      }
      toast('TProxy 设置已保存', 'ok');
      showWarnings(res && res.warnings);
      await refreshStatus(true).catch(function () {});
      updateChrome();
      if (route.page === 'settings') {
        renderSettings();
        await loadTProxyStatus();
      }
    } catch (err) {
      toast((err && err.message) || '保存 TProxy 设置失败', 'error', 9000);
      if (route.page === 'settings') {
        await refreshStatus(true).catch(function () {});
        renderSettings();
        await loadTProxyStatus();
      }
    } finally {
      if (submit && document.body.contains(submit)) submit.disabled = false;
    }
  }

  // ---------- 系统代理环境变量 ----------

  const SP_FILES = ['/etc/environment', '/etc/profile', '/etc/bash.bashrc'];

  async function loadSysProxyStatus() {
    try {
      const res = await api('/api/system-proxy');
      state.sysproxy = res || {};
    } catch (err) {
      state.sysproxy = { available: false, helper_error: (err && err.message) || '读取系统代理状态失败' };
    }
    const st = state.sysproxy || {};
    const en = document.getElementById('sp-enable');
    const auto = document.getElementById('sp-auto-follow');
    if (en) {
      en.checked = !!st.enabled;
      en.disabled = !st.available && !st.enabled;
    }
    if (auto) auto.checked = st.auto_follow_port !== false;
    const scope = Array.isArray(st.scope) && st.scope.length ? st.scope : SP_FILES;
    ['sp-file-env', 'sp-file-profile', 'sp-file-bashrc'].forEach(function (id) {
      const input = document.getElementById(id);
      if (input) input.checked = scope.indexOf(input.value) >= 0;
    });
    const raw = String(st.no_proxy || '');
    const tags = raw.split(',').map(function (x) { return x.trim(); }).filter(Boolean);
    state.spNoProxyTags = tags.length ? tags : ['localhost', '127.0.0.1', '::1'];
    renderSpNoProxyTags();
    renderSysProxyStatusBox();
    return state.sysproxy;
  }

  function renderSpNoProxyTags() {
    const wrap = document.getElementById('sp-noproxy-tags');
    if (!wrap) return;
    const tags = Array.isArray(state.spNoProxyTags) ? state.spNoProxyTags : [];
    wrap.innerHTML = tags.map(function (t, i) {
      return '<span class="sp-tag"><span>' + esc(t) + '</span><button type="button" data-sp-tag-remove="' + i + '" aria-label="移除 ' + esc(t) + '">×</button></span>';
    }).join('');
    const input = document.createElement('input');
    input.id = 'sp-noproxy-input';
    input.type = 'text';
    input.className = 'sp-tag-input';
    input.placeholder = '输入域名、IP 或 CIDR，按回车添加';
    input.autocomplete = 'off';
    input.spellcheck = false;
    wrap.appendChild(input);
    wrap.querySelectorAll('[data-sp-tag-remove]').forEach(function (btn) {
      btn.addEventListener('click', function () {
        state.spNoProxyTags.splice(Number(btn.dataset.spTagRemove), 1);
        renderSpNoProxyTags();
      });
    });
    input.addEventListener('keydown', function (ev) {
      if (ev.key === 'Enter' || ev.key === ',') {
        ev.preventDefault();
        addSpNoProxyValue(input.value);
      } else if (ev.key === 'Backspace' && !input.value && state.spNoProxyTags.length) {
        state.spNoProxyTags.pop();
        renderSpNoProxyTags();
      }
    });
    input.addEventListener('blur', function () {
      if (input.value.trim()) addSpNoProxyValue(input.value);
    });
  }

  function addSpNoProxyValue(raw) {
    const parts = String(raw || '').split(/[,\n]+/).map(function (x) { return x.trim(); }).filter(Boolean);
    if (!parts.length) return;
    state.spNoProxyTags = Array.isArray(state.spNoProxyTags) ? state.spNoProxyTags : [];
    parts.forEach(function (p) {
      if (state.spNoProxyTags.indexOf(p) < 0) state.spNoProxyTags.push(p);
    });
    renderSpNoProxyTags();
    const input = document.getElementById('sp-noproxy-input');
    if (input) input.focus();
  }

  function renderSysProxyStatusBox() {
    const box = document.getElementById('sysproxy-status-box');
    if (!box) return;
    const st = state.sysproxy;
    if (!st) {
      box.innerHTML = '<div class="loading-row">正在读取系统代理状态…</div>';
      return;
    }
    let html = '';
    if (!st.available) {
      html += '<div class="ow-alert ow-alert-warn" role="note"><span class="ow-alert-icon">!</span><span>opencode-helper 未运行或不可用，无法修改系统代理环境变量：' + esc(st.helper_error || '未检测到 opencode-helper') + '</span></div>';
    }
    const files = Array.from(document.querySelectorAll('.sp-scope-card input[type="checkbox"]:checked')).map(function (i) { return i.value; });
    const entries = st.entries || {};
    if (!files.length) {
      html += '<div class="sp-detect-empty sp-detect-none">未选择应用范围，暂无检测结果</div>';
    }
    files.forEach(function (f) {
      const list = Array.isArray(entries[f]) ? entries[f] : [];
      const hasManaged = !!(st.present && st.present[f]);
      const detected = list.length > 0 || hasManaged;
      html += '<div class="sp-detect-card">' +
        '<div class="sp-detect-head"><strong>' + esc(f) + '</strong><span class="badge ' + (detected ? 'ok' : 'outline') + '">' + (detected ? '已检测到代理设置' : '未设置') + '</span></div>';
      if (!list.length) {
        html += '<div class="sp-detect-empty">' + (hasManaged ? '已写入受管代理块（未解析到环境变量）' : '未设置代理环境变量') + '</div>';
      } else {
        html += '<div class="sp-env-grid">' + list.map(function (item) {
          return '<div class="sp-env-item"><span class="sp-env-key">' + esc(item.key) + '</span><span class="sp-env-val">' + esc(item.value) + '</span><span class="sp-env-line">L' + esc(item.line) + '</span></div>';
        }).join('') + '</div>';
      }
      html += '</div>';
    });
    box.innerHTML = html;
  }

  async function saveSysProxyForm(form) {
    const extra = document.getElementById('sp-noproxy-input');
    if (extra && extra.value.trim()) addSpNoProxyValue(extra.value);
    const enable = !!(document.getElementById('sp-enable') && document.getElementById('sp-enable').checked);
    const autoFollow = !!(document.getElementById('sp-auto-follow') && document.getElementById('sp-auto-follow').checked);
    const files = Array.from(form.querySelectorAll('.sp-scope-card input[type="checkbox"]:checked')).map(function (i) { return i.value; });
    if (!files.length) {
      toast('请至少选择一个系统代理应用范围', 'error');
      return;
    }
    const body = {
      enable: enable,
      no_proxy: (state.spNoProxyTags || []).join(','),
      auto_follow_port: autoFollow,
      files: files
    };
    const submit = form.querySelector('button[type="submit"]');
    if (submit) submit.disabled = true;
    try {
      const res = await api('/api/system-proxy', { method: 'PUT', body: body });
      if (res && res.system) state.sysproxy = res.system;
      toast(enable ? '系统代理环境变量已启用' : '系统代理环境变量已关闭', 'ok');
      if (route.page === 'settings') {
        renderSettings();
        await loadSysProxyStatus();
      }
    } catch (err) {
      toast((err && err.message) || '保存系统代理设置失败', 'error', 9000);
      if (route.page === 'settings') await loadSysProxyStatus();
    } finally {
      if (submit && document.body.contains(submit)) submit.disabled = false;
    }
  }

  // ---------- 内核操作 ----------

  async function coreAction(action) {
    if (state.busy.core) return;
    state.busy.core = true;
    updateChrome();
    try {
      await api('/api/core/' + action, { method: 'POST' });
      toast(action === 'stop' ? '内核已停止' : action === 'restart' ? '内核已重启' : '内核已启动', 'ok');
    } catch (err) {
      toast((err && err.message) || '内核操作失败', 'error', 8000);
    } finally {
      state.busy.core = false;
      await refreshStatus(true).catch(function () {});
      updateChrome();
      if (route.page === 'overview') {
        renderOverview();
        loadOverviewStats();
        loadOverviewEgress(true);
      } else if (route.page === 'panel') {
        renderPanel();
      }
    }
  }

  // ---------- 全局事件 ----------

  document.addEventListener('pointerenter', function (ev) {
    const btn = ev.target && ev.target.closest ? ev.target.closest('.help-tip') : null;
    if (btn) adjustHelpTip(btn);
  }, true);
  document.addEventListener('pointerleave', function (ev) {
    const btn = ev.target && ev.target.closest ? ev.target.closest('.help-tip') : null;
    if (btn && helpTipBtn === btn && !btn.classList.contains('is-open')) hideHelpTip();
  }, true);
  document.addEventListener('focusin', function (ev) {
    const btn = ev.target && ev.target.closest ? ev.target.closest('.help-tip') : null;
    if (btn) adjustHelpTip(btn);
  });
  document.addEventListener('focusout', function (ev) {
    const btn = ev.target && ev.target.closest ? ev.target.closest('.help-tip') : null;
    if (btn && helpTipBtn === btn && !btn.classList.contains('is-open')) hideHelpTip();
  });
  window.addEventListener('resize', function () { if (helpTipBtn) adjustHelpTip(helpTipBtn); closeSubMenus(); });
  window.addEventListener('scroll', function (ev) {
    if (!state.subMoreOpen) return;
    if (ev.target && ev.target.closest && ev.target.closest('.sub-menu')) return;
    closeSubMenus();
  }, true);
  window.addEventListener('scroll', function () { if (helpTipBtn) { if (helpTipBtn.isConnected) adjustHelpTip(helpTipBtn); else hideHelpTip(); } }, true);
  document.addEventListener('click', function (ev) {
    const helpBtn = ev.target && ev.target.closest ? ev.target.closest('.help-tip') : null;
    if (helpBtn) {
      ev.preventDefault();
      ev.stopPropagation();
      const wasOpen = helpBtn.classList.contains('is-open');
      closeHelpTips();
      if (!wasOpen) {
        helpBtn.classList.add('is-open');
        adjustHelpTip(helpBtn);
      } else {
        hideHelpTip();
      }
      return;
    }
    closeHelpTips();
    if (ocSelectOpen && !ev.target.closest('.oc-select-fixed')) closeOcSelect();
    const el = ev.target.closest('[data-action]');
    if (!el) {
      if (!ev.target.closest('.oc-select')) closeOverviewSelects();
      if (!ev.target.closest('.sub-more')) closeSubMenus();
      // 点击代理组标题区域（非按钮控件）也可折叠 / 展开
      const head = ev.target.closest('.proxy-group-head[data-group]');
      if (head && !ev.target.closest('button, a, input, select, label')) {
        panelToggleGroup(head.dataset.group);
      }
      return;
    }
    if (el.disabled) return;
    const action = el.dataset.action;
    if (action !== 'overview-open-select' && action !== 'overview-pick-group' && action !== 'overview-pick-node') closeOverviewSelects();
    if (action !== 'sub-more') closeSubMenus();
    const name = el.dataset.name || '';
    const id = el.dataset.id || '';
    const guard = function (p) { Promise.resolve(p).catch(function (err) { toast((err && err.message) || String(err), 'error'); }); };

    switch (action) {
      case 'dialog-close': closeDialog(); break;
      case 'core-toggle': { const cs = coreState(); guard(coreAction(cs.running ? 'stop' : 'start')); break; }
      case 'core-start': guard(coreAction('start')); break;
      case 'core-stop': guard(coreAction('stop')); break;
      case 'core-restart': guard(coreAction('restart')); break;
      case 'theme-toggle': cycleUITheme(); break;
      case 'retry-status':
        refreshStatus(false).then(function () { updateChrome(); return renderRoute(); }).catch(function (err) { toast((err && err.message) || '读取状态失败', 'error'); });
        break;
      case 'goto-profiles': location.hash = '#/subscriptions'; break;
      case 'goto-subscriptions': location.hash = '#/subscriptions'; break;
      case 'goto-panel': location.hash = '#/proxies'; break;
      case 'goto-settings': location.hash = '#/settings'; break;
      case 'goto-logs': location.hash = '#/logs'; break;
      case 'copy-proxy':
        if (state.status) guard(copyText(proxyAddress(state.status.settings)));
        break;
      case 'profile-refresh':
        guard(loadProfiles().then(function () { if (route.page === 'subscriptions') renderSubscriptions(); }).catch(function (err) { toast((err && err.message) || '刷新失败', 'error'); }));
        break;
      case 'profile-new': openNewProfileDialog(); break;
      case 'profile-upload': pickFile(); break;
      case 'profile-edit': guard(openFileEditorModal(name)); break;
      case 'profile-download': guard(downloadProfile(name)); break;
      case 'profile-delete': openDeleteProfileDialog(name); break;
      case 'profile-rename': openRenameDialog(name); break;
      case 'profile-activate': guard(activateProfile(name)); break;
      case 'profile-back': {
        const ed = state.editing;
        if (ed && ed.dirty) {
          confirmDialog({
            title: '放弃未保存的修改？',
            message: '配置文件 <strong>' + esc(ed.name) + '</strong> 还有未保存的修改，返回列表后这些修改将丢失。',
            confirmText: '放弃修改',
            danger: true,
            onConfirm: function () { state.editing = null; location.hash = '#/subscriptions'; return true; }
          });
        } else {
          state.editing = null;
          location.hash = '#/subscriptions';
        }
        break;
      }
      case 'editor-save': guard(saveEditor()); break;
      case 'editor-cancel': {
        const ed = state.editing;
        if (ed && ed.dirty) {
          confirmDialog({
            title: '放弃未保存的修改？',
            message: '确定放弃对 <strong>' + esc(ed.name) + '</strong> 的未保存修改吗？',
            confirmText: '放弃修改',
            danger: true,
            onConfirm: function () { state.editing = null; location.hash = '#/subscriptions'; return true; }
          });
        } else {
          state.editing = null;
          location.hash = '#/subscriptions';
        }
        break;
      }
      case 'sub-add': openSubscriptionDialog(null); break;
      case 'sub-more': {
        const id = el.dataset.id || '';
        const wasOpen = state.subMoreOpen === id;
        closeSubMenus();
        if (!wasOpen) {
          state.subMoreOpen = id;
          const wrap = el.closest('.sub-more');
          if (wrap) {
            wrap.classList.add('open');
            el.setAttribute('aria-expanded', 'true');
            const menu = wrap.querySelector('.sub-menu');
            if (menu) {
              menu.hidden = false;
              wrap.classList.remove('drop-up');
              positionSubMenu(el, menu);
            }
          }
        }
        break;
      }
      case 'sub-reapply': guard(reapplySubscription(id)); break;
      case 'global-rules-edit': guard(openGlobalRulesModal()); break;
      case 'global-merge-edit': guard(openGlobalMergeModal()); break;
      case 'global-script-edit': guard(openGlobalScriptModal()); break;
      case 'profile-reapply': guard(reapplyLocalProfile(name)); break;
      case 'sub-local-info': { openLocalProfileInfoDialog(name); break; }
      case 'sub-edit-file': {
        const pn = profileNameFromEl(el);
        if (pn) guard(openFileEditorModal(pn));
        break;
      }
      case 'sub-edit-nodes': {
        const pn = profileNameFromEl(el);
        if (pn) guard(openNodeEnhancementModal(pn));
        break;
      }
      case 'sub-edit-groups': {
        const pn = profileNameFromEl(el);
        if (pn) guard(openGroupEnhancementModal(pn));
        break;
      }
      case 'sub-edit-rules': {
        const pn = profileNameFromEl(el);
        if (pn) guard(openRulesEnhancementModal(pn));
        break;
      }
      case 'sub-extend-overwrite': {
        const pn = profileNameFromEl(el);
        if (pn) guard(openMergeEnhancementModal(pn));
        break;
      }
      case 'sub-extend-script': {
        const pn = profileNameFromEl(el);
        if (pn) guard(openScriptEnhancementModal(pn));
        break;
      }
      case 'sub-info': {
        const sub = subFind(id);
        if (sub) openSubscriptionInfoDialog(sub);
        break;
      }
      case 'sub-edit': {
        const sub = (state.subscriptions || []).find(function (s) { return s.id === id; });
        if (sub) openSubscriptionDialog(sub);
        break;
      }
      case 'sub-delete': {
        const sub = (state.subscriptions || []).find(function (s) { return s.id === id; });
        if (sub) openDeleteSubscriptionDialog(sub);
        break;
      }
      case 'sub-update': guard(updateSubscriptionNow(id)); break;
      case 'panel-refresh': {
        if (route.page !== 'panel') break;
        if (!state.status || !state.status.core.running) { renderPanel(); break; }
        const tab = route.tab || 'proxies';
        state.panel.error = '';
        guard(refreshPanelTab(tab, false));
        break;
      }
      case 'panel-set-mode':
        guard(panelSetMode(el.dataset.mode === 'global' ? 'global' : el.dataset.mode === 'direct' ? 'direct' : 'rule'));
        break;
      case 'panel-test-group': guard(panelTestGroup(el.dataset.group || '')); break;
      case 'panel-test-proxy': guard(panelTestProxy(el.dataset.proxy || '')); break;
      case 'panel-test-all': guard(panelTestAllGroups()); break;
      case 'panel-toggle-group': panelToggleGroup(el.dataset.group || ''); break;
      case 'panel-toggle-all-groups': panelToggleAllGroups(); break;
      case 'panel-locate-current': panelLocateCurrentGroup(el.dataset.group || ''); break;
      case 'panel-sort-group': panelLoopSortMode(el.dataset.group || ''); break;
      case 'panel-select-proxy': guard(panelSelectProxy(el.dataset.group || '', el.dataset.proxy || '')); break;
      case 'panel-toggle-pause': {
        state.panel.connPaused = !state.panel.connPaused;
        const paused = state.panel.connPaused;
        el.classList.toggle('soft', paused);
        el.setAttribute('aria-pressed', paused ? 'true' : 'false');
        el.title = paused ? '继续自动刷新活动连接' : '暂停自动刷新活动连接';
        el.innerHTML = icon(paused ? 'play' : 'pause', 'sm') + '<span>' + (paused ? '继续刷新' : '暂停刷新') + '</span>';
        if (!paused) guardLoadConnections();
        break;
      }
      case 'panel-close-conn': guard(panelCloseConnection(el.dataset.id || '')); break;
      case 'panel-close-all': openCloseAllConnections(); break;
      case 'panel-update-provider': guard(panelUpdateProvider(el.dataset.name || '')); break;
      case 'panel-rule-providers': guard(openRuleProvidersModal()); break;
      case 'panel-rules-more':
        state.panel.ruleLimit = (state.panel.ruleLimit || 200) + 200;
        renderPanelBody();
        break;
      case 'logs-source':
        state.logsSource = el.dataset.source === 'server' ? 'server' : 'core';
        state.logsFollow = true;
        if (route.page === 'logs') { renderLogs(); playLogViewEnter(); }
        break;
      case 'logs-wrap': {
        const nextWrap = !(state.logsWrap !== false);
        state.logsWrap = nextWrap;
        el.classList.toggle('on', nextWrap);
        el.setAttribute('aria-pressed', String(nextWrap));
        const logView = $('#log-view');
        if (logView) {
          logView.classList.toggle('nowrap', !nextWrap);
          if (state.logsFollow) logView.scrollTop = logView.scrollHeight;
        }
        break;
      }
      case 'logs-auto':
        state.logsAuto = !state.logsAuto;
        el.classList.toggle('on', state.logsAuto);
        el.setAttribute('aria-pressed', String(state.logsAuto));
        break;
      case 'logs-refresh': guard(loadLogs()); break;
      case 'logs-download': guard(downloadLogs()); break;
      case 'logs-generate': guard(generateDebugLogs()); break;
      case 'runtime-preview': guard(openRuntimePreview()); break;
      case 'core-info-refresh': guard(loadCoreInfo()); break;
      case 'geo-refresh': guard(loadGeoInfo()); break;
      case 'geo-save': guard(saveGeoConfig()); break;
      case 'geo-update': openGeoUpdateDialog(); break;
      case 'geo-download': guard(updateGeoFiles([el.dataset.name || ''])); break;
      case 'geo-source': openGeoSourceDialog(el.dataset.name || ''); break;
      case 'geo-source-config': openGeoSourceConfigDialog(); break;
      case 'core-check-update': guard(checkCoreUpdate()); break;
      case 'core-source-config': openCoreSourceConfigDialog(); break;
      case 'core-apply-update': openCoreUpdateDialog(); break;
      case 'core-reset-core': openCoreResetDialog(); break;
      case 'tun-preflight': guard(tunPreflight()); break;
      case 'tun-detail-toggle':
        state.tun.detailOpen = !state.tun.detailOpen;
        renderTunStatusBox();
        break;
      case 'tproxy-detail-toggle':
        state.tproxy.detailOpen = !state.tproxy.detailOpen;
        renderTProxyStatusBox();
        break;
      case 'sp-detail-toggle':
        state.sysproxyDetailOpen = !state.sysproxyDetailOpen;
        renderSysProxyStatusBox();
        break;
      case 'overview-traffic-range': {
        const rangeVal = Number(el.dataset.range);
        if (TRAFFIC_RANGES.indexOf(rangeVal) < 0) break;
        state.overviewTrafficRange = rangeVal;
        try { localStorage.setItem('openclash.overview.trafficRange', String(rangeVal)); } catch (e) { /* 忽略存储失败 */ }
        $$('.live-range-group [data-action="overview-traffic-range"]').forEach(function (b) {
          const on = Number(b.dataset.range) === rangeVal;
          b.classList.toggle('on', on);
          b.setAttribute('aria-pressed', on ? 'true' : 'false');
        });
        updateOverviewLiveDOM();
        break;
      }
      case 'overview-set-mode': guard(overviewSetMode(el.dataset.mode === 'global' ? 'global' : el.dataset.mode === 'direct' ? 'direct' : 'rule')); break;
      case 'overview-toggle-tun': guard(overviewToggleTun()); break;
      case 'overview-toggle-sysproxy': guard(overviewToggleSysProxy()); break;
      case 'overview-refresh-ip': guard(loadOverviewIP(true)); break;
      case 'overview-access-refresh': guard(loadOverviewAccess(true)); break;
      case 'overview-access-mode': toggleOverviewAccessMode(); break;
      case 'overview-access-view': toggleOverviewAccessView(); break;
      case 'overview-unlock-config': openUnlockServicesDialog(); break;
      case 'menu-icon-mode-toggle': toggleMenuIconMode(); break;
      case 'overview-update-sub': guard(overviewUpdateSubscription()); break;
      case 'overview-open-select': toggleOverviewSelect(el.dataset.select === 'node' ? 'node' : 'group'); break;
      case 'overview-pick-group': {
        const value = el.dataset.value || '';
        closeOverviewSelects();
        if (value && state.overviewEgress) {
          state.overviewEgress.pickGroup = value;
          updateOverviewEgressSwitcher();
        }
        break;
      }
      case 'overview-pick-node': {
        const value = el.dataset.value || '';
        closeOverviewSelects();
        const group = (state.overviewEgress && (state.overviewEgress.activeGroup || state.overviewEgress.pickGroup)) || '';
        if (group && value) guard(overviewSelectNode(group, value));
        break;
      }
      case 'overview-test-group': guard(overviewTestSelectedGroup()); break;
      case 'overview-node-sort': overviewCycleNodeSort(); break;
      case 'settings-tab': {
        const tab = el.dataset.tab || 'basic';
        state.settingsTab = tab;
        if (route.tab) delete route.tab;
        if (route.page === 'settings') {
          renderSettings();
          if (tab === 'basic') guard(loadCoreInfo());
          else if (tab === 'tun') guard(loadTunStatus());
          else if (tab === 'tproxy') guard(loadTProxyStatus());
          else if (tab === 'sysproxy') guard(loadSysProxyStatus());
          else if (tab === 'overwrite') guard(loadOverwrite().then(function () {
            if (route.page === 'settings' && state.settingsTab === 'overwrite') renderSettings();
          }));
        }
        break;
      }
      default: break;
    }
  });

  document.addEventListener('submit', function (ev) {
    const form = ev.target;
    if (!form || !form.id) return;
    if (form.id === 'modal-form') {
      ev.preventDefault();
      runDialogConfirm();
    } else if (form.id === 'settings-form') {
      ev.preventDefault();
      saveSettingsAuto(true);
    } else if (form.id === 'overwrite-form') {
      ev.preventDefault();
      saveOverwriteForm(form);
    } else if (form.id === 'tun-form') {
      ev.preventDefault();
      saveTunForm(form);
    } else if (form.id === 'tproxy-form') {
      ev.preventDefault();
      saveTProxyForm(form);
    } else if (form.id === 'sysproxy-form') {
      ev.preventDefault();
      saveSysProxyForm(form);
    }
  });

  document.addEventListener('change', function (ev) {
    const el = ev.target;
    if (!el || !el.id) return;
    if (el.id === 'overview-tun-toggle') {
      overviewToggleTun().catch(function (err) { toast((err && err.message) || '切换 TUN 失败', 'error', 9000); });
    } else if (el.id === 'overview-tproxy-toggle') {
      overviewToggleTproxy().catch(function (err) { toast((err && err.message) || '切换 TProxy 失败', 'error', 9000); });
    } else if (el.id === 'overview-sysproxy-toggle') {
      overviewToggleSysProxy().catch(function (err) { toast((err && err.message) || '切换系统代理失败', 'error', 9000); });
    } else if (el.id === 'overview-ip-auto') {
      state.overviewIPAuto = !!el.checked;
      try { localStorage.setItem('openclash.overview.ipAuto', state.overviewIPAuto ? '1' : '0'); } catch (e) { /* 忽略存储失败 */ }
      if (state.overviewIPAuto) scheduleOverviewIPAutoTimer(); else clearOverviewIPAutoTimer();
    }
  });

  document.addEventListener('keydown', function (ev) {
    if (ev.key === 'Escape') closeHelpTips();
    if (ev.key === 'Escape' && ocSelectOpen) {
      ev.preventDefault();
      ev.stopPropagation();
      closeOcSelect();
      return;
    }
    if (ev.key === 'Escape') { closeOverviewSelects(); closeSubMenus(); }
  }, true);

  function guardLoadConnections() {
    loadConnectionsData().then(function () {
      if (route.page === 'panel' && (route.tab || 'proxies') === 'connections') renderPanelBody();
    }).catch(function (err) { toast((err && err.message) || '读取连接失败', 'error'); });
  }

  document.addEventListener('input', function (ev) {
    const el = ev.target;
    if (!el) return;
    if (el.id === 'code-editor' && state.editing) {
      state.editing.content = el.value;
      state.editing.dirty = true;
      updateEditorMeta();
    } else if (el.id === 'rules-filter') {
      state.panel.ruleFilter = el.value;
      state.panel.ruleLimit = 200;
      renderPanelBody();
    } else if (el.id === 'conn-filter') {
      state.panel.connFilter = el.value;
      renderPanelBody();
    }
  });

  document.addEventListener('keydown', function (ev) {
    if ((ev.ctrlKey || ev.metaKey) && (ev.key === 's' || ev.key === 'S')) {
      if (route.page === 'profile-edit' && state.editing) {
        ev.preventDefault();
        Promise.resolve(saveEditor()).catch(function (err) { toast((err && err.message) || String(err), 'error'); });
      }
    }
  });

  window.addEventListener('hashchange', function () {
    handleRoute();
  });

  // ---------- 轮询 ----------

  let pollTimer = null;

  function startPolling() {
    if (pollTimer) return;
    pollTimer = setInterval(async function () {
      if (document.hidden) return;
      const prevSig = state.overviewSig;
      const prevRunning = state.status ? !!state.status.core.running : null;
      await refreshStatus(true);
      updateChrome();
      const st = state.status;
      const nowRunning = st ? !!st.core.running : false;
      if (route.page === 'overview') {
        if (st && overviewSignature(st) !== prevSig) {
          renderOverview();
          loadOverviewEgress(true);
        }
        if (nowRunning) loadOverviewStats();
        loadOverviewSysProxy();
      }
      if (route.page === 'panel' && prevRunning !== nowRunning) {
        renderPanel();
      }
    }, 5000);
  }

  // ---------- 启动 ----------

  // 日志页与面板的视图状态放在模块级，便于重渲染时保留
  state.logsSource = 'core';
  state.logsLines = 200;
  state.logsAuto = true;
  state.logsWrap = true;
  state.logsFollow = true;
  state.panel = {
    proxiesLoaded: false,
    proxyMap: {},
    collapsed: {},
    sort: {},
    latency: {},
    testURL: '',
    rulesLoaded: false,
    rules: [],
    ruleProviders: [],
    importedRuleSets: [],
    importedRuleSetsProfile: '',
    ruleFilter: '',
    ruleLimit: 200,
    connectionsLoaded: false,
    connections: null,
    connFilter: '',
    connPaused: false,
    error: '',
    timer: null,
    live: { wsTraffic: null, wsMemory: null, trafficRetry: null, memRetry: null, up: 0, down: 0, mem: 0, samples: [], maxSamples: 60 }
  };
  state.overviewEgress = { loading: false, error: '', chain: null, map: null, rules: null, rulesKey: '', key: '', pickGroup: '', activeGroup: '', sort: 'default', latency: {} };
  state.overviewLive = { wsTraffic: null, wsMemory: null, trafficRetry: null, memRetry: null, up: 0, down: 0, mem: 0, samples: [], maxSamples: 600 };
  state.overviewTrafficRange = 1;
  try {
    const savedTrafficRange = Number(localStorage.getItem('openclash.overview.trafficRange'));
    if (TRAFFIC_RANGES.indexOf(savedTrafficRange) >= 0) state.overviewTrafficRange = savedTrafficRange;
  } catch (e) { state.overviewTrafficRange = 1; }
  state.overviewAccess = {
    mode: storedAccessChoice('oc_access_mode', ['router', 'browser'], 'router'),
    view: storedAccessChoice('oc_access_view', ['access', 'unlock'], 'access'),
    loading: false, items: null, error: '', lastAt: 0, timer: null, history: {},
    unlockServices: storedUnlockServices(),
    unlockLoading: false, unlockItems: null, unlockError: '', unlockLastAt: 0, unlockReload: false
  };
  state.overviewIP = { loading: false, data: null, error: '' };
  state.overviewIPAuto = true;
  state.overviewIPTimer = null;
  try { state.overviewIPAuto = localStorage.getItem('openclash.overview.ipAuto') !== '0'; } catch (e) { state.overviewIPAuto = true; }
  state.overviewSysProxy = null;
  state.subMoreOpen = null;
  state.overwrite = { data: null, servers: [], activeGroup: 'nameserver', dnsSeq: 0, dnsTab: 'basic', editors: {}, editorDisposables: [], yamlLoadSeq: 0 };
  state.coreInfo = null;
  state.coreCheck = null;
  state.coreBusy = '';
  state.tun = { status: null, detailOpen: false };
  state.tproxy = { status: null, detailOpen: false };
  state.sysproxy = null;
  state.spNoProxyTags = [];
  state.geoInfo = null;
  state.geoBusy = false;
  state.geoBusyFiles = [];
  state.settingsTab = 'basic';

  async function init() {
    renderShell();
    route = parseRoute();
    try {
      await refreshStatus(false);
    } catch (err) { /* 状态栏会显示不可达，页面内提供重试 */ }
    updateChrome();
    await renderRoute().catch(function (err) { toast((err && err.message) || String(err), 'error'); });
    startPolling();
  }

  try {
    const themeMQ = window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)');
    if (themeMQ && themeMQ.addEventListener) themeMQ.addEventListener('change', function () { applyUITheme(); });
  } catch (e) { /* 忽略系统主题监听失败 */ }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', init);
  } else {
    init();
  }
})();
