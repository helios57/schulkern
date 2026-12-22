import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { CommSettings, PhotoAudience } from '../../../gen/schulkern/comm/v1/settings';
import { I18n } from '../../core/i18n/i18n';
import { checked, value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { CommApi } from './comm.api';
import { commDictionary } from './comm.i18n';
import { isStale, refusal, typeNames } from './labels';

const PDF = 'application/pdf';
const IMAGES: readonly string[] = ['image/jpeg', 'image/png'];

/** What the form holds while it is open. */
interface Draft {
  pdf: boolean;
  images: boolean;
  megabytes: string;
  separate: boolean;
  phoneList: boolean;
  audiences: readonly PhotoAudience[];
}

/**
 * *Kommunikation* in the school settings (board SettingsSchool; REQ-CUST-COMM-007, -013, -014, -017): the files the school allows and the conferences of
 * separated parents and the phone lists. The settings page loads
 * this card only while the feature is on.
 */
@Component({
  selector: 'sk-comm-settings-card',
  imports: [Button, Field, Icon, Input],
  providers: [CommApi],
  templateUrl: './settings-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CommSettingsCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(CommApi);
  protected readonly value = value;
  protected readonly checked = checked;

  protected readonly ready = signal(false);
  protected readonly failed = signal(false);
  protected readonly settings = signal<CommSettings | undefined>(undefined);
  protected readonly draft = signal<Draft | undefined>(undefined);
  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  protected readonly error = signal('');
  protected readonly saved = signal('');
  protected readonly stale = signal(false);
  /** Another name or description of an audience would end the consents of so many children. */
  protected readonly ending = signal(0);
  /** The version the open form was filled from: a live change moves the card, never the form. */
  private version = 0n;

  protected readonly types = computed(() => typeNames(this.settings()?.attachmentTypes ?? []));
  private readonly megabytes = computed(() => {
    const text = this.draft()?.megabytes.trim() ?? '';
    const n = /^\d{1,2}$/.test(text) ? Number(text) : 0;
    return n >= 1 && n <= 25 ? n : undefined;
  });
  protected readonly badTypes = computed(() => {
    const d = this.draft();
    return this.tried() && !!d && !d.pdf && !d.images;
  });
  protected readonly badAudiences = computed(() => {
    const names = (this.draft()?.audiences ?? []).map((a) => a.name.trim());
    return this.tried() && (names.includes('') || new Set(names).size < names.length);
  });
  /** The audiences the school asks for: "Klasse, Schule". */
  protected readonly offered = computed(() =>
    (this.settings()?.photoAudiences ?? [])
      .filter((a) => a.offered)
      .map((a) => a.name)
      .join(', '),
  );
  protected readonly badSize = computed(() => this.tried() && this.megabytes() === undefined);

  constructor() {
    void this.i18n.register('comm', commDictionary).then(() => this.ready.set(true));
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  private async load(): Promise<void> {
    try {
      this.settings.set(await this.api.settings());
      this.failed.set(false);
    } catch {
      this.failed.set(true);
    }
  }

  protected open(): void {
    const s = this.settings();
    if (!s) return;
    this.version = s.version;
    this.tried.set(false);
    this.stale.set(false);
    this.error.set('');
    this.saved.set('');
    this.draft.set({
      pdf: s.attachmentTypes.includes(PDF),
      images: s.attachmentTypes.some((t) => IMAGES.includes(t)),
      megabytes: String(s.attachmentMaxMb),
      separate: s.separateConferences,
      phoneList: s.phoneList,
      audiences: s.photoAudiences,
    });
  }

  protected close(): void {
    this.ending.set(0);
    this.draft.set(undefined);
    this.stale.set(false);
    this.error.set('');
  }

  /** *Neuen Stand laden*: the values someone else saved replace what was typed. */
  protected async reload(): Promise<void> {
    await this.load();
    if (!this.failed()) this.open();
  }

  protected set(change: Partial<Draft>): void {
    this.ending.set(0);
    this.draft.update((d) => d && { ...d, ...change });
  }

  protected audience(index: number, change: Partial<PhotoAudience>): void {
    this.set({ audiences: this.draft()!.audiences.map((a, i) => (i === index ? { ...a, ...change } : a)) });
  }

  protected async save(event?: Event): Promise<void> {
    event?.preventDefault();
    // Set: she read how many consents end, and confirms.
    const endConsents = !event;
    const d = this.draft();
    if (!d || this.saving()) return;
    this.tried.set(true);
    const attachmentMaxMb = this.megabytes();
    if (this.badTypes() || this.badAudiences() || attachmentMaxMb === undefined) return;
    this.saving.set(true);
    this.error.set('');
    try {
      const attachmentTypes = [...(d.pdf ? [PDF] : []), ...(d.images ? IMAGES : [])];
      const separateConferences = d.separate;
      const next = {
        version: this.version,
        attachmentTypes,
        attachmentMaxMb,
        separateConferences,
        phoneList: d.phoneList,
        photoAudiences: [...d.audiences],
      };
      const { settings, ending } = await this.api.saveSettings(next, endConsents);
      this.ending.set(ending);
      if (!settings) return;
      this.settings.set(settings);
      this.draft.set(undefined);
      this.saved.set(this.i18n.t('comm.saved'));
    } catch (error) {
      this.stale.set(isStale(error));
      this.error.set(this.stale() ? this.i18n.t('comm.error.stale') : refusal(this.i18n, error));
    } finally {
      this.saving.set(false);
    }
  }
}
