import './style.css';
import {RunCheck, FixItem, RestoreItem, RestoreAll, GetBackupInfo, NeedAdminRelaunch, RelaunchAsAdmin} from '../wailsjs/go/main/App';

const $ = (id) => document.getElementById(id);
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({'&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'}[c]));

const ARC = 395.8;
const COLORS = {pass: 'var(--pass)', warn: 'var(--warn)', fail: 'var(--fail)', unknown: 'var(--unknown)'};
const PLACEHOLDER = ['出口IP类型', 'DNS 泄露', '时区', '语言', 'WebRTC', 'Canvas/WebGL 指纹'];

let report = null;
const openRows = new Set();

/* ---------- 浏览器侧探测（WebView2 = Chromium，JS 能读到的就是网站能读到的） ---------- */

function probeWebRTC(timeout = 4000) {
    return new Promise((resolve) => {
        const ips = new Set();
        let pc, finished = false;
        const done = (error = '') => {
            if (finished) return;
            finished = true;
            try { pc && pc.close(); } catch {}
            resolve({ips: [...ips], error});
        };
        try {
            pc = new RTCPeerConnection({iceServers: [{urls: ['stun:stun.l.google.com:19302', 'stun:stun.cloudflare.com:3478']}]});
        } catch (e) {
            return done(String(e));
        }
        pc.createDataChannel('probe');
        pc.onicecandidate = (e) => {
            if (!e.candidate) return done();
            const c = e.candidate.candidate || '';
            const parts = c.split(' ');
            const typ = parts[parts.indexOf('typ') + 1];
            if (typ === 'srflx' || typ === 'prflx') ips.add(parts[4]);
        };
        pc.createOffer().then((o) => pc.setLocalDescription(o)).catch((e) => done(String(e)));
        setTimeout(() => done(), timeout);
    });
}

function probeWebGL() {
    try {
        const gl = document.createElement('canvas').getContext('webgl');
        if (!gl) return {vendor: '', renderer: ''};
        const ext = gl.getExtension('WEBGL_debug_renderer_info');
        return {
            vendor: ext ? gl.getParameter(ext.UNMASKED_VENDOR_WEBGL) : gl.getParameter(gl.VENDOR),
            renderer: ext ? gl.getParameter(ext.UNMASKED_RENDERER_WEBGL) : gl.getParameter(gl.RENDERER),
        };
    } catch {
        return {vendor: '', renderer: ''};
    }
}

function canvasHash() {
    const c = document.createElement('canvas');
    c.width = 240; c.height = 60;
    const x = c.getContext('2d');
    x.textBaseline = 'top';
    x.font = '16px Arial';
    x.fillStyle = '#f60'; x.fillRect(100, 1, 62, 20);
    x.fillStyle = '#069'; x.fillText('env-check ✓ 指纹', 2, 15);
    x.fillStyle = 'rgba(102,204,0,.7)'; x.fillText('env-check ✓ 指纹', 4, 17);
    const s = c.toDataURL();
    let h = 0x811c9dc5;
    for (let i = 0; i < s.length; i++) { h ^= s.charCodeAt(i); h = Math.imul(h, 0x01000193) >>> 0; }
    return h.toString(16).padStart(8, '0');
}

async function collectProbe() {
    const [rtc, gl] = await Promise.all([probeWebRTC(), Promise.resolve(probeWebGL())]);
    return {
        language: navigator.language || '',
        languages: [...(navigator.languages || [])],
        timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone || '',
        tzOffset: -new Date().getTimezoneOffset(),
        webrtcIps: rtc.ips,
        webrtcError: rtc.error,
        webglVendor: gl.vendor || '',
        webglRenderer: gl.renderer || '',
        canvasHash: canvasHash(),
    };
}

/* ---------- 渲染 ---------- */

function initGauge() {
    const g = $('ticks');
    let html = '';
    for (let i = 0; i <= 30; i++) {
        const a = (i / 30) * 270 * Math.PI / 180;
        const r1 = 72, r2 = i % 5 === 0 ? 64 : 68;
        html += `<line x1="${100 + r1 * Math.cos(a)}" y1="${100 + r1 * Math.sin(a)}" x2="${100 + r2 * Math.cos(a)}" y2="${100 + r2 * Math.sin(a)}"/>`;
    }
    g.innerHTML = html;
}

function setGauge(score) {
    const arc = $('arc');
    const color = score >= 85 ? COLORS.pass : score >= 60 ? COLORS.warn : COLORS.fail;
    arc.style.stroke = color;
    arc.style.color = color;
    arc.style.strokeDasharray = `${(ARC * score) / 100} 527.8`;
    $('grade').textContent = score >= 85 ? '环境良好' : score >= 60 ? '存在风险' : '高风险';
    $('grade').style.color = color;
    const el = $('score');
    const from = parseInt(el.textContent) || 0;
    const t0 = performance.now();
    const step = (t) => {
        const p = Math.min(1, (t - t0) / 900);
        el.textContent = Math.round(from + (score - from) * (1 - Math.pow(1 - p, 3)));
        if (p < 1) requestAnimationFrame(step);
    };
    requestAnimationFrame(step);
}

function renderIP(ip, proxy) {
    if (!ip) { $('ipcard').innerHTML = ''; return; }
    const rows = [
        ['出口IP', ip.ip],
        ['位置', [ip.country, ip.region, ip.city].filter(Boolean).join(' ')],
        ['ASN', ip.as],
        ['系统代理', proxy || '未开启'],
    ];
    $('ipcard').innerHTML = rows.map(([k, v]) => `<dt>${k}</dt><dd title="${esc(v)}">${esc(v)}</dd>`).join('');
}

function riskText(it) {
    return it.status === 'pass' ? '✓' : it.risk;
}

function opsHTML(it) {
    const parts = [];
    if (it.fixable && it.status !== 'pass') {
        if (it.id === 'dns') {
            parts.push(`<select data-opt="dns">
                <option value="cloudflare">1.1.1.1</option>
                <option value="google">8.8.8.8</option>
                <option value="quad9">9.9.9.9</option>
            </select>`);
        }
        parts.push(`<button class="btn small fix" data-fix="${it.id}">修改</button>`);
    }
    if (it.backed) parts.push(`<button class="btn small" data-restore="${it.id}">恢复</button>`);
    if (!parts.length && it.status === 'pass') parts.push('<span class="ok-tag">合格</span>');
    return parts.join('');
}

function renderRows(items) {
    $('rows').classList.remove('scanning');
    $('rows').innerHTML = items.map((it, i) => `
        <div class="row st-${it.status} ${openRows.has(it.id) ? 'open' : ''}" data-id="${it.id}" style="animation-delay:${i * 60}ms">
            <div class="row-main">
                <div class="name"><i class="dot"></i>${esc(it.name)}</div>
                <div class="current">${esc(it.current)}</div>
                <div class="risk">${esc(riskText(it))}</div>
                <div class="reason">${esc(it.reason)}</div>
                <div class="ops">${opsHTML(it)}</div>
            </div>
            <dl class="details">${(it.details || []).filter((d) => d.value).map((d) => `<dt>${esc(d.label)}</dt><dd>${esc(d.value)}</dd>`).join('')}</dl>
        </div>`).join('');
}

function renderScanning() {
    $('rows').classList.add('scanning');
    $('rows').innerHTML = PLACEHOLDER.map((n, i) => `
        <div class="row st-unknown" style="animation-delay:${i * 40}ms">
            <div class="row-main">
                <div class="name"><i class="dot"></i>${n}</div>
                <div class="current" style="color:var(--dim)">检测中</div>
                <div></div><div></div><div></div>
            </div>
        </div>`).join('');
}

async function renderBackup() {
    const info = await GetBackupInfo();
    $('btnRestoreAll').disabled = !info.hasBackup;
    const box = $('backup');
    if (!info.hasBackup) { box.classList.add('hidden'); return; }
    box.classList.remove('hidden');
    box.innerHTML = (info.items || []).map((kv) => `<div><b>${esc(kv.label)}</b><span>${esc(kv.value)}</span></div>`).join('');
    box.title = info.path;
}

async function renderAdmin() {
    $('btnAdmin').classList.toggle('hidden', !(await NeedAdminRelaunch()));
}

/* ---------- 交互 ---------- */

let toastTimer;
function toast(msg, isErr = false, action = null) {
    const t = $('toast');
    t.className = 'toast show' + (isErr ? ' err' : '');
    t.innerHTML = esc(msg);
    if (action) {
        const b = document.createElement('button');
        b.className = 'btn small fix';
        b.textContent = action.label;
        b.onclick = action.run;
        t.appendChild(document.createElement('br'));
        t.appendChild(b);
    }
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => t.classList.remove('show'), action ? 9000 : 5000);
}

function handleError(e) {
    const msg = String(e?.message ?? e);
    if (msg.includes('NEED_ADMIN')) {
        toast('修改或恢复配置需要管理员权限，请以管理员身份重启', true, {label: '以管理员身份重启', run: () => RelaunchAsAdmin()});
    } else {
        toast(msg, true);
    }
}

async function runCheck() {
    const btn = $('btnCheck');
    btn.disabled = true;
    btn.textContent = '检测中';
    renderScanning();
    try {
        const probe = await collectProbe();
        report = await RunCheck(probe);
        setGauge(report.score);
        renderIP(report.ip, report.proxy);
        renderRows(report.items);
        const envLabel = report.platform === 'darwin' ? 'macOS' : (report.isAdmin ? '管理员' : '普通权限');
        $('foot').innerHTML = `<span>${esc(report.checkedAt)}</span><span>${envLabel}</span>`;
    } catch (e) {
        handleError(e);
        $('rows').innerHTML = '<div class="empty">检测失败</div>';
    } finally {
        btn.disabled = false;
        btn.textContent = '重新检测';
        renderBackup();
        renderAdmin();
    }
}

async function withBusy(btn, fn) {
    document.querySelectorAll('.btn').forEach((b) => (b.disabled = true));
    btn.classList.add('busy');
    try {
        const msg = await fn();
        toast(msg);
        await runCheck();
    } catch (e) {
        handleError(e);
        document.querySelectorAll('.btn').forEach((b) => (b.disabled = false));
        renderBackup();
    } finally {
        btn.classList.remove('busy');
    }
}

$('rows').addEventListener('click', (e) => {
    const fix = e.target.closest('[data-fix]');
    const restore = e.target.closest('[data-restore]');
    if (fix) {
        const id = fix.dataset.fix;
        const sel = fix.parentElement.querySelector('select');
        return withBusy(fix, () => FixItem(id, sel ? sel.value : ''));
    }
    if (restore) return withBusy(restore, () => RestoreItem(restore.dataset.restore));
    if (e.target.closest('select')) return;
    const row = e.target.closest('.row[data-id]');
    if (row) {
        row.classList.toggle('open');
        row.classList.contains('open') ? openRows.add(row.dataset.id) : openRows.delete(row.dataset.id);
    }
});

$('btnCheck').onclick = runCheck;
$('btnRestoreAll').onclick = (e) => withBusy(e.currentTarget, () => RestoreAll());
$('btnAdmin').onclick = () => RelaunchAsAdmin().catch(handleError);

initGauge();
renderBackup();
renderAdmin();
runCheck();
