// The migrations of a release are the files of the working copy, each once and in order: node ci/check-packed-migrations.mjs <directory>
// reads all.sql.gz and list.sql.txt, which backend/migrations/pack.sh wrote there, the way the server does (backend/internal/migrate).
// A migration the pack leaves out would reach a school unnoticed: the database would only look older than it is.
import { createHash } from 'node:crypto';
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { gunzipSync } from 'node:zlib';

const source = join(import.meta.dirname, '..', 'backend', 'migrations');
const files = readdirSync(source)
  .filter((name) => name.endsWith('.sql'))
  .sort();
const text = gunzipSync(readFileSync(join(process.argv[2], 'all.sql.gz')));
const list = readFileSync(join(process.argv[2], 'list.sql.txt'), 'utf8').trimEnd().split('\n');
const wrong = [];
if (files.length === 0) wrong.push('not measured: no migration in the sources');
if (list.length !== files.length) wrong.push(`the list holds ${list.length} migrations, the sources ${files.length}`);
let at = 0;
for (const [i, name] of files.entries()) {
  const want = readFileSync(join(source, name));
  const sum = createHash('sha256').update(want).digest('hex');
  if (list[i] !== `${sum} ${want.length} ${name}`)
    wrong.push(`${name}: line ${i + 1} of the list is another one: ${list[i] ?? 'missing'}`);
  if (!text.subarray(at, at + want.length).equals(want)) wrong.push(`${name}: the packed text is another one`);
  at += want.length;
}
if (at !== text.length) wrong.push(`the packed text has ${text.length} bytes, the sources ${at}`);
if (wrong.length > 0) {
  console.log(`packed migrations: ${wrong.slice(0, 5).join('\npacked migrations: ')}`);
  process.exit(1);
}
console.log(`packed migrations: ok (${files.length} files, ${at} bytes)`);
