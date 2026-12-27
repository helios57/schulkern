import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { EMPTY, Subject, of } from 'rxjs';
import { vi } from 'vitest';
import {
  ChildListCellState,
  ChildListColumn,
  ChildListColumnState,
  ChildListDefinition,
  ChildListRow,
  ChildListTable,
  ListChildListsResponse,
} from '../../../gen/schulkern/core/v1/child_lists';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { StepUp, StepUpCancelled } from '../auth/step-up';
import { I18n } from '../i18n/i18n';
import { listsDictionary } from '../lists/lists.i18n';
import { emergencyListChange } from '../people/emergency-list-audit';
import { peopleDictionary } from '../people/people.i18n';
import { EventStream } from '../rpc/events';
import { SessionStore } from '../rpc/session.store';
import { ChildListPage } from './child-list.page';
import { AskedList, ChildListsApi } from './child-lists.api';
import { childListsDictionary } from './child-lists.i18n';

const { CHILD_LIST_CELL_STATE_VALUE: VALUE, CHILD_LIST_CELL_STATE_OPEN: OPEN } = ChildListCellState;
const { CHILD_LIST_COLUMN_STATE_SHOWN: SHOWN, CHILD_LIST_COLUMN_STATE_NO_RIGHT: NO_RIGHT } = ChildListColumnState;
const refused = (code: GrpcStatus, message: string) => Promise.reject(new GrpcError(code, message));
const col = (key: string, ...filter: string[]) => ChildListColumn.create({ key, filter });

const TITLES: Record<string, string> = {
  'core.coach': 'Coach',
  'form.swims': 'Kann schwimmen',
  'core.ahv': 'AHV-Nummer',
};
const lists = (more: { mayKeepTemplates?: boolean; [field: string]: unknown } = {}) =>
  ListChildListsResponse.fromPartial({
    lists: [
      {
        id: 'coach',
        title: 'Mein Coach',
        template: true,
        mayChange: !!more.mayKeepTemplates,
        rowVersion: 1n,
        definition: { title: 'Mein Coach', columns: [col('core.coach')], groupKey: 'core.coach', shows: 1 },
      },
      {
        id: 'mine',
        title: 'Ausflug',
        mayChange: true,
        rowVersion: 4n,
        definition: { title: 'Ausflug', columns: [col('form.swims'), { heading: 'Da' }], shows: 2 },
      },
    ],
    fields: [
      { key: 'core.coach', name: 'Coach', block: 'Schule' },
      { key: 'form.swims', name: 'Kann schwimmen', block: 'Ausflüge' },
      { key: 'core.ahv', name: 'AHV-Nummer', block: 'Personalien', sensitive: true },
    ],
    head: {
      sites: [
        { id: 'n', name: 'Nord' },
        { id: 's', name: 'Süd' },
      ],
      levels: [
        { id: 'u', name: 'Unterstufe' },
        { id: 'o', name: 'Oberstufe' },
      ],
    },
    ...more,
  });

/** The server: every column with a value but the last child's, who has not answered; the coach's groups overlap by nobody. */
function worked(d: ChildListDefinition) {
  const columns = d.columns.map((c) => ({
    key: c.key,
    heading: c.key ? (TITLES[c.key] ?? d.fields.find((f) => c.key === `own.${f.id}`)?.name ?? '') : c.heading,
    state: c.key === 'core.ahv' ? NO_RIGHT : SHOWN,
    sensitive: c.key === 'core.ahv',
    answers: c.key
      ? [
          { id: 'yes', name: 'Ja' },
          { id: 'open', name: 'noch nicht beantwortet' },
        ]
      : [],
  }));
  const row = (id: string, firstName: string, group: number, state: ChildListCellState) =>
    ChildListRow.fromPartial({
      studentId: id,
      firstName,
      lastName: 'Keller',
      className: '3a',
      group,
      cells: columns.map((c) => ({
        state: c.key ? state : ChildListCellState.CHILD_LIST_CELL_STATE_EMPTY,
        text: c.key && state === VALUE ? `${c.heading}!` : '',
        units: c.key.startsWith('own.') ? [{ id, value: { value: { $case: 'text' as const, text: 'alt' } } }] : [],
      })),
    });
  const numbers = [
    {
      column: 0,
      counts: [
        { name: 'Ja', children: 1 },
        { name: 'noch nicht beantwortet', children: 1 },
      ],
      sum: '3',
    },
  ];
  const groups = d.groupKey
    ? [
        { name: 'Lukas Meier', children: 1, numbers },
        { name: 'Petra Lang', children: 1 },
      ]
    : [{ children: 2, numbers }];
  return {
    table: ChildListTable.fromPartial({
      definition: d,
      columns,
      groups,
      total: { children: 2, numbers },
      classes: [{ id: '=3a', name: '3a' }],
      withoutRight: d.sortKey === 'core.ahv',
    }),
    rows: d.shows === 3 ? [] : [row('leo', 'Leo', 0, VALUE), row('nora', 'Nora', d.groupKey ? 1 : 0, OPEN)],
  };
}

async function render(more: Record<string, unknown> = {}, all = lists()) {
  const asked: AskedList[] = [];
  const definition = (a: AskedList) => a.definition ?? all.lists.find((l) => l.id === a.listId)!.definition!;
  const api = {
    changes: signal(0),
    lists: vi.fn(() => Promise.resolve(all)),
    read: vi.fn((a: AskedList) => (asked.push(a), Promise.resolve(worked(definition(a))))),
    print: vi.fn(() => Promise.resolve({ data: new Uint8Array(), contentType: 'application/pdf', fileName: 'x.pdf' })),
    save: vi.fn(() => Promise.resolve({ listId: 'mine', rowVersion: 5n })),
    remove: vi.fn(() => Promise.resolve()),
    choose: vi.fn(() => Promise.resolve()),
    share: vi.fn(() => Promise.resolve()),
    fill: vi.fn(() => Promise.resolve()),
    ...more,
  };
  const run = vi.fn((command: () => Promise<unknown>) => command());
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: ChildListsApi, useValue: api },
      { provide: SessionStore, useValue: { view: () => Role.ROLE_TEACHER, me: () => null, features: () => [] } },
      { provide: StepUp, useValue: { run } },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('childlists', childListsDictionary);
  await i18n.register('lists', listsDictionary);
  const fixture = TestBed.createComponent(ChildListPage);
  document.body.append(fixture.nativeElement);
  const el: HTMLElement = fixture.nativeElement;
  const settle = async () => {
    for (let turn = 0; turn < 10; turn++) await fixture.whenStable();
  };
  await settle();
  const every = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
  const field = async (id: string, value: string, event: string, i = 0) => {
    const input = every(id)[i] as HTMLInputElement;
    input.value = value;
    input.dispatchEvent(new Event(event));
    await settle();
  };
  return {
    api,
    asked,
    run,
    settle,
    every,
    page: fixture.componentInstance,
    last: () => definition(asked.at(-1)!),
    text: (id: string) => every(id).map((e) => e.textContent?.replace(/\s+/g, ' ').trim() ?? ''),
    click: async (id: string, i = 0) => {
      every(id)[i]!.click();
      await settle();
    },
    choose: (id: string, value: string) => field(id, value, 'change'),
    type: (id: string, value: string, event = 'input') => field(id, value, event),
  };
}

beforeEach(() => {
  vi.spyOn(console, 'warn').mockImplementation(() => undefined);
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined);
});
// The files of one worker share the page: a click that stays silent would hold up the next one.
afterEach(() => vi.restoreAllMocks());

describe('Eigene Listen', () => {
  it('opens the first list with its groups, and says what has no answer', async () => {
    const p = await render();
    expect(p.text('childlists.group.name')).toEqual(['Lukas Meier', 'Petra Lang']);
    expect(p.text('childlists.cell')).toEqual(['CoachCoach!', 'Coachnoch nicht beantwortet']);
    expect(p.asked).toEqual([{ listId: 'coach', definition: undefined, siteId: '', levelId: '' }]);
    expect(p.every('childlists.numbers')).toHaveLength(0);
    await p.choose('childlists.choose', 'mine');
    expect(p.text('childlists.count')).toEqual([
      'Gesamttotal: 2 Kann schwimmen Ja: 1noch nicht beantwortet: 1Summe: 3',
    ]);
    // The numbers are those of the whole list, so a search hides them.
    await p.type('search', 'nora');
    expect(p.every('childlists.row')).toHaveLength(1);
    expect(p.every('childlists.numbers')).toHaveLength(0);
    await p.click('childlists.pdf');
    expect(p.api.print).toHaveBeenCalledWith(expect.objectContaining({ listId: 'mine' }), {
      text: 'nora',
      ids: ['nora'],
    });
    expect(p.text('childlists.done')).toEqual(['Das PDF ist heruntergeladen.']);
    await p.choose('lists.filter.site', 's');
    expect(p.asked.at(-1)).toMatchObject({ siteId: 's', levelId: '' });
    expect(p.api.choose).toHaveBeenCalledWith({ siteId: 's', levelId: '' });
  });

  it('puts a list together with a preview, and keeps it', async () => {
    const p = await render();
    await p.choose('childlists.choose', '');
    expect(p.every('childlists.edit')[0]!.getAttribute('aria-expanded')).toBe('true');
    await p.choose('childlists.add', 'core.coach');
    await p.choose('childlists.add', 'form.swims');
    await p.click('childlists.add.empty');
    await p.type('childlists.empty.heading', 'Bezahlt', 'change');
    expect(p.text('childlists.head')).toEqual(['Coach', 'Kann schwimmen', 'Bezahlt']);
    // By its buttons, with the focus on the one she used.
    await p.click('childlists.column.up', 1);
    expect(p.text('childlists.column.name')).toEqual(['Kann schwimmen', 'Coach']);
    expect(document.activeElement?.getAttribute('data-e2e')).toBe('childlists.column.down');
    await p.click('childlists.answer', 1);
    await p.click('childlists.answer', 0);
    await p.click('childlists.answer', 1);
    await p.click('childlists.class');
    await p.choose('childlists.sort', 'form.swims');
    await p.choose('childlists.group', 'core.coach');
    await p.choose('childlists.shows', '3');
    await p.click('childlists.descending');
    await p.choose('childlists.page', '1');
    expect(p.last()).toEqual(
      ChildListDefinition.fromPartial({
        columns: [col('form.swims', 'yes'), col('core.coach'), { heading: 'Bezahlt' }, col('core.class', '=3a')],
        sortKey: 'form.swims',
        groupKey: 'core.coach',
        shows: 3,
        descending: true,
      }),
    );
    expect(p.every('childlists.table')).toHaveLength(0);
    expect(p.every('childlists.count')).toHaveLength(3);
    // The order goes with its column.
    await p.click('childlists.column.remove', 0);
    expect(p.last()).toMatchObject({ sortKey: '', groupKey: 'core.coach' });
    p.api.save.mockImplementationOnce(() => refused(GrpcStatus.INVALID_ARGUMENT, 'title'));
    await p.click('childlists.save.own');
    expect(p.text('childlists.problem')).toEqual(['Gib der Liste einen Namen.']);
    await p.type('childlists.name', 'Ausflug');
    await p.click('childlists.save.own');
    expect(p.api.save).toHaveBeenLastCalledWith(
      '',
      0n,
      false,
      expect.objectContaining({ title: 'Ausflug', landscape: true }),
    );
    expect(p.text('childlists.done')).toEqual(['Die Liste ist gespeichert.']);
    expect(p.page.mayLeave()).toBe(true);
    // A teacher keeps no template.
    expect(p.every('childlists.save.template')).toHaveLength(0);
  });

  it('asks before what is not saved goes, and saves over a list or removes it', async () => {
    const p = await render({}, lists({ mayKeepTemplates: true }));
    await p.click('childlists.edit');
    await p.type('childlists.name', 'Coaches');
    await p.choose('childlists.choose', 'mine');
    await p.click('shell.leave.stay');
    expect((p.every('childlists.choose')[0] as HTMLSelectElement).value).toBe('coach');
    // What happens elsewhere takes nothing away.
    p.api.changes.set(1);
    await p.settle();
    expect((p.every('childlists.name')[0] as HTMLInputElement).value).toBe('Coaches');
    for (const [code, message, says] of [
      [GrpcStatus.ABORTED, 'stale', 'Jemand hat'],
      [GrpcStatus.ALREADY_EXISTS, 'title', 'Eine Vorlage'],
      [GrpcStatus.NOT_FOUND, 'list', 'Diese Liste gibt'],
      [GrpcStatus.FAILED_PRECONDITION, 'full', 'Du hast schon'],
      [GrpcStatus.INTERNAL, 'internal', 'Das hat nicht'],
    ] as const) {
      p.api.save.mockImplementationOnce(() => refused(code, message));
      await p.click('childlists.save');
      expect(p.text('childlists.problem')[0]).toContain(says);
    }
    p.api.save.mockImplementationOnce(() => Promise.reject(new Error('offline')));
    await p.click('childlists.save');
    await p.click('childlists.save.template');
    expect(p.api.save).toHaveBeenLastCalledWith('', 0n, true, expect.objectContaining({ title: 'Coaches' }));
    await p.choose('childlists.choose', 'mine');
    await p.click('childlists.edit');
    await p.click('childlists.delete');
    await p.click('childlists.delete.yes');
    expect(p.api.remove).toHaveBeenCalledWith('mine', 4n);
    expect(p.text('childlists.done')).toEqual(['Die Liste ist gelöscht.']);
    expect(p.text('childlists.group.name')).toEqual(['Lukas Meier', 'Petra Lang']);
  });

  it('saves over the list as she opened it, never over what somebody else has saved meanwhile', async () => {
    const all = lists({ mayKeepTemplates: true });
    const p = await render({}, all);
    await p.click('childlists.edit');
    await p.type('childlists.name', 'Coaches');
    // The other one of the office saves the same template, and the page hears of it.
    all.lists[0]!.rowVersion = 2n;
    all.lists[0]!.definition!.title = 'Coach und Klasse';
    p.api.lists.mockImplementation(() => Promise.resolve(ListChildListsResponse.fromPartial(all)));
    p.api.changes.set(1);
    await p.settle();
    p.api.save.mockImplementation(() => refused(GrpcStatus.ABORTED, 'stale'));
    for (let turn = 0; turn < 2; turn++) {
      await p.click('childlists.save');
      expect(p.api.save).toHaveBeenLastCalledWith('coach', 1n, false, expect.objectContaining({ title: 'Coaches' }));
    }
    expect(p.text('childlists.problem')[0]).toContain('Jemand hat');
    await p.click('childlists.delete');
    await p.click('childlists.delete.yes');
    expect(p.api.remove).toHaveBeenLastCalledWith('coach', 1n);
  });

  it('names a column without the right, and shows nothing of the list without the second factor', async () => {
    const all = lists({
      lists: [
        {
          id: 'x',
          title: 'X',
          template: true,
          definition: { title: 'X', columns: [col('core.ahv')], sortKey: 'core.ahv', shows: 1 },
        },
      ],
    });
    const p = await render({}, all);
    expect(p.text('childlists.without')).toEqual(['AHV-Nummer: Für diese Angabe fehlt dir die Berechtigung']);
    expect(p.every('childlists.withoutRight')).toHaveLength(1);
    expect(p.every('childlists.head')).toHaveLength(0);
    p.run.mockImplementationOnce(() => Promise.reject(new StepUpCancelled()));
    await p.choose('lists.filter.site', 's');
    expect(p.text('childlists.unloaded')[0]).toContain('Bestätige zuerst');
    await p.click('childlists.again');
    expect(p.every('childlists.unloaded')).toHaveLength(0);
    // An event from elsewhere never opens the question.
    const before = p.run.mock.calls.length;
    p.api.read.mockImplementationOnce(() => refused(GrpcStatus.FAILED_PRECONDITION, 'STEP_UP_REQUIRED'));
    p.api.changes.set(1);
    await p.settle();
    expect(p.run.mock.calls).toHaveLength(before);
    expect(p.every('childlists.unloaded')).toHaveLength(1);
    p.api.read.mockImplementationOnce(() => Promise.reject(new Error('offline')));
    await p.click('childlists.again');
    expect(p.text('childlists.unloaded')).toEqual(['Die Liste konnte nicht geladen werden.']);
  });

  const withField = (more: object = {}) =>
    lists({
      lists: [
        {
          id: 'fest',
          title: 'Fest',
          mayChange: true,
          rowVersion: 1n,
          sharedWith: ['petra'],
          definition: {
            title: 'Fest',
            note: 'Am Samstag.',
            columns: [col('own.f1')],
            fields: [{ id: 'f1', name: 'Kuchen', kind: 1 }],
            shows: 1,
          },
          ...more,
        },
      ],
      people: [
        { userId: 'petra', name: 'Petra Lang' },
        { userId: 'karin', name: 'Karin Steiner' },
      ],
    });

  it('makes own fields, says what is wrong with one, and keeps none in a template', async () => {
    const p = await render({}, lists({ mayKeepTemplates: true }));
    await p.choose('childlists.choose', '');
    await p.click('childlists.field.add');
    await p.click('childlists.field.keep');
    expect(p.text('childlists.field.problem')).toEqual(['Gib dem Feld einen Namen.']);
    await p.type('childlists.field.name', ' Zelt ');
    await p.choose('childlists.field.kind', '4');
    await p.type('childlists.field.options', 'Rot\nRot\n');
    await p.click('childlists.field.keep');
    expect(p.text('childlists.field.problem')[0]).toContain('2 bis 20');
    await p.type('childlists.field.options', 'Rot\n Blau \n');
    await p.choose('childlists.field.per', '1');
    await p.click('childlists.field.keep');
    const [field] = p.last().fields;
    expect(field).toMatchObject({ name: 'Zelt', options: ['Rot', 'Blau'], perFamily: true });
    expect(p.last().columns.map((c) => c.key)).toEqual([`own.${field!.id}`]);
    expect(p.text('childlists.field')[0]).toContain('Auswahl · Rot, Blau · pro Familie');
    await p.type('childlists.name', 'Zelte');
    await p.click('childlists.save.template');
    expect(p.api.save).toHaveBeenLastCalledWith('', 0n, true, expect.objectContaining({ fields: [], columns: [] }));
    await p.choose('childlists.choose', '');
    await p.click('childlists.field.add');
    await p.type('childlists.field.name', 'Kuchen');
    await p.click('childlists.field.keep');
    await p.click('childlists.field.edit');
    await p.type('childlists.field.name', 'Kuchen backen');
    await p.click('childlists.field.keep');
    expect(p.last().fields.map((f) => f.name)).toEqual(['Kuchen backen']);
    await p.click('childlists.field.remove');
    expect(p.last()).toMatchObject({ fields: [], columns: [] });
  });

  it('fills an own list in and shares it', async () => {
    const p = await render({}, withField());
    expect(p.text('childlists.note.text')).toEqual(['Am Samstag.']);
    await p.click('childlists.fill');
    await vi.waitFor(() => expect(p.every('form.edit.text')).toHaveLength(1));
    const typed = p.every('form.edit.text')[0] as HTMLTextAreaElement;
    expect(typed.value).toBe('alt');
    await p.type('form.edit.text', 'Apfel');
    p.api.fill.mockImplementationOnce(() => refused(GrpcStatus.PERMISSION_DENIED, 'late'));
    await p.click('childlists.fill.save');
    expect(p.text('childlists.fill.problem')[0]).toContain('Die Frist ist vorbei');
    await p.click('childlists.fill.save');
    expect(p.api.fill).toHaveBeenLastCalledWith(
      'fest',
      'f1',
      'leo',
      'leo',
      expect.objectContaining({ value: { $case: 'text', text: 'Apfel' } }),
    );
    expect(p.every('childlists.fill.form')).toHaveLength(0);

    const save = p.every('childlists.share.save')[0] as HTMLButtonElement;
    expect(save.disabled).toBe(true);
    await p.click('childlists.share.person', 1);
    await p.click('childlists.share.save');
    expect(p.api.share).toHaveBeenCalledWith('fest', ['petra', 'karin']);
    p.api.share.mockImplementationOnce(() => Promise.reject(new Error('offline')));
    await p.click('childlists.share.save');
    expect(p.every('childlists.share')[0]!.textContent).toContain('Das hat nicht');

    // Whoever has left the team is not among those it is given to, and does not count.
    TestBed.resetTestingModule();
    const later = await render({}, withField({ sharedWith: ['petra', 'gone'] }));
    expect(later.every('childlists.share')[0]!.textContent).toContain('(1)');
    await later.click('childlists.share.person', 0);
    await later.click('childlists.share.save');
    expect(later.api.share).toHaveBeenCalledWith('fest', []);
  });

  it('fills in only what opens and what is saved', async () => {
    const UNREADABLE = ChildListCellState.CHILD_LIST_CELL_STATE_UNREADABLE;
    const all = withField();
    const p = await render(
      {
        read: () => {
          const out = worked(all.lists[0]!.definition!);
          out.rows[0]!.cells[0]!.state = out.rows[0]!.cells[0]!.units[0]!.state = UNREADABLE;
          return Promise.resolve(out);
        },
      },
      all,
    );
    expect(p.text('childlists.cell')[0]).toContain('lässt sich nicht öffnen');
    expect(p.every('childlists.fill')).toHaveLength(1);
    // The answer of her own household is not hers to enter.
    TestBed.resetTestingModule();
    const hers = await render(
      {
        read: () => {
          const out = worked(all.lists[0]!.definition!);
          out.rows[0]!.cells[0]!.units[0]!.state = ChildListCellState.CHILD_LIST_CELL_STATE_NO_RIGHT;
          return Promise.resolve(out);
        },
      },
      withField(),
    );
    expect(hers.every('childlists.fill')).toHaveLength(1);
  });

  it('says what deleting a list takes along', async () => {
    for (const [asked, follows] of [
      [false, 'Die Antworten auf der Liste gehen verloren.'],
      [true, 'erfahren sie, dass die Fragen zurückgezogen sind.'],
    ] as const) {
      TestBed.resetTestingModule();
      const p = await render({}, withField({ asked }));
      await p.click('childlists.edit');
      await p.click('childlists.delete');
      expect(p.text('childlists.delete.follows')[0]).toContain(follows);
    }
  });

  it('fills in nothing while something is not saved', async () => {
    const p = await render({}, withField());
    await p.click('childlists.edit');
    await p.type('childlists.name', 'Sommerfest');
    expect(p.every('childlists.fill')).toHaveLength(0);
    expect(p.every('childlists.unsaved')).toHaveLength(1);
  });

  it('has no way to change a list of somebody else', async () => {
    const p = await render({}, withField({ mayChange: false, ownerName: 'Lukas Meier', sharedWith: [], asked: true }));
    expect(p.text('childlists.choose')[0]).toContain('Fest (von Lukas Meier)');
    await p.click('childlists.edit');
    for (const id of [
      'childlists.save',
      'childlists.delete',
      'childlists.share',
      'childlists.field.add',
      'childlists.field.edit',
    ])
      expect(p.every(id)).toHaveLength(0);
    expect(p.every('childlists.fill').length).toBeGreaterThan(0);
  });

  it('says when the lists do not load', async () => {
    const p = await render({ lists: () => Promise.reject(new Error('offline')) });
    expect(p.text('childlists.unloaded')).toEqual(['Die Liste konnte nicht geladen werden.']);
    await p.click('childlists.again');
    expect(p.api.read).not.toHaveBeenCalled();
  });

  it('writes the entries of the trail', async () => {
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('people', peopleDictionary);
    const says = (action: string, after: string) => emergencyListChange(i18n, { action, before: '', after });
    expect(says('CHILD_LIST_SEEN', '1|AHV-Nummer')).toBe('AHV-Nummer · 1 Kind');
    expect(says('CHILD_LIST_SEEN', '12|AHV-Nummer, Karte')).toBe('AHV-Nummer, Karte · 12 Kinder');
    expect(says('CHILD_LIST_TEMPLATE', 'Dorf')).toBe('Dorf');
    expect(says('CHILD_LIST_TEMPLATE', '')).toBe('Vorlage gelöscht');
  });
});

describe('ChildListsApi', () => {
  it('sends one opening for the page, puts the pieces together and follows the events', async () => {
    const calls: [string, Record<string, unknown>][] = [];
    const events = new Subject<unknown>();
    const answers: Record<string, unknown[]> = {
      ReadChildList: [
        { table: { total: { children: 2 } }, rows: [{ studentId: 'a' }] },
        { rows: [{ studentId: 'b' }] },
      ],
      PrintChildList: [
        { file: { fileName: 'x.pdf', data: new Uint8Array([1]) } },
        { file: { fileName: '', data: new Uint8Array([2]) } },
      ],
    };
    const request = (_: unknown, method: { name: string }, r: Record<string, unknown>) => {
      calls.push([method.name, r]);
      return of(...(answers[method.name] ?? [{}]));
    };
    TestBed.configureTestingModule({
      providers: [
        ChildListsApi,
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({ request }) } },
        {
          provide: EventStream,
          useValue: { of: (type: string) => (type.endsWith('.ChildListsChanged') ? events : EMPTY), snapshots: EMPTY },
        },
      ],
    });
    const api = TestBed.inject(ChildListsApi);
    const place = { siteId: 's', levelId: '', definition: undefined };
    const out = await api.read({ listId: 'x', ...place });
    expect(out.rows.map((r) => r.studentId)).toEqual(['a', 'b']);
    await api.read({ listId: 'x', ...place });
    expect(calls[0]![1]['openingId']).toBe(calls[1]![1]['openingId']);
    expect([...(await api.print({ listId: 'x', ...place })).data]).toEqual([1, 2]);
    await api.lists();
    await api.save('x', 1n, false, ChildListDefinition.create());
    await api.share('x', ['u']);
    await api.fill('x', 'f', 's', 'u', undefined);
    await api.remove('x', 1n);
    await api.choose(place);
    expect(calls.slice(3).map((c) => c[0])).toEqual([
      'ListChildLists',
      'SaveChildList',
      'ShareChildList',
      'FillChildList',
      'DeleteChildList',
      'SetListScope',
    ]);
    expect(calls.at(-1)![1]).toMatchObject({ list: 10, siteId: 's' });
    events.next({});
    expect(api.changes()).toBe(1);
  });
});
