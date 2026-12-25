import { DOCUMENT, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { AuthService, NoAnswer } from '../../core/auth/auth.service';
import { NavigationNote, NotOpenedPage } from '../../core/navigation-note';
import { School } from '../../core/school';
import { AlarmDesk } from './alarm-desk';
import { StandbyPage } from './standby.page';

/** The page of the running alarm that a phone has kept (UJ-09.S90): how it goes back to the school. */
describe('StandbyPage', () => {
  const alarms = signal<readonly { alarm: { id: string } }[]>([]);
  const note = signal<NotOpenedPage | null>(null);
  const went: string[] = [];
  const loaded: string[] = [];
  let answers = false;
  let opens = true;

  function setUp(): void {
    const real = document;
    const head = real.createElement('head');
    const fake = {
      defaultView: window,
      head,
      createElement: (tag: string) => real.createElement(tag),
      location: { pathname: '/overview', search: '?a=1', assign: (to: string) => void loaded.push(to) },
    };
    TestBed.configureTestingModule({
      providers: [
        { provide: AlarmDesk, useValue: { all: alarms } },
        { provide: School, useValue: { load: () => Promise.resolve() } },
        {
          provide: AuthService,
          useValue: {
            session: () => (answers ? Promise.resolve(null) : Promise.reject(new NoAnswer('/auth/session'))),
          },
        },
        {
          provide: NavigationNote,
          useValue: {
            note,
            goTo: (to: string) => {
              went.push(to);
              return Promise.resolve(opens);
            },
          },
        },
      ],
    });
    TestBed.overrideComponent(StandbyPage, {
      set: { template: '', imports: [], providers: [{ provide: DOCUMENT, useValue: fake }] },
    });
    TestBed.createComponent(StandbyPage);
  }

  beforeEach(() => {
    vi.useFakeTimers();
    alarms.set([]);
    note.set(null);
    went.length = loaded.length = 0;
    [answers, opens] = [false, true];
  });
  afterEach(() => vi.useRealTimers());

  it('goes on within the app once the server answers: a full load would wait for a slow server and come back here', async () => {
    alarms.set([{ alarm: { id: 'a' } }]);
    setUp();
    await vi.advanceTimersByTimeAsync(3000);
    expect(went).toEqual([]);
    answers = true;
    await vi.advanceTimersByTimeAsync(1000);
    expect([went, loaded]).toEqual([['/attendance/assembly/a'], []]);
  });

  it('opens what she had asked for without an alarm, asks again when the network goes, and loads a new version', async () => {
    [answers, opens] = [true, false];
    note.set({ why: 'offline', to: '' });
    setUp();
    await vi.advanceTimersByTimeAsync(2000);
    expect([went, loaded]).toEqual([['/overview?a=1', '/overview?a=1'], []]);
    note.set({ why: 'failed', to: '' });
    await vi.advanceTimersByTimeAsync(2000);
    expect(loaded).toEqual(['/overview?a=1']);
  });
});
