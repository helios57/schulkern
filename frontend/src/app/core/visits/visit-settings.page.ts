import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { ListVisitsResponse, VisitKind } from '../../../gen/schulkern/core/v1/visits';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { value } from '../people/labels';
import { newestOf } from '../rpc/live-api';
import { EditState } from '../settings/edit-state';
import { SaveNote } from '../settings/save-note';
import { VisitsApi } from './visits.api';

interface SettingsDraft {
  version: bigint;
  kinds: readonly { id: string; name: string }[];
  remindAt: string;
}

/**
 * The kinds of visits and the time of the reminder (board SettingsDaily; UJ-09.S95), for the school admin. A removed kind stays on the visits that
 * have it.
 */
@Component({
  selector: 'sk-visit-settings-page',
  imports: [Button, Field, Icon, Input, LeaveQuestion, RouterLink, SaveNote],
  providers: [Leave],
  templateUrl: './visit-settings.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class VisitSettingsPage {
  private readonly leave = inject(Leave);
  protected readonly i18n = inject(I18n);
  private readonly api = inject(VisitsApi);
  protected readonly value = value;
  protected readonly failed = signal(false);
  protected readonly form = new EditState<SettingsDraft>();
  protected readonly saved = signal('');

  protected readonly wrongTime = computed(
    () => this.form.tried() && !/^([01]\d|2[0-3]):[0-5]\d$/.test(this.form.draft()?.remindAt ?? ''),
  );
  /** By row: an empty name, or one that stands there twice. */
  protected readonly wrongKinds = computed(() => {
    const kinds = this.form.tried() ? (this.form.draft()?.kinds ?? []) : [];
    const names = kinds.map((k) => k.name.trim().toLowerCase());
    return names.map((n, i) => (!n ? 'visits.kinds.empty' : names.indexOf(n) < i ? 'visits.kinds.twice' : undefined));
  });
  private readonly wrong = computed(() => this.wrongTime() || this.wrongKinds().some((k) => k !== undefined));
  protected readonly note = computed(() => {
    const stale = this.form.stale.text();
    if (stale) return this.i18n.t(stale);
    if (this.wrong()) return this.i18n.t('settings.error.entry');
    return this.form.refusal() ? this.i18n.t('settings.error.save') : '';
  });

  constructor() {
    inject(DestroyRef).onDestroy(this.leave.watch(this.form));
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  /** The guard of the route. */
  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  private readonly loads = newestOf();
  private async load(): Promise<void> {
    const newest = this.loads();
    try {
      const answer = await this.api.list();
      if (!newest()) return;
      this.failed.set(false);
      // What is typed stays; a save of an older form is refused.
      if (!this.form.dirty() && !this.form.saving()) this.open(answer);
    } catch (error) {
      console.warn('the kinds of visits did not load', error);
      if (newest()) this.failed.set(true);
    }
  }

  private open(a: ListVisitsResponse): void {
    const kinds = a.kinds.filter((k) => !k.removed).map(({ id, name }) => ({ id, name }));
    this.form.open({ version: a.settingsVersion, kinds, remindAt: a.remindAt });
  }

  protected rename(at: number, name: string): void {
    this.form.set({ kinds: this.form.draft()!.kinds.map((k, i) => (i === at ? { ...k, name } : k)) });
  }

  protected remove(at: number): void {
    this.form.set({ kinds: this.form.draft()!.kinds.filter((_, i) => i !== at) });
  }

  protected add(): void {
    this.form.set({ kinds: [...this.form.draft()!.kinds, { id: '', name: '' }] });
  }

  protected async save(): Promise<void> {
    this.form.tried.set(true);
    this.saved.set('');
    if (this.wrong()) return;
    const done = await this.form.run((d, keyOf) => {
      const settings = {
        expectedVersion: d.version,
        kinds: d.kinds.map((k) => VisitKind.fromPartial({ id: k.id, name: k.name.trim() })),
        remindAt: d.remindAt,
      };
      return this.api.saveSettings(keyOf(settings), settings);
    });
    if (!done) return;
    this.form.close();
    this.saved.set(this.i18n.t('visits.settings.saved'));
    await this.load();
  }

  protected reload(): Promise<void> {
    return this.form.stale.reload(async () => this.open(await this.api.list()));
  }
}
