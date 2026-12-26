import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { YearOpenKind, YearOpenPoint, type YearPreparation } from '../../../gen/schulkern/core/v1/school_year';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { PartMissing } from '../dates/missing-card';
import { YearPartApi } from '../dates/parts.api';
import { I18n } from '../i18n/i18n';
import { peopleDictionary } from '../people/people.i18n';
import { SessionStore } from '../rpc/session.store';
import { SchoolYearApi } from './school-year.api';
import { schoolYearDictionary } from './school-year.i18n';
import { SchoolYearPage } from './school-year.page';

const group = { newGroup: false, ruleDiffers: false, ruleClassName: '', version: 4n };
const year = (patch: Partial<YearPreparation> = {}): YearPreparation => ({
  yearId: 'y1',
  name: '2027/28',
  firstDay: { year: 2027, month: 8, day: 16 },
  lastDay: { year: 2028, month: 7, day: 7 },
  children: 47,
  goUp: 46,
  changeLevel: 8,
  finish: 9,
  go: 1,
  repeat: 0,
  teachers: [{ id: 't', name: 'Petra Lang' }],
  sites: [],
  open: [],
  enter: 1,
  withoutClass: 1,
  groups: [
    {
      ...group,
      fromClassId: 'a',
      fromClassName: 'OS 7/8',
      grade: 11,
      children: 4,
      toClassId: 'b',
      toClassName: 'OS 8/9',
    },
    {
      fromClassId: 'a',
      fromClassName: 'OS 7/8',
      grade: 10,
      children: 3,
      toClassId: '',
      toClassName: '',
      newGroup: true,
      ruleDiffers: true,
      ruleClassName: '',
      version: 0n,
    },
    {
      ...group,
      fromClassId: 'c',
      fromClassName: 'Basisstufe',
      grade: 3,
      children: 2,
      toClassId: 'd',
      toClassName: 'Basisstufe',
      ruleDiffers: true,
      ruleClassName: '3./4. Klasse',
      version: 6n,
    },
  ],
  classes: [
    {
      id: 'b',
      name: 'OS 8/9',
      classTeacherName: 'Simon Hunziker',
      children: 9,
      places: 0,
      siteId: '',
      classTeacherUserId: 't',
    },
    { id: 'd', name: 'Basisstufe', classTeacherName: '', children: 7, places: 6, siteId: '', classTeacherUserId: '' },
  ],
  ...patch,
});

describe('SchoolYearPage', () => {
  async function render(answer: () => Promise<YearPreparation | undefined>, view = Role.ROLE_SCHOOL_ADMIN) {
    const changes = signal(0);
    const done = () => Promise.resolve();
    const api = { changes, preparation: answer, move: vi.fn(done), saveClass: vi.fn(done), removeClass: vi.fn(done) };
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: SchoolYearApi, useValue: api },
        { provide: SessionStore, useValue: { view: () => view } },
        { provide: YearPartApi, useValue: { changes: signal(0), get: () => Promise.resolve({}) } },
      ],
    });
    // The page brings this card on its own, at any moment of a test.
    TestBed.overrideComponent(PartMissing, { remove: { providers: [YearPartApi] } });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('schoolyear', schoolYearDictionary);
    await i18n.register('people', peopleDictionary);
    const fixture = TestBed.createComponent(SchoolYearPage);
    const el: HTMLElement = fixture.nativeElement;
    const settle = async () => {
      for (let i = 0; i < 20; i++) await Promise.resolve();
      await fixture.whenStable();
    };
    await settle();
    const text = (id: string) =>
      [...el.querySelectorAll(`[data-e2e="${id}"]`)].map((x) => x.textContent!.replace(/\s+/g, ' ').trim());
    return { el, text, changes, settle, api };
  }

  it('shows the numbers, where each group goes and what does not fit any more', async () => {
    const { el, text } = await render(() => Promise.resolve(year()));
    expect(text('schoolyear.title')).toEqual(['Schuljahr 2027/28']);
    expect(text('schoolyear.days')).toEqual(['16.08.2027 bis 07.07.2028']);
    expect(text('schoolyear.number.children')[0]).toContain('1 neu');
    expect(text('schoolyear.number.goUp')[0]).toContain('8 wechseln die Stufe');
    expect(text('schoolyear.number.open')[0]).toContain('noch offen');
    expect(text('schoolyear.number.go')).toEqual(['Gehen109 schliessen ab']);
    const chosen = [...el.querySelectorAll<HTMLSelectElement>('[data-e2e="schoolyear.group.to"]')].map(
      (x) => x.selectedOptions[0]!.text,
    );
    expect(chosen).toEqual(['OS 8/9', 'einzeln entscheiden', 'Basisstufe']);
    const groups = text('schoolyear.group');
    expect(groups[0]).toMatch(/^OS 7\/8OS 9 · 4 Kinder/);
    expect(groups[1]).toContain('Neue GruppeVorschlag wäre jetzt offen');
    expect(groups[2]).toContain('Vorschlag wäre jetzt 3./4. Klasse');
    expect(text('schoolyear.class')).toEqual([
      'OS 8/9Simon Hunziker9 Kinder',
      'Basisstufeohne Klassenlehrpersonzu gross7 Kinder, 6 Plätze',
    ]);
  });

  it('names what is still open, each point with the way to its children (UJ-07.S24)', async () => {
    const none = await render(() => Promise.resolve(year()));
    expect(none.text('schoolyear.open.none')).toEqual(['Nichts ist offen.']);
    TestBed.resetTestingModule();
    const names = ['Mara Egli', 'Leo Keller', 'Mia Roth', 'Tim Aebi', 'Ben Kaufmann', 'Laura Dubach', 'Emma Vogel'];
    const point = (id: string, kind: YearOpenKind, more: Partial<YearOpenPoint> = {}) =>
      YearOpenPoint.fromPartial({ id, kind, studentIds: ['a'], names: ['Mara Egli'], ...more });
    const open = [
      point('CLASS_FULL:b', YearOpenKind.YEAR_OPEN_KIND_CLASS_FULL, { classNames: ['OS 7/8'], places: 12 }),
      point('CHANGED', YearOpenKind.YEAR_OPEN_KIND_CHANGED, { studentIds: names, names }),
      point('LEAVES:t', YearOpenKind.YEAR_OPEN_KIND_LEAVES, { personName: 'Simon Hunziker', classNames: ['OS 9'] }),
      point('NEW_GROUP:a/3', YearOpenKind.YEAR_OPEN_KIND_NEW_GROUP, { classNames: ['Basisstufe'], grade: 3 }),
      point('GROUP_DIFFERS:a/4', YearOpenKind.YEAR_OPEN_KIND_GROUP_DIFFERS, { classNames: ['OS 7/8'], grade: 10 }),
    ];
    const { el, text } = await render(() => Promise.resolve(year({ open })));
    expect(text('schoolyear.open.point.title')).toEqual([
      'Klasse zu gross: OS 7/8',
      'Laufendes Jahr hat sich geändert',
      'Coach oder Klassenlehrperson tritt aus: Simon Hunziker',
      'Neue Gruppe: Basisstufe, 1. Klasse',
      'Gruppe prüfen: OS 7/8, OS 8',
    ]);
    const says = text('schoolyear.open.point.text');
    expect(says[1]).toBe('7 Kinder: Mara Egli, Leo Keller, Mia Roth, Tim Aebi, Ben Kaufmann und 2 weitere');
    expect(says[2]).toBe('Klassenlehrperson von OS 9 · Coach von Mara Egli');
    expect(says[4]).toBe('Vorschlag wäre jetzt offen');
    const way = el.querySelectorAll('[data-e2e="schoolyear.open.point"]')[2]!.getAttribute('href')!;
    expect(decodeURIComponent(way)).toBe('/school-year/children?point=LEAVES:t');
  });

  it('leads from each number to the children it counts', async () => {
    const { el } = await render(() => Promise.resolve(year()));
    const to = [...el.querySelectorAll<HTMLAnchorElement>('.sk-sy-stat')].map(
      (a) => a.getAttribute('href')!.split('=')[1],
    );
    expect(to).toEqual(['all', 'goUp', 'repeats', 'goes', 'noClass']);
  });

  it('sends a group elsewhere, confirms one that does not fit, and adds a class', async () => {
    const { el, api, settle, text } = await render(() => Promise.resolve(year()));
    const [first, , third] = [...el.querySelectorAll<HTMLSelectElement>('[data-e2e="schoolyear.group.to"]')];
    first!.value = 'd';
    first!.dispatchEvent(new Event('change'));
    await settle();
    expect(api.move).toHaveBeenLastCalledWith({
      yearId: 'y1',
      fromClassId: 'a',
      grade: 11,
      toClassId: 'd',
      version: 4n,
    });
    third!.closest('li')!.querySelector<HTMLButtonElement>('[data-e2e="schoolyear.group.keep"]')!.click();
    await settle();
    expect(api.move).toHaveBeenLastCalledWith({
      yearId: 'y1',
      fromClassId: 'c',
      grade: 3,
      toClassId: 'd',
      version: 6n,
    });

    // Nothing saved: the page says so, and the select shows where the group goes.
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    api.move.mockImplementationOnce(() => Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale')));
    first!.value = 'd';
    first!.dispatchEvent(new Event('change'));
    await settle();
    expect(first!.value).toBe('b');
    expect(text('schoolyear.problem')[0]).toContain('Gespeichert ist nichts');
    expect(warn).toHaveBeenCalledOnce();

    const press = async (id: string) => {
      el.querySelector<HTMLElement>(`[data-e2e="${id}"]`)!.click();
      await settle();
    };
    await press('schoolyear.class.add');
    await press('schoolyear.class.save');
    expect(text('schoolyear.class.form')[0]).toContain('Bitte einen Namen eingeben.');
    expect(api.saveClass).not.toHaveBeenCalled();
    const name = el.querySelector<HTMLInputElement>('[data-e2e="schoolyear.class.name"]')!;
    name.value = ' OS 9 ';
    name.dispatchEvent(new Event('input'));
    const places = el.querySelector<HTMLInputElement>('[data-e2e="schoolyear.class.places"]')!;
    places.value = '12';
    places.dispatchEvent(new Event('input'));
    await press('schoolyear.class.save');
    expect(api.saveClass).toHaveBeenCalledWith({
      yearId: 'y1',
      classId: '',
      fields: { name: 'OS 9', siteId: '', classTeacherUserId: '', places: 12 },
      opened: undefined,
    });
    expect(text('schoolyear.class.form')).toEqual([]);
  });

  it('keeps a half-filled class: it asks before another one opens, and loads the new state after a change', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    let answer = year();
    const { el, api, settle, text } = await render(() => Promise.resolve(answer));
    const press = async (id: string, i = 0) => {
      el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)[i]!.click();
      await settle();
    };
    const name = () => el.querySelector<HTMLInputElement>('[data-e2e="schoolyear.class.name"]')!;
    const type = async (v: string) => {
      name().value = v;
      name().dispatchEvent(new Event('input'));
      await settle();
    };
    await press('schoolyear.class.edit', 0);
    await type('OS 8');
    await press('schoolyear.class.edit', 1);
    await press('shell.leave.stay');
    expect(name().value).toBe('OS 8');

    api.saveClass.mockImplementationOnce(() => Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale')));
    answer = year({ classes: answer.classes.map((c) => (c.id === 'b' ? { ...c, name: 'OS 8/9 neu' } : c)) });
    await press('schoolyear.class.save');
    expect(text('schoolyear.class.stale')[0]).toContain('gespeichert ist nichts davon');
    expect(name().value).toBe('OS 8');
    await press('schoolyear.class.reload');
    expect(name().value).toBe('OS 8/9 neu');
    await type('OS 8');
    await press('schoolyear.class.save');
    expect(api.saveClass).toHaveBeenLastCalledWith(
      expect.objectContaining({ classId: 'b', opened: expect.objectContaining({ name: 'OS 8/9 neu' }) }),
    );

    await press('schoolyear.class.edit', 0);
    await type('OS 7');
    await press('schoolyear.class.edit', 1);
    await press('shell.leave.go');
    expect(name().value).toBe('Basisstufe');
  });

  it('follows the current year and keeps the last answer when one fails', async () => {
    let answer = () => Promise.resolve(year());
    const { el, text, changes, settle } = await render(() => answer());
    answer = () => Promise.resolve(year({ children: 46, enter: 0, withoutClass: 0 }));
    changes.set(1);
    await settle();
    expect(text('schoolyear.number.children')[0]).toContain('niemand neu');
    expect(text('schoolyear.number.open')).toEqual([]);
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    answer = () => Promise.reject(new Error('gone'));
    changes.set(2);
    await settle();
    expect(el.querySelector('[role="alert"]')!.textContent).toContain('konnte nicht geladen werden');
    expect(text('schoolyear.title')).toEqual(['Schuljahr 2027/28']);
    expect(warn).toHaveBeenCalledOnce();
  });

  it('says who creates the year while none is in preparation', async () => {
    const admin = await render(() => Promise.resolve(undefined));
    expect(admin.text('schoolyear.none')[0]).toContain('Lege es in den Einstellungen');
    expect(admin.text('schoolyear.none.create')).toEqual(['Zu den Einstellungen']);
    TestBed.resetTestingModule();
    const office = await render(() => Promise.resolve(undefined), Role.ROLE_SECRETARY);
    expect(office.text('schoolyear.none')[0]).toContain('Die Schulleitung legt es an.');
    expect(office.text('schoolyear.none.create')).toEqual([]);
  });
});
