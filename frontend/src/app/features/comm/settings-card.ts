import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { SingleFlight } from '../../core/rpc/single-flight';
import { AutoReply, CommSettings, PhotoAudience } from '../../../gen/schulkern/comm/v1/settings';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { cardTexts } from '../../core/lazy-card';
import { checked, value } from '../../core/people/labels';
import { PhoneListPer } from '../../../gen/schulkern/comm/v1/phone_list';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { CommApi } from './comm.api';
import { commDictionary } from './comm.i18n';
import { isStale, refusal, typeNames } from './labels';
import { parseQuiet, quietText } from './message-labels';

const PDF = 'application/pdf';
const IMAGES: readonly string[] = ['image/jpeg', 'image/png'];

/** Each language as it calls itself. */
const LANGUAGES: Readonly<Record<string, I18nKey>> = {
  'de-CH': 'shell.lang.name.de-CH',
  'fr-CH': 'shell.lang.name.fr-CH',
  'it-CH': 'shell.lang.name.it-CH',
  en: 'shell.lang.name.en',
};

/** What the form holds while it is open. */
interface Draft {
  pdf: boolean;
  images: boolean;
  megabytes: string;
  separate: boolean;
  phoneList: boolean;
  phoneListPer: PhoneListPer;
  phoneListEntries: number;
  quietFrom: string;
  quietUntil: string;
  quietWeekend: boolean;
  audiences: readonly PhotoAudience[];
  replies: readonly AutoReply[];
  careNotes: boolean;
}

/**
 * *Kommunikation* in the school settings (board SettingsSchool; REQ-CUST-COMM-004, -007, -013, -014, -017, -028): the quiet hours of the teachers and what a family reads when one is away, the files
 * the school allows, the conferences of separated parents, whether the care of a level reads its notes, the phone lists and the audiences of the photos. The settings page loads this card
 * only while the feature is on.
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

  protected readonly ready = cardTexts(['comm', commDictionary]);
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
  protected readonly badReplies = computed(
    () => this.tried() && (this.draft()?.replies ?? []).some((r) => r.text.trim() === ''),
  );
  /** The audiences the school asks for: "Klasse, Schule". */
  protected readonly offered = computed(() =>
    (this.settings()?.photoAudiences ?? [])
      .filter((a) => a.offered)
      .map((a) => a.name)
      .join(', '),
  );
  private readonly quiet = computed(() => {
    const d = this.draft();
    return d && parseQuiet(d.quietFrom, d.quietUntil, d.quietWeekend);
  });
  protected readonly badQuiet = computed(() => this.tried() && !this.quiet());
  protected readonly quietNow = computed(() => {
    const q = this.settings()?.quietHours;
    return q ? quietText(this.i18n, q) : '';
  });
  protected readonly pers = [
    { per: PhoneListPer.PHONE_LIST_PER_LEVEL, key: 'comm.phones.per.level' },
    { per: PhoneListPer.PHONE_LIST_PER_CLASS, key: 'comm.phones.per.class' },
  ] as const;
  protected readonly counts = [1, 2, 3, 4, 5];
  /** The change ends every number that is released: other people would read it, or nobody. */
  protected readonly endsPhones = computed(() => {
    const [d, s] = [this.draft(), this.settings()];
    return !!d && !!s?.phoneList && (!d.phoneList || d.phoneListPer !== s.phoneListPer);
  });
  protected readonly phoneRules = computed(() => {
    const s = this.settings();
    const per = this.pers.find((p) => p.per === s?.phoneListPer);
    return s?.phoneList && per
      ? this.i18n.t('comm.phones.rules', { per: this.i18n.t(per.key), n: s.phoneListEntries })
      : this.i18n.t('comm.no');
  });
  protected readonly badSize = computed(() => this.tried() && this.megabytes() === undefined);

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  /** One load at a time, and one more after it: an older answer never takes the place of a newer one. */
  private readonly loads = new SingleFlight(() => this.read());

  private load(): Promise<void> {
    return this.loads.run();
  }

  private async read(): Promise<void> {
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
      phoneListPer: s.phoneListPer,
      phoneListEntries: s.phoneListEntries,
      quietFrom: s.quietHours!.from,
      quietUntil: s.quietHours!.until,
      quietWeekend: s.quietHours!.weekend,
      audiences: s.photoAudiences,
      replies: s.autoReplies,
      careNotes: s.careNotes ?? false,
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

  protected language(locale: string): string {
    return this.i18n.t(LANGUAGES[locale]!);
  }

  protected setReply(index: number, text: string): void {
    this.set({ replies: this.draft()!.replies.map((r, i) => (i === index ? { ...r, text } : r)) });
  }

  protected async save(event?: Event): Promise<void> {
    event?.preventDefault();
    // Set: she read how many consents end, and confirms.
    const endConsents = !event;
    const d = this.draft();
    if (!d || this.saving()) return;
    this.tried.set(true);
    const [attachmentMaxMb, quietHours] = [this.megabytes(), this.quiet()];
    if (this.badTypes() || this.badAudiences() || this.badReplies() || attachmentMaxMb === undefined || !quietHours)
      return;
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
        phoneListPer: d.phoneListPer,
        phoneListEntries: d.phoneListEntries,
        photoAudiences: [...d.audiences],
        quietHours,
        autoReplies: [...d.replies],
        careNotes: d.careNotes,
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
