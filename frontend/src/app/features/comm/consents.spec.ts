import { Component, Provider, signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  Announcement,
  AnnouncementState,
  AnnouncementKind,
  ChildRegistration,
  ConsentDecision,
  GetAnnouncementFormResponse,
  MissingConsent,
  RegistrationState,
} from '../../../gen/schulkern/comm/v1/announcements';
import { ChildConsents, PhotoConsent, PhotoReach, PhotoTakedown } from '../../../gen/schulkern/comm/v1/consents';
import { I18n } from '../../core/i18n/i18n';
import { commDictionary } from './comm.i18n';
import { ConsentCard } from './consent-card';
import { ConsentsApi } from './consents.api';
import { ConsentsPage } from './consents.page';
import { CommApi } from './comm.api';
import { OfficeConsentsPage } from './office-consents.page';
import { PhoneApi } from './phone.api';
import { SessionStore } from '../../core/rpc/session.store';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { type DraftPhoto, checkDraft, draftOf, emptyDraft } from './draft';
import { FileRefused, Files } from './files';
import { PhotosCard } from './photos-card';

// The consents and the photos around a stubbed API (slice 8A.8): what the journeys do not reach.

const all = (f: ComponentFixture<unknown>, e2e: string) => [
  ...(f.nativeElement as HTMLElement).querySelectorAll<HTMLElement>(`[data-e2e="${e2e}"]`),
];
const el = (f: ComponentFixture<unknown>, e2e: string) => all(f, e2e)[0] ?? null;
const words = (e: HTMLElement | null) => e?.textContent?.replace(/\s+/g, ' ').trim() ?? '';

async function settle(f: ComponentFixture<unknown>): Promise<void> {
  for (let round = 0; round < 4; round++) {
    f.detectChanges();
    await f.whenStable();
    for (let tick = 0; tick < 5; tick++) await Promise.resolve();
  }
}

async function setUp(api: object, files: object = {}, more: Provider[] = []): Promise<void> {
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: ConsentsApi, useValue: { changes: signal(0), ...api } },
      { provide: Files, useValue: { blob: () => Promise.reject(new Error('none')), ...files } },
      ...more,
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('comm', commDictionary);
}

const {
  REGISTRATION_STATE_OPEN: OPEN,
  REGISTRATION_STATE_REGISTERED: YES,
  REGISTRATION_STATE_NOT_COMING: NO,
} = RegistrationState;
const { PHOTO_REACH_CLASS: CLASS, PHOTO_REACH_SCHOOL: SCHOOL, PHOTO_REACH_PUBLIC: PUBLIC } = PhotoReach;
const AT = new Date('2026-09-21T08:12:00Z');

const mine = (agrees: boolean, holds = true) =>
  ConsentDecision.fromPartial({ userId: 'me', name: 'Anna', own: true, agrees, at: AT, holds });
const his = (agrees: boolean) =>
  ConsentDecision.fromPartial({ userId: 'he', name: 'Reto Wyss', agrees, at: AT, holds: true });

/** What holds after the decisions, as the server says it. */
const holding = (list: ConsentDecision[]) => {
  const now = list.filter((d) => d.holds);
  return now.length === 0 ? OPEN : now.every((d) => d.agrees) ? YES : NO;
};

const photo = (reach: PhotoReach, name: string, decisions: ConsentDecision[] = []) =>
  PhotoConsent.fromPartial({ reach, name, textVersion: 4, state: holding(decisions), decisions });

const child = (id: string, photos: PhotoConsent[]) =>
  ChildConsents.fromPartial({ studentId: id, firstName: id, name: `${id} Keller`, mayChange: true, photos });

const click = async (f: ComponentFixture<unknown>, e2e: string, index = 0) => {
  all(f, e2e)[index]!.click();
  await settle(f);
};
const pressed = (f: ComponentFixture<unknown>, e2e: string) => el(f, e2e)!.getAttribute('aria-pressed');

describe('the page of the consents', () => {
  it('an answer that waits for the office is the one she chose, and the page says that it does not hold yet', async () => {
    const waits = ConsentDecision.fromPartial({
      userId: 'me',
      name: 'Anna',
      own: true,
      agrees: false,
      at: AT,
      waiting: true,
    });
    let decisions = [mine(true)];
    await setUp({
      list: () => Promise.resolve([child('Leo', [photo(CLASS, 'Klasse', decisions)])]),
      setPhoto: (id: string) => {
        decisions = [mine(true), waits];
        return Promise.resolve(child(id, [photo(CLASS, 'Klasse', decisions)]));
      },
    });
    const f = TestBed.createComponent(ConsentsPage);
    await settle(f);
    await click(f, 'consents.photo.no');
    expect(words(el(f, 'consents.ask'))).toContain('sobald das Sekretariat deine Antwort übernommen hat');
    await click(f, 'consents.revoke');
    expect(pressed(f, 'consents.photo.no')).toBe('true');
    expect(words(el(f, 'consents.said'))).toContain('sobald das Sekretariat sie übernommen hat');
  });

  it('takes a no at once after the child has left, and offers no yes any more', async () => {
    let list = [mine(true)];
    const leo = () => ({ ...child('Leo', [photo(CLASS, 'Klasse', list)]), left: true });
    await setUp({
      list: () => Promise.resolve([leo()]),
      setPhoto: (_: string, __: PhotoConsent, granted: boolean) => {
        list = [mine(granted)];
        return Promise.resolve(leo());
      },
    });
    const f = TestBed.createComponent(ConsentsPage);
    await settle(f);
    expect(words(f.nativeElement as HTMLElement)).toContain('Leo ist nicht mehr an der Schule.');
    expect(el(f, 'consents.photo.yes')).toBeNull();
    await click(f, 'consents.photo.no');
    expect(words(el(f, 'consents.ask'))).not.toContain('Sekretariat');
    await click(f, 'consents.revoke');
    expect(pressed(f, 'consents.photo.no')).toBe('true');
  });

  it('tells nobody who may not decide that she can take something back', async () => {
    const leo = { ...child('Leo', [photo(CLASS, 'Klasse', [his(true)])]), left: true, mayChange: false };
    await setUp({ list: () => Promise.resolve([leo]) });
    const f = TestBed.createComponent(ConsentsPage);
    await settle(f);
    expect(words(f.nativeElement as HTMLElement)).toContain('Was für Leo gilt.');
    expect(words(f.nativeElement as HTMLElement)).not.toContain('widerrufen');
  });

  it('asks before a no that hides photos, keeps on request, and shows what holds when a change fails', async () => {
    const sent: [string, boolean, number][] = [];
    let fail: Error | undefined;
    await setUp({
      list: () =>
        Promise.resolve([
          child('Leo', [photo(CLASS, 'Klasse', [mine(true)])]),
          child('Nora', [photo(CLASS, 'Klasse')]),
        ]),
      setPhoto: (id: string, p: PhotoConsent, granted: boolean) => {
        sent.push([id, granted, p.textVersion]);
        return fail ? Promise.reject(fail) : Promise.resolve(child(id, [photo(CLASS, 'Klasse', [mine(granted)])]));
      },
    });
    const f = TestBed.createComponent(ConsentsPage);
    await settle(f);
    expect([pressed(f, 'consents.photo.yes'), pressed(f, 'consents.photo.no')]).toEqual(['true', 'false']);
    await click(f, 'consents.photo.no');
    expect(words(el(f, 'consents.ask'))).toContain('Einwilligung für «Klasse» widerrufen?');
    await click(f, 'consents.keep');
    expect(el(f, 'consents.ask')).toBeNull();
    expect(sent).toEqual([]);

    await click(f, 'consents.photo.no');
    fail = new Error('lost');
    await click(f, 'consents.revoke');
    expect(words(el(f, 'consents.error'))).not.toBe('');
    expect(pressed(f, 'consents.photo.yes')).toBe('true');
    fail = undefined;
    await click(f, 'consents.revoke');
    expect(pressed(f, 'consents.photo.no')).toBe('true');
    expect(el(f, 'consents.error')).toBeNull();

    // Another child has her own; giving needs no question, and what was said about Leo is gone.
    await click(f, 'consents.child', 1);
    expect(words(el(f, 'consents.said'))).toBe('');
    await click(f, 'consents.photo.yes');
    expect(pressed(f, 'consents.photo.yes')).toBe('true');
    expect(sent).toEqual([
      ['Leo', false, 4],
      ['Leo', false, 4],
      ['Nora', true, 4],
    ]);
  });

  it('says for each audience what a no changes, and what stays', async () => {
    let photos = [
      photo(CLASS, 'Klasse', [mine(true)]),
      photo(SCHOOL, 'Schule', [mine(true)]),
      photo(PUBLIC, 'Öffentlich', [mine(true)]),
    ];
    const changes = signal(0);
    await setUp({ changes, list: () => Promise.resolve([child('Leo', photos)]) });
    const f = TestBed.createComponent(ConsentsPage);
    await settle(f);
    const asked = async (index: number) => {
      await click(f, 'consents.photo.no', index);
      return words(el(f, 'consents.ask'));
    };
    expect(await asked(0)).toContain('Fotos in Mitteilungen an die Klasse, auf denen Leo markiert ist');
    expect(await asked(1)).toContain('Fotos in Mitteilungen an die Klasse bleiben: Dafür gilt «Klasse» weiter.');
    expect(await asked(2)).toContain('Das Sekretariat bekommt die Aufgabe');
    photos = [photo(CLASS, 'Klasse', [mine(false)]), photo(SCHOOL, 'Schule', [mine(true)])];
    changes.set(1);
    await settle(f);
    expect(await asked(1)).not.toContain('bleiben');
  });

  it('shows who said no against her yes, and lets her say no to what nobody allowed without a question', async () => {
    const sent: boolean[] = [];
    let list = [his(false)];
    await setUp({
      list: () => Promise.resolve([child('Leo', [photo(CLASS, 'Klasse', list)])]),
      setPhoto: (_: string, __: PhotoConsent, granted: boolean) => {
        sent.push(granted);
        list = [his(false), mine(granted)];
        return Promise.resolve(child('Leo', [photo(CLASS, 'Klasse', list)]));
      },
    });
    const f = TestBed.createComponent(ConsentsPage);
    await settle(f);
    await click(f, 'consents.photo.yes');
    expect(words(el(f, 'consents.said'))).toContain('trotzdem nicht, solange jemand anderes Nein sagt');
    expect(words(el(f, 'consents.photo.state'))).toBe('Nicht eingewilligt');
    expect(words(el(f, 'consents.against'))).toBe('Es gilt Nein, bis Reto Wyss es ändert.');
    await click(f, 'consents.photo.no');
    expect(el(f, 'consents.ask')).toBeNull();
    expect(sent).toEqual([true, false]);
  });

  it('reads the new text when the school changed it, and does not decide about the old one', async () => {
    let reads = 0;
    await setUp({
      list: () =>
        Promise.resolve([child('Leo', [photo(CLASS, ++reads > 1 ? 'Lerngruppe' : 'Klasse', [mine(true, false)])])]),
      setPhoto: () => Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale')),
    });
    const f = TestBed.createComponent(ConsentsPage);
    await settle(f);
    expect(words(el(f, 'consents.photo.again'))).toContain('Bitte entscheide neu');
    await click(f, 'consents.photo.yes');
    expect(words(el(f, 'consents.photo'))).toContain('Lerngruppe');
    expect(words(el(f, 'consents.error'))).toContain('Lies ihn bitte noch einmal');
  });
});

describe('the answer to a consent form', () => {
  const form = (version: number, state = AnnouncementState.ANNOUNCEMENT_STATE_PUBLISHED) =>
    Announcement.fromPartial({ id: 'a', state, content: { consent: { question: 'Darf sie?', version } } });

  it('may be changed later, and a refusal of the server keeps the card open', async () => {
    const answers: [number, boolean][] = [];
    let error = new GrpcError(GrpcStatus.UNAVAILABLE, 'lost');
    await setUp({
      answer: (_: string, version: number, __: ChildRegistration, agrees: boolean) => {
        answers.push([version, agrees]);
        return Promise.reject(error);
      },
    });
    const f = TestBed.createComponent(ConsentCard);
    let outdated = 0;
    f.componentInstance.outdated.subscribe(() => outdated++);
    f.componentRef.setInput('announcement', form(2));
    f.componentRef.setInput(
      'child',
      ChildRegistration.fromPartial({ mayAnswer: true, state: YES, decisions: [mine(true)] }),
    );
    await settle(f);
    expect(words(el(f, 'comm.consent.state'))).toBe('Eingewilligt');
    await click(f, 'comm.consent.change');
    await click(f, 'comm.consent.refuse');
    expect(words(el(f, 'comm.consent.error'))).not.toBe('');
    expect(el(f, 'comm.consent.refuse')).not.toBeNull();
    expect(outdated).toBe(0);
    // The author changed the form meanwhile: the page reads it again.
    error = new GrpcError(GrpcStatus.ABORTED, 'stale');
    await click(f, 'comm.consent.refuse');
    expect(outdated).toBe(1);
    expect(words(el(f, 'comm.consent.error'))).toContain('wurde eben geändert');
    expect(answers).toEqual([
      [2, false],
      [2, false],
    ]);
  });

  it('asks nobody whose child left or whose form was taken back', async () => {
    await setUp({});
    const f = TestBed.createComponent(ConsentCard);
    f.componentRef.setInput('announcement', form(1));
    f.componentRef.setInput('child', ChildRegistration.fromPartial({ left: true, firstName: 'Lina', state: OPEN }));
    await settle(f);
    expect(el(f, 'comm.consent.agree')).toBeNull();
    f.componentRef.setInput('announcement', form(1, AnnouncementState.ANNOUNCEMENT_STATE_CANCELLED));
    f.componentRef.setInput('child', ChildRegistration.fromPartial({ mayAnswer: false, state: OPEN }));
    await settle(f);
    expect(el(f, 'comm.consent.agree')).toBeNull();
    expect(words(el(f, 'comm.consent'))).toContain('Die Schule hat dieses Formular zurückgezogen.');
  });
});

describe('the consents for the office', () => {
  it('keeps what she typed when the text changed, and says when a colleague was faster', async () => {
    let error = new GrpcError(GrpcStatus.ABORTED, 'stale');
    const leo = ChildConsents.fromPartial({
      ...child('Leo', [photo(CLASS, 'Klasse')]),
      guardians: [{ userId: 'he', name: 'Reto Wyss' }],
    });
    const students = [{ id: 'Leo', name: 'Leo Keller', className: '' }];
    await setUp(
      {
        list: () => Promise.resolve([leo]),
        takedowns: () =>
          Promise.resolve([PhotoTakedown.fromPartial({ takedownId: 't', studentName: 'Leo Keller', askedAt: AT })]),
        setPhoto: () => Promise.reject(error),
        settle: () => Promise.reject(error),
      },
      {},
      [
        { provide: CommApi, useValue: { form: () => Promise.resolve({ students }) } },
        { provide: PhoneApi, useValue: { changes: signal(0) } },
        { provide: SessionStore, useValue: { view: signal(Role.ROLE_SECRETARY) } },
      ],
    );
    const f = TestBed.createComponent(OfficeConsentsPage);
    await settle(f);
    const type = async (e2e: string, text: string, event = 'input') => {
      const field = el(f, e2e) as HTMLInputElement;
      field.value = text;
      field.dispatchEvent(new Event(event));
      await settle(f);
    };
    await type('consents.search', 'leo');
    await click(f, 'consents.found');
    await click(f, 'consents.paper.save');
    expect(words(f.nativeElement as HTMLElement)).toContain('Wähle, wer unterschrieben hat.');
    await type('consents.paper.what', `photo-${CLASS}`, 'change');
    await type('consents.paper.who', 'he', 'change');
    await click(f, 'consents.paper.no');
    await type('consents.paper.note', 'Ordner 3');
    await click(f, 'consents.paper.save');
    expect(words(el(f, 'consents.error'))).toContain('Prüfe, ob das Papier noch dazu passt');
    expect((el(f, 'consents.paper.note') as HTMLInputElement).value).toBe('Ordner 3');
    error = new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'done');
    await click(f, 'consents.takedown.settle');
    expect(words(el(f, 'consents.error'))).toContain('Das ist schon erledigt');
  });
});

@Component({
  imports: [PhotosCard],
  template: `<sk-photos-card
    [photos]="photos()"
    [students]="students"
    [missing]="missing()"
    [types]="['image/jpeg']"
    (changed)="photos.set($event)"
  />`,
})
class Host {
  readonly photos = signal<readonly DraftPhoto[]>([
    { id: 'p1', nobody: false, children: [{ id: 'leo', name: 'Leo Keller' }] },
    { id: 'p2', nobody: false, children: [{ id: 'ali', name: 'Alina Tanner' }] },
  ]);
  readonly students = [
    { id: 'leo', name: 'Leo Keller', className: '' },
    { id: 'ali', name: 'Alina Tanner', className: '' },
  ];
  readonly missing = signal<MissingConsent[]>([]);
}

describe('the photos of a letter', () => {
  it('names the child without consent until she or her photo is gone', async () => {
    await setUp({});
    const f = TestBed.createComponent(Host);
    await settle(f);
    expect(el(f, 'comm.photos.stopped')).toBeNull();
    f.componentInstance.missing.set([
      MissingConsent.fromPartial({
        attachmentId: 'p2',
        position: 2,
        studentName: 'Alina Tanner',
        audienceName: 'Klasse',
      }),
    ]);
    await settle(f);
    // The first photo is taken out: the warning follows the photo to its new number.
    all(f, 'comm.photos.remove')[0]!.click();
    await settle(f);
    expect(words(el(f, 'comm.photos.missing'))).toBe('Alina Tanner auf Foto 1, Publikum «Klasse»');
    // She was tagged by mistake: without her nothing stops the letter.
    el(f, 'comm.photos.mark')!.click();
    await settle(f);
    el(f, 'comm.photos.child')!.querySelector('button')!.click();
    await settle(f);
    expect(el(f, 'comm.photos.stopped')).toBeNull();
    const search = el(f, 'comm.photos.search') as HTMLInputElement;
    search.value = 'kel';
    search.dispatchEvent(new Event('input'));
    await settle(f);
    el(f, 'comm.photos.found')!.click();
    await settle(f);
    expect(f.componentInstance.photos()).toEqual([
      { id: 'p2', nobody: false, children: [{ id: 'leo', name: 'Leo Keller' }] },
    ]);
  });

  it('lets her say that one recognises nobody, until she tags a child', async () => {
    await setUp({});
    const f = TestBed.createComponent(Host);
    f.componentInstance.photos.set([{ id: 'p1', nobody: false, children: [] }]);
    await settle(f);
    el(f, 'comm.photos.nobody')!.click();
    await settle(f);
    expect(f.componentInstance.photos()[0]!.nobody).toBe(true);
    el(f, 'comm.photos.mark')!.click();
    await settle(f);
    const search = el(f, 'comm.photos.search') as HTMLInputElement;
    search.value = 'leo';
    search.dispatchEvent(new Event('input'));
    await settle(f);
    el(f, 'comm.photos.found')!.click();
    await settle(f);
    expect(f.componentInstance.photos()[0]).toMatchObject({ nobody: false, children: [{ id: 'leo' }] });
    expect(el(f, 'comm.photos.nobody')).toBeNull();
  });

  it('adds the photos it could read and names the one it could not', async () => {
    let n = 0;
    await setUp(
      {},
      {
        uploadPhoto: (file: File) =>
          file.name === 'x.heic' ? Promise.reject(new FileRefused('type')) : Promise.resolve({ id: `new${++n}` }),
      },
    );
    const f = TestBed.createComponent(Host);
    await settle(f);
    const input = el(f, 'comm.photos.upload') as HTMLInputElement;
    const chosen = new DataTransfer();
    for (const name of ['a.jpg', 'x.heic', 'b.jpg']) chosen.items.add(new File(['x'], name));
    input.files = chosen.files;
    input.dispatchEvent(new Event('change'));
    await settle(f);
    expect(f.componentInstance.photos().map((p) => p.id)).toEqual(['p1', 'p2', 'new1', 'new2']);
    expect(words(el(f, 'comm.photos.error'))).toContain('x.heic');
  });
});

describe('the photo before the upload', () => {
  it('is drawn again: smaller than the limit and without what the camera wrote', async () => {
    const files = TestBed.configureTestingModule({ providers: [Files] }).inject(Files);
    const sent: File[] = [];
    files.upload = (file) => {
      sent.push(file);
      return Promise.resolve({ id: 'p', name: file.name, contentType: file.type, size: 1n });
    };
    const canvas = document.createElement('canvas');
    [canvas.width, canvas.height] = [2400, 1200];
    const png = await new Promise<Blob>((done) => canvas.toBlob((b) => done(b!), 'image/png'));
    // A text block behind the header, as a camera writes the place.
    const bytes = new Uint8Array(await png.arrayBuffer());
    const note = new TextEncoder().encode('GPS 46.94809 7.44744');
    const block = new Uint8Array([0, 0, 0, note.length, ...new TextEncoder().encode('tEXt'), ...note, 0, 0, 0, 0]);
    const photo = new File([bytes.slice(0, 33), block, bytes.slice(33)], 'IMG_2026.png', { type: 'image/png' });
    expect(new TextDecoder('latin1').decode(await photo.arrayBuffer())).toContain('GPS');
    await files.uploadPhoto(photo, ['image/jpeg', 'image/png']);
    expect(sent[0]!.name).toBe('photo.jpg');
    expect(new TextDecoder('latin1').decode(await sent[0]!.arrayBuffer())).not.toContain('GPS');
    const drawn = await createImageBitmap(sent[0]!);
    expect([drawn.width, drawn.height]).toEqual([2000, 1000]);
    // A school that allows no JPEG gets a PNG.
    await files.uploadPhoto(photo, ['application/pdf', 'image/png']);
    expect([sent[1]!.name, sent[1]!.type]).toEqual(['photo.png', 'image/png']);
    expect(new TextDecoder('latin1').decode(await sent[1]!.arrayBuffer())).not.toContain('GPS');
    await expect(files.uploadPhoto(new File(['no image'], 'x.png'), ['image/png'])).rejects.toMatchObject({
      problem: 'type',
    });
  });
});

describe('the draft with photos and a consent', () => {
  const form = GetAnnouncementFormResponse.fromPartial({});
  const base = {
    ...emptyDraft(form),
    title: 'Theater',
    photos: [{ id: 'p', nobody: false, children: [{ id: 'leo', name: 'Leo' }] }],
    consent: 'Darf sie?',
    until: '30.09.2026',
  };

  it('sends photos with every kind and the question with a consent form alone', () => {
    const letter = checkDraft(base, true).content!;
    expect(letter.photos).toMatchObject([{ attachmentId: 'p', studentIds: ['leo'] }]);
    expect(letter.consent).toBeUndefined();
    const kind = AnnouncementKind.ANNOUNCEMENT_KIND_CONSENT;
    const consent = checkDraft({ ...base, kind }, true).content!;
    expect(consent.photos).toMatchObject([{ attachmentId: 'p', studentIds: ['leo'], nobody: false }]);
    expect(consent.consent).toMatchObject({ question: 'Darf sie?', answerUntil: { year: 2026, month: 9, day: 30 } });
    expect(checkDraft({ ...base, kind, consent: ' ', until: '' }, true).errors).toEqual({
      consent: 'comm.error.consent',
      until: 'comm.error.answerUntil',
    });
    const again = draftOf({
      content: { ...consent, audience: { kind: 0, ids: [], groupName: '' } },
      attachments: [],
    } as never);
    expect(again).toMatchObject({ consent: 'Darf sie?', until: '30.09.2026' });
  });
});
