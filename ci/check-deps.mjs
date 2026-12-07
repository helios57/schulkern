// Dependency gate (AGENTS.md §4): the direct runtime dependencies are a subset of the allowed list.
// A new dependency needs a change of AGENTS.md §4 first (orchestrator only).
//
//   node ci/check-deps.mjs            what is declared: backend/go.mod, frontend/package.json and
//                                     frontend/angular.json (no `scripts`, no asset or style from
//                                     node_modules: those reach the browser past the bundler)
//   node ci/check-deps.mjs --bundle   what is shipped: every node_modules package that esbuild put
//                                     into the frontend build (dist/schulkern/browser-stats.json).
//                                     A package that is imported without being declared (a dev
//                                     dependency, a hoisted transitive one) fails here.
import { existsSync, readFileSync } from 'node:fs';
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

function checkBundle() {
  const path = join(root, 'frontend', 'dist', 'schulkern', 'browser-stats.json');
  if (!existsSync(path)) {
    console.error(
      'deps: not measured: frontend/dist/schulkern/browser-stats.json is missing (statsJson in angular.json)',
    );
    process.exit(2);
  }
  const stats = JSON.parse(readFileSync(path, 'utf8'));
  const packages = new Map(); // package -> one output that holds it
  for (const [output, { inputs }] of Object.entries(stats.outputs ?? {})) {
    for (const [input, { bytesInOutput }] of Object.entries(inputs ?? {})) {
      // the last node_modules segment names the package that owns the file (also when nested)
      const at = input.lastIndexOf('node_modules/');
      if (at < 0 || !bytesInOutput) continue;
      const [scope, name] = input.slice(at + 'node_modules/'.length).split('/');
      const pkg = scope.startsWith('@') ? `${scope}/${name}` : scope;
      if (!packages.has(pkg)) packages.set(pkg, output);
    }
  }
  if (packages.size === 0) {
    console.error('deps: not measured: the build stats name no node_modules input');
    process.exit(2);
  }
  for (const [pkg, output] of packages) {
    if (!WEB_ALLOWED.includes(pkg))
      problems.push(`the frontend bundle holds ${pkg} (in ${output}), which AGENTS.md §4 does not allow`);
  }
  return [...packages.keys()].sort();
}

let ok;
if (process.argv.includes('--bundle')) {
  const bundled = checkBundle();
  ok = `deps: ok (the frontend bundle holds ${bundled.length} packages, all on the allowed list: ${bundled.join(', ')})`;
} else {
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
  // Files that reach the browser without passing the bundler are not in the build statistics, so
  // the --bundle check cannot see them: `scripts` (copied and loaded as they are), and assets or
  // styles taken from node_modules. None of them is allowed.
  const angular = JSON.parse(readFileSync(join(root, 'frontend', 'angular.json'), 'utf8'));
  let targets = 0;
  for (const [project, { architect }] of Object.entries(angular.projects ?? {})) {
    for (const [target, { options, configurations }] of Object.entries(architect ?? {})) {
      const sets = [['options', options ?? {}], ...Object.entries(configurations ?? {})];
      for (const [set, values] of sets) {
        targets++;
        const where = `frontend/angular.json: ${project}.${target}.${set}`;
        if (target === 'build' && set === 'options' && !Array.isArray(values.scripts))
          problems.push(`${where}.scripts must be [] (it is missing)`);
        if ('scripts' in values && !(Array.isArray(values.scripts) && values.scripts.length === 0))
          problems.push(`${where}.scripts must be []: a script listed there bypasses the bundle check`);
        for (const key of ['assets', 'styles']) {
          for (const entry of [values[key] ?? []].flat()) {
            if (/node_modules/.test(JSON.stringify(entry)))
              problems.push(
                `${where}.${key} names a node_modules path (${JSON.stringify(entry)}): it would ship a package the bundle check cannot see`,
              );
          }
        }
      }
    }
  }
  if (targets === 0) problems.push('frontend/angular.json: not measured: no project with build targets');

  ok = `deps: ok (${direct.length} direct Go modules, ${web.length} web dependencies, all on the allowed list; angular.json: no scripts, no asset or style from node_modules)`;
}

if (problems.length) {
  for (const p of problems) console.error(`deps: ${p}`);
  process.exit(1);
}
console.log(ok);
