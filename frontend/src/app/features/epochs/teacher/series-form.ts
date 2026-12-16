import { ChangeDetectionStrategy, Component, effect, inject, input, signal, untracked } from '@angular/core';
import { SeriesChoice } from '../../../../gen/schulkern/epochs/v1/catalog';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { I18n } from '../../../core/i18n/i18n';
import { Button } from '../../../ui/button';
import { ModulesApi } from './modules.api';

/**
 * *Reihe bilden* (board OfferingEdit, slice 2D.22; UJ-14.S28, E26; REQ-CUST-ACAD-046): links the offering with the offerings
 * of the same module in the other epochs of its school year, one per epoch, or changes and dissolves the series it is in. The
 * form lists only what the server offers (one offering per epoch that the caller may change); saving and dissolving are live
 * only and notify nobody.
 */
@Component({
  selector: 'sk-series-form',
  imports: [Button],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section class="sk-vstack sk-vstack--tight" aria-labelledby="oe-series-title" data-e2e="offeringEdit.series">
      <h2 class="sk-h3 sk-m0" id="oe-series-title">{{ i18n.t('modules.series.title') }}</h2>
      @if (offering().series; as s) {
        <div class="sk-sm sk-strong" data-e2e="offeringEdit.series.line">
          {{ i18n.t('modules.series.line', { from: s.firstEpoch, to: s.lastEpoch }) }}
        </div>
      }
      @if (choices().length === 0) {
        <div class="sk-sm sk-muted" data-e2e="offeringEdit.series.none">{{ i18n.t('modules.series.none') }}</div>
      } @else {
        <div class="sk-sm sk-muted">{{ i18n.t('modules.series.help') }}</div>
        @if (!open()) {
          <button
            skButton
            type="button"
            class="sk-self-start"
            (click)="open.set(true)"
            data-e2e="offeringEdit.series.open"
          >
            {{ i18n.t(offering().series ? 'modules.series.change' : 'modules.series.open') }}
          </button>
        } @else {
          <fieldset class="sk-vstack sk-vstack--tight" data-e2e="offeringEdit.series.choices">
            <legend class="sk-strong">{{ i18n.t('modules.series.pick') }}</legend>
            @for (c of choices(); track c.offeringId) {
              <label class="sk-check">
                <input
                  type="checkbox"
                  [checked]="picked().has(c.offeringId)"
                  (change)="toggle(c.offeringId)"
                  data-e2e="offeringEdit.series.choice"
                />
                <span>{{
                  c.groupLabel
                    ? i18n.t('modules.series.epochGroup', { n: c.epochNumber, group: c.groupLabel })
                    : i18n.t('modules.series.epoch', { n: c.epochNumber })
                }}</span>
              </label>
            }
          </fieldset>
          <div class="sk-actions">
            <button
              skButton
              variant="primary"
              type="button"
              [disabled]="saving()"
              (click)="save()"
              data-e2e="offeringEdit.series.save"
            >
              {{ i18n.t('modules.series.save') }}
            </button>
            @if (offering().series) {
              <button
                skButton
                type="button"
                [disabled]="saving()"
                (click)="dissolve()"
                data-e2e="offeringEdit.series.dissolve"
              >
                {{ i18n.t('modules.series.dissolve') }}
              </button>
            }
          </div>
        }
      }
      @if (status()) {
        <div class="sk-xs sk-muted" role="status" data-e2e="offeringEdit.series.status">{{ status() }}</div>
      }
      @if (failed()) {
        <div class="sk-error" role="alert" data-e2e="offeringEdit.series.failed">
          {{ i18n.t(pickOne() ? 'modules.series.pickOne' : 'modules.series.failed') }}
        </div>
      }
    </section>
  `,
})
export class SeriesForm {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ModulesApi);

  /** The offering whose series the form shows. */
  readonly offeringId = input.required<string>();

  protected readonly offering = signal<Offering>({} as Offering);
  protected readonly choices = signal<readonly SeriesChoice[]>([]);
  protected readonly picked = signal<ReadonlySet<string>>(new Set());
  protected readonly open = signal(false);
  protected readonly saving = signal(false);
  protected readonly status = signal('');
  protected readonly failed = signal(false);
  protected readonly pickOne = signal(false);
  private loads = 0;

  constructor() {
    effect(() => {
      this.offeringId();
      untracked(() => void this.load());
    });
    // The series of an offering that another teacher or the office changes follows without a reload.
    effect(() => {
      this.api.changes();
      untracked(() => {
        if (this.offering().id && !this.saving()) void this.load();
      });
    });
  }

  private async load(): Promise<void> {
    const mine = ++this.loads;
    try {
      const form = await this.api.offeringForm(this.offeringId());
      if (mine !== this.loads || !form.offering) return;
      this.offering.set(form.offering);
      this.choices.set(form.seriesChoices);
      // The open choice keeps what the teacher ticked; a closed one starts from the series as it is.
      if (!this.open()) this.picked.set(new Set(form.seriesChoices.filter((c) => c.linked).map((c) => c.offeringId)));
    } catch (error) {
      console.warn('the series did not load', error);
    }
  }

  protected toggle(id: string): void {
    this.picked.update((p) => {
      const next = new Set(p);
      if (!next.delete(id)) next.add(id);
      return next;
    });
    this.status.set('');
    this.failed.set(false);
  }

  protected async save(): Promise<void> {
    if (this.saving()) return;
    this.failed.set(false);
    this.pickOne.set(this.picked().size === 0);
    if (this.picked().size === 0) {
      this.failed.set(true);
      return;
    }
    await this.run(async () => {
      const o = await this.api.saveSeries(crypto.randomUUID(), this.offeringId(), [...this.picked()]);
      this.status.set(
        o?.series ? this.i18n.t('modules.series.saved', { from: o.series.firstEpoch, to: o.series.lastEpoch }) : '',
      );
    });
  }

  protected async dissolve(): Promise<void> {
    if (this.saving()) return;
    this.failed.set(false);
    this.pickOne.set(false);
    await this.run(async () => {
      await this.api.dissolveSeries(crypto.randomUUID(), this.offeringId());
      this.status.set(this.i18n.t('modules.series.dissolved'));
      this.picked.set(new Set());
    });
  }

  private async run(call: () => Promise<void>): Promise<void> {
    this.saving.set(true);
    try {
      await call();
      this.open.set(false);
    } catch (error) {
      console.warn('the series was not saved', error);
      this.failed.set(true);
    } finally {
      this.saving.set(false);
    }
    await this.load();
  }
}
