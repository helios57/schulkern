import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { card, noticeTexts, notices } from '../../fixtures/decide';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, plannerWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { moduleId, myPlan, setRules } from '../../fixtures/warnings';

// UJ-02.E4: a rule that is not met, *Trotzdem einschreiben*, and the teacher's decision (slice 2C.9, feature
// epochs, boards OfferingInfo and TeacherModule). Yara Sommer (OS 8, coach Petra Lang) has not attended
// Holzwerkstatt I, which Holzwerkstatt II (Lukas Meier, Tue W4-W5, max. 12) requires. The day is the journey's,
// 2026-10-06. Her mother Jasmin Sommer has an account; her father is only invited.

const yara = seed.roster.students.find((s) => s.name === 'Yara Sommer')!;
const jasmin = seed.roster.guardians.find((g) => g.name === 'Jasmin Sommer')!;
const petra = seed.roster.staff.find((s) => s.name === 'Petra Lang')!;

test.describe('UJ-02 a rule that is not met', () => {
  test('Yara enrols anyway: pending with RULE_PREREQUISITE, Lukas accepts, REQUESTED with the badge, the family is told, one audit row @UJ-02.E4', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    // Petra Lang signs in first: the offerings made below send her notices, and the sign-in link must be her only new mail.
    const coach = await newPage();
    await signIn(coach, server, mail, petra.email);
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    let holz: string;
    try {
      const world = await plannerWorld(admin);
      holz = world.offerings['holz']!;
      await setRules(admin, await moduleId(admin, 'Holzwerkstatt II'), [
        { requires: await moduleId(admin, 'Holzwerkstatt I') },
      ]);
    } finally {
      admin.close();
    }
    const [page, mother, lukas] = await Promise.all([newPage(), newPage(), newPage()]);
    await Promise.all([
      signInByLink(page, server, mail, yara.email),
      signInByLink(mother, server, mail, jasmin.email),
      useSession(lukas, 'lukas'),
    ]);
    await Promise.all([mother.goto('/plan'), lukas.goto('/'), coach.goto('/coachees')]);
    await mother.getByTestId('plan.child').filter({ hasText: 'Yara' }).click();

    // The page names the unmet rule and warns before the tap.
    await page.goto(`/plan/offerings/${holz}`);
    await expect(page.getByTestId('info.title')).toHaveText('Holzwerkstatt II');
    await expect(page.getByTestId('info.rule.text')).toHaveText('Holzwerkstatt I besucht');
    await expect(page.getByTestId('info.rule.unmet')).toHaveText('Nicht erfüllt');
    await expect(page.getByTestId('info.warning')).toHaveText(['Regel nicht erfüllt: Holzwerkstatt I besucht']);
    await expect(page.getByTestId('info.act')).toHaveText('Trotzdem einschreiben');
    await shot('UJ-02.E4', 'OfferingInfo', page);
    await page.getByTestId('info.act').click();
    await page.getByTestId('plan.sheet.note').fill('habe zu Hause eine Werkbank');
    await page.getByTestId('plan.sheet.confirm').click();

    // Saved as PENDING with the warning; it holds no place and counts as open WS in her plan.
    await expect(page.getByTestId('info.state')).toHaveText('Wartet auf Entscheid');
    const saved = await withRpc(page, server, (rpc) => myPlan(rpc));
    const pending = saved.enrolments.find((e) => e.offeringId === holz)!;
    expect(pending.status).toBe(1);
    expect(pending.warnings).toEqual(['RULE_PREREQUISITE']);
    expect(pending.studentNote).toBe('habe zu Hause eine Werkbank');
    expect(saved.totalTenths).toBe(0);
    await page.goto('/plan');
    await expect(page.getByTestId('plan.hint')).toContainText('2 WS warten auf Entscheid und zählen noch nicht.');

    // It appears live for Lukas, with her note, and on Petra Lang's coach list.
    const waiting = card(lukas, yara.name);
    await expect(waiting).toHaveCount(1);
    await expect(waiting.getByTestId('decide.why')).toContainText('Regel nicht erfüllt');
    await expect(waiting.getByTestId('decide.note')).toHaveText('Notiz von Yara: «habe zu Hause eine Werkbank»');
    await expect(
      coach.getByTestId('coach.row').filter({ hasText: yara.name }).getByTestId('coach.row.decisions'),
    ).toHaveText('1 Entscheid offen');

    // Lukas accepts as the offering's teacher, from its page, with a comment.
    await lukas.goto(`/modules/offering/${holz}`);
    await expect(lukas.getByTestId('tm.places')).toHaveText('0 von 12');
    const decision = card(lukas, yara.name);
    await decision.getByTestId('decide.comment').fill('Einführung in Woche 1');
    await server.quiesce();
    const before = {
      yara: (await notices(mail, yara.email)).length,
      jasmin: (await notices(mail, jasmin.email)).length,
    };
    await shot('UJ-02.E4', 'TeacherModule', lukas);
    await decision.getByTestId('decide.accept').click();
    await expect(decision.getByTestId('decide.state')).toHaveText('Platz angefragt');
    await expect(decision.getByTestId('decide.by')).toHaveText('Lukas Meier: «Einführung in Woche 1»');

    // REQUESTED (a maximum, the draw ahead): no place yet; Yara asks for one.
    await expect(lukas.getByTestId('tm.places')).toHaveText('0 von 12');
    await expect(lukas.getByTestId('tm.asking')).toHaveCount(1);
    await expect(page.getByTestId('plan.option.chip').filter({ hasText: 'Platz angefragt' })).toHaveCount(1);
    await expect(page.getByTestId('plan.option.decided')).toHaveText(
      'Angenommen von Lukas Meier: «Einführung in Woche 1»',
    );
    await expect(mother.getByTestId('plan.option.decided')).toHaveText(
      'Angenommen von Lukas Meier: «Einführung in Woche 1»',
    );
    await expect(
      coach.getByTestId('coach.row').filter({ hasText: yara.name }).getByTestId('coach.row.decisions'),
    ).toHaveCount(0);

    // Yara and her mother have the notice and the neutral email; one audit row names the decision.
    const text = 'Einschreibung angenommen: Yara in «Holzwerkstatt II». «Einführung in Woche 1»';
    expect(await noticeTexts(page)).toContain(text);
    expect(await noticeTexts(mother)).toContain(text);
    await server.quiesce();
    expect((await notices(mail, yara.email)).length).toBe(before.yara + 1);
    expect((await notices(mail, jasmin.email)).length).toBe(before.jasmin + 1);
    await office.goto('/audit');
    const row = office
      .getByTestId('audit.row')
      .filter({ has: office.getByTestId('audit.action.chip').getByText('Einschreibung angenommen') });
    await expect(row).toHaveCount(1);
    await expect(row.getByTestId('audit.actor')).toHaveText('Lukas Meier');
    await expect(row.getByTestId('audit.change')).toHaveText('Einschreibung angenommen: Holzwerkstatt II');
    await expect(row.getByTestId('audit.reason')).toHaveText('Einführung in Woche 1');
  });
});
