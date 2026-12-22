import { signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  GetPhoneListResponse,
  GetPhoneShareResponse,
  PhoneShareChild,
} from '../../../gen/schulkern/comm/v1/phone_list';
import { Phone, PhoneKind } from '../../../gen/schulkern/core/v1/people';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { commDictionary } from './comm.i18n';
import { PhoneListPage } from './phone-list.page';
import { PhoneShareCard } from './phone-share-card';
import { PhoneApi } from './phone.api';

// The phone list around a stubbed API (slice 8A.10): what happens when a call refuses.

const { PHONE_KIND_MOBILE: MOBILE, PHONE_KIND_PRIVATE: HOME, PHONE_KIND_UNSPECIFIED: NONE } = PhoneKind;
const CELL = '+41790001122';
const LANDLINE = '+41440003344';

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

/** The school as the card sees it: what it holds, the calls it got and whether the next one is lost. */
class School {
  numbers: Record<string, string> = { Leo: '', Nora: '' };
  phones = [
    { kind: MOBILE, number: CELL },
    { kind: HOME, number: LANDLINE },
  ];
  className = '3./4. Klasse';
  readonly calls: [string, PhoneKind, string, number][] = [];
  lost = false;
  readonly changes = signal(0);

  share(): Promise<GetPhoneShareResponse> {
    if (this.lost) return Promise.reject(new Error('lost'));
    return Promise.resolve(
      GetPhoneShareResponse.fromPartial({
        offered: true,
        phones: this.phones,
        textVersion: 3,
        children: Object.entries(this.numbers).map(([name, number]) => ({
          studentId: name,
          firstName: name,
          name: `${name} Keller`,
          className: this.className,
          number,
        })),
      }),
    );
  }

  /** Set: the server refuses the change with it, and what holds stays. */
  refuses: Error | undefined;

  set(child: PhoneShareChild, phone: Phone | undefined, textVersion: number): Promise<void> {
    this.calls.push([child.firstName, phone?.kind ?? NONE, phone?.number ?? '', textVersion]);
    if (this.refuses) return Promise.reject(this.refuses);
    this.numbers[child.firstName] = phone?.number ?? '';
    return Promise.resolve();
  }
}

async function card(school: School): Promise<ComponentFixture<PhoneShareCard>> {
  TestBed.configureTestingModule({ providers: [provideRouter([])] });
  TestBed.overrideComponent(PhoneShareCard, { set: { providers: [{ provide: PhoneApi, useValue: school }] } });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('comm', commDictionary);
  const f = TestBed.createComponent(PhoneShareCard);
  // The card asks for the dictionary too; it is there when this one is.
  await i18n.register('comm', commDictionary);
  await settle(f);
  return f;
}

const boxes = (f: ComponentFixture<unknown>) => all(f, 'account.phones.share') as HTMLInputElement[];
const click = async (f: ComponentFixture<unknown>, index: number) => {
  boxes(f)[index]!.click();
  await settle(f);
};

describe('sharing a number', () => {
  it('shows the number and what the list says before she agrees, and asks for each child', async () => {
    const school = new School();
    const f = await card(school);
    const text = words(el(f, 'account.phones'));
    const order = ['Handy +41 79 000 11 22', 'dein Name', 'Leo Keller'].map((t) => text.indexOf(t));
    expect(order.every((at, i) => at > (order[i - 1] ?? -1))).toBe(true);
    const which = el(f, 'account.phones.which') as HTMLSelectElement;
    which.value = String(HOME);
    which.dispatchEvent(new Event('change'));
    await settle(f);
    await click(f, 0);
    expect(school.calls).toEqual([['Leo', HOME, LANDLINE, 3]]);
    expect(boxes(f).map((b) => b.checked)).toEqual([true, false]);
    expect(words(all(f, 'account.phones.state')[0]!)).toContain('+41 44 000 33 44');
    expect(words(el(f, 'account.phones.said'))).toContain('Leo');
  });

  it('withdraws again after a failed withdrawal, and never shares another number', async () => {
    const school = new School();
    school.numbers['Leo'] = LANDLINE;
    const f = await card(school);
    school.refuses = new Error('refused');
    await click(f, 0);
    // It still holds, and the switch says so.
    expect(boxes(f)[0]!.checked).toBe(true);
    expect(words(el(f, 'account.phones.error'))).not.toBe('');
    expect(words(el(f, 'account.phones.said'))).toBe('');
    school.refuses = undefined;
    await click(f, 0);
    expect(school.calls).toEqual([
      ['Leo', NONE, '', 3],
      ['Leo', NONE, '', 3],
    ]);
    expect(boxes(f)[0]!.checked).toBe(false);
    expect(school.numbers['Leo']).toBe('');
  });

  it('says that the number changed, and shows the new one before she agrees again', async () => {
    const school = new School();
    const f = await card(school);
    school.refuses = new GrpcError(GrpcStatus.ABORTED, 'stale');
    school.phones = [{ kind: MOBILE, number: LANDLINE }];
    await click(f, 0);
    expect(school.calls).toEqual([['Leo', MOBILE, CELL, 3]]);
    expect(words(el(f, 'account.phones.error'))).toContain('Bitte prüfe sie');
    expect(words(el(f, 'account.phones.number'))).toContain('+41 44 000 33 44');
    expect(boxes(f)[0]!.checked).toBe(false);
  });

  it('keeps a consent to withdraw in the holidays, and offers no new one before the classes are there', async () => {
    const school = new School();
    school.numbers['Leo'] = CELL;
    school.className = '';
    const f = await card(school);
    expect(boxes(f)).toHaveLength(1);
    expect(words(all(f, 'account.phones.child')[0]!)).toContain(
      'Mit der Klasse von Leo Keller teilen (neues Schuljahr)',
    );
    expect(words(el(f, 'account.phones.waiting'))).toBe(
      'Nora Keller: Die Liste kommt mit der Klasse im neuen Schuljahr.',
    );
    await click(f, 0);
    expect(school.calls).toEqual([['Leo', NONE, '', 3]]);
    expect(boxes(f)).toHaveLength(0);
    expect(all(f, 'account.phones.waiting')).toHaveLength(2);
  });

  it('shows no number while it cannot read what holds, and one without a number how she gets on the list', async () => {
    const school = new School();
    school.numbers['Leo'] = CELL;
    const f = await card(school);
    school.lost = true;
    school.changes.set(1);
    await settle(f);
    expect(words(f.nativeElement as HTMLElement)).not.toContain('+41');
    expect(el(f, 'account.phones.failed')).not.toBeNull();
    school.lost = false;
    school.phones = [];
    school.numbers = { Leo: '' };
    school.changes.set(2);
    await settle(f);
    expect(words(el(f, 'account.phones.none'))).toContain('Die Schule hat noch keine Telefonnummer von dir.');
    expect(boxes(f)).toEqual([]);
  });
});

describe('the list of a class', () => {
  const classes = ['Basisstufe', '3./4. Klasse'].map((name) => ({ class: { id: name, name }, children: ['Leo'] }));

  /** The page over a list that answers for the class; empty is the first one. */
  async function page(list: (classId: string) => Promise<GetPhoneListResponse>) {
    const changes = signal(0);
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: PhoneApi, useValue: { changes, list, share: () => Promise.resolve({ offered: true }) } },
        { provide: SessionStore, useValue: { view: signal(Role.ROLE_GUARDIAN) } },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('comm', commDictionary);
    const f = TestBed.createComponent(PhoneListPage);
    await settle(f);
    return { f, changes };
  }

  const answer = (classId: string, of = classes) =>
    Promise.resolve(
      GetPhoneListResponse.fromPartial({
        offered: true,
        classes: of,
        classId: classId || of[0]!.class.id,
        entries: [{ name: 'Mirjam Keller', number: CELL }],
      }),
    );
  const chosen = (f: ComponentFixture<unknown>) =>
    all(f, 'phones.class')
      .filter((b) => b.getAttribute('aria-pressed') === 'true')
      .map(words);

  it('leaves no number standing when it cannot be read any more, and one can still switch', async () => {
    let lost = 'none';
    const { f, changes } = await page((id) => (id === lost ? Promise.reject(new Error('lost')) : answer(id)));
    expect(all(f, 'phones.entry')).toHaveLength(1);
    all(f, 'phones.class')[1]!.click();
    await settle(f);
    lost = classes[1]!.class.id;
    changes.set(1);
    await settle(f);
    expect(all(f, 'phones.entry')).toHaveLength(0);
    expect(el(f, 'phones.failed')).not.toBeNull();
    expect(chosen(f)).toEqual(['3./4. Klasse (Leo)']);
    all(f, 'phones.class')[0]!.click();
    await settle(f);
    expect(el(f, 'phones.failed')).toBeNull();
    expect(chosen(f)).toEqual(['Basisstufe (Leo)']);
    expect(all(f, 'phones.entry')).toHaveLength(1);
  });

  it('goes to her other class when she may not read the chosen one any more', async () => {
    let left = false;
    const { f, changes } = await page((id) => {
      if (left && id === classes[1]!.class.id)
        return Promise.reject(new GrpcError(GrpcStatus.PERMISSION_DENIED, 'class'));
      return answer(id, left ? classes.slice(0, 1) : classes);
    });
    all(f, 'phones.class')[1]!.click();
    await settle(f);
    left = true;
    changes.set(1);
    await settle(f);
    expect(el(f, 'phones.failed')).toBeNull();
    expect(all(f, 'phones.class')).toHaveLength(0);
    expect(all(f, 'phones.entry')).toHaveLength(1);
  });

  it('says in the holidays that the list comes with the new school year', async () => {
    const { f } = await page(() => Promise.resolve(GetPhoneListResponse.fromPartial({ offered: true, waiting: true })));
    expect(words(el(f, 'phones.waiting'))).toContain('Die Telefonliste kommt mit dem neuen Schuljahr.');
    for (const other of ['phones.nobody', 'phones.failed', 'phones.off', 'phones.empty', 'phones.own'])
      expect(el(f, other)).toBeNull();
  });

  it('says that there is no list for whoever has the information alone', async () => {
    const { f } = await page(() => Promise.reject(new GrpcError(GrpcStatus.PERMISSION_DENIED, 'class')));
    expect(words(el(f, 'phones.nobody'))).toContain('Für dich gibt es keine Telefonliste.');
    expect(el(f, 'phones.failed')).toBeNull();
  });
});
