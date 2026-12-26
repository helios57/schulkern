import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { CoachServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/coach';
import { ModuleServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { EnrolmentStatus, PlanServiceDefinition, PlanState } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { NORA } from '../../fixtures/coach';
import { addGridOf, gridId, setUpLevels, setUpSites } from '../../fixtures/grids';
import { GREEN, saveArten } from '../../fixtures/kinds';
import { signIn, simonEmail } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import {
  BEN_NAME,
  SOFIA,
  YARA,
  bensPlan,
  coachCell,
  codeOf,
  newestAudit,
  noticeCount,
  readPlan,
  showDay,
  sofiaWorld,
  sofiasExtras,
  yaraWorld,
} from '../../fixtures/weekplans';

// UJ-16.S30, S31, E21, E22: the week plans of every epoch for the coach and of every student for every teacher
// (slice 2D.9, feature epochs, boards CoachPlans, TeacherWeek and TeacherModule). Reading changes nothing and
// tells nobody; only the coach of today and the school admin act on a plan.

const coach = CoachServiceDefinition;
const plans = PlanServiceDefinition;

/** The row of a coachee by name. */
const row = (page: Page, name: string) =>
  page.getByTestId('coach.row').filter({ has: page.getByTestId('coach.row.name').getByText(name, { exact: true }) });

/** *Alle Coachees*: the way back to the list on a phone, where the plan is a view of its own. */
async function backToList(page: Page): Promise<void> {
  const back = page.getByTestId('coach.back');
  if (await back.isVisible()) await back.click();
}

/** Picks an epoch in the epoch choice by its label. */
async function pickEpoch(page: Page, label: string): Promise<void> {
  await page.getByTestId('coach.epoch').selectOption({ label });
}

/** Asserts the read-only view: no action of the coach at all. */
async function noActions(page: Page): Promise<void> {
  await expect(page.getByTestId('coach.detail.readonly')).toHaveText('Nur lesen');
  for (const id of ['coach.confirm', 'coach.send', 'coach.bands', 'coach.enrol', 'coach.note', 'coach.self.open'])
    await expect(page.getByTestId(id), id).toHaveCount(0);
}

test.describe('UJ-16 the week plans of every epoch and of every student', () => {
  test('the coach picks Epoche 1, 3 and 2: Yara’s confirmed plan with the actions, Nora without a plan, the choice after a reload @UJ-16.S30 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await yaraWorld(server, mail, newPage);
    const lukasNotices = await noticeCount(w.lukas, server);
    const yaraNotices = await noticeCount(w.yara, server);
    // The school gave the kind of *Kochen* the Art *Werkstatt* in green on the Standardraster (UJ-17.S70; slice 2D.11).
    const admin0 = await rawRpc(w.office.request, server.url);
    try {
      const modules = ModuleServiceDefinition;
      const kochen = (
        await firstValueFrom(
          admin0.transport.request(modules, modules.methods.listAllModules, { archived: false, applyScope: false }),
        )
      ).modules.find((m) => m.title === 'Kochen')!;
      await saveArten(admin0, await gridId(admin0, seed.grids.defaultName), [
        { label: 'Werkstatt', kind: kochen.kind, colour: GREEN },
      ]);
    } finally {
      admin0.close();
    }
    await w.lukas.goto('/coachees');
    const choice = w.lukas.getByTestId('coach.epoch');
    await expect(choice.locator('option')).toHaveText([
      'Epoche 1 · 2026/27 · vorbei',
      'Epoche 2 · 2026/27',
      'Epoche 3 · 2026/27',
      'Epoche 4 · 2026/27',
      'Epoche 5 · 2026/27',
    ]);

    // Epoche 1: his eleven coachees with their Epoch 1 states; Yara's confirmed week with the coach's actions.
    await pickEpoch(w.lukas, 'Epoche 1 · 2026/27 · vorbei');
    await expect(w.lukas.getByTestId('coach.over')).toContainText('Epoche 1');
    await expect(w.lukas.getByTestId('coach.row')).toHaveCount(11);
    await expect(row(w.lukas, YARA.name).getByTestId('coach.row.state')).toHaveText('Bestätigt');
    await expect(row(w.lukas, NORA.name).getByTestId('coach.row.state')).toHaveText('Ohne Plan');
    await expect(w.lukas.getByTestId('coach.count.ok')).toHaveText('1 bestätigt');
    await shot('UJ-16.S30', 'CoachPlans', w.lukas);
    await row(w.lukas, YARA.name).click();
    await expect(w.lukas.getByTestId('coach.detail.name')).toHaveText(YARA.name);
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    await expect(w.lukas.getByTestId('coach.detail.by')).toHaveText('Bestätigt von Petra Lang');
    await expect(coachCell(w.lukas, 1, 2).getByTestId('coach.cell.title')).toHaveText('Kochen');
    // Its Art and the colour of the Art are drawn in the plan (UJ-15.S39, slice 2D.11).
    await expect(coachCell(w.lukas, 1, 2).getByTestId('coach.cell.art')).toHaveText('Werkstatt');
    await expect(coachCell(w.lukas, 1, 2).getByTestId('coach.cell.slot')).toHaveAttribute('data-colour', String(GREEN));
    await expect(coachCell(w.lukas, 2, 2).getByTestId('coach.cell.title')).toHaveText('Geografie: Alpen · G1');
    await expect(w.lukas.getByTestId('coach.send')).toHaveText(`Zurückgeben an ${YARA.firstName}`);
    // An epoch that is over keeps its target.
    await expect(w.lukas.getByTestId('coach.band.over')).toBeVisible();
    await expect(w.lukas.getByTestId('coach.bands')).toHaveCount(0);
    await expect(w.lukas.getByTestId('coach.enrol')).toHaveText(`Für ${YARA.firstName} einschreiben`);
    await expect(w.lukas.getByTestId('coach.detail.readonly')).toHaveCount(0);
    await expect(w.lukas).toHaveURL(new RegExp(`epoch=${w.epoch1}`));
    await shot('UJ-16.S30', 'CoachPlans', w.lukas);

    // Epoche 3 has not started: Nora reads «Noch kein Plan».
    await backToList(w.lukas);
    await pickEpoch(w.lukas, 'Epoche 3 · 2026/27');
    await expect(row(w.lukas, NORA.name).getByTestId('coach.row.state')).toHaveText('Noch kein Plan');
    await row(w.lukas, NORA.name).click();
    await expect(w.lukas.getByTestId('coach.detail.name')).toHaveText(NORA.name);
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Noch kein Plan');

    // Epoche 2 shows the plans as in UJ-16.S2 (Yara has none there); the reload keeps the choice.
    await backToList(w.lukas);
    await pickEpoch(w.lukas, 'Epoche 2 · 2026/27');
    await expect(w.lukas.getByTestId('coach.count.sub')).toHaveText('2 eingereicht');
    await expect(row(w.lukas, NORA.name).getByTestId('coach.row.state')).toHaveText('Eingereicht');
    await expect(row(w.lukas, YARA.name).getByTestId('coach.row.state')).toHaveText('Ohne Plan');
    await w.lukas.reload();
    await expect(w.lukas.getByTestId('coach.over')).toContainText('Epoche 2');
    await expect(w.lukas.getByTestId('coach.epoch').locator('option:checked')).toHaveText('Epoche 2 · 2026/27');
    await shot('UJ-16.S30', 'CoachPlans', w.lukas);

    // A child on another grid (slice 2D.10): with a grid of its own for the Oberstufe at her site, Nora's submitted plan
    // draws that grid, three windows a day; her offerings of the Standardraster stand by their real times.
    const admin = await rawRpc(w.office.request, server.url);
    try {
      await setUpSites(admin);
      await setUpLevels(admin);
      await addGridOf(admin, seed.grids.oberstufe);
    } finally {
      admin.close();
    }
    await server.quiesce();
    await row(w.lukas, NORA.name).click();
    await expect(w.lukas.getByTestId('coach.detail.name')).toHaveText(NORA.name);
    await expect(w.lukas.getByTestId('coach.gridName')).toHaveText(`Zeitraster: ${seed.grids.oberstufe.name}`);
    await showDay(w.lukas, 4);
    await expect(coachCell(w.lukas, 4, 3)).toBeVisible();
    await expect(coachCell(w.lukas, 4, 4)).toHaveCount(0);
    await shot('UJ-16.S30', 'CoachPlans', w.lukas);

    // Nobody is notified.
    await server.quiesce();
    expect(await noticeCount(w.lukas, server)).toBe(lukasNotices);
    expect(await noticeCount(w.yara, server)).toBe(yaraNotices);
  });

  test('Lukas opens Sofia’s plan from Holzwerkstatt II and Ben’s from the search, read-only; Simon’s confirmation shows live @UJ-16.S31 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await sofiaWorld(server, mail, newPage, { drawn: true });
    await bensPlan(w, server);
    await server.quiesce();
    const notices = {
      lukas: await noticeCount(w.lukas, server),
      sofia: await noticeCount(w.sofia, server),
    };
    const audit = await newestAudit(w.office);

    // Holzwerkstatt II → Teilnehmende → Epochenplan in Sofia's row.
    await w.lukas.goto(`/modules/offering/${w.world.offerings['holz']}`);
    const participant = w.lukas
      .getByTestId('tm.participant')
      .filter({ has: w.lukas.getByTestId('tm.participant.name').getByText(SOFIA.name, { exact: true }) });
    await expect(participant.getByTestId('tm.participant.weekplan')).toHaveText('Epochenplan');
    const box = await participant.getByTestId('tm.participant.weekplan').boundingBox();
    expect(box!.height).toBeGreaterThanOrEqual(44);
    await shot('UJ-16.S31', 'TeacherModule', w.lukas);
    await participant.getByTestId('tm.participant.weekplan').click();

    // Her plan as her coach sees it, without actions.
    await expect(w.lukas.getByTestId('coach.detail.name')).toHaveText(SOFIA.name);
    await expect(w.lukas.getByTestId('coach.detail.class')).toHaveText('OS 8/9 · Coach Simon Hunziker');
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Eingereicht');
    await expect(w.lukas.getByTestId('coach.detail.band')).toContainText('Ziel');
    await expect(w.lukas.getByTestId('coach.hint.text')).toContainText('Wochenstunden');
    await expect(w.lukas.getByTestId('coach.epoch').locator('option:checked')).toHaveText('Epoche 2 · 2026/27');
    await noActions(w.lukas);
    await showDay(w.lukas, 2);
    const holz = coachCell(w.lukas, 2, 4).getByTestId('coach.cell.slot');
    await expect(holz.getByTestId('coach.cell.title')).toHaveText('Holzwerkstatt II');
    await expect(holz.getByTestId('coach.cell.state')).toHaveText('bestätigt');
    await expect(holz.getByTestId('coach.cell.meta')).toContainText('13:30–15:45');
    await expect(holz.getByTestId('coach.cell.meta')).toContainText('Lukas Meier');
    await showDay(w.lukas, 3);
    await expect(coachCell(w.lukas, 3, 3).getByTestId('coach.cell.fixed')).toHaveText('Coaching');
    await shot('UJ-16.S31', 'CoachPlans', w.lukas);

    // Reading Sofia's plan wrote no audit row either: the trail is as before Simon acts.
    expect(audit).not.toBe('');
    expect(await newestAudit(w.office)).toBe(audit);

    // Simon Hunziker confirms in the interface (his own page); the state changes live in Lukas' view.
    await w.simon.goto(`/coachees?student=${w.sofiaId}`);
    await expect(w.simon.getByTestId('coach.detail.name')).toHaveText(SOFIA.name);
    await expect(w.simon.getByTestId('coach.confirm')).toHaveText('Trotzdem bestätigen');
    await w.simon.getByTestId('coach.reason').fill('Im Coaching besprochen');
    await w.simon.getByTestId('coach.confirm').click();
    await expect(w.simon.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    await expect(w.lukas.getByTestId('coach.detail.by')).toHaveText('Bestätigt von Simon Hunziker');
    const afterConfirm = await newestAudit(w.office);
    const sofiaAfterConfirm = await noticeCount(w.sofia, server);
    expect(sofiaAfterConfirm).toBeGreaterThan(notices.sofia);

    // Start → Epochenplan ansehen → «Ben»: name and class only; his confirmed plan.
    await w.lukas.goto('/');
    await w.lukas.getByTestId('week.find.input').fill('Ben');
    const hit = w.lukas.getByTestId('week.find.hit').filter({ hasText: BEN_NAME });
    await expect(hit).toHaveText(`${BEN_NAME} · 5./6. Klasse`);
    await shot('UJ-16.S31', 'TeacherWeek', w.lukas);
    await hit.click();
    await expect(w.lukas.getByTestId('coach.detail.name')).toHaveText(BEN_NAME);
    await expect(w.lukas.getByTestId('coach.detail.class')).toHaveText('5./6. Klasse · Coach Daniel Ryser');
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    await noActions(w.lukas);
    await showDay(w.lukas, 3);
    const chor = coachCell(w.lukas, 3, 2).getByTestId('coach.cell.slot');
    await expect(chor.getByTestId('coach.cell.title')).toHaveText('Chor');
    await expect(chor.getByTestId('coach.cell.meta')).toContainText('Miriam Hofer');
    await expect(chor.getByTestId('coach.cell.state')).toHaveText('bestätigt');
    await expect(coachCell(w.lukas, 3, 3).getByTestId('coach.cell.fixed')).toHaveText('Coaching');
    await showDay(w.lukas, 5);
    await expect(coachCell(w.lukas, 5, 3).getByTestId('coach.cell.fixed')).toHaveText('Coaching');
    await showDay(w.lukas, 2);
    const flight = coachCell(w.lukas, 2, 3).getByTestId('coach.cell.self');
    await expect(flight.getByTestId('coach.cell.title')).toHaveText('Modellflug');
    await expect(flight.getByTestId('coach.cell.meta')).toHaveText('Selbstmodul · 11:00–12:00');
    await shot('UJ-16.S31', 'CoachPlans', w.lukas);

    // Reading told nobody and wrote no audit row.
    await server.quiesce();
    expect(await noticeCount(w.lukas, server)).toBe(notices.lukas);
    expect(await noticeCount(w.sofia, server)).toBe(sofiaAfterConfirm);
    expect(await newestAudit(w.office)).toBe(afterConfirm);
  });

  test('Petra, Yara’s former coach, reads the Epoch 1 plan without actions; her commands and Simon’s are refused @UJ-16.E21', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await yaraWorld(server, mail, newPage);
    const simon = await newPage();
    await signIn(simon, server, mail, simonEmail());
    await server.quiesce();
    const people = { yara: w.yara, lukas: w.lukas, petra: w.petra, simon };
    const counts = async () =>
      Object.fromEntries(
        await Promise.all(Object.entries(people).map(async ([k, p]) => [k, await noticeCount(p, server)] as const)),
      );
    const before = await counts();

    // Epochenplan ansehen → Yara → Epoche 1: read-only.
    await w.petra.goto('/');
    await w.petra.getByTestId('week.find.input').fill('Yara');
    await w.petra.getByTestId('week.find.hit').filter({ hasText: YARA.name }).click();
    await expect(w.petra.getByTestId('coach.detail.name')).toHaveText(YARA.name);
    await pickEpoch(w.petra, 'Epoche 1 · 2026/27 · vorbei');
    await expect(w.petra.getByTestId('coach.detail.by')).toHaveText('Bestätigt von Petra Lang');
    await expect(w.petra.getByTestId('coach.detail.class')).toHaveText('OS 8/9 · Coach Lukas Meier');
    await expect(coachCell(w.petra, 1, 2).getByTestId('coach.cell.title')).toHaveText('Kochen');
    await noActions(w.petra);
    await shot('UJ-16.E21', 'CoachPlans', w.petra);

    // Raw calls: Petra's ReturnPlan and SetTargetBand, Simon's ConfirmPlan.
    const [petraRpc, simonRpc] = await Promise.all([
      rawRpc(w.petra.request, server.url),
      rawRpc(simon.request, server.url),
    ]);
    try {
      const target = { studentId: w.yaraId, epochId: w.epoch1 };
      const plan = (await readPlan(petraRpc, w.yaraId, w.epoch1)).plan!.view!;
      expect(
        await codeOf(
          firstValueFrom(
            petraRpc.transport.request(coach, coach.methods.returnPlan, {
              idempotencyKey: crypto.randomUUID(),
              ...target,
              note: 'Bitte nochmals ansehen.',
            }),
          ),
        ),
      ).toBe(GrpcStatus.PERMISSION_DENIED);
      expect(
        await codeOf(
          firstValueFrom(
            petraRpc.transport.request(coach, coach.methods.setTargetBand, {
              idempotencyKey: crypto.randomUUID(),
              target: undefined,
              ...target,
              band: plan.band === 3 ? 1 : 3,
            }),
          ),
        ),
      ).toBe(GrpcStatus.PERMISSION_DENIED);
      expect(
        await codeOf(
          firstValueFrom(
            simonRpc.transport.request(coach, coach.methods.confirmPlan, {
              idempotencyKey: crypto.randomUUID(),
              ...target,
              overrideReason: 'Im Coaching besprochen',
              note: '',
            }),
          ),
        ),
      ).toBe(GrpcStatus.PERMISSION_DENIED);
      // The plan stays as Petra confirmed it, with its band.
      const after = await readPlan(petraRpc, w.yaraId, w.epoch1);
      expect(after.plan!.view!.plan!.state).toBe(PlanState.PLAN_STATE_CONFIRMED);
      expect(after.plan!.view!.plan!.confirmedByName).toBe('Petra Lang');
      expect(after.plan!.view!.band).toBe(plan.band);
      expect(after.plan!.view!.plan!.targetMinTenths).toBe(plan.plan!.targetMinTenths);
    } finally {
      petraRpc.close();
      simonRpc.close();
    }
    await server.quiesce();
    expect(await counts()).toEqual(before);
  });

  test('Sofia’s pending Kochen, Gitarre and Lesebegleitung show read-only; Lukas’ commands and other families’ reads are refused @UJ-16.E22', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await sofiaWorld(server, mail, newPage, { mirjam: true });
    const personal = await sofiasExtras(w, server);
    await server.quiesce();
    const people = { sofia: w.sofia, lukas: w.lukas, simon: w.simon };
    const counts = async () =>
      Object.fromEntries(
        await Promise.all(Object.entries(people).map(async ([k, p]) => [k, await noticeCount(p, server)] as const)),
      );
    const before = await counts();

    await w.lukas.goto(`/coachees?student=${w.sofiaId}`);
    await expect(w.lukas.getByTestId('coach.detail.name')).toHaveText(SOFIA.name);
    await noActions(w.lukas);
    const kochen = coachCell(w.lukas, 1, 2)
      .getByTestId('coach.cell.slot')
      .filter({ has: w.lukas.getByTestId('coach.cell.title').getByText('Kochen', { exact: true }) });
    await expect(kochen.getByTestId('coach.cell.state')).toHaveText('wartet auf Entscheid');
    await expect(kochen.getByTestId('coach.cell.note')).toHaveText('«Ich koche gern.»');
    const gitarre = w.lukas.getByTestId('coach.self').filter({ hasText: 'Gitarre' });
    await expect(gitarre.getByTestId('coach.self.state')).toHaveText('Vorschlag');
    const lese = coachCell(w.lukas, 5, 1).getByTestId('coach.cell.slot');
    await expect(lese.getByTestId('coach.cell.title')).toHaveText('Lesebegleitung');
    await expect(lese.getByTestId('coach.cell.state')).toHaveText('bestätigt');
    await expect(lese.getByTestId('coach.cell.meta')).toContainText('Ruth Ammann');
    await shot('UJ-16.E22', 'CoachPlans', w.lukas);

    const lukas = await rawRpc(w.lukas.request, server.url);
    const [nora, mirjam] = await Promise.all([
      rawRpc(w.nora.request, server.url),
      rawRpc(w.mirjam!.request, server.url),
    ]);
    try {
      // The personal offering is in the read-only plan and in his GetWeekGrid of her Epoch 2 week, band and total too.
      const read = await readPlan(lukas, w.sofiaId);
      expect(read.plan!.view!.grid!.offerings.map((o) => o.id)).toContain(personal);
      expect(read.plan!.view!.plan!.enrolments.map((e) => e.offeringId)).toContain(personal);
      // Her pending Kochen carries the warning CLASH (with Geschichte), as the rule saved it.
      const pending = read.plan!.view!.plan!.enrolments.find((e) => e.offeringId === w.world.offerings['kochen']);
      expect(pending!.status).toBe(EnrolmentStatus.ENROLMENT_STATUS_PENDING);
      expect(pending!.warnings).toContain('CLASH');
      // Its weekly hours count in her total (and so against her band): the total is the sum of her confirmed and
      // requested choices, the personal offering included.
      const view = read.plan!.view!;
      const counted = view.plan!.enrolments.filter(
        (e) =>
          !e.trial &&
          (e.status === EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED ||
            e.status === EnrolmentStatus.ENROLMENT_STATUS_REQUESTED),
      );
      const workload = (id: string) => view.grid!.offerings.find((o) => o.id === id)!.workloadTenths;
      expect(counted.map((e) => e.offeringId)).toContain(personal);
      expect(workload(personal)).toBeGreaterThan(0);
      expect(view.plan!.totalTenths).toBe(counted.reduce((sum, e) => sum + workload(e.offeringId), 0));
      const grid = await firstValueFrom(
        lukas.transport.request(plans, plans.methods.getWeekGrid, { studentId: w.sofiaId, epochId: w.world.epoch }),
      );
      expect(grid.offerings.map((o) => o.id)).toContain(personal);

      const handarbeit = w.world.offerings['handarbeit']!;
      const refused = [
        codeOf(
          firstValueFrom(
            lukas.transport.request(coach, coach.methods.confirmPlan, {
              idempotencyKey: crypto.randomUUID(),
              studentId: w.sofiaId,
              epochId: '',
              overrideReason: 'Im Coaching besprochen',
              note: '',
            }),
          ),
        ),
        codeOf(
          firstValueFrom(
            lukas.transport.request(coach, coach.methods.returnPlan, {
              idempotencyKey: crypto.randomUUID(),
              studentId: w.sofiaId,
              epochId: '',
              note: 'Bitte nochmals ansehen.',
            }),
          ),
        ),
        codeOf(
          firstValueFrom(
            lukas.transport.request(plans, plans.methods.enrol, {
              idempotencyKey: crypto.randomUUID(),
              studentId: w.sofiaId,
              offeringId: handarbeit,
              replaceEnrolmentId: '',
              studentNote: '',
              alternativeOfferingId: '',
              trial: false,
            }),
          ),
        ),
        codeOf(readPlan(nora, w.sofiaId)),
        codeOf(readPlan(mirjam, w.sofiaId)),
      ];
      expect(await Promise.all(refused)).toEqual(Array(5).fill(GrpcStatus.PERMISSION_DENIED));
      const after = await readPlan(lukas, w.sofiaId);
      expect(after.plan!.view!.plan!.enrolments.map((e) => e.offeringId)).not.toContain(handarbeit);
      expect(after.plan!.view!.plan!.state).toBe(read.plan!.view!.plan!.state);
      expect(after.plan!.view!.plan!.totalTenths).toBe(read.plan!.view!.plan!.totalTenths);
    } finally {
      lukas.close();
      nora.close();
      mirjam.close();
    }
    await server.quiesce();
    expect(await counts()).toEqual(before);
  });
});
