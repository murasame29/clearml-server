let timer: number | undefined;

export function toast(message: string): void {
  let el = document.getElementById('gr-toast');
  if (!el) {
    el = document.createElement('div');
    el.id = 'gr-toast';
    el.className = 'gr-toast';
    el.setAttribute('role', 'status');
    document.body.appendChild(el);
  }
  el.textContent = message;
  el.classList.add('show');
  window.clearTimeout(timer);
  timer = window.setTimeout(() => el?.classList.remove('show'), 3000);
}
