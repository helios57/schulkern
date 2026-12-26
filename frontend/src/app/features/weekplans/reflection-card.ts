import { ChangeDetectionStrategy, Component, DestroyRef, computed, inject, input, output, signal } from '@angular/core';
import type { WeekPlanReflection } from '../../../gen/schulkern/weekplans/v1/weekplans';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { Leave } from '../../core/leave';
import { value } from '../../core/people/labels';
import { SaveNote } from '../../core/settings/save-note';
import { StaleSave } from '../../core/settings/stale';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { WeekPlansApi, reasonOf } from './weekplans.api';

type Part = 'insights' | 'progress' | 'challenges';
type Texts = Record<Part, string>;

const PARTS: readonly { part: Part; label: I18nKey }[] = [
  { part: 'insights', label: 'weekplans.reflection.insights' },
  { part: 'progress', label: 'weekplans.reflection.progress' },
  { part: 'challenges', label: 'weekplans.reflection.challenges' },
];

/**
 * *Rückblick* of a week plan (board WeekTaskPlan; REQ-CUST-ACAD-097; UJ-15.S91, UJ-16.S103): the child writes it, her coach adds to it or writes it with her,
 * and hides it where it is too personal. Whoever gets none from the server sees no card at all, and nothing says why. The form belongs to the plan and the
 * version it was opened with: a live change never resets what is typed.
 */
@Component({
  selector: 'sk-week-reflection',
  imports: [Button, Field, Icon, Input, SaveNote],
  template: `
    <section class="sk-card sk-vstack" aria-labelledby="wp-t-r" data-e2e="weekplan.reflection">
      <h3 class="sk-h3 sk-m0" id="wp-t-r">{{ i18n.t('weekplans.reflection') }}</h3>
      @if (reflection().hidden) {
        <p class="sk-row sk-row--info sk-m0" data-e2e="weekplan.reflection.hidden">
          <sk-icon name="lock" />{{ i18n.t('weekplans.reflection.hidden') }}
        </p>
      }
      @if (reflection().unreadable) {
        <p class="sk-error sk-m0" role="alert" data-e2e="weekplan.reflection.unreadable">
          {{ i18n.t('weekplans.reflection.unreadable') }}
        </p>
      } @else if (opened(); as o) {
        <form class="sk-form" (submit)="save($event)">
          @for (p of parts; track p.part) {
            <sk-field [label]="i18n.t(p.label)">
              <textarea
                skInput
                rows="3"
                maxlength="2000"
                [value]="o.texts[p.part]"
                (input)="set(p.part, value($event))"
                [attr.data-e2e]="'weekplan.reflection.' + p.part"
              ></textarea>
            </sk-field>
          }
          <div class="sk-actions">
            <button skButton variant="primary" type="submit" [disabled]="busy()" data-e2e="weekplan.reflection.save">
              {{ i18n.t('weekplans.save') }}
            </button>
            <button skButton (click)="opened.set(undefined); stale.clear()">{{ i18n.t('weekplans.cancel') }}</button>
          </div>
        </form>
      } @else {
        @if (empty()) {
          <p class="sk-sm sk-muted sk-m0">{{ i18n.t('weekplans.reflection.empty') }}</p>
        } @else {
          <dl class="sk-wp-reflection">
            @for (p of parts; track p.part) {
              @if (reflection()[p.part]; as text) {
                <dt>{{ i18n.t(p.label) }}</dt>
                <dd class="sk-wp-text" [attr.data-e2e]="'weekplan.reflection.text.' + p.part">{{ text }}</dd>
              }
            }
          </dl>
        }
        @if (canWrite()) {
          <button skButton class="sk-self-start" (click)="open()" data-e2e="weekplan.reflection.edit">
            <sk-icon name="edit" />{{ i18n.t(empty() ? 'weekplans.reflection.write' : 'weekplans.reflection.change') }}
          </button>
        }
      }
      @if (canHide()) {
        <label class="sk-check">
          <input
            type="checkbox"
            [checked]="reflection().hidden"
            [disabled]="busy()"
            (change)="hide($event)"
            data-e2e="weekplan.reflection.hide"
          />
          {{ i18n.t('weekplans.reflection.hide') }}
        </label>
      }
      <sk-save-note
        okId="weekplan.reflection.saved"
        badId="weekplan.reflection.failed"
        [failed]="refusal()"
        [stale]="stale.is()"
        (reload)="renew()"
      />
    </section>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ReflectionCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(WeekPlansApi);
  protected readonly value = value;
  protected readonly parts = PARTS;

  readonly planId = input.required<string>();
  readonly reflection = input.required<WeekPlanReflection>();
  readonly canWrite = input(false);
  readonly canHide = input(false);
  readonly saved = output<void>();

  protected readonly opened = signal<{ planId: string; version: bigint; before: Texts; texts: Texts } | undefined>(
    undefined,
  );
  protected readonly busy = signal(false);
  /** What is on its way, the texts or the hiding: whether it was saved. */
  private readonly sent = signal<Promise<boolean> | undefined>(undefined);
  private sending: Texts | undefined;
  private readonly typed = computed(() => {
    const o = this.opened();
    return !!o && PARTS.some((p) => o.texts[p.part] !== o.before[p.part]);
  });
  protected readonly stale = new StaleSave();
  private readonly problem = signal(false);
  protected readonly refusal = computed(() => {
    const text = this.stale.text();
    return text ? this.i18n.t(text) : this.problem() ? this.i18n.t('weekplans.error.save') : '';
  });
  protected readonly empty = computed(() => PARTS.every((p) => !this.reflection()[p.part]));

  constructor() {
    const forget = inject(Leave).watch({
      dirty: () => !!this.sent() || this.typed(),
      discard: () => {
        this.opened.set(undefined);
        this.sent.set(undefined);
      },
      settles: () => (this.typed() && this.opened()!.texts !== this.sending ? undefined : this.sent()),
    });
    inject(DestroyRef).onDestroy(forget);
  }

  protected open(): void {
    const { insights, progress, challenges, rowVersion } = this.reflection();
    const texts = { insights, progress, challenges };
    this.problem.set(false);
    this.stale.clear();
    this.opened.set({ planId: this.planId(), version: rowVersion, before: texts, texts });
  }

  protected set(part: Part, text: string): void {
    this.opened.update((o) => o && { ...o, texts: { ...o.texts, [part]: text } });
  }

  protected async save(event: Event): Promise<void> {
    event.preventDefault();
    const o = this.opened();
    if (!o || this.busy()) return;
    this.sending = o.texts;
    await this.act(async () => {
      await this.api.reflect(o.planId, o.version, o.texts);
      // What is typed while it was saved stays in the form, over the new version.
      if (this.opened()?.texts === o.texts) this.opened.set(undefined);
      else this.opened.update((x) => x && { ...x, before: o.texts, version: o.version + 1n });
    });
  }

  protected async hide(event: Event): Promise<void> {
    const box = event.target as HTMLInputElement;
    const hidden = box.checked;
    const done = await this.act(async () => void (await this.api.hide(this.planId(), hidden)));
    // The binding, unchanged, does not take the tick back.
    if (!done) box.checked = this.reflection().hidden;
  }

  /** *Neuen Stand laden*: the form opens again on what somebody else saved. */
  protected async renew(): Promise<void> {
    this.opened.set(undefined);
    this.stale.clear();
    this.saved.emit();
  }

  private async act(run: () => Promise<void>): Promise<boolean> {
    if (this.busy()) return false;
    const sent = this.answer(run);
    this.sent.set(sent);
    const saved = await sent;
    if (this.sent() === sent) this.sent.set(undefined);
    return saved;
  }

  private async answer(run: () => Promise<void>): Promise<boolean> {
    this.busy.set(true);
    this.problem.set(false);
    this.stale.clear();
    try {
      await run();
      this.saved.emit();
      return true;
    } catch (error) {
      console.warn('the look back was not saved', reasonOf(error));
      if (!this.stale.refused(error)) this.problem.set(true);
      return false;
    } finally {
      this.busy.set(false);
    }
  }
}
