import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { of } from 'rxjs';
import { AnswerSurveyRequest, GetSurveyFormResponse, SurveyKind } from '../../../../gen/schulkern/epochs/v1/surveys';
import { I18n } from '../../../core/i18n/i18n';
import { SurveyAnswerPage } from './answer.page';
import { SurveysApi } from './surveys.api';
import { surveyDictionary } from './surveys.i18n';

const LUKAS = { coachUserId: 'lukas', coachName: 'Lukas Meier' };
const PETRA = { coachUserId: 'petra', coachName: 'Petra Lang' };

/** The form of the coaching survey, as Sandra opens it for Mael. */
async function open(answer: (request: AnswerSurveyRequest) => Promise<void>) {
  const server = { coach: LUKAS, answered: false };
  const sent: AnswerSurveyRequest[] = [];
  const api = {
    changes: signal(0),
    form: () =>
      Promise.resolve(
        GetSurveyFormResponse.fromPartial({
          ...server.coach,
          survey: { kind: SurveyKind.SURVEY_KIND_COACH, epochNumber: 2, studentName: 'Mael' },
          questions: { statements: [{ de: 'Mein Coach hört mir zu.' }, { de: 'Mein Coach hilft mir.' }] },
          smallGroup: 1,
        }),
      ),
    answer: (request: AnswerSurveyRequest) => {
      sent.push(request);
      return answer(request);
    },
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: SurveysApi, useValue: api },
      { provide: ActivatedRoute, useValue: { paramMap: of(convertToParamMap({ survey: 's1', student: 'mael' })) } },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('survey', surveyDictionary);
  const fixture = TestBed.createComponent(SurveyAnswerPage);
  const el: HTMLElement = fixture.nativeElement;
  const settle = async () => {
    for (let round = 0; round < 4; round++) {
      fixture.detectChanges();
      await fixture.whenStable();
    }
  };
  await settle();
  const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="${id}"]`);
  const text = (id: string) => at(id)?.textContent?.trim();
  const statements = () => [...el.querySelectorAll('[data-e2e="survey.statement"]')];
  const click = async (id: string) => {
    at(id)!.click();
    await settle();
  };
  const rate = async (rating: number) => {
    for (const s of statements()) s.querySelectorAll('button')[rating - 1]!.click();
    await settle();
  };
  const rated = () => el.querySelectorAll('[data-e2e="survey.statement"] [aria-pressed="true"]').length;
  return { server, sent, el, text, at, click, rate, rated };
}

describe('the form of a survey', () => {
  it('speaks of the coach of the child, and always says that somebody may guess', async () => {
    const page = await open(() => Promise.resolve());
    expect(page.text('survey.coach')).toBe('Coach von Mael: Lukas Meier');
    expect(page.text('survey.coach.small')).toContain('Nur Mael wird zu diesem Coach befragt');
    expect(page.el.textContent).toContain('Die Schule speichert nicht, wer was geschrieben hat.');
    expect(page.el.textContent).toContain('Antwortet nur eine Person, erkennt man, von wem es ist.');
    expect(page.el.textContent).not.toMatch(/dein(em)? Coach|\bnie\b/i);
  });

  it('asks before ratings about one coach go to another', async () => {
    const page = await open((r) =>
      r.coachUserId === 'lukas'
        ? Promise.reject(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'coach'))
        : Promise.resolve(),
    );
    await page.rate(5);
    page.server.coach = PETRA;
    await page.click('survey.send');
    expect(page.text('survey.coach')).toBe('Coach von Mael: Petra Lang');
    expect(page.text('survey.moved')).toContain('Lukas Meier');
    // Until she has decided nothing can be sent.
    expect(page.at('survey.send')).toBeNull();
    page.at('survey.form')!.dispatchEvent(new Event('submit', { cancelable: true }));
    expect(page.sent.length).toBe(1);

    await page.click('survey.moved.keep');
    expect(page.rated()).toBe(2);
    await page.click('survey.send');
    expect(page.sent.map((r) => r.coachUserId)).toEqual(['lukas', 'petra']);
    expect(page.at('survey.sent')).not.toBeNull();
  });

  it('starts anew for the new coach when the ratings were not meant for her', async () => {
    const page = await open(() => Promise.reject(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'coach')));
    await page.rate(1);
    page.server.coach = PETRA;
    await page.click('survey.send');
    await page.click('survey.moved.clear');
    expect(page.rated()).toBe(0);
    expect(page.at('survey.moved')).toBeNull();
    expect(page.at('survey.send')).not.toBeNull();
    // Back to the first coach: nothing is rated about anybody else, so nothing is asked.
    await page.rate(4);
    expect(page.at('survey.moved')).toBeNull();
  });

  it('asks about every send without an answer before it says that somebody else has answered', async () => {
    // Three sends with other ratings each; only the second arrived, and the server said so to none of them.
    let lost = true;
    let stored = '';
    const page = await open((r) => {
      if (lost) return Promise.reject(new Error('offline'));
      return r.idempotencyKey === stored
        ? Promise.resolve()
        : Promise.reject(new GrpcError(GrpcStatus.ALREADY_EXISTS, 'answered'));
    });
    for (const rating of [1, 2, 3]) {
      await page.rate(rating);
      await page.click('survey.send');
    }
    stored = page.sent[1]!.idempotencyKey;
    lost = false;
    await page.rate(4);
    await page.click('survey.send');
    expect(page.text('survey.sent.text')).toContain('Gespeichert sind Antworten, die du vorher gesendet hast');
  });
});
