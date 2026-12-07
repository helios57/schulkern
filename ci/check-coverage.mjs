// Coverage gate (REQ-TECH-QA-002): >= 90 % of the statements of internal/core/..., internal/domain/...,
// internal/qr (the ported QR encoder, AGENTS.md §4), internal/qrbill and internal/iso20022, generated
// code excluded. Reads a Go cover profile.
import { readFileSync } from 'node:fs';

const THRESHOLD = 90;
const SCOPES = ['internal/core/', 'internal/domain/', 'internal/qr/', 'internal/qrbill/', 'internal/iso20022/'];
const MODULE = 'github.com/helios57/schulkern/backend/';

const profile = process.argv[2];
if (!profile) {
  console.error('usage: node ci/check-coverage.mjs <coverprofile>');
  process.exit(2);
}

// A block may appear once per test binary; it is covered if any of them ran it.
const blocks = new Map();
for (const line of readFileSync(profile, 'utf8').split('\n')) {
  const m = line.match(/^(\S+):(\S+) (\d+) (\d+)$/);
  if (!m) continue;
  const key = `${m[1]}:${m[2]}`;
  const entry = blocks.get(key) ?? { file: m[1].replace(MODULE, ''), statements: Number(m[3]), hit: false };
  entry.hit ||= Number(m[4]) > 0;
  blocks.set(key, entry);
}
if (blocks.size === 0) {
  console.error('coverage: not measured: the profile is empty');
  process.exit(2);
}

const sum = (filter) => {
  let total = 0;
  let covered = 0;
  for (const b of blocks.values()) {
    if (!filter(b.file) || b.file.startsWith('internal/gen/')) continue;
    total += b.statements;
    if (b.hit) covered += b.statements;
  }
  return { total, covered, percent: total ? (100 * covered) / total : null };
};

let failed = false;
let gated = 0;
for (const scope of SCOPES) {
  const s = sum((f) => f.startsWith(scope));
  if (s.percent === null) continue;
  gated++;
  const ok = s.percent >= THRESHOLD;
  failed ||= !ok;
  console.log(
    `coverage: ${scope}... ${s.percent.toFixed(1)} % of ${s.total} statements${ok ? '' : `  (below ${THRESHOLD} %)`}`,
  );
}
const all = sum(() => true);
console.log(
  `coverage: all packages ${all.percent.toFixed(1)} % of ${all.total} statements (information); ` +
    (gated
      ? `${gated} gated package trees`
      : `no package under ${SCOPES.join(', ')} exists yet, so the ${THRESHOLD} % gate has nothing to judge`),
);
process.exit(failed ? 1 : 0);
