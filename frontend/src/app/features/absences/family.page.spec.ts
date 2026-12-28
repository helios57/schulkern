import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus, provideNgGoRpc } from 'nggorpc';
import {
  Absence,
  AbsenceHalf,
  AbsenceState,
  ChangeAbsenceRequest,
  ChangeAbsenceResponse,
  GetFamilyAbsencesResponse,
  PreviewAbsenceResponse,
  ReportAbsenceRequest,
  ReportAbsenceResponse,
} from '../../../gen/schulkern/absences/v1/absences';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { settingsDictionary } from '../../core/settings/settings.i18n';
import { shellDictionary } from '../../core/shell/shell.i18n';
import { AbsencesApi } from './absences.api';
import { absencesDictionary } from './absences.i18n';
import { absencesRoutes } from './absences.routes';
import { FamilyAbsencesPage } from './family.page';

const day = (date: number) => ({ year: 2027, month: 1, day: date });
const one = (date: number, half = AbsenceHalf.ABSENCE_HALF_DAY) => ({ firstDay: day(date), lastDay: day(date), half });
const ill = { id: 'ill', builtin: 'ILLNESS', label: '' };
const absence = (patch: Partial<Absence> = {}) =>
  Absence.fromPartial({
    id: 'a',
    studentId: 'mael',
    studentName: 'Mael Wyss',
    ...one(12),
    lastDay: day(15),
    category: ill,
    reportedBy: 'Reto Wyss',
    state: AbsenceState.ABSENCE_STATE_ACTIVE,
    version: 1n,
    changeable: true,
    ...patch,
  });
const family = (absences: Absence[] = []) =>
  GetFamilyAbsencesResponse.fromPartial({
    children: [
      { studentId: 'mael', firstName: 'Mael', nextDay: day(12) },
      { studentId: 'mia', firstName: 'Mia', nextDay: day(12) },
    ],
    categories: [ill],
    absences,
    schoolPhone: '+41440123456',
  });

// UJ-03.S73, E8, E73: what the page of a guardian says, with the answers of the server written down here.
describe('the absences of a family', () => {
  const failing = () => Promise.reject(new Error('offline'));

  async function render(over: Record<string, unknown> = {}, answer = family()) {
    const changes = signal(0);
    const api = {
      changes,
      family: vi.fn(() => Promise.resolve(answer)),
      preview: vi.fn(() => Promise.resolve(PreviewAbsenceResponse.fromPartial({ days: [day(12)] }))),
      report: vi.fn<(r: ReportAbsenceRequest) => Promise<ReportAbsenceResponse>>(() =>
        Promise.resolve(ReportAbsenceResponse.fromPartial({ absence: absence(), reported: [one(12)] })),
      ),
      ...over,
    };
    TestBed.configureTestingModule({
      providers: [provideRouter([]), provideNgGoRpc(), SessionStore, { provide: AbsencesApi, useValue: api }],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('absences', absencesDictionary);
    await i18n.register('settings', settingsDictionary);
    await i18n.register('shell', shellDictionary);
    const fixture = TestBed.createComponent(FamilyAbsencesPage);
    const el: HTMLElement = fixture.nativeElement;
    document.body.append(el);
    const settle = async () => {
      for (let turn = 0; turn < 10; turn++) await fixture.whenStable();
    };
    await settle();
    const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="${id}"]`);
    return {
      api,
      page: fixture.componentInstance,
      at,
      settle,
      live: async () => {
        changes.update((n) => n + 1);
        await settle();
      },
      text: (id: string) => at(id)?.textContent?.trim().replace(/\s+/g, ' ') ?? '',
      click: async (id: string) => {
        at(id)!.focus();
        at(id)!.click();
        await settle();
      },
      type: async (id: string, text: string) => {
        const input = at(id) as HTMLInputElement;
        input.value = text;
        input.dispatchEvent(new Event('input'));
        await settle();
      },
    };
  }

  it('asks before a report or a change with something typed in it is lost, and leaves an untouched one alone', async () => {
    for (const r of absencesRoutes.filter((x) => x.loadComponent && x.path === ''))
      expect(r.canDeactivate).toHaveLength(1);
    const page = await render({}, family([absence()]));
    expect(page.page.mayLeave()).toBe(true);
    await page.type('absences.note', 'Zahnarzt');
    let left = page.page.mayLeave();
    await page.settle();
    await page.click('shell.leave.stay');
    expect(await left).toBe(false);
    expect((page.at('absences.note') as HTMLInputElement).value).toBe('Zahnarzt');
    await page.click('absences.cancel');
    expect(page.page.mayLeave()).toBe(true);
    await page.click('absences.item.change');
    await page.click('absences.change.why');
    left = page.page.mayLeave();
    await page.settle();
    await page.click('shell.leave.go');
    expect(await left).toBe(true);
  });

  it('keeps what she still has to do apart from what follows by itself, also when that has a warning', async () => {
    const lunch = { title: 'Mittagstisch', text: 'Abgemeldet.', warning: 'Der Annahmeschluss ist vorbei.' };
    const bus = { title: 'Schulbus', text: '', warning: 'Bitte sag dem Bus ab.', toDo: true };
    const effects = [lunch, bus];
    const page = await render({
      preview: vi.fn(() => Promise.resolve(PreviewAbsenceResponse.fromPartial({ days: [day(12)], effects }))),
      report: vi.fn(() =>
        Promise.resolve(ReportAbsenceResponse.fromPartial({ absence: absence(), reported: [one(12)], effects })),
      ),
    });
    expect(page.text('absences.effects')).toContain('Mittagstisch');
    expect(page.text('absences.effects')).not.toContain('Schulbus');
    expect(page.text('absences.tells')).toMatch(/^Das musst du noch tun ?Schulbus ?Bitte sag dem Bus ab\.$/);
    await page.click('absences.send');
    expect(page.text('absences.todo')).toBe('Schulbus Bitte sag dem Bus ab.');
    expect(page.text('absences.followed')).toMatch(
      /^Das folgt von selbst ?Mittagstisch ?Abgemeldet\. ?Der Annahmeschluss ist vorbei\.$/,
    );
  });

  it('says that the lunch of today follows by itself also when yesterday waits for the office', async () => {
    const effects = [{ title: 'Mittagstisch', text: 'Abgemeldet.' }];
    const page = await render({
      preview: vi.fn(() =>
        Promise.resolve(PreviewAbsenceResponse.fromPartial({ days: [day(12)], pastDays: [day(11)], effects })),
      ),
      report: vi.fn(() =>
        Promise.resolve(ReportAbsenceResponse.fromPartial({ absence: absence(), reported: [one(12)], effects })),
      ),
    });
    expect(page.at('absences.past')).not.toBeNull();
    expect(page.text('absences.effects')).toMatch(/^Das folgt von selbst ?Mittagstisch/);
    await page.click('absences.send');
    expect(page.text('absences.followed')).toMatch(/^Das folgt von selbst ?Mittagstisch/);
  });

  it('names what does not follow by itself also when the check of the days failed', async () => {
    const page = await render({
      preview: vi.fn(failing),
      report: vi.fn(() =>
        Promise.resolve(
          ReportAbsenceResponse.fromPartial({
            absence: absence(),
            reported: [one(12)],
            effects: [{ title: 'Schulbus', text: '', warning: 'Bitte sag dem Bus ab.', toDo: true }],
          }),
        ),
      ),
    });
    await page.click('absences.send');
    expect(page.text('absences.todo')).toBe('Schulbus Bitte sag dem Bus ab.');
  });

  it('opens on the next school day, waits for the check of the days, and offers the same days for the next child', async () => {
    let answer: (p: PreviewAbsenceResponse) => void = () => undefined;
    const bus = { title: 'Schulbus', text: 'Fahrten: Route Nord.', warning: 'Bitte sag dem Bus ab.', toDo: true };
    const page = await render({
      preview: vi.fn(() => new Promise<PreviewAbsenceResponse>((resolve) => (answer = resolve))),
      report: vi.fn(() =>
        Promise.resolve(ReportAbsenceResponse.fromPartial({ absence: absence(), reported: [one(12)], effects: [bus] })),
      ),
    });
    expect((page.at('absences.first') as HTMLInputElement).value).toBe('12.01.2027');
    await page.click('absences.send');
    expect(page.api.report).not.toHaveBeenCalled();
    answer(
      PreviewAbsenceResponse.fromPartial({ days: [day(12)], effects: [bus], informed: ['Sandra Wyss', 'Ana Wyss'] }),
    );
    await page.settle();
    expect(page.api.report).toHaveBeenCalledTimes(1);
    expect(page.text('absences.saved')).toBe('Mael ist abgemeldet: Di, 12.01.2027.');
    expect(page.text('absences.todo')).toBe('Schulbus Fahrten: Route Nord. Bitte sag dem Bus ab.');
    expect(document.activeElement).toBe(page.at('absences.also'));

    await page.click('absences.also');
    expect(page.at('absences.todo')).toBeNull();
    expect(page.at('absences.child')!.getAttribute('aria-pressed')).toBe('false');
    expect((page.at('absences.first') as HTMLInputElement).value).toBe('12.01.2027');
  });

  it('forgets what was said about other days, and sends nothing for days without school', async () => {
    const informed = ['Sandra Wyss', 'Ana Wyss'];
    const page = await render({
      preview: vi
        .fn()
        .mockResolvedValueOnce(PreviewAbsenceResponse.fromPartial({ days: [day(12)], informed }))
        .mockResolvedValue(PreviewAbsenceResponse.fromPartial({})),
    });
    expect(page.text('absences.informed')).toBe('Sandra Wyss, Ana Wyss werden informiert, ohne Grund und ohne Notiz.');
    await page.type('absences.first', '16.01.2027');
    expect(page.at('absences.informed')).toBeNull();
    await page.click('absences.send');
    expect(page.api.report).not.toHaveBeenCalled();
    expect(page.text('absences.notSent')).toContain('Bitte die markierten Angaben prüfen');
  });

  it('tries again: the first load, and the check of the days', async () => {
    const page = await render({
      family: vi.fn().mockImplementationOnce(failing).mockResolvedValue(family()),
      preview: vi
        .fn()
        .mockImplementationOnce(failing)
        .mockResolvedValue(PreviewAbsenceResponse.fromPartial({ days: [day(12)], reportedDays: [day(13)] })),
    });
    expect(page.at('absences.form')).toBeNull();
    await page.click('absences.retry');
    expect(page.at('absences.failed')).toBeNull();
    expect(page.at('absences.unchecked')).not.toBeNull();
    await page.click('absences.check');
    expect(page.at('absences.unchecked')).toBeNull();
    expect(page.text('absences.reported')).toContain('13.01.2027');
  });

  it('keeps an open change when somebody withdraws the absence, and an open report beside it', async () => {
    const page = await render({}, family([absence()]));
    await page.type('absences.note', 'Zahnarzt');
    await page.click('absences.item.change');
    expect((page.at('absences.note') as HTMLTextAreaElement).value).toBe('Zahnarzt');
    // Nothing is chosen, so nothing is saved.
    await page.click('absences.change.save');
    expect(page.text('absences.change.kindError')).toBe('Bitte wählen, was sich ändert.');
    await page.click('absences.change.back');
    await page.type('absences.change.day', '14.01.2027');
    page.api.family.mockResolvedValue(family());
    await page.live();
    expect((page.at('absences.change.day') as HTMLInputElement).value).toBe('14.01.2027');
    expect(page.text('absences.change.failed')).toContain('Diese Absenz gibt es nicht mehr.');
    expect((page.at('absences.change.save') as HTMLButtonElement).disabled).toBe(true);
    await page.click('absences.change.cancel');
    expect(page.at('absences.none')).not.toBeNull();
    expect(document.activeElement?.id).toBe('absences-list');
  });

  it('loads the new state after a stale save, and says what the server freed', async () => {
    const change = vi
      .fn<(r: ChangeAbsenceRequest) => Promise<ChangeAbsenceResponse>>()
      .mockResolvedValue(ChangeAbsenceResponse.fromPartial({ freed: [one(14)], stillAbsent: [one(15)] }))
      .mockRejectedValueOnce(new GrpcError(GrpcStatus.ABORTED, 'stale'));
    const page = await render({ change }, family([absence()]));
    await page.click('absences.item.change');
    await page.click('absences.change.cancel');
    expect(document.activeElement).toBe(page.at('absences.item.change'));
    await page.click('absences.item.change');
    await page.click('absences.change.back');
    await page.type('absences.change.day', '14.01.2027');
    await page.click('absences.change.save');
    page.api.family.mockImplementationOnce(failing).mockResolvedValue(family([absence({ version: 2n })]));
    await page.click('absences.change.failed.reload');
    expect(page.text('absences.change.failed')).toContain('konnte nicht geladen werden');
    expect((page.at('absences.change.day') as HTMLInputElement).value).toBe('14.01.2027');
    await page.click('absences.change.failed.reload');
    expect(page.at('absences.change.day')).toBeNull();
    await page.click('absences.change.back');
    await page.type('absences.change.day', '14.01.2027');
    await page.click('absences.change.save');
    expect(change.mock.lastCall![0]).toMatchObject({ version: 2n, backDay: day(14), backAfternoon: false });
    expect(page.text('absences.saved')).toBe(
      'Mael Wyss wird wieder erwartet: Do, 14.01.2027. Weiterhin abgemeldet, weil eine andere Meldung diese Tage auch umfasst: Fr, 15.01.2027.',
    );
  });

  it('takes a request back that waits, and says when it is decided already', async () => {
    const waiting = absence({ id: '', requestId: 'r', state: AbsenceState.ABSENCE_STATE_REQUESTED, changeable: false });
    const takeBack = vi
      .fn()
      .mockRejectedValueOnce(new Error('lost'))
      .mockRejectedValueOnce(new GrpcError(GrpcStatus.NOT_FOUND, 'request'));
    const page = await render({ takeBack }, family([waiting]));
    await page.click('absences.item.takeBack');
    expect(page.text('absences.notSaved')).toContain('Bitte nochmals versuchen');
    await page.click('absences.item.takeBack');
    expect(page.text('absences.notSaved')).toContain('schon entschieden');
    expect(takeBack.mock.calls[0]![0]).toEqual(takeBack.mock.calls[1]![0]);
  });

  it('shows a guardian whom a pickup restriction names what she sent and whom to call, nothing else', async () => {
    const page = await render(
      {
        preview: vi.fn(() => Promise.resolve(PreviewAbsenceResponse.fromPartial({ withSchool: true }))),
        report: vi.fn(() =>
          Promise.resolve(
            ReportAbsenceResponse.fromPartial({ request: { state: AbsenceState.ABSENCE_STATE_WITH_SCHOOL } }),
          ),
        ),
      },
      family([absence({ state: AbsenceState.ABSENCE_STATE_SENT, changeable: false })]),
    );
    expect(page.text('absences.school')).toContain('ruft dich an');
    expect(page.at('absences.effects') ?? page.at('absences.informed') ?? page.at('absences.past')).toBeNull();
    expect(page.text('absences.send')).toBe('Meldung senden');
    expect(page.text('absences.item.state')).toBe('Gesendet');
    expect(page.text('absences.item.phone')).toBe('+41 44 012 34 56');
    expect(page.at('absences.item.phone')!.getAttribute('href')).toBe('tel:+41440123456');
    expect(page.at('absences.item.change')).toBeNull();
    await page.click('absences.send');
    expect(page.text('absences.saved')).toBe('Deine Meldung ist bei der Schule. Sie ruft dich an.');
  });
});
