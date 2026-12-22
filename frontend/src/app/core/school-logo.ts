import { ChangeDetectionStrategy, Component, booleanAttribute, computed, inject, input } from '@angular/core';
import { School } from './school';

/** The first letters of the first two words of a name, as the printouts draw them (printouts.Initials). */
export function initialsOf(name: string): string {
  return name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((word) => [...word][0]!)
    .join('')
    .toUpperCase();
}

/**
 * The school's mark (slice 5A.1; boards Login, Invite and every shell): its logo, or the initials of its short name
 * while it has none. Decorative: the school's name always stands next to it.
 */
@Component({
  selector: 'sk-school-logo',
  template: `
    @if (shown(); as address) {
      <!-- eslint-disable-next-line @angular-eslint/template/prefer-ngsrc -- one small picture; the directive takes no data: address -->
      <img [src]="address" alt="" />
    } @else {
      {{ initials() }}
    }
  `,
  host: {
    class: 'sk-logo',
    'aria-hidden': 'true',
    '[class.sk-logo--lg]': 'large()',
    '[class.sk-logo--img]': '!!shown()',
  },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SchoolLogo {
  private readonly school = inject(School);
  /** The large mark of the login page. */
  readonly large = input(false, { transform: booleanAttribute });
  /** Another logo than the stored one, for the studio's preview; empty for the initials. */
  readonly src = input<string>();
  protected readonly shown = computed(() => this.src() ?? this.school.logo());
  protected readonly initials = computed(() => initialsOf(this.school.shortName()));
}
