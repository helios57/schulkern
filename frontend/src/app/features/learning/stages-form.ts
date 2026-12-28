import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import {
  YearReportStage,
  YearReportTemplate,
  YearReportTimelineStage,
} from '../../../gen/schulkern/learning/v1/year_report_template';
import { I18n } from '../../core/i18n/i18n';
import { checked, numericDate, parseDate, value } from '../../core/people/labels';
import { LastChoice } from '../../core/rpc/last-choice';
import { DateDots } from '../../ui/date-input';
import { Icon } from '../../ui/icon';
import { SavedChoice } from '../../ui/saved-choice';
import type { Held } from './held';
import { stageName } from './labels';
import { LearningApi, refusalOf } from './learning.api';
import { datedText, parseDated } from './reports-date';

/**
 * The stages of a template (board YearReportTemplate, *Fahrplan*; slice 6B.7; REQ-CUST-ACAD-073; UJ-02.S90): from when the reports are open, the four
 * stages with a name and a last day, and how long before it a reminder goes out. A field is saved when it is left; what cannot be saved
 * stays in its field with the reason beside it.
 */
@Component({
  selector: 'sk-yr-stages',
  imports: [DateDots, Icon, SavedChoice],
  template: `
    @let t = template();
    <div class="sk-field">
      <label class="sk-label" for="yt-open">{{ i18n.t('learning.opensDay') }}</label>
      <input
        class="sk-input sk-num sk-yr-number"
        id="yt-open"
        type="text"
        inputmode="numeric"
        autocomplete="off"
        skDate
        [value]="typed()['open'] ?? date(t.opensOn)"
        [attr.aria-invalid]="problem('open') ? 'true' : null"
        aria-describedby="yt-open-h"
        (input)="type('open', value($event))"
        (change)="save('open')"
        data-e2e="yr.timeline.open"
      />
      <span id="yt-open-h">
        @if (problem('open'); as e) {
          <span class="sk-error" role="alert" data-e2e="yr.timeline.open.error"><sk-icon name="alert" />{{ e }}</span>
        } @else {
          <span class="sk-help">{{ i18n.t('learning.opensDay.help') }}</span>
        }
      </span>
    </div>
    @for (s of t.stages; track s.stage) {
      <fieldset class="sk-yr-set sk-yr-stage" [attr.data-stage]="s.stage" data-e2e="yr.timeline.stage">
        <legend class="sk-label">{{ i18n.t('learning.stage.title', { n: s.stage }) }}</legend>
        <div class="sk-yr-stageline">
          <input
            class="sk-input sk-grow sk-min0"
            type="text"
            autocomplete="off"
            maxlength="40"
            [attr.aria-label]="i18n.t('learning.stage.name', { n: s.stage })"
            [value]="typed()['name' + s.stage] ?? nameOf(s)"
            (input)="type('name' + s.stage, value($event))"
            (change)="save('name' + s.stage)"
            data-e2e="yr.timeline.name"
          />
          @if (s.used) {
            <input
              class="sk-input sk-num sk-yr-number"
              type="text"
              inputmode="numeric"
              autocomplete="off"
              skDate
              [attr.aria-label]="i18n.t('learning.stage.until', { name: nameOf(s) })"
              [value]="typed()['due' + s.stage] ?? date(s.dueOn)"
              [attr.aria-invalid]="problem('due' + s.stage) ? 'true' : null"
              [attr.aria-describedby]="problem('due' + s.stage) ? 'yt-due-' + s.stage : null"
              (input)="type('due' + s.stage, value($event))"
              (change)="save('due' + s.stage)"
              data-e2e="yr.timeline.due"
            />
          }
        </div>
        @if (problem('due' + s.stage) || problem('name' + s.stage); as e) {
          <span class="sk-error" role="alert" [id]="'yt-due-' + s.stage" data-e2e="yr.timeline.due.error"
            ><sk-icon name="alert" />{{ e }}</span
          >
        }
        @if (s.stage === feedback || s.stage === reading) {
          <label class="sk-check">
            <input
              type="checkbox"
              [skSaved]="s.used"
              #used="skSaved"
              (change)="used.until(use($event, s))"
              data-e2e="yr.timeline.used"
            /><span>{{ i18n.t('learning.stage.used') }}</span>
          </label>
        }
      </fieldset>
    }
    <div class="sk-field">
      <label class="sk-label" for="yt-dated">{{ i18n.t('learning.dated') }}</label>
      <input
        class="sk-input sk-yr-dated"
        id="yt-dated"
        type="text"
        autocomplete="off"
        [value]="typed()['dated'] ?? dated(t)"
        [attr.aria-invalid]="problem('dated') ? 'true' : null"
        aria-describedby="yt-dated-h"
        (input)="type('dated', value($event))"
        (change)="save('dated')"
        data-e2e="yr.timeline.dated"
      />
      <span id="yt-dated-h">
        @if (problem('dated'); as e) {
          <span class="sk-error" role="alert" data-e2e="yr.timeline.dated.error"><sk-icon name="alert" />{{ e }}</span>
        } @else {
          <span class="sk-help">{{ i18n.t('learning.dated.help') }}</span>
        }
      </span>
    </div>
    <div class="sk-field">
      <label class="sk-label" for="yt-rem">{{ i18n.t('learning.remindDays') }}</label>
      <input
        class="sk-input sk-num sk-yr-number"
        id="yt-rem"
        type="text"
        inputmode="numeric"
        autocomplete="off"
        [value]="typed()['days'] ?? t.remindDays"
        [attr.aria-invalid]="problem('days') ? 'true' : null"
        aria-describedby="yt-rem-h"
        (input)="type('days', value($event))"
        (change)="save('days')"
        data-e2e="yr.timeline.days"
      />
      <span id="yt-rem-h">
        @if (problem('days'); as e) {
          <span class="sk-error" role="alert"><sk-icon name="alert" />{{ e }}</span>
        } @else {
          <span class="sk-help">{{ i18n.t('learning.remindDays.help') }}</span>
        }
      </span>
    </div>
    <p class="sk-xs sk-muted sk-m0" role="status" data-e2e="yr.timeline.stages.status">
      {{ saved() ? i18n.t('learning.draft.saved') : '' }}
    </p>
  `,
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StagesForm {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  protected readonly value = value;
  protected readonly date = numericDate;
  protected readonly feedback = YearReportStage.YEAR_REPORT_STAGE_FEEDBACK;
  protected readonly reading = YearReportStage.YEAR_REPORT_STAGE_READING;

  readonly held = input.required<Held<YearReportTemplate>>();
  readonly template = input.required<YearReportTemplate>();

  /** What is typed and not saved, by field: open, name<n>, due<n>, dated, days. */
  protected readonly typed = signal<Readonly<Record<string, string>>>({});
  private readonly problems = signal<Readonly<Record<string, string>>>({});
  protected readonly saved = signal(false);
  private readonly names = computed(() => this.template().stages.map((s) => this.nameOf(s)));

  protected nameOf(s: YearReportTimelineStage): string {
    return stageName(this.i18n, s.stage, s.name);
  }

  protected dated(t: YearReportTemplate): string {
    return datedText(this.i18n.locale(), t.dated);
  }

  protected problem(field: string): string {
    return this.problems()[field] ?? '';
  }

  protected type(field: string, text: string): void {
    this.typed.update((all) => ({ ...all, [field]: text }));
    this.fail(field, '');
  }

  private fail(field: string, text: string): void {
    this.problems.update((all) => ({ ...all, [field]: text }));
  }

  /** The timeline with one field as it is typed; what is typed elsewhere waits for its own turn. */
  private changed(t: YearReportTemplate, field: string, text: string): YearReportTemplate | string {
    const next = { ...t, stages: t.stages.map((s) => ({ ...s })) };
    const day = parseDate(text);
    if (field === 'days') {
      if (!/^\d{1,2}$/.test(text) || Number(text) > 30) return this.i18n.t('learning.remindDays.bad');
      return { ...next, remindDays: Number(text) };
    }
    if (field === 'dated') {
      const dated = parseDated(this.i18n.locale(), text);
      return text && !dated ? this.i18n.t('learning.dated.bad') : { ...next, dated };
    }
    if (field.startsWith('name')) {
      const s = next.stages.find((x) => `name${x.stage}` === field)!;
      // The name every reader sees in her own language stays none of the school's.
      s.name = text === stageName(this.i18n, s.stage) ? '' : text;
      return next;
    }
    if (!day && (text || field === 'open')) return this.i18n.t('learning.visibleFrom.bad');
    if (field === 'open') return { ...next, opensOn: day };
    next.stages.find((x) => `due${x.stage}` === field)!.dueOn = day;
    return next;
  }

  protected async save(field: string): Promise<void> {
    const text = this.typed()[field]?.trim();
    if (text === undefined) return;
    const checkedNow = this.changed(this.template(), field, text);
    if (typeof checkedNow === 'string') {
      this.fail(field, checkedNow);
      return;
    }
    const done = await this.store(field, (t) => this.changed(t, field, text) as YearReportTemplate);
    // What she typed meanwhile stays.
    if (done && this.typed()[field]?.trim() === text) {
      this.typed.update((all) => Object.fromEntries(Object.entries(all).filter(([k]) => k !== field)));
    }
  }

  protected async use(event: Event, s: YearReportTimelineStage): Promise<void> {
    const used = checked(event);
    const done = await this.store(`due${s.stage}`, (t) => ({
      ...t,
      stages: t.stages.map((x) => (x.stage === s.stage ? { ...x, used } : x)),
    }));
    // The day goes with the stage, also one that was typed and never saved.
    if (done && !used) {
      this.typed.update((all) => Object.fromEntries(Object.entries(all).filter(([k]) => k !== `due${s.stage}`)));
    }
  }

  private async store(field: string, change: (t: YearReportTemplate) => YearReportTemplate): Promise<boolean> {
    this.saved.set(false);
    this.fail(field, '');
    const send = () =>
      this.held().act((t) => {
        const { opensOn, stages, remindDays, dated } = change(t);
        return this.api.saveTimeline({
          templateId: t.templateId,
          rowVersion: t.rowVersion,
          opensOn,
          stages,
          remindDays,
          dated,
        });
      });
    const done = await this.choices.save(field, send, (error) => {
      const order = /^order:(\d):(\d)$/.exec(refusalOf(error).message);
      const name = this.names()[Number(order?.[1]) - 1] ?? '';
      const before = this.names()[Number(order?.[2]) - 1];
      this.fail(
        field,
        !order
          ? this.i18n.t('learning.failed.save')
          : before
            ? this.i18n.t('learning.stage.order', { name, before })
            : this.i18n.t('learning.stage.orderOpen', { name }),
      );
    });
    if (done) this.saved.set(true);
    return done;
  }

  private readonly choices = new LastChoice();
}
