import { Injectable } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import {
  MissingCase,
  MissingCaseServiceDefinition,
  MissingOutcome,
  SafetySettings,
} from '../../../gen/schulkern/safety/v1/missing';
import {
  MarkRollCallRequest,
  RollCallServiceDefinition,
  RollCallState,
} from '../../../gen/schulkern/safety/v1/roll_call';
import { Commands } from '../../core/rpc/attempt';
import { LiveApi } from '../../core/rpc/live-api';

/** The live event of a case; it names nobody. */
export const MISSING_EVENT = 'schulkern.safety.v1.MissingCaseChanged';

/** A child who is missing after an alarm (MissingCaseService, slice 7B.5; boards MissingCase, SettingsDaily). */
@Injectable()
export class MissingApi extends LiveApi {
  private readonly service = MissingCaseServiceDefinition;
  private readonly commands = new Commands();

  constructor() {
    super(MISSING_EVENT);
  }

  async open(): Promise<MissingCase[]> {
    return (await firstValueFrom(this.transport.request(this.service, this.service.methods.listOpenCases, {}))).cases;
  }

  async get(caseId: string): Promise<MissingCase> {
    const request = this.transport.request(this.service, this.service.methods.getMissingCase, { caseId });
    return (await firstValueFrom(request)).case!;
  }

  async tellParents(caseId: string): Promise<void> {
    await this.commands.send('tell', { caseId }, (r) =>
      this.transport.request(this.service, this.service.methods.tellParents, r),
    );
  }

  async police(caseId: string, informed: boolean): Promise<void> {
    await this.commands.send('police', { caseId, informed }, (r) =>
      this.transport.request(this.service, this.service.methods.setPoliceInformed, r),
    );
  }

  async answer(caseId: string, withMe: boolean): Promise<void> {
    await this.commands.send('answer', { caseId, withMe }, (r) =>
      this.transport.request(this.service, this.service.methods.answerMissingCase, r),
    );
  }

  async take(caseId: string): Promise<void> {
    await this.commands.send('take', { caseId }, (r) =>
      this.transport.request(this.service, this.service.methods.takeMissingCase, r),
    );
  }

  async call(caseId: string, name: string, reached: boolean, note: string): Promise<void> {
    await this.commands.send('call', { caseId, name, reached, note }, (r) =>
      this.transport.request(this.service, this.service.methods.addMissingCall, r),
    );
  }

  /** Which of two who contradict each other at the check-in holds. */
  async decide(c: MissingCase, here: boolean): Promise<void> {
    const state = here ? RollCallState.ROLL_CALL_STATE_HERE : RollCallState.ROLL_CALL_STATE_MISSING;
    // It answers what the page shows, so it is later than that.
    const replaces = c.said.map((x) => x.id);
    const mark = { id: crypto.randomUUID(), studentId: c.studentId, state, replaces, decides: true };
    const request = MarkRollCallRequest.fromPartial({ day: c.day, part: c.decidePart, marks: [mark] });
    const marks = RollCallServiceDefinition;
    const { notTaken } = await firstValueFrom(this.transport.request(marks, marks.methods.markRollCall, request));
    if (notTaken.length > 0) throw new Error(notTaken[0]!.reason);
  }

  /** She is found, or excused: somebody has told the school on the phone. */
  async close(caseId: string, outcome = MissingOutcome.MISSING_OUTCOME_FOUND, note = ''): Promise<void> {
    await this.commands.send('close', { caseId, outcome, note }, (r) =>
      this.transport.request(this.service, this.service.methods.closeMissingCase, r),
    );
  }

  async settings(): Promise<SafetySettings> {
    return (await firstValueFrom(this.transport.request(this.service, this.service.methods.getSafetySettings, {})))
      .settings!;
  }

  async saveSettings(idempotencyKey: string, settings: SafetySettings): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveSafetySettings, { idempotencyKey, settings }),
    );
  }
}
