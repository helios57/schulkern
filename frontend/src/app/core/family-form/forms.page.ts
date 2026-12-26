import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import type { FamilyFormState } from '../../../gen/schulkern/core/v1/family_form';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { numericDate, zurichDay } from '../people/labels';
import { FormApi } from './form.api';

/** *Organisatorisches* for the family (board FamilyForms; slice 9B.18; UJ-17.S161): the children of a guardian, each with where her form stands. Live. */
@Component({
  selector: 'sk-family-forms-page',
  imports: [Icon, RouterLink],
  template: `
    <header class="sk-pagehead">
      <h1 class="sk-h1">{{ i18n.t('form.title') }}</h1>
    </header>
    <p class="sk-m0">{{ i18n.t('form.list.lead') }}</p>
    @if (failed()) {
      <p class="sk-error sk-m0" role="alert" data-e2e="forms.failed">{{ i18n.t('form.failed') }}</p>
    }
    @if (rows(); as list) {
      <ul class="sk-ff-list" data-e2e="forms">
        @for (r of list; track r.id) {
          <li>
            <a class="sk-row" [routerLink]="['/family-form', r.id]" data-e2e="forms.child">
              <span class="sk-grow sk-min0">
                <span class="sk-strong sk-block">{{ r.name }}</span>
                @if (r.deadline) {
                  <span class="sk-sm sk-num sk-block" data-e2e="forms.deadline">{{ r.deadline }}</span>
                }
                @for (line of r.lines; track line) {
                  <span class="sk-xs sk-muted sk-num sk-block" data-e2e="forms.state">{{ line }}</span>
                }
              </span>
              <sk-icon name="chevron" />
            </a>
          </li>
        } @empty {
          <li class="sk-empty" data-e2e="forms.none">{{ i18n.t('form.list.none') }}</li>
        }
      </ul>
    }
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FamilyFormsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(FormApi);
  private readonly forms = signal<readonly FamilyFormState[] | undefined>(undefined);
  protected readonly failed = signal(false);
  private latest = 0;

  protected readonly rows = computed(() =>
    this.forms()?.map((f) => ({
      id: f.studentId,
      name: f.firstName,
      deadline: f.deadline ? this.i18n.t('form.deadline', { date: numericDate(f.deadline) }) : '',
      lines: [
        f.confirmedAt
          ? this.i18n.t('form.confirmed.by', { name: f.confirmedByName, date: zurichDay(f.confirmedAt) })
          : this.i18n.t('form.confirmed.never'),
        f.answers > 0 ? this.i18n.t('form.list.answers', { count: f.answers }) : '',
        f.waiting > 0 ? this.i18n.t('form.list.waiting', { count: f.waiting }) : '',
      ].filter(Boolean),
    })),
  );

  constructor() {
    effect(() => {
      this.api.changed();
      untracked(() => void this.load());
    });
  }

  private async load(): Promise<void> {
    const mine = ++this.latest;
    try {
      const forms = await this.api.forms();
      if (mine !== this.latest) return;
      this.forms.set(forms);
      this.failed.set(false);
    } catch (error) {
      console.warn('the forms did not load', error);
      if (mine === this.latest) this.failed.set(true);
    }
  }
}
