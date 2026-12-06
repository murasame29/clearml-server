import { toast } from './toast';

export type EmbedConf = {
  type: 'plot' | 'multiplot' | 'scalar' | 'multiscalar' | 'sample' | 'parcoords' | 'single';
  objects?: string[];
  objectType: 'model' | 'task';
  name?: string;
  metrics?: string[];
  variants?: string[];
  valueType?: string;
  seriesName?: (string | undefined)[];
  xaxis?: string;
  group?: boolean;
};

const randomName = () => (crypto.randomUUID ? crypto.randomUUID() : `${Date.now()}-${Math.random().toString(16).slice(2)}`);

/** Same URL layout as the official ReportCodeEmbedBaseService. */
export function encodeEmbedSrc(conf: EmbedConf): string {
  const url = new URL(`${window.location.origin}/`);
  url.pathname += 'widgets/';
  url.searchParams.set('type', conf.type);
  url.searchParams.set('objectType', conf.objectType);
  conf.seriesName?.forEach((name) => { if (name) url.searchParams.append('series', name); });
  if (conf.valueType) url.searchParams.set('value_type', conf.valueType);
  if (conf.xaxis) url.searchParams.set('xaxis', conf.xaxis);
  const lists = (['objects', 'metrics', 'variants'] as const).flatMap((key) => {
    const values = conf[key];
    return values && values.filter((value) => !!value || typeof value === 'string').length > 0
      ? [`&${values.map((value) => `${key}=${encodeURIComponent(value)}`).join('&')}`]
      : [];
  });
  return url.toString() + lists.join('');
}

/** Report embed code of one chart. */
export function embedSnippet(conf: EmbedConf): string {
  return `<iframe src="${encodeEmbedSrc(conf)}" name="${conf.name || randomName()}" width="100%" height="400"></iframe>`;
}

/** Report embed code of a group of charts. */
export function embedGroupSnippet(conf: EmbedConf): string {
  const metrics = conf.metrics ?? [];
  const variants = conf.variants ?? [];
  const objects = conf.objects ?? [];
  const series = conf.seriesName ?? [];
  const unmerged = conf.type === 'plot' && variants.length > 1 && new Set(series).size < 2;
  if (objects.length > 1 && unmerged) {
    return `<h2>${metrics[0]}</h2>\n${objects.map((object, i) => embedSnippet({ ...conf, group: false, objects: [object], seriesName: [series[i]] })).join('\n')}`;
  }
  return `<h2>${metrics[0]}</h2>\n${variants.map((variant, i) => embedSnippet({ ...conf, group: false, variants: [variant], seriesName: [series[i]] })).join('\n')}`;
}

/** Copies text to the clipboard. */
export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    const area = document.createElement('textarea');
    area.value = text;
    area.style.position = 'fixed';
    area.style.opacity = '0';
    document.body.appendChild(area);
    area.select();
    const ok = document.execCommand('copy');
    area.remove();
    return ok;
  }
}

/** Copies the embed code of charts and shows a toast. */
export async function copyEmbedCode(conf: EmbedConf): Promise<void> {
  const code = conf.group ? embedGroupSnippet(conf) : embedSnippet(conf);
  if (await copyText(code)) toast('Resource embed code copied to clipboard.You can paste it in your Reports.');
}
