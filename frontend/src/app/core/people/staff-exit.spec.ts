import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { Observable, of, throwError } from 'rxjs';
import { PersonStatus } from '../../../gen/schulkern/core/v1/people';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { StaffExitState } from '../../../gen/schulkern/core/v1/staff';
import { I18n } from '../i18n/i18n';
import { peopleDictionary } from './people.i18n';
import { PeopleApi } from './people.api';
import { StaffApi } from './staff.api';
import { StaffExitPanel, itemText } from './staff-exit';

/** The exit of a staff member on her page (UJ-11.S4, S41, E40): what the form sends, and what stays when it is refused. */
describe('StaffExitPanel', () => {
  const day = (d: number) => ({ year: 2027, month: 1, day: d });
  const exit = (version: bigint, d = 15) => ({
    state: StaffExitState.STAFF_EXIT_STATE_PLANNED,
    lastDay: day(d),
    successorUserId: 'petra',
    successorName: 'Petra Lang',
    message: 'Danke',
    overrideReason: '',
    version,
  });
  const row = (id: string, firstName: string, lastName: string, role: Role) => ({
    id,
    firstName,
    lastName,
    roles: [role],
    status: PersonStatus.PERSON_STATUS_ACTIVE,
  });

  async function render(answers: Record<string, (request: Record<string, unknown>) => Observable<unknown>>) {
    const sent: [string, Record<string, unknown>][] = [];
    const transport = {
      request: (_service: unknown, method: { name: string }, request: Record<string, unknown>) => {
        sent.push([method.name, request]);
        return (answers[method.name] ?? (() => of({ items: [], endingRoles: [], children: [] })))(request);
      },
    };
    const rows = [
      row('petra', 'Petra', 'Lang', Role.ROLE_TEACHER),
      row('andrea', 'Andrea', 'Brunner', Role.ROLE_SECRETARY),
      row('lukas', 'Lukas', 'Meier', Role.ROLE_TEACHER),
    ];
    TestBed.configureTestingModule({
      providers: [
        StaffApi,
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => transport } },
        { provide: PeopleApi, useValue: { list: async () => ({ rows }) } },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('people', peopleDictionary);
    const api = TestBed.inject(StaffApi);
    const fixture = TestBed.createComponent(StaffExitPanel);
    fixture.componentRef.setInput('userId', 'lukas');
    fixture.componentRef.setInput('name', 'Lukas Meier');
    fixture.componentRef.setInput('admin', true);
    fixture.componentRef.setInput('teacher', true);
    fixture.autoDetectChanges();
    const el: HTMLElement = fixture.nativeElement;
    const at = <T extends HTMLElement>(id: string) => el.querySelector<T>(`[data-e2e="people.exit.${id}"]`);
    const settle = async () => {
      await fixture.whenStable();
      await fixture.whenStable();
    };
    const type = async (id: string, value: string, event = 'input') => {
      const field = at<HTMLInputElement>(id)!;
      field.value = value;
      field.dispatchEvent(new Event(event));
      await settle();
    };
    const save = async () => {
      el.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true }));
      await settle();
    };
    const open = async () => {
      api.form.set('exit');
      await settle();
    };
    return { api, sent, el, at, type, save, open, settle };
  }

  it('names what goes over, one and more, and skips what it does not know', async () => {
    const { el } = await render({});
    expect(el.textContent!.trim()).toBe('');
    const i18n = TestBed.inject(I18n);
    const item = (kind: string, count: number, names: string[] = []) => itemText(i18n, { kind, count, names });
    expect(item('classes', 1, ['3./4. Klasse'])).toBe('Klassenleitung 3./4. Klasse');
    expect(item('coachees', 1)).toBe('1 Coachee');
    expect(item('offerings', 6)).toBe('6 Angebote');
    expect(item('threads', 2)).toBe('');
  });

  it('asks for the day and the successor, and shows what the day will do', async () => {
    const { at, type, save, open, sent, el } = await render({
      PreviewStaffExit: () =>
        of({
          items: [{ kind: 'coachees', count: 10, names: [] }],
          endingRoles: [Role.ROLE_TEACHER],
          children: ['Mia Meier'],
        }),
      PlanStaffExit: () => of({ exit: exit(1n), warnings: [] }),
    });
    await open();
    // She cannot be her own successor.
    expect([...at('successor')!.querySelectorAll('option')].map((o) => o.value)).toEqual(['', 'petra', 'andrea']);
    await save();
    expect(el.querySelector('.sk-error')!.textContent).toContain('Bitte einen Tag ab heute');
    await type('lastDay', '15.01.2027');
    expect(at('items')!.textContent!.trim()).toBe('10 Coachees');
    expect(at('stays')!.textContent).toContain('Mia Meier');
    await save();
    expect(el.querySelector('.sk-error')!.textContent).toContain('Bitte eine Nachfolge wählen');
    await type('successor', 'petra', 'change');
    await save();
    expect(sent.at(-1)).toMatchObject([
      'PlanStaffExit',
      { userId: 'lukas', lastDay: day(15), successorUserId: 'petra', overrideReason: '', version: 0n },
    ]);
    expect(at('planned.text')!.textContent).toContain('15.01.2027, 23:59 · Nachfolge Petra Lang.');
  });

  it('wants a reason for a successor without the teacher role', async () => {
    const { at, type, save, open, sent } = await render({ PlanStaffExit: () => of({ exit: exit(1n), warnings: [] }) });
    await open();
    await type('lastDay', '15.01.2027');
    await type('successor', 'andrea', 'change');
    expect(at('warning')!.textContent).toContain('Andrea Brunner hat die Rolle Lehrperson nicht.');
    const before = sent.length;
    await save();
    expect(sent).toHaveLength(before);
    await type('reason', 'Übernimmt ab Februar als Lehrperson');
    await save();
    expect(sent.at(-1)![1]).toMatchObject({ overrideReason: 'Übernimmt ab Februar als Lehrperson' });
  });

  it('keeps what was typed when somebody else changed the exit, and loads the new state on demand', async () => {
    let now = exit(3n, 20);
    const { api, at, type, save, open, sent, settle } = await render({
      GetStaffStanding: () => of({ exit: now }),
      PlanStaffExit: () => throwError(() => new GrpcError(GrpcStatus.ABORTED, 'stale')),
    });
    await api.load('lukas');
    await open();
    expect(at<HTMLInputElement>('lastDay')!.value).toBe('20.01.2027');
    await type('message', 'Bis bald');
    // A live event brings the other admin's change: the form is not touched, and it sends the version it was opened with.
    now = exit(4n, 22);
    await api.load('lukas');
    await settle();
    expect(at<HTMLInputElement>('message')!.value).toBe('Bis bald');
    await save();
    expect(sent.at(-1)![1]).toMatchObject({ version: 3n });
    expect(at('problem')!.textContent).toContain('Deine Eingaben stehen noch da');
    expect(at<HTMLInputElement>('message')!.value).toBe('Bis bald');
    at('reload')!.click();
    await settle();
    expect(at<HTMLInputElement>('lastDay')!.value).toBe('22.01.2027');
    expect(at<HTMLInputElement>('message')!.value).toBe('Danke');
  });
});
