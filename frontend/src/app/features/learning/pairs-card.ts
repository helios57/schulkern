import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { GrpcStatus } from 'nggorpc';
import {
  YearReportPair,
  YearReportPerson,
  YearReportTemplate,
} from '../../../gen/schulkern/learning/v1/year_report_template';
import { I18n } from '../../core/i18n/i18n';
import { value } from '../../core/people/labels';
import { Icon } from '../../ui/icon';
import type { Held } from './held';
import { namesText } from './labels';
import { LearningApi, refusalOf } from './learning.api';

/**
 * *Gegenlesen* on the tab *Personen* of a template (board YearReportTemplate; slice 6B.8; REQ-CUST-ACAD-074; UJ-02.S90, E85): who reads the reports of each
 * coach. Choosing somebody saves at once; the other direction follows when that person coaches too and has nobody yet.
 */
@Component({
  selector: 'sk-yr-pairs',
  imports: [Icon],
  template: `
    <section class="sk-card sk-vstack" aria-labelledby="yt-t-pairs" data-e2e="yr.pairs">
      <h2 class="sk-h3 sk-m0" id="yt-t-pairs">{{ i18n.t('learning.pairs.title') }}</h2>
      <p class="sk-sm sk-m0">{{ i18n.t('learning.pairs.lead') }}</p>
      @if (error(); as e) {
        <p class="sk-error sk-m0" role="alert" data-e2e="yr.pairs.error">
          <sk-icon name="alert" />{{ i18n.t(e === 'stale' ? 'learning.failed.stale' : 'learning.failed.save') }}
        </p>
      }
      @for (p of template().pairs; track p.coachUserId) {
        <div class="sk-field" [attr.data-coach]="p.coachName" data-e2e="yr.pair">
          <label class="sk-label" [attr.for]="'yt-pair-' + p.coachUserId">{{
            i18n.t('learning.pairs.of', { name: p.coachName })
          }}</label>
          <select
            class="sk-input"
            [id]="'yt-pair-' + p.coachUserId"
            [disabled]="busy()"
            (change)="choose(p, $event)"
            data-e2e="yr.pair.reader"
          >
            <option value="" [selected]="p.readerUserId === ''">{{ i18n.t('learning.pairs.none') }}</option>
            @for (t of choices(p); track t.userId) {
              <option [value]="t.userId" [selected]="t.userId === p.readerUserId">{{ t.name }}</option>
            }
          </select>
          @if (p.readerUserId && !p.active) {
            <span class="sk-error" data-e2e="yr.pair.gone"
              ><sk-icon name="alert" />{{ i18n.t('learning.pairs.gone', { name: p.readerName }) }}</span
            >
          }
        </div>
      } @empty {
        <p class="sk-sm sk-muted sk-m0">{{ i18n.t('learning.pairs.empty') }}</p>
      }
      @if (without(); as names) {
        <p class="sk-sm sk-m0" role="status" data-e2e="yr.pairs.missing">
          {{ i18n.t('learning.pairs.missing', { names }) }}
        </p>
      }
    </section>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PairsCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);

  readonly held = input.required<Held<YearReportTemplate>>();
  readonly template = input.required<YearReportTemplate>();

  private readonly teachers = signal<readonly YearReportPerson[]>([]);
  protected readonly busy = signal(false);
  protected readonly error = signal<'' | 'save' | 'stale'>('');
  protected readonly without = computed(() => {
    const names = this.template()
      .pairs.filter((p) => !p.active)
      .map((p) => p.coachName);
    return names.length > 0 ? namesText(this.i18n, names) : '';
  });

  constructor() {
    effect(() => {
      const { templateId } = this.template();
      untracked(() =>
        this.api.people(templateId).then(
          (a) => this.teachers.set(a.people.filter((p) => p.teacher)),
          (error: unknown) => console.warn('the teachers did not load', error),
        ),
      );
    });
  }

  /** The teachers but the coach; who is chosen and has left stands there too, so the page says who it is. */
  protected choices(p: YearReportPair): { userId: string; name: string }[] {
    const list = this.teachers()
      .filter((t) => t.userId !== p.coachUserId)
      .map(({ userId, name }) => ({ userId, name }));
    if (p.readerUserId && !list.some((t) => t.userId === p.readerUserId))
      list.unshift({ userId: p.readerUserId, name: p.readerName });
    return list;
  }

  protected async choose(p: YearReportPair, event: Event): Promise<void> {
    const readerUserId = value(event);
    this.busy.set(true);
    this.error.set('');
    try {
      await this.held().act((t) =>
        this.api.savePair({
          templateId: t.templateId,
          coachUserId: p.coachUserId,
          readerUserId,
          seenUserId: p.readerUserId,
        }),
      );
    } catch (error) {
      console.warn('the pair was not saved', error);
      this.error.set(refusalOf(error).code === GrpcStatus.ABORTED ? 'stale' : 'save');
      (event.target as HTMLSelectElement).value = p.readerUserId;
    } finally {
      this.busy.set(false);
    }
  }
}
