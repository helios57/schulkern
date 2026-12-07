// Copies the Angular build into backend/web/dist, where the Go binary embeds it, and writes the list
// of the files the build fingerprinted (.fingerprinted, one name per line). The server marks exactly
// those as immutable (backend/internal/httpapi). The list comes from the build's own statistics
// (browser-stats.json: every output of the bundler carries a content hash, outputHashing "all"),
// not from a pattern over file names.
import { cpSync, existsSync, mkdirSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..', '..');
const build = join(root, 'frontend', 'dist', 'schulkern');
const from = join(build, 'browser');
const to = join(root, 'backend', 'web', 'dist');
const LIST = '.fingerprinted';

if (!existsSync(join(from, 'index.html'))) {
  console.error(`embed: no build at ${from}`);
  process.exit(1);
}
const statsPath = join(build, 'browser-stats.json');
if (!existsSync(statsPath)) {
  console.error('embed: dist/schulkern/browser-stats.json is missing (statsJson in angular.json)');
  process.exit(1);
}
const outputs = Object.keys(JSON.parse(readFileSync(statsPath, 'utf8')).outputs ?? {}).sort();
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

mkdirSync(to, { recursive: true });
for (const name of readdirSync(to)) {
  if (name !== '.gitkeep') rmSync(join(to, name), { recursive: true, force: true });
}
cpSync(from, to, { recursive: true });
writeFileSync(join(to, LIST), fingerprinted.join('\n') + '\n');
console.log(
  `embed: ${readdirSync(to).length - 2} entries in backend/web/dist, ${fingerprinted.length} of them fingerprinted`,
);
