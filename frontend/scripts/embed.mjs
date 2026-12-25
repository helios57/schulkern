// Copies the Angular build into backend/web/dist, where the Go binary embeds it, and writes the list
// of the files the build fingerprinted (.fingerprinted, one name per line). The server marks exactly
// those as immutable (backend/internal/httpapi). The list comes from the build's own statistics
// (browser-stats.json: every output of the bundler carries a content hash, outputHashing "all"),
// not from a pattern over file names. A text file goes in only in its packed forms (.gz/<name>.gz and .br/<name>.br in one archive), which the server sends as it is (packing
// at each start took a test server, which runs under the race detector, three seconds) and unpacks for a client that does not take gzip:
// the plain form beside it was the largest part of the binary. index.html stays beside its packed form: deploy/Dockerfile looks for it.
import { cpSync, existsSync, mkdirSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, extname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';
import { brotliCompress, constants, gzipSync } from 'node:zlib';
import { storedZip } from './stored-zip.mjs';
import { writeLists } from './starts.mjs';

const root = join(dirname(fileURLToPath(import.meta.url)), '..', '..');
const build = join(root, 'frontend', 'dist', 'schulkern');
const from = join(build, 'browser');
const to = join(root, 'backend', 'web', 'dist');
const LIST = '.fingerprinted';
const PACKED = '.gz';
const BROTLI = '.br';
const ARCHIVE = '.packed.zip';
/** The text files, as the server knows them (compressible in backend/internal/httpapi/compress.go). */
const TEXT = new Set(['.html', '.js', '.css', '.svg', '.json', '.txt', '.webmanifest']);

if (!existsSync(join(from, 'index.html'))) {
  console.error(`embed: no build at ${from}`);
  process.exit(1);
}
const statsPath = join(build, 'browser-stats.json');
if (!existsSync(statsPath)) {
  console.error('embed: dist/schulkern/browser-stats.json is missing (statsJson in angular.json)');
  process.exit(1);
}
const built = JSON.parse(readFileSync(statsPath, 'utf8')).outputs ?? {};
const outputs = Object.keys(built).sort();
const fingerprinted = outputs.filter((name) => !name.endsWith('.map') && existsSync(join(from, name)));
// A name without a hash would be cached for a year and never updated.
const unhashed = fingerprinted.filter((name) => !/-[A-Za-z0-9_-]{8}\.[a-z0-9]+$/.test(name));
if (fingerprinted.length === 0 || unhashed.length > 0) {
  console.error(
    fingerprinted.length === 0
      ? 'embed: the build statistics name no output file'
      : `embed: outputs without a content hash (outputHashing must be "all"): ${unhashed.join(', ')}`,
  );
  process.exit(1);
}

// Into the build itself, so the bundle gate measures the boot script as it is shipped.
writeFileSync(join(from, 'boot.js'), writeLists(from, built));

mkdirSync(to, { recursive: true });
for (const name of readdirSync(to)) {
  if (name !== '.gitkeep') rmSync(join(to, name), { recursive: true, force: true });
}
cpSync(from, to, { recursive: true });
writeFileSync(join(to, LIST), fingerprinted.join('\n') + '\n');
// The packed forms go into one archive, not into a file each: the linker sorts what a Go binary holds by size, so a thousand files stood among the
// strings of the program, and every string the server read brought its neighbours into its memory (5 MB of an idle server, issue 495).
const forms = new Map();
/** One packed form of a file: .gz/<name>.gz. */
const pack = (dir, name, packed) => forms.set(`${dir}/${name.replaceAll('\\', '/')}${dir}`, packed);
const brotli = [];
for (const name of readdirSync(from, { recursive: true })) {
  if (!TEXT.has(extname(name))) continue;
  const raw = readFileSync(join(from, name));
  const packed = gzipSync(raw, { level: 9 });
  if (packed.length >= raw.length) continue;
  pack(PACKED, name, packed);
  // The browsers take Brotli over https, which is about a tenth smaller; the server cannot make it itself.
  const params = { [constants.BROTLI_PARAM_SIZE_HINT]: raw.length };
  brotli.push(
    promisify(brotliCompress)(raw, { params }).then((br) => br.length < packed.length && pack(BROTLI, name, br)),
  );
  if (name !== 'index.html') rmSync(join(to, name));
}
await Promise.all(brotli);
writeFileSync(join(to, ARCHIVE), storedZip(forms));
console.log(
  `embed: ${readdirSync(from, { recursive: true, withFileTypes: true }).filter((entry) => entry.isFile()).length} files in backend/web/dist, ${fingerprinted.length} of them fingerprinted`,
);
