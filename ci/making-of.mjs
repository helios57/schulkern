// Making-of extractor: turns the Claude Code session transcripts into docs/making-of/PROMPTS.md.
//
//   node ci/making-of.mjs <transcript-dir> <denylist> [--git-log <file>] [--out <file>]
//
// <transcript-dir> holds the session transcripts (*.jsonl, subagent transcripts in subfolders);
// it is only read. <denylist> lives outside the repository (it names what must never enter it):
// one regular expression per line, matched case-insensitively; "# category: <name>" starts a
// category for the counts, other lines starting with "#" are comments. --git-log is the output of
// `git log --reverse --format=%cI%x09%h%x09%s`; its commits appear on the timeline. Every text
// that is written passes the denylist; each hit becomes «[entfernt]». The counts per category go
// to stderr, never the terms. ci/making-of.sh runs this in Docker with the folders mounted.
//
// What is kept: the owner's prompts in full (typed or queued), slash commands by name, and each
// brief the orchestrator gave a subagent (Agent tool), abridged to its first paragraph plus the
// paragraph on its scope. Dropped: system reminders, tool calls and results, task notifications,
// compaction summaries, messages from other sessions, pasted content, and the automated check
// prompts, which become one line per day ("N automated check-ins").
import { readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

const REDACTED = '«[entfernt]»';
const ZONE = 'Europe/Zurich';

function parseArgs(argv) {
  const opts = { positional: [] };
  for (let i = 0; i < argv.length; i++) {
    if (argv[i] === '--git-log') opts.gitLog = argv[++i];
    else if (argv[i] === '--out') opts.out = argv[++i];
    else opts.positional.push(argv[i]);
  }
  if (opts.positional.length !== 2) {
    console.error('usage: node ci/making-of.mjs <transcript-dir> <denylist> [--git-log <file>] [--out <file>]');
    process.exit(2);
  }
  [opts.dir, opts.denylist] = opts.positional;
  opts.out ??= 'docs/making-of/PROMPTS.md';
  return opts;
}

// A line "drop: <regex>" drops a whole entry whose text matches (an entry that cannot be redacted
// into something safe); the count goes to stderr as "dropped".
function loadDenylist(file) {
  const rules = [];
  const drops = [];
  let category = 'other';
  for (const raw of readFileSync(file, 'utf8').split(/\r?\n/)) {
    const line = raw.trim();
    const cat = /^#\s*category:\s*(.+)$/i.exec(line);
    if (cat) category = cat[1].trim();
    if (!line || line.startsWith('#')) continue;
    // Allowances belong to the privacy gate (ci/check-privacy.mjs); "transcript:" marks a pattern
    // only this redaction uses.
    if (line.startsWith('allow:') || line.startsWith('allow-author:')) continue;
    if (line.startsWith('transcript:')) rules.push({ category, re: new RegExp(line.slice(11).trim(), 'giu') });
    else if (line.startsWith('drop:')) drops.push(new RegExp(line.slice(5).trim(), 'iu'));
    else rules.push({ category, re: new RegExp(line, 'giu') });
  }
  if (rules.length === 0) throw new Error('the denylist is empty');
  return { rules, drops };
}

function makeRedactor({ rules, drops }) {
  const counts = {};
  const dropped = (text) => {
    const hit = drops.some((re) => re.test(text));
    if (hit) counts.dropped = (counts.dropped ?? 0) + 1;
    return hit;
  };
  const redact = (text) => {
    let out = text;
    for (const { category, re } of rules) {
      out = out.replace(re, () => {
        counts[category] = (counts[category] ?? 0) + 1;
        return REDACTED;
      });
    }
    return out;
  };
  return { redact, dropped, counts };
}

function* jsonlFiles(dir) {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) yield* jsonlFiles(path);
    else if (entry.name.endsWith('.jsonl')) yield path;
  }
}

function* records(file) {
  for (const line of readFileSync(file, 'utf8').split('\n')) {
    if (!line.trim()) continue;
    try {
      yield JSON.parse(line);
    } catch {
      // A transcript that is still being written may end in a partial line.
    }
  }
}

// Text the owner typed, without what the client wrapped around it.
function cleanPrompt(text) {
  return text
    .replace(/<system-reminder>[\s\S]*?<\/system-reminder>/g, '')
    .replace(/<pasted_content[\s\S]*?<\/pasted_content>/g, '[pasted content omitted]')
    .replace(/\[Pasted text #\d+[^\]]*\]/g, '[pasted content omitted]')
    .trim();
}

const CHECK_IN = /^(Kontrolle alle 5 Minuten|\[\d+ prior \/loop wakeup)/;

// First paragraph plus the paragraph that sets the scope (files, ownership, what not to touch).
function abridge(prompt) {
  const paragraphs = prompt
    .split(/\n\s*\n/)
    .map((p) => p.trim())
    .filter(Boolean);
  const clip = (p, n) => (p.length > n ? p.slice(0, n).replace(/\s+\S*$/, '') + ' …' : p);
  const parts = [clip(paragraphs[0] ?? '', 900)];
  const scope = paragraphs
    .slice(1)
    .find((p) => /^(#+\s*)?\**\s*(scope|ownership|you own|edit only|files you|hard rules|boundaries)\b/i.test(p));
  if (scope) parts.push(clip(scope, 700));
  return parts.join('\n\n');
}

function localParts(iso) {
  const d = new Date(iso);
  const fmt = new Intl.DateTimeFormat('en-CA', {
    timeZone: ZONE,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
  });
  const p = Object.fromEntries(fmt.formatToParts(d).map((x) => [x.type, x.value]));
  return { day: `${p.year}-${p.month}-${p.day}`, time: `${p.hour}:${p.minute}` };
}

function quote(text) {
  return text
    .split('\n')
    .map((l) => (l.trim() ? `> ${l}` : '>'))
    .join('\n');
}

// A forked subagent's transcript repeats its parent's conversation, so the same Agent call appears
// in several files: it counts once, by its tool-use ID.
function collect(dir) {
  const events = [];
  const seen = new Set();
  const checkIns = {};
  const titles = {};
  for (const file of jsonlFiles(dir)) {
    for (const r of records(file)) {
      if (r.type === 'custom-title' && r.customTitle && r.sessionId) titles[r.sessionId] = r.customTitle;
      if (!r.timestamp || !r.sessionId) continue;
      if (r.uuid) {
        if (seen.has(r.uuid)) continue;
        seen.add(r.uuid);
      }
      const session = r.sessionId;
      if (r.type === 'user' && typeof r.message?.content === 'string') {
        const text = r.message.content;
        if (r.origin?.kind === 'human' && !r.isMeta) {
          const prompt = cleanPrompt(text);
          if (prompt) events.push({ at: r.timestamp, session, kind: 'prompt', text: prompt });
        } else if (r.isMeta && CHECK_IN.test(text)) {
          const { day } = localParts(r.timestamp);
          checkIns[day] = (checkIns[day] ?? 0) + 1;
        } else if (!r.origin && /^<command-name>\/[\w-]+<\/command-name>/.test(text)) {
          const name = /^<command-name>(\/[\w-]+)<\/command-name>/.exec(text)[1];
          events.push({ at: r.timestamp, session, kind: 'command', text: name });
        }
      }
      if (r.type === 'assistant' && Array.isArray(r.message?.content)) {
        for (const c of r.message.content) {
          if (c.type !== 'tool_use' || c.name !== 'Agent' || !c.input?.prompt || seen.has(c.id)) continue;
          seen.add(c.id);
          const { description = '', subagent_type: type, model, prompt } = c.input;
          events.push({ at: r.timestamp, session, kind: 'brief', description, type, model, text: abridge(prompt) });
        }
      }
    }
  }
  return { events, checkIns, titles };
}

function readGitLog(file) {
  if (!file) return [];
  return readFileSync(file, 'utf8')
    .split(/\r?\n/)
    .filter(Boolean)
    .map((line) => {
      const [at, hash, ...subject] = line.split('\t');
      return { at, hash, kind: 'commit', text: subject.join('\t') };
    });
}

function render({ events, checkIns, titles }, commits, { redact, dropped }) {
  const all = [...events, ...commits]
    .filter((e) => !dropped(`${e.description ?? ''}\n${e.text}`))
    .map((e) => ({ ...e, ...localParts(e.at), ms: Date.parse(e.at) }));
  all.sort((a, b) => a.ms - b.ms);
  const days = [...new Set(all.map((e) => e.day).concat(Object.keys(checkIns)))].sort();
  const n = (kind) => all.filter((e) => e.kind === kind).length;
  const out = [
    '# Making-of: every prompt',
    '',
    '<!-- Generated by ci/making-of.mjs from the session transcripts; do not edit by hand (docs/making-of/README.md). -->',
    '',
    `How Schulkern was built, day by day: ${n('prompt')} prompts of the owner (verbatim, redacted), ` +
      `${n('brief')} briefs the orchestrator gave its subagents (abridged to the first paragraph and the scope) ` +
      `and ${n('commit')} commits. Redacted passages read ${REDACTED}. Times are Europe/Zurich.`,
    '',
  ];
  for (const day of days) {
    out.push(`## ${day}`, '');
    const today = all.filter((e) => e.day === day);
    let session = null;
    for (const e of today) {
      if (e.session && e.session !== session) {
        session = e.session;
        const title = titles[session] ? ` («${redact(titles[session])}»)` : '';
        out.push(`### Session ${session.slice(0, 8)}${title}`, '');
      }
      if (e.kind === 'prompt') out.push(`**${e.time} · owner**`, '', quote(redact(e.text)), '');
      else if (e.kind === 'command') out.push(`*${e.time} · owner ran \`${e.text}\`*`, '');
      else if (e.kind === 'brief') {
        const who = [e.type, e.model].filter(Boolean).join(', ');
        out.push(`**${e.time} · brief to a subagent:** ${redact(e.description)}${who ? ` (${who})` : ''}`, '');
        out.push(quote(redact(e.text)), '');
      } else if (e.kind === 'commit') out.push(`- ${e.time} · commit \`${e.hash}\` ${redact(e.text)}`, '');
    }
    if (checkIns[day]) out.push(`*${checkIns[day]} automated check-ins.*`, '');
  }
  return out.join('\n').replace(/\n{3,}/g, '\n\n');
}

const opts = parseArgs(process.argv.slice(2));
const redactor = makeRedactor(loadDenylist(opts.denylist));
const { counts } = redactor;
const text = render(collect(opts.dir), readGitLog(opts.gitLog), redactor);
writeFileSync(opts.out, text);
console.error(`making-of: wrote ${opts.out} (${text.split('\n').length} lines)`);
for (const [category, count] of Object.entries(counts).sort()) {
  console.error(category === 'dropped' ? `  dropped entries: ${count}` : `  redacted ${category}: ${count}`);
}
