import { useCallback, useMemo, useState } from 'react';
import type Plotly from 'plotly.js-dist-min';
import { ColorPicker } from '../compare/ColorPicker';
import { hexToRgb, rgbaToHex, useColorPreferences } from '../compare/colorPrefs';
import { COLOR_NAMES } from './colorNames';
import { fireAndForget } from '../../lib/async';
import { isMergeableTrace, type ChartTrace } from '../../lib/plotly';

/** Same color derivation as the official string-to-color hash. */
const NAMED = new Map(COLOR_NAMES.split(',').map((entry) => {
  const [name, hex] = entry.split(':');
  return [name, [0, 2, 4].map((i) => parseInt(hex.slice(i, i + 2), 16))] as const;
}));

/** Port of string-to-color as used by the official ColorHashService (name + "?"). */
export function seriesColor(name: string): string {
  const text = JSON.stringify(`${name.trim()}?`);
  const seed = 16777215;
  const factor = 49979693;
  const codes = Array.from({ length: text.length }, (_, i) => text.charCodeAt(i));
  const { b } = codes.reduce((acc, c) => {
    const d = Math.max(acc.d, c);
    return { d, b: (acc.b + c * Math.trunc(seed / d) * factor) % seed };
  }, { b: 1, d: 0 });
  const raw = ((b * text.length) % seed).toString(16);
  const hex = raw.repeat(Math.ceil(6 / raw.length) + 1);
  const base = [0, 2, 4].map((i) => parseInt(hex.slice(i, i + 2), 16));
  // string-to-color mixes in the colors named by words of the text (e.g. "blue").
  const named = (text.match(/[A-Z]{2,}(?=[A-Z][a-z]|\b)|[A-Z]?[a-z]+|[A-Z]+|\d+/g) ?? []).map((word) => NAMED.get(word.toLowerCase())).filter((value): value is number[] => Boolean(value));
  const mixed = [0, 1, 2].map((i) => named.reduce((acc, value) => acc + value[i], 0) / named.length);
  const tinted = named.length ? base.map((value, i) => Math.trunc(0.25 * value + 0.75 * mixed[i])) : base;
  const rgb = (tinted[0] * 299 + tinted[1] * 587 + tinted[2] * 114) / 1000 > 210 ? tinted.map((v) => Math.round(v * 0.88)) : tinted;
  return `rgb(${rgb[0]}, ${rgb[1]}, ${rgb[2]})`;
}

const rgbString = (rgb: number[]) => `rgb(${Math.round(rgb[0])}, ${Math.round(rgb[1])}, ${Math.round(rgb[2])})`;
/** Official color key of a trace outside compare: the trimmed name plus "?". */
export const colorKeyOf = (name: string | undefined) => `${(name ?? '').trim()}?`;

function cssToHex(color: string): string {
  const match = /rgba?\((\d+),\s*(\d+),\s*(\d+)/.exec(color);
  if (match) return rgbaToHex([Number(match[1]), Number(match[2]), Number(match[3])]);
  return color.startsWith('#') && color.length === 7 ? color : '#000000';
}

type Open = { x: number; y: number; key: string; color: string };

/** Saved color preferences, live preview and the Edit Color picker for chart traces. */
export function useTraceColors() {
  const { prefs, saveColor } = useColorPreferences();
  const [preview, setPreview] = useState<Record<string, string>>({});
  const [open, setOpen] = useState<Open | null>(null);

  const colorFor = useCallback((name: string | undefined, original?: unknown): string => {
    const key = colorKeyOf(name);
    if (preview[key]) return preview[key];
    const saved = prefs[key];
    if (saved) return rgbString(saved);
    if (typeof original === 'string' && original) return original;
    return seriesColor(key.slice(0, -1));
  }, [prefs, preview]);

  /** Applies saved/preview colors to every trace that has no per point colors. */
  const colorize = useCallback(<T extends Plotly.Data>(data: T[]): (T | ChartTrace)[] => data.map((trace) => {
    if (!isMergeableTrace(trace)) return trace;
    if (Array.isArray(trace.line?.color) || Array.isArray(trace.marker?.color)) return trace;
    const color = colorFor(trace.name, trace.marker?.color ?? trace.line?.color);
    const recolored: ChartTrace = { ...trace, line: { ...trace.line, color }, ...(trace.marker ? { marker: { ...trace.marker, color } } : {}) };
    return recolored;
  }), [colorFor]);

  const openPicker = useCallback((name: string | undefined, color: string, position: { x: number; y: number }) => {
    setOpen({ ...position, key: colorKeyOf(name), color: cssToHex(color) });
  }, []);

  const picker = useMemo(() => (open ? (
    <ColorPicker
      top={open.y}
      left={open.x}
      color={open.color}
      onChange={(hex) => setPreview({ [open.key]: rgbString(hexToRgb(hex)) })}
      onClose={() => { setPreview({}); setOpen(null); }}
      onApply={(hex) => { fireAndForget(async () => { await saveColor(open.key, hexToRgb(hex)); setPreview({}); }); setOpen(null); }}
    />
  ) : null), [open, saveColor]);

  return { colorFor, colorize, openPicker, picker };
}
