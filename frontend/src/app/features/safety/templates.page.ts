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
import { BroadcastTemplate } from '../../../gen/schulkern/safety/v1/templates';
import { Leave, LeaveQuestion } from '../../core/leave';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { languageKey, value } from '../../core/people/labels';
import { newestOf } from '../../core/rpc/live-api';
import { EditState } from '../../core/settings/edit-state';
import { SaveNote } from '../../core/settings/save-note';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { TemplateDraft, TextDraft, checkTemplate, missing, templateDraft } from './template-form';
import { TemplatesApi } from './templates.api';

/**
 * *Vorlagen für Rundmeldungen* in the settings (board BroadcastTemplates; slice 6C.0, UJ-09.S70, E70): the prepared texts of an urgent
 * message in the languages of the school. A language without a text is a warning; its readers get the default language.
 */
@Component({
  selector: 'sk-broadcast-templates',
  imports: [Button, Chip, Field, Icon, Input, LeaveQuestion, RouterLink, SaveNote],
  providers: [Leave],
  templateUrl: './templates.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class BroadcastTemplatesPage {
  private readonly leave = inject(Leave);
  protected readonly i18n = inject(I18n);
  private readonly api = inject(TemplatesApi);
  protected readonly value = value;

  protected readonly templates = signal<readonly BroadcastTemplate[] | undefined>(undefined);
  protected readonly locales = signal<readonly string[]>([]);
  protected readonly defaultLocale = signal('');
  protected readonly failed = signal(false);
  protected readonly form = new EditState<TemplateDraft>();
  protected readonly removing = signal(false);
  protected readonly saved = signal('');

  protected readonly errors = computed(() => {
    const d = this.form.draft();
    return d && this.form.tried() ? checkTemplate(d, this.defaultLocale()).errors : { title: {}, body: {} };
  });
  protected readonly nameError = computed(() =>
    this.form.refusal() === 'name_taken' ? this.i18n.t('safety.error.nameTaken') : this.text(this.errors().name),
  );
  protected readonly note = computed(() => {
    const stale = this.form.stale.text();
    if (stale) return this.i18n.t(stale);
    const d = this.form.draft();
    if (this.nameError() || (d && this.form.tried() && !checkTemplate(d, this.defaultLocale()).template))
      return this.i18n.t('settings.error.entry');
    return this.form.refusal() ? this.i18n.t('settings.error.save') : '';
  });
  /** The languages of the draft that have no text yet, by name. */
  protected readonly gaps = computed(() => {
    const d = this.form.draft();
    if (!d) return '';
    const written = Object.entries(d.texts)
      .filter(([, x]) => x.title.trim() !== '' && x.body.trim() !== '')
      .map(([locale]) => ({ locale }));
    return this.names(missing(this.locales(), written));
  });

  /** The guard of the route. */
  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  constructor() {
    inject(DestroyRef).onDestroy(this.leave.watch(this.form));
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  private readonly loads = newestOf();

  private async load(): Promise<void> {
    const newest = this.loads();
    try {
      const answer = await this.api.list();
      if (!newest()) return;
      this.locales.set(answer.locales);
      this.defaultLocale.set(answer.defaultLocale);
      this.templates.set(answer.templates);
      this.failed.set(false);
    } catch (error) {
      console.warn('the templates did not load', error);
      if (newest()) this.failed.set(true);
    }
  }

  protected text(key: I18nKey | undefined): string {
    return key ? this.i18n.t(key) : '';
  }

  protected language(locale: string): string {
    return this.i18n.t(languageKey(locale));
  }

  private names(locales: readonly string[]): string {
    return locales.map((l) => this.language(l)).join(', ');
  }

  protected gapsOf(t: BroadcastTemplate): string {
    return this.names(missing(this.locales(), t.texts));
  }

  /** The text of the default language, which stands for the template in the list. */
  protected main(t: BroadcastTemplate): TextDraft | undefined {
    return t.texts.find((x) => x.locale === this.defaultLocale()) ?? t.texts[0];
  }

  protected edit(t?: BroadcastTemplate): void {
    this.saved.set('');
    this.removing.set(false);
    this.form.open(templateDraft(this.locales(), t));
  }

  protected close(): void {
    this.removing.set(false);
    this.form.close();
  }

  protected setText(locale: string, patch: Partial<TextDraft>): void {
    const texts = this.form.draft()!.texts;
    this.form.set({ texts: { ...texts, [locale]: { ...texts[locale]!, ...patch } } });
  }

  protected async save(): Promise<void> {
    this.form.tried.set(true);
    const draft = this.form.draft();
    const template = draft && checkTemplate(draft, this.defaultLocale()).template;
    if (!template) return;
    if (await this.form.run(async (_, keyOf) => void (await this.api.save(keyOf({ template }), template))))
      await this.finish('safety.saved');
  }

  protected async remove(): Promise<void> {
    const draft = this.form.draft();
    const template = this.templates()?.find((t) => t.id === draft?.id);
    if (!template || !draft) return;
    const opened = { ...template, version: draft.version };
    if (await this.form.run(async (_, keyOf) => void (await this.api.remove(keyOf({ remove: opened }), opened))))
      await this.finish('safety.removed');
  }

  private async finish(key: I18nKey): Promise<void> {
    this.close();
    this.saved.set(this.i18n.t(key));
    await this.load();
  }

  protected reload(): Promise<void> {
    const id = this.form.draft()?.id;
    return this.form.stale.reload(async () => {
      const answer = await this.api.list();
      this.templates.set(answer.templates);
      const now = answer.templates.find((t) => t.id === id);
      if (now) this.edit(now);
      else this.close();
    });
  }
}
