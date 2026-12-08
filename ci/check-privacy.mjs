// The privacy gate (AGENTS.md §9): no confidential term (the partner school's name, people and
// places, its current software, the owner's hosts and paths) and no real personal number enters
// the repository. The list of those terms is itself confidential, so it lives outside the
// repository: in the environment variable SCHULKERN_PRIVACY_DENYLIST (CI: the secret of that name),
// else in ~/.config/schulkern/making-of-denylist.txt (the developer machine).
//
//   node ci/check-privacy.mjs                 tracked files, commit messages, unpushed authors
//   node ci/check-privacy.mjs --staged        the staged diff only (ci/hooks/pre-commit); a file is
//                                             judged as text, binary and UTF-16 content with its NULs
//                                             removed (a latin1 view), so those do not escape
//   node ci/check-privacy.mjs --patch <file>  a unified diff or `git log -p` output ("-": stdin)
//   node ci/check-privacy.mjs --message <f>   a commit message file ("-": stdin; ci/hooks/commit-msg)
//   node ci/check-privacy.mjs --tree <dir>    every file under <dir> (ci/selftest.sh, no git)
//   --counts                                  hits per file instead of one line per hit
//
// The denylist: one regular expression per line, case-insensitive; "#" starts a comment line;
// "drop: <regex>" counts as a pattern too (ci/making-of.mjs drops whole transcript entries on it).
// "allow: <regex>" exempts what it matches everywhere (a hit inside an allowed match is no hit);
// "allow-author: <regex>" does so only on the author and committer lines of commits (the owner's
// own address). Allow lines are confidential too, so they belong in the same list.
// "transcript: <regex>" is a pattern for ci/making-of.mjs only: a broad shape (any domain, any
// e-mail address, any long token) that redacts transcripts well but hits public code everywhere.
// Entries are numbered in list order, comments left out, every kind of entry counted.
//
// Known gap: compressed or container files (zip, gz, docx, xlsx, png metadata, ...) are read as bytes
// only, so a term inside their compressed stream is not found. Nothing of that kind is tracked
// today; a document in such a format belongs in the repository only as its plain source.
//
// Logs are public: a hit names the file, the line and the pattern's number in the list, never the
// matched text and never the pattern. A path that hits is named by its position, not its text.
//
// Without a denylist it prints "privacy: not checked (no denylist)" and judges only the number
// shapes below; with CI=true it fails instead, so CI can never pass unchecked.
import { execFileSync } from 'node:child_process';
import { existsSync, lstatSync, readdirSync, readFileSync, readlinkSync } from 'node:fs';
import { homedir } from 'node:os';
import { join } from 'node:path';

const args = process.argv.slice(2);
const opt = (name) => {
  const i = args.indexOf(name);
  return i < 0 ? undefined : (args[i + 1] ?? '');
};
const counts = args.includes('--counts');

// --- the denylist ---------------------------------------------------------------------------------

function denylistText() {
  const env = process.env.SCHULKERN_PRIVACY_DENYLIST;
  if (env && env.trim()) return env;
  const file = join(homedir(), '.config', 'schulkern', 'making-of-denylist.txt');
  if (existsSync(file)) return readFileSync(file, 'utf8');
  return undefined;
}

function parse(text) {
  const deny = [];
  const allow = [];
  const allowAuthor = [];
  let n = 0;
  let broken = 0;
  for (const raw of text.split(/\r?\n/)) {
    const line = raw.trim();
    if (!line || line.startsWith('#')) continue;
    let list = deny;
    let src = line;
    n++;
    if (line.startsWith('transcript:')) continue;
    if (line.startsWith('allow-author:')) [list, src] = [allowAuthor, line.slice(13).trim()];
    else if (line.startsWith('allow:')) [list, src] = [allow, line.slice(6).trim()];
    else if (line.startsWith('drop:')) src = line.slice(5).trim();
    try {
      // NFC: a decomposed letter (u + combining diaeresis) must meet the same pattern as the
      // precomposed one; judgeLine normalizes the text the same way.
      list.push({ n, re: new RegExp(src.normalize('NFC'), 'giu') });
    } catch {
      console.log(`privacy: the denylist's entry #${n} is not a valid regular expression`);
      broken++;
    }
  }
  return { deny, allow, allowAuthor, broken };
}

const text = denylistText();
let list = { deny: [], allow: [], allowAuthor: [], broken: 0 };
if (text === undefined) {
  if (process.env.CI === 'true') {
    console.log('privacy: FAIL: no denylist (set the secret SCHULKERN_PRIVACY_DENYLIST); CI never passes unchecked');
    process.exit(1);
  }
  console.log('privacy: not checked (no denylist); only the number shapes are judged');
} else {
  list = parse(text);
  if (list.deny.length === 0) {
    console.log('privacy: FAIL: the denylist holds no pattern');
    process.exit(1);
  }
  if (list.broken) process.exit(1);
}

// --- number shapes gitleaks does not know -----------------------------------------------------------

// Published example numbers, the only ones the repository may hold.
const EXAMPLE_IBANS = new Set([
  'CH4431999123000889012', // SIX, QR-bill implementation guidelines: the example QR-IBAN
  'CH5800791123000889012', // SIX, QR-bill implementation guidelines: the example IBAN
  'CH9300762011623852957', // the common Swiss example IBAN
  'CH5604835012345678009', // SIX, IBAN documentation example
  'DE89370400440532013000', // the common German example IBAN
]);
const EXAMPLE_AHV = new Set(['7561234567897']); // the example of the Central Compensation Office

const IBAN_COUNTRIES = new Set(
  'AD AT BE BG CH CY CZ DE DK EE ES FI FR GB GR HR HU IE IS IT LI LT LU LV MC MT NL NO PL PT RO SE SI SK SM'.split(' '),
);
const ibanValid = (iban) => {
  if (iban.length < 15 || iban.length > 34 || !IBAN_COUNTRIES.has(iban.slice(0, 2))) return false;
  const moved = iban.slice(4) + iban.slice(0, 4);
  let rest = 0;
  for (const ch of moved) {
    const v = ch >= 'A' ? ch.charCodeAt(0) - 55 : Number(ch);
    rest = Number(`${rest}${v}`) % 97;
  }
  return rest === 1;
};
// EAN-13 check digit, as the AHV number (756.xxxx.xxxx.xc) carries it: a number with a wrong check
// digit is no one's.
const ahvValid = (digits) => {
  let sum = 0;
  for (let i = 0; i < 12; i++) sum += Number(digits[i]) * (i % 2 ? 3 : 1);
  return (10 - (sum % 10)) % 10 === Number(digits[12]);
};

const SHAPES = [
  {
    name: 'an IBAN that is no published example',
    re: /\b[A-Z]{2}\d{2}(?: ?[A-Z0-9]{4}){2,7}(?: ?[A-Z0-9]{1,3})?\b/g,
    bad: (m) => {
      const iban = m.replace(/ /g, '');
      return ibanValid(iban) && !EXAMPLE_IBANS.has(iban);
    },
  },
  {
    name: 'an AHV number (756.xxxx.xxxx.xx) that is no published example',
    re: /(?<![\d.])756[. ]?\d{4}[. ]?\d{4}[. ]?\d{2}(?![\d.])/g,
    bad: (m) => {
      const digits = m.replace(/\D/g, '');
      return ahvValid(digits) && !EXAMPLE_AHV.has(digits);
    },
  },
  {
    // A Swiss subscriber number never starts with 0 after the two-digit area code, so
    // "+41 44 012 34 56" is the example range of the repository (unassigned, cannot reach anyone).
    name: 'a Swiss phone number outside the example range (subscriber number starting with 0)',
    // International form with or without spaces; the national form only as written for people
    // ("044 012 34 56"), since a bare run of ten digits is mostly not a phone number.
    re: /(?<![\w.+])(?:(?:\+41|0041) ?(?:\(0\) ?)?[1-9]\d ?\d{3} ?\d{2} ?\d{2}|0[1-9]\d[ /]\d{3} \d{2} \d{2})(?![\w.])/g,
    bad: (m) => {
      const digits = m
        .replace(/\(0\)/, '')
        .replace(/\D/g, '')
        .replace(/^(?:0041|41|0)/, '');
      return digits.length === 9 && digits[2] !== '0';
    },
  },
];

// --- judging -----------------------------------------------------------------------------------------

const hits = [];
const inside = (allowList, line, start, end) =>
  allowList.some(({ re }) => {
    re.lastIndex = 0;
    for (const a of line.matchAll(re)) {
      if (a.index <= start && a.index + a[0].length >= end) return true;
      if (a[0].length === 0) break;
    }
    return false;
  });

// judge <where> <line> [author]: every pattern and shape against one line.
// A line longer than WINDOW (a minified bundle, the printable runs of a binary) is judged in
// overlapping windows, so nothing past the first 20,000 characters escapes; a match longer than
// OVERLAP characters that straddles a window edge is the one remaining gap.
const WINDOW = 20000;
const OVERLAP = 2000;
// wide: set while a buffer is judged as latin1 (one char per byte), where a line that holds NULs
// may be UTF-16 text; judgeLine then decodes its bytes as UTF-16 of either byte order and parity.
let wide = false;
function judgeLine(where, line, author = false) {
  const start = hits.length;
  judgeNfc(where, line, author);
  // UTF-16 text and binaries interleave NULs with the letters: judge the line without them too.
  if (line.includes('\0')) judgeNfc(where, line.replace(/\0/g, ''), author);
  if (wide && line.includes('\0')) {
    const bytes = Buffer.from(line, 'latin1');
    for (let skip = 0; skip < 2; skip++) {
      const part = bytes.subarray(skip, bytes.length - ((bytes.length - skip) % 2));
      judgeNfc(where, new TextDecoder('utf-16le').decode(part), author);
      judgeNfc(where, new TextDecoder('utf-16le').decode(Buffer.from(part).swap16()), author);
    }
  }
  dedupe(start);
}

function judgeNfc(where, line, author) {
  judgeLong(where, line, author);
  const nfc = line.normalize('NFC');
  if (nfc !== line) judgeLong(where, nfc, author);
  // Characters that are invisible (a soft hyphen, a zero-width space or joiner) are dropped and
  // every Unicode space becomes a plain one: a term split by them reads the same to a person.
  const plain = nfc.replace(/\p{Default_Ignorable_Code_Point}/gu, '').replace(/\p{Zs}/gu, ' ');
  if (plain !== nfc) judgeLong(where, plain, author);
}

// A term wrapped over two lines: the pair joined by a space is judged against the patterns, and a
// hit counts only when neither line showed it alone (so one term is one hit).
let joining = false;
function judgePair(whereA, textA, whereB, textB, contextA = false, contextB = false) {
  if (textA.length > 2000 || textB.length > 2000) return;
  const a = textA.trimEnd();
  const b = textB.trimStart();
  if (!a || !b) return;
  // A context line is not under judgement itself: what it holds alone is not a hit of the pair.
  const alone = new Set();
  for (const [where, text, isContext] of [
    [whereA, textA, contextA],
    [whereB, textB, contextB],
  ]) {
    if (!isContext) continue;
    const before = hits.length;
    judgeLine(where, text);
    for (const h of hits.splice(before)) alone.add(h.what);
  }
  const start = hits.length;
  joining = true;
  judgeLine(whereA, `${a} ${b}`);
  joining = false;
  for (const h of hits.slice(start)) if (alone.has(h.what)) hits.splice(hits.indexOf(h), 1);
  const same = (x, y) => (x.id ?? x.file) === (y.id ?? y.file);
  const fresh = hits
    .splice(start)
    .filter(
      (h) =>
        !hits.some(
          (o) =>
            o.what === h.what &&
            same(o.where, whereA) &&
            (o.where.line === whereA.line || o.where.line === whereB.line),
        ),
    );
  hits.push(...fresh);
}

// One hit per pattern or shape and line, however many windows or views it showed up in.
function dedupe(start) {
  const seen = new Set();
  const fresh = hits.splice(start).filter((h) => !seen.has(h.what) && seen.add(h.what));
  hits.push(...fresh);
}

function judgeLong(where, line, author) {
  if (line.length <= WINDOW) return judgeWindow(where, line, author);
  for (let at = 0; ; at += WINDOW - OVERLAP) {
    judgeWindow(where, line.slice(at, at + WINDOW), author);
    if (at + WINDOW >= line.length) break;
  }
}

function judgeWindow(where, line, author) {
  const allowList = author ? [...list.allow, ...list.allowAuthor] : list.allow;
  for (const { n, re } of list.deny) {
    re.lastIndex = 0;
    for (const m of line.matchAll(re)) {
      if (m[0].length === 0) break;
      if (!inside(allowList, line, m.index, m.index + m[0].length)) {
        hits.push({ where, what: `denylist pattern #${n}` });
        break;
      }
    }
  }
  if (joining) return; // a joined pair of lines is judged against the patterns only
  for (const { name, re, bad } of SHAPES) {
    re.lastIndex = 0;
    for (const m of line.matchAll(re)) {
      if (bad(m[0]) && !inside(allowList, line, m.index, m.index + m[0].length)) {
        hits.push({ where, what: name });
        break;
      }
    }
  }
}

function judgeText(file, content) {
  const lines = content.split(/\r?\n/);
  lines.forEach((line, i) => judgeLine({ file, line: i + 1 }, line));
  for (let i = 0; i + 1 < lines.length; i++)
    judgePair({ file, line: i + 1 }, lines[i], { file, line: i + 2 }, lines[i + 1]);
}

const isText = (buf) => !buf.subarray(0, 8000).includes(0);
// Bytes are decoded twice, as UTF-8 and as latin1 (a Windows-1252 file keeps its umlauts in the
// second view), and each view also without NULs (UTF-16); a hit found in both counts once.
// The views of some bytes: UTF-8, Windows-1252 (its 0x80-0x9F are typographic characters, an
// apostrophe among them) and, when the bytes hold NULs or start with a byte order mark, latin1 with
// the UTF-16 decoding of every line (judgeLine, `wide`).
function windows1252(buf) {
  try {
    return new TextDecoder('windows-1252').decode(buf);
  } catch {
    return buf.toString('latin1');
  }
}
function views(buf) {
  const utf8 = buf.toString('utf8');
  let cp1252 = buf.toString('latin1');
  try {
    cp1252 = new TextDecoder('windows-1252').decode(buf);
  } catch {
    // an old Node without the encoding: latin1 is the nearest view
  }
  const out = [[utf8, false]];
  if (cp1252 !== utf8) out.push([cp1252, false]);
  const bom = buf.length > 1 && ((buf[0] === 0xff && buf[1] === 0xfe) || (buf[0] === 0xfe && buf[1] === 0xff));
  if (bom || buf.includes(0)) out.push([buf.toString('latin1'), true]);
  return out;
}
function judgeBuffer(file, buf) {
  for (const [view, isWide] of views(buf)) {
    wide = isWide;
    judgeText(file, view);
  }
  wide = false;
}
// The paths of a patch are decided per position over all views: a path that hits in one view (its
// UTF-8 reading) is a hit path in every view, and the hits of its content, found in a view where
// its name reads as mojibake, carry the position instead of the name.
let patchPathHits = new Set();
function judgePatchBuffer(buf) {
  const start = hits.length;
  patchPathHits = new Set();
  for (const [view, isWide] of views(buf)) {
    wide = isWide;
    judgePatch(view);
  }
  wide = false;
  for (const h of hits.slice(start)) {
    const n = h.where.id?.startsWith('patch ') ? Number(h.where.id.slice(6)) : 0;
    if (n && patchPathHits.has(n)) h.where.file = `(a path in the patch #${n})`;
  }
}

// A path that hits is named by its number, so the log never shows its text.
function judgePath(path, index, label, bytes = Buffer.from(path, 'utf8')) {
  const before = hits.length;
  const where = { file: `(${label} #${index})`, line: 0 };
  judgeLine(where, path);
  // The name read as Windows-1252, as the patch views do (a name in that encoding, or a UTF-8 one
  // read that way): the same label, so nothing of the name is printed.
  const view = windows1252(bytes);
  if (view !== path) judgeLine(where, view);
  dedupe(before);
  for (const h of hits.slice(before)) h.what += ' in the path';
  return hits.length > before;
}

// A failing git call prints a fixed message: the error of execFileSync can carry the output of git
// (a diff with the very text this check keeps out of logs).
const git = (...a) => gitRun(undefined, 'utf8', a);
// gitOr(fallback, …): with a fallback other than undefined, a failing call returns it (a probe).
const gitOr = (fallback, ...a) => gitRun(fallback, 'utf8', a);
// gitBuffer(…): the raw bytes of the output (a diff of files in any encoding).
const gitBuffer = (...a) => gitRun(undefined, 'buffer', a);
const gitRun = (fallback, encoding, a) => {
  try {
    return execFileSync('git', a, { encoding, maxBuffer: 1 << 30, stdio: ['ignore', 'pipe', 'ignore'] });
  } catch {
    if (fallback !== undefined) return fallback;
    console.log('privacy: FAIL: a git call failed (the output of git is never printed)');
    process.exit(1);
  }
};

// The arguments of the staged diff live in one file that the pre-commit hook reads too (its Docker
// fallback has no Node on the host): the same diff, whoever runs it. --no-renames: a rename is a
// delete plus an add; --text: a binary file's bytes are judged as lines; --no-textconv and
// --no-ext-diff: the diff is of the stored bytes; core.quotepath=false: paths stay readable.
const stagedArgs = () =>
  readFileSync(join(import.meta.dirname, 'staged-diff.args'), 'utf8')
    .split(/\r?\n/)
    .filter(Boolean);

// A unified diff: only added lines count (everything ever in the history was added once). Lines
// outside a file diff (commit headers and messages in `git log -p`) are judged as commit text.
function judgePatch(patch) {
  let file = '(commit text)';
  let lineNo = 0;
  let commit = '';
  let inDiff = false;
  let paths = 0;
  let pathHit = false;
  // The header of a file diff is judged when it is complete: a deleted file is not judged (taking
  // a bad path out must never be blocked), anything else is judged by both paths in the header.
  let header = null;
  let deleted = false;
  // `---` and `+++` are file headers only between `diff --git` and the first hunk: later, a file
  // line that starts with `++` shows up as `+++ …` and is an added line like any other.
  let inHeader = false;
  let prev = null; // the previous added line of this hunk, for a term wrapped over two lines
  const flush = () => {
    if (header === null) return;
    if (deleted) {
      pathHit = false;
      file = '(file in the patch)';
    } else {
      pathHit = judgePath(header, ++paths, 'a path in the patch');
      if (pathHit) patchPathHits.add(paths);
      file = pathHit ? `(a path in the patch #${paths})` : '(file in the patch)';
    }
    header = null;
  };
  for (const line of patch.split(/\r?\n/)) {
    if (header !== null && /^(\+\+\+ |@@ |Binary files |GIT binary patch|diff --git |commit )/.test(line)) flush();
    const c = /^commit ([0-9a-f]{7,40})/.exec(line);
    if (c) {
      commit = c[1].slice(0, 12);
      inDiff = false;
      inHeader = false;
      file = `(commit ${commit})`;
      lineNo = 0;
      continue;
    }
    if (line.startsWith('diff --git ')) {
      inDiff = true;
      // The header names every file, also one without a `+++` line (a pure rename, a new empty
      // file, a binary). Both paths sit in it, so it is judged as one string.
      header = line.slice(11);
      deleted = false;
      inHeader = true;
      continue;
    }
    if (header !== null && line.startsWith('deleted file mode')) deleted = true;
    if (inHeader && line.startsWith('+++ ')) {
      // git ends a path with a space by a tab and quotes one with special characters.
      const p = line
        .slice(4)
        .replace(/\t$/, '')
        .replace(/^"(.*)"$/, '$1')
        .replace(/^b\//, '');
      file = pathHit ? `(a path in the patch #${paths})` : p;
      continue;
    }
    if (inHeader && line.startsWith('--- ')) continue;
    const h = /^@@ -\d+(?:,\d+)? \+(\d+)/.exec(line);
    if (inDiff && (h || /^(Binary files |GIT binary patch)/.test(line))) inHeader = false;
    if (inDiff && h) {
      lineNo = Number(h[1]);
      prev = null;
      continue;
    }
    if (inDiff) {
      if (line.startsWith('+')) {
        const where = { file, line: lineNo, id: `patch ${paths}` };
        judgeLine(where, line.slice(1));
        if (prev && prev.where.line === lineNo - 1 && prev.where.id === where.id)
          judgePair(prev.where, prev.text, where, line.slice(1), prev.context, false);
        prev = { where, text: line.slice(1) };
      } else if (line.startsWith(' ')) {
        // A context line (-U1): the term may start in it and go on in the added line after it,
        // or start in the added line before it.
        const where = { file, line: lineNo, id: `patch ${paths}` };
        if (prev && prev.where.line === lineNo - 1)
          judgePair(prev.where, prev.text, where, line.slice(1), prev.context, true);
        prev = { where, text: line.slice(1), context: true };
      } else if (!line.startsWith('-')) prev = null;
      if (line.startsWith('+') || line.startsWith(' ')) lineNo++;
      continue;
    }
    lineNo++;
    const author = /^(Author|Commit):/.test(line);
    judgeLine({ file, line: lineNo }, line, author);
  }
  flush();
}

// Names are Buffers: a file name in another encoding than UTF-8 is a name all the same.
function walk(dir, out = []) {
  for (const name of readdirSync(dir, { encoding: 'buffer' })) {
    const label = name.toString('utf8');
    if (label === 'node_modules' || label === '.git') continue;
    const p = Buffer.concat([dir, Buffer.from('/'), name]);
    if (lstatSync(p).isDirectory()) walk(p, out);
    else out.push(p);
  }
  return out;
}

let scope;
if (args.includes('--staged')) {
  judgePatchBuffer(gitBuffer(...stagedArgs()));
  scope = 'the staged diff';
} else if (opt('--patch') !== undefined) {
  const f = opt('--patch');
  judgePatchBuffer(readFileSync(f === '-' ? 0 : f));
  scope = 'the patch';
} else if (opt('--message') !== undefined) {
  const f = opt('--message');
  judgeBuffer('(commit message)', readFileSync(f === '-' ? 0 : f));
  scope = 'the commit message';
} else if (opt('--tree') !== undefined) {
  const root = Buffer.from(opt('--tree').replace(/[/\\]+$/, ''));
  const files = walk(root);
  files.forEach((p, i) => {
    const relBytes = p.subarray(root.length + 1);
    const rel = relBytes.toString('utf8');
    const pathHit = judgePath(rel, i + 1, 'file', relBytes);
    const label = pathHit ? `(file #${i + 1})` : rel;
    if (lstatSync(p).isSymbolicLink()) judgeText(label, readlinkSync(p));
    else judgeBuffer(label, readFileSync(p));
  });
  scope = `${files.length} files`;
} else {
  const files = gitBuffer('ls-files', '-z')
    .toString('latin1')
    .split('\0')
    .filter(Boolean)
    .map((name) => Buffer.from(name, 'latin1'));
  let judged = 0;
  files.forEach((p, i) => {
    const pathHit = judgePath(p.toString('utf8'), i + 1, 'git ls-files entry', p);
    let st;
    try {
      st = lstatSync(p);
    } catch {
      return; // listed, but gone from the working tree
    }
    if (st.isDirectory()) return;
    judged++;
    const label = pathHit ? `(git ls-files entry #${i + 1})` : p.toString('utf8');
    // A link is judged by its target (also a dangling one), never followed.
    if (st.isSymbolicLink()) judgeText(label, readlinkSync(p));
    else judgeBuffer(label, readFileSync(p));
  });
  // Every commit message on the branch: the history is public once pushed.
  const log = git('log', '--format=%x00%H%n%B');
  let messages = 0;
  for (const entry of log.split('\0').filter(Boolean)) {
    const [sha, ...body] = entry.split('\n');
    messages++;
    judgeText(`(message of ${sha.slice(0, 12)})`, body.join('\n'));
  }
  // The author and committer lines of the commits not yet on origin/main.
  let authors = 'no origin/main, authors not judged';
  const hasBase = gitOr(null, 'rev-parse', '--verify', '--quiet', 'origin/main') !== null;
  if (hasBase) {
    const own = git('log', '--format=%H%x09%an <%ae>%x09%cn <%ce>', 'origin/main..HEAD').split('\n').filter(Boolean);
    for (const row of own) {
      const [sha, author, committer] = row.split('\t');
      judgeLine({ file: `(author of ${sha.slice(0, 12)})`, line: 0 }, author, true);
      judgeLine({ file: `(committer of ${sha.slice(0, 12)})`, line: 0 }, committer, true);
    }
    authors = `${own.length} unpushed commits' authors and changes`;
    // What the unpushed commits added, one by one: a term added and removed again stays in the
    // history that a push publishes.
    judgePatchBuffer(
      gitBuffer(
        '-c',
        'core.quotepath=false',
        'log',
        '-p',
        '--no-renames',
        '--text',
        '--no-textconv',
        '--no-ext-diff',
        '--diff-merges=first-parent',
        '-U1',
        '--format=',
        'origin/main..HEAD',
      ),
    );
  }
  scope = `${judged} files, ${messages} commit messages, ${authors}`;
}

{
  // A hit that two views of the same bytes both found counts once.
  const seen = new Set();
  const fresh = hits.splice(0).filter((h) => {
    const key = `${h.where.id ?? h.where.file}\0${h.where.line}\0${h.what}`;
    return !seen.has(key) && seen.add(key);
  });
  hits.push(...fresh);
}

if (counts) {
  const per = new Map();
  for (const { where } of hits) per.set(where.file, (per.get(where.file) ?? 0) + 1);
  for (const [file, n] of [...per].sort((a, b) => b[1] - a[1])) console.log(`privacy: ${n}\t${file}`);
  const by = new Map();
  for (const { what } of hits) by.set(what, (by.get(what) ?? 0) + 1);
  for (const [what, n] of [...by].sort((a, b) => b[1] - a[1])) console.log(`privacy: ${n}\t${what}`);
} else {
  for (const { where, what } of hits) console.log(`privacy: ${where.file}:${where.line}: ${what}`);
}
const checked =
  text === undefined
    ? 'number shapes only'
    : `${list.deny.length} patterns, ${list.allow.length + list.allowAuthor.length} allowances`;
if (hits.length) {
  console.log(`privacy: FAIL: ${hits.length} hits in ${scope} (${checked}); the matched text is never printed`);
  process.exit(1);
}
console.log(`privacy: ok: ${scope} (${checked})`);
