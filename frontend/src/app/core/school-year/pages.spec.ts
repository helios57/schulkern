import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import type { Type } from '@angular/core';
import {
  YearOpenKind,
  YearOpenPoint,
  type YearStudent,
  type YearStudentSave,
} from '../../../gen/schulkern/core/v1/school_year';
import { I18n } from '../i18n/i18n';
import { peopleDictionary } from '../people/people.i18n';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { SessionStore } from '../rpc/session.store';
import { YearChildPage } from './child.page';
import { YearChildrenPage } from './children.page';
import { child } from './children.testing';
import { YearResetPage } from './reset.page';
import { SchoolYearApi, Undo } from './school-year.api';
import { schoolYearDictionary } from './school-year.i18n';

/** The two pages of the children against a server that keeps versions, as SaveYearStudents does. */
async function render<T>(
  page: Type<T>,
  students: YearStudent[],
  params: Record<string, string> = {},
  open: YearOpenPoint[] = [],
) {
  const changes = signal(0);
  const saved: YearStudentSave[][] = [];
  const server: { students: YearStudent[]; open: YearOpenPoint[] } = { students, open };
  const preview = {
    choices: 1,
    moves: 0,
    classes: 0,
    entries: 0,
    holidays: 2,
    removable: true,
    state: 'a',
    teamHasParts: false,
  };
  const seen = (_: string, state: string) =>
    state === preview.state ? Promise.resolve() : Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale'));
  const api = {
    changes,
    preview,
    preparation: () => Promise.resolve({ yearId: 'y1', name: '2027/28', open: server.open }),
    previewReset: () => Promise.resolve({ ...preview }),
    reset: vi.fn(seen),
    remove: vi.fn(seen),
    undo: signal<Undo | null>(null),
    students: (id = '') =>
      Promise.resolve({
        yearId: 'y1',
        yearName: '2027/28',
        firstDay: undefined,
        lastDay: undefined,
        students: server.students.filter((s) => !id || s.studentId === id),
        classes: [
          { id: 'b', name: 'Basisstufe' },
          { id: 'c', name: '3./4. Klasse' },
        ],
        levels: [{ id: 'p', name: 'Primarschule' }],
        coaches: [{ id: 'l', name: 'Petra Lang' }],
      }),
    save: (_: string, saves: YearStudentSave[]) => {
      const stale = saves.some((x) => server.students.find((s) => s.studentId === x.studentId)!.version !== x.version);
      if (stale) return Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale'));
      saved.push(saves);
      server.students = server.students.map((s) => {
        const x = saves.find((y) => y.studentId === s.studentId);
        return x ? { ...s, choice: x.choice, version: s.version + 1n } : s;
      });
      return Promise.resolve(saves.map((x) => ({ studentId: x.studentId, version: x.version + 1n })));
    },
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: SchoolYearApi, useValue: api },
      { provide: SessionStore, useValue: { view: () => Role.ROLE_SCHOOL_ADMIN } },
      {
        provide: ActivatedRoute,
        useValue: { snapshot: { paramMap: convertToParamMap(params), queryParamMap: convertToParamMap(params) } },
      },
    ],
  });
  const go = vi.spyOn(TestBed.inject(Router), 'navigateByUrl').mockResolvedValue(true);
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('schoolyear', schoolYearDictionary);
  await i18n.register('people', peopleDictionary);
  const fixture = TestBed.createComponent(page);
  const el: HTMLElement = fixture.nativeElement;
  const settle = async () => {
    // Twice: an effect that loads runs only while the page settles, and what it loaded is drawn after that.
    for (let round = 0; round < 2; round++) {
      for (let i = 0; i < 30; i++) await Promise.resolve();
      await fixture.whenStable();
    }
  };
  const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
  const at = (id: string) => all(id)[0];
  const press = async (id: string) => {
    at(id)!.click();
    await settle();
  };
  const choose = async (id: string, value: string) => {
    const select = at(id) as HTMLSelectElement;
    select.value = value;
    select.dispatchEvent(new Event('change'));
    await settle();
  };
  await settle();
  const texts = (id: string) => all(id).map((x) => x.textContent!.replace(/\s+/g, ' ').trim());
  return { all, at, press, choose, texts, settle, api, server, saved, go, changes };
}

const three = () => [
  child({ studentId: 'ben', firstName: 'Ben', lastName: 'Aeschlimann' }),
  child(),
  child({ studentId: 'nils', firstName: 'Nils', lastName: 'Jost' }),
];

describe('the children of the year in preparation', () => {
  it('changes many children in one step, and brings back exactly what stood there', async () => {
    const { at, press, choose, texts, saved } = await render(YearChildrenPage, three());
    expect(texts('schoolyear.children.count')).toEqual(['3 Kinder']);
    await press('schoolyear.children.all');
    await press('schoolyear.children.edit');
    expect(texts('schoolyear.step.names')).toEqual(['Ben Aeschlimann, Mara Egli, Nils Jost']);
    expect((at('schoolyear.step.save') as HTMLButtonElement).disabled).toBe(true);
    await choose('schoolyear.step.coach', 'l');
    await press('schoolyear.step.save');
    expect(saved[0]!.map((x) => [x.studentId, x.version, x.choice!.coachUserId])).toEqual([
      ['ben', 0n, 'l'],
      ['mara', 0n, 'l'],
      ['nils', 0n, 'l'],
    ]);
    expect(texts('schoolyear.done')).toEqual(['3 Kinder geändert. Niemand wird benachrichtigt.']);
    await press('schoolyear.undo');
    expect(saved[1]!.map((x) => [x.studentId, x.version, x.choice!.coachUserId])).toEqual([
      ['ben', 1n, undefined],
      ['mara', 1n, undefined],
      ['nils', 1n, undefined],
    ]);
    expect(texts('schoolyear.done')).toEqual(['Es ist wieder wie vorher. Niemand wird benachrichtigt.']);
    expect(at('schoolyear.undo')).toBeUndefined();
  });

  it('saves nothing when somebody else changed one of them, and says so', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    const { press, choose, texts, saved, server } = await render(YearChildrenPage, three());
    await press('schoolyear.children.all');
    await press('schoolyear.children.edit');
    await choose('schoolyear.step.stays', 'goes');
    server.students = server.students.map((s) => (s.studentId === 'nils' ? { ...s, version: 7n } : s));
    await press('schoolyear.step.save');
    expect(saved).toEqual([]);
    expect(texts('schoolyear.problem')[0]).toContain('Gespeichert ist nichts');
    expect(warn).toHaveBeenCalledOnce();
  });

  it('opens with the filter of the overview, and changes nobody the list does not show', async () => {
    const { press, texts, all } = await render(
      YearChildrenPage,
      [...three(), child({ studentId: 'x', changed: true })],
      {
        show: 'changed',
      },
    );
    expect(all('schoolyear.child')).toHaveLength(1);
    await press('schoolyear.children.all');
    expect(texts('schoolyear.children.edit')).toEqual(['1 Kind ändern']);
  });
});

describe('the children of an open point', () => {
  it('shows exactly them, all on request, and says when it is settled (UJ-07.S24)', async () => {
    const point = YearOpenPoint.fromPartial({
      id: 'CHANGED',
      kind: YearOpenKind.YEAR_OPEN_KIND_CHANGED,
      studentIds: ['nils'],
      names: ['Nils Jost'],
    });
    const p = await render(YearChildrenPage, three(), { point: 'CHANGED' }, [point]);
    expect(p.texts('schoolyear.child.name')).toEqual(['Nils Jost']);
    expect(p.texts('schoolyear.point')[0]).toContain('Laufendes Jahr hat sich geändert');
    p.server.open = [];
    p.changes.set(1);
    await p.settle();
    expect(p.texts('schoolyear.point')[0]).toContain('Dieser Punkt ist erledigt.');
    await p.press('schoolyear.point.all');
    expect(p.all('schoolyear.child')).toHaveLength(3);
  });
});

describe('one child in the year in preparation', () => {
  it('saves what stands by hand and goes back to the list', async () => {
    const { at, press, choose, texts, saved, go, api } = await render(YearChildPage, three(), { id: 'mara' });
    expect(texts('schoolyear.child.title')).toEqual(['Mara Egli']);
    expect(texts('schoolyear.child.today')[0]).toContain('Heute: Kindergarten, Basisstufe, Coach Miriam Hofer');
    expect((at('schoolyear.child.save') as HTMLButtonElement).disabled).toBe(true);
    expect((at('schoolyear.child.class') as HTMLSelectElement).selectedOptions[0]!.text.trim()).toBe(
      'Vorschlag: Basisstufe',
    );
    await choose('schoolyear.child.grade', '2');
    // The class follows the grade: what the proposal says then is known after saving.
    expect((at('schoolyear.child.class') as HTMLSelectElement).selectedOptions[0]!.text.trim()).toBe(
      'Vorschlag, nach dem Speichern',
    );
    await press('schoolyear.child.save');
    expect(saved[0]![0]!.choice).toMatchObject({ grade: 2, coachUserId: undefined });
    expect(String(go.mock.calls[0]![0])).toBe('/school-year/children');
    expect(api.undo()!.saves[0]).toMatchObject({ studentId: 'mara', version: 1n, choice: { grade: undefined } });
  });

  it('keeps what is typed when somebody else saves her, and saves nothing until the new state is loaded', async () => {
    const { at, press, choose, texts, saved, server, changes, settle } = await render(YearChildPage, three(), {
      id: 'mara',
    });
    await choose('schoolyear.child.coach', 'l');
    server.students = server.students.map((s) => ({ ...s, version: 5n, setByName: 'Andrea Brunner' }));
    changes.set(1);
    await settle();
    expect(texts('schoolyear.child.stale')[0]).toContain('Andrea Brunner hat Mara inzwischen geändert.');
    expect((at('schoolyear.child.coach') as HTMLSelectElement).value).toBe('l');
    expect((at('schoolyear.child.save') as HTMLButtonElement).disabled).toBe(true);
    await press('schoolyear.child.reload');
    expect((at('schoolyear.child.coach') as HTMLSelectElement).value).toBe('');
    await choose('schoolyear.child.coach', 'l');
    await press('schoolyear.child.save');
    expect(saved[0]![0]!.version).toBe(5n);
  });

  it('confirms or drops what stands by hand when the current year changed', async () => {
    const hand = child({ changed: true, version: 3n, choice: { ...child().choice!, classId: 'b' } });
    const { press, saved, texts } = await render(YearChildPage, [hand], { id: 'mara' });
    expect(texts('schoolyear.child.changed')[0]).toContain('Laufendes Jahr hat sich geändert.');
    await press('schoolyear.child.keep');
    expect(saved[0]![0]).toMatchObject({ version: 3n, choice: { classId: 'b' } });
    await press('schoolyear.child.follow');
    expect(saved[1]![0]!.choice!.classId).toBeUndefined();
  });

  it('asks before the answer to the change drops what is typed', async () => {
    const hand = child({ changed: true, version: 3n, choice: { ...child().choice!, classId: 'b' } });
    const { at, press, choose, saved } = await render(YearChildPage, [hand], { id: 'mara' });
    for (const answer of ['schoolyear.child.keep', 'schoolyear.child.follow']) {
      await choose('schoolyear.child.coach', 'l');
      await press(answer);
      expect(at('shell.leave')).toBeDefined();
      await press('shell.leave.stay');
      expect((at('schoolyear.child.coach') as HTMLSelectElement).value).toBe('l');
    }
    expect(saved).toEqual([]);
    await press('schoolyear.child.keep');
    await press('shell.leave.go');
    expect(saved[0]![0]!.choice).toMatchObject({ classId: 'b', coachUserId: undefined });
  });

  it('names who becomes the guardian of a child who enters', async () => {
    const noa = child({ guardianName: 'Vera Zimmerli', guardianEmail: 'vera.zimmerli@example.ch' });
    const { texts } = await render(YearChildPage, [noa], { id: 'mara' });
    expect(texts('schoolyear.child.guardian')[0]).toContain('Vera Zimmerli, vera.zimmerli@example.ch');
  });
});

describe('the reset of the preparation', () => {
  it('sends what it has shown, follows a change, and says when it was late', async () => {
    const { api, press, texts, changes, settle, go } = await render(YearResetPage, []);
    expect(texts('schoolyear.reset.goes')[0]).toContain('von Hand gesetzt ist (1)');
    expect(texts('schoolyear.remove.text')[0]).toContain('Ferien und freie Tage eingetragen (2)');
    expect(texts('schoolyear.remove.team')).toEqual([]);
    Object.assign(api.preview, { choices: 4, state: 'b', teamHasParts: true });
    changes.set(1);
    await settle();
    expect(texts('schoolyear.reset.goes')[0]).toContain('(4)');
    expect(texts('schoolyear.remove.team')[0]).toContain('Das Team sieht Teile des Schuljahrs 2027/28 schon');
    Object.assign(api.preview, { choices: 5, state: 'c' });
    await press('schoolyear.reset.confirm');
    expect(api.reset).toHaveBeenLastCalledWith('y1', 'b');
    expect(texts('schoolyear.problem')[0]).toContain('Gemacht wurde nichts');
    expect(texts('schoolyear.reset.goes')[0]).toContain('(5)');
    expect(go).not.toHaveBeenCalled();
    await press('schoolyear.remove');
    expect(api.remove).toHaveBeenLastCalledWith('y1', 'c');
    expect(String(go.mock.calls[0]![0])).toBe('/settings');
  });
});
