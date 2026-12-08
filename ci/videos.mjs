// Journey videos (PLAN V1): turns the recordings of the Playwright project `video` into one video
// per journey and locale, with WebVTT subtitles.
//
//   node ci/videos.mjs <locale>
//
// Reads e2e/video-results/<locale>/**/recording.json (written by e2e/fixtures/video.ts) and the page
// videos they name; writes videos/<locale>/UJ-xx-<slug>.webm and .vtt (<slug> is the journey's doc
// file name, docs/user-journeys/UJ-xx-<slug>.md). Needs ffmpeg and ffprobe with libvpx (ci/videos.sh
// runs it in ci/videos.Dockerfile).
//
// A test opens several pages (a second person, a second device); each page has its own video. The
// test's clip follows the focus the recorder noted (the page opened, navigated or shot last): it is
// cut into segments, one per focus, re-encoded alike and joined. The tests of a journey follow each
// other in the order of the journey: the S steps by number, then the E steps.
//
// Subtitles: one cue per test from its start to its first screen (the step ID and its title), then
// one per shot(step, board) until the next (the step and the screen). The step titles come from the
// journey docs, in English: the docs are English (AGENTS.md §9), so the subtitles are English in
// every locale for now; the pages themselves speak the locale.
import { execFileSync } from 'node:child_process';
import { mkdirSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs';
import { basename, join } from 'node:path';

const ROOT = join(import.meta.dirname, '..');
const locale = process.argv[2];
if (!locale || !/^[a-z]{2}(-[A-Z]{2})?$/.test(locale)) {
  console.error('usage: node ci/videos.mjs <locale>');
  process.exit(2);
}
const RESULTS = join(ROOT, 'e2e', 'video-results', locale);
const OUT = join(ROOT, 'videos', locale);
// Written by the user of ci/videos.sh, so not below RESULTS, which the test container owns.
const WORK = join(ROOT, 'videos', `.work-${locale}`);
const FPS = 25;
// Segments shorter than this are a flicker between two pages, not a scene.
const MIN_SEGMENT = 0.3;

function* walk(dir) {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) yield* walk(path);
    else yield path;
  }
}

const run = (cmd, args) => execFileSync(cmd, args, { stdio: ['ignore', 'pipe', 'pipe'] }).toString();
const duration = (file) =>
  Number(run('ffprobe', ['-v', 'error', '-show_entries', 'format=duration', '-of', 'csv=p=0', file]).trim());

// --- the journeys: slug, title, and the title of every step --------------------------------------
const plain = (text) =>
  text
    .replace(/\(screens:[^)]*\)/g, '')
    .replace(/[`*]/g, '')
    .replace(/\s+/g, ' ')
    .replace(/ ([.,;:])/g, '$1')
    .trim();

const journeys = new Map();
const steps = new Map();
const docs = join(ROOT, 'docs', 'user-journeys');
for (const name of readdirSync(docs)) {
  const m = /^(UJ-\d{2})-(.+)\.md$/.exec(name);
  if (!m) continue;
  const text = readFileSync(join(docs, name), 'utf8');
  const title = /^# .*?`UJ-\d{2}`:\s*(.+)$/m.exec(text)?.[1] ?? m[2];
  journeys.set(m[1], { slug: `${m[1]}-${m[2]}`, title: plain(title) });
  for (const s of text.matchAll(/^### `(UJ-\d{2}\.S\d+)` — (.+)$/gm)) steps.set(s[1], plain(s[2]));
  for (const e of text.matchAll(/^\| `(UJ-\d{2}\.E\d+)` \| ([^|]+)\|/gm)) {
    // The first sentence of the scenario.
    const sentence = plain(e[2]).split(/(?<=[.!?])\s/)[0];
    steps.set(e[1], sentence.length > 110 ? `${sentence.slice(0, 107)}…` : sentence);
  }
}
const stepTitle = (id) => (steps.has(id) ? `${id} — ${steps.get(id)}` : id);

// --- the recordings, grouped by journey ------------------------------------------------------------
const recordings = [];
for (const path of walk(RESULTS)) {
  if (basename(path) !== 'recording.json') continue;
  const recording = JSON.parse(readFileSync(path, 'utf8'));
  if (recording.steps.length === 0) continue;
  recordings.push(recording);
}
if (recordings.length === 0) {
  console.error(`videos: no recording in ${RESULTS}; did the project "video" run?`);
  process.exit(1);
}
const byJourney = new Map();
for (const recording of recordings) {
  const journey = recording.steps[0].slice(0, 5);
  if (!byJourney.has(journey)) byJourney.set(journey, []);
  byJourney.get(journey).push(recording);
}

// --- the clip of one test: segments along the focus ------------------------------------------------
function segmentsOf(recording) {
  const pages = new Map(recording.pages.map((p) => [p.id, p]));
  const focus = recording.events.filter((e) => pages.get(e.page)?.video).sort((a, b) => a.t - b.t);
  const cuts = [];
  for (const event of focus) {
    const last = cuts.at(-1);
    if (last && last.page === event.page) continue;
    cuts.push({ page: event.page, start: event.t });
  }
  const segments = [];
  cuts.forEach((cut, i) => {
    const end = i + 1 < cuts.length ? cuts[i + 1].start : recording.ended;
    const page = pages.get(cut.page);
    const file = join(ROOT, page.video);
    const length = duration(file);
    const offset = Math.max(0, (cut.start - page.opened) / 1000);
    const seconds = Math.min((end - cut.start) / 1000, length - offset);
    if (seconds >= MIN_SEGMENT)
      segments.push({ file, offset, seconds, start: cut.start, end: cut.start + seconds * 1000 });
  });
  return segments;
}

const stamp = (seconds) => {
  const ms = Math.max(0, Math.round(seconds * 1000));
  const h = String(Math.floor(ms / 3_600_000)).padStart(2, '0');
  const m = String(Math.floor(ms / 60_000) % 60).padStart(2, '0');
  const s = String(Math.floor(ms / 1000) % 60).padStart(2, '0');
  return `${h}:${m}:${s}.${String(ms % 1000).padStart(3, '0')}`;
};

rmSync(OUT, { recursive: true, force: true });
rmSync(WORK, { recursive: true, force: true });
mkdirSync(OUT, { recursive: true });
mkdirSync(WORK, { recursive: true });

const written = [];
for (const [journey, list] of [...byJourney].sort(([a], [b]) => a.localeCompare(b))) {
  // In the order of the journey: the S steps by number, then the E steps.
  const order = (r) => {
    const m = /\.([SE])(\d+)$/.exec(r.steps[0]);
    return (m[1] === 'S' ? 0 : 1000) + Number(m[2]);
  };
  list.sort((a, b) => order(a) - order(b) || a.file.localeCompare(b.file) || a.line - b.line);
  const meta = journeys.get(journey) ?? { slug: journey, title: journey };
  const parts = [];
  const cues = [];
  let base = 0;
  for (const recording of list) {
    const segments = segmentsOf(recording);
    if (segments.length === 0) continue;
    // Maps an instant of the test to the time in the joined video.
    const at = (t) => {
      let offset = base;
      for (const segment of segments) {
        if (t < segment.end) return offset + Math.max(0, t - segment.start) / 1000;
        offset += segment.seconds;
      }
      return offset;
    };
    const clipEnd = base + segments.reduce((sum, s) => sum + s.seconds, 0);
    const marks = [{ t: base, text: [stepTitle(recording.steps[0]), recording.title] }];
    for (const event of recording.events) {
      if (event.kind !== 'shot') continue;
      marks.push({ t: at(event.t), text: [stepTitle(event.step), `Screen: ${event.board}`] });
    }
    marks.forEach((mark, i) => {
      const end = i + 1 < marks.length ? marks[i + 1].t : clipEnd;
      if (end - mark.t >= 0.2) cues.push({ start: mark.t, end, text: mark.text });
    });
    for (const segment of segments) {
      const part = join(WORK, `${journey}-${String(parts.length).padStart(3, '0')}.webm`);
      // The same codec, size and rate for every part, so the parts join without another encode.
      run('ffmpeg', [
        ...[
          '-v',
          'error',
          '-y',
          '-ss',
          segment.offset.toFixed(3),
          '-i',
          segment.file,
          '-t',
          segment.seconds.toFixed(3),
        ],
        ...['-an', '-vf', 'scale=1280:800,setsar=1,fps=' + FPS, '-c:v', 'libvpx', '-b:v', '1M', '-crf', '10'],
        ...['-deadline', 'good', '-cpu-used', '4', '-g', String(FPS * 2), part],
      ]);
      parts.push(part);
    }
    base = clipEnd;
  }
  if (parts.length === 0) continue;

  const list_ = join(WORK, `${journey}.txt`);
  writeFileSync(list_, parts.map((p) => `file '${p.replace(/'/g, "'\\''")}'`).join('\n') + '\n');
  const webm = join(OUT, `${meta.slug}.webm`);
  run('ffmpeg', ['-v', 'error', '-y', '-f', 'concat', '-safe', '0', '-i', list_, '-c', 'copy', webm]);

  const vtt = [`WEBVTT - ${journey}: ${meta.title} (${locale})`, ''];
  cues.forEach((cue, i) => {
    vtt.push(String(i + 1), `${stamp(cue.start)} --> ${stamp(cue.end)}`, ...cue.text, '');
  });
  writeFileSync(join(OUT, `${meta.slug}.vtt`), vtt.join('\n'));
  written.push({ file: webm, tests: list.length, cues: cues.length });
}
rmSync(WORK, { recursive: true, force: true });

// --- proof: every video has a length, every subtitle file parses -----------------------------------
let failed = false;
for (const { file, tests, cues } of written) {
  const seconds = duration(file);
  const vtt = file.replace(/\.webm$/, '.vtt');
  // ffmpeg's WebVTT demuxer reads it back; a malformed file fails here.
  const parsed = run('ffprobe', ['-v', 'error', '-show_entries', 'stream=codec_name', '-of', 'csv=p=0', vtt]).trim();
  const ok = seconds > 0 && parsed === 'webvtt';
  if (!ok) failed = true;
  const size = readFileSync(file).length;
  console.log(
    `${ok ? 'ok  ' : 'FAIL'}  videos/${locale}/${basename(file)}  ${seconds.toFixed(1)} s  ${(size / 1e6).toFixed(1)} MB  ` +
      `${tests} tests  ${cues} cues`,
  );
}
process.exit(failed ? 1 : 0);
