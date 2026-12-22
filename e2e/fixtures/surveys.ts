import { type Locator, type Page, expect, request } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { EnrolmentAdminServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/enrolments';
import { ModuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import {
  type AnswerSurveyRequest,
  SurveyKind,
  SurveyServiceDefinition,
} from '../../frontend/src/gen/schulkern/epochs/v1/surveys';
import { withRpc } from './catalog';
import { drawn } from './completions';
import { trialIn } from './exports';
import type { Server } from './harness';
import { signInByLink, useSession } from './login';
import type { Mail } from './mail';
import { JOURNEY_DAY, NORA_PICKS, plannerWorld } from './planner';
import type { RawRpc } from './rpc';
import { seed } from './seed';
import { createModule, epochOf, offer } from './warnings';
import { enrolAllFor, studentIds } from './week';

/**
 * The preconditions of the survey steps of UJ-19 (precondition 4; slice 2H.1) as a test writes them through the domain services on
 * 2026-10-06: the 13 offerings of Nora's plan, *Töpfern* (Ruth Ammann) and *Lernzeit*; every student but Luca Bianchi, Ben Aeschlimann and
 * Lia Bachmann is confirmed in at least one offering of Epoch 2 (52), 11 in *Holzwerkstatt II*, 3 in *Töpfern*; with `trial` Tim Aebi also
 * holds a trial there. It is then the first day of the closing week, 2026-12-14.
 */
export const SURVEY_DAY = '2026-12-14T09:00:00+01:00';
export const REMINDER_DAY = '2026-12-16T09:00:00+01:00';
/** The day after the last one: the survey has closed. */
export const CLOSED_DAY = '2026-12-19T09:00:00+01:00';

const service = SurveyServiceDefinition;
const NOT_ASKED = ['Luca Bianchi', 'Ben Aeschlimann', 'Lia Bachmann'];

export interface SurveyWorld {
  epoch: string;
  /** The offering IDs by key of the planner's tables, and `toepfern`. */
  offerings: Record<string, string>;
  ids: Map<string, string>;
  /** The names of the ten others of *Holzwerkstatt II*, and of the three of *Töpfern*. */
  holz: string[];
  toepfern: string[];
}

export async function surveyWorld(
  server: Server,
  office: Page,
  trial?: { tim: Page; mail: Mail },
): Promise<SurveyWorld> {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  await useSession(office, 'karin');
  const world = await withRpc(office, server, async (admin) => {
    const { epoch, offerings } = await plannerWorld(admin);
    const module = await createModule(admin, 'Töpfern', 'Gestalten', ModuleKind.MODULE_KIND_GUIDED, 10);
    offerings['toepfern'] = await offer(admin, module, 'Ruth Ammann', {
      epochId: epoch,
      weekday: 3,
      firstWindow: 1,
      lastWindow: 1,
    });
    const ids = await studentIds(admin);
    const id = (name: string) => ids.get(name)!;
    const nora = seed.roster.students.find((s) => s.persona === seed.people.nora.persona)!.name;
    const asked = seed.roster.students.map((s) => s.name).filter((n) => n !== nora && !NOT_ASKED.includes(n));
    // Who answers in the tests has an active account: students with a login. Two of them answer for *Töpfern*.
    const active = seed.roster.students
      .filter((s) => s.email && !s.persona && s.status === 'ACTIVE' && s.name !== 'Tim Aebi')
      .map((s) => s.name);
    const holz = active.slice(0, 10);
    const toepfern = active.slice(10, 13);
    await enrolMany(admin, offerings['geo1']!, asked.map(id));
    await enrolMany(admin, offerings['holz']!, holz.map(id));
    await enrolMany(admin, offerings['toepfern']!, toepfern.map(id));
    await enrolAllFor(
      admin,
      [...NORA_PICKS, 'lernzeit'].map((key) => [id(nora), offerings[key]!] as const),
    );
    return { epoch, offerings, ids, holz, toepfern };
  });
  if (trial) {
    await server.quiesce();
    await signInByLink(trial.tim, server, trial.mail, seed.roster.students.find((s) => s.name === 'Tim Aebi')!.email);
    await trialIn(server, trial.tim, world.offerings['toepfern']!);
  }
  // The window closes, and the draw confirms the places of *Holzwerkstatt II* (at most 12, all fit).
  await drawn(server, office);
  await server.clock.set(SURVEY_DAY);
  await server.quiesce();
  return world;
}

/** The school admin enrols several students at once; every one of them is confirmed. */
async function enrolMany(admin: RawRpc, offeringId: string, ids: string[]): Promise<void> {
  const enrol = EnrolmentAdminServiceDefinition;
  const answer = await firstValueFrom(
    admin.transport.request(enrol, enrol.methods.enrolStudents, {
      idempotencyKey: crypto.randomUUID(),
      offeringId,
      studentIds: ids,
      overrideReason: 'Schulprojekt',
      preview: false,
    }),
  );
  const saved = answer.results.filter((r) => r.saved).length;
  if (saved !== ids.length) throw new Error(`${saved} of ${ids.length} students were enrolled`);
}

const day = (d: number) => ({ year: 2026, month: 12, day: d });

/** Karin opens the survey of Epoch 2 until 18.12.2026 without the screen; returns its ID. */
export async function openSurvey(
  office: Page,
  server: Server,
  epoch: string,
  kind = SurveyKind.SURVEY_KIND_OFFERING,
): Promise<string> {
  const id = await withRpc(office, server, async (rpc) => {
    const answer = await firstValueFrom(
      rpc.transport.request(service, service.methods.saveSurvey, {
        idempotencyKey: crypto.randomUUID(),
        surveyId: '',
        kind,
        epochId: epoch,
        opensOn: day(14),
        closesOn: day(18),
        rowVersion: 0n,
      }),
    );
    return answer.survey!.id;
  });
  // The neutral emails are out before anybody asks for a sign-in link.
  await server.quiesce();
  return id;
}

/** Sends an answer as the person of the page, without the screen. */
export const answerAs = (
  page: Pick<Page, 'request'>,
  server: Server,
  answer: Pick<AnswerSurveyRequest, 'surveyId'> & Partial<AnswerSurveyRequest>,
): Promise<unknown> =>
  withRpc(page, server, (rpc) =>
    firstValueFrom(
      rpc.transport.request(service, service.methods.answerSurvey, {
        idempotencyKey: crypto.randomUUID(),
        studentId: '',
        offerings: [],
        surroundings: '',
        coachUserId: '',
        statementRatings: [],
        comment: '',
        ...answer,
      }),
    ),
  );

/** The ID of Epoch 2, of a student by the name of the roster, and of the two coaches of UJ-19.S18, as the school admin reads them. */
export const epoch2 = (office: Page, server: Server): Promise<string> =>
  withRpc(office, server, async (rpc) => (await epochOf(rpc, 2)).id);

export const studentId = (office: Page, server: Server, name: string): Promise<string> =>
  withRpc(office, server, async (rpc) => (await studentIds(rpc)).get(name)!);

export const coachIds = (office: Page, server: Server): Promise<{ lukas: string; petra: string }> =>
  withRpc(office, server, async (rpc) => {
    const mine = await firstValueFrom(
      rpc.transport.request(CatalogServiceDefinition, CatalogServiceDefinition.methods.listMyOfferings, {}),
    );
    const id = (name: string) => mine.teachers.find((t) => t.name === name)!.userId;
    return { lukas: id('Lukas Meier'), petra: id('Petra Lang') };
  });

/** Somebody of the roster with an active account answers: herself, or for the child `of`. */
export interface Answerer {
  name: string;
  answer: Partial<AnswerSurveyRequest>;
}

/**
 * Students and guardians with an active account answer without the screen, four at a time: each signs in with her own link on a client
 * of her own, which is no browser, so a dozen of them cost little.
 */
export async function everybodyAnswers(
  server: Server,
  mail: Mail,
  surveyId: string,
  answers: readonly Answerer[],
): Promise<void> {
  const emails = new Map([...seed.roster.students, ...seed.roster.guardians].map((p) => [p.name, p.email]));
  const send = async ({ name, answer }: Answerer) => {
    const client = await request.newContext({ baseURL: server.url });
    try {
      await signInByLink({ request: client }, server, mail, emails.get(name)!);
      await answerAs({ request: client }, server, { surveyId, ...answer });
    } finally {
      await client.dispose();
    }
  };
  for (let i = 0; i < answers.length; i += 4) await Promise.all(answers.slice(i, i + 4).map(send));
}

/**
 * Shows the texts of a language in the settings card. The same fields then hold other texts, drawn together with the pressed button: who
 * types before that types into the texts of the language before.
 */
export async function showLanguage(card: Locator, name: string): Promise<void> {
  const button = card.getByRole('button', { name, exact: true });
  await button.click();
  await expect(button).toHaveAttribute('aria-pressed', 'true');
}
