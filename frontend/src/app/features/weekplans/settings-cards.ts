import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import type { GetWeekPlanSettingsResponse, WeekPlanOption } from '../../../gen/schulkern/weekplans/v1/weekplans';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { value } from '../../core/people/labels';
import { SaveNote } from '../../core/settings/save-note';
import { StaleSave } from '../../core/settings/stale';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { WeekPicture } from './picture';
import { WeekPlansApi, pictureProblem } from './weekplans.api';

/** *Bilder der Schule* (board WeekTaskLevels; REQ-CUST-ACAD-095; UJ-16.S108): the school admin adds a picture with its name, or takes one out. */
@Component({
  selector: 'sk-week-collection',
  imports: [Button, Field, Icon, Input, WeekPicture],
  template: `
    <section class="sk-card sk-vstack sk-wp-lead" aria-labelledby="wp-t-pictures" data-e2e="weekplans.pictures">
      <h2 class="sk-h2 sk-m0" id="wp-t-pictures">{{ i18n.t('weekplans.pictures') }}</h2>
      <p class="sk-m0">{{ i18n.t('weekplans.pictures.lead') }}</p>
      @if (list().length > 0) {
        <ul class="sk-wp-pictures">
          @for (p of list(); track p.id) {
            <li data-e2e="weekplans.pictures.item">
              <sk-week-picture [picture]="p.id" [label]="p.name" />
              <span class="sk-wrap-anywhere">{{ p.name }}</span>
              <button
                skButton
                variant="ghost"
                class="sk-btn--icon"
                [disabled]="busy()"
                [attr.aria-label]="i18n.t('weekplans.drop', { name: p.name })"
                (click)="remove(p)"
                data-e2e="weekplans.pictures.remove"
              >
                <sk-icon name="trash" />
              </button>
            </li>
          }
        </ul>
      }
      <p class="sk-help sk-m0" data-e2e="weekplans.pictures.rule">{{ i18n.t('weekplans.picture.rule') }}</p>
      <sk-field [label]="i18n.t('weekplans.pictures.name')">
        <input
          skInput
          type="text"
          autocomplete="off"
          maxlength="80"
          [value]="name()"
          (input)="name.set(value($event))"
          data-e2e="weekplans.pictures.name"
        />
      </sk-field>
      <label class="sk-btn sk-self-start">
        <input
          type="file"
          class="sk-vh"
          accept="image/*"
          [disabled]="busy()"
          (change)="add($event)"
          data-e2e="weekplans.pictures.add"
        />
        <sk-icon name="plus" />{{ i18n.t(busy() ? 'weekplans.picture.uploading' : 'weekplans.picture.upload') }}
      </label>
      @if (problem(); as key) {
        <p class="sk-error sk-m0" role="alert" data-e2e="weekplans.pictures.failed">{{ i18n.t(key) }}</p>
      }
    </section>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class WeekCollection {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(WeekPlansApi);
  protected readonly value = value;
  protected readonly list = signal<readonly WeekPlanOption[]>([]);
  protected readonly name = signal('');
  protected readonly busy = signal(false);
  protected readonly problem = signal<I18nKey | undefined>(undefined);

  /** The first list is on its way; one that was read after a change is newer. */
  private first = true;

  constructor() {
    // Not as an act: while the list loads, a picture can be added already.
    this.api.pictures().then(
      (list) => this.first && this.list.set(list),
      (error: unknown) => {
        console.warn('the collection did not load', error);
        this.problem.set('weekplans.failed');
      },
    );
  }

  private async act(run: () => Promise<unknown>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.problem.set(undefined);
    try {
      await run();
      const list = await this.api.pictures();
      this.first = false;
      this.list.set(list);
    } catch (error) {
      console.warn('the collection was not changed', error);
      this.problem.set(pictureProblem(error));
    } finally {
      this.busy.set(false);
    }
  }

  protected async add(event: Event): Promise<void> {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;
    if (!this.name().trim()) return this.problem.set('weekplans.pictures.noName');
    await this.act(async () => {
      await this.api.addPicture(file, this.name().trim());
      this.name.set('');
    });
  }

  protected remove(p: WeekPlanOption): Promise<void> {
    return this.act(() => this.api.removePicture(p.id));
  }
}

/** *Aufbewahrung* (board WeekTaskLevels; REQ-CUST-ACAD-100; UJ-16.S109): how many years the plans stay after a child has left. */
@Component({
  selector: 'sk-week-keep',
  imports: [Button, Field, Input, SaveNote],
  template: `
    <section class="sk-card sk-vstack sk-wp-lead" aria-labelledby="wp-t-keep" data-e2e="weekplans.keep">
      <h2 class="sk-h2 sk-m0" id="wp-t-keep">{{ i18n.t('weekplans.keep') }}</h2>
      <p class="sk-m0">{{ i18n.t('weekplans.keep.lead') }}</p>
      @if (data(); as d) {
        <form class="sk-form" (submit)="save($event)">
          <sk-field [label]="i18n.t('weekplans.keep.years')">
            <select skInput (change)="years.set(+value($event))" data-e2e="weekplans.keep.years">
              @for (n of choices; track n) {
                <option [value]="n" [selected]="n === (years() ?? d.keepYears)">
                  {{ i18n.t(n === 1 ? 'weekplans.keep.one' : 'weekplans.keep.many', { n }) }}
                </option>
              }
            </select>
          </sk-field>
          <button skButton class="sk-self-start" type="submit" [disabled]="busy()" data-e2e="weekplans.keep.save">
            {{ i18n.t('weekplans.save') }}
          </button>
        </form>
      }
      <sk-save-note
        okId="weekplans.keep.saved"
        badId="weekplans.keep.failed"
        [saved]="saved() ? i18n.t('weekplans.saved') : ''"
        [failed]="refusal()"
        [stale]="stale.is()"
        (reload)="renew()"
      />
    </section>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class WeekKeep {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(WeekPlansApi);
  protected readonly value = value;
  protected readonly choices = Array.from({ length: 10 }, (_, i) => i + 1);
  protected readonly data = signal<GetWeekPlanSettingsResponse | undefined>(undefined);
  protected readonly years = signal<number | undefined>(undefined);
  protected readonly busy = signal(false);
  protected readonly saved = signal(false);
  protected readonly stale = new StaleSave();
  private readonly problem = signal(false);
  protected readonly refusal = computed(() => {
    const key = this.stale.text() ?? (this.problem() ? 'weekplans.error.save' : undefined);
    return key ? this.i18n.t(key) : '';
  });

  constructor() {
    this.load().catch(() => this.problem.set(true));
  }

  private async load(): Promise<void> {
    this.data.set(await this.api.keep());
    this.years.set(undefined);
  }

  protected async save(event: Event): Promise<void> {
    event.preventDefault();
    const d = this.data();
    if (!d || this.busy()) return;
    this.busy.set(true);
    this.saved.set(false);
    this.problem.set(false);
    this.stale.clear();
    try {
      await this.api.saveKeep(this.years() ?? d.keepYears, d.rowVersion);
      await this.load();
      this.saved.set(true);
    } catch (error) {
      console.warn('how long the plans stay was not saved', error);
      if (!this.stale.refused(error)) this.problem.set(true);
    } finally {
      this.busy.set(false);
    }
  }

  protected renew(): Promise<void> {
    return this.stale.reload(() => this.load());
  }
}
