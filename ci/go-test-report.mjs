// Prints the events of `go test -json` the way plain `go test` would: one line per package, and
// the output of every test that failed or was skipped. The gate keeps the JSON for the step gate
// (ci/steps.mjs), which needs to know which tests ran and passed.
// A skipped test fails the report: the gates always have PostgreSQL (the one declared reason for a
// skip, internal/testfx), so a test that skips there ran nowhere and proved nothing.
// Exit codes: 0 all packages passed and no test skipped, 1 a test, a build or a package failed or
// a test skipped, 2 nothing was measured.
import { readFileSync } from 'node:fs';

const path = process.argv[2];
if (!path) {
  console.error('usage: node ci/go-test-report.mjs <go-test.json>');
  process.exit(2);
}

const output = new Map(); // "package test" -> lines
let failed = false;
let passed = 0;
let skipped = 0;
let packages = 0;
for (const line of readFileSync(path, 'utf8').split('\n')) {
  if (!line.trim()) continue;
  let event;
  try {
    event = JSON.parse(line);
  } catch {
    // not an event: the compiler or the go command wrote it
    console.log(line);
    continue;
  }
  const key = `${event.Package ?? event.ImportPath} ${event.Test ?? ''}`;
  switch (event.Action) {
    case 'output':
    case 'build-output':
      if (event.Test) {
        output.set(key, (output.get(key) ?? '') + event.Output);
      } else if (!/^(PASS|FAIL)\n$/.test(event.Output) && !/^=== /.test(event.Output)) {
        // package lines ("ok  pkg 1.2s coverage: …", "FAIL pkg", "? pkg [no test files]") and compiler errors
        process.stdout.write(event.Output);
      }
      break;
    case 'pass':
      if (event.Test) passed++;
      else packages++;
      break;
    case 'skip':
      if (event.Test) {
        skipped++;
        process.stdout.write(output.get(key) ?? `--- SKIP: ${event.Test}\n`);
        console.log(`go test: SKIPPED: ${event.Package} ${event.Test}`);
      }
      break;
    case 'fail':
    case 'build-fail':
      failed = true;
      if (event.Test) process.stdout.write(output.get(key) ?? `--- FAIL: ${event.Test}\n`);
      break;
  }
}

if (!failed && packages === 0) {
  console.error('go test: not measured: the report holds no package that passed');
  process.exit(2);
}
const ok = !failed && skipped === 0;
console.log(
  `go test: ${ok ? 'ok' : 'FAILED'} (${packages} packages and ${passed} tests and subtests passed, ${skipped} skipped` +
    `${skipped ? ': a skipped test counts as a failure' : ''})`,
);
process.exit(ok ? 0 : 1);
