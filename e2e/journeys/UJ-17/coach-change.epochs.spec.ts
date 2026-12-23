import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { CoachServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/coach';
import { expect, test } from '../../fixtures';
import { coachWorld, enrolUpTo, submit } from '../../fixtures/coach';
import { ELIN, TIM, enrolWithNote, werken } from '../../fixtures/decide';
import { signIn, signInByLink } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { studentIds } from '../../fixtures/week';

// UJ-17.S53: a coach change moves the plans along (slice 2C.5, feature epochs, boards Classes and CoachPlans).
// The day is the journey's, 2026-10-06. Lukas Meier (UP-04) coaches Lara Wenger, who has submitted a plan,
// and Tim Aebi, whose enrolment in *Werken* waits for a decision; Petra Lang is the class teacher of both. The office
// (UP-09) moves them to Petra Lang while both coaches have their list open.

const lara = seed.roster.students.find((s) => s.externalId === seed.roster.cast.lara)!;
const petra = seed.roster.staff.find((s) => s.name === 'Petra Lang')!;
const row = (page: Page, name: string) =>
  page.getByTestId('coach.row').filter({ has: page.getByTestId('coach.row.name').getByText(name, { exact: true }) });

test.describe('UJ-17 a coach change and the plans', () => {
  test('Lara and Tim leave Lukas’ list and appear on Petra’s with their plan and decision; Lukas gets PERMISSION_DENIED @UJ-17.S53', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    const admin = await rawRpc(w.office.request, server.url);
    let werkenId: string;
    try {
      werkenId = await werken(admin);
    } finally {
      admin.close();
    }
    const [laraPage, timPage, petraPage] = await Promise.all([newPage(), newPage(), newPage()]);
    await Promise.all([
      signInByLink(laraPage, server, mail, lara.email),
      signInByLink(timPage, server, mail, TIM.email),
      signIn(petraPage, server, mail, petra.email),
    ]);
    await enrolUpTo(laraPage, server, [w.world.offerings['mathe']!], 15);
    await submit(laraPage, server);
    await enrolWithNote(timPage, server, werkenId, 'Ich möchte gern Holz bearbeiten.');

    // Both coaches have their list open: Lukas coaches ten students, Petra her own and, after the move, two more.
    await w.lukas.goto('/coachees');
    await petraPage.goto('/coachees');
    await expect(row(w.lukas, lara.name)).toHaveCount(1);
    await expect(row(w.lukas, TIM.name).getByTestId('coach.row.decisions')).toHaveText('1 Entscheid offen');
    // Petra's list is read once it is shown: a count taken before the answer of the list would be zero.
    await expect(petraPage.getByTestId('coach.row').first()).toBeVisible();
    const his = await w.lukas.getByTestId('coach.row').count();
    const hers = await petraPage.getByTestId('coach.row').count();
    expect(his).toBe(10);
    await expect(row(petraPage, lara.name)).toHaveCount(0);
    await shot('UJ-17.S53', 'CoachPlans', petraPage);

    // The office moves them (as the page of Klassen und Coaches does).
    const rpc = await rawRpc(w.office.request, server.url);
    const people = MasterDataServiceDefinition;
    let ids: Map<string, string>;
    try {
      ids = await studentIds(rpc);
      const coaching = await firstValueFrom(rpc.transport.request(people, people.methods.getCoaching, { siteId: '' }));
      await firstValueFrom(
        rpc.transport.request(people, people.methods.moveCoachees, {
          idempotencyKey: crypto.randomUUID(),
          studentIds: [ids.get(lara.name)!, ids.get(TIM.name)!],
          coachUserId: coaching.coaches.find((c) => c.name === petra.name)!.userId,
          message: '',
          undoable: false,
        }),
      );
    } finally {
      rpc.close();
    }

    // Live: both leave Lukas' list and appear on Petra's with their plan and the open decision.
    await expect(w.lukas.getByTestId('coach.row')).toHaveCount(his - 2);
    await expect(row(w.lukas, lara.name)).toHaveCount(0);
    await expect(row(w.lukas, TIM.name)).toHaveCount(0);
    await expect(petraPage.getByTestId('coach.row')).toHaveCount(hers + 2);
    await expect(row(petraPage, lara.name).getByTestId('coach.row.state')).toHaveText('Eingereicht');
    await expect(row(petraPage, TIM.name).getByTestId('coach.row.decisions')).toHaveText('1 Entscheid offen');
    await row(petraPage, TIM.name).click();
    await expect(petraPage.getByTestId('coach.decisions')).toContainText('Werken');
    await shot('UJ-17.S53', 'CoachPlans', petraPage);
    await w.office.goto('/people/classes');
    await shot('UJ-17.S53', 'Classes', w.office);

    // Lukas' next request for their plans is refused; Elin Bucher, still his coachee, is not.
    const lukas = await rawRpc(w.lukas.request, server.url);
    const coach = CoachServiceDefinition;
    try {
      for (const student of [lara.name, TIM.name]) {
        const refused = await firstValueFrom(
          lukas.transport.request(coach, coach.methods.getCoacheePlan, { studentId: ids.get(student)!, epochId: '' }),
        ).then(
          () => undefined,
          (error: { code: number }) => error.code,
        );
        expect(refused, student).toBe(GrpcStatus.PERMISSION_DENIED);
      }
      const kept = await firstValueFrom(
        lukas.transport.request(coach, coach.methods.getCoacheePlan, { studentId: ids.get(ELIN.name)!, epochId: '' }),
      );
      expect(kept.firstName).toBe(ELIN.firstName);
    } finally {
      lukas.close();
    }
  });
});
