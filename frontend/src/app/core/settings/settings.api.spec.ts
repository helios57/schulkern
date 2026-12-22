import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { NEVER, Observable, defer, of, throwError } from 'rxjs';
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

  function server(now: SchoolSettings, classes: Record<string, string>) {
    const sent: SaveSchoolSettingsRequest[] = [];
    const answers: Record<string, (request: unknown) => Observable<unknown>> = {
      GetSchoolSettings: () => of({ settings: now }),
      ListClasses: () => of({ classes: Object.entries(classes).map(([id, siteId]) => ({ id, siteId })) }),
      SaveSchoolSettings: (request) => {
        const save = request as SaveSchoolSettingsRequest;
        if (save.expectedVersion !== now.version) return throwError(() => new GrpcError(GrpcStatus.ABORTED, 'stale'));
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

  const request = (classes: { id: string; siteId: string }[], rooms: { id: string; siteId: string }[] = []) => ({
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
      { id: 'r1', siteId: 'b' },
      { id: 'r2', siteId: 'b' },
    ];
    await s.api.save(request([{ id: 'k1', siteId: 'b' }], moves), opened, { k1: 'a' });
    expect(s.sent).toHaveLength(1);
    expect(s.sent[0]!.section).toMatchObject({
      sites: { rooms: [{ id: 'r2', siteId: 'b' }], classes: [{ id: 'k1', siteId: 'b' }] },
    });
  });

  it('never overwrites the move of the same class by somebody else, with or without a new version', async () => {
    for (const version of [4n, 5n]) {
      TestBed.resetTestingModule();
      const s = server(SchoolSettings.fromPartial({ ...opened, version }), { k1: 'b', k2: 'a' });
      const save = s.api.save(request([{ id: 'k1', siteId: 'a' }]), opened, { k1: 'c', k2: 'a' });
      await expect(save).rejects.toMatchObject({ code: GrpcStatus.ABORTED });
      expect(s.sent).toHaveLength(0);
      // A class somebody else moved that this admin leaves alone is no reason to refuse.
      await s.api.save(request([{ id: 'k2', siteId: 'b' }]), opened, { k1: 'c', k2: 'a' });
      expect(s.sent).toHaveLength(1);
    }
  });
});
