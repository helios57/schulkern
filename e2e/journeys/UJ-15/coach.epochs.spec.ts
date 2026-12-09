import { expect, test } from '../../fixtures';
import { NORA, coachWorld } from '../../fixtures/coach';
import { withRpc } from '../../fixtures/catalog';
import { card } from '../../fixtures/decide';
import { useSession } from '../../fixtures/login';
import { myPlan } from '../../fixtures/warnings';

// UJ-15.S12: a rule not met, *Trotzdem einschreiben* (slice 2C.1, feature epochs, boards Browse,
// OfferingInfo, Planner and CoachPlans). Nora (19 WS, band 22–24) opens Mathematik: Gleichungen (rule
// *Nur nach Absprache*), writes the note and enrols anyway: the enrolment waits for a decision, does not
// count, and her coach Lukas Meier and the offering's teacher Simon Hunziker see it live (slice 2C.2).

test.describe('UJ-15 a rule that is not met', () => {
  test('Nora enrols anyway with a note: Wartet auf Entscheid, the meter stays 19 WS, her coach sees 1 Entscheid offen @UJ-15.S12', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { search: true });
    // Lukas has his list open with Nora's plan.
    await w.lukas.goto('/coachees');
    const noraRow = w.lukas
      .getByTestId('coach.row')
      .filter({ has: w.lukas.getByTestId('coach.row.name').getByText(NORA.name, { exact: true }) });
    await expect(noraRow.getByTestId('coach.row.decisions')).toHaveCount(0);
    // Simon Hunziker, who teaches the module, has his start page open: nothing waits for him yet.
    const simon = await newPage();
    await useSession(simon, 'simon');
    await expect(simon.getByTestId('week.title')).toHaveText('Meine Woche');
    await expect(card(simon, NORA.name)).toHaveCount(0);

    // The search list finds the module; its page warns before the tap.
    await w.nora.goto('/plan/search');
    await w.nora.getByTestId('browse.q').fill('Gleichungen');
    await expect(w.nora.getByTestId('browse.card.title')).toHaveText(['Mathematik: Gleichungen']);
    await shot('UJ-15.S12', 'Browse', w.nora);
    await w.nora.getByTestId('browse.card.title').click();
    await expect(w.nora.getByTestId('info.title')).toHaveText('Mathematik: Gleichungen');
    await expect(w.nora.getByTestId('info.rule.text')).toContainText('Nur nach Absprache');
    await expect(w.nora.getByTestId('info.warning')).toHaveCount(1);
    await expect(w.nora.getByTestId('info.act')).toHaveText('Trotzdem einschreiben');
    await shot('UJ-15.S12', 'OfferingInfo', w.nora);
    await w.nora.getByTestId('info.act').click();
    const note = 'Ich habe mit Herrn Hunziker gesprochen, er ist einverstanden.';
    await w.nora.getByTestId('plan.sheet.note').fill(note);
    await w.nora.getByTestId('plan.sheet.confirm').click();
    await expect(w.nora.getByTestId('info.state')).toHaveText('Wartet auf Entscheid');

    // Saved as PENDING with the warning and the note; the planner marks Mon W5 and the meter stays.
    await w.nora.goto('/plan');
    const monW5 = w.nora.locator('[data-e2e="plan.cell"][data-day="1"][data-window="5"]');
    const waiting = monW5
      .getByTestId('plan.option')
      .filter({ has: w.nora.getByTestId('plan.option.title').getByText('Mathematik: Gleichungen', { exact: true }) });
    await expect(waiting).toHaveAttribute('aria-checked', 'true');
    await expect(waiting.getByTestId('plan.option.chip')).toHaveText('Wartet auf Entscheid');
    await expect(w.nora.getByTestId('plan.ws')).toHaveText('19');
    await expect(w.nora.getByTestId('plan.hint')).toContainText('1,5 WS warten auf Entscheid und zählen noch nicht.');
    await shot('UJ-15.S12', 'Planner', w.nora);
    const saved = await withRpc(w.nora, server, (rpc) => myPlan(rpc));
    const pending = saved.enrolments.find((e) => e.offeringId === w.world.offerings['gleichungen']!)!;
    expect(pending.status).toBe(1);
    expect(pending.warnings).toEqual(['RULE_AGREEMENT']);
    expect(pending.studentNote).toBe(note);
    expect(saved.totalTenths).toBe(190);

    // Her coach sees it live: *1 Entscheid offen*, the choice waiting in her week.
    await expect(noraRow.getByTestId('coach.row.decisions')).toHaveText('1 Entscheid offen');
    await noraRow.click();
    await expect(w.lukas.getByTestId('coach.cell.state').filter({ hasText: 'wartet auf Entscheid' })).toHaveCount(1);
    await expect(w.lukas.getByTestId('coach.detail.ws')).toHaveText('19 WS · 14 Module');
    await shot('UJ-15.S12', 'CoachPlans', w.lukas);

    // The enrolment appears live on Simon Hunziker's start page, with the note.
    await expect(card(simon, NORA.name).getByTestId('decide.note')).toHaveText(
      `Notiz von ${NORA.firstName}: «${note}»`,
    );
    await expect(simon.getByTestId('week.todo.decisions').getByTestId('week.todo.title')).toHaveText(
      '1 Einschreibung wartet auf Entscheid',
    );
    await shot('UJ-15.S12', 'TeacherWeek', simon);
  });
});
