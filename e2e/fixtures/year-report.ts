import type { Locator, Page } from '@playwright/test';
import { expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import type { LocalDate } from '../../frontend/src/gen/schulkern/common/v1/types';
import { MasterDataServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/people';
import {
  YearReportDate,
  YearReportSigner,
  YearReportStart,
  YearReportTemplate,
  YearReportTemplateServiceDefinition,
} from '../../frontend/src/gen/schulkern/learning/v1/year_report_template';
import {
  SaveYearReportFieldRequest,
  YearReport,
  YearReportFieldState,
  YearReportServiceDefinition,
} from '../../frontend/src/gen/schulkern/learning/v1/year_report';
import { withRpc } from './catalog';
import { setUpLevels, setUpSites } from './grids';
import { childId } from './half-days';
import type { Server } from './harness';
import { STORED_SESSIONS, signIn, storedFactor } from './login';
import type { Mail } from './mail';
import type { RawRpc } from './rpc';
import { seed } from './seed';

/**
 * The year reports of UJ-02 (feature learning, milestone 6B; precondition 6): the sites and levels of UJ-17.S69 and S71, Julia Widmer, Levin
 * Kaufmann and Emma Vogel of the 5./6. Klasse in Lernwil, and the template *Mittelstufe · Lernwil* as UJ-02.S80 leaves it. It is written through
 * the school admin's own raw client.
 */
export const templates = YearReportTemplateServiceDefinition;
export const reports = YearReportServiceDefinition;
const people = MasterDataServiceDefinition;

const staffMail = (name: string) => seed.roster.staff.find((s) => s.name === name)!.email;
export const RYSER = staffMail('Daniel Ryser');
export const PETRA = staffMail('Petra Lang');
export const CLAUDIA = staffMail('Claudia Schmid');
export const MIRIAM = staffMail('Miriam Hofer');
export const RUTH = staffMail('Ruth Ammann');
export const LUKAS = seed.people.lukas.email;
export const KARIN = seed.people.karin.email;
export const ANDREA = seed.people.andrea.email;

/** The day the school puts the template together, and the one on which the reports are written. */
export const TEMPLATE_DAY = '2027-04-12T09:12:00+02:00';
export const WRITING_DAY = '2027-06-07T14:02:00+02:00';

/** The day the coaches finish, and the first one on which the families read (*Sichtbar für Familien ab*). */
export const FINISH_DAY = '2027-06-25T14:05:00+02:00';
export const FAMILY_DAY = '2027-06-30T07:00:00+02:00';

export async function onDay(server: Server, instant: string): Promise<void> {
  await server.clock.set(instant);
  await server.quiesce();
}

/** Signs a member of staff in on the day of the clock (a stored session of the fixture instant is over by then, its second factor is not). */
export async function enter(page: Page, server: Server, mail: Mail, email: string): Promise<Page> {
  // The notices of what a test has set up so far go out first: signing in counts the mails of the link.
  await server.quiesce();
  const who = STORED_SESSIONS.find((w) => seed.people[w].email === email);
  if (who) storedFactor(server, who, email);
  await signIn(page, server, mail, email);
  return page;
}

const key = () => crypto.randomUUID();

/** What a test sets of a child's master data; the rest stays as it is. */
export interface Facts {
  sex?: string;
  birthDate?: LocalDate | null;
  enteredOn?: LocalDate;
  firstName?: boolean;
}

export async function setFacts(rpc: RawRpc, id: string, facts: Facts): Promise<void> {
  const p = (await firstValueFrom(rpc.transport.request(people, people.methods.getPerson, { id }))).person!;
  const birthDate = facts.birthDate === null ? undefined : (facts.birthDate ?? p.birthDate);
  await firstValueFrom(
    rpc.transport.request(people, people.methods.updateStudent, {
      idempotencyKey: key(),
      id,
      firstName: p.firstName,
      lastName: p.lastName,
      birthDate,
      email: p.email,
      locale: p.locale,
      reasons: facts.birthDate === undefined ? {} : { birth_date: 'Von den Eltern gemeldet' },
      statistics: { ...p.statistics!, sex: facts.sex ?? p.statistics?.sex ?? '' },
      reportFacts: { firstName: facts.firstName, enteredOn: facts.enteredOn, noEnteredOn: false },
    }),
  );
}

/** The sites and levels, and what the reports need of the children. */
export async function schoolWithLevels(rpc: RawRpc): Promise<void> {
  await setUpSites(rpc);
  await setUpLevels(rpc);
  const [julia, levin, emma] = await Promise.all(
    ['Julia Widmer', 'Levin Kaufmann', 'Emma Vogel'].map((name) => childId(rpc, name)),
  );
  await setFacts(rpc, julia!, { sex: 'F', enteredOn: { year: 2022, month: 8, day: 15 } });
  await setFacts(rpc, levin!, { sex: 'M' });
  await setFacts(rpc, emma!, { sex: 'F' });
}

export async function getTemplate(rpc: RawRpc, templateId: string): Promise<YearReportTemplate> {
  const method = templates.methods.getYearReportTemplate;
  return (await firstValueFrom(rpc.transport.request(templates, method, { templateId }))).template!;
}

/** Makes a template for a level and a site by name ("" for all). */
export async function createTemplate(
  rpc: RawRpc,
  level: string,
  site: string,
  start = YearReportStart.YEAR_REPORT_START_SENTENCES,
  language = 'de-CH',
): Promise<string> {
  const all = await firstValueFrom(rpc.transport.request(templates, templates.methods.listYearReportTemplates, {}));
  const made = await firstValueFrom(
    rpc.transport.request(templates, templates.methods.createYearReportTemplate, {
      idempotencyKey: key(),
      levelId: all.levels.find((l) => l.name === level)?.id ?? '',
      siteId: all.sites.find((s) => s.name === site)?.id ?? '',
      start,
      language,
      copyFrom: '',
    }),
  );
  return made.templateId;
}

/** Adds text suggestions: title, site by name ("" for all) and text. */
export async function addSuggestions(
  rpc: RawRpc,
  templateId: string,
  list: readonly (readonly [string, string, string])[],
): Promise<void> {
  const { sites } = await getTemplate(rpc, templateId);
  for (const [title, site, text] of list)
    await firstValueFrom(
      rpc.transport.request(templates, templates.methods.saveYearReportTextSuggestion, {
        idempotencyKey: key(),
        templateId,
        suggestionId: '',
        rowVersion: 0n,
        title,
        siteId: sites.find((s) => s.name === site)?.id ?? '',
        text,
      }),
    );
}

/** Names the people of the team by name. */
export async function setTeam(rpc: RawRpc, templateId: string, names: string[], care = false): Promise<void> {
  const list = await firstValueFrom(
    rpc.transport.request(templates, templates.methods.getYearReportPeople, { templateId }),
  );
  await firstValueFrom(
    rpc.transport.request(templates, templates.methods.saveYearReportTeam, {
      idempotencyKey: key(),
      templateId,
      rowVersion: (await getTemplate(rpc, templateId)).rowVersion,
      teachers: true,
      care,
      userIds: names.map((n) => list.people.find((p) => p.name === n)!.userId),
    }),
  );
}

/** The template *Mittelstufe · Lernwil* as UJ-02.S80 leaves it, with its team. */
export async function middleTemplate(rpc: RawRpc): Promise<string> {
  const id = await createTemplate(rpc, 'Mittelstufe', 'Lernwil');
  const t = await getTemplate(rpc, id);
  const weeks = t.sections.find((s) => s.title === 'Besondere Wochen und Anlässe')!.blocks[0]!;
  await firstValueFrom(
    rpc.transport.request(templates, templates.methods.saveYearReportBlock, {
      idempotencyKey: key(),
      blockId: weeks.blockId,
      sectionId: '',
      kind: 0,
      rowVersion: weeks.rowVersion,
      people: undefined,
      moduleSettings: undefined,
      text: 'Im Juni verbrachte {Vorname} mit der ganzen Schule eine Projektwoche zum Thema Wasser.',
    }),
  );
  await setTeam(rpc, id, ['Daniel Ryser', 'Petra Lang', 'Ruth Ammann']);
  return id;
}

export interface ReportWorld {
  template: string;
  julia: string;
  levin: string;
  emma: string;
}

/** The world on the day the reports are written: `office` holds the school admin's session of that day. */
export async function reportWorld(server: Server, office: Page): Promise<ReportWorld> {
  return withRpc(office, server, async (rpc) => {
    await schoolWithLevels(rpc);
    const template = await middleTemplate(rpc);
    const [julia, levin, emma] = await Promise.all(
      ['Julia Widmer', 'Levin Kaufmann', 'Emma Vogel'].map((name) => childId(rpc, name)),
    );
    return { template, julia: julia!, levin: levin!, emma: emma! };
  });
}

export async function getReport(rpc: RawRpc, studentId: string): Promise<YearReport> {
  const method = reports.methods.getYearReport;
  return (await firstValueFrom(rpc.transport.request(reports, method, { studentId, academicYearId: '' }))).report!;
}

/** Saves a field of a report by its name, as the person of the client. */
export async function saveField(
  rpc: RawRpc,
  studentId: string,
  name: string,
  change: SaveYearReportFieldRequest['change'] | number,
  part = 0,
): Promise<void> {
  const r = await getReport(rpc, studentId);
  const f = r.sections.flatMap((s) => s.fields).find((x) => x.name === name && (x.key?.part ?? 0) === part)!;
  await firstValueFrom(
    rpc.transport.request(reports, reports.methods.saveYearReportField, {
      idempotencyKey: key(),
      studentId,
      academicYearId: r.academicYearId,
      key: f.key,
      rowVersion: f.rowVersion,
      change: typeof change === 'number' ? { $case: 'sentenceId', sentenceId: f.choices[change]!.sentenceId } : change,
    }),
  );
}

/** The first day the families read the reports of a template. */
export async function setVisible(rpc: RawRpc, templateId: string, day: LocalDate): Promise<void> {
  const { rowVersion } = await getTemplate(rpc, templateId);
  await firstValueFrom(
    rpc.transport.request(templates, templates.methods.saveYearReportTemplate, {
      idempotencyKey: key(),
      templateId,
      rowVersion,
      title: undefined,
      guide: undefined,
      enclosesOverview: undefined,
      visibleFrom: { day },
      signer: undefined,
      signLine: undefined,
      tellFamilies: false,
    }),
  );
}

/** Says who signs the reports of a template, with the line of the school above. */
export async function setSigner(rpc: RawRpc, templateId: string, signer: YearReportSigner, line = ''): Promise<void> {
  const { rowVersion } = await getTemplate(rpc, templateId);
  await firstValueFrom(
    rpc.transport.request(templates, templates.methods.saveYearReportTemplate, {
      idempotencyKey: key(),
      templateId,
      rowVersion,
      title: undefined,
      guide: undefined,
      enclosesOverview: undefined,
      visibleFrom: undefined,
      signer,
      signLine: line,
      tellFamilies: false,
    }),
  );
}

/** Changes a standard text and a sentence of a template. */
export async function changeTemplate(rpc: RawRpc, templateId: string): Promise<void> {
  const blocks = (await getTemplate(rpc, templateId)).sections.flatMap((s) => s.blocks);
  const weeks = blocks.find((b) => b.text.includes('Projektwoche'))!;
  await firstValueFrom(
    rpc.transport.request(templates, templates.methods.saveYearReportBlock, {
      idempotencyKey: key(),
      blockId: weeks.blockId,
      sectionId: '',
      kind: 0,
      rowVersion: weeks.rowVersion,
      people: undefined,
      moduleSettings: undefined,
      text: 'Im Juni war {Vorname} im Lager.',
    }),
  );
  const s = blocks.find((b) => b.name === 'Interesse')!.sentences[0]!;
  await firstValueFrom(
    rpc.transport.request(templates, templates.methods.saveYearReportSentence, {
      idempotencyKey: key(),
      sentenceId: s.sentenceId,
      rowVersion: s.rowVersion,
      text: 'war neugierig.',
    }),
  );
}

/** Writes every field of a report that is still open: the first sentence of a list, or a text with the name of the field. */
export async function writeAll(rpc: RawRpc, studentId: string): Promise<void> {
  for (const f of (await getReport(rpc, studentId)).sections.flatMap((s) => s.fields)) {
    if (f.state !== YearReportFieldState.YEAR_REPORT_FIELD_STATE_OPEN) continue;
    await saveField(rpc, studentId, f.name, f.choices.length > 0 ? 0 : { $case: 'text', text: `Text zu ${f.name}.` });
  }
}

/** Writes and finishes a report, as the person of the client. */
export async function finishReport(rpc: RawRpc, studentId: string): Promise<void> {
  await writeAll(rpc, studentId);
  const { academicYearId } = await getReport(rpc, studentId);
  const seen = await firstValueFrom(
    rpc.transport.request(reports, reports.methods.previewYearReport, { studentId, academicYearId }),
  );
  await firstValueFrom(
    rpc.transport.request(reports, reports.methods.finishYearReport, {
      idempotencyKey: key(),
      studentId,
      academicYearId,
      contentSha256: seen.contentSha256,
      visibleFrom: seen.visibleFrom,
      overrideReason: '',
      withdrawsEarlier: seen.withdrawsEarlier,
    }),
  );
}

/** A field of the open report by its name; on a phone its section is opened first, because one section is open at a time. */
export async function fieldOf(page: Page, name: string): Promise<Locator> {
  const field = page.locator(`[data-e2e="yr.field"][data-name="${name}"]`);
  await expect(field).toHaveCount(1);
  if (!(await field.isVisible())) await field.locator('xpath=ancestor::details/summary').click();
  await expect(field).toBeVisible();
  return field;
}

export async function openReport(page: Page, studentId: string, name: string): Promise<void> {
  await page.goto(`/year-reports/${studentId}`);
  await expect(page.getByTestId('yr.report.title')).toHaveText(name);
}

/** A section of the template by its title, on the tab *Aufbau*. */
export const sectionOf = (page: Page, title: string): Locator =>
  page
    .getByTestId('yr.section')
    .filter({ has: page.getByTestId('yr.section.title').getByText(title, { exact: true }) });

/** Opens a block of the template by its name. */
export async function openBlock(page: Page, section: string, name: string): Promise<void> {
  const back = page.getByTestId('yr.block.close');
  if (await back.isVisible()) await back.click();
  await sectionOf(page, section).getByTestId('yr.block').filter({ hasText: name }).click();
  await expect(page.getByTestId('yr.panel.title')).toHaveText(name);
}

export const SIMON = staffMail('Simon Hunziker');

const mayJune = (month: number, day: number): LocalDate => ({ year: 2027, month, day });

/** The timeline of UJ-02.S90: open from 03.05., then 31.05., 14.06., 21.06. and 28.06.2027, reminders seven days before. */
export async function setTimeline(
  rpc: RawRpc,
  templateId: string,
  change: { opensOn?: LocalDate; due?: (LocalDate | undefined)[]; remindDays?: number; dated?: YearReportDate } = {},
): Promise<void> {
  const due = change.due ?? [mayJune(5, 31), mayJune(6, 14), mayJune(6, 21), mayJune(6, 28)];
  await firstValueFrom(
    rpc.transport.request(templates, templates.methods.saveYearReportTimeline, {
      idempotencyKey: key(),
      templateId,
      rowVersion: (await getTemplate(rpc, templateId)).rowVersion,
      opensOn: change.opensOn ?? mayJune(5, 3),
      stages: due.map((dueOn, i) => ({ stage: i + 1, name: '', used: true, dueOn })),
      remindDays: change.remindDays ?? 7,
      dated: change.dated,
    }),
  );
}

/** Names the people of a block of the template. */
export async function namePeople(rpc: RawRpc, templateId: string, block: string, names: string[]): Promise<void> {
  const list = await firstValueFrom(
    rpc.transport.request(templates, templates.methods.getYearReportPeople, { templateId }),
  );
  const b = (await getTemplate(rpc, templateId)).sections.flatMap((s) => s.blocks).find((x) => x.name === block)!;
  await firstValueFrom(
    rpc.transport.request(templates, templates.methods.saveYearReportBlock, {
      idempotencyKey: key(),
      blockId: b.blockId,
      sectionId: '',
      kind: 0,
      rowVersion: b.rowVersion,
      moduleSettings: undefined,
      people: { userIds: names.map((n) => list.people.find((p) => p.name === n)!.userId) },
    }),
  );
}

/** Chooses who reads the reports of a coach, both by name. */
export async function setReader(rpc: RawRpc, templateId: string, coach: string, reader: string): Promise<void> {
  const t = await getTemplate(rpc, templateId);
  const list = await firstValueFrom(
    rpc.transport.request(templates, templates.methods.getYearReportPeople, { templateId }),
  );
  const pair = t.pairs.find((p) => p.coachName === coach)!;
  await firstValueFrom(
    rpc.transport.request(templates, templates.methods.saveYearReportReader, {
      idempotencyKey: key(),
      templateId,
      coachUserId: pair.coachUserId,
      readerUserId: list.people.find((p) => p.name === reader)!.userId,
      seenUserId: pair.readerUserId,
    }),
  );
}

/** Hands a report to its second reader, as the coach of the client. */
export async function handOn(rpc: RawRpc, studentId: string): Promise<void> {
  await firstValueFrom(
    rpc.transport.request(reports, reports.methods.handOnYearReport, {
      idempotencyKey: key(),
      studentId,
      academicYearId: (await getReport(rpc, studentId)).academicYearId,
    }),
  );
}

/** Writes a note at a section by its title, as the reader of the client. */
export async function noteOn(rpc: RawRpc, studentId: string, section: string, text: string): Promise<void> {
  const r = await getReport(rpc, studentId);
  await firstValueFrom(
    rpc.transport.request(reports, reports.methods.saveYearReportNote, {
      idempotencyKey: key(),
      studentId,
      academicYearId: r.academicYearId,
      noteId: '',
      sectionId: r.sections.find((s) => s.title === section)!.sectionId,
      text,
    }),
  );
}

/** Ends the second reading, as the reader of the client. */
export async function closeReading(rpc: RawRpc, studentId: string): Promise<void> {
  const { academicYearId } = await getReport(rpc, studentId);
  const method = reports.methods.closeYearReportReading;
  await firstValueFrom(rpc.transport.request(reports, method, { idempotencyKey: key(), studentId, academicYearId }));
}

/** The texts of the notices of the person on her page, the newest first. */
export async function notices(page: Page): Promise<Locator> {
  await page.goto('/notifications');
  return page.getByTestId('notifications.entry');
}
