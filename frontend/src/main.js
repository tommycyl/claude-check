import './style.css';
import {
    RunCheck, FixItem, RestoreItem, RestoreAll,
    GetBackupInfo, GetRunningBrowsers, NeedAdminRelaunch, RelaunchAsAdmin,
    ConfirmClose, CheckUpdate, ApplyUpdate, OpenURL
} from '../wailsjs/go/main/App';
import {EventsOn} from '../wailsjs/runtime/runtime';

const $ = (id) => document.getElementById(id);
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({'&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'}[c]));

const ARC = 395.8;
const COLORS = {pass: 'var(--pass)', warn: 'var(--warn)', fail: 'var(--fail)', unknown: 'var(--unknown)'};
const PLACEHOLDER = ['出口IP类型', 'AI 服务连通性', 'DNS 泄露', 'IPv6 泄露', '时区', '语言', 'WebRTC', 'Canvas/WebGL 指纹'];

const LS_PROXY = 'claudeCheckProxy';
const LS_RESTART = 'claudeCheckRestartBrowsers';

let report = null;
let backupInfo = null;
let updateInfo = null;
let lastProxySent = '';
let modalActive = false;
const openRows = new Set();

/* ---------- 持久化偏好 ---------- */

$('proxyInput').value = localStorage.getItem(LS_PROXY) || '';
$('chkRestartBrowsers').checked = localStorage.getItem(LS_RESTART) !== 'false';
lastProxySent = $('proxyInput').value.trim();

$('proxyInput').addEventListener('input', () => {
    localStorage.setItem(LS_PROXY, $('proxyInput').value.trim());
});
$('chkRestartBrowsers').addEventListener('change', () => {
    localStorage.setItem(LS_RESTART, $('chkRestartBrowsers').checked ? 'true' : 'false');
});
$('proxyInput').addEventListener('keydown', (e) => {
    if (e.key === 'Enter') {
        e.preventDefault();
        runCheck();
    }
});
$('proxyInput').addEventListener('blur', () => {
    const cur = $('proxyInput').value.trim();
    if (cur !== lastProxySent) runCheck();
});

/* ---------- 浏览器侧探测 ---------- */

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
    const customProxy = $('proxyInput').value.trim();
    lastProxySent = customProxy;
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
        customProxy,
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

function renderIP(ip, proxy, proxyMode) {
    if (!ip) { $('ipcard').innerHTML = ''; return; }
    const rows = [
        ['出口IP', ip.ip],
        ['位置', [ip.country, ip.region, ip.city].filter(Boolean).join(' ')],
        ['ASN', ip.as],
        [proxyMode === 'custom' ? '手动代理' : '系统代理', proxy || '未开启'],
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
        <div class="row st-${it.status} ${openRows.has(it.id) ? 'open' : ''}" data-id="${it.id}" style="animation-delay:${i * 50}ms">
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
        <div class="row st-unknown" style="animation-delay:${i * 35}ms">
            <div class="row-main">
                <div class="name"><i class="dot"></i>${n}</div>
                <div class="current" style="color:var(--dim)">检测中</div>
                <div></div><div></div><div></div>
            </div>
        </div>`).join('');
}

function renderVersionBtn() {
    const has = Boolean(updateInfo?.hasUpdate);
    $('ver').classList.toggle('has-update', has);
    $('verHint').textContent = has ? '有更新' : '检查更新';
}

function renderFooter() {
    renderVersionBtn();
    const foot = $('foot');
    if (!report) { foot.innerHTML = ''; return; }
    const envLabel = report.platform === 'darwin' ? 'macOS' : (report.isAdmin ? '管理员' : '普通权限');
    let html = `<span>${esc(report.checkedAt)}</span><span>${envLabel}</span>`;
    if (updateInfo?.hasUpdate) {
        html += `<button class="update-pill" id="btnUpdate">新版本 v${esc(updateInfo.latestVersion)} · 更新</button>`;
    }
    foot.innerHTML = html;
    if (updateInfo?.hasUpdate) {
        $('btnUpdate').onclick = () => openUpdateModal(updateInfo);
    }
}

function updateActionButtons() {
    $('btnRestoreAll').disabled = !backupInfo?.hasBackup;
}

async function renderBackup() {
    backupInfo = await GetBackupInfo();
    updateActionButtons();
    const box = $('backup');
    if (!backupInfo.hasBackup) { box.classList.add('hidden'); return; }
    box.classList.remove('hidden');
    box.innerHTML = (backupInfo.items || []).map((kv) => `<div><b>${esc(kv.label)}</b><span>${esc(kv.value)}</span></div>`).join('');
    box.title = backupInfo.path;
}

async function renderAdmin() {
    $('btnAdmin').classList.toggle('hidden', !(await NeedAdminRelaunch()));
}

/* ---------- 模态弹窗与浏览器确认 ---------- */

function formatBytes(bytes) {
    if (!bytes || bytes <= 0) return '';
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(0)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function showModal(title, body, buttons) {
    return new Promise((resolve) => {
        if (modalActive) return resolve(null);
        modalActive = true;
        $('modalTitle').textContent = title;
        $('modalBody').textContent = body;
        $('modalExtra').innerHTML = '';
        $('modalExtra').classList.add('hidden');
        const box = $('modalActions');
        box.innerHTML = '';
        const close = (val) => {
            modalActive = false;
            $('modalOverlay').classList.add('hidden');
            window.removeEventListener('keydown', onKey);
            resolve(val);
        };
        const onKey = (e) => {
            if (e.key === 'Escape') {
                const cancelBtn = buttons[buttons.length - 1];
                close(cancelBtn ? cancelBtn.value : null);
            }
        };
        buttons.forEach((b) => {
            const el = document.createElement('button');
            el.className = b.cls || 'btn ghost';
            el.textContent = b.label;
            el.onclick = () => close(b.value);
            box.appendChild(el);
        });
        window.addEventListener('keydown', onKey);
        $('modalOverlay').classList.remove('hidden');
    });
}

function openUpdateModal(info) {
    if (!info || !info.hasUpdate || modalActive) return;
    modalActive = true;
    let updatingNow = false;
    let offProgress = null;

    $('modalTitle').textContent = `发现新版本 v${info.latestVersion}`;
    const sizeText = info.assetSize > 0 ? `（${formatBytes(info.assetSize)}）` : '';
    $('modalBody').textContent = `当前 v${info.currentVersion} → 最新 v${info.latestVersion}${sizeText}`;

    const extra = $('modalExtra');
    extra.innerHTML = '';
    if (info.releaseNotes) {
        const pre = document.createElement('pre');
        pre.className = 'release-notes';
        pre.textContent = info.releaseNotes;
        extra.appendChild(pre);
    }
    const progWrap = document.createElement('div');
    progWrap.className = 'progress-wrap hidden';
    progWrap.innerHTML = '<div class="progress-bar"><div class="progress-fill" id="updFill"></div></div><div class="progress-text" id="updText"></div>';
    extra.appendChild(progWrap);
    extra.classList.remove('hidden');

    const box = $('modalActions');
    box.innerHTML = '';

    const closeModal = () => {
        if (offProgress) { offProgress(); offProgress = null; }
        modalActive = false;
        extra.innerHTML = '';
        extra.classList.add('hidden');
        $('modalOverlay').classList.add('hidden');
        window.removeEventListener('keydown', onKey);
    };
    const onKey = (e) => {
        if (e.key === 'Escape' && !updatingNow) closeModal();
    };
    window.addEventListener('keydown', onKey);

    const setBtnsDisabled = (disabled) => {
        box.querySelectorAll('button').forEach((b) => (b.disabled = disabled));
    };

    if (info.canSelfUpdate) {
        const btnNow = document.createElement('button');
        btnNow.className = 'btn primary';
        btnNow.textContent = '立即更新';
        btnNow.onclick = async () => {
            updatingNow = true;
            setBtnsDisabled(true);
            btnNow.classList.add('busy');
            progWrap.classList.remove('hidden');
            $('updFill').style.width = '0%';
            $('updText').textContent = '正在连接下载服务器…';

            offProgress = EventsOn('update-progress', (p) => {
                if (!p) return;
                const pct = Math.max(0, Math.min(100, p.percent || 0));
                $('updFill').style.width = `${pct}%`;
                if (p.stage === 'downloading') {
                    const sizeInfo = p.total > 0
                        ? ` · ${formatBytes(p.downloaded)} / ${formatBytes(p.total)}`
                        : (p.downloaded > 0 ? ` · ${formatBytes(p.downloaded)}` : '');
                    $('updText').textContent = `下载中 ${pct}%${sizeInfo}`;
                } else {
                    $('updText').textContent = p.message || '正在处理…';
                }
            });

            try {
                await ApplyUpdate();
            } catch (e) {
                updatingNow = false;
                btnNow.classList.remove('busy');
                setBtnsDisabled(false);
                if (offProgress) { offProgress(); offProgress = null; }
                $('updText').textContent = '更新失败：' + String(e?.message ?? e);
                handleError(e);
            }
        };
        box.appendChild(btnNow);
    }

    const btnPage = document.createElement('button');
    btnPage.className = info.canSelfUpdate ? 'btn ghost' : 'btn primary';
    btnPage.textContent = '前往发布页';
    btnPage.onclick = () => OpenURL(info.releaseUrl).catch(handleError);
    box.appendChild(btnPage);

    const btnLater = document.createElement('button');
    btnLater.className = 'btn ghost';
    btnLater.textContent = '稍后';
    btnLater.onclick = () => { if (!updatingNow) closeModal(); };
    box.appendChild(btnLater);

    $('modalOverlay').classList.remove('hidden');
}

async function confirmBrowserAction(needsBrowser, actionLabel) {
    if (!needsBrowser) return {ok: true, restart: false};
    if (!$('chkRestartBrowsers').checked) return {ok: true, restart: false};
    const running = await GetRunningBrowsers();
    if (!running || running.length === 0) return {ok: true, restart: true};

    const res = await showModal(
        '同步重启浏览器',
        `${running.join('、')} 正在运行，${actionLabel}需要关闭并重新打开以使配置立即生效。`,
        [
            {label: '重启并继续', cls: 'btn fix', value: {ok: true, restart: true}},
            {label: '跳过运行中浏览器', cls: 'btn ghost', value: {ok: true, restart: false}},
            {label: '取消', cls: 'btn ghost', value: {ok: false, restart: false}},
        ]
    );
    return res || {ok: false, restart: false};
}

EventsOn('confirm-close', async () => {
    if (modalActive) return;
    const action = await showModal(
        '尚有未恢复的配置修改',
        '你在本次或之前的会话中修改过系统/代理配置，建议在退出前恢复。',
        [
            {label: '恢复原配置并退出', cls: 'btn fix', value: 'restore'},
            {label: '保留修改直接退出', cls: 'btn ghost', value: 'keep'},
            {label: '取消', cls: 'btn ghost', value: 'cancel'},
        ]
    );
    if (action === 'restore') {
        try {
            await ConfirmClose(true, $('chkRestartBrowsers').checked);
        } catch (e) {
            handleError(e);
        }
    } else if (action === 'keep') {
        try {
            await ConfirmClose(false, false);
        } catch (e) {
            handleError(e);
        }
    }
});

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
        if (report.version) $('verNum').textContent = 'v' + report.version;
        setGauge(report.score);
        renderIP(report.ip, report.proxy, report.proxyMode);
        renderRows(report.items);
        renderFooter();
        if (report.proxyError) toast(report.proxyError, true);
    } catch (e) {
        handleError(e);
        $('rows').innerHTML = '<div class="empty">检测失败</div>';
    } finally {
        btn.disabled = false;
        btn.textContent = '重新检测';
        await renderBackup();
        await renderAdmin();
        updateActionButtons();
    }
}

async function withBusy(btn, fn) {
    document.querySelectorAll('.btn').forEach((b) => (b.disabled = true));
    btn.classList.add('busy');
    try {
        const msg = await fn();
        if (msg) toast(msg);
        await runCheck();
    } catch (e) {
        handleError(e);
        document.querySelectorAll('.btn').forEach((b) => (b.disabled = false));
        await renderBackup();
        updateActionButtons();
    } finally {
        btn.classList.remove('busy');
    }
}

$('rows').addEventListener('click', async (e) => {
    const fix = e.target.closest('[data-fix]');
    const restore = e.target.closest('[data-restore]');
    if (fix) {
        const id = fix.dataset.fix;
        const sel = fix.parentElement.querySelector('select');
        const needsBrowser = id === 'timezone' || id === 'language';
        const choice = await confirmBrowserAction(needsBrowser, '修改此项');
        if (!choice.ok) return;
        return withBusy(fix, () => FixItem(id, sel ? sel.value : '', choice.restart));
    }
    if (restore) {
        const id = restore.dataset.restore;
        const needsBrowser = id === 'timezone' || id === 'language';
        const choice = await confirmBrowserAction(needsBrowser, '恢复此项');
        if (!choice.ok) return;
        return withBusy(restore, () => RestoreItem(id, choice.restart));
    }
    if (e.target.closest('select')) return;
    const row = e.target.closest('.row[data-id]');
    if (row) {
        row.classList.toggle('open');
        row.classList.contains('open') ? openRows.add(row.dataset.id) : openRows.delete(row.dataset.id);
    }
});

$('btnCheck').onclick = runCheck;

$('btnRestoreAll').onclick = async (e) => {
    const btn = e.currentTarget;
    const needsBrowser = Boolean(backupInfo?.items?.some((kv) => kv.label.startsWith('时区') || kv.label.startsWith('语言')));
    const choice = await confirmBrowserAction(needsBrowser, '一键恢复');
    if (!choice.ok) return;
    return withBusy(btn, () => RestoreAll(choice.restart));
};

$('btnAdmin').onclick = () => RelaunchAsAdmin().catch(handleError);

$('ver').onclick = async () => {
    const btn = $('ver');
    if (btn.disabled) return;
    btn.disabled = true;
    $('verHint').textContent = '检查中…';
    try {
        const info = await CheckUpdate();
        if (info.error) {
            toast('检查更新失败：' + info.error, true);
            return;
        }
        updateInfo = info;
        renderFooter();
        if (info.hasUpdate) {
            openUpdateModal(info);
        } else {
            toast('当前已是最新版本 v' + info.currentVersion);
        }
    } catch (e) {
        toast('检查更新失败：' + String(e?.message ?? e), true);
    } finally {
        btn.disabled = false;
        renderVersionBtn();
    }
};

initGauge();
renderBackup();
renderAdmin();
runCheck().then(() => {
    CheckUpdate().then((info) => {
        if (!info || info.error) return;
        updateInfo = info;
        renderFooter();
        if (info.hasUpdate) {
            toast(`发现新版本 v${info.latestVersion}`, false, {
                label: '查看更新',
                run: () => openUpdateModal(info),
            });
        }
    }).catch(() => {});
});
