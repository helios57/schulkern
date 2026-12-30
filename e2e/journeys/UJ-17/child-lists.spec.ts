import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { ChildListServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/child_lists';
import { expect, test } from '../../fixtures';
import { addColumn, columnOf, narrow, openList, openLists, rowOf } from '../../fixtures/child-lists';
import { pdfPages, pdfText } from '../../fixtures/exports';
import { MAEL, NORAH, download } from '../../fixtures/lists';
import { useSession } from '../../fixtures/login';
import { withRpc } from '../../fixtures/health';
import { seed } from '../../fixtures/seed';

// UJ-17.S210, S211, E210: the lists of children that the team puts together itself (slice 9B.21, core; REQ-CUST-GOV-090 to -092; boards ChildLists, ChildListsPdf).
// The rights of every column in a filter, an order, a group and a number, the log, and every kind of field: Go tests of core/childlists.

const LEO = seed.roster.students.find((s) => s.name === 'Leo Keller')!;
const count = seed.roster.students.length;

test('Andrea puts a list together, saves it for everybody, and Lukas prints it @UJ-17.S210 @phone', async ({
  page,
  newPage,
  shot,
}) => {
  await useSession(page, 'andrea');
  await openLists(page);
  await openList(page, 'Neue Liste');
  await expect(page.getByTestId('childlists.row')).toHaveCount(count);
  await addColumn(page, 'Geburtsdatum');
  await addColumn(page, 'Coach');
  await page.getByTestId('childlists.add.empty').click();
  await page.getByTestId('childlists.empty.heading').fill('Bezahlt');
  await page.getByTestId('childlists.empty.heading').blur();
  await expect(rowOf(page, 'Leo Keller').getByTestId('childlists.cell').first()).toContainText('15.03.2017');

  // The order by keyboard, with the focus on the button she used.
  const up = columnOf(page, 'Coach').getByTestId('childlists.column.up');
  await up.focus();
  await page.keyboard.press('Enter');
  await expect(page.getByTestId('childlists.column.name')).toHaveText(['Coach', 'Geburtsdatum']);
  await expect(columnOf(page, 'Coach').getByTestId('childlists.column.down')).toBeFocused();

  await narrow(page, 'Geburtsdatum', 'März');
  await expect(rowOf(page, 'Leo Keller')).toHaveCount(1);
  await expect(rowOf(page, 'Mael Wyss')).toHaveCount(0);
  const march = await page.getByTestId('childlists.row').count();
  await page.getByTestId('childlists.group').selectOption({ label: 'Coach' });
  await expect(page.getByTestId('childlists.group.name').first()).toBeVisible();
  await expect(page.getByTestId('childlists.row')).toHaveCount(march);
  await page.getByTestId('childlists.name').fill('Geburtstage im März');
  await shot('UJ-17.S210', 'ChildLists');
  await page.getByTestId('childlists.save.template').click();
  await expect(page.getByTestId('childlists.done')).toHaveText('Die Liste ist gespeichert.');

  // A teacher opens it as it is now, and it is not his to change.
  const lukas = await newPage();
  await useSession(lukas, 'lukas');
  await openLists(lukas);
  await openList(lukas, 'Geburtstage im März');
  await expect(rowOf(lukas, 'Leo Keller')).toHaveCount(1);
  await lukas.getByTestId('childlists.edit').click();
  await expect(lukas.getByTestId('childlists.save')).toHaveCount(0);
  await expect(lukas.getByTestId('childlists.save.template')).toHaveCount(0);
  await expect(lukas.getByTestId('childlists.delete')).toHaveCount(0);
  const { name, data } = await download(lukas, 'childlists.pdf');
  expect(name).toBe('geburtstage-im-maerz-2027-01-11.pdf');
  const paper = pdfText(data);
  for (const word of ['Geburtstage im März', 'Keller Leo', 'Bezahlt', 'Nur: Geburtsdatum: März', '11.01.2027'])
    expect(paper).toContain(word);
  expect(paper).not.toContain('Wyss Mael');
  expect(pdfPages(data)).toBe(1);

  // Whatever she changes, he sees without a new page.
  await narrow(page, 'Geburtsdatum', 'März');
  await expect(rowOf(page, 'Mael Wyss')).toHaveCount(1);
  await page.getByTestId('childlists.save').click();
  await expect(rowOf(lukas, 'Mael Wyss')).toHaveCount(1);
});

test('Lukas counts what the parents allow, without a name, on a list of his own @UJ-17.S211 @phone', async ({
  page,
  newPage,
  shot,
}) => {
  await useSession(page, 'lukas');
  await openLists(page);
  await expect(page.getByTestId('childlists.choose').locator('option')).toHaveText([
    'Fotos und Videos',
    'GA oder Halbtax',
    'Geburtstage',
    'Klassenliste',
    'Mein Coach',
    'Neue Liste',
  ]);
  await openList(page, 'Fotos und Videos');
  await page.getByTestId('lists.filter.level').selectOption({ label: 'Alle Stufen' });
  await expect(rowOf(page, 'Leo Keller').getByTestId('childlists.cell')).toHaveCount(2);
  await expect(page.getByTestId('childlists.count').last()).toContainText(`Gesamttotal: ${count}`);
  await page.getByTestId('childlists.edit').click();
  await page.getByTestId('childlists.group').selectOption({ label: 'Klasse' });
  await page.getByTestId('childlists.shows').selectOption({ label: 'Nur Auswertung, ohne Namen' });
  await expect(page.getByTestId('childlists.row')).toHaveCount(0);
  await expect(page.getByTestId('childlists.count').first()).toBeVisible();
  await page.getByTestId('childlists.name').fill('Fotos nach Klasse');

  // What is not saved is asked for before another list opens.
  await openList(page, 'Klassenliste');
  await page.getByTestId('shell.leave.stay').click();
  await page.getByTestId('childlists.save.own').click();
  await expect(page.getByTestId('childlists.done')).toHaveText('Die Liste ist gespeichert.');
  await shot('UJ-17.S211', 'ChildLists');
  const paper = pdfText((await download(page, 'childlists.pdf')).data);
  expect(paper).toContain('Gesamttotal');
  for (const child of [LEO, MAEL, NORAH]) expect(paper).not.toContain(child.name.split(' ')[0]!);

  // His own list is there again for him, and for nobody else.
  await openLists(page);
  await openList(page, 'Fotos nach Klasse');
  await expect(page.getByTestId('childlists.count').last()).toContainText(`Gesamttotal: ${count}`);
  const andrea = await newPage();
  await useSession(andrea, 'andrea');
  await openLists(andrea);
  await expect(andrea.getByTestId('childlists.choose').locator('option', { hasText: 'nach Klasse' })).toHaveCount(0);
  await page.getByTestId('childlists.edit').click();
  await page.getByTestId('childlists.delete').click();
  await page.getByTestId('childlists.delete.yes').click();
  await expect(page.getByTestId('childlists.done')).toHaveText('Die Liste ist gelöscht.');
});

test('a template with a field that Lukas does not read says so, and no way leads around it @UJ-17.E210', async ({
  page,
  server,
  newPage,
  shot,
}) => {
  await useSession(page, 'andrea');
  await openLists(page);
  await openList(page, 'Neue Liste');
  await addColumn(page, 'AHV-Nummer (heikel)');
  await narrow(page, 'AHV-Nummer', 'ohne Angabe');
  await page.getByTestId('childlists.name').fill('Ohne AHV-Nummer');
  await page.getByTestId('childlists.save.template').click();
  await expect(page.getByTestId('childlists.done')).toHaveText('Die Liste ist gespeichert.');
  await expect(page.getByTestId('childlists.row').first()).toBeVisible();

  const lukas = await newPage();
  await useSession(lukas, 'lukas');
  await openLists(lukas);
  await openList(lukas, 'Ohne AHV-Nummer');
  await expect(lukas.getByTestId('childlists.without')).toHaveText(
    'AHV-Nummer: Für diese Angabe fehlt dir die Berechtigung',
  );
  await expect(lukas.getByTestId('childlists.withoutRight')).toBeVisible();
  await expect(lukas.getByTestId('childlists.none')).toHaveText('Kein Kind passt zu dieser Auswahl.');
  await lukas.getByTestId('childlists.edit').click();
  await expect(lukas.getByTestId('childlists.add').locator('option', { hasText: 'AHV' })).toHaveCount(0);
  await shot('UJ-17.E210', 'ChildLists', lukas);

  const code = await withRpc(lukas, server, async (rpc) => {
    const lists = ChildListServiceDefinition;
    const { lists: all } = await firstValueFrom(rpc.transport.request(lists, lists.methods.listChildLists, {}));
    const theirs = all.find((l) => l.title === 'Ohne AHV-Nummer')!;
    const save = (listId: string, rowVersion: bigint) => {
      const { definition } = theirs;
      const request = { idempotencyKey: crypto.randomUUID(), listId, rowVersion, template: true, definition };
      return firstValueFrom(rpc.transport.request(lists, lists.methods.saveChildList, request)).then(
        () => 'saved',
        (e: { code: GrpcStatus; message: string }) => `${GrpcStatus[e.code]} ${e.message}`,
      );
    };
    return [await save('', 0n), await save(theirs.id, theirs.rowVersion)];
  });
  expect(code).toEqual(['PERMISSION_DENIED template', 'PERMISSION_DENIED template']);
});
