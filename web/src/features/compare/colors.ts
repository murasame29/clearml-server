// Port of the official color-hash service (string-to-color + TinyColor shade), without user color preferences.
const SEED = 16777215;
const FACTOR = 49979693;

function stringToColorHex(label: string): string {
  const text = JSON.stringify(label);
  const codes = Array.from({ length: text.length }, (_, i) => text.charCodeAt(i));
  const { b } = codes.reduce((acc, code) => {
    const d = Math.max(acc.d, code);
    return { d, b: (acc.b + code * Math.trunc(SEED / d) * FACTOR) % SEED };
  }, { b: 1, d: 0 });
  const hex = ((b * text.length) % SEED).toString(16);
  return hex.length < 6 ? hex.padEnd(6, hex) : hex;
}

/** Official color-hash color of a task label as [r, g, b]. */
export function taskColorRgb(label: string): [number, number, number] {
  const hex = stringToColorHex(label);
  const r = parseInt(hex.slice(0, 2), 16);
  const g = parseInt(hex.slice(2, 4), 16);
  const b = parseInt(hex.slice(4, 6), 16);
  const brightness = (r * 299 + g * 587 + b * 114) / 1000;
  return brightness > 210 ? [Math.round(r * 0.88), Math.round(g * 0.88), Math.round(b * 0.88)] : [r, g, b];
}

/** Official color-hash color of a task label as #rrggbb. */
export function taskColor(label: string): string {
  const [r, g, b] = taskColorRgb(label);
  return `#${[r, g, b].map((value) => value.toString(16).padStart(2, '0')).join('')}`;
}

/** Key under which a task's color preference is stored. */
export const taskColorKey = (task: { id: string; name: string }) => `${task.name}-${task.id}`;
