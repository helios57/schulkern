import { Type, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { of } from 'rxjs';
import { vi } from 'vitest';
import {
  AnswerPermissionRequest,
  ChildPermission,
  ChildPermissions,
  GetPermissionSettingsResponse,
  ListAllowedResponse,
} from '../../../gen/schulkern/core/v1/permissions';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../i18n/i18n';
import { listsDictionary } from '../lists/lists.i18n';
import { SessionStore } from '../rpc/session.store';
import { settingsDictionary } from '../settings/settings.i18n';
import { AllowedPage } from './allowed.page';
import { PermissionSettingsPage } from './permission-settings.page';
import { PermissionsApi } from './permissions.api';
import { permissionsDictionary } from './permissions.i18n';
import { PermissionsPage } from './permissions.page';

const refusal = (code: GrpcStatus, message = '') => new GrpcError(code, message);
const OPTIONS = ['Nein', 'Im Einzelfall', 'Ja'];

async function render<T>(component: Type<T>, api: Record<string, unknown>, id = '') {
  const changed = signal<{ studentId: string } | null>(null);
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: ActivatedRoute, useValue: { paramMap: of(convertToParamMap(id ? { id } : {})) } },
      { provide: SessionStore, useValue: { view: signal(Role.ROLE_SECRETARY), features: signal([]) } },
      { provide: PermissionsApi, useValue: { changed, ...api } },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('permissions', permissionsDictionary);
  await i18n.register('lists', listsDictionary);
  await i18n.register('settings', settingsDictionary);
  const fixture = TestBed.createComponent(component);
  const el: HTMLElement = fixture.nativeElement;
  const settle = async () => {
    for (let turn = 0; turn < 10; turn++) await fixture.whenStable();
  };
  await settle();
  const all = (name: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${name}"]`)];
  return {
    changed,
    settle,
    all,
    texts: (name: string) => all(name).map((e) => e.textContent?.replace(/\s+/g, ' ').trim() ?? ''),
    click: async (name: string, i = 0) => {
      all(name)[i]!.click();
      await settle();
    },
    put: async (name: string, value: string, event = 'input', i = 0) => {
      const input = all(name)[i] as HTMLInputElement;
      input.value = value;
      input.dispatchEvent(new Event(event));
      await settle();
    },
  };
}

beforeEach(() => vi.spyOn(console, 'warn').mockImplementation(() => undefined));

const child = (topic: Parameters<typeof ChildPermission.fromPartial>[0], more: Partial<ChildPermissions> = {}) =>
  ChildPermissions.fromPartial({
    studentId: 'norah',
    firstName: 'Norah',
    name: 'Norah Keller',
    mayAnswer: true,
    topics: [
      ChildPermission.fromPartial({
        topicId: 'village',
        name: 'Dorf',
        options: OPTIONS,
        textVersion: 2,
        mayAnswer: true,
        ...topic,
      }),
    ],
    ...more,
  });

describe('what the school asks a family', () => {
  it('an answer waits for the office, and what held before holds until then', async () => {
    const sent: AnswerPermissionRequest[] = [];
    const mine = (choice: number, waiting: boolean) => ({
      userId: 'mirjam',
      own: true,
      choice,
      waiting,
      holds: !waiting,
    });
    let now = child({ choice: 2, answers: [mine(2, false)] });
    const page = await render(PermissionsPage, {
      permissions: async () => [now],
      answer: async (request: AnswerPermissionRequest) => {
        sent.push(request);
        now = child({ choice: 2, answers: [mine(2, false), mine(0, true)] });
      },
    });
    expect(page.texts('permissions.topic.holds')).toEqual(['Ja']);
    expect(page.all('permissions.save')).toHaveLength(0);
    await page.click('permissions.choice', 0);
    await page.click('permissions.save');
    expect(sent.map((r) => [r.studentId, r.topicId, r.choice, r.textVersion, r.note])).toEqual([
      ['norah', 'village', 0, 2, ''],
    ]);
    expect(page.texts('permissions.saved')).toEqual(['Gespeichert. Gilt, sobald das Sekretariat es übernommen hat.']);
    expect(page.texts('permissions.topic.holds')).toEqual(['Ja']);
    expect(page.texts('permissions.topic.withdrawn')).toEqual(['Widerruf gemeldet']);
    expect(page.texts('permissions.answer.waits')).toHaveLength(1);
  });

  it('a lost answer goes out again under its key, another choice under a new one', async () => {
    const sent: AnswerPermissionRequest[] = [];
    const page = await render(PermissionsPage, {
      permissions: async () => [child({})],
      answer: async (request: AnswerPermissionRequest) => {
        sent.push(request);
        if (sent.length < 3) throw refusal(GrpcStatus.UNAVAILABLE);
      },
    });
    await page.click('permissions.choice', 1);
    await page.click('permissions.save');
    expect(page.texts('permissions.problem')).toEqual(['Nicht gespeichert. Versuche es noch einmal.']);
    await page.click('permissions.save');
    await page.click('permissions.choice', 2);
    await page.click('permissions.save');
    expect(sent[1]!.idempotencyKey).toBe(sent[0]!.idempotencyKey);
    expect(sent[2]!.idempotencyKey).not.toBe(sent[0]!.idempotencyKey);
    expect(sent.map((r) => r.choice)).toEqual([1, 1, 2]);
  });

  it('a text that changed meanwhile is read before it is answered', async () => {
    let version = 2;
    const page = await render(PermissionsPage, {
      permissions: async () => [child({ textVersion: version, description: `Text ${version}` })],
      answer: async () => {
        version = 3;
        throw refusal(GrpcStatus.ABORTED, 'stale');
      },
    });
    await page.click('permissions.choice', 2);
    await page.click('permissions.save');
    expect(page.texts('permissions.problem')[0]).toContain('Die Schule hat den Text inzwischen geändert.');
    expect(page.texts('permissions.topic')[0]).toContain('Text 3');
    expect((page.all('permissions.choice')[2] as HTMLInputElement).checked).toBe(false);
  });

  it('a student reads her own answers, and nothing of what holds', async () => {
    const own = { own: true, choice: 1, holds: true };
    const page = await render(PermissionsPage, {
      permissions: async () => [child({ photo: true, options: [], answers: [own] }, { self: true })],
    });
    expect(page.all('permissions.topic.holds')).toHaveLength(0);
    expect(page.texts('permissions.child.name')).toEqual(['Deine Antworten']);
    expect(page.texts('permissions.topic.name')).toEqual(['Fotos und Videos: Dorf']);
    expect(page.texts('permissions.answer')[0]).toContain('Du: Erlaubt');
  });

  it('the office says whose paper it is and where it lies', async () => {
    const sent: AnswerPermissionRequest[] = [];
    const people = [
      { userId: 'mirjam', name: 'Mirjam Keller' },
      { userId: '', name: 'Norah Keller' },
    ];
    const page = await render(
      PermissionsPage,
      {
        permissions: async () => [child({ mayAnswer: false }, { mayAnswer: false, people })],
        answer: async (request: AnswerPermissionRequest) => void sent.push(request),
      },
      'norah',
    );
    expect(page.all('permissions.choice')).toHaveLength(0);
    // The child is not asked here.
    await page.put('permissions.paper.who', 'child', 'change');
    expect(page.all('permissions.choice')).toHaveLength(0);
    await page.put('permissions.paper.who', 'mirjam', 'change');
    await page.click('permissions.choice', 2);
    await page.click('permissions.save');
    expect(sent).toHaveLength(0);
    expect(page.texts('permissions.paper')[0]).toContain('Schreibe, wo das Blatt liegt.');
    await page.put('permissions.paper.note', 'Ordner 3');
    await page.click('permissions.save');
    expect(sent.map((r) => [r.userId, r.note, r.choice])).toEqual([['mirjam', 'Ordner 3', 2]]);
  });

  it('about a child who has left she can only take back what is allowed', async () => {
    const own = (choice: number) => ({ userId: 'mirjam', own: true, choice, holds: true });
    let now = child({ choice: 1, answers: [own(1)] }, { left: true });
    const sent: number[] = [];
    const page = await render(PermissionsPage, {
      permissions: async () => [now],
      answer: async (request: AnswerPermissionRequest) => {
        sent.push(request.choice);
        now = child({ choice: 0, answers: [own(0)] }, { left: true });
      },
    });
    const offered = () => page.all('permissions.choice').map((e) => e.parentElement!.textContent!.trim());
    expect(page.texts('permissions.child.left')[0]).toContain('Nicht mehr an der Schule');
    expect(offered()).toEqual(['Nein', 'Im Einzelfall']);
    await page.click('permissions.choice', 0);
    await page.click('permissions.save');
    expect(sent).toEqual([0]);
    expect(offered()).toEqual(['Nein']);
  });

  it('about a child who has left she is offered no more than the more careful answer that waits', async () => {
    const answers = [
      { userId: 'mirjam', own: true, choice: 2, holds: true },
      { userId: 'mirjam', own: true, choice: 1, waiting: true },
    ];
    const page = await render(PermissionsPage, {
      permissions: async () => [child({ choice: 2, answers }, { left: true })],
    });
    const offered = page.all('permissions.choice').map((e) => e.parentElement!.textContent!.trim());
    expect(offered).toEqual(['Nein', 'Im Einzelfall']);
  });

  it('tells nobody who may not answer that she can take something back', async () => {
    const page = await render(PermissionsPage, {
      permissions: async () => [child({ choice: 1, mayAnswer: false }, { left: true, mayAnswer: false })],
    });
    expect(page.all('permissions.child')).toHaveLength(1);
    expect(page.all('permissions.child.left')).toHaveLength(0);
  });

  it('without a right the page says so', async () => {
    const page = await render(PermissionsPage, {
      permissions: () => Promise.reject(refusal(GrpcStatus.PERMISSION_DENIED, 'student')),
    });
    expect(page.all('permissions.missing')).toHaveLength(1);
    expect(page.all('permissions.unloaded')).toHaveLength(0);
  });
});

describe('what is allowed', () => {
  const answers = (village: number | undefined, withdrawalReported = false) => [
    { topicId: 'school', choice: 1 },
    { topicId: 'village', choice: village, withdrawalReported },
  ];
  const list = ListAllowedResponse.fromPartial({
    topics: [
      { id: 'school', name: 'Schulintern', photo: true },
      { id: 'village', name: 'Dorf', options: OPTIONS },
    ],
    children: [
      { studentId: 'norah', firstName: 'Norah', lastName: 'Keller', answers: answers(2, true) },
      { studentId: 'mael', firstName: 'Mael', lastName: 'Wyss', answers: answers(undefined) },
      { studentId: 'ben', firstName: 'Ben', lastName: 'Aeschlimann', answers: answers(0) },
    ],
    requests: [
      {
        id: 'r1',
        studentId: 'norah',
        studentName: 'Norah Keller',
        topicId: 'village',
        byName: 'Mirjam Keller',
        choice: 0,
        before: 2,
        after: 0,
      },
      { id: 'r2', studentId: 'mael', studentName: 'Mael Wyss', topicId: 'village', byName: 'Sandra Wyss', choice: 2 },
    ],
    mayTakeOver: true,
  });

  it('no answer is never a yes, and the filters leave the children with this answer', async () => {
    const printed: unknown[] = [];
    const page = await render(AllowedPage, {
      allowed: async () => list,
      pdf: async (...args: unknown[]) => {
        printed.push(args);
        throw refusal(GrpcStatus.UNAVAILABLE);
      },
    });
    const names = () => page.texts('allowed.child.name');
    expect(names()).toEqual(['Norah Keller', 'Mael Wyss', 'Ben Aeschlimann']);
    expect(page.texts('allowed.child.answer')).toEqual([
      'Erlaubt',
      'Ja Widerruf gemeldet',
      'Erlaubt',
      'Noch nicht beantwortet',
      'Erlaubt',
      'Nein',
    ]);
    await page.put('allowed.answer', 'open', 'change');
    expect(names()).toEqual(['Mael Wyss']);
    await page.put('allowed.answer', 'withdrawn', 'change');
    expect(names()).toEqual(['Norah Keller']);
    await page.put('allowed.topic', 'village', 'change');
    await page.put('allowed.answer', '0', 'change');
    expect(names()).toEqual(['Ben Aeschlimann']);
    await page.click('allowed.pdf');
    expect(printed).toEqual([[['ben'], ['village'], 'Nein']]);
    expect(page.texts('allowed.problem')).toEqual(['Das PDF ist nicht entstanden. Versuche es noch einmal.']);
    // The answer of one topic says nothing about another.
    await page.put('allowed.topic', '', 'change');
    expect(names()).toHaveLength(3);
  });

  it('the office reads what will hold, and an answer that changed meanwhile is shown anew', async () => {
    let reads = 0;
    const taken: string[][] = [];
    const page = await render(AllowedPage, {
      allowed: async () => {
        reads++;
        return list;
      },
      takeOver: async (_: string, ids: string[]) => {
        taken.push(ids);
        if (taken.length === 1) throw refusal(GrpcStatus.FAILED_PRECONDITION, 'gone');
      },
    });
    expect(page.texts('allowed.request.says')).toEqual(['Mirjam Keller: Nein', 'Sandra Wyss: Ja']);
    expect(page.texts('allowed.request.effect')).toEqual([
      'Danach gilt: Nein (jetzt: Ja)',
      'Es fehlt noch eine Antwort.',
    ]);
    await page.click('allowed.takeAll');
    expect(page.texts('allowed.problem')[0]).toContain('Eine Antwort hat sich inzwischen geändert.');
    expect(reads).toBe(2);
    await page.click('allowed.request.take', 1);
    expect(taken).toEqual([['r1', 'r2'], ['r2']]);
    expect(page.texts('allowed.note')).toEqual(['Übernommen.']);
  });
});

describe('many answers at once', () => {
  it('go in portions, and a failure in the middle says how many hold', async () => {
    const requests = Array.from({ length: 1201 }, (_, i) => ({ id: `r${i}`, studentId: 'norah', topicId: 'village' }));
    let waits = requests;
    const calls: { key: string; n: number }[] = [];
    const page = await render(AllowedPage, {
      allowed: async () => ListAllowedResponse.fromPartial({ requests: waits, mayTakeOver: true }),
      takeOver: async (key: string, ids: string[]) => {
        calls.push({ key, n: ids.length });
        if (calls.length === 2) throw refusal(GrpcStatus.UNAVAILABLE);
        waits = waits.filter((r) => !ids.includes(r.id));
      },
    });
    await page.click('allowed.takeAll');
    expect(page.texts('allowed.problem')[0]).toContain('500 von 1201 Antworten übernommen');
    expect(page.all('allowed.request')).toHaveLength(701);
    await page.click('allowed.takeAll');
    expect(calls.map((c) => c.n)).toEqual([500, 500, 500, 201]);
    // The lost portion goes out again under its key.
    expect(calls[2]!.key).toBe(calls[1]!.key);
    expect(page.texts('allowed.note')).toEqual(['701 Antworten übernommen.']);
  });

  it('a child who comes later stands there with her first day', async () => {
    const comesOn = { year: 2027, month: 2, day: 1 };
    const page = await render(AllowedPage, {
      allowed: async () =>
        ListAllowedResponse.fromPartial({
          topics: [{ id: 'school', name: 'Schulintern', photo: true }],
          children: [
            { studentId: 'mia', firstName: 'Mia', className: '1. Klasse', comesOn, answers: [{ topicId: 'school' }] },
          ],
        }),
    });
    expect(page.texts('allowed.child.class')).toEqual(['1. Klasse · Eintritt am 01.02.2027']);
  });
});

describe('the settings of the permissions', () => {
  const settings = GetPermissionSettingsResponse.fromPartial({
    topics: [
      {
        id: 'school',
        name: 'Schulintern',
        photo: true,
        offered: true,
        levels: [{ levelId: 'os', name: 'OS', asked: true, childAnswers: true }],
      },
      {
        id: 'village',
        name: 'Dorf',
        options: OPTIONS,
        offered: true,
        answered: 4,
        levels: [{ levelId: 'os', name: 'OS' }],
      },
    ],
    rowVersion: 3n,
  });

  it('another text asks the families again only when she says so', async () => {
    const saved: unknown[][] = [];
    const page = await render(PermissionSettingsPage, {
      settings: async () => settings,
      saveTopic: async (...args: unknown[]) => {
        saved.push(args);
        if (saved.length === 1) throw refusal(GrpcStatus.FAILED_PRECONDITION, 'ask_again');
      },
    });
    expect(page.texts('permissionSettings.topic.levels')).toEqual(['OS (auch das Kind)', 'Auf keiner Stufe']);
    await page.click('permissionSettings.edit', 1);
    expect(page.all('permissionSettings.again')).toHaveLength(0);
    await page.put('permissionSettings.description', 'Neu');
    await page.click('permissionSettings.save');
    expect(page.texts('permissionSettings.failed')[0]).toContain('gilt nur noch ihr Nein');
    await page.click('permissionSettings.again');
    await page.click('permissionSettings.save');
    expect(saved.map((s) => s[2])).toEqual([false, true]);
    expect(saved[1]![0]).not.toBe(saved[0]![0]);
    expect(page.all('permissionSettings.form')).toHaveLength(0);
  });

  it('says how many permissions are open again before the children answer too', async () => {
    const os = { levelId: 'os', name: 'OS', asked: true, childOpen: 12 };
    const one = { levelId: 'ps', name: 'PS', asked: true, childOpen: 1 };
    const topics = [{ id: 'school', name: 'Schulintern', photo: true, offered: true, levels: [os, one] }];
    const page = await render(PermissionSettingsPage, {
      settings: async () => GetPermissionSettingsResponse.fromPartial({ topics }),
    });
    await page.click('permissionSettings.edit', 0);
    expect(page.all('permissionSettings.level.opens')).toHaveLength(0);
    await page.click('permissionSettings.level.child', 0);
    await page.click('permissionSettings.level.child', 1);
    expect(page.texts('permissionSettings.level.opens').map((t) => t.split(',')[0])).toEqual([
      'Dadurch sind 12 Einwilligungen wieder offen',
      'Dadurch ist eine Einwilligung wieder offen',
    ]);
    // Nothing is allowed yet for a permission that is new.
    await page.click('permissionSettings.cancel');
    await page.click('permissionSettings.add');
    await page.click('permissionSettings.level.child', 0);
    expect(page.all('permissionSettings.level.opens')).toHaveLength(0);
  });

  it('asks before the no of the children counts no more', async () => {
    const os = { levelId: 'os', name: 'OS', asked: true, childAnswers: true, childNo: 3 };
    const topics = [{ id: 'school', name: 'Schulintern', photo: true, offered: true, levels: [os] }];
    const saved: unknown[][] = [];
    const page = await render(PermissionSettingsPage, {
      settings: async () => GetPermissionSettingsResponse.fromPartial({ topics }),
      saveTopic: async (...args: unknown[]) => {
        saved.push(args);
        if (saved.length === 1) throw refusal(GrpcStatus.FAILED_PRECONDITION, 'child_no');
      },
    });
    await page.click('permissionSettings.edit', 0);
    expect(page.all('permissionSettings.level.falls')).toHaveLength(0);
    await page.click('permissionSettings.level.child');
    expect(page.texts('permissionSettings.level.falls')[0]).toContain('das Nein von 3 Kindern nicht mehr');
    await page.click('permissionSettings.save');
    expect(page.texts('permissionSettings.failed')[0]).toContain('Bitte bestätige');
    await page.click('permissionSettings.dropNo');
    await page.click('permissionSettings.save');
    expect(saved.map((s) => s[3])).toEqual([false, true]);
    expect(page.all('permissionSettings.form')).toHaveLength(0);
  });

  it('a level that is not asked asks no child either', async () => {
    const page = await render(PermissionSettingsPage, { settings: async () => settings });
    await page.click('permissionSettings.edit', 0);
    // A question about photos has its own words, and no other answers than no and yes.
    expect((page.all('permissionSettings.name')[0] as HTMLInputElement).value).toBe('Schulintern');
    expect(page.all('permissionSettings.option')).toHaveLength(0);
    const box = () => page.all('permissionSettings.level.child')[0] as HTMLInputElement;
    expect(box().checked).toBe(true);
    await page.click('permissionSettings.level.asked');
    expect([box().checked, box().disabled]).toEqual([false, true]);
  });
});
