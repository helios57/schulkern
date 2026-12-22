import { ChangeDetectionStrategy, Component, effect, inject, input, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { ContactPerson, GetContactPersonsResponse } from '../../../gen/schulkern/core/v1/lists';
import { Field, Input } from '../../ui/field';
import { I18n } from '../i18n/i18n';
import { ListsApi } from '../lists/lists.api';
import { formatPhone } from './contact';
import { value } from './labels';

/**
 * *Bezugspersonen* on a child's page in the office (board PersonDetail; REQ-CUST-GOV-051; UJ-17.S122): everybody the school calls, in the order of
 * the telephone list. The office says what a guardian is to the child; the emergency contacts and their roles are the parents'.
 */
@Component({
  selector: 'sk-contact-persons',
  imports: [Field, Input, RouterLink],
  template: `
    <section class="sk-card sk-vstack" aria-labelledby="pd-persons" data-e2e="people.persons">
      <h2 class="sk-h3 sk-m0" id="pd-persons">{{ i18n.t('lists.persons.title') }}</h2>
      <p class="sk-sm sk-muted sk-m0">{{ i18n.t('lists.persons.lead') }}</p>
      @if (failed()) {
        <p class="sk-error sk-m0" role="alert" data-e2e="people.persons.failed">{{ i18n.t('lists.persons.failed') }}</p>
      }
      @if (data(); as d) {
        <ol class="sk-pd-list">
          @for (p of d.persons; track p.id) {
            <li class="sk-pd-box" data-e2e="people.person">
              <span class="sk-strong sk-block sk-wrap-anywhere" data-e2e="people.persons.name"
                >{{ p.firstName }} {{ p.lastName }}</span
              >
              <span class="sk-xs sk-muted sk-num sk-block">{{ facts(p) }}</span>
              @if (p.guardian) {
                <sk-field [label]="i18n.t('lists.persons.role')">
                  <select skInput [disabled]="busy()" (change)="set(p, value($event))" data-e2e="people.persons.role">
                    <option value="" [selected]="p.roleId === ''">{{ i18n.t('lists.persons.noRole') }}</option>
                    @for (r of d.roles; track r.id) {
                      <option [value]="r.id" [selected]="p.roleId === r.id">{{ r.name }}</option>
                    }
                  </select>
                </sk-field>
              } @else {
                <span class="sk-sm" data-e2e="people.persons.words">{{
                  p.role || i18n.t('lists.persons.noRole')
                }}</span>
              }
            </li>
          } @empty {
            <li class="sk-sm sk-muted">{{ i18n.t('lists.persons.none') }}</li>
          }
        </ol>
      }
      <a class="sk-pd-link" routerLink="/lists/roles" data-e2e="people.persons.roles">{{
        i18n.t('lists.roles.title')
      }}</a>
    </section>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ContactPersons {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ListsApi);
  protected readonly value = value;

  readonly studentId = input.required<string>();
  protected readonly data = signal<GetContactPersonsResponse | null>(null);
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  private latest = 0;

  constructor() {
    effect(() => {
      this.api.changes();
      const id = this.studentId();
      untracked(() => void this.load(id));
    });
  }

  private async load(id: string): Promise<void> {
    const call = ++this.latest;
    try {
      const data = await this.api.persons(id);
      if (call === this.latest) this.data.set(data);
    } catch (error) {
      console.warn('the contact persons did not load', error);
      if (call === this.latest) this.failed.set(true);
    }
  }

  protected facts(p: ContactPerson): string {
    return [p.noCustody ? this.i18n.t('lists.noCustody') : '', ...p.phones.map((n) => formatPhone(n.number)), p.email]
      .filter(Boolean)
      .join(' · ');
  }

  protected async set(p: ContactPerson, roleId: string): Promise<void> {
    const id = this.studentId();
    this.busy.set(true);
    this.failed.set(false);
    try {
      await this.api.setGuardianRole(id, p.id, roleId);
    } catch (error) {
      console.warn('the role was not saved', error);
      this.failed.set(true);
    }
    // Also after a refusal: the select shows what is stored, and a role that is gone is no choice any more.
    await this.load(id);
    this.busy.set(false);
  }
}
