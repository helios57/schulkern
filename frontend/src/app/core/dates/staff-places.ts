import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import type { GetStaffPlacesResponse, SchoolPlace } from '../../../gen/schulkern/core/v1/dates';
import { Button } from '../../ui/button';
import { I18n } from '../i18n/i18n';
import { SaveNote } from '../settings/save-note';
import { StaleSave } from '../settings/stale';
import { settingsDictionary } from '../settings/settings.i18n';
import { DatesApi } from './dates.api';
import { datesDictionary } from './dates.i18n';
import { PlacePicker, spread } from './place-picker';
import { placesText } from './words';

/**
 * *Arbeitet an* on the page of a member of the staff (board PersonDetail; REQ-CUST-COMM-020; UJ-17.S143): her sites and levels, whose dates for the team she
 * sees. Nothing entered means that she sees every date. The office reads it, the school admin changes it.
 */
@Component({
  selector: 'sk-staff-places',
  imports: [Button, PlacePicker, SaveNote],
  providers: [DatesApi],
  template: `
    @if (state(); as s) {
      <section class="sk-card sk-vstack" aria-labelledby="pd-places" data-e2e="staffPlaces">
        <h2 class="sk-h3 sk-m0" id="pd-places">{{ i18n.t('dates.works.title') }}</h2>
        @if (editing()) {
          <form class="sk-form" novalidate (submit)="$event.preventDefault(); save()">
            <sk-place-picker
              [legend]="i18n.t('dates.works.title')"
              [all]="i18n.t('dates.works.all')"
              [sites]="s.sites"
              [levels]="s.levels"
              [places]="draft()"
              [wrong]="tried() && draft()?.length === 0"
              (picked)="draft.set($event)"
            />
            <div class="sk-actions">
              <button skButton type="button" (click)="editing.set(false)" data-e2e="staffPlaces.cancel">
                {{ i18n.t('dates.cancel') }}
              </button>
              <button skButton variant="primary" type="submit" [disabled]="busy()" data-e2e="staffPlaces.save">
                {{ i18n.t('dates.save') }}
              </button>
            </div>
          </form>
        } @else {
          <p class="sk-m0" data-e2e="staffPlaces.text">{{ text() }}</p>
          <p class="sk-help sk-m0">{{ i18n.t('dates.works.help') }}</p>
          @if (admin()) {
            <button skButton class="sk-self-start" (click)="edit()" data-e2e="staffPlaces.edit">
              {{ i18n.t('dates.works.edit') }}
            </button>
          }
        }
        <sk-save-note
          okId="staffPlaces.saved"
          badId="staffPlaces.notSaved"
          [saved]="saved() ? i18n.t('dates.saved') : ''"
          [failed]="problem()"
          [stale]="stale.is()"
          (reload)="reload()"
        />
      </section>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StaffPlaces {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DatesApi);
  readonly userId = input.required<string>();
  readonly admin = input.required<boolean>();

  protected readonly state = signal<GetStaffPlacesResponse | null>(null);
  protected readonly draft = signal<SchoolPlace[] | null>(null);
  protected readonly editing = signal(false);
  protected readonly tried = signal(false);
  protected readonly busy = signal(false);
  protected readonly saved = signal(false);
  private readonly failed = signal(false);
  protected readonly stale = new StaleSave();
  protected readonly problem = computed(() => {
    const stale = this.stale.text();
    if (stale) return this.i18n.t(stale);
    return this.failed() ? this.i18n.t('dates.failed') : '';
  });
  protected readonly text = computed(() => {
    const s = this.state();
    if (!s || s.places.length === 0) return this.i18n.t('dates.works.all');
    return placesText(this.i18n, s.places, s.sites, s.levels);
  });

  constructor() {
    const ready = Promise.all([
      this.i18n.register('dates', datesDictionary),
      this.i18n.register('settings', settingsDictionary),
    ]);
    effect(() => {
      const id = this.userId();
      untracked(() => {
        this.editing.set(false);
        this.state.set(null);
        void ready
          .then(() => this.load(id))
          .catch((error: unknown) => console.warn('where she works did not load', error));
      });
    });
  }

  private async load(id: string): Promise<void> {
    const state = await this.api.places(id);
    if (id === this.userId()) this.state.set(state);
  }

  protected edit(): void {
    const s = this.state()!;
    this.draft.set(s.places.length === 0 ? null : spread(s.places, s.sites));
    this.tried.set(false);
    this.saved.set(false);
    this.failed.set(false);
    this.stale.clear();
    this.editing.set(true);
  }

  protected async save(): Promise<void> {
    const draft = this.draft();
    this.tried.set(true);
    if (this.busy() || draft?.length === 0) return;
    this.busy.set(true);
    this.failed.set(false);
    try {
      await this.api.savePlaces(this.userId(), draft ?? [], this.state()!.places);
      await this.load(this.userId());
      this.editing.set(false);
      this.saved.set(true);
      this.stale.clear();
    } catch (error) {
      console.warn('where she works was not saved', error);
      if (!this.stale.refused(error)) this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }

  protected async reload(): Promise<void> {
    await this.stale.reload(() => this.load(this.userId()));
    if (!this.stale.is()) this.edit();
  }
}
