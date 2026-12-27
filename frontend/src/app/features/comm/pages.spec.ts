import { signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ActivatedRoute, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { of } from 'rxjs';
import {
  Announcement,
  AnnouncementKind,
  AnnouncementState,
  AudienceKind,
  ChildRegistration,
  GetAnnouncementFormResponse,
  ListAnnouncementsResponse,
  ReadReceipts,
  RegistrationState,
} from '../../../gen/schulkern/comm/v1/announcements';
import {
  BookConferenceResponse,
  ConferenceWarning,
  FamilyConference,
  JoinConferenceResponse,
} from '../../../gen/schulkern/comm/v1/conferences';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { CommApi, Save } from './comm.api';
import { commDictionary } from './comm.i18n';
import { ConferenceCard } from './conference-card';
import { ConferencesApi } from './conferences.api';
import { AnnouncementPage } from './detail.page';
import { AnnouncementEditPage } from './edit.page';
import { Files } from './files';
import { AnnouncementsPage } from './list.page';
import { PhoneApi } from './phone.api';
import { PlainText } from './plain-text';
import { ReceiptsCard } from './receipts-card';
import { RegisterCard } from './register-card';

// The pages of the announcements around a stubbed API (slices 8A.1, 8A.2): what the journeys do not reach.

const el = (f: ComponentFixture<unknown>, e2e: string) =>
  (f.nativeElement as HTMLElement).querySelector<HTMLElement>(`[data-e2e="${e2e}"]`);
const all = (f: ComponentFixture<unknown>, e2e: string) => [
  ...(f.nativeElement as HTMLElement).querySelectorAll<HTMLElement>(`[data-e2e="${e2e}"]`),
];
const words = (e: HTMLElement | null) => e?.textContent?.replace(/\s+/g, ' ').trim() ?? '';

function type(f: ComponentFixture<unknown>, e2e: string, text: string): void {
  const input = el(f, e2e) as HTMLInputElement;
  input.value = text;
  input.dispatchEvent(new Event('input'));
}

async function settle(f: ComponentFixture<unknown>): Promise<void> {
  for (let round = 0; round < 4; round++) {
    f.detectChanges();
    await f.whenStable();
    for (let tick = 0; tick < 5; tick++) await Promise.resolve();
  }
}

async function setUp(
  api: object,
  id = '',
  conferences: object = {},
): Promise<{ view: ReturnType<typeof signal<Role>> }> {
  const view = signal(Role.ROLE_GUARDIAN);
  const paramMap = new Map([['id', id]]);
  const route = { snapshot: { paramMap }, paramMap: of(paramMap), queryParamMap: of(new Map()) };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: ActivatedRoute, useValue: route },
      { provide: SessionStore, useValue: { view, me: signal({}) } },
      { provide: CommApi, useValue: { changes: signal(0), ...api } },
      { provide: Files, useValue: { blob: () => Promise.resolve(new Blob(['x'])) } },
      { provide: PhoneApi, useValue: { changes: signal(0), list: () => Promise.resolve({ offered: true }) } },
      { provide: ConferencesApi, useValue: conferences },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('comm', commDictionary);
  return { view };
}

describe('the list of the announcements', () => {
  const row = (title: string) => ({
    id: title,
    title,
    state: AnnouncementState.ANNOUNCEMENT_STATE_PUBLISHED,
    kind: AnnouncementKind.ANNOUNCEMENT_KIND_LETTER,
    audience: { kind: AudienceKind.AUDIENCE_KIND_SCHOOL },
  });

  it('follows the chosen view and grows with Mehr laden', async () => {
    const asked: string[] = [];
    const { view } = await setUp({
      list: (role: Role, limit: number) => {
        const family = role === Role.ROLE_GUARDIAN;
        asked.push(`${Role[role]} ${limit}`);
        return Promise.resolve(
          ListAnnouncementsResponse.fromPartial(
            family
              ? { received: [row('Brief')], moreReceived: limit === 50, toDo: [row('Ausflug'), row('Fest')] }
              : { written: [row('Von mir')], mayWrite: true },
          ),
        );
      },
    });
    const f = TestBed.createComponent(AnnouncementsPage);
    await settle(f);
    expect(asked).toEqual(['ROLE_GUARDIAN 50']);
    expect(el(f, 'comm.write')).toBeNull();
    // Both events to answer are counted, although neither is on this page of the list.
    expect(words(el(f, 'comm.todo'))).toBe('Zu erledigen (2)');
    el(f, 'comm.received.more')!.click();
    await settle(f);
    expect(asked).toEqual(['ROLE_GUARDIAN 50', 'ROLE_GUARDIAN 100']);
    expect(el(f, 'comm.received.more')).toBeNull();
    view.set(Role.ROLE_TEACHER);
    await settle(f);
    expect(asked.at(-1)).toBe('ROLE_TEACHER 100');
    expect(el(f, 'comm.write')).not.toBeNull();
    expect(words(el(f, 'comm.written.row'))).toContain('Von mir');
  });
});

describe('the form of an announcement', () => {
  const group = (extra: Partial<Announcement> = {}) =>
    Announcement.fromPartial({
      id: 'a',
      version: 3n,
      manages: true,
      state: AnnouncementState.ANNOUNCEMENT_STATE_DRAFT,
      content: {
        kind: AnnouncementKind.ANNOUNCEMENT_KIND_LETTER,
        title: 'Brief',
        audience: { kind: AudienceKind.AUDIENCE_KIND_GROUP, ids: ['leo', 'mael'], groupName: 'Wald' },
      },
      group: [
        { id: 'leo', name: 'Leo Keller' },
        { id: 'mael', name: 'Mael Wyss', className: '3./4. Klasse' },
      ],
      ...extra,
    });
  const form = GetAnnouncementFormResponse.fromPartial({
    kinds: [AudienceKind.AUDIENCE_KIND_CLASSES],
    students: [{ id: 'mael', name: 'Mael Wyss', className: '3./4. Klasse' }],
  });

  it('lists a child who can no longer be chosen, removes it, and offers the audience of the draft', async () => {
    const saved: Save[] = [];
    await setUp(
      {
        form: () => Promise.resolve(form),
        get: () => Promise.resolve(group()),
        count: () => Promise.resolve({ students: 2, households: 2 }),
        save: (s: Save) => {
          saved.push(s);
          return Promise.reject(new GrpcError(GrpcStatus.UNAVAILABLE, 'lost'));
        },
      },
      'a',
    );
    const f = TestBed.createComponent(AnnouncementEditPage);
    await settle(f);
    expect((el(f, 'comm.edit.audience') as HTMLSelectElement).selectedOptions[0]!.textContent.trim()).toBe(
      'Eigene Gruppe',
    );
    const members = all(f, 'comm.edit.member');
    expect(members.map(words)).toEqual([
      'Mael Wyss 3./4. Klasse',
      'Leo Keller Dieses Kind kannst du nicht mehr wählen. Bitte entferne es.',
    ]);
    members[1]!.querySelector('button')!.click();
    await settle(f);
    el(f, 'comm.edit.draft')!.click();
    await settle(f);
    expect(saved[0]!.content.audience!.ids).toEqual(['mael']);
  });

  it('keeps what was typed on the way back, and reloads after a family answered', async () => {
    const event = group({
      state: AnnouncementState.ANNOUNCEMENT_STATE_PUBLISHED,
      content: {
        ...group().content!,
        kind: AnnouncementKind.ANNOUNCEMENT_KIND_EVENT,
        event: {
          day: { year: 2026, month: 10, day: 6 },
          startsAt: '08:30',
          endsAt: '15:30',
          place: '',
          registration: false,
          registerUntil: undefined,
          questions: [],
        },
      },
    });
    let current = event;
    await setUp(
      {
        form: () => Promise.resolve(form),
        get: () => Promise.resolve(current),
        save: () => Promise.reject(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'answered')),
      },
      'a',
    );
    const f = TestBed.createComponent(AnnouncementEditPage);
    await settle(f);
    type(f, 'comm.edit.message', 'Der Bus fährt später.');
    await settle(f);
    el(f, 'comm.edit.cancelEvent')!.click();
    await settle(f);
    type(f, 'comm.ask.message', 'Der Sturm.');
    el(f, 'comm.ask.back')!.click();
    await settle(f);
    expect((el(f, 'comm.edit.message') as HTMLTextAreaElement).value).toBe('Der Bus fährt später.');
    el(f, 'comm.edit.cancelEvent')!.click();
    await settle(f);
    expect((el(f, 'comm.ask.message') as HTMLTextAreaElement).value).toBe('Der Sturm.');
    el(f, 'comm.ask.back')!.click();
    await settle(f);

    el(f, 'comm.edit.save')!.click();
    await settle(f);
    current = { ...event, answered: true };
    el(f, 'comm.edit.reload')!.click();
    await settle(f);
    expect(el(f, 'comm.edit.answered')).not.toBeNull();
    expect(el(f, 'comm.edit.error')).toBeNull();
  });
});

describe('the registration of a child', () => {
  const event = (questions: string[], afterDeadline: boolean) =>
    Announcement.fromPartial({
      id: 'a',
      authorName: 'Lukas Meier',
      afterDeadline,
      state: AnnouncementState.ANNOUNCEMENT_STATE_PUBLISHED,
      content: { event: { registration: true, registerUntil: { year: 2026, month: 10, day: 2 }, questions } },
    });
  const mael = (extra: object) =>
    ChildRegistration.fromPartial({
      studentId: 'mael',
      firstName: 'Mael',
      mayAnswer: true,
      state: RegistrationState.REGISTRATION_STATE_REQUESTED,
      holds: RegistrationState.REGISTRATION_STATE_REGISTERED,
      holdingAnswers: [true],
      ownRequest: true,
      byName: 'Reto Wyss',
      otherRequests: [{ byName: 'Sandra Wyss', asksToCome: true, answers: [false] }],
      ...extra,
    });

  it('shows the own request, what holds and the request of the other parent, and opens again with the deadline', async () => {
    const sent: unknown[] = [];
    await setUp({
      register: (a: Announcement, _: string, coming: boolean, answers: boolean[]) => {
        sent.push([a.content!.event!.questions, coming, answers]);
        return Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale'));
      },
    });
    const f = TestBed.createComponent(RegisterCard);
    f.componentRef.setInput('announcement', event(['Stiefel?'], true));
    f.componentRef.setInput('child', mael({}));
    await settle(f);
    expect(words(el(f, 'comm.register.chip'))).toBe('Anfrage gesendet');
    expect(words(el(f, 'comm.register.holds'))).toBe('Bis dahin bleibt Mael angemeldet.');
    expect(words(el(f, 'comm.register.other'))).toContain('Sandra Wyss');
    expect(words(el(f, 'comm.register.other'))).toContain('Anmelden · Stiefel? Nein');
    expect(el(f, 'comm.register.send')).toBeNull();

    // The author moves the deadline: the form is there again and answers at once.
    f.componentRef.setInput('announcement', event(['Stiefel?'], false));
    await settle(f);
    el(f, 'comm.register.yes')!.click();
    await settle(f);
    // The questions change under the form: the answer to the old one goes.
    f.componentRef.setInput('announcement', event(['Vegetarisch?'], false));
    await settle(f);
    el(f, 'comm.register.send')!.click();
    await settle(f);
    expect(sent).toEqual([]);
    el(f, 'comm.register.no')!.click();
    el(f, 'comm.register.send')!.click();
    await settle(f);
    expect(sent).toEqual([[['Vegetarisch?'], true, [false]]]);
    expect(words(el(f, 'comm.register.error'))).toBe(
      'Die Fragen haben sich inzwischen geändert. Bitte antworte noch einmal.',
    );
  });
});

describe('the read receipts', () => {
  const show = async (receipts: Parameters<typeof ReadReceipts.fromPartial>[0], open = true) => {
    await setUp({});
    const f = TestBed.createComponent(ReceiptsCard);
    f.componentRef.setInput('announcementId', 'a');
    f.componentRef.setInput('receipts', ReadReceipts.fromPartial(receipts));
    f.componentRef.setInput('open', open);
    await settle(f);
    return f;
  };
  const households = [
    { guardians: ['Reto Wyss', 'Sandra Wyss'], children: ['Mael'] },
    { guardians: ['Sandra Wyss'], children: ['Leo'], withoutAccess: ['Mirjam Keller'] },
    { withoutAccess: ['Bruno Nussbaum'], children: ['Anna'] },
  ];

  it('names who has no access and tells the others once each', async () => {
    const f = await show({ households, reachable: 2 });
    expect(words(el(f, 'comm.read.count'))).toBe('0 / 2 Haushalten gelesen');
    // The state is a chip beside the names.
    expect(all(f, 'comm.read.household').map(words)).toEqual([
      'Reto Wyss, Sandra Wyss MaelUngelesen',
      'Sandra Wyss, Mirjam Keller (ohne Zugang) LeoUngelesen',
      'Bruno Nussbaum (ohne Zugang) Annaohne Zugang',
    ]);
    expect(words(el(f, 'comm.read.who'))).toBe(
      'Reto Wyss, Sandra Wyss werden informiert. Wer schon gelesen hat, bekommt nichts.',
    );
    expect(words(el(f, 'comm.read.remind'))).toContain('2');
  });

  it('speaks of one person in the singular', async () => {
    const f = await show({ households: households.slice(1), reachable: 1 });
    expect(words(el(f, 'comm.read.who'))).toBe('Sandra Wyss wird informiert. Wer schon gelesen hat, bekommt nichts.');
  });

  it('offers no reminder for an event that has passed', async () => {
    const f = await show({ households, reachable: 2 }, false);
    expect(words(el(f, 'comm.read.count'))).toBe('0 / 2 Haushalten gelesen');
    expect(el(f, 'comm.read.remind')).toBeNull();
  });
});

describe('the registration of a child who left the group', () => {
  it('says so, also while her request is still open, and promises no decision', async () => {
    await setUp({});
    const f = TestBed.createComponent(RegisterCard);
    f.componentRef.setInput(
      'announcement',
      Announcement.fromPartial({
        authorName: 'Lukas Meier',
        afterDeadline: true,
        content: { event: { questions: [] } },
      }),
    );
    f.componentRef.setInput(
      'child',
      ChildRegistration.fromPartial({
        firstName: 'Mael',
        left: true,
        ownRequest: true,
        state: RegistrationState.REGISTRATION_STATE_REQUESTED,
      }),
    );
    await settle(f);
    expect(words(el(f, 'comm.register.reads'))).toContain('Mael gehört nicht mehr zu den Empfängern');
    expect(el(f, 'comm.register.withdraw')).toBeNull();
    expect(words(f.nativeElement as HTMLElement)).not.toContain('Lukas Meier entscheidet');
  });
});

describe('a text people typed', () => {
  it('keeps every character: no space comes in after an address', async () => {
    await setUp({});
    const f = TestBed.createComponent(PlainText);
    const text = 'Karte: https://example.ch/wald. Bis <b>bald</b>\n(https://example.ch/a)';
    f.componentRef.setInput('text', text);
    await settle(f);
    expect((f.nativeElement as HTMLElement).textContent).toBe(text);
    expect((f.nativeElement as HTMLElement).querySelector('b')).toBeNull();
  });
});

describe('the slots of a teacher', () => {
  const slot = (startsAt: string, free = true) => ({ slotId: startsAt, startsAt, endsAt: '', free });
  const series = (...slots: ReturnType<typeof slot>[]) =>
    FamilyConference.fromPartial({
      seriesId: 'c',
      studentId: 'leo',
      studentName: 'Leo',
      teacherName: 'Lukas Meier',
      slots,
    });
  const show = async (api: object) => {
    await setUp({}, '', api);
    const f = TestBed.createComponent(ConferenceCard);
    f.componentRef.setInput('conference', series(slot('16:00'), slot('16:30'), slot('17:00')));
    f.componentRef.setInput('booked', () => undefined);
    await settle(f);
    return f;
  };
  const pick = async (f: ComponentFixture<unknown>, index: number) => {
    all(f, 'conferences.slot')[index]!.click();
    await settle(f);
  };

  it('says when the chosen slot goes away, taken or removed, and offers what is left', async () => {
    const f = await show({});
    await pick(f, 0);
    f.componentRef.setInput('conference', series(slot('16:00', false), slot('16:30'), slot('17:00')));
    await settle(f);
    expect(words(el(f, 'conferences.lost'))).toBe(
      '16:00 wurde eben von jemand anderem gebucht. Die nächsten freien Termine sind 16:30 und 17:00.',
    );
    await pick(f, 0);
    expect(el(f, 'conferences.lost')).toBeNull();
    f.componentRef.setInput('conference', series(slot('17:00')));
    await settle(f);
    expect(words(el(f, 'conferences.lost'))).toBe(
      'Den Termin um 16:30 gibt es nicht mehr. Der nächste freie Termin ist 17:00.',
    );
  });

  // UJ-04.S3: the live change of the own booking may take the card from the page before the answer.
  it('says that she has a conference also when the card has gone meanwhile', async () => {
    let answer: (a: unknown) => void = () => undefined;
    const f = await show({ book: () => new Promise((resolve) => (answer = resolve)) });
    let said = '';
    f.componentRef.setInput('booked', (b: { text: string }) => (said = b.text));
    await pick(f, 0);
    el(f, 'conferences.book')!.click();
    await settle(f);
    f.destroy();
    answer({ warning: 0, booking: { bookingId: 'b', startsAt: '16:00' } });
    await settle(f);
    expect(said).toContain('Gebucht: Leo');
  });

  it('takes a suggested slot back that somebody else books, and keeps the chosen one', async () => {
    const f = await show({
      book: () =>
        Promise.resolve(
          BookConferenceResponse.fromPartial({
            warning: ConferenceWarning.CONFERENCE_WARNING_OVERLAP,
            other: { studentName: 'Nora', teacherName: 'Petra Lang', startsAt: '16:00' },
            next: slot('16:30'),
          }),
        ),
    });
    await pick(f, 0);
    el(f, 'conferences.book')!.click();
    await settle(f);
    expect(words(el(f, 'conferences.next'))).toBe('16:30 buchen');
    f.componentRef.setInput('conference', series(slot('16:00'), slot('16:30', false), slot('17:00')));
    await settle(f);
    expect(el(f, 'conferences.overlap')).toBeNull();
    expect(words(el(f, 'conferences.lost'))).toContain('16:30 wurde eben von jemand anderem gebucht.');
    expect(words(el(f, 'conferences.book'))).toBe('16:00 buchen');
  });

  it('offers the conference of the other parent when every slot is taken, and names the time it has now', async () => {
    const theirs = { bookingId: 'b', studentName: 'Leo', teacherName: 'Lukas Meier', startsAt: '16:00' };
    const f = await show({
      join: () => Promise.resolve(JoinConferenceResponse.fromPartial({ booking: { ...theirs, startsAt: '16:30' } })),
    });
    let said = '';
    f.componentRef.setInput('booked', (b: { text: string }) => (said = b.text));
    expect(el(f, 'conferences.join')).toBeNull();
    f.componentRef.setInput('conference', { ...series(slot('16:00', false), slot('16:30', false)), theirs });
    await settle(f);
    expect(words(el(f, 'conferences.join.banner'))).toContain('Leo hat schon ein Gespräch (16:00)');
    el(f, 'conferences.join')!.click();
    await settle(f);
    expect(said).toBe('Du bist beim Gespräch um 16:30 dabei. Lukas Meier wird informiert.');
  });

  it('says one true thing after a cancellation: choose another slot, all are taken, or there are none', async () => {
    const f = await show({});
    const cancelled = { day: undefined, startsAt: '16:00', byName: 'Lukas Meier', message: '' };
    const state = async (...slots: ReturnType<typeof slot>[]) => {
      f.componentRef.setInput('conference', { ...series(...slots), cancelled });
      await settle(f);
      return [words(el(f, 'conferences.gone.next')), words(el(f, 'conferences.full'))].filter((t) => t);
    };
    expect(await state(slot('16:30'))).toEqual(['Wähle bitte einen neuen Termin.']);
    expect(await state(slot('16:30', false))).toEqual([
      'Alle Termine sind vergeben. Frag die Lehrperson nach einem weiteren Termin.',
    ]);
    expect(await state()).toEqual([
      'An diesem Tag gibt es keine Termine mehr. Du bekommst Bescheid, sobald neue aufgeschaltet sind.',
    ]);
  });

  it('asks before she joins at a time she has another conference, and then joins anyway', async () => {
    const joined: boolean[] = [];
    const other = { bookingId: 'b', studentName: 'Leo', teacherName: 'Lukas Meier', startsAt: '17:00' };
    const f = await show({
      book: () =>
        Promise.resolve(
          BookConferenceResponse.fromPartial({ warning: ConferenceWarning.CONFERENCE_WARNING_CHILD_BOOKED, other }),
        ),
      join: (_: string, anyway: boolean) => {
        joined.push(anyway);
        return Promise.resolve(
          JoinConferenceResponse.fromPartial(
            anyway ? { booking: other } : { warning: ConferenceWarning.CONFERENCE_WARNING_OVERLAP, other },
          ),
        );
      },
    });
    let said = '';
    f.componentRef.setInput('booked', (b: { text: string }) => (said = b.text));
    await pick(f, 0);
    el(f, 'conferences.book')!.click();
    await settle(f);
    el(f, 'conferences.join')!.click();
    await settle(f);
    expect(words(el(f, 'conferences.overlap'))).toContain('Du hast um 17:00 schon ein Gespräch');
    el(f, 'conferences.join.anyway')!.click();
    await settle(f);
    expect(joined).toEqual([false, true]);
    expect(said).toBe('Du bist beim Gespräch um 17:00 dabei. Lukas Meier wird informiert.');
  });
});

describe('the page of an announcement with hidden photos', () => {
  it('names each photo of the author that fell away and why, and never because of whom', async () => {
    const since = new Date('2026-09-21T08:12:00Z');
    const item = Announcement.fromPartial({
      id: 'a',
      state: AnnouncementState.ANNOUNCEMENT_STATE_PUBLISHED,
      authorName: 'Lukas Meier',
      publishedAt: since,
      content: {
        kind: AnnouncementKind.ANNOUNCEMENT_KIND_LETTER,
        title: 'Fotos',
        audience: { kind: AudienceKind.AUDIENCE_KIND_COACHEES },
        photos: [
          { attachmentId: 'p1', hidden: true, hiddenSince: since, studentNames: ['Leo Keller'] },
          { attachmentId: 'p2', hidden: true, hiddenWider: true, studentNames: ['Mael Wyss'] },
          { attachmentId: 'p3', hidden: true, studentNames: ['Leo Keller'] },
          { attachmentId: 'p4' },
        ],
      },
    });
    await setUp({ get: () => Promise.resolve(item), read: () => Promise.resolve() }, 'a');
    const f = TestBed.createComponent(AnnouncementPage);
    await settle(f);
    expect(all(f, 'comm.item.hidden').map(words)).toEqual([
      'Foto 1 ist seit 21.09.2026 ausgeblendet: Eine Foto-Einwilligung wurde widerrufen.',
      'Foto 2 ist ausgeblendet: Die Mitteilung geht jetzt auch an eine Familie aus einer anderen Klasse, und dafür fehlt eine Foto-Einwilligung.',
      'Foto 3 ist ausgeblendet: Eine Foto-Einwilligung gilt nicht mehr.',
    ]);
    expect(words(f.nativeElement as HTMLElement)).not.toContain('Keller');
    // The one that is shown keeps its number.
    expect(all(f, 'comm.photo.image').map((e) => e.getAttribute('alt'))).toEqual(['Foto 4']);
  });

  it('names no household on the questions of a list, whose list knows how they stand', async () => {
    const item = Announcement.fromPartial({
      id: 'a',
      manages: true,
      state: AnnouncementState.ANNOUNCEMENT_STATE_PUBLISHED,
      listId: 'fest',
      content: { kind: AnnouncementKind.ANNOUNCEMENT_KIND_REQUEST, title: 'Schulfest', audience: {} },
    });
    let asked = 0;
    const receipts = () => Promise.resolve(ReadReceipts.fromPartial({ reachable: ++asked }));
    await setUp({ get: () => Promise.resolve(item), read: () => Promise.resolve(), receipts }, 'a');
    const f = TestBed.createComponent(AnnouncementPage);
    await settle(f);
    expect(words(f.nativeElement as HTMLElement)).toContain('Schulfest');
    expect(asked).toBe(0);
    expect(el(f, 'comm.read.count')).toBeNull();
  });
});
