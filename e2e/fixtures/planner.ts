import type { Page } from '@playwright/test';
import { expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition, PersonKind, PersonStatus } from '../../frontend/src/gen/schulkern/core/v1/people';
import { SettingsServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/settings';
import { CatalogServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleKind, ModuleServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { OfferingFields } from '../../frontend/src/gen/schulkern/epochs/v1/offerings';
import { PlanServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plans';
import type { Server } from './harness';
import { inviteLinkIn } from './invite';
import { signInByLink } from './login';
import type { Mail } from './mail';
import { type RawRpc, rawRpc } from './rpc';
import { seed } from './seed';

/**
 * The preconditions of UJ-15 (milestone 2B) as a test writes them through the domain services, not
 * through the seed (AGENTS.md §6.8): the released Epoch 2 offerings of UJ-02's fixture table and of
 * UJ-15's precondition 2 that the planner steps look at, the subject colours of precondition 5 and Nora's
 * plan of 13 picks (19 WS). The day is the journey's, 2026-10-06 (the Epoch 2 enrolment window is open).
 */
export const JOURNEY_DAY = '2026-10-06T09:00:00+02:00';

/** An offering of Epoch 2: the module by title, its teacher by name, the weekday and windows. */
interface Plan {
  key: string;
  module: string;
  teacher: string;
  weekday: number;
  first: number;
  last: number;
  group?: string;
  max?: number;
}

/** Nora's 13 picks of UJ-02's fixture table (Lernzeit of Mon W1 aside: it counts neither module nor WS). */
const NORAS: readonly Plan[] = [
  { key: 'geschichte', module: 'Geschichte: Entdeckungen', teacher: 'Petra Lang', weekday: 1, first: 2, last: 2 },
  { key: 'englisch', module: 'Englisch A2', teacher: 'Daniel Ryser', weekday: 1, first: 3, last: 3 },
  { key: 'mathe', module: 'Mathematik: Prozentrechnen', teacher: 'Lukas Meier', weekday: 1, first: 4, last: 4 },
  { key: 'franz', module: 'Französisch B1', teacher: 'Daniel Ryser', weekday: 2, first: 1, last: 1 },
  { key: 'geo1', module: 'Geografie: Alpen', teacher: 'Petra Lang', weekday: 2, first: 2, last: 2, group: 'G1' },
  { key: 'holz', module: 'Holzwerkstatt II', teacher: 'Lukas Meier', weekday: 2, first: 4, last: 5, max: 12 },
  { key: 'erzaehlen', module: 'Deutsch: Erzählen', teacher: 'Petra Lang', weekday: 3, first: 1, last: 1 },
  { key: 'chor', module: 'Chor', teacher: 'Miriam Hofer', weekday: 3, first: 2, last: 2 },
  { key: 'nt1', module: 'Naturlehre: Wasser', teacher: 'Simon Hunziker', weekday: 4, first: 1, last: 1, group: 'G1' },
  { key: 'geometrie', module: 'Geometrie: Dreiecke', teacher: 'Lukas Meier', weekday: 4, first: 2, last: 2 },
  { key: 'theater', module: 'Theater', teacher: 'Daniel Ryser', weekday: 4, first: 4, last: 5 },
  { key: 'recht', module: 'Deutsch: Rechtschreibung', teacher: 'Petra Lang', weekday: 5, first: 1, last: 1 },
  { key: 'klassenrat', module: 'Klassenrat', teacher: 'Lukas Meier', weekday: 5, first: 2, last: 2 },
];

/** The further offerings the planner steps look at: Tue W3 and Mon W4–W5 (UJ-15 precondition 2). */
/** The keys of Nora's 13 picks, in the order of UJ-02's fixture table. */
export const NORA_PICKS: readonly string[] = NORAS.map((o) => o.key);

const OTHERS: readonly Plan[] = [
  { key: 'geo2', module: 'Geografie: Alpen', teacher: 'Petra Lang', weekday: 2, first: 3, last: 3, group: 'G2' },
  { key: 'handarbeit', module: 'Handarbeit', teacher: 'Ruth Ammann', weekday: 2, first: 3, last: 3, max: 10 },
  { key: 'lernzeit', module: 'Lernzeit', teacher: 'Lukas Meier', weekday: 2, first: 3, last: 3 },
  { key: 'sport', module: 'Sport: Ballspiele', teacher: 'Ruth Ammann', weekday: 1, first: 4, last: 5 },
];

/** Modules the seed's catalog lacks: title, subject ("" for none), kind, weekly hours in tenths. */
const NEW_MODULES: readonly [string, string, ModuleKind, number][] = [
  ['Chor', 'Musik', ModuleKind.MODULE_KIND_GUIDED, 10],
  ['Klassenrat', '', ModuleKind.MODULE_KIND_GUIDED, 10],
  ['Handarbeit', '', ModuleKind.MODULE_KIND_GUIDED, 10],
  ['Lernzeit', '', ModuleKind.MODULE_KIND_STUDY_TIME, 0],
  ['Sport: Ballspiele', 'Sport', ModuleKind.MODULE_KIND_GUIDED, 20],
];

export interface PlannerWorld {
  /** The ID of Epoch 2. */
  epoch: string;
  /** The offering IDs by key of the tables above (`mathe`, `chor`, `handarbeit`, `sport` …). */
  offerings: Record<string, string>;
}

const catalog = CatalogServiceDefinition;
const modules = ModuleServiceDefinition;
const settings = SettingsServiceDefinition;
const plans = PlanServiceDefinition;

/**
 * Writes the preconditions as the school admin: the subject colours, the missing modules and every
 * offering of both tables, released. `admin` is a raw client of a page that used the session of karin.
 */
export async function plannerWorld(admin: RawRpc): Promise<PlannerWorld> {
  const read = async () =>
    (await firstValueFrom(admin.transport.request(settings, settings.methods.getSchoolSettings, {}))).settings!;
  // UJ-15 precondition 5: Werken orange and Mathematik blue.
  for (const [subject, colour] of [
    ['Werken', 2],
    ['Mathematik', 8],
  ] as const) {
    const now = await read();
    await firstValueFrom(
      admin.transport.request(settings, settings.methods.setSubjectColour, {
        idempotencyKey: crypto.randomUUID(),
        expectedVersion: now.version,
        subjectId: now.subjects.find((s) => s.name === subject)!.id,
        colour,
      }),
    );
  }
  // The subject Musik of the module Chor (UJ-15.S5: "musik" finds Chor by its subject).
  const opened = await read();
  await firstValueFrom(
    admin.transport.request(settings, settings.methods.saveSchoolSettings, {
      idempotencyKey: crypto.randomUUID(),
      expectedVersion: opened.version,
      section: {
        $case: 'subjects',
        subjects: {
          subjects: [...opened.subjects, { id: '', name: 'Musik', prefix: 'MUS', inUse: false, uses: 0, colour: 0 }],
        },
      },
    }),
  );
  return addOfferings(admin, NEW_MODULES, [...NORAS, ...OTHERS]);
}

/**
 * Writes modules the catalog lacks and the offerings of Epoch 2 for them and for the modules it has,
 * each released, as the school admin.
 */
async function addOfferings(
  admin: RawRpc,
  newModules: readonly [string, string, ModuleKind, number][],
  plan: readonly Plan[],
): Promise<PlannerWorld> {
  const subjects = (await firstValueFrom(admin.transport.request(settings, settings.methods.getSchoolSettings, {})))
    .settings!.subjects;
  const list = () =>
    firstValueFrom(
      admin.transport.request(modules, modules.methods.listAllModules, { archived: false, applyScope: false }),
    );
  // A module a test wrote before as its author stays hers.
  const known = new Set((await list()).modules.map((m) => m.title));
  for (const [title, subject, kind, workloadTenths] of newModules.filter(([t]) => !known.has(t))) {
    await firstValueFrom(
      admin.transport.request(modules, modules.methods.createModule, {
        idempotencyKey: crypto.randomUUID(),
        fields: {
          title,
          subjectId: subjects.find((s) => s.name === subject)?.id ?? '',
          kind,
          workloadTenths,
          description: `${title}: der Inhalt des Moduls.`,
          completionCriteria: '',
          learningGoals: [],
          additionalInfo: '',
          typeLabel: '',
          typeBuiltin: false,
          code: '',
        },
      }),
    );
  }
  const all = (await list()).modules;
  const mine = await firstValueFrom(admin.transport.request(catalog, catalog.methods.listMyOfferings, {}));
  const epoch = mine.epochs.find((e) => e.number === 2)!.id;
  const offerings: Record<string, string> = {};
  for (const o of plan) {
    const created = await firstValueFrom(
      admin.transport.request(catalog, catalog.methods.createOffering, {
        idempotencyKey: crypto.randomUUID(),
        moduleId: all.find((m) => m.title === o.module)!.id,
        teacherId: mine.teachers.find((t) => t.name === o.teacher)!.userId,
        fields: OfferingFields.fromPartial({
          epochId: epoch,
          noFixedTime: o.weekday === 0,
          weekday: o.weekday,
          firstWindow: o.first,
          lastWindow: o.last,
          groupLabel: o.group ?? '',
          maxParticipants: o.max ?? 0,
        }),
      }),
    );
    await firstValueFrom(
      admin.transport.request(catalog, catalog.methods.releaseOffering, {
        idempotencyKey: crypto.randomUUID(),
        offeringId: created.offering!.id,
        overrideReason: '',
      }),
    );
    offerings[o.key] = created.offering!.id;
  }
  return { epoch, offerings };
}

/** The further modules and offerings of UJ-15's precondition 2 that the search list looks at. */
const SEARCH_MODULES: readonly [string, string, ModuleKind, number][] = [
  ['Kochen', '', ModuleKind.MODULE_KIND_GUIDED, 10],
  ['Bewegung und Entspannung', 'Sport', ModuleKind.MODULE_KIND_GUIDED, 10],
  ['Mathematik: Gleichungen', 'Mathematik', ModuleKind.MODULE_KIND_GUIDED_TASKS, 15],
  ['Robotik-Labor', 'Technik', ModuleKind.MODULE_KIND_GUIDED, 10],
  ['Lesetagebuch', 'Deutsch', ModuleKind.MODULE_KIND_TASKS, 10],
  ['Lesecafé', '', ModuleKind.MODULE_KIND_GUIDED, 10],
];

const SEARCH_OFFERINGS: readonly Plan[] = [
  { key: 'kochen', module: 'Kochen', teacher: 'Ruth Ammann', weekday: 1, first: 2, last: 2, max: 8 },
  { key: 'bewegung', module: 'Bewegung und Entspannung', teacher: 'Daniel Ryser', weekday: 1, first: 5, last: 5 },
  { key: 'gleichungen', module: 'Mathematik: Gleichungen', teacher: 'Simon Hunziker', weekday: 1, first: 5, last: 5 },
  { key: 'robotik', module: 'Robotik-Labor', teacher: 'Simon Hunziker', weekday: 2, first: 4, last: 4, max: 8 },
  { key: 'lesetagebuch', module: 'Lesetagebuch', teacher: 'Petra Lang', weekday: 0, first: 0, last: 0 },
  { key: 'lesecafe', module: 'Lesecafé', teacher: 'Ruth Ammann', weekday: 5, first: 2, last: 2 },
];

/** The keys of the released Epoch 2 offerings that run on a weekday (1 Monday), of every table of this file. */
export function keysOn(weekday: number): string[] {
  return [...NORAS, ...OTHERS, ...SEARCH_OFFERINGS].filter((o) => o.weekday === weekday).map((o) => o.key);
}

/** The world of the planner and the further offerings the search list looks at (UJ-15.S5–S8). */
export async function searchWorld(admin: RawRpc): Promise<PlannerWorld> {
  const world = await plannerWorld(admin);
  const more = await addOfferings(admin, SEARCH_MODULES, SEARCH_OFFERINGS);
  return { epoch: world.epoch, offerings: { ...world.offerings, ...more.offerings } };
}

/** Eleven students ask for a place in Robotik-Labor (max. 8), the first five also in Kochen (UJ-15.S8). */
export async function requestPlaces(
  newPage: () => Promise<Page>,
  server: Server,
  mail: Mail,
  world: PlannerWorld,
): Promise<void> {
  const others = seed.roster.students.filter((s) => s.email && !s.persona && s.status === 'ACTIVE').slice(0, 11);
  for (const [i, student] of others.entries()) {
    const page = await newPage();
    await signInByLink(page, server, mail, student.email);
    await enrolAll(page, server, [world.offerings['robotik']!, ...(i < 5 ? [world.offerings['kochen']!] : [])]);
  }
}

/** Picks the offerings for the person of the page, one after the other. */
export async function enrolAll(page: Page, server: Server, offeringIds: readonly string[]): Promise<void> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    for (const offeringId of offeringIds) {
      await firstValueFrom(
        rpc.transport.request(plans, plans.methods.enrol, {
          idempotencyKey: crypto.randomUUID(),
          studentId: '',
          offeringId,
          replaceEnrolmentId: '',
          studentNote: '',
          alternativeOfferingId: '',
          trial: false,
        }),
      );
    }
  } finally {
    rpc.close();
  }
}

/**
 * Nora (UP-03) is invited by the school admin (the office's page) and accepts her invitation in her own
 * context: from then on she has an account that is active, as the journeys assume.
 */
export async function noraAccepts(office: Page, page: Page, server: Server, mail: Mail): Promise<void> {
  const nora = seed.roster.students.find((s) => s.persona === seed.people.nora.persona)!;
  const people = MasterDataServiceDefinition;
  const rpc = await rawRpc(office.request, server.url);
  try {
    const list = await firstValueFrom(
      rpc.transport.request(people, people.methods.listPeople, {
        kind: PersonKind.PERSON_KIND_STUDENT,
        query: nora.lastName,
        classId: '',
        status: PersonStatus.PERSON_STATUS_UNSPECIFIED,
        limit: 100,
        siteId: '',
      }),
    );
    const id = list.rows.find((r) => r.firstName === nora.firstName && r.lastName === nora.lastName)!.id;
    await firstValueFrom(
      rpc.transport.request(people, people.methods.invitePeople, { idempotencyKey: crypto.randomUUID(), ids: [id] }),
    );
  } finally {
    rpc.close();
  }
  await server.quiesce();
  const [message] = await mail.to(nora.email);
  await page.goto(inviteLinkIn(message!));
  await page.getByTestId('auth.invite.accept').click();
  await page.getByTestId('auth.invite.finish').click();
  await expect(page).toHaveURL('/');
}

/** Nora accepts her invitation and holds the plan of UJ-02's fixture table: 13 modules, 19 WS. */
export async function noraWithHerPlan(
  office: Page,
  page: Page,
  server: Server,
  mail: Mail,
  world: PlannerWorld,
): Promise<void> {
  await noraAccepts(office, page, server, mail);
  await enrolAll(
    page,
    server,
    NORAS.map((o) => world.offerings[o.key]!),
  );
}

/** Eight other students each ask for a place in Handarbeit: *max. 10 · 8 angefragt* (UJ-15 precondition 2). */
export async function eightRequests(
  newPage: () => Promise<Page>,
  server: Server,
  mail: Mail,
  world: PlannerWorld,
): Promise<void> {
  const others = seed.roster.students.filter((s) => s.email && !s.persona && s.status === 'ACTIVE').slice(0, 8);
  for (const student of others) {
    const page = await newPage();
    await signInByLink(page, server, mail, student.email);
    await enrolAll(page, server, [world.offerings['handarbeit']!]);
  }
}

/** The confirmed students of an offering as the grid of Nora's planner counts them (the teacher's participant count). */
export async function participants(page: Page, server: Server, offeringId: string): Promise<number> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const grid = await firstValueFrom(
      rpc.transport.request(plans, plans.methods.getWeekGrid, { studentId: '', epochId: '' }),
    );
    return grid.offerings.find((o) => o.id === offeringId)!.enrolled;
  } finally {
    rpc.close();
  }
}

/** The enrolments of the plan of the person of the page, by offering ID, and the total in tenths of a WS. */
export async function planOf(
  page: Page,
  server: Server,
): Promise<{
  byOffering: Map<
    string,
    {
      id: string;
      status: number;
      trial: boolean;
      studentNote: string;
      warnings: string[];
      alternativeOfferingId: string;
    }
  >;
  totalTenths: number;
}> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const { plan } = await firstValueFrom(
      rpc.transport.request(plans, plans.methods.getPlan, { studentId: '', epochId: '' }),
    );
    return {
      byOffering: new Map(
        plan!.enrolments.map((e) => [
          e.offeringId,
          {
            id: e.id,
            status: e.status,
            trial: e.trial,
            studentNote: e.studentNote,
            warnings: e.warnings,
            alternativeOfferingId: e.alternativeOfferingId,
          },
        ]),
      ),
      totalTenths: plan!.totalTenths,
    };
  } finally {
    rpc.close();
  }
}

/** Opens the offering page of the person of the page. */
export async function openOffering(page: Page, offeringId: string): Promise<void> {
  await page.goto(`/plan/offerings/${offeringId}`);
  await expect(page.getByTestId('info.title')).toBeVisible();
}
