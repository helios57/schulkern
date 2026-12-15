import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { Observable, of, throwError } from 'rxjs';
import { RosterApi } from './roster.api';

/** The commit of a roster (UJ-17.S13): ABORTED, a conflict nothing was written for, is sent once more. */
describe('RosterApi.apply', () => {
  const run = { id: 'run-1' };

  function api(answers: (() => Observable<unknown>)[]): { api: RosterApi; sent: unknown[] } {
    const sent: unknown[] = [];
    const transport = {
      request: (_service: unknown, _method: unknown, request: unknown) => {
        sent.push(request);
        return answers.shift()!();
      },
    };
    TestBed.configureTestingModule({
      providers: [RosterApi, { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => transport } }],
    });
    return { api: TestBed.inject(RosterApi), sent };
  }

  it('sends the same run once more after ABORTED and answers its report', async () => {
    const { api: roster, sent } = api([
      () => throwError(() => new GrpcError(GrpcStatus.ABORTED, 'conflict')),
      () => of({ run }),
    ]);
    await expect(roster.apply('run-1')).resolves.toEqual(run);
    expect(sent).toEqual([{ runId: 'run-1' }, { runId: 'run-1' }]);
  });

  it('gives up after a second ABORTED and does not retry other refusals', async () => {
    const aborted = () => throwError(() => new GrpcError(GrpcStatus.ABORTED, 'conflict'));
    const twice = api([aborted, aborted]);
    await expect(twice.api.apply('run-1')).rejects.toBeInstanceOf(GrpcError);
    expect(twice.sent).toHaveLength(2);
    TestBed.resetTestingModule();
    const other = api([() => throwError(() => new GrpcError(GrpcStatus.NOT_FOUND, 'no such run'))]);
    await expect(other.api.apply('run-1')).rejects.toBeInstanceOf(GrpcError);
    expect(other.sent).toHaveLength(1);
  });
});

/** A run made through the API opens by its ID (UJ-13.S16). */
describe('RosterApi.get', () => {
  it('asks for the stored run with its ID and answers it', async () => {
    const sent: unknown[] = [];
    const transport = {
      request: (_service: unknown, _method: unknown, request: unknown) => {
        sent.push(request);
        return of({ run: { id: 'run-7', createdViaApiKey: 'Claude Datenübernahme' } });
      },
    };
    TestBed.configureTestingModule({
      providers: [RosterApi, { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => transport } }],
    });
    await expect(TestBed.inject(RosterApi).get('run-7')).resolves.toEqual({
      id: 'run-7',
      createdViaApiKey: 'Claude Datenübernahme',
    });
    expect(sent).toEqual([{ runId: 'run-7' }]);
  });
});
