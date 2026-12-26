import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { signal } from '@angular/core';
import { describe, expect, it } from 'vitest';
import { ConferenceNote } from '../../../gen/schulkern/comm/v1/conference_notes';
import { Leave } from '../../core/leave';
import { TypedNote } from './typed-note';

const stored = (text: string, rowVersion: bigint, byName = 'Karin Tobler') =>
  ConferenceNote.fromPartial({ noteId: 'n', text, rowVersion, byName });

/** A note on the server and a form that is open on it. */
function open(first?: ConferenceNote) {
  const now = signal<ConferenceNote | undefined>(first);
  const server = { now: first };
  TestBed.configureTestingModule({ providers: [Leave] });
  const leave = TestBed.inject(Leave);
  const note = TestBed.runInInjectionContext(
    () =>
      new TypedNote(now, () => {
        now.set(server.now);
        return Promise.resolve();
      }),
  );
  note.start();
  const send = (text: string, version: bigint) => {
    if (version !== (server.now?.rowVersion ?? 0n)) return Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale'));
    server.now = stored(text, version + 1n, 'Lukas Meier');
    return Promise.resolve(version + 1n);
  };
  return { note, leave, now, server, send };
}

describe('TypedNote', () => {
  it('saves over the version it was opened with, and holds the page until then (UJ-04.S95)', async () => {
    const f = open(stored('Alt', 3n));
    expect(f.leave.dirty()).toBe(false);
    f.note.text.set('Neu');
    expect(f.leave.dirty()).toBe(true);
    expect(await f.note.save(f.send)).toBe(true);
    expect(f.server.now?.text).toBe('Neu');
  });

  it('shows what somebody else saved, and saves nothing until both texts are taken (UJ-04.S95)', async () => {
    const f = open();
    f.note.text.set('Mein Satz');
    f.server.now = stored('Der andere Satz', 7n);
    // The page has not heard of it: the server refuses, and the other text comes.
    expect(await f.note.save(f.send)).toBe(false);
    expect(f.note.problem()).toBe('');
    expect(f.note.meanwhile()).toEqual({ text: 'Der andere Satz', by: 'Karin Tobler' });
    expect(await f.note.save(f.send)).toBe(false);
    expect(f.server.now.text).toBe('Der andere Satz');
    f.note.takeBoth();
    expect(f.note.meanwhile()).toBeUndefined();
    expect(f.leave.dirty()).toBe(true);
    expect(await f.note.save(f.send)).toBe(true);
    expect(f.server.now.text).toBe('Der andere Satz\n\nMein Satz');
  });

  it('goes on as a new entry when the text was shared or removed meanwhile (UJ-04.S96)', async () => {
    const f = open(stored('Alt', 3n));
    f.note.text.set('Alt und mehr');
    f.server.now = undefined;
    f.now.set(undefined);
    expect(f.note.meanwhile()).toEqual({ text: '', by: '' });
    f.note.takeBoth();
    expect(await f.note.save(f.send)).toBe(true);
    expect(f.server.now).toMatchObject({ text: 'Alt und mehr', rowVersion: 1n });
  });

  it('keeps the text when the save does not come through (UJ-04.S95)', async () => {
    const f = open();
    f.note.text.set('Mein Satz');
    expect(await f.note.save(() => Promise.reject(new GrpcError(GrpcStatus.UNAVAILABLE, 'gone')))).toBe(false);
    expect(f.note.problem()).toBe('rounds.notes.failed');
    expect(f.note.text()).toBe('Mein Satz');
    expect(f.leave.dirty()).toBe(true);
  });
});
