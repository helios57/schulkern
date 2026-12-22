import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import { I18n, I18nKey, Locale } from '../i18n/i18n';
import { School } from '../school';

/** Each locale's short label and its name in its own language (the same in every dictionary). */
const OPTIONS: readonly { locale: Locale; short: I18nKey; name: I18nKey }[] = [
  { locale: 'de-CH', short: 'shell.lang.short.de-CH', name: 'shell.lang.name.de-CH' },
  { locale: 'fr-CH', short: 'shell.lang.short.fr-CH', name: 'shell.lang.name.fr-CH' },
  { locale: 'it-CH', short: 'shell.lang.short.it-CH', name: 'shell.lang.name.it-CH' },
  { locale: 'en', short: 'shell.lang.short.en', name: 'shell.lang.name.en' },
];

/**
 * The language switch of the Login and Appearance boards: a segment for each language the school offers (DE · FR · IT · EN), each
 * announced with its name in its own language (lang on the button; the visible code stays part of
 * the accessible name, WCAG 2.5.3). It only reports the pick; the page
 * decides whether the choice is local (login) or the person's (appearance).
 */
@Component({
  selector: 'sk-language-switch',
  templateUrl: './language-switch.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LanguageSwitch {
  protected readonly i18n = inject(I18n);
  private readonly school = inject(School);
  /** The languages the school offers (slice 5A.3), live while signed in. */
  protected readonly options = computed(() => OPTIONS.filter((o) => this.school.locales().includes(o.locale)));

  /** The locale shown as chosen. */
  readonly current = input.required<Locale>();
  /** The data-e2e prefix of the buttons: "<prefix>.<locale>". */
  readonly prefix = input.required<string>();
  /** The group's name, unless a visible label names it (labelledBy). */
  readonly label = input('');
  readonly labelledBy = input('');
  readonly picked = output<Locale>();
}
