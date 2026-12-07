// Writes .gz (level 9) and .br (quality 11) next to each compressible build file for nginx gzip_static/brotli_static.
// Usage: node scripts/precompress.mjs [distDir]
import { readFileSync, readdirSync, statSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { brotliCompressSync, constants, gzipSync } from 'node:zlib';

const dist = path.resolve(process.argv[2] ?? 'dist');
const compressible = /\.(?:js|mjs|css|html|svg|json|txt|xml|wasm|ttf|otf|eot|ico)$/;

const walk = (dir) =>
  readdirSync(dir).flatMap((name) => {
    const full = path.join(dir, name);
    return statSync(full).isDirectory() ? walk(full) : [full];
  });

let count = 0;
for (const file of walk(dist).filter((f) => compressible.test(f))) {
  const data = readFileSync(file);
  if (data.length < 512) continue;
  const gz = gzipSync(data, { level: 9 });
  const br = brotliCompressSync(data, { params: { [constants.BROTLI_PARAM_QUALITY]: 11, [constants.BROTLI_PARAM_SIZE_HINT]: data.length } });
  // Skip files that barely shrink; nginx then serves the original.
  if (gz.length < data.length * 0.9) writeFileSync(`${file}.gz`, gz);
  if (br.length < data.length * 0.9) writeFileSync(`${file}.br`, br);
  count += 1;
}
console.log(`precompressed ${count} files in ${dist}`);
