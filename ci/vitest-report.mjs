// Judges the JSON report of the Vitest run (frontend/angular.json writes it to ci/.out/vitest.json).
// Vitest exits 0 when tests are skipped (it.skip, describe.skip, it.skipIf), are only announced
// (it.todo) or when a focused test (it.only) leaves the others out; each of those proves nothing,
// so each fails here. ESLint forbids the same in the sources (frontend/eslint.config.js).
// Exit codes: 0 every test ran and passed, 1 a test failed or did not run, 2 nothing was measured.
import { existsSync, readFileSync } from 'node:fs';

const path = process.argv[2];
if (!path) {
  console.error('usage: node ci/vitest-report.mjs <vitest.json>');
  process.exit(2);
}
if (!existsSync(path)) {
  console.error(`vitest: not measured: ${path} is missing (the json reporter in frontend/angular.json writes it)`);
  process.exit(2);
}
let report;
try {
  report = JSON.parse(readFileSync(path, 'utf8'));
} catch {
  console.error(`vitest: not measured: ${path} is not JSON`);
  process.exit(2);
}

const problems = [];
let passed = 0;
let files = 0;
for (const file of report.testResults ?? []) {
  files++;
  const name = String(file.name ?? '').replace(/^.*\/frontend\//, 'frontend/');
  if (file.status !== 'passed')
    problems.push(`${name}: the file ${file.status}${file.message ? `: ${file.message}` : ''}`);
  if (!(file.assertionResults ?? []).length) problems.push(`${name}: no test ran in this file`);
  for (const test of file.assertionResults ?? []) {
    if (test.status === 'passed') passed++;
    else
      problems.push(
        `${name}: "${test.fullName ?? test.title}" is ${test.status} (only a test that ran and passed counts)`,
      );
  }
}
if (files === 0 || passed + problems.length === 0) {
  console.error('vitest: not measured: the report holds no test');
  process.exit(2);
}
// The totals of the report must agree with what was counted: nothing pending, todo or failed.
for (const counter of [
  'numFailedTests',
  'numPendingTests',
  'numTodoTests',
  'numFailedTestSuites',
  'numPendingTestSuites',
]) {
  if (report[counter]) problems.push(`the report counts ${counter} = ${report[counter]}`);
}
if (!problems.length && report.numTotalTests !== passed)
  problems.push(`the report counts ${report.numTotalTests} tests, ${passed} of them passed`);
if (!problems.length && report.success !== true) problems.push('the report does not say success');

if (problems.length) {
  for (const p of problems) console.error(`vitest: ${p}`);
  console.error('vitest: FAILED');
  process.exit(1);
}
console.log(`vitest: ok (${passed} tests in ${files} files ran and passed, none skipped or todo)`);
