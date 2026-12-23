import { expect, test } from '../../fixtures';
import { noticeWhat } from '../../fixtures/deputy';
import { type Lesson, modulesWorld } from '../../fixtures/modules-world';
import { CLAUDIA, RUTH, RYSER, enter, middleTemplate, notices, onDay, setTimeline } from '../../fixtures/year-report';

// UJ-02.E84 (slice 6B.8, features learning and epochs, board Notifications; REQ-CUST-ACAD-073): seven days before a stage ends only those with something open in it
// are told, once, with a number and a day.

const LESSONS: readonly Lesson[] = [
  {
    title: 'Theater Mittelstufe',
    subject: '',
    teacher: 'Ruth Ammann',
    epochs: [2],
    students: ['Julia Widmer', 'Emma Vogel'],
  },
];

test('UJ-02 only who has something open in the stage is reminded, once @UJ-02.E84', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await modulesWorld(server, await newPage(), mail, LESSONS, '2027-05-12T09:00:00+02:00', {
    template: async (admin) => {
      const id = await middleTemplate(admin);
      await setTimeline(admin, id);
      return id;
    },
  });
  await onDay(server, '2027-05-23T09:00:00+02:00');
  const due = 'sind noch offen, bis 31.05.2027.';
  await enter(page, server, mail, RUTH);
  expect((await noticeWhat(page)).join(' ')).not.toContain(due);
  await onDay(server, '2027-05-24T07:01:00+02:00');
  await enter(page, server, mail, RUTH);
  const list = (await notices(page)).filter({ hasText: due });
  await expect(list).toHaveCount(1);
  // Two children and the description.
  await expect(list).toContainText('3 Felder für Jahresberichte sind noch offen, bis 31.05.2027.');
  await expect(list).not.toContainText('Julia');
  await shot('UJ-02.E84', 'Notifications');

  const claudia = await enter(await newPage(), server, mail, CLAUDIA);
  expect(await noticeWhat(claudia)).toEqual([]);
  const daniel = await enter(await newPage(), server, mail, RYSER);
  expect((await noticeWhat(daniel)).join(' ')).not.toContain('noch offen');
  // The next days bring no second one; his own parts are due with the next stage.
  await onDay(server, '2027-06-07T07:01:00+02:00');
  await enter(page, server, mail, RUTH);
  await expect((await notices(page)).filter({ hasText: 'noch offen' })).toHaveCount(1);
  await enter(daniel, server, mail, RYSER);
  await expect((await notices(daniel)).filter({ hasText: 'noch offen, bis 14.06.2027.' })).toHaveCount(1);
});
