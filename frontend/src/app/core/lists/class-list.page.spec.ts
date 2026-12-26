import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { ClassListChild, ListHead, ListKind } from '../../../gen/schulkern/core/v1/lists';
import { Role, WhoAmIResponse } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { School } from '../school';
import { ClassListPage } from './class-list.page';
import { ClassList, ListsApi } from './lists.api';
import { listsDictionary } from './lists.i18n';
import { EarlyPart } from '../dates/early-part';
import { YearPartApi } from '../dates/parts.api';
import { PlaceChoice } from './place-filter';

const child = (name: string, className: string, siteId: string, levelId: string, coachName: string) =>
  ClassListChild.fromPartial({
    studentId: name,
    firstName: name.split(' ')[0],
    lastName: name.split(' ')[1],
    className,
    siteId,
    levelId,
    coachName,
  });

// REQ-CUST-GOV-050, -052; UJ-17.S125 to S127, E127.
describe('the page of the class list', () => {
  const head = {
    sites: [
      { id: 's1', name: 'Lernwil' },
      { id: 's2', name: 'Spielhausen' },
    ],
    levels: [
      { id: 'k', name: 'Kindergarten' },
      { id: 'o', name: 'Oberstufe' },
    ],
    scope: { siteId: 's1', levelId: 'o' },
  };
  const years = [
    { id: 'y2', name: '2027/28' },
    { id: 'y1', name: '2026/27' },
  ];
  const children = [
    child('Mia Frei', 'Basisstufe', 's2', 'k', 'Miriam Hofer'),
    child('Ben Aeschlimann', 'Basisstufe', 's2', 'k', 'Miriam Hofer'),
    child('Nora Keller', 'OS 7/8', 's1', 'o', 'Lukas Meier'),
    child('Lara Wenger', 'OS 7/8', 's1', 'o', 'Petra Lang'),
  ];

  async function render(
    o: { head?: object; children?: ClassListChild[]; prepared?: string; coachesHidden?: boolean; gone?: boolean } = {},
  ) {
    const asked: string[] = [];
    const chosen: [ListKind, PlaceChoice][] = [];
    const printed: unknown[] = [];
    const answer = (yearId: string): ClassList => ({
      head: ListHead.fromPartial({ ...head, ...o.head }),
      years,
      yearId: yearId || 'y1',
      preparedYearId: o.prepared ?? '',
      coachesHidden: o.coachesHidden ?? false,
      children: yearId === 'y2' ? [] : (o.children ?? children),
    });
    TestBed.overrideComponent(EarlyPart, { remove: { providers: [YearPartApi] } });
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: YearPartApi, useValue: { changes: signal(0), get: () => Promise.resolve({}) } },
        {
          provide: SessionStore,
          useValue: {
            view: signal(Role.ROLE_TEACHER),
            features: () => [],
            me: signal(WhoAmIResponse.fromPartial({ today: { year: 2027, month: 1, day: 11 } })),
          },
        },
        { provide: School, useValue: { name: signal('Spiel-Schule') } },
        {
          provide: ListsApi,
          useValue: {
            changes: signal(0),
            classes: (year: string) => {
              asked.push(year);
              if (o.gone && year) return Promise.reject(new GrpcError(GrpcStatus.NOT_FOUND, 'year'));
              return Promise.resolve(answer(year));
            },
            choose: (list: ListKind, c: PlaceChoice) => {
              chosen.push([list, c]);
              return Promise.resolve();
            },
            classesPdf: (...args: unknown[]) => {
              printed.push(args);
              return Promise.reject(new Error('no file in this test'));
            },
          },
        },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('lists', listsDictionary);
    const fixture = TestBed.createComponent(ClassListPage);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
    const text = (id: string) => all(id).map((e) => e.textContent!.replace(/\s+/g, ' ').trim());
    const act = async (id: string, value?: string) => {
      const target = all(id)[0]!;
      if (value === undefined) target.click();
      else {
        (target as HTMLInputElement).value = value;
        target.dispatchEvent(new Event(target.tagName === 'SELECT' ? 'change' : 'input'));
      }
      await fixture.whenStable();
    };
    return { el, all, text, act, asked, chosen, printed };
  }

  it('opens on her site and level, and its numbers follow the filter and the search', async () => {
    const p = await render();
    expect(p.el.querySelector('h1')!.textContent).toContain('Spiel-Schule – Klassenliste 2026/27');
    expect(p.text('lists.level.count')).toEqual(['Oberstufe: 2 Kinder']);
    expect(p.all('lists.class.site')).toHaveLength(0);
    await p.act('lists.filter.site', '');
    await p.act('lists.filter.level', '');
    expect(p.chosen.at(-1)).toEqual([ListKind.LIST_KIND_CLASSES, { siteId: '', levelId: '' }]);
    expect(p.text('lists.class.count')).toEqual(['2 Kinder', '2 Kinder']);
    expect(p.text('lists.class.site')).toEqual(['Spielhausen', 'Lernwil']);
    await p.act('lists.classes.column', 'coach');
    await p.act('lists.classes.search', 'lukas');
    expect(p.text('lists.classes.count')).toEqual(['1 von 4 Kindern']);
    expect(p.text('lists.level.count')).toEqual(['Oberstufe: 1 Kind']);
    expect(p.text('lists.classes.total')).toEqual(['Total: 1 Kind']);
    expect(p.text('lists.printed')).toEqual(['Stand: 11.01.2027 · Alle Standorte · Alle Stufen · 1 von 4 Kindern']);
  });

  it('prints what it shows in its order, with the coach only when asked for', async () => {
    const p = await render({ head: { scope: {} } });
    await p.act('lists.classes.pdf');
    await p.act('lists.classes.withCoach');
    await p.act('lists.classes.sort', 'firstName');
    await p.act('lists.classes.pdf');
    const everywhere = { siteId: '', levelId: '' };
    expect(p.printed).toEqual([
      ['y1', everywhere, ['Ben Aeschlimann', 'Mia Frei', 'Nora Keller', 'Lara Wenger'], false, undefined],
      ['y1', everywhere, ['Ben Aeschlimann', 'Mia Frei', 'Lara Wenger', 'Nora Keller'], true, undefined],
    ]);
    expect(p.all('lists.classes.notPrinted')).toHaveLength(1);
    expect(p.all('lists.level')[0]!.classList.contains('sk-cg--coach')).toBe(true);
  });

  it('shows another school year, also one without classes, and offers no file then', async () => {
    const p = await render();
    await p.act('lists.classes.year', 'y2');
    expect(p.asked).toEqual(['', 'y2']);
    expect(p.text('lists.classes.none')).toEqual(['Für 2027/28 sind noch keine Klassen erfasst.']);
    expect((p.all('lists.classes.pdf')[0] as HTMLButtonElement).disabled).toBe(true);
    await p.act('lists.classes.year', 'y1');
    expect(p.text('lists.pupil.lastName')).toEqual(['Keller', 'Wenger']);
  });

  it('says why a teacher of a school that shows her only her sites finds nobody', async () => {
    const empty = { sites: [], levels: [], ownSiteOnly: true };
    for (const [head, want] of [
      [{ noOwnSite: true }, 'Du hast keine Klasse und keine Coachees.'],
      [{ othersOnly: true }, 'An deinen Standorten ist für dieses Schuljahr noch niemand in einer Klasse.'],
      [{}, 'Für 2026/27 sind noch keine Klassen erfasst.'],
    ] as const) {
      const p = await render({ head: { ...empty, ...head }, children: [] });
      expect(p.text('lists.classes.none')[0]).toContain(want);
      TestBed.resetTestingModule();
    }
  });

  it('has no heading for one level or one class', async () => {
    const one = { sites: [], levels: head.levels.slice(1), scope: {} };
    const p = await render({ head: one, children: children.slice(2) });
    expect(p.all('lists.level.name')).toHaveLength(0);
    expect(p.all('lists.level.count')).toHaveLength(0);
    expect(p.el.querySelector('caption')!.classList.contains('sk-vh')).toBe(true);
    expect(p.text('lists.classes.total')).toEqual(['Total: 2 Kinder']);
  });

  it('leads out of a search that finds nobody', async () => {
    const p = await render();
    await p.act('lists.classes.search', 'zzz');
    expect(p.text('search.none')[0]).toContain('Niemand gefunden.');
    expect(p.all('lists.class')).toHaveLength(0);
    document.body.append(p.el);
    await p.act('search.clear');
    expect(document.activeElement).toBe(p.all('lists.classes.search')[0]);
    expect(p.text('lists.pupil.lastName')).toEqual(['Keller', 'Wenger']);
  });

  it('shows the year in preparation without the coaches to whoever has the classes alone (UJ-07.S44)', async () => {
    const p = await render({ prepared: 'y1', coachesHidden: true });
    expect(p.text('lists.prepared')).toEqual(['In Vorbereitung']);
    expect(p.all('lists.pupil.coach')).toHaveLength(0);
    expect(p.all('lists.classes.withCoach')).toHaveLength(0);
    expect(p.text('lists.classes.column')[0]).not.toContain('Coach');
    await p.act('lists.classes.pdf');
    expect((p.printed[0] as unknown[])[3]).toBe(false);
  });

  it('goes back to the running year when the one it asked for is not there any more', async () => {
    const p = await render({ gone: true });
    await p.act('lists.classes.year', 'y2');
    expect(p.asked).toEqual(['', 'y2', '']);
    expect(p.all('lists.classes.failed')).toHaveLength(0);
    expect(p.text('lists.pupil.lastName').length).toBeGreaterThan(0);
  });
});
