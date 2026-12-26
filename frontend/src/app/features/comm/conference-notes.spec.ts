import { signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { describe, expect, it, vi } from 'vitest';
import {
  ConferenceEntry,
  GetShortTalkFormResponse,
  SaveShortTalkRequest,
  ShareConferenceNoteRequest,
} from '../../../gen/schulkern/comm/v1/conference_notes';
import { I18n } from '../../core/i18n/i18n';
import { Leave } from '../../core/leave';
import { SessionStore } from '../../core/rpc/session.store';
import { roundsDictionary } from './comm.i18n';
import { ConferenceNotes } from './conference-notes';
import { NotesApi } from './notes.api';
import { TalkForm } from './talk-form';

// The open question before sharing or removing, and a short talk whose answer was lost (slice 9B.45; UJ-04.S97, E97).

const el = (f: ComponentFixture<unknown>, e2e: string) =>
  (f.nativeElement as HTMLElement).querySelector<HTMLElement>(`[data-e2e="${e2e}"]`);
const words = (e: HTMLElement | null) => e?.textContent?.replace(/\s+/g, ' ').trim() ?? '';

async function settle(f: ComponentFixture<unknown>): Promise<void> {
  for (let round = 0; round < 4; round++) {
    f.detectChanges();
    await f.whenStable();
    for (let tick = 0; tick < 5; tick++) await Promise.resolve();
  }
}

async function click(f: ComponentFixture<unknown>, e2e: string): Promise<void> {
  el(f, e2e)!.click();
  await settle(f);
}

const day = { year: 2027, month: 1, day: 11 };
const MIRJAM = { id: 'u-mirjam', name: 'Mirjam Keller' };
const RETO = { id: 'u-reto', name: 'Reto Wyss' };

const talk = (text: string, rowVersion: bigint, readers = [MIRJAM]) =>
  ConferenceEntry.fromPartial({
    talkId: 't1',
    kind: 1,
    day,
    startsAt: '07:30',
    team: ['Lukas Meier'],
    mayWrite: true,
    readers,
    draft: { noteId: 'n1', text, rowVersion, byName: 'Karin Tobler', day, at: '08:00' },
  });

async function setUp(api: object): Promise<void> {
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      Leave,
      { provide: SessionStore, useValue: { connected: signal(true) } },
      { provide: NotesApi, useValue: api },
    ],
  });
  TestBed.overrideComponent(ConferenceNotes, { set: { providers: [{ provide: NotesApi, useValue: api }] } });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('rounds', roundsDictionary);
}

/** The card about a child with one talk; `change` is what somebody else does, heard live or not. */
async function card() {
  const changes = signal(0);
  const now = { entry: talk('Gelesen', 3n) };
  const shared: Omit<ShareConferenceNoteRequest, 'idempotencyKey'>[] = [];
  const removed: bigint[] = [];
  await setUp({
    changes,
    list: () => Promise.resolve({ studentName: 'Leo Keller', entries: [now.entry], mayTalk: true }),
    share: (r: ShareConferenceNoteRequest) => {
      shared.push(r);
      const stale = r.rowVersion !== now.entry.draft?.rowVersion;
      return stale ? Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale')) : Promise.resolve();
    },
    removeTalk: (_: string, version: bigint) => {
      removed.push(version);
      return Promise.resolve();
    },
  });
  const f = TestBed.createComponent(ConferenceNotes);
  f.componentRef.setInput('studentId', 's1');
  await vi.waitFor(() => {
    f.detectChanges();
    expect(el(f, 'person.conference')).not.toBeNull();
  });
  const change = async (entry: ConferenceEntry, live = true) => {
    now.entry = entry;
    if (live) changes.update((n) => n + 1);
    await settle(f);
  };
  return { f, change, shared, removed };
}

const LOOK = 'Hier hat sich inzwischen etwas geändert. Bitte schau es noch einmal an.';

describe('the question before sharing and removing (UJ-04.E97)', () => {
  it.each([
    ['notes.share', 'notes.share.ask', talk('Ungelesen', 4n)],
    ['notes.share', 'notes.share.ask', talk('Gelesen', 3n, [MIRJAM, RETO])],
    ['notes.remove', 'notes.remove.ask', talk('Ungelesen', 4n)],
  ])('%s closes and says so when the text or the readers change', async (open, ask, next) => {
    const { f, change, shared, removed } = await card();
    await click(f, open);
    expect(el(f, ask)).not.toBeNull();
    await change(next);
    expect(el(f, ask)).toBeNull();
    expect(words(el(f, 'notes.problem'))).toBe(LOOK);
    expect(words(el(f, 'notes.parents.text'))).toBe(next.draft!.text);
    expect([...shared, ...removed]).toEqual([]);
  });

  it('stays open while something else changes, and other readers do not matter to a removal', async () => {
    const { f, change, removed } = await card();
    await click(f, 'notes.remove');
    await change(talk('Gelesen', 3n, [MIRJAM, RETO]));
    await click(f, 'notes.remove.go');
    expect(removed).toEqual([3n]);
  });

  it('sends what she read when the page has not heard of the change', async () => {
    const { f, change, shared } = await card();
    await click(f, 'notes.share');
    await change(talk('Ungelesen', 4n), false);
    await click(f, 'notes.share.go');
    expect(shared).toEqual([{ noteId: 'n1', rowVersion: 3n, readerIds: [MIRJAM.id] }]);
    expect(el(f, 'notes.share.ask')).toBeNull();
    expect(words(el(f, 'notes.problem'))).toBe(LOOK);
  });
});

describe('a new short talk (UJ-04.S97)', () => {
  /** The form of a new talk; each save meets the next of the answers. */
  async function form(answers: (GrpcStatus | undefined)[], entries: () => ConferenceEntry[] = () => []) {
    const sent: Omit<SaveShortTalkRequest, 'idempotencyKey'>[] = [];
    await setUp({
      list: () => Promise.resolve({ entries: entries() }),
      saveTalk: (r: SaveShortTalkRequest) => {
        sent.push(r);
        const code = answers[sent.length - 1];
        return code === undefined ? Promise.resolve(1n) : Promise.reject(new GrpcError(code, 'x'));
      },
    });
    const f = TestBed.createComponent(TalkForm);
    f.componentRef.setInput('studentId', 's1');
    f.componentRef.setInput('start', GetShortTalkFormResponse.fromPartial({ day, startsAt: '08:00' }));
    await settle(f);
    const save = async (text: string) => {
      const area = el(f, 'talk.text') as HTMLTextAreaElement;
      area.value = text;
      area.dispatchEvent(new Event('input'));
      await click(f, 'talk.save');
    };
    return { f, sent, save };
  }

  it('is the same talk when it is sent again with another text after a lost answer', async () => {
    const { sent, save } = await form([GrpcStatus.UNAVAILABLE, undefined]);
    await save('Erster');
    await save('Zweiter');
    expect(sent.map((r) => [r.text, r.rowVersion])).toEqual([
      ['Erster', 0n],
      ['Zweiter', 0n],
    ]);
    expect(sent[0]!.talkId).toMatch(/^[0-9a-f-]{36}$/);
    expect(sent[1]!.talkId).toBe(sent[0]!.talkId);
  });

  it('shows what somebody else made of it since, and goes on from there', async () => {
    const other: ConferenceEntry[] = [];
    const { f, sent, save } = await form([GrpcStatus.UNAVAILABLE, GrpcStatus.ABORTED, undefined], () => other);
    await save('Erster');
    other.push({ ...talk('Ergänzt', 7n), talkId: sent[0]!.talkId });
    await save('Zweiter');
    expect(words(el(f, 'notes.meanwhile.text'))).toBe('Ergänzt');
    await click(f, 'notes.meanwhile.both');
    await click(f, 'talk.save');
    expect(sent[2]).toMatchObject({ talkId: sent[0]!.talkId, rowVersion: 7n, text: 'Ergänzt\n\nZweiter' });
  });
});
