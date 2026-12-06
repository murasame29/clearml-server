const toastState: { timer?: number } = {};

function toastElement(): HTMLElement {
  const existing = document.getElementById('gr-toast');
  if (existing) return existing;
  const el = document.createElement('div');
  el.id = 'gr-toast';
  el.className = 'gr-toast';
  el.setAttribute('role', 'status');
  document.body.appendChild(el);
  return el;
}

/** Shows a short message in the graphs toast. */
export function toast(message: string): void {
  const el = toastElement();
  el.textContent = message;
  el.classList.add('show');
  window.clearTimeout(toastState.timer);
  toastState.timer = window.setTimeout(() => el.classList.remove('show'), 3000);
}
