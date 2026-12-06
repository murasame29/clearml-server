// Reports build output sizes: the initial-load JS/CSS (raw, gzip, brotli) and every chunk.
// Usage: node perf/bundle-size.mjs [distDir] [outJson]
import { readFileSync, readdirSync, statSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { brotliCompressSync, constants, gzipSync } from 'node:zlib';

const dist = path.resolve(process.argv[2] ?? 'dist');
const outJson = process.argv[3];

const sizes = (file) => {
  const data = readFileSync(file);
  return {
    raw: data.length,
    gzip: gzipSync(data, { level: 9 }).length,
    brotli: brotliCompressSync(data, { params: { [constants.BROTLI_PARAM_QUALITY]: 11 } }).length,
  };
};

const walk = (dir) =>
  readdirSync(dir).flatMap((name) => {
    const full = path.join(dir, name);
    return statSync(full).isDirectory() ? walk(full) : [full];
  });

// Initial load = files that index.html references directly (script, stylesheet and modulepreload tags).
const html = readFileSync(path.join(dist, 'index.html'), 'utf8');
const initial = new Set(
  [...html.matchAll(/(?:src|href)="([^"]+\.(?:js|css))"/g)].map((m) => path.join(dist, m[1].replace(/^\//, ''))),
);

const rows = walk(dist)
  .filter((f) => /\.(js|css)$/.test(f))
  .map((f) => ({ file: path.relative(dist, f), initial: initial.has(f), ...sizes(f) }))
  .sort((a, b) => b.raw - a.raw);

const sum = (list, key) => list.reduce((n, r) => n + r[key], 0);
const kb = (n) => (n / 1024).toFixed(1);
const summary = {
  initial: { files: rows.filter((r) => r.initial).length, raw: sum(rows.filter((r) => r.initial), 'raw'), gzip: sum(rows.filter((r) => r.initial), 'gzip'), brotli: sum(rows.filter((r) => r.initial), 'brotli') },
  total: { files: rows.length, raw: sum(rows, 'raw'), gzip: sum(rows, 'gzip'), brotli: sum(rows, 'brotli') },
  chunks: rows,
};
if (outJson) writeFileSync(outJson, JSON.stringify(summary, null, 2));

console.log('| 区分 | ファイル数 | raw KiB | gzip KiB | brotli KiB |\n|---|---:|---:|---:|---:|');
for (const [name, s] of [['初期ロード (index.html 参照)', summary.initial], ['全チャンク', summary.total]]) {
  console.log(`| ${name} | ${s.files} | ${kb(s.raw)} | ${kb(s.gzip)} | ${kb(s.brotli)} |`);
}
console.log('\n| チャンク | 初期 | raw KiB | gzip KiB | brotli KiB |\n|---|:-:|---:|---:|---:|');
for (const r of rows.slice(0, 20)) console.log(`| ${r.file} | ${r.initial ? '○' : ''} | ${kb(r.raw)} | ${kb(r.gzip)} | ${kb(r.brotli)} |`);
