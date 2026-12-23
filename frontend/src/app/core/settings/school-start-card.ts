import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import type { SchoolSettings } from '../../../gen/schulkern/core/v1/settings';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { zurichTime } from '../format/zurich-time';
import { I18n } from '../i18n/i18n';
import { value } from '../people/labels';
import { SaveNote } from './save-note';
import { SettingsApi } from './settings.api';
import { StaleSave } from './stale';

/** A day that every year has, typed as "31.07.". */
export function parseCutoff(text: string): { day: number; month: number } | undefined {
  const found = /^\s*(\d{1,2})\.\s*(\d{1,2})\.?\s*$/.exec(text);
  if (!found) return undefined;
  const [day, month] = [Number(found[1]), Number(found[2])];
  const date = new Date(Date.UTC(2001, month - 1, day)); // 2001 has no 29 February
  return date.getUTCMonth() === month - 1 && date.getUTCDate() === day ? { day, month } : undefined;
}

const two = (n: number) => String(n).padStart(2, '0');

/**
 * *Einschulung laut Kanton* (REQ-CUST-GOV-068; UJ-17.S141), a card of the school settings (board SettingsSchool): the cut-off day and the age by which Schulkern
 * computes the official class, a hint for the school admin on a child's page. It changes no class.
 */
@Component({
  selector: 'sk-school-start-card',
  imports: [Button, Field, Input, SaveNote],
  template: `
    <section class="sk-card sk-st-card" aria-labelledby="st-t-start" data-e2e="settings.start">
      <div class="sk-st-head">
        <h2 class="sk-h3" id="st-t-start">{{ i18n.t('settings.start.title') }}</h2>
        @if (!draft()) {
          <button
            skButton
            variant="ghost"
            class="sk-st-edit"
            [attr.aria-label]="i18n.t('settings.start.edit')"
            (click)="open()"
            data-e2e="settings.start.edit"
          >
            {{ i18n.t('settings.edit') }}
          </button>
        }
      </div>
      @if (draft(); as d) {
        <form class="sk-form" novalidate (submit)="$event.preventDefault(); save()">
          <div class="sk-fieldrow">
            <sk-field
              [label]="i18n.t('settings.start.cutoff')"
              [error]="tried() && !day() ? i18n.t('settings.start.error.day') : undefined"
            >
              <input
                skInput
                class="sk-num"
                type="text"
                autocomplete="off"
                maxlength="8"
                [value]="d.cutoff"
                (input)="draft.set({ cutoff: value($event), age: d.age })"
                data-e2e="settings.start.cutoff"
              />
            </sk-field>
            <sk-field [label]="i18n.t('settings.start.age')">
              <select
                skInput
                (change)="draft.set({ cutoff: d.cutoff, age: +value($event) })"
                data-e2e="settings.start.age"
              >
                @for (age of ages; track age) {
                  <option [value]="age" [selected]="age === d.age">{{ age }}</option>
                }
              </select>
            </sk-field>
          </div>
          <div class="sk-actions">
            <button skButton type="button" (click)="draft.set(null)" data-e2e="settings.start.cancel">
              {{ i18n.t('settings.cancel') }}
            </button>
            <button skButton variant="primary" type="submit" [disabled]="busy()" data-e2e="settings.start.save">
              {{ i18n.t('settings.save') }}
            </button>
          </div>
        </form>
      } @else if (start(); as s) {
        <p class="sk-m0" data-e2e="settings.start.rule">
          {{ i18n.t('settings.start.rule', { age: s.age, date: cutoffText() }) }}
        </p>
      }
      <p class="sk-help sk-m0">{{ i18n.t('settings.start.help') }}</p>
      <sk-save-note
        okId="settings.start.saved"
        badId="settings.start.failed"
        [saved]="savedAt() ? i18n.t('settings.saved', { time: savedAt() }) : ''"
        [failed]="why()"
        [stale]="stale.is()"
        (reload)="open()"
      />
    </section>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SchoolStartCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SettingsApi);
  protected readonly value = value;
  protected readonly ages = [3, 4, 5, 6, 7];

  protected readonly start = computed(() => this.api.settings()?.schoolStart);
  protected readonly cutoffText = computed(() => {
    const s = this.start();
    return s ? `${two(s.day)}.${two(s.month)}.` : '';
  });
  protected readonly draft = signal<{ cutoff: string; age: number } | null>(null);
  protected readonly day = computed(() => parseCutoff(this.draft()?.cutoff ?? ''));
  protected readonly tried = signal(false);
  protected readonly busy = signal(false);
  protected readonly savedAt = signal('');
  private readonly failed = signal(false);
  protected readonly stale = new StaleSave();
  protected readonly why = computed(() => {
    const stale = this.stale.text();
    if (stale) return this.i18n.t(stale);
    return this.failed() ? this.i18n.t('settings.error.save') : '';
  });
  private opened: SchoolSettings | null = null;

  protected open(): void {
    this.opened = this.api.settings();
    this.draft.set({ cutoff: this.cutoffText(), age: this.start()?.age ?? 4 });
    this.tried.set(false);
    this.failed.set(false);
    this.stale.clear();
    this.savedAt.set('');
  }

  protected async save(): Promise<void> {
    const [d, day] = [this.draft(), this.day()];
    this.tried.set(true);
    if (!d || !day || this.busy()) return;
    this.busy.set(true);
    this.failed.set(false);
    try {
      const answer = await this.api.save(
        {
          idempotencyKey: crypto.randomUUID(),
          section: { $case: 'schoolStart', schoolStart: { ...day, age: d.age } },
        },
        this.opened,
      );
      this.draft.set(null);
      this.stale.clear();
      this.savedAt.set(answer.savedAt ? zurichTime(answer.savedAt.toISOString()) : '');
    } catch (error) {
      console.warn('the start of school was not saved', error);
      if (!this.stale.refused(error)) this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
