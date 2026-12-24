import { ChangeDetectionStrategy, Component, effect, inject, input, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { ContactPerson, GetContactPersonsResponse } from '../../../gen/schulkern/core/v1/lists';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { oneAtATime } from '../lists/kept-choice';
import { ListsApi } from '../lists/lists.api';
import { formatPhone } from './contact';
import { value } from './labels';

/**
 * *Bezugspersonen* on a child's page in the office (board PersonDetail; REQ-CUST-GOV-051; UJ-17.S122): everybody the school calls, in the order of
 * the telephone list. The office says what a guardian is to the child; the emergency contacts and their roles are the parents'.
 */
@Component({
  selector: 'sk-contact-persons',
  imports: [Button, Chip, Field, Icon, Input, RouterLink],
  template: `
    <section class="sk-card sk-vstack" aria-labelledby="pd-persons" data-e2e="people.persons">
      <h2 class="sk-h3 sk-m0" id="pd-persons">{{ i18n.t('lists.persons.title') }}</h2>
      <p class="sk-sm sk-muted sk-m0">{{ i18n.t('lists.persons.lead') }}</p>
      @if (failed()) {
        <p class="sk-error sk-m0" role="alert" data-e2e="people.persons.failed">{{ i18n.t('lists.persons.failed') }}</p>
      }
      @if (notLoaded()) {
        <p class="sk-error sk-m0" role="alert" data-e2e="people.persons.notLoaded">
          {{ i18n.t('lists.persons.loadFailed') }}
        </p>
      }
      @if (data(); as d) {
        @for (n of d.notTo; track n) {
          <div>
            <span skChip tone="danger" data-e2e="people.persons.notTo"
              ><sk-icon name="alert" />{{ i18n.t('lists.notTo', { name: n }) }}</span
            >
          </div>
        }
        <ol class="sk-pd-list">
          @for (p of d.persons; track p.id) {
            <li class="sk-pd-box" data-e2e="people.person">
              <span class="sk-strong sk-block sk-wrap-anywhere" data-e2e="people.persons.name"
                >{{ p.firstName }} {{ p.lastName }}</span
              >
              <span class="sk-xs sk-muted sk-num sk-block">{{ facts(p) }}</span>
              @if (p.forbidden) {
                <span skChip tone="danger" class="sk-pd-forbidden" data-e2e="people.persons.forbidden"
                  ><sk-icon name="alert" />{{ i18n.t('lists.forbidden') }}</span
                >
              }
              @if (p.guardian) {
                <sk-field [label]="i18n.t('lists.persons.role')">
                  <select skInput [disabled]="busy()" (change)="set(p, $event)" data-e2e="people.persons.role">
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
                @if (p.roleId) {
                  <button
                    skButton
                    variant="ghost"
                    class="sk-btn--flush"
                    [disabled]="busy()"
                    [attr.aria-describedby]="'pd-clear-' + p.id"
                    (click)="clear(p)"
                    data-e2e="people.persons.clear"
                  >
                    {{ i18n.t('lists.persons.clear') }}
                  </button>
                  <span class="sk-xs sk-muted sk-block" [id]="'pd-clear-' + p.id">{{
                    i18n.t('lists.persons.clearNote')
                  }}</span>
                }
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

  readonly studentId = input.required<string>();
  protected readonly data = signal<GetContactPersonsResponse | null>(null);
  /** A change was refused: what stands here is what is stored. */
  protected readonly failed = signal(false);
  protected readonly notLoaded = signal(false);
  protected readonly busy = signal(false);

  /** Reads the persons of the child shown, one load at a time. */
  private readonly load = oneAtATime(async () => {
    const id = this.studentId();
    try {
      const data = await this.api.persons(id);
      if (id !== this.studentId()) return;
      this.data.set(data);
      this.notLoaded.set(false);
    } catch (error) {
      console.warn('the contact persons did not load', error);
      this.notLoaded.set(true);
    }
  });

  constructor() {
    effect(() => {
      this.api.changes();
      this.studentId();
      untracked(() => void this.load());
    });
  }

  protected facts(p: ContactPerson): string {
    return [p.noCustody ? this.i18n.t('lists.noCustody') : '', ...p.phones.map((n) => formatPhone(n.number)), p.email]
      .filter(Boolean)
      .join(' · ');
  }

  protected async set(p: ContactPerson, event: Event): Promise<void> {
    const select = event.target as HTMLSelectElement;
    if (await this.change(() => this.api.setGuardianRole(this.studentId(), p.id, value(event)))) return;
    // Refused: the select shows what is stored, not what was tried.
    select.value = this.data()?.persons.find((x) => x.id === p.id)?.roleId ?? '';
  }

  protected clear(p: ContactPerson): Promise<boolean> {
    return this.change(() => this.api.clearRole(this.studentId(), p.id));
  }

  /** Runs a change and reads the persons again, also after a refusal: a role that is gone is no choice any more. */
  private async change(call: () => Promise<void>): Promise<boolean> {
    this.busy.set(true);
    this.failed.set(false);
    let done = true;
    try {
      await call();
    } catch (error) {
      console.warn('the role was not saved', error);
      this.failed.set(true);
      done = false;
    }
    await this.load();
    this.busy.set(false);
    return done;
  }
}
