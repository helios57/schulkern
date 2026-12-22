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
import { itemText } from './exit-items';
import { StaffExitPanel } from './staff-exit';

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
    open: [],
    handed: [],
    accessOpen: false,
  });
  const row = (
    id: string,
    firstName: string,
    lastName: string,
    role: Role,
    status = PersonStatus.PERSON_STATUS_ACTIVE,
  ) => ({
    id,
    firstName,
    lastName,
    roles: [role],
    status,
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
      row('simon', 'Simon', 'Hunziker', Role.ROLE_TEACHER, PersonStatus.PERSON_STATUS_INVITED),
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
    expect(item('sheets', 2, ['Töpfern', 'Holz'])).toBe('2 offene Abschlussbögen (Töpfern, Holz)');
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
      PlanStaffExit: () => of({ exit: exit(1n), warnings: [], successorFor: [] }),
    });
    await open();
    // She cannot be her own successor.
    expect([...at('successor')!.querySelectorAll('option')].map((o) => o.value)).toEqual([
      '',
      'petra',
      'andrea',
      'simon',
    ]);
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
    const { at, type, save, open, sent } = await render({
      PlanStaffExit: () => of({ exit: exit(1n), warnings: [], successorFor: [] }),
    });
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

  it('keeps everything typed when the server asks for a reason or a replacement the page did not know of', async () => {
    const answers = [
      { warnings: ['IS_SUCCESSOR'], successorFor: ['Simon Hunziker'] },
      { warnings: ['SUCCESSOR_NO_TEACHER'], successorFor: [] },
      { exit: exit(1n), warnings: [], successorFor: [] },
    ];
    const { at, type, save, open, sent } = await render({ PlanStaffExit: () => of(answers.shift()) });
    await open();
    await type('lastDay', '15.01.2027');
    await type('successor', 'petra', 'change');
    await type('message', 'Bis bald');
    await save();
    expect(at('isSuccessor')!.textContent).toContain('selbst als Nachfolge geplant für: Simon Hunziker.');
    const typed = () => [at<HTMLInputElement>('lastDay')!.value, at<HTMLSelectElement>('successor')!.value];
    expect(typed()).toEqual(['15.01.2027', 'petra']);
    expect(at<HTMLInputElement>('message')!.value).toBe('Bis bald');
    const plans = () => sent.filter(([name]) => name === 'PlanStaffExit');
    await save();
    expect(plans()).toHaveLength(1);
    await type('replacement', 'andrea', 'change');
    await save();
    expect(plans().at(-1)![1]).toMatchObject({ replacementUserId: 'andrea', successorUserId: 'petra' });
    // Andrea is no teacher: the reason is asked for, and nothing is lost.
    expect(at('warning')!.textContent).toContain('Andrea Brunner hat die Rolle Lehrperson nicht.');
    expect(typed()).toEqual(['15.01.2027', 'petra']);
    await type('reason', 'Übernimmt ab Februar als Lehrperson');
    await save();
    expect(plans().at(-1)![1]).toMatchObject({
      message: 'Bis bald',
      replacementUserId: 'andrea',
      overrideReason: 'Übernimmt ab Februar als Lehrperson',
    });
    expect(at('planned.text')).not.toBeNull();
  });

  it('shows a school admin what nobody took over, and hands it to the one she names', async () => {
    const open = (version: bigint, state: StaffExitState, count: number) => ({
      ...exit(version),
      state,
      open: count > 0 ? [{ kind: 'coachees', count, names: [] }] : [],
      handed: [{ name: 'Simon Hunziker', items: [{ kind: 'modules', count: 2, names: [] }] }],
    });
    const answers = [
      { warnings: ['SUCCESSOR_NO_TEACHER'] },
      { exit: open(5n, StaffExitState.STAFF_EXIT_STATE_DONE, 0), warnings: [] },
    ];
    const { api, at, type, sent, settle } = await render({
      GetStaffStanding: () => of({ exit: open(4n, StaffExitState.STAFF_EXIT_STATE_ENDED, 3) }),
      CompleteStaffHandover: () => of(answers.shift()),
    });
    await api.load('lukas');
    await settle();
    expect(at('openHandover.items')!.textContent!.trim()).toBe('3 Coachees');
    expect(at('handed')!.textContent!.trim()).toBe('Bei Simon Hunziker: 2 Module');
    at('openHandover.save')!.click();
    await settle();
    expect(at('openHandover')!.querySelector('.sk-error')!.textContent).toContain('Bitte wählen, wer übernimmt.');
    // Somebody without the teacher role needs a reason, also when only the server knows that she lost it.
    const asked = sent.length;
    await type('openHandover.successor', 'andrea', 'change');
    at('openHandover.save')!.click();
    await settle();
    expect(sent).toHaveLength(asked);
    expect(at('openHandover.warning')!.textContent).toContain('Andrea Brunner hat die Rolle Lehrperson nicht.');
    await type('openHandover.successor', 'petra', 'change');
    expect(at('openHandover.warning')).toBeNull();
    at('openHandover.save')!.click();
    await settle();
    await type('openHandover.reason', 'Übernimmt ab Montag');
    at('openHandover.save')!.click();
    await settle();
    expect(sent.at(-1)).toMatchObject([
      'CompleteStaffHandover',
      { userId: 'lukas', successorUserId: 'petra', overrideReason: 'Übernimmt ab Montag', version: 4n },
    ]);
    expect(at('openHandover')).toBeNull();
    expect(at('done')).not.toBeNull();
  });

  it('says who reads the plan now, and that an access which did not end is locked by hand', async () => {
    const { api, at, open, type, settle } = await render({
      GetStaffStanding: () => of({ exit: { ...exit(2n), accessOpen: true } }),
    });
    await open();
    expect(at('effect')!.textContent).toContain('Lukas Meier und die Nachfolge werden informiert.');
    await type('successor', 'petra', 'change');
    expect(at('effect')!.textContent).toContain('Lukas Meier und Petra Lang werden jetzt informiert.');
    await type('successor', 'simon', 'change');
    expect(at('effect')!.textContent).toContain(
      'Lukas Meier wird jetzt informiert; Simon Hunziker liest es, sobald das Konto aktiv ist.',
    );
    api.form.set(null);
    await api.load('lukas');
    await settle();
    expect(at('accessOpen')!.textContent).toContain('konnte am 15.01.2027 um 23:59 nicht beendet werden');
  });

  it('says that nobody takes over once the account of the successor is gone', async () => {
    const { api, at, settle } = await render({
      GetStaffStanding: () => of({ exit: { ...exit(2n), successorUserId: '', successorName: '' } }),
    });
    await api.load('lukas');
    await settle();
    expect(at('planned.text')!.textContent!.trim()).toBe(
      '15.01.2027, 23:59 · Ohne Nachfolge: Das Konto der Nachfolge gibt es nicht mehr. Wähle unter «Ändern» jemanden, sonst bleibt die Übergabe offen.',
    );
  });
});
