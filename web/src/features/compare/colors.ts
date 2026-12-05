// Port of the official color-hash service (string-to-color + TinyColor shade), without user color preferences.
const SEED = 16777215;
const FACTOR = 49979693;

function stringToColorHex(label: string): string {
  const text = JSON.stringify(label);
  let b = 1;
  let d = 0;
  for (let i = 0; i < text.length; i += 1) {
    const code = text.charCodeAt(i);
    if (code > d) d = code;
    const f = Math.trunc(SEED / d);
    b = (b + code * f * FACTOR) % SEED;
  }
  let hex = ((b * text.length) % SEED).toString(16);
  if (hex.length < 6) hex = hex.padEnd(6, hex);
  return hex;
}

export function taskColorRgb(label: string): [number, number, number] {
  const hex = stringToColorHex(label);
  let r = parseInt(hex.slice(0, 2), 16);
  let g = parseInt(hex.slice(2, 4), 16);
  let b = parseInt(hex.slice(4, 6), 16);
  const brightness = (r * 299 + g * 587 + b * 114) / 1000;
  if (brightness > 210) {
    r = Math.round(r * 0.88);
    g = Math.round(g * 0.88);
    b = Math.round(b * 0.88);
  }
  return [r, g, b];
}

export function taskColor(label: string): string {
  const [r, g, b] = taskColorRgb(label);
  return `#${[r, g, b].map((value) => value.toString(16).padStart(2, '0')).join('')}`;
}

export const taskColorKey = (task: { id: string; name: string }) => `${task.name}-${task.id}`;
