import { Injectable } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import { MissingCase, MissingCaseServiceDefinition, SafetySettings } from '../../../gen/schulkern/safety/v1/missing';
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

  async close(caseId: string): Promise<void> {
    await this.commands.send('close', { caseId }, (r) =>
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
