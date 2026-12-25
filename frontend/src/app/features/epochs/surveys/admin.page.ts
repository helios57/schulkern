import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { PeopleSearch } from '../../../core/lists/people-search';
import { ListSearch } from '../../../core/lists/search';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import {
  ListSurveysResponse,
  Survey,
  SurveyKind,
  SurveyMissing,
  SurveyState,
} from '../../../../gen/schulkern/epochs/v1/surveys';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { numericDate, parseDate, value } from '../../../core/people/labels';
import { SessionStore } from '../../../core/rpc/session.store';
import { SaveNote } from '../../../core/settings/save-note';
import { BackLink } from '../../../core/back-link';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { DateDots } from '../../../ui/date-input';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { SurveySettingsCard } from './settings-card';
import { KIND_KEY, STATE_KEY } from './surveys';
import { SurveysApi } from './surveys.api';

/** The days a form holds as they are typed. */
interface Days {
  readonly opens: string;
  readonly closes: string;
}

/** What was done or refused, and where it stands: at the new survey or at the survey with the ID. */
interface Note {
  readonly at: string;
  readonly ok: string;
  readonly bad: string;
  readonly jump?: boolean;
  readonly stale?: boolean;
}

const NEW = 'new';
const NOTHING: Note = { at: '', ok: '', bad: '' };
const order = (d: LocalDate) => d.year * 10_000 + d.month * 100 + d.day;

/** The refusals of the server and what the page says. */
const REFUSED: Readonly<Record<string, I18nKey>> = {
  closed: 'survey.e.closed',
  survey: 'survey.admin.exists',
  opens_on: 'survey.e.opens',
  closes_on: 'survey.e.closes',
  reminded_today: 'survey.admin.remind.today',
  nobody: 'survey.admin.remind.nobody',
  not_open: 'survey.e.closed',
  opened: 'survey.admin.days.opened',
};

/**
 * *Befragungen* of the school admin (board SurveyAdmin; UJ-19.S14, S41, E41): opens or plans the survey of an epoch, shows how many have
 * answered (never who), reminds those who have not, moves the days until it closes, and keeps the questions and settings.
 */
@Component({
  selector: 'sk-survey-admin-page',
  imports: [
    BackLink,
    Button,
    Chip,
    DateDots,
    Field,
    Icon,
    Input,
    PeopleSearch,
    RouterLink,
    SaveNote,
    SurveySettingsCard,
  ],
  templateUrl: './admin.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SurveyAdminPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SurveysApi);
  private readonly session = inject(SessionStore);
  protected readonly value = value;
  protected readonly date = numericDate;
  protected readonly states = SurveyState;
  protected readonly kinds: readonly SurveyKind[] = [SurveyKind.SURVEY_KIND_OFFERING, SurveyKind.SURVEY_KIND_COACH];
  protected readonly kindKey = KIND_KEY;
  protected readonly stateKey = STATE_KEY;

  protected readonly data = signal<ListSurveysResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly surveys = computed(() => this.data()?.surveys ?? []);
  protected readonly epochs = computed(() => this.data()?.epochs ?? []);

  /** The new survey: its kind, its epoch and what was typed over the proposal. */
  protected readonly kind = signal(SurveyKind.SURVEY_KIND_OFFERING);
  private readonly pickedEpoch = signal('');
  private readonly typed = signal<Partial<Days>>({});
  /** The epoch of the form: the picked one, else the running one, else the first. */
  protected readonly epochId = computed(() => {
    const list = this.epochs();
    const today = this.session.me()?.today;
    const running = list.find((e) => {
      const d = e.epoch?.dates;
      return d?.firstDay && d.lastDay && today && order(d.firstDay) <= order(today) && order(today) <= order(d.lastDay);
    });
    const picked = list.find((e) => e.epoch?.id === this.pickedEpoch());
    return (picked ?? running ?? list[0])?.epoch?.id ?? '';
  });
  protected readonly days = computed<Days>(() => {
    const e = this.epochs().find((x) => x.epoch?.id === this.epochId());
    return { opens: numericDate(e?.opensOn), closes: numericDate(e?.closesOn), ...this.typed() };
  });
  protected readonly exists = computed(() =>
    this.surveys().some((s) => s.kind === this.kind() && s.epochId === this.epochId()),
  );
  protected readonly opensToday = computed(() => {
    const d = parseDate(this.days().opens);
    const today = this.session.me()?.today;
    return !d || !today || order(d) <= order(today);
  });

  /** The survey whose days are being changed, as it was when the form was opened. */
  protected readonly editing = signal<Survey | undefined>(undefined);
  protected readonly edited = signal<Days>({ opens: '', closes: '' });

  /** The survey whose missing students are shown, and their names. */
  protected readonly missingOf = signal('');
  protected readonly missing = signal<readonly SurveyMissing[]>([]);
  protected readonly search = new ListSearch();
  protected readonly found = computed(() => this.search.find(this.missing(), (x) => [x.name, x.className]));
  protected readonly missingFailed = signal(false);

  protected readonly note = signal<Note>(NOTHING);
  protected readonly errors = signal<{ at: string; opens?: string; closes?: string }>({ at: '' });
  protected readonly busy = signal(false);

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  /** One load at a time, and one more after it: an older answer never takes the place of a newer one. */
  private readonly loads = new SingleFlight(() => this.fetchList());

  private load(): Promise<void> {
    return this.loads.run();
  }

  private async fetchList(): Promise<void> {
    try {
      this.data.set(await this.api.list());
      this.failed.set(false);
      if (this.missingOf()) await this.loadMissing();
    } catch (error) {
      console.warn('the surveys did not load', error);
      this.failed.set(true);
    }
  }

  /** *Wer fehlt noch?*: opens the names, or closes them again. */
  protected async showMissing(s: Survey): Promise<void> {
    this.missing.set([]);
    this.search.text.set('');
    this.missingFailed.set(false);
    this.missingOf.update((id) => (id === s.id ? '' : s.id));
    if (this.missingOf()) await this.loadMissing();
  }

  private async loadMissing(): Promise<void> {
    const id = this.missingOf();
    // Once the survey has closed nobody sees the names any more.
    if (!this.surveys().some((s) => s.id === id && this.namesShown(s))) {
      this.missingOf.set('');
      this.missing.set([]);
      return;
    }
    try {
      const students = await this.api.missing(id);
      if (this.missingOf() === id) this.missing.set(students);
      this.missingFailed.set(false);
    } catch (error) {
      console.warn('the names did not load', error instanceof GrpcError ? error.message : 'offline');
      this.missingFailed.set(true);
    }
  }

  protected namesShown(s: Survey): boolean {
    return s.showsMissing && s.state === SurveyState.SURVEY_STATE_OPEN && s.answered < s.asked;
  }

  protected name(s: Survey): string {
    return this.i18n.t('survey.name', { kind: this.i18n.t(KIND_KEY[s.kind]), n: s.epochNumber });
  }

  protected resultsLabel(s: Survey): string {
    return `${this.i18n.t('survey.admin.results')}: ${this.name(s)}`;
  }

  protected count(s: Survey): string {
    if (s.state === SurveyState.SURVEY_STATE_OPEN && !s.showsMissing)
      return s.answered === 1
        ? this.i18n.t('survey.admin.answered.open.one')
        : this.i18n.t('survey.admin.answered.open', { n: s.answered });
    return s.state === SurveyState.SURVEY_STATE_PLANNED
      ? this.i18n.t('survey.admin.asked', { m: s.asked })
      : this.i18n.t('survey.admin.answered', { n: s.answered, m: s.asked });
  }

  protected pickKind(kind: SurveyKind): void {
    this.kind.set(kind);
    this.clear();
  }

  protected pickEpoch(id: string): void {
    this.pickedEpoch.set(id);
    // Another epoch has another proposal.
    this.typed.set({});
    this.clear();
  }

  protected type(field: keyof Days, text: string): void {
    this.typed.update((d) => ({ ...d, [field]: text }));
  }

  protected edit(field: keyof Days, text: string): void {
    this.edited.update((d) => ({ ...d, [field]: text }));
  }

  private clear(): void {
    this.note.set(NOTHING);
    this.errors.set({ at: '' });
  }

  protected remindedToday(s: Survey): boolean {
    const today = this.session.me()?.today;
    return !!s.remindedOn && !!today && order(s.remindedOn) === order(today);
  }

  protected change(s: Survey): void {
    this.clear();
    this.edited.set({ opens: numericDate(s.opensOn), closes: numericDate(s.closesOn) });
    this.editing.set(s);
  }

  /** Reads the typed days; without two dates nothing is sent. */
  private read(at: string, days: Days): { opensOn: LocalDate; closesOn: LocalDate } | undefined {
    const [opensOn, closesOn] = [parseDate(days.opens), parseDate(days.closes)];
    const bad = this.i18n.t('survey.e.date');
    if (opensOn && closesOn) return { opensOn, closesOn };
    this.errors.set({ at, ...(opensOn ? {} : { opens: bad }), ...(closesOn ? {} : { closes: bad }) });
    this.note.set({ at, ok: '', bad: this.i18n.t('survey.e.entry'), jump: true });
    return undefined;
  }

  /** *Befragung öffnen* or *Befragung planen*. */
  protected async create(): Promise<void> {
    this.clear();
    const days = this.read(NEW, this.days());
    if (!days || this.busy()) return;
    await this.run(NEW, async () => {
      const s = await this.api.save({
        idempotencyKey: crypto.randomUUID(),
        surveyId: '',
        kind: this.kind(),
        epochId: this.epochId(),
        ...days,
        rowVersion: 0n,
      });
      this.typed.set({});
      return s.state === SurveyState.SURVEY_STATE_OPEN
        ? this.i18n.t('survey.admin.done.open')
        : this.i18n.t('survey.admin.done.plan', { date: numericDate(s.opensOn) });
    });
  }

  /** Saves the days of the survey in the form, against the version the form was opened with. */
  protected async save(): Promise<void> {
    const s = this.editing();
    this.clear();
    const days = s && this.read(s.id, this.edited());
    if (!s || !days || this.busy()) return;
    await this.run(s.id, async () => {
      const saved = await this.api.save({
        idempotencyKey: crypto.randomUUID(),
        surveyId: s.id,
        kind: s.kind,
        epochId: s.epochId,
        ...days,
        rowVersion: s.rowVersion,
      });
      this.editing.set(undefined);
      return this.i18n.t('survey.admin.done.days', {
        from: numericDate(saved.opensOn),
        to: numericDate(saved.closesOn),
      });
    });
  }

  /** *Neuen Stand laden* after somebody else moved the days. */
  protected async reload(): Promise<void> {
    const id = this.editing()?.id;
    await this.load();
    const s = this.surveys().find((x) => x.id === id);
    if (s && s.state !== SurveyState.SURVEY_STATE_CLOSED) this.change(s);
    else this.editing.set(undefined);
  }

  /** *Zurückziehen* of a survey that has not opened: nobody was told of it. */
  protected async withdraw(s: Survey): Promise<void> {
    this.clear();
    if (this.busy()) return;
    this.busy.set(true);
    try {
      await this.api.withdraw(crypto.randomUUID(), s.id, s.rowVersion);
      this.editing.set(undefined);
      await this.load();
      this.note.set({ at: NEW, ok: this.i18n.t('survey.admin.withdrawn'), bad: '' });
    } catch (error) {
      console.warn('the survey was not withdrawn', error);
      const message = error instanceof GrpcError ? error.message : '';
      await this.load();
      this.note.set({
        at: s.id,
        ok: '',
        bad: this.i18n.t(message === 'opened' ? 'survey.admin.withdraw.opened' : (REFUSED[message] ?? 'survey.e.save')),
      });
    } finally {
      this.busy.set(false);
    }
  }

  protected async remind(s: Survey): Promise<void> {
    this.clear();
    if (this.busy()) return;
    await this.run(s.id, async () => {
      const r = await this.api.remind(crypto.randomUUID(), s.id);
      return this.i18n.t('survey.admin.reminded', { date: numericDate(r.remindedOn) });
    });
  }

  private async run(at: string, what: () => Promise<string>): Promise<void> {
    this.busy.set(true);
    try {
      const ok = await what();
      await this.load();
      this.note.set({ at, ok, bad: '' });
    } catch (error) {
      console.warn('the survey was not changed', error);
      const message = error instanceof GrpcError ? error.message : '';
      const text = this.i18n.t(REFUSED[message] ?? 'survey.e.save');
      if (message === 'opens_on' || message === 'closes_on') {
        this.errors.set({ at, [message === 'opens_on' ? 'opens' : 'closes']: text });
        this.note.set({ at, ok: '', bad: this.i18n.t('survey.e.entry'), jump: true });
      } else if (error instanceof GrpcError && error.code === GrpcStatus.ABORTED) {
        this.note.set({ at, ok: '', bad: this.i18n.t('survey.e.stale'), stale: true });
      } else {
        this.note.set({ at, ok: '', bad: text });
      }
    } finally {
      this.busy.set(false);
    }
  }
}
