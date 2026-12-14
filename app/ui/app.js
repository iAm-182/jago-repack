const $ = s => document.querySelector(s);

const folderIn = $('#folder'), outdirIn = $('#outdir'), outnameIn = $('#outname'),
  oldpassIn = $('#oldpass'), newpassIn = $('#newpass'), tmpdirIn = $('#tmpdir'),
  partCountIn = $('#partCount'), splitSizeSel = $('#splitSize'),
  setsBox = $('#sets'), logBox = $('#log'), bar = $('#bar'), pct = $('#pct'),
  statusBox = $('#status'), startBtn = $('#start'), verifyBtn = $('#verify'),
  cancelBtn = $('#cancel'), partHint = $('#partHint'), onetime = $('#onetime'),
  folderMode = $('#folderMode'), recipientIn = $('#recipient'),
  oturlIn = $('#oturl'), otkeyIn = $('#otkey'), makeLink = $('#makeLink');

const state = { sets: [], selected: -1, jobId: null, es: null, busy: false, lastPassword: '' };

makeLink.onclick = async () => {
  const secret = newpassIn.value || state.lastPassword;
  if (!secret) return alert('Belum ada password - repack dulu atau isi password');
  makeLink.disabled = true;
  try {
    const r = await api('/api/onetimelink', { secret });
    if (!r.ok) return alert(r.message || 'gagal membuat link');
    try { await navigator.clipboard.writeText(r.url); } catch { }
    statusBox.className = 'status ok';
    statusBox.innerHTML = 'One-time link (sudah di-copy): <span class="pass">' + esc(r.url) + '</span>';
  } finally {
    makeLink.disabled = false;
  }
};

const verEl = $('#ver'), updStatus = $('#updStatus'), checkUpd = $('#checkUpd');
(async () => {
  try {
    const v = await api('/api/version');
    verEl.textContent = 'v' + v.version;
  } catch { }
})();
checkUpd.onclick = async () => {
  checkUpd.disabled = true;
  updStatus.textContent = 'cek update ...';
  try {
    const info = await api('/api/update/check');
    if (info.error) { updStatus.textContent = info.error; return; }
    if (!info.available) { updStatus.textContent = 'sudah versi terbaru (' + info.current_version + ')'; return; }
    updStatus.innerHTML = 'update v' + esc(info.latest_version) + ' tersedia ';
    const b = document.createElement('button');
    b.className = 'btn primary small';
    b.textContent = 'Update sekarang';
    b.onclick = async () => {
      b.disabled = true;
      b.textContent = 'mengunduh ...';
      const r = await api('/api/update/apply', {});
      b.remove();
      updStatus.textContent = r.message || (r.ok ? 'update terpasang' : 'gagal');
    };
    updStatus.appendChild(b);
  } finally {
    checkUpd.disabled = false;
  }
};

async function api(path, body) {
  const opt = body === undefined ? {} : {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body)
  };
  const r = await fetch(path, opt);
  return r.json();
}

const esc = s => String(s).replace(/[&<>"]/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));

function fmt(n) {
  const u = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  let f = n, i = 0;
  while (f >= 1024 && i < u.length - 1) { f /= 1024; i++; }
  return f.toFixed(1) + ' ' + u[i];
}

function parseSize(s) {
  const m = /^([\d.]+)\s*([kmg]?)b?$/i.exec(s);
  if (!m) return 0;
  const mult = { '': 1, k: 1024, m: 1024 ** 2, g: 1024 ** 3 }[m[2].toLowerCase()];
  return Math.floor(parseFloat(m[1]) * mult);
}

function fmtVal() { return document.querySelector('input[name=fmt]:checked').value; }
function splitVal() { return document.querySelector('input[name=split]:checked').value; }
function currentSet() { return state.sets[state.selected]; }

async function browse(inp) {
  const r = await api('/api/dialog/folder', {});
  if (r.path) inp.value = r.path;
}

$('#browseFolder').onclick = async () => { await browse(folderIn); if (folderIn.value && !folderMode.checked) scan(); };
folderMode.onchange = () => { setsBox.innerHTML = ''; if (folderIn.value && !folderMode.checked) scan(); };
$('#browseOut').onclick = () => browse(outdirIn);
$('#browseTmp').onclick = () => browse(tmpdirIn);
$('#toggleOld').onclick = () => { oldpassIn.type = oldpassIn.type === 'password' ? 'text' : 'password'; };
$('#genPass').onclick = () => { newpassIn.value = genPass(); };
$('#copyPass').onclick = async () => {
  if (!newpassIn.value) return;
  try { await navigator.clipboard.writeText(newpassIn.value); }
  catch { newpassIn.select(); document.execCommand('copy'); }
};

function genPass() {
  const b = new Uint8Array(18);
  crypto.getRandomValues(b);
  return btoa(String.fromCharCode(...b)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

async function scan() {
  if (!folderIn.value) return;
  const r = await api('/api/scan', { folder: folderIn.value });
  state.sets = r.sets || [];
  state.selected = state.sets.length ? 0 : -1;
  renderSets();
  if (state.selected >= 0) selectSet(0);
}

function renderSets() {
  setsBox.innerHTML = '';
  if (!state.sets.length) {
    setsBox.innerHTML = '<div class="hint">Tidak ada arsip terdeteksi di folder itu.</div>';
    return;
  }
  state.sets.forEach((s, i) => {
    const div = document.createElement('div');
    div.className = 'set' + (i === state.selected ? ' sel' : '');
    const missing = s.missing && s.missing.length;
    const warn = s.warn && s.warn.length;
    const badge = missing
      ? `<span class="badge err">${missing} part hilang</span>`
      : warn ? `<span class="badge warn">part terpotong?</span>`
        : `<span class="badge ok">lengkap</span>`;
    div.innerHTML = `
      <div class="top">
        <span class="name">${esc(s.main.split(/[\\/]/).pop())}</span>
        ${badge}
      </div>
      <div class="meta">${esc(s.scheme)} &middot; ${s.parts.length} part &middot; ${fmt(s.total)}</div>
      ${missing ? `<div class="meta">hilang: ${esc(s.missing.join(', '))}</div>` : ''}
      ${warn ? `<div class="meta">${esc(s.warn.join(' | '))}</div>` : ''}`;
    div.onclick = () => selectSet(i);
    setsBox.appendChild(div);
  });
}

function selectSet(i) {
  state.selected = i;
  [...setsBox.children].forEach((c, k) => c.classList.toggle('sel', k === i));
  const s = currentSet();
  if (!outnameIn.value) outnameIn.value = suggestName(s.main) + '-repack';
  partCountIn.value = s.parts.length;
  updateHint();
}

function suggestName(main) {
  let n = main.split(/[\\/]/).pop();
  n = n.replace(/\.(part\d+\.rar|z\d\d|r\d\d|\d{3})$/i, '');
  n = n.replace(/\.(zip|rar|7z)$/i, '');
  return n;
}

function updateHint() {
  const s = currentSet();
  if (!s) { partHint.textContent = ''; return; }
  if (splitVal() === 'count') {
    const n = Math.max(1, parseInt(partCountIn.value) || 1);
    partHint.textContent = `~${fmt(Math.ceil(s.total / n))} per part (perkiraan dari ukuran extract)`;
  } else if (splitVal() === 'match') {
    partHint.textContent = s.maxPart
      ? `volume ${fmt(s.maxPart)} - sama seperti part asli (~${Math.ceil(s.total / s.maxPart)} part)`
      : 'ukuran part asli tidak terdeteksi';
  } else if (splitVal() === 'size') {
    const vol = parseSize(splitSizeSel.value);
    partHint.textContent = vol ? `~${Math.ceil(s.total / vol)} part (perkiraan)` : '';
  } else {
    partHint.textContent = '';
  }
}

document.querySelectorAll('input[name=split]').forEach(r => r.onchange = updateHint);
partCountIn.oninput = updateHint;
splitSizeSel.onchange = updateHint;
document.querySelectorAll('input[name=fmt]').forEach(r => r.onchange = syncFormat);

function syncFormat() {
  const sfx = fmtVal() === 'sfx';
  const splits = document.querySelectorAll('input[name=split]');
  splits.forEach(r => {
    if (sfx) {
      r.disabled = true;
      if (r.value === 'none') r.checked = true;
    } else {
      r.disabled = false;
    }
  });
  splitSizeSel.disabled = sfx;
  partCountIn.disabled = sfx;
  updateHint();
}

function setProgress(p) {
  p = Math.max(0, Math.min(100, p));
  bar.style.width = p + '%';
  pct.textContent = p + '%';
}

function appendLog(line) {
  const lines = logBox.textContent ? logBox.textContent.split('\n') : [];
  lines.push(line);
  if (lines.length > 3000) lines.splice(0, lines.length - 3000);
  logBox.textContent = lines.join('\n');
  logBox.scrollTop = logBox.scrollHeight;
}

function setBusy(b) {
  state.busy = b;
  startBtn.disabled = b;
  verifyBtn.disabled = b;
  $('#extractOnly').disabled = b;
  cancelBtn.disabled = !b;
}

function showStatus(ev) {
  if (ev.status === 'done') {
    statusBox.className = 'status ok';
    statusBox.innerHTML = esc(ev.message || 'Selesai') +
      (ev.password ? ` &middot; Password: <span class="pass">${esc(ev.password)}</span>` : '') +
      (ev.out ? ` &middot; Hasil: ${esc(ev.out)}` : '');
    if (ev.password) {
      state.lastPassword = ev.password;
      if (onetime.checked) newpassIn.value = '';
      else newpassIn.value = ev.password;
    }
  } else if (ev.status === 'error') {
    statusBox.className = 'status err';
    statusBox.textContent = ev.message || 'Gagal';
  } else {
    statusBox.className = 'status run';
    statusBox.textContent = ev.message || ev.status;
  }
}

function openSSE(id) {
  if (state.es) state.es.close();
  const es = new EventSource('/api/events?id=' + id);
  state.es = es;
  es.onmessage = e => {
    const ev = JSON.parse(e.data);
    if (ev.type === 'log') appendLog(ev.line);
    else if (ev.type === 'progress') setProgress(ev.progress || 0);
    else if (ev.type === 'status') {
      if (ev.status === 'done') setProgress(100);
      showStatus(ev);
      es.close();
      setBusy(false);
    }
  };
  es.onerror = () => { es.close(); setBusy(false); };
}

async function startJob(mode) {
  const s = currentSet();
  const fromFolder = folderMode.checked;
  if (!fromFolder && !s) return alert('Pilih sumber dulu');
  if (!fromFolder && s.missing && s.missing.length) return alert('Masih ada part yang hilang - download dulu semua part');
  if (fromFolder && !folderIn.value) return alert('Pilih folder game dulu');
  if (mode === 'extract' && fromFolder) return alert('Sumber sudah berupa folder - pakai "Mulai Repack"');
  if (mode === 'repack' && (!outdirIn.value || !outnameIn.value)) return alert('Folder output dan nama file wajib diisi');

  let extractDir = '';
  if (mode === 'extract') {
    const d = await api('/api/dialog/folder', {});
    if (!d.path) return;
    extractDir = d.path;
  }

  api('/api/config', {
    lastFolder: folderIn.value,
    lastOutDir: outdirIn.value,
    lastFormat: fmtVal(),
    lastSplitMode: splitVal(),
    lastSplitSize: splitSizeSel.value,
    lastPartCount: parseInt(partCountIn.value) || 10,
    lastTmpDir: tmpdirIn.value,
    lastOnetime: onetime.checked,
    lastRecipient: recipientIn.value,
    lastFolderMode: folderMode.checked,
    oneTimeURL: oturlIn.value,
    oneTimeKey: otkeyIn.value
  });
  const r = await api('/api/start', {
    folder: folderIn.value,
    main: fromFolder ? folderIn.value : s.main,
    recipient: recipientIn.value,
    oldPass: oldpassIn.value,
    outDir: outdirIn.value,
    outName: outnameIn.value,
    format: fmtVal(),
    splitMode: mode === 'repack' ? splitVal() : 'none',
    splitSize: splitSizeSel.value,
    partCount: parseInt(partCountIn.value) || 1,
    newPass: newpassIn.value,
    tmpDir: tmpdirIn.value,
    verifyOnly: mode === 'verify',
    extractOnly: mode === 'extract',
    extractDir,
    includeHelper: $('#incHelper').checked
  });
  if (r.error) return alert(r.error);
  state.jobId = r.id;
  logBox.textContent = '';
  statusBox.className = 'status run';
  statusBox.textContent = 'Berjalan ...';
  setProgress(0);
  setBusy(true);
  openSSE(r.id);
}

startBtn.onclick = () => startJob('repack');
verifyBtn.onclick = () => startJob('verify');
$('#extractOnly').onclick = () => startJob('extract');
cancelBtn.onclick = () => { if (state.jobId) api('/api/cancel?id=' + state.jobId); };

const rebrandFolder = $('#rebrandFolder'), rebrandScan = $('#rebrandScan'),
  rebrandList = $('#rebrandList'), rebrandApply = $('#rebrandApply'), rebrandStatus = $('#rebrandStatus');
let rebrandItems = [];

$('#rebrandBrowse').onclick = () => browse(rebrandFolder);

rebrandScan.onclick = async () => {
  if (!rebrandFolder.value) return alert('Pilih folder dulu');
  rebrandStatus.textContent = 'scan ...';
  const r = await api('/api/rebrand/preview', { folder: rebrandFolder.value });
  if (!r.ok) { rebrandStatus.textContent = r.message; return; }
  rebrandItems = r.items || [];
  renderRebrand();
  rebrandStatus.textContent = rebrandItems.length
    ? rebrandItems.length + ' file branding lama ditemukan'
    : 'tidak ada branding lama terdeteksi';
};

function renderRebrand() {
  rebrandList.innerHTML = '';
  rebrandItems.forEach((it, i) => {
    const div = document.createElement('div');
    div.className = 'set';
    const checked = it.kind !== 'manual' ? 'checked' : '';
    const badge = it.kind === 'manual'
      ? '<span class="badge warn">cek manual</span>'
      : it.kind === 'installer'
        ? '<span class="badge warn">installer</span>'
        : '<span class="badge ok">aman</span>';
    div.innerHTML = `
      <div class="top">
        <label class="opt"><input type="checkbox" data-i="${i}" ${checked}> <span class="name">${esc(it.path)}</span></label>
        ${badge}
      </div>
      <div class="meta">${esc(it.brand || '-')} &middot; ${fmt(it.size)}${it.note ? ' &middot; ' + esc(it.note) : ''}</div>`;
    rebrandList.appendChild(div);
  });
  rebrandApply.disabled = !rebrandItems.length;
}

rebrandApply.onclick = async () => {
  const paths = [...rebrandList.querySelectorAll('input[type=checkbox]:checked')]
    .map(c => rebrandItems[+c.dataset.i].path);
  if (!paths.length) return alert('Tidak ada yang dicentang');
  if (!confirm('Bersihkan ' + paths.length + ' file? File dipindah ke _branding-backup (bisa dikembalikan).')) return;
  const r = await api('/api/rebrand/apply', { folder: rebrandFolder.value, paths });
  if (!r.ok) return alert(r.message);
  rebrandStatus.textContent = `${r.moved} file dipindah ke ${r.backup} - branding JagoGames dipasang`;
  rebrandItems = [];
  renderRebrand();
  rebrandApply.disabled = true;
};

(async () => {
  const c = await api('/api/config');
  folderIn.value = c.lastFolder || '';
  outdirIn.value = c.lastOutDir || '';
  tmpdirIn.value = c.lastTmpDir || '';
  if (c.lastFormat) {
    const el = document.querySelector(`input[name=fmt][value="${c.lastFormat}"]`);
    if (el) el.checked = true;
  }
  if (c.lastSplitMode) {
    const el = document.querySelector(`input[name=split][value="${c.lastSplitMode}"]`);
    if (el) el.checked = true;
  }
  if (c.lastSplitSize) splitSizeSel.value = c.lastSplitSize;
  if (c.lastPartCount) partCountIn.value = c.lastPartCount;
  if (c.lastOnetime !== undefined) onetime.checked = c.lastOnetime;
  if (c.lastRecipient) recipientIn.value = c.lastRecipient;
  if (c.lastFolderMode) folderMode.checked = c.lastFolderMode;
  if (c.oneTimeURL) oturlIn.value = c.oneTimeURL;
  if (c.oneTimeKey) otkeyIn.value = c.oneTimeKey;
  syncFormat();
  if (folderIn.value) scan();
})();
