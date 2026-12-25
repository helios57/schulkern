import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { MissingCase } from '../../../gen/schulkern/safety/v1/missing';
import { I18n } from '../../core/i18n/i18n';
import { afterText, stateText } from './missing-text';

/**
 * The open cases of one alarm in one box (boards Dashboard, MissingCase; UJ-09.S96): how many, after which alarm, and every name, which opens her case. On the
 * page of a case it is folded, so that the page stands below it; nobody leaves it before her case is closed.
 */
@Component({
  selector: 'sk-case-group',
  imports: [RouterLink],
  template: `
    <details #box class="sk-card sk-as-case sk-as-group" [open]="!shown()" data-e2e="missing.group">
      <summary data-e2e="missing.group.title">{{ title() }}</summary>
      @if (waiting(); as text) {
        <p class="sk-m0" data-e2e="missing.group.waiting">{{ text }}</p>
      }
      <ul class="sk-as-names">
        @for (c of cases(); track c.id) {
          <li>
            <a
              [routerLink]="['/missing', c.id]"
              [attr.aria-current]="c.id === shown() ? 'page' : null"
              (click)="fold(box)"
              data-e2e="missing.group.case"
            >
              <strong>{{ i18n.t('missing.name', { name: c.fullName, className: c.className }) }}</strong>
              <span class="sk-sm">{{ state(c) }}</span>
            </a>
          </li>
        }
      </ul>
    </details>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CaseGroup {
  protected readonly i18n = inject(I18n);
  /** The cases of one alarm, at least one. */
  readonly cases = input.required<readonly MissingCase[]>();
  /** The case whose page is open; empty on every other page. */
  readonly shown = input('');

  protected readonly title = computed(() => {
    const n = this.cases().length;
    return this.i18n.t(n === 1 ? 'missing.group.one' : 'missing.group.other', {
      n,
      after: afterText(this.i18n, this.cases()[0]!),
    });
  });
  protected readonly waiting = computed(() => {
    const n = this.cases().filter((c) => c.parentsWait && !c.nobodyReached).length;
    if (n === 0) return '';
    return this.i18n.t(n === 1 ? 'missing.group.waiting.one' : 'missing.group.waiting.other', { n });
  });
  protected state(c: MissingCase): string {
    return stateText(this.i18n, c);
  }

  /** She opened a name on the page of another case: the box makes room for the page again. */
  protected fold(box: HTMLDetailsElement): void {
    if (this.shown()) box.open = false;
  }
}
