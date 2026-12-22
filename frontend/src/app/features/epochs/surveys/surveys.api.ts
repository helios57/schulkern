import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { ExportFile } from '../../../../gen/schulkern/epochs/v1/exports';
import {
  AnswerSurveyRequest,
  GetSurveyFormResponse,
  GetSurveyResultsResponse,
  GetSurveySettingsResponse,
  ListSurveysResponse,
  MySurvey,
  SaveSurveyRequest,
  SaveSurveySettingsResponse,
  Survey,
  SurveyFileFormat,
  SurveyResultsEntry,
  SurveyServiceDefinition,
  SurveySettings,
} from '../../../../gen/schulkern/epochs/v1/surveys';
import { EventStream } from '../../../core/rpc/events';

const EVENTS = ['schulkern.epochs.v1.SurveyChanged', 'schulkern.epochs.v1.SurveyAnswered'];

/**
 * The anonymous surveys (SurveyService, slice 2H.1). `changes` moves with a live event of a survey and with a reload the stream asks for:
 * the lists load again, a form that is open keeps what is typed.
 */
@Injectable()
export class SurveysApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = SurveyServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [...EVENTS.map((e) => events?.of(e).subscribe(bump)), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  list(): Promise<ListSurveysResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listSurveys, {}));
  }

  async save(request: SaveSurveyRequest): Promise<Survey> {
    const answer = await firstValueFrom(this.transport.request(this.service, this.service.methods.saveSurvey, request));
    return answer.survey!;
  }

  async remind(idempotencyKey: string, surveyId: string): Promise<Survey> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.sendSurveyReminder, { idempotencyKey, surveyId }),
    );
    return answer.survey!;
  }

  settings(): Promise<GetSurveySettingsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getSurveySettings, {}));
  }

  saveSettings(
    idempotencyKey: string,
    settings: SurveySettings,
    rowVersion: bigint,
  ): Promise<SaveSurveySettingsResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveSurveySettings, {
        idempotencyKey,
        settings,
        rowVersion,
      }),
    );
  }

  async mine(): Promise<MySurvey[]> {
    const answer = await firstValueFrom(this.transport.request(this.service, this.service.methods.listMySurveys, {}));
    return answer.surveys;
  }

  form(surveyId: string, studentId: string): Promise<GetSurveyFormResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getSurveyForm, { surveyId, studentId }),
    );
  }

  async answer(request: AnswerSurveyRequest): Promise<void> {
    await firstValueFrom(this.transport.request(this.service, this.service.methods.answerSurvey, request));
  }

  async resultsList(): Promise<SurveyResultsEntry[]> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.listSurveyResults, {}),
    );
    return answer.surveys;
  }

  results(surveyId: string): Promise<GetSurveyResultsResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getSurveyResults, {
        surveyId,
        offeringId: '',
        coachUserId: '',
      }),
    );
  }

  async file(surveyId: string, format: SurveyFileFormat): Promise<ExportFile> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.exportSurveyResults, { surveyId, format }),
    );
    return answer.file!;
  }
}
