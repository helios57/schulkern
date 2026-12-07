// Dependency gate (AGENTS.md §4): the direct runtime dependencies are exactly a subset of the
// allowed list. A new dependency needs a change of AGENTS.md §4 first (orchestrator only).
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');

const GO_ALLOWED = [
  'github.com/helios57/NgGoRPC/wsgrpc/v2',
  'google.golang.org/grpc',
  'google.golang.org/protobuf',
  'github.com/jackc/pgx/v5',
  'golang.org/x/crypto',
  'golang.org/x/oauth2',
  'github.com/go-webauthn/webauthn',
];
const WEB_ALLOWED = [
  '@angular/core',
  '@angular/common',
  '@angular/compiler',
  '@angular/platform-browser',
  '@angular/router',
  '@angular/forms',
  'nggorpc',
  'rxjs',
  'tslib',
  '@bufbuild/protobuf',
];

const problems = [];

const goMod = readFileSync(join(root, 'backend', 'go.mod'), 'utf8');
const direct = [];
let inBlock = false;
for (const raw of goMod.split('\n')) {
  const line = raw.trim();
  if (line.startsWith('require (')) inBlock = true;
  else if (line === ')') inBlock = false;
  else {
    const single = line.match(/^require (\S+) \S+(.*)$/);
    const entry = single ?? (inBlock ? line.match(/^(\S+) \S+(.*)$/) : null);
    if (entry && !entry[2].includes('// indirect')) direct.push(entry[1]);
  }
}
for (const mod of direct) {
  if (!GO_ALLOWED.includes(mod)) problems.push(`backend/go.mod requires ${mod}, which AGENTS.md §4 does not allow`);
}
if (/^\s*replace\s/m.test(goMod)) problems.push('backend/go.mod holds a replace directive');

const pkg = JSON.parse(readFileSync(join(root, 'frontend', 'package.json'), 'utf8'));
const web = Object.keys(pkg.dependencies ?? {});
for (const name of web) {
  if (!WEB_ALLOWED.includes(name))
    problems.push(`frontend/package.json depends on ${name}, which AGENTS.md §4 does not allow`);
}
for (const [name, version] of Object.entries({ ...pkg.dependencies, ...pkg.devDependencies })) {
  if (!/^\d+\.\d+\.\d+$/.test(version))
    problems.push(`frontend/package.json: ${name} is not pinned to an exact version (${version})`);
}

if (problems.length) {
  for (const p of problems) console.error(`deps: ${p}`);
  process.exit(1);
}
console.log(`deps: ok (${direct.length} direct Go modules, ${web.length} web dependencies, all on the allowed list)`);
