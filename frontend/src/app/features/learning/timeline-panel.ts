import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  inject,
  input,
  signal,
} from '@angular/core';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { YearReportTemplate } from '../../../gen/schulkern/learning/v1/year_report_template';
import { I18n } from '../../core/i18n/i18n';
import { numericDate, parseDate, value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Icon } from '../../ui/icon';
import type { Held } from './held';
import { LearningApi, refusalOf } from './learning.api';
import { StagesForm } from './stages-form';

interface Asked {
  readonly reports: number;
  readonly families: number;
  readonly day: LocalDate | undefined;
}

/**
 * The tab *Fahrplan* of a template (board YearReportTemplate; slices 6B.3, 6B.7; REQ-CUST-ACAD-073, -075; UJ-02.S90, S93, S94): the stages, and the first day the families read the
 * finished reports. It is saved when the field is left; an unreadable day stays on the screen with its error. A day that has come, or none,
 * tells the families of the finished reports at once, and told is told: it asks first and says how many.
 */
@Component({
  selector: 'sk-yr-timeline',
  imports: [Button, DateDots, Icon, StagesForm],
  template: `
    <section class="sk-card sk-vstack sk-yr-narrow" aria-labelledby="yt-t-time">
      <h2 class="sk-h3 sk-m0" id="yt-t-time">{{ i18n.t('learning.timeline.year', { year: template().yearName }) }}</h2>
      <sk-yr-stages [held]="held()" [template]="template()" />
      <div class="sk-field">
        <label class="sk-label" for="yt-vis">{{ i18n.t('learning.visibleFrom') }}</label>
        <input
          class="sk-input sk-num sk-yr-number"
          id="yt-vis"
          type="text"
          inputmode="numeric"
          autocomplete="off"
          skDate
          [value]="shown()"
          [attr.aria-invalid]="error() === 'date' ? 'true' : null"
          aria-describedby="yt-vis-h"
          (input)="typed.set(value($event)); error.set('')"
          (change)="save()"
          data-e2e="yr.timeline.visible"
        />
        <span id="yt-vis-h">
          @if (error(); as e) {
            <span class="sk-error" role="alert" data-e2e="yr.timeline.error"
              ><sk-icon name="alert" />{{
                i18n.t(e === 'date' ? 'learning.visibleFrom.bad' : 'learning.failed.save')
              }}</span
            >
          } @else {
            <span class="sk-help">{{ i18n.t('learning.visibleFrom.help') }}</span>
          }
        </span>
      </div>
      <p class="sk-xs sk-muted sk-m0" role="status" data-e2e="yr.timeline.status">
        {{ saved() ? i18n.t('learning.draft.saved') : '' }}
      </p>
      @if (asking(); as w) {
        <div class="sk-sheet sk-vstack" role="dialog" aria-labelledby="yt-t-now" data-e2e="yr.timeline.ask">
          <h3 class="sk-h3 sk-m0" id="yt-t-now" tabindex="-1" data-e2e="yr.timeline.ask.title">
            {{ i18n.t('learning.visibleFrom.ask') }}
          </h3>
          <p class="sk-m0">{{ question(w) }}</p>
          <div class="sk-actions">
            <button skButton (click)="cancel()" data-e2e="yr.timeline.ask.cancel">
              {{ i18n.t('learning.cancel') }}
            </button>
            <button
              skButton
              variant="primary"
              [disabled]="busy()"
              (click)="store(w.day, true)"
              data-e2e="yr.timeline.ask.go"
            >
              {{ i18n.t('learning.visibleFrom.go') }}
            </button>
          </div>
        </div>
      }
    </section>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TimelinePanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);
  protected readonly value = value;

  readonly held = input.required<Held<YearReportTemplate>>();
  readonly template = input.required<YearReportTemplate>();

  /** What is typed and not saved. */
  protected readonly typed = signal<string | undefined>(undefined);
  protected readonly error = signal<'' | 'date' | 'save'>('');
  protected readonly saved = signal(false);
  protected readonly busy = signal(false);
  /** The question before families are told at once: with which day, and how many. */
  protected readonly asking = signal<Asked | undefined>(undefined);
  protected readonly shown = computed(() => this.typed() ?? numericDate(this.template().visibleFrom));

  protected async save(): Promise<void> {
    const text = this.typed()?.trim();
    if (text === undefined) return;
    this.saved.set(false);
    this.asking.set(undefined);
    const day = parseDate(text);
    if (text && !day) {
      this.error.set('date');
      return;
    }
    if (numericDate(day) === numericDate(this.template().visibleFrom)) {
      this.typed.set(undefined);
      return;
    }
    await this.store(day);
  }

  protected question(w: Asked): string {
    const reports = this.i18n.t(w.reports === 1 ? 'learning.count.one' : 'learning.count.other', { n: w.reports });
    const text = w.families === 1 ? 'learning.visibleFrom.now.one' : 'learning.visibleFrom.now.other';
    return this.i18n.t(text, { reports, n: w.families });
  }

  /** The day that is saved stands again. */
  protected cancel(): void {
    this.asking.set(undefined);
    this.typed.set(undefined);
    this.focus('#yt-vis');
  }

  private focus(selector: string): void {
    afterNextRender(() => this.host.querySelector<HTMLElement>(selector)?.focus(), { injector: this.injector });
  }

  /** The server knows what day it is: when families would be told now, it answers with how many instead of saving. */
  protected async store(day: LocalDate | undefined, tellFamilies = false): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    const text = this.typed();
    try {
      await this.held().act((t) =>
        this.api.saveTemplate({
          templateId: t.templateId,
          rowVersion: t.rowVersion,
          title: undefined,
          guide: undefined,
          enclosesOverview: undefined,
          visibleFrom: { day },
          tellFamilies,
        }),
      );
      this.typed.set(undefined);
      this.asking.set(undefined);
      this.saved.set(true);
      if (tellFamilies) this.focus('#yt-vis');
    } catch (error) {
      const tells = /^tells:(\d+):(\d+)$/.exec(refusalOf(error).message);
      if (tells) {
        if (this.typed() !== text) return; // she writes on
        this.asking.set({ reports: Number(tells[1]), families: Number(tells[2]), day });
        this.focus('[data-e2e="yr.timeline.ask.title"]');
        return;
      }
      console.warn('the day was not saved', error);
      this.asking.set(undefined);
      this.error.set('save');
    } finally {
      this.busy.set(false);
    }
  }
}
