import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { CoachListChild, ListCoach, ListHead } from '../../../gen/schulkern/core/v1/lists';
import { Role, WhoAmIResponse } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { CoachListPage } from './coach-list.page';
import { CoachList, ListsApi } from './lists.api';
import { NextCoach } from './next-year';
import { EarlyPart } from '../dates/early-part';
import { YearPartApi } from '../dates/parts.api';
import { listsDictionary } from './lists.i18n';

const child = (name: string, className: string, siteId: string, coachUserId: string) =>
  CoachListChild.fromPartial({ studentId: name, name, className, siteId, levelId: 'm', coachUserId });
const coach = (userId: string, name: string, siteIds: string[], mayCoach = true) =>
  ListCoach.fromPartial({ userId, heading: name.split(' ')[0], name, siteIds, mayCoach });

// REQ-CUST-GOV-065; UJ-17.S128, S129, E128, E129.
describe('the page of the coach list', () => {
  const coaches = [
    coach('lukas', 'Lukas Meier', ['s2'], false),
    coach('miriam', 'Miriam Hofer', ['s2']),
    coach('petra', 'Petra Lang', ['s1']),
    coach('ruth', 'Ruth Ammann', []),
  ];

  async function render(o: { canChange?: boolean; role?: Role; coaches?: ListCoach[]; prepared?: string } = {}) {
    const children = [
      child('Leo K.', '3./4. Klasse', 's2', 'lukas'),
      child('Mael W.', '3./4. Klasse', 's2', 'lukas'),
      child('Nora K.', 'OS 7/8', 's1', 'petra'),
      child('Tim A.', 'OS 7/8', 's1', ''),
    ];
    const calls: unknown[][] = [];
    let refuse: Error | null = null;
    const done = <T>(value: T) => (refuse ? Promise.reject(refuse) : Promise.resolve(value));
    const answer = (): CoachList => ({
      head: ListHead.fromPartial({
        sites: [
          { id: 's1', name: 'Lernwil' },
          { id: 's2', name: 'Spielhausen' },
        ],
        levels: [{ id: 'm', name: 'Mittelstufe' }],
        scope: { siteId: '', levelId: '' },
      }),
      years: [{ id: 'y1', name: '2026/27' }],
      yearId: 'y1',
      preparedYearId: o.prepared ?? '',
      canChange: o.canChange ?? true,
      coaches: o.coaches ?? coaches,
      children: children.map((c) => ({ ...c })),
    });
    TestBed.overrideComponent(CoachListPage, { remove: { providers: [NextCoach] } });
    TestBed.overrideComponent(EarlyPart, { remove: { providers: [YearPartApi] } });
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: YearPartApi, useValue: { changes: signal(0), get: () => Promise.resolve({}) } },
        {
          provide: NextCoach,
          useValue: {
            set: (year: string, id: string, to: string) => {
              calls.push(['next', year, id, to]);
              if (!refuse) children.find((c) => c.studentId === id)!.coachUserId = to;
              return done(undefined);
            },
          },
        },
        {
          provide: SessionStore,
          useValue: {
            view: signal(o.role ?? Role.ROLE_SECRETARY),
            features: () => ['health'],
            me: signal(WhoAmIResponse.fromPartial({ today: { year: 2027, month: 1, day: 11 } })),
          },
        },
        {
          provide: ListsApi,
          useValue: {
            changes: signal(0),
            coaches: () => Promise.resolve(answer()),
            choose: () => Promise.resolve(),
            moveCoach: (id: string, to: string, message: string) => {
              calls.push(['move', id, to, message]);
              if (!refuse) children.find((c) => c.studentId === id)!.coachUserId = to;
              return done(undefined);
            },
            coachesPdf: (...args: unknown[]) => {
              calls.push(['pdf', ...args]);
              return Promise.reject(new Error('no file in this test'));
            },
          },
        },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('lists', listsDictionary);
    const fixture = TestBed.createComponent(CoachListPage);
    document.body.append(fixture.nativeElement);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const all = (id: string, root: ParentNode = el) => [
      ...root.querySelectorAll<HTMLElement>(`[data-e2e="lists.${id}"]`),
    ];
    const text = (id: string) => all(id).map((e) => e.textContent!.replace(/\s+/g, ' ').trim());
    const act = async (target: HTMLElement, value?: string) => {
      if (value === undefined) target.click();
      else {
        (target as HTMLInputElement).value = value;
        target.dispatchEvent(new Event(target.tagName === 'SELECT' ? 'change' : 'input'));
      }
      await fixture.whenStable();
    };
    const groups = () => text('coach.name').map((name, i) => [name, text('coach.count')[i]]);
    const pick = (i: number) => all('coachee.coach')[i] as HTMLSelectElement;
    return {
      all,
      text,
      act,
      calls,
      groups,
      pick,
      refuse: (e: Error | null) => (refuse = e),
    };
  }

  it('has each child once under her coach, and whoever has none last', async () => {
    const p = await render();
    expect(p.groups()).toEqual([
      ['Lukas', '2 Kinder'],
      ['Petra', '1 Kind'],
      ['Noch ohne Coach', '1 Kind'],
    ]);
    expect(p.text('coachee.name')).toEqual(['Leo K.', 'Mael W.', 'Nora K.', 'Tim A.']);
    // The coaches of the child's site, those of no known one, and always the one she has.
    const names = (i: number) => [...p.pick(i).options].map((o) => o.textContent!.trim());
    expect(names(0)).toEqual(['Lukas Meier', 'Miriam Hofer', 'Ruth Ammann']);
    expect(names(3)).toEqual(['Coach wählen', 'Petra Lang', 'Ruth Ammann']);
    await p.act(p.all('coaches.coach')[0]!, 'petra');
    expect(p.groups()).toEqual([['Petra', '1 Kind']]);
  });

  it('changes a coach in the row and says so', async () => {
    const p = await render();
    await p.act(p.all('coaches.message')[0]!, ' Ab heute ');
    await p.act(p.pick(0), 'miriam');
    expect(p.calls).toEqual([['move', 'Leo K.', 'miriam', 'Ab heute']]);
    expect(p.groups().slice(0, 2)).toEqual([
      ['Lukas', '1 Kind'],
      ['Miriam', '1 Kind'],
    ]);
    expect(p.text('coaches.note')).toEqual(['Leo K.: Lukas Meier → Miriam Hofer']);
    expect((p.all('coaches.message')[0] as HTMLInputElement).value).toBe('');
    expect(document.activeElement).toBe(p.all('coaches.note')[0]);
  });

  it('says when a change did not happen', async () => {
    const p = await render();
    p.refuse(new Error('offline'));
    await p.act(p.pick(0), 'miriam');
    expect(p.text('coaches.failed')).toEqual(['Der Coach wurde nicht gewechselt. Bitte nochmals versuchen.']);
    expect(p.pick(0).value).toBe('lukas');
  });

  it('is to read only for a teacher and the care staff, who has it and what is allowed', async () => {
    const p = await render({ canChange: false, role: Role.ROLE_CARE_STAFF });
    expect(p.all('coachee.coach')).toHaveLength(0);
    expect(p.all('coaches.message')).toHaveLength(0);
    const tabs = [...document.querySelectorAll('[data-e2e^="people.tab."]')].map((x) => x.getAttribute('data-e2e'));
    expect(tabs.slice(-3)).toEqual(['people.tab.coaches', 'people.tab.allowed', 'people.tab.own']);
  });

  it('prints what is chosen, each coach on a page of her own when asked', async () => {
    const p = await render();
    await p.act(p.all('coaches.paged')[0]!);
    await p.act(p.all('coaches.coach')[0]!, 'petra');
    await p.act(p.all('coaches.pdf')[0]!);
    expect(p.calls).toEqual([['pdf', 'y1', { siteId: '', levelId: '' }, 'petra', true, undefined]]);
    expect(p.all('coaches.notPrinted')).toHaveLength(1);
  });

  it('changes a coach of the year in preparation there, and tells nobody (UJ-07.S23, S43)', async () => {
    const p = await render({ prepared: 'y1' });
    expect(p.text('prepared')).toEqual(['In Vorbereitung']);
    expect(p.all('coaches.year')[0]!.textContent).toContain('2026/27 · In Vorbereitung');
    expect(p.all('coaches.message')).toHaveLength(0);
    expect(p.all('coaches.told')).toHaveLength(0);
    expect(p.text('coaches.quiet')[0]).toContain('niemand wird informiert');
    await p.act(p.pick(0), 'miriam');
    expect(p.calls).toEqual([['next', 'y1', 'Leo K.', 'miriam']]);
    expect(p.groups()[0]).toEqual(['Lukas', '1 Kind']);
    p.refuse(new GrpcError(GrpcStatus.ABORTED, 'stale'));
    await p.act(p.pick(0), 'ruth');
    expect(p.text('coaches.failed')).toHaveLength(1);
    expect(p.pick(0).value).toBe('lukas');
  });
});
