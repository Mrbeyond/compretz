const fileInput = document.getElementById('fileInput');
const dropzone = document.getElementById('dropzone');
const filesSection = document.getElementById('filesSection');
const fileList = document.getElementById('fileList');
const fileCount = document.getElementById('fileCount');
const compressButton = document.getElementById('compressButton');
const clearButton = document.getElementById('clearButton');
const downloadAllButton = document.getElementById('downloadAllButton');
const settingsButton = document.getElementById('settingsButton');
const settingsPanel = document.getElementById('settingsPanel');
const setupSection = document.getElementById('setupSection');
const compressorSection = document.getElementById('compressorSection');
const dependencyList = document.getElementById('dependencyList');
const dependencyCount = document.getElementById('dependencyCount');
const installChoices = document.getElementById('installChoices');
const installButton = document.getElementById('installButton');
const quitButton = document.getElementById('quitButton');
const closeAppButton = document.getElementById('closeAppButton');
const setupProgress = document.getElementById('setupProgress');
const setupProgressText = document.getElementById('setupProgressText');
const setupSuccess = document.getElementById('setupSuccess');
const setupSuccessText = document.getElementById('setupSuccessText');
const setupError = document.getElementById('setupError');
const setupErrorText = document.getElementById('setupErrorText');
const retryButton = document.getElementById('retryButton');
const errorQuitButton = document.getElementById('errorQuitButton');

let selectedFiles = [];
let resultEntries = [];

const formatBytes = (bytes) => {
  if (!bytes) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB'];
  const index = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
  const value = bytes / Math.pow(1024, index);
  return `${value >= 10 || index === 0 ? value.toFixed(0) : value.toFixed(1)} ${units[index]}`;
};

const extension = (name) => name.includes('.') ? name.split('.').pop().toLowerCase() : 'file';

function addFiles(files) {
  const incoming = Array.from(files).filter((file) => /\.(png|jpe?g|webp)$/i.test(file.name));
  const seen = new Set(selectedFiles.map((file) => `${file.name}:${file.size}:${file.lastModified}`));
  for (const file of incoming) {
    const key = `${file.name}:${file.size}:${file.lastModified}`;
    if (!seen.has(key)) {
      selectedFiles.push(file);
      seen.add(key);
    }
  }
  resultEntries = [];
  renderFiles();
}

function renderFiles() {
  filesSection.hidden = selectedFiles.length === 0;
  fileCount.textContent = selectedFiles.length ? `(${selectedFiles.length})` : '';
  fileList.innerHTML = '';
  selectedFiles.forEach((file, index) => {
    const entry = resultEntries.find((item) => item.original === file);
    const row = document.createElement('div');
    row.className = 'file-row';
    row.innerHTML = `
      <div class="file-list-icon">${extension(file.name)}</div>
      <div class="file-meta">
        <span class="file-name"></span>
        <span class="file-status"></span>
      </div>
      <div class="file-actions"></div>
      <button class="remove-button" type="button" aria-label="Remove ${file.name.replace(/[<>&"]/g, '')}">×</button>`;
    row.querySelector('.file-name').textContent = file.name;
    const status = row.querySelector('.file-status');
    const actions = row.querySelector('.file-actions');

    if (!entry) {
      status.textContent = formatBytes(file.size);
    } else if (entry.status === 'compressing') {
      const percentage = entry.progress ?? 0;
      status.innerHTML = `<span class="inline-progress"><span style="width:${percentage}%"></span></span><span class="processing-label">Compressing… ${percentage}%</span>`;
    } else if (entry.status === 'error') {
      status.classList.add('error');
      status.textContent = entry.result.error;
    } else {
      const result = entry.result;
      const saving = result.original_size > 0
        ? ((result.original_size - result.final_size) / result.original_size) * 100
        : 0;
      status.innerHTML = `${formatBytes(result.original_size)} <span aria-hidden="true">→</span> ${formatBytes(result.final_size)}${saving > 0 ? ` <strong class="saved">· ${saving.toFixed(1)}% smaller</strong>` : ''}`;
      actions.innerHTML = `
        <a class="result-button" href="${entry.downloadURL}" download>Download</a>
        <button class="result-button replace" type="button">Replace original</button>`;
      actions.querySelector('.replace').addEventListener('click', () => replaceOriginal(entry));
    }

    row.querySelector('.remove-button').addEventListener('click', () => {
      const removed = selectedFiles[index];
      selectedFiles.splice(index, 1);
      resultEntries = resultEntries.filter((entry) => entry.original !== removed);
      downloadAllButton.hidden = resultEntries.filter((entry) => entry.downloadURL).length < 2;
      renderFiles();
    });
    fileList.appendChild(row);
  });
}

dropzone.addEventListener('click', () => fileInput.click());
fileInput.addEventListener('change', () => {
  addFiles(fileInput.files);
  fileInput.value = '';
});

for (const eventName of ['dragenter', 'dragover']) {
  dropzone.addEventListener(eventName, (event) => {
    event.preventDefault();
    dropzone.classList.add('dragging');
  });
}
for (const eventName of ['dragleave', 'drop']) {
  dropzone.addEventListener(eventName, (event) => {
    event.preventDefault();
    dropzone.classList.remove('dragging');
  });
}
dropzone.addEventListener('drop', (event) => addFiles(event.dataTransfer.files));

window.addEventListener('paste', (event) => {
  const pasted = [];
  for (const item of event.clipboardData?.items || []) {
    if (item.kind === 'file') {
      const file = item.getAsFile();
      if (file) pasted.push(file);
    }
  }
  if (pasted.length) addFiles(pasted);
});

clearButton.addEventListener('click', () => {
  selectedFiles = [];
  resultEntries = [];
  renderFiles();
  downloadAllButton.hidden = true;
});

settingsButton.addEventListener('click', () => {
  settingsPanel.hidden = !settingsPanel.hidden;
});

async function closeApp() {
  closeAppButton.disabled = true;
  closeAppButton.textContent = 'Closing…';
  try {
    const response = await fetch('/api/close', { method: 'POST' });
    if (!response.ok) throw new Error(await response.text());
    document.body.innerHTML = `
      <main class="shell shutdown-screen">
        <div class="shutdown-mark" aria-hidden="true">✓</div>
        <h1>compretz closed</h1>
        <p>You can safely close this browser tab.</p>
      </main>`;
  } catch (error) {
    closeAppButton.disabled = false;
    closeAppButton.textContent = 'Close app';
    window.alert(`Could not close the app: ${error.message}`);
  }
}

closeAppButton.addEventListener('click', closeApp);
quitButton.addEventListener('click', closeApp);
errorQuitButton.addEventListener('click', closeApp);

function showCompressor() {
  setupSection.hidden = true;
  compressorSection.hidden = false;
  settingsButton.hidden = false;
}

function renderDependencyState(payload) {
  const missing = payload.tools.filter((tool) =>
    ['oxipng', 'cwebp', 'jpegtran', 'pngquant'].includes(tool.name) &&
    !tool.available
  );

  if (missing.length === 0) {
    showCompressor();
    return false;
  }

  setupSection.hidden = false;
  compressorSection.hidden = true;
  settingsButton.hidden = true;
  dependencyCount.textContent = `${missing.length} missing`;
  dependencyList.innerHTML = '';
  missing.forEach((tool) => {
    const row = document.createElement('div');
    row.className = 'dependency-row';
    row.innerHTML = `<strong></strong><span class="dependency-status">Not installed</span>`;
    row.querySelector('strong').textContent = tool.name;
    dependencyList.appendChild(row);
  });
  return true;
}

async function refreshSetupState() {
  try {
    const response = await fetch('/api/tools');
    if (!response.ok) throw new Error('Could not check local dependencies.');
    return renderDependencyState(await response.json());
  } catch (error) {
    setupSection.hidden = false;
    compressorSection.hidden = true;
    settingsButton.hidden = true;
    setupError.hidden = false;
    setupErrorText.textContent = error.message;
    return true;
  }
}

installButton.addEventListener('click', async () => {
  const policy = document.querySelector('input[name="retention"]:checked').value;
  installChoices.hidden = true;
  setupProgress.hidden = false;
  setupSuccess.hidden = true;
  setupError.hidden = true;
  setupProgressText.textContent = 'Installing dependencies…';

  try {
    const response = await fetch('/api/setup', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ policy })
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || 'Installation failed.');
    if (payload.error) throw new Error(payload.error);

    setupProgress.hidden = true;
    setupSuccess.hidden = false;
    setupSuccessText.textContent = policy === 'cleanup'
      ? 'All required tools are ready. They will be removed when you close the app.'
      : 'All required tools are ready and will remain available for future use.';
  } catch (error) {
    setupProgress.hidden = true;
    setupError.hidden = false;
    setupErrorText.textContent = error.message;
  }
});

retryButton.addEventListener('click', () => {
  setupError.hidden = true;
  installChoices.hidden = false;
});

document.getElementById('continueButton').addEventListener('click', async () => {
  if (await refreshSetupState()) return;
  showCompressor();
});

compressButton.addEventListener('click', async () => {
  if (!selectedFiles.length) return;
  compressButton.disabled = true;
  compressButton.textContent = 'Compressing…';
  resultEntries = [];
  downloadAllButton.hidden = true;

  for (let index = 0; index < selectedFiles.length; index++) {
    const file = selectedFiles[index];
    const percentage = Math.round(((index + 1) / selectedFiles.length) * 100);
    const entry = { original: file, status: 'compressing', progress: percentage };
    resultEntries.push(entry);
    renderFiles();

    const form = new FormData();
    form.append('files', file, file.name);
    form.append('mode', document.getElementById('modeSelect').value);
    if (document.getElementById('stripMeta').checked) form.append('strip_meta', 'on');

    try {
      const response = await fetch('/api/compress', { method: 'POST', body: form });
      if (!response.ok) throw new Error(await response.text());
      const payload = await response.json();
      const item = payload.results[0];
      if (item.error) {
        entry.status = 'error';
        entry.result = item;
      } else {
        entry.status = 'complete';
        entry.result = item;
        entry.downloadURL = payload.download_urls?.[0] || payload.download_url;
      }
    } catch (error) {
      entry.status = 'error';
      entry.result = { filename: file.name, error: error.message };
    }
    renderFiles();
  }

  compressButton.disabled = false;
  compressButton.textContent = 'Compress images';
  downloadAllButton.hidden = resultEntries.filter((entry) => entry.downloadURL).length < 2;
});

async function replaceOriginal(entry) {
  if (!entry?.downloadURL) return;
  try {
    const response = await fetch(entry.downloadURL);
    const blob = await response.blob();
    const replacement = new File([blob], entry.result.filename, { type: blob.type || 'application/octet-stream' });
    const originalIndex = selectedFiles.findIndex((file) => file === entry.original);
    if (originalIndex >= 0) selectedFiles[originalIndex] = replacement;
    entry.original = replacement;
    renderFiles();
  } catch (error) {
    window.location.href = entry.downloadURL;
  }
}

downloadAllButton.addEventListener('click', async () => {
  const ids = resultEntries
    .map((entry) => entry.downloadURL)
    .filter(Boolean)
    .map((url) => new URL(url, window.location.origin).searchParams.get('id'))
    .filter(Boolean);
  if (!ids.length) return;
  downloadAllButton.disabled = true;
  downloadAllButton.textContent = 'Preparing ZIP…';
  try {
    const response = await fetch('/api/zip', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ ids })
    });
    if (!response.ok) throw new Error(await response.text());
    const payload = await response.json();
    window.location.href = payload.download_url;
  } finally {
    downloadAllButton.disabled = false;
    downloadAllButton.textContent = 'Download all (.zip)';
  }
});

refreshSetupState();
