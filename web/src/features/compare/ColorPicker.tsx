import { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { hexToRgb, rgbaToHex } from './colorPrefs';

export const PRESET_COLORS = ['#1f77b4', '#ff7f0e', '#2ca02c', '#d62728', '#9467bd', '#8c564b', '#e377c2', '#7f7f7f', '#bcbd22', '#17becf', '#af1d41', '#d5d728'];
export const PICKER_WIDTH = 230;
export const PICKER_HEIGHT = 405;

type Hsv = { h: number; s: number; v: number };

function rgbToHsv([r, g, b]: number[]): Hsv {
  const rn = r / 255; const gn = g / 255; const bn = b / 255;
  const max = Math.max(rn, gn, bn);
  const d = max - Math.min(rn, gn, bn);
  let h = 0;
  if (d !== 0) {
    if (max === rn) h = ((gn - bn) / d) % 6;
    else if (max === gn) h = (bn - rn) / d + 2;
    else h = (rn - gn) / d + 4;
  }
  return { h: (h * 60 + 360) % 360, s: max === 0 ? 0 : d / max, v: max };
}

function hsvToRgb({ h, s, v }: Hsv): [number, number, number] {
  const f = (n: number) => {
    const k = (n + h / 60) % 6;
    return v - v * s * Math.max(Math.min(k, 4 - k, 1), 0);
  };
  return [Math.round(f(5) * 255), Math.round(f(3) * 255), Math.round(f(1) * 255)];
}

function useDrag(onMove: (x: number, y: number) => void) {
  const ref = useRef<HTMLDivElement>(null);
  const start = (event: React.MouseEvent) => {
    const element = ref.current;
    if (!element) return;
    const update = (e: MouseEvent | React.MouseEvent) => {
      const rect = element.getBoundingClientRect();
      onMove(Math.min(1, Math.max(0, (e.clientX - rect.left) / rect.width)), Math.min(1, Math.max(0, (e.clientY - rect.top) / rect.height)));
    };
    update(event);
    const up = () => { document.removeEventListener('mousemove', update); document.removeEventListener('mouseup', up); };
    document.addEventListener('mousemove', update);
    document.addEventListener('mouseup', up);
  };
  return { ref, start };
}

type Props = {
  top: number;
  left: number;
  color: string;
  onChange: (hex: string) => void;
  onClose: () => void;
  onApply: (hex: string) => void;
};

/** Task color picker with the official layout: saturation area, hue slider, presets, CLOSE / APPLY. */
export function ColorPicker({ top, left, color, onChange, onClose, onApply }: Props) {
  const [hsv, setHsv] = useState<Hsv>(() => rgbToHsv(hexToRgb(color)));
  const hex = rgbaToHex(hsvToRgb(hsv));
  // Same placement as the official color-picker-wrapper: flip above/left when it would leave the window.
  const areaTop = top + PICKER_HEIGHT >= window.innerHeight ? Math.max(top - PICKER_HEIGHT, 15) : top;
  const areaLeft = left + PICKER_WIDTH >= window.innerWidth ? Math.max(left - PICKER_WIDTH, 15) : left;
  const sl = useDrag((x, y) => setHsv((state) => ({ ...state, s: x, v: 1 - y })));
  const hue = useDrag((x) => setHsv((state) => ({ ...state, h: x * 360 })));

  useEffect(() => { onChange(hex); }, [hex]); // eslint-disable-line react-hooks/exhaustive-deps

  return createPortal(
    <div className="cp-wrapper" style={{ top: areaTop, left: areaLeft }} data-id="colorPicker">
      <div className="color-picker" onMouseDown={(event) => event.stopPropagation()}>
        <div className="saturation-lightness" ref={sl.ref} style={{ backgroundColor: `hsl(${hsv.h}, 100%, 50%)` }} onMouseDown={sl.start} data-id="colorPickerArea">
          <div className="cursor" style={{ left: `${hsv.s * 100}%`, top: `${(1 - hsv.v) * 100}%` }} />
        </div>
        <div className="hue-alpha">
          <div className="left"><div className="selected-color" style={{ backgroundColor: hex }} data-id="colorPickerSelected" /></div>
          <div className="right">
            <div className="hue" ref={hue.ref} onMouseDown={hue.start}>
              <div className="cursor" style={{ left: `calc(${(hsv.h / 360) * 100}% - 8px)` }} />
            </div>
          </div>
        </div>
        <div className="preset-area">
          <hr />
          <div className="preset-label">Preset colors</div>
          <div className="preset-colors">
            {PRESET_COLORS.map((preset) => (
              <div key={preset} className="preset-color" style={{ backgroundColor: preset }} data-id="colorPreset" title={preset} onClick={() => setHsv(rgbToHsv(hexToRgb(preset)))} />
            ))}
          </div>
        </div>
        <div className="buttons">
          <button type="button" className="cp-button stroked" data-id="colorPickerClose" onClick={onClose}>CLOSE</button>
          <button type="button" className="cp-button flat" data-id="colorPickerApply" onClick={() => onApply(hex)}>APPLY</button>
        </div>
      </div>
    </div>,
    document.body,
  );
}
