import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { type Lesson, addModuleBlock, modulesWorld, planLessons } from '../../fixtures/modules-world';
import { onTheDay } from '../../fixtures/evaluation';
import { seed } from '../../fixtures/seed';
import { setRules } from '../../fixtures/warnings';
import { KARIN, LUKAS, PETRA, RYSER, enter, fieldOf, openReport } from '../../fixtures/year-report';

// UJ-02.S84, S86, E81 (slice 6B.4, features learning and epochs, boards YearReportTodo, YearReport and YearReportTemplate; REQ-CUST-ACAD-072): the
// teachers of a subject write in one field, its beginning comes from the enrolments, and a sentence of a list is suggested because of them.

const SIMON = seed.roster.staff.find((s) => s.name === 'Simon Hunziker')!.email;
const JULIA = 'Julia Widmer';
const EMMA = 'Emma Vogel';
const LEVIN = 'Levin Kaufmann';

const MATHS: readonly Lesson[] = [
  {
    title: 'Bruchrechnen',
    subject: 'Mathematik',
    teacher: 'Simon Hunziker',
    epochs: [1, 2],
    students: [JULIA],
    feedback: { [JULIA]: 'In Epoche {n} rechnete sie sorgfältig.' },
  },
  {
    title: 'Mathematik: Prozentrechnen',
    subject: 'Mathematik',
    teacher: 'Lukas Meier',
    epochs: [3],
    students: [JULIA],
    feedback: { [JULIA]: 'Sie zeichnete die Prozente.' },
  },
];

/** In every epoch of the school year. */
const GERMAN: Lesson = {
  title: 'Deutsch: Erzählen',
  subject: 'Deutsch',
  teacher: 'Petra Lang',
  epochs: [1, 2, 3, 4, 5],
  students: [JULIA],
};

test.describe('UJ-02 the modules in the year report', () => {
  test('Simon Hunziker and Lukas Meier write about Mathematik in one field, and Daniel Ryser sees both live @UJ-02.S84 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const karin = await newPage();
    const w = await modulesWorld(server, karin, mail, [...MATHS, GERMAN], '2027-05-20T10:00:00+02:00');
    await withRpc(karin, server, (admin) => addModuleBlock(admin, w.template, 'Deutsch', 'Deutsch'));
    const julia = w.ids.get(JULIA)!;
    const ryser = await enter(await newPage(), server, mail, RYSER);
    await openReport(ryser, julia, JULIA);
    const lead =
      'Julia war in diesen Modulen: «Bruchrechnen» in der 1. und 2. Epoche und «Mathematik: Prozentrechnen» in der 3. Epoche.';
    await expect((await fieldOf(ryser, 'Mathematik: Einstiegssatz')).getByTestId('yr.field.shown')).toHaveText(lead);
    await expect((await fieldOf(ryser, 'Deutsch: Einstiegssatz')).getByTestId('yr.field.shown')).toHaveText(
      'Julia war während des ganzen Schuljahrs im Modul «Deutsch: Erzählen».',
    );

    await enter(page, server, mail, SIMON);
    await page.goto('/year-reports/open');
    const child = page.getByTestId('yo.child');
    await expect(child).toHaveCount(1);
    await expect(child.getByTestId('yo.child.name')).toHaveText(JULIA);
    await expect(child.getByTestId('yo.child.lead')).toHaveText(lead);
    await expect(child.getByTestId('yr.field.state')).toHaveText('Entwurf prüfen');
    const text = child.getByTestId('yr.field.text');
    await expect(text).toHaveValue(
      'In Epoche 1 rechnete sie sorgfältig. In Epoche 2 rechnete sie sorgfältig. Sie zeichnete die Prozente.',
    );
    await shot('UJ-02.S84', 'YearReportTodo');
    await text.fill('Julia rechnete genau und erklärte ihren Weg.');
    await text.blur();
    await expect(child.getByTestId('yr.field.text.status')).toHaveText('Gespeichert um 10:00');
    const both = await fieldOf(ryser, 'Mathematik');
    await expect(both.getByTestId('yr.field.text')).toHaveValue('Julia rechnete genau und erklärte ihren Weg.');

    const lukas = await enter(await newPage(), server, mail, LUKAS);
    await lukas.goto('/year-reports/open');
    const his = lukas.getByTestId('yo.child').getByTestId('yr.field.text');
    await expect(his).toHaveValue('Julia rechnete genau und erklärte ihren Weg.');
    await his.fill('Julia rechnete genau und erklärte ihren Weg. Bei den Prozenten half ihr das Zeichnen.');
    await his.blur();
    await expect(both.getByTestId('yr.field.text')).toHaveValue(/Bei den Prozenten half ihr das Zeichnen\.$/);
    await expect(both.getByTestId('yr.field.by')).toContainText('Lukas Meier');
    await shot('UJ-02.S84', 'YearReport', ryser);

    // Neither of the two is in the team: her report has this field for them and nothing else.
    await lukas.goto(`/year-reports/${julia}`);
    await expect(lukas.getByTestId('yr.field')).toHaveCount(2);
    await expect(lukas.getByTestId('yr.chapter.title')).toHaveText(['Rückmeldungen aus den Modulen']);
  });

  test('A sentence is suggested to Julia and Emma because of their modules, not to Levin; it counts once it is taken @UJ-02.S86 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const karin = await newPage();
    const lessons: readonly Lesson[] = [
      { title: 'Algebra', subject: 'Mathematik', teacher: 'Simon Hunziker', epochs: [2], students: [EMMA] },
      { title: 'Fotografie', subject: '', teacher: 'Simon Hunziker', epochs: [3], students: [JULIA], other: true },
      { title: 'Lesen', subject: 'Deutsch', teacher: 'Petra Lang', epochs: [4], students: [LEVIN, JULIA, EMMA] },
    ];
    const w = await modulesWorld(server, karin, mail, lessons, '2027-06-07T14:02:00+02:00');
    await withRpc(karin, server, async (admin) => {
      await setRules(admin, w.modules.get('Algebra')!, [{ grade: [8, 11] }]);
    });
    await karin.goto(`/year-reports/templates/${w.template}`);
    await karin.getByTestId('yr.block').filter({ hasText: 'Planen' }).click();
    const third = karin.getByTestId('yr.sentence').nth(2);
    await third.getByTestId('yr.sentence.open').click();
    await third.getByTestId('yr.sentence.otherLevel').check();
    await third.getByTestId('yr.sentence.fromGrade').selectOption({ label: '8 · 6. Klasse' });
    await shot('UJ-02.S86', 'YearReportTemplate', karin);
    await third.getByTestId('yr.sentence.save').click();
    await third.getByTestId('yr.sentence.close').click();
    await expect(third.getByTestId('yr.sentence.when')).toHaveText(
      'Vorschlag: Modul einer anderen Stufe, Modul ab 8 · 6. Klasse',
    );

    await enter(page, server, mail, RYSER);
    await openReport(page, w.ids.get(LEVIN)!, LEVIN);
    await expect((await fieldOf(page, 'Planen')).getByTestId('yr.choice')).toHaveCount(3);
    await expect((await fieldOf(page, 'Planen')).getByTestId('yr.field.suggestion')).toHaveCount(0);
    await openReport(page, w.ids.get(JULIA)!, JULIA);
    const plan = await fieldOf(page, 'Planen');
    await expect(plan.getByTestId('yr.field.suggestion')).toContainText(
      'Julia besuchte auch Module einer anderen Stufe.',
    );
    await expect(plan.getByTestId('yr.field.suggestion')).toContainText('weil «Fotografie» besucht wurde');
    await expect(plan.getByTestId('yr.field.state')).toHaveText('Offen');
    await shot('UJ-02.S86', 'YearReport');
    await plan.getByTestId('yr.field.take').click();
    await expect(plan.getByTestId('yr.field.shown')).toHaveText('Julia besuchte auch Module einer anderen Stufe.');
    await expect(plan.getByTestId('yr.field.suggestion')).toHaveCount(0);

    const petra = await enter(await newPage(), server, mail, PETRA);
    await openReport(petra, w.ids.get(EMMA)!, EMMA);
    await expect((await fieldOf(petra, 'Planen')).getByTestId('yr.field.suggestion')).toContainText('«Algebra»');
  });

  test('A new enrolment changes the opening sentence nobody edited; beside the edited one stands a new suggestion @UJ-02.E81', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const karin = await newPage();
    const theater: Lesson = {
      title: 'Theater Mittelstufe',
      subject: '',
      teacher: 'Ruth Ammann',
      epochs: [2, 4],
      students: [JULIA],
    };
    const w = await modulesWorld(server, karin, mail, [...MATHS, theater], '2027-05-20T10:00:00+02:00');
    const julia = w.ids.get(JULIA)!;
    await enter(page, server, mail, RYSER);
    await openReport(page, julia, JULIA);
    const maths = await fieldOf(page, 'Mathematik: Einstiegssatz');
    await maths.getByTestId('yr.field.edit').click();
    await maths.getByTestId('yr.field.text').fill('Julia rechnete dieses Jahr in zwei Modulen.');
    await maths.getByTestId('yr.field.done').click();
    await expect(maths.getByTestId('yr.field.state')).toHaveText('Angepasst');

    await onTheDay(server, '2027-05-21T10:00:00+02:00');
    await enter(karin, server, mail, KARIN);
    const later: readonly Lesson[] = [
      { ...theater, epochs: [5] },
      {
        title: 'Geometrie: Dreiecke',
        subject: 'Mathematik',
        teacher: 'Simon Hunziker',
        epochs: [5],
        students: [JULIA],
      },
    ];
    await withRpc(karin, server, (admin) => planLessons(admin, later, w));
    const opening = await fieldOf(page, 'Theater Mittelstufe: Einstiegssatz');
    await expect(opening.getByTestId('yr.field.shown')).toHaveText(
      'Julia machte während drei Epochen beim Angebot «Theater Mittelstufe» mit.',
    );
    await expect((await fieldOf(page, 'Mathematik: Einstiegssatz')).getByTestId('yr.field.shown')).toHaveText(
      'Julia rechnete dieses Jahr in zwei Modulen.',
    );
    await expect(maths.getByTestId('yr.field.suggestion')).toContainText('«Geometrie: Dreiecke» in der 5. Epoche');
    await shot('UJ-02.E81', 'YearReport');
    await maths.getByTestId('yr.field.take').click();
    await expect(maths.getByTestId('yr.field.shown')).toContainText('«Geometrie: Dreiecke» in der 5. Epoche');
  });
});
