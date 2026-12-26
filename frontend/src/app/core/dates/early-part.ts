import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import { MyYearPart, YearPart } from '../../../gen/schulkern/core/v1/year_parts';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { Leave } from '../leave';
import { numericDate, value } from '../people/labels';
import { YearPartApi } from './parts.api';
import { PartText, partText } from './part-texts';

/** What stands in the part: a date or a child, in the choice of the feedback and among the changes. */
export interface PartEntry {
  readonly id: string;
  readonly about: string;
  readonly line: string;
}

/**
 * A part of the next school year before its release, for whoever has it early (boards Dates, ClassList, CoachList; REQ-CUST-GOV-079, -080, -085; UJ-07.S37
 * to S44): by when to confirm it, what changed since, and what she wants the school admin to know. The office without the part reads nothing here.
 */
@Component({
  selector: 'sk-early-part',
  imports: [Button, Chip, Field, Icon, Input],
  providers: [YearPartApi],
  template: `
    @if (mine(); as m) {
      <section class="sk-card sk-vstack sk-dt-narrow" aria-labelledby="dt-early" data-e2e="early">
        <div class="sk-vstack sk-vstack--tight">
          <h2 class="sk-h3 sk-m0" id="dt-early">{{ i18n.t(text('title'), { year: yearName() }) }}</h2>
          <p class="sk-sm sk-m0">{{ i18n.t('dates.early.lead') }}</p>
        </div>
        @if (owes()) {
          @if (!m.open) {
            <div class="sk-vstack sk-vstack--tight" data-e2e="early.changed">
              <p class="sk-m0 sk-strong">{{ i18n.t('dates.early.changed') }}</p>
              <ul class="sk-dt-names">
                @for (e of changed(); track e.id) {
                  <li>{{ e.line }}</li>
                }
              </ul>
            </div>
          }
          @if (m.deadline) {
            <p class="sk-m0" data-e2e="early.deadline">
              {{ i18n.t('dates.early.deadline', { day: day(m.deadline) }) }}
            </p>
          }
          <p class="sk-m0">{{ i18n.t(text('sentence')) }}</p>
          <button
            skButton
            variant="primary"
            class="sk-self-start"
            [disabled]="busy()"
            (click)="confirm(m)"
            data-e2e="early.confirm"
          >
            <sk-icon name="check" />{{ i18n.t('dates.early.confirm') }}
          </button>
        } @else {
          <p class="sk-m0" role="status" data-e2e="early.confirmed">
            <span skChip tone="ok"><sk-icon name="check" />{{ i18n.t('dates.early.confirmed') }}</span>
          </p>
        }
        @if (writing(); as w) {
          <form class="sk-sheet sk-vstack" novalidate (submit)="$event.preventDefault(); send()" data-e2e="early.form">
            <sk-field [label]="i18n.t('dates.early.about')">
              <select skInput (change)="set({ entryId: value($event) })" data-e2e="early.about">
                <option value="" [selected]="!w.entryId">{{ i18n.t(text('whole')) }}</option>
                @for (e of entries(); track e.id) {
                  <option [value]="e.id" [selected]="e.id === w.entryId">{{ e.about }}</option>
                }
              </select>
            </sk-field>
            <sk-field [label]="i18n.t('dates.early.text')" [help]="i18n.t('dates.early.text.help')">
              <textarea
                skInput
                rows="3"
                maxlength="1000"
                [value]="w.text"
                (input)="set({ text: value($event) })"
                data-e2e="early.text"
              ></textarea>
            </sk-field>
            <div class="sk-actions">
              <button skButton type="button" (click)="writing.set(undefined)" data-e2e="early.cancel">
                {{ i18n.t('dates.cancel') }}
              </button>
              <button
                skButton
                variant="primary"
                type="submit"
                [disabled]="busy() || !w.text.trim()"
                data-e2e="early.send"
              >
                <sk-icon name="send" />{{ i18n.t('dates.early.send') }}
              </button>
            </div>
          </form>
        } @else {
          <button skButton class="sk-self-start" (click)="write()" data-e2e="early.write">
            <sk-icon name="message" />{{ i18n.t('dates.early.write') }}
          </button>
        }
        @if (sent()) {
          <p class="sk-m0 sk-sm" role="status" data-e2e="early.sent">{{ i18n.t('dates.early.sent') }}</p>
        }
        @if (failed()) {
          <p class="sk-error sk-m0" role="alert" data-e2e="early.failed">{{ i18n.t('dates.failed') }}</p>
        }
        @if (m.feedback.length > 0) {
          <div class="sk-vstack sk-vstack--tight">
            <h3 class="sk-label sk-m0">{{ i18n.t('dates.early.mine') }}</h3>
            <ul class="sk-dt-lines">
              @for (f of m.feedback; track f.id) {
                <li data-e2e="early.feedback">
                  <span class="sk-sm sk-muted">{{ f.about || i18n.t(text('whole')) }}</span>
                  <span class="sk-pre">{{ f.text }}</span>
                  @if (f.settled) {
                    <span skChip tone="ok"><sk-icon name="check" />{{ i18n.t('dates.preview.settled') }}</span>
                  }
                </li>
              }
            </ul>
          </div>
        }
      </section>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class EarlyPart {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(YearPartApi);
  protected readonly value = value;
  protected readonly day = numericDate;
  readonly yearId = input.required<string>();
  readonly yearName = input.required<string>();
  readonly part = input(YearPart.YEAR_PART_DATES);
  /** What the page shows of it. */
  readonly entries = input.required<readonly PartEntry[]>();

  protected readonly mine = signal<MyYearPart | undefined>(undefined);
  protected readonly writing = signal<{ entryId: string; text: string } | undefined>(undefined);
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  protected readonly sent = signal(false);
  protected readonly owes = computed(() => !!this.mine() && (this.mine()!.open || this.mine()!.changedIds.length > 0));
  protected readonly changed = computed(() => this.entries().filter((e) => this.mine()?.changedIds.includes(e.id)));

  constructor() {
    const forget = inject(Leave).watch({
      dirty: () => !!this.writing()?.text.trim(),
      discard: () => this.writing.set(undefined),
    });
    inject(DestroyRef).onDestroy(forget);
    effect(() => {
      this.api.changes();
      this.yearId();
      this.api.part = this.part();
      untracked(() => void this.load().catch((error: unknown) => console.warn('the part did not load', error)));
    });
  }

  private latest = 0;
  private async load(): Promise<void> {
    const call = ++this.latest;
    const answer = await this.api.get(this.yearId());
    if (call === this.latest) this.mine.set(answer.mine);
  }

  protected text(text: PartText): I18nKey {
    return partText(this.part(), text);
  }

  protected set(change: Partial<{ entryId: string; text: string }>): void {
    this.writing.update((w) => w && { ...w, ...change });
  }

  protected write(): void {
    this.sent.set(false);
    this.writing.set({ entryId: '', text: '' });
  }

  protected confirm(m: MyYearPart): Promise<void> {
    return this.act(() => this.api.confirm(this.yearId(), m.round));
  }

  protected send(): Promise<void> {
    return this.act(async () => {
      const w = this.writing()!;
      await this.api.write(this.yearId(), w.entryId, w.text);
      // What she typed meanwhile stays.
      if (this.writing() === w) this.writing.set(undefined);
      this.sent.set(true);
    });
  }

  private async act(run: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.failed.set(false);
    try {
      await run();
      await this.load();
    } catch (error) {
      console.warn('the part was not changed', error);
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
