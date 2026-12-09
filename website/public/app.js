'use strict';
const commands = {
  linux: 'curl -fsSL https://raw.githubusercontent.com/MrGray17/Mirage/v1.6.0/scripts/install-plugin.sh | bash',
  windows: 'irm https://raw.githubusercontent.com/MrGray17/Mirage/v1.6.0/scripts/install-plugin.ps1 | iex'
};
const command = document.querySelector('#install-command');
const copyStatus = document.querySelector('#copy-status');
document.querySelectorAll('[data-os]').forEach(button => button.addEventListener('click', () => {
  const os = button.dataset.os;
  document.querySelectorAll('[data-os]').forEach(item => {
    const active = item === button;
    item.classList.toggle('active', active);
    item.setAttribute('aria-pressed', String(active));
  });
  command.textContent = commands[os];
  document.querySelector('#shell-label').textContent = os === 'linux' ? 'BASH' : 'POWERSHELL';
  document.querySelector('#os-note').textContent = os === 'linux'
    ? 'Stable v1.6.0 supports the cooperative MCP workflow on Linux amd64. Use this command inside WSL when your coding agent also runs there.'
    : 'For Windows desktop agents using the Linux WSL backend. Requires PowerShell, WSL2 and Ubuntu. Native Windows backend and clean-account installation are not qualified.';
  copyStatus.textContent = '';
}));
document.querySelector('#copy-command').addEventListener('click', async () => {
  try {
    await navigator.clipboard.writeText(command.textContent);
    copyStatus.textContent = 'Command copied. Paste it into your terminal to install.';
  } catch {
    const range = document.createRange();
    range.selectNodeContents(command);
    const selection = window.getSelection();
    selection.removeAllRanges();
    selection.addRange(range);
    copyStatus.textContent = 'Command selected. Use your keyboard or browser menu to copy it.';
  }
});
const status = document.querySelector('#demo-status');
const detail = document.querySelector('#demo-detail');
const stateLabel = document.querySelector('#demo-state-label');
const state = document.querySelector('.demo-state');
const panelTitle = document.querySelector('#demo-panel-title');
const panelText = document.querySelector('#demo-panel-text');
const approve = document.querySelector('#approve-demo');
const stale = document.querySelector('#stale-demo');
let workspaceChanged = false;
approve.addEventListener('click', () => {
  if (workspaceChanged) {
    state.dataset.state = 'blocked';
    status.textContent = 'Saved approval refused. Fresh review required.';
    detail.textContent = 'The project snapshot no longer matches the reviewed plan.';
    stateLabel.textContent = 'BLOCKED';
    panelTitle.textContent = 'New work stays intact.';
    panelText.textContent = 'In this illustration, another file changed after preview. Mirage refuses to apply the old plan.';
  } else {
    state.dataset.state = 'committed';
    status.textContent = 'Exact change committed in this illustration.';
    detail.textContent = 'The reviewed plan and workspace state match.';
    stateLabel.textContent = 'COMMITTED';
    panelTitle.textContent = 'The approved bytes land.';
    panelText.textContent = 'The proposed file content matches the reviewed plan. Only that exact single-file change is committed.';
    stale.disabled = true;
  }
  approve.disabled = true;
});
stale.addEventListener('click', () => {
  workspaceChanged = true;
  state.dataset.state = 'changed';
  status.textContent = 'Another file changed after the preview.';
  detail.textContent = 'Try the saved approval to see the workspace check reject it.';
  stateLabel.textContent = 'CHANGED';
  panelTitle.textContent = 'A newer workspace.';
  panelText.textContent = 'The saved plan belongs to the old snapshot. Attempting to apply it now requires the freshness check.';
  approve.textContent = 'Try the saved approval';
  stale.disabled = true;
});
document.querySelector('#reset-demo').addEventListener('click', () => {
  workspaceChanged = false;
  delete state.dataset.state;
  status.textContent = 'Preview ready. Your files are unchanged.';
  detail.textContent = 'Review the exact change before deciding to apply it.';
  stateLabel.textContent = 'PREVIEW';
  panelTitle.textContent = 'Review. Then decide.';
  panelText.textContent = 'Mirage presents the proposed bytes and waits. Approval applies to this plan and this workspace state.';
  approve.disabled = false;
  stale.disabled = false;
  approve.textContent = 'Approve sample change';
});
const captures = {
  review: { src: 'assets/proposal-review.png', alt: 'Real Mirage terminal preview of shipping.py, showing the exact diff and waiting for approval', caption: 'Actual v1.5.1 CLI capture · Sample fix · Paused before approval' },
  stale: { src: 'assets/stale-approval-blocked.png', alt: 'Real Mirage rejection of a stale saved approval after settings.json changes, preserving newer work and leaving shipping.py unchanged', caption: 'Actual v1.5.1 CLI capture · Simulated fixture approval · Stale plan refused' }
};
document.querySelectorAll('[data-capture]').forEach(button => button.addEventListener('click', () => {
  document.querySelectorAll('[data-capture]').forEach(item => {
    item.classList.toggle('active', item === button);
    item.setAttribute('aria-pressed', String(item === button));
  });
  const capture = captures[button.dataset.capture];
  document.querySelector('#capture-image').src = capture.src;
  document.querySelector('#capture-image').alt = capture.alt;
  document.querySelector('#capture-link').href = capture.src;
  document.querySelector('#capture-caption').textContent = capture.caption;
}));

// Decorative effects never control the page or replace the native cursor.
// A single animation frame batches pointer updates; touch and reduced motion
// leave the original static design intact.
const finePointer = window.matchMedia('(hover: hover) and (pointer: fine)');
const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)');
const glow = document.querySelector('.pointer-glow');
const heroArt = document.querySelector('[data-pointer-hero]');
const reactiveCards = [...document.querySelectorAll('[data-pointer-cards] article')];
let pointerFrame = null;
let latestPointer = null;
let effectsActive = false;

function clearPointerEffects() {
  latestPointer = null;
  if (pointerFrame !== null) {
    window.cancelAnimationFrame(pointerFrame);
    pointerFrame = null;
  }
  glow.classList.remove('visible');
  heroArt.style.removeProperty('--pointer-x');
  heroArt.style.removeProperty('--pointer-y');
  reactiveCards.forEach(card => {
    card.classList.remove('pointer-active');
    card.style.removeProperty('--light-x');
    card.style.removeProperty('--light-y');
  });
}

function renderPointerEffects() {
  pointerFrame = null;
  if (!latestPointer || !effectsActive || document.hidden) return;
  const {x, y} = latestPointer;
  glow.style.setProperty('--cursor-x', `${x}px`);
  glow.style.setProperty('--cursor-y', `${y}px`);
  glow.classList.add('visible');
  const bounds = heroArt.getBoundingClientRect();
  const inHero = bounds.width > 0 && bounds.height > 0 && y >= bounds.top - 160 && y <= bounds.bottom + 100;
  const shiftX = inHero ? Math.max(-1, Math.min(1, (x - bounds.left) / bounds.width * 2 - 1)) * 10 : 0;
  const shiftY = inHero ? Math.max(-1, Math.min(1, (y - bounds.top) / bounds.height * 2 - 1)) * 8 : 0;
  heroArt.style.setProperty('--pointer-x', `${shiftX}px`);
  heroArt.style.setProperty('--pointer-y', `${shiftY}px`);
  reactiveCards.forEach(card => {
    const box = card.getBoundingClientRect();
    const hovered = x >= box.left && x <= box.right && y >= box.top && y <= box.bottom;
    card.classList.toggle('pointer-active', hovered);
    if (hovered) {
      card.style.setProperty('--light-x', `${x - box.left}px`);
      card.style.setProperty('--light-y', `${y - box.top}px`);
    }
  });
}

function trackPointer(event) {
  if (event.pointerType === 'touch' || !effectsActive) return;
  latestPointer = {x: event.clientX, y: event.clientY};
  if (pointerFrame === null) pointerFrame = window.requestAnimationFrame(renderPointerEffects);
}

function configurePointerEffects() {
  effectsActive = finePointer.matches && !reducedMotion.matches;
  document.removeEventListener('pointermove', trackPointer);
  document.documentElement.classList.toggle('pointer-effects-enabled', effectsActive);
  clearPointerEffects();
  if (effectsActive) document.addEventListener('pointermove', trackPointer, {passive: true});
}

finePointer.addEventListener('change', configurePointerEffects);
reducedMotion.addEventListener('change', configurePointerEffects);
document.documentElement.addEventListener('pointerleave', clearPointerEffects);
window.addEventListener('blur', clearPointerEffects);
window.addEventListener('scroll', clearPointerEffects, {passive: true});
document.addEventListener('visibilitychange', () => {
  if (document.hidden) clearPointerEffects();
});
configurePointerEffects();
