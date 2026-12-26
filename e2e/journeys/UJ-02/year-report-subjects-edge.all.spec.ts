import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { trialIn } from '../../fixtures/exports';
import { type Lesson, addModuleBlock, planLessons } from '../../fixtures/modules-world';
import { noraAccepts } from '../../fixtures/planner';
import type { RawRpc } from '../../fixtures/rpc';
import { NORA_NAME, bySubjects, subjectsWorld } from '../../fixtures/subjects-world';
import { epochOf } from '../../fixtures/warnings';
import { KARIN, LUKAS, WRITING_DAY, enter, fieldOf, onDay, openReport } from '../../fixtures/year-report';

// UJ-02.E96 (slice 6B.6, features learning and epochs, board YearReport; REQ-CUST-ACAD-077): what counts as a module of a subject, a subject with a block of
// its own, a module without a subject, and a field whose last module is gone.

const nora = [NORA_NAME];
const of = (title: string, subject: string, teacher: string, epochs: number[], more: Partial<Lesson> = {}): Lesson => ({
  title,
  subject,
  teacher,
  epochs,
  students: nora,
  ...more,
});

async function addMusic(admin: RawRpc): Promise<void> {
  const svc = SettingsServiceDefinition;
  const { settings } = await firstValueFrom(admin.transport.request(svc, svc.methods.getSchoolSettings, {}));
  await firstValueFrom(
    admin.transport.request(svc, svc.methods.saveSchoolSettings, {
      idempotencyKey: crypto.randomUUID(),
      expectedVersion: settings!.version,
      section: {
        $case: 'subjects',
        subjects: {
          subjects: [...settings!.subjects, { id: '', name: 'Musik', prefix: 'MUS', inUse: false, uses: 0, colour: 0 }],
        },
      },
    }),
  );
}

/** The school admin takes Nora out of an offering. */
async function takeOut(admin: RawRpc, studentId: string, epoch: number, offeringId: string): Promise<void> {
  const plans = PlanServiceDefinition;
  const epochId = (await epochOf(admin, epoch)).id;
  const { plan } = await firstValueFrom(admin.transport.request(plans, plans.methods.getPlan, { studentId, epochId }));
  const mine = plan!.enrolments.find((e) => e.offeringId === offeringId)!;
  await firstValueFrom(
    admin.transport.request(plans, plans.methods.withdraw, {
      idempotencyKey: crypto.randomUUID(),
      studentId,
      enrolmentId: mine.id,
      sendRequest: false,
      requestReason: '',
      overrideReason: 'Sie wechselt.',
    }),
  );
}

test('UJ-02 a withdrawn module and a trial are in no field, a module without a subject and a subject with its own block stand once, and a text stays @UJ-02.E96', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const karin = await newPage();
  const w = await subjectsWorld(
    server,
    karin,
    mail,
    WRITING_DAY,
    [
      of('Algebra', 'Mathematik', 'Lukas Meier', [1]),
      of('Geometrie', 'Mathematik', 'Simon Hunziker', [2]),
      of('Small Talk', 'Englisch', 'Daniel Ryser', [2], { students: [] }),
      of('Fotografie', '', 'Simon Hunziker', [3]),
      of('Chor', 'Musik', 'Petra Lang', [3]),
      of('Karten lesen', 'Geografie', 'Petra Lang', [4]),
    ],
    {
      before: addMusic,
      after: async (admin, x) => {
        await takeOut(admin, x.ids.get(NORA_NAME)!, 2, x.offerings.get('Geometrie 2')!);
        // Only she herself can try a module.
        const hers = await newPage();
        await noraAccepts(karin, hers, server, mail);
        await trialIn(server, hers, x.offerings.get('Small Talk 2')!);
      },
      template: async (admin) => {
        const id = await bySubjects(admin);
        await addModuleBlock(admin, id, 'Musik', 'Musik', 'Rückmeldungen aus den Fächern');
        return id;
      },
    },
  );
  const id = w.ids.get(NORA_NAME)!;
  await enter(page, server, mail, LUKAS);
  await openReport(page, id, NORA_NAME);
  const names = page.locator('[data-e2e="yr.field"]:not([data-name$="Einstiegssatz"])');
  const list = () => names.evaluateAll((all) => all.map((f) => f.getAttribute('data-name')));
  expect(await list()).toEqual([
    'Einleitung',
    'Das Schuljahr im Überblick',
    'Geografie',
    'Mathematik',
    'Weitere Module',
    'Musik',
    'Selbstmodule und Projekte',
  ]);
  await expect((await fieldOf(page, 'Mathematik: Einstiegssatz')).getByTestId('yr.field.shown')).toHaveText(
    `${NORA_NAME.split(' ')[0]!} war in der 1. Epoche im Modul «Algebra».`,
  );
  await expect((await fieldOf(page, 'Weitere Module: Einstiegssatz')).getByTestId('yr.field.shown')).toContainText(
    '«Fotografie»',
  );
  await shot('UJ-02.E96', 'YearReport');

  // She writes in Geografie, whose only module goes then; a module of a new subject comes for Epoch 5.
  const map = await fieldOf(page, 'Geografie');
  await map.getByTestId('yr.field.text').fill('Nora liest Karten.');
  await map.getByTestId('yr.field.text').blur();
  await expect(map.getByTestId('yr.field.text.status')).toHaveText('Gespeichert um 14:02');
  await onDay(server, '2027-06-07T14:10:00+02:00');
  await enter(karin, server, mail, KARIN);
  await withRpc(karin, server, async (admin) => {
    await planLessons(admin, [of('Wetter', 'Naturlehre', 'Petra Lang', [5])], w);
    await takeOut(admin, id, 4, w.offerings.get('Karten lesen 4')!);
  });
  const fresh = page.locator('[data-e2e="yr.field"][data-name="Naturlehre"]');
  await expect(fresh.getByTestId('yr.field.state')).toHaveText('Offen');
  await expect(fresh.getByTestId('yr.field.by')).toHaveText('Zuständig: Petra Lang');
  await expect(map.getByTestId('yr.field.noModule')).toHaveText('Kein Modul mehr gewählt');
  await expect(map.getByTestId('yr.field.text')).toHaveValue('Nora liest Karten.');
  await expect(page.locator('[data-e2e="yr.field"][data-name="Geografie: Einstiegssatz"]')).toHaveCount(0);
  await shot('UJ-02.E96', 'YearReport');
});
