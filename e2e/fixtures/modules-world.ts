import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { EvaluationServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/evaluation';
import { ModuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import {
  YearReportBlockKind,
  YearReportModules,
  YearReportTemplateServiceDefinition,
} from '../../frontend/src/gen/schulkern/learning/v1/year_report_template';
import { withRpc } from './catalog';
import { EVALUATIONS, setEvaluations } from './evaluation';
import type { CompletionStatus } from '../../frontend/src/gen/schulkern/epochs/v1/completions';
import { DONE, entry, recordWith } from './completions';
import { exclude } from './reports';
import { unlockFor } from './extra-windows';
import { addGridOf } from './grids';
import type { Server } from './harness';
import { useSession } from './login';
import type { Mail } from './mail';
import type { RawRpc } from './rpc';
import { seed } from './seed';
import { createModule, epochOf, moveWindow, offer } from './warnings';
import { enrolAllFor, studentIds } from './week';
import { KARIN, enter, getTemplate, middleTemplate, onDay, schoolWithLevels } from './year-report';

/**
 * The year reports with modules (UJ-02 S84-S86, E18, E81; milestone 6B, precondition 6): in the autumn the school admin plans the offerings of
 * the year and enrols Julia, Levin and Emma, the teachers write their feedback, and in spring the template of the Mittelstufe gets its blocks
 * for modules. Everything is written through the raw clients of the people whose work it is.
 */
export interface Lesson {
  title: string;
  /** The three letters its subject is known by. */
  subject: string;
  teacher: string;
  epochs: readonly number[];
  students: readonly string[];
  /** Offered in the time grid of the Oberstufe: a module of another level for the three children. */
  other?: boolean;
  /** What the teacher wrote about each child in every epoch: "{n}" is the number of the epoch. */
  feedback?: Readonly<Record<string, string>>;
  /** What the teacher wrote on the completion sheets instead, and how each child ended (completed without a word). */
  sheet?: Readonly<Record<string, string>>;
  status?: CompletionStatus;
  /** Study time, which has no weekly hours; a guided module without it. */
  kind?: ModuleKind;
  /** The module does not count in the evaluation. */
  uncounted?: boolean;
}

/** What a journey plans besides its lessons. */
export interface Planning {
  template?: (admin: RawRpc, w: ModulesWorld) => Promise<string>;
  /** Before the modules are made, and once the children are enrolled, both on the planning day. */
  before?: (admin: RawRpc) => Promise<void>;
  after?: (admin: RawRpc, w: ModulesWorld) => Promise<void>;
}

export interface ModulesWorld {
  template: string;
  ids: Map<string, string>;
  /** The modules by title, and their offerings by "title epoch". */
  modules: Map<string, string>;
  offerings: Map<string, string>;
}

/** The first days of the school year, in which the whole of it is planned here: the windows of the later epochs are moved to them. */
const PLANNING_DAY = '2026-08-18T09:00:00+02:00';

const templates = YearReportTemplateServiceDefinition;
const evaluation = EvaluationServiceDefinition;

/** Plans the lessons on a day of October, in a time window of their own each. */
export async function planLessons(admin: RawRpc, lessons: readonly Lesson[], w: ModulesWorld): Promise<void> {
  let place = 0;
  const other = lessons.some((l) => l.other)
    ? await addGridOf(admin, { name: 'Oberstufe', site: '', level: 'Oberstufe', windows: seed.grids.grids[0]!.windows })
    : '';
  for (const l of lessons) {
    const module =
      w.modules.get(l.title) ??
      (await createModule(admin, l.title, l.subject, l.kind ?? ModuleKind.MODULE_KIND_GUIDED, l.kind ? 0 : 10));
    if (l.uncounted) await exclude(admin, module);
    w.modules.set(l.title, module);
    const weekday = 1 + (place % 5);
    const window = 1 + Math.floor(place / 5);
    place++;
    for (const n of l.epochs) {
      const epochId = (await epochOf(admin, n)).id;
      const offering = await offer(admin, module, l.teacher, {
        epochId,
        weekday,
        firstWindow: window,
        lastWindow: window,
        gridId: l.other ? other : '',
      });
      w.offerings.set(`${l.title} ${n}`, offering);
      if (l.other)
        for (const s of l.students) await unlockFor(admin, { leo: w.ids.get(s)!, epochId, otherGrid: other }, true);
      await enrolAllFor(
        admin,
        l.students.map((s) => [w.ids.get(s)!, offering] as const),
      );
    }
  }
}

/** Saves the feedback of the lessons as the school admin: the texts are what the reports are made of, not who wrote them. */
async function writeFeedback(admin: RawRpc, lessons: readonly Lesson[], w: ModulesWorld): Promise<void> {
  for (const l of lessons)
    for (const n of l.epochs) {
      const sheets = Object.entries(l.sheet ?? {});
      if (sheets.length > 0)
        await recordWith(
          admin,
          w.offerings.get(`${l.title} ${n}`)!,
          sheets.map(([name, comment]) => entry(w.ids.get(name)!, l.status ?? DONE, { comment })),
        );
      const entries = Object.entries(l.feedback ?? {}).map(([name, text]) => ({
        studentId: w.ids.get(name)!,
        text: text.replace('{n}', `${n}`),
        rowVersion: 0n,
      }));
      if (entries.length === 0) continue;
      await firstValueFrom(
        admin.transport.request(evaluation, evaluation.methods.saveOfferingFeedback, {
          idempotencyKey: crypto.randomUUID(),
          offeringId: w.offerings.get(`${l.title} ${n}`)!,
          generalText: undefined,
          generalVersion: 0n,
          entries,
        }),
      );
    }
}

/** Adds a block for the modules of a subject, or of another level, to the section of the modules. */
export async function addModuleBlock(
  admin: RawRpc,
  templateId: string,
  name: string,
  subject = '',
  title = 'Rückmeldungen aus den Modulen',
): Promise<void> {
  const t = await getTemplate(admin, templateId);
  const section = t.sections.find((s) => s.title === title)!;
  const subjectId = t.subjects.find((s) => s.name === subject)?.id ?? '';
  await firstValueFrom(
    admin.transport.request(templates, templates.methods.saveYearReportBlock, {
      idempotencyKey: crypto.randomUUID(),
      blockId: '',
      sectionId: section.sectionId,
      kind: YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_MODULES,
      rowVersion: 0n,
      name,
      people: undefined,
      moduleSettings: {
        modules: subjectId
          ? YearReportModules.YEAR_REPORT_MODULES_SUBJECT
          : YearReportModules.YEAR_REPORT_MODULES_OTHER_LEVEL,
        subjectId,
        openingOne: '{Vorname} war {Dauer} im Modul {Module}.',
        openingMany: '{Vorname} war in diesen Modulen: {Module}.',
      },
    }),
  );
}

export async function modulesWorld(
  server: Server,
  office: Page,
  mail: Mail,
  lessons: readonly Lesson[],
  day: string,
  planning: Planning = {},
): Promise<ModulesWorld> {
  const w: ModulesWorld = { template: '', ids: new Map(), modules: new Map(), offerings: new Map() };
  await onDay(server, PLANNING_DAY);
  await useSession(office, 'karin');
  await withRpc(office, server, async (admin) => {
    await schoolWithLevels(admin);
    await setEvaluations(admin, EVALUATIONS);
    w.ids = await studentIds(admin);
    for (const n of [2, 3, 4, 5]) await moveWindow(admin, n, '2026-08-17', '2026-08-28');
    await planning.before?.(admin);
    await planLessons(admin, lessons, w);
    await planning.after?.(admin, w);
  });
  await onDay(server, day);
  await enter(office, server, mail, KARIN);
  await withRpc(office, server, async (admin) => {
    await writeFeedback(admin, lessons, w);
    w.template = await (planning.template ?? middleWithModules)(admin, w);
  });
  return w;
}

/** The template *Mittelstufe · Lernwil* with a block for Mathematik and one for modules of another level. */
async function middleWithModules(admin: RawRpc): Promise<string> {
  const id = await middleTemplate(admin);
  await addModuleBlock(admin, id, 'Mathematik', 'Mathematik');
  await addModuleBlock(admin, id, 'Module einer anderen Stufe');
  return id;
}
