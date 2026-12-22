import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { EffectLine } from '../../ui/effect-line';
import { I18n } from '../i18n/i18n';
import { SettingsApi } from './settings.api';

/**
 * What switching a sign-in method off does, in the form of the sign-in (slice 5A.3; UJ-01.E11, board SettingsSchool): how many
 * people connected an account of it, that the sign-in link keeps working for them and that they are told. Nothing while no
 * method that somebody uses goes.
 */
@Component({
  selector: 'sk-signin-effect',
  imports: [EffectLine],
  template: `
    @if (text(); as t) {
      <sk-effect-line data-e2e="settings.signin.effect">{{ t }}</sk-effect-line>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SigninEffect {
  private readonly i18n = inject(I18n);
  private readonly api = inject(SettingsApi);
  /** The switches of the form. */
  readonly microsoft = input.required<boolean>();
  readonly google = input.required<boolean>();

  protected readonly text = computed(() => {
    const s = this.api.settings();
    const off = [
      {
        name: this.i18n.t('settings.signin.name.microsoft'),
        people: s?.signIn?.microsoft && !this.microsoft() ? (s.reach?.microsoft ?? 0) : 0,
      },
      {
        name: this.i18n.t('settings.signin.name.google'),
        people: s?.signIn?.google && !this.google() ? (s.reach?.google ?? 0) : 0,
      },
    ].filter((m) => m.people > 0);
    if (off.length === 0) return '';
    const linked = off.map((m) =>
      this.i18n.t(m.people === 1 ? 'settings.signin.effect.one' : 'settings.signin.effect.many', {
        n: m.people,
        name: m.name,
      }),
    );
    const alone = off.reduce((sum, m) => sum + m.people, 0) === 1;
    return [
      ...linked,
      this.i18n.t(alone ? 'settings.signin.effect.then.one' : 'settings.signin.effect.then.many'),
    ].join(' ');
  });
}
