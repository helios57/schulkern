import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { NEVER, Observable, asapScheduler, defer, observeOn, of, throwError } from 'rxjs';
import { SaveSchoolSettingsRequest, SchoolSettings } from '../../../gen/schulkern/core/v1/settings';
import { EventStream } from '../rpc/events';
import { SettingsApi } from './settings.api';

// Issue 359, UJ-17.E100: a save goes to a server that knows a newer version (as the real one: ABORTED for an old one).
describe('a save of the settings on a server that moved on', () => {
  const room = (id: string, siteId: string) => ({ id, name: id, siteId });
  const sites = [
    { id: 'a', name: 'Lernwil' },
    { id: 'b', name: 'Spielhausen' },
  ];
  const opened = SchoolSettings.fromPartial({ version: 4n, sites, rooms: [room('r1', 'a'), room('r2', 'a')] });

  /** `classes` are the sites the classes are at now: the server refuses a move from another one (issue 364). */
  function server(now: SchoolSettings, classes: Record<string, string>) {
    const sent: SaveSchoolSettingsRequest[] = [];
    const stale = () => throwError(() => new GrpcError(GrpcStatus.ABORTED, 'stale'));
    const answers: Record<string, (request: unknown) => Observable<unknown>> = {
      GetSchoolSettings: () => of({ settings: now }),
      SaveSchoolSettings: (request) => {
        const save = request as SaveSchoolSettingsRequest;
        if (save.expectedVersion !== now.version) return stale();
        const moves = save.section?.$case === 'sites' ? save.section.sites.classes : [];
        if (moves.some((m) => m.fromSiteId !== classes[m.id])) return stale();
        sent.push(save);
        return of({ settings: now });
      },
    };
    const transport = {
      request: (_: unknown, method: { name: string }, request: unknown) => defer(() => answers[method.name]!(request)),
    };
    TestBed.configureTestingModule({
      providers: [
        SettingsApi,
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => transport } },
        { provide: EventStream, useValue: { of: () => NEVER, snapshots: NEVER } },
      ],
    });
    return { api: TestBed.inject(SettingsApi), sent };
  }

  type Move = { id: string; siteId: string; fromSiteId: string };
  const request = (classes: Move[], rooms: Move[] = []) => ({
    idempotencyKey: 'k',
    section: {
      $case: 'sites' as const,
      sites: { sites: sites.map((s) => ({ ...s, inUse: false })), classes, rooms, travel: [] },
    },
  });

  it('sends the sites once more when only a room was added, without the move of a room that is gone', async () => {
    const now = SchoolSettings.fromPartial({ version: 5n, sites, rooms: [room('r2', 'a'), room('r3', 'a')] });
    const s = server(now, { k1: 'a' });
    const moves = [
      { id: 'r1', siteId: 'b', fromSiteId: 'a' },
      { id: 'r2', siteId: 'b', fromSiteId: 'a' },
    ];
    await s.api.save(request([{ id: 'k1', siteId: 'b', fromSiteId: 'a' }], moves), opened);
    expect(s.sent).toHaveLength(1);
    expect(s.sent[0]!.section).toMatchObject({
      sites: { rooms: [{ id: 'r2', siteId: 'b' }], classes: [{ id: 'k1', siteId: 'b' }] },
    });
  });

  it('never overwrites the move of the same class by somebody else, with or without a new version', async () => {
    for (const version of [4n, 5n]) {
      TestBed.resetTestingModule();
      const s = server(SchoolSettings.fromPartial({ ...opened, version }), { k1: 'b', k2: 'a' });
      const save = s.api.save(request([{ id: 'k1', siteId: 'a', fromSiteId: 'c' }]), opened);
      await expect(save).rejects.toMatchObject({ code: GrpcStatus.ABORTED });
      expect(s.sent).toHaveLength(0);
      // A class somebody else moved that this admin leaves alone is no reason to refuse.
      await s.api.save(request([{ id: 'k2', siteId: 'b', fromSiteId: 'a' }]), opened);
      expect(s.sent).toHaveLength(1);
    }
  });
});

// Two quick choices of a colour: the second one goes out on the version the first one left, and is not refused as stale.
describe('the colour of a subject', () => {
  it('keeps the last of two quick choices, also after one that was lost', async () => {
    let now = SchoolSettings.fromPartial({ version: 4n, subjects: [{ id: 'm', name: 'Mathematik', colour: 0 }] });
    const answers: Record<string, (request: { colour: number; expectedVersion: bigint }) => Observable<unknown>> = {
      GetSchoolSettings: () => of({ settings: now }),
      SetSubjectColour: ({ colour, expectedVersion }) => {
        if (colour === 1) return throwError(() => new Error('lost'));
        if (expectedVersion !== now.version) return throwError(() => new GrpcError(GrpcStatus.ABORTED, 'stale'));
        now = SchoolSettings.fromPartial({ ...now, version: now.version + 1n, subjects: [{ id: 'm', colour }] });
        return of({ settings: now }).pipe(observeOn(asapScheduler));
      },
    };
    const transport = {
      request: (_: unknown, method: { name: string }, request: { colour: number; expectedVersion: bigint }) =>
        defer(() => answers[method.name]!(request)),
    };
    TestBed.configureTestingModule({
      providers: [
        SettingsApi,
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => transport } },
        { provide: EventStream, useValue: { of: () => NEVER, snapshots: NEVER } },
      ],
    });
    const api = TestBed.inject(SettingsApi);
    await api.load();
    await Promise.all([3, 5, 3].map((colour) => api.setSubjectColour('m', colour)));
    expect([now.version, now.subjects[0]!.colour]).toEqual([7n, 3]);
    const first = api.setSubjectColour('m', 1);
    const second = api.setSubjectColour('m', 2);
    await expect(first).rejects.toThrow('lost');
    await second;
    expect(now.subjects[0]!.colour).toBe(2);
  });
});
