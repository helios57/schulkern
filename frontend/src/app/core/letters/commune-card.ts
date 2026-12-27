import { ChangeDetectionStrategy, Component, effect, inject, input, signal, untracked } from '@angular/core';
import type { GetStudentCommuneResponse } from '../../../gen/schulkern/core/v1/communes';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { cardTexts } from '../lazy-card';
import { value } from '../people/labels';
import { officeView } from '../people/office';
import { SessionStore } from '../rpc/session.store';
import { CommunesApi, communeProblem } from './communes.api';
import { communesDictionary } from './communes.i18n';

/** *Schulgemeinde* on the page of a child (board PersonDetail; slice 9B.50; UJ-19.S54): the office sets it. A school that keeps no communes has no card, like anybody else and whoever is
 * a parent of the child. Live. */
@Component({
  selector: 'sk-commune-card',
  imports: [Button, Field, Icon, Input],
  providers: [CommunesApi],
  template: `
    @if (ready() && data(); as now) {
      @if (now.communes.length > 0) {
        <section class="sk-card sk-vstack" aria-labelledby="cm-card" data-e2e="communeCard">
          <h2 class="sk-h3 sk-m0" id="cm-card">{{ i18n.t('communes.card') }}</h2>
          @if (picked() === undefined) {
            <span class="sk-wrap-anywhere" data-e2e="communeCard.name">{{
              now.name || i18n.t('communes.card.none')
            }}</span>
            <button skButton class="sk-self-start" (click)="open(now)" data-e2e="communeCard.edit">
              <sk-icon name="edit" />{{ i18n.t('communes.edit') }}
            </button>
          } @else {
            <sk-field [label]="i18n.t('communes.card')">
              <select skInput (change)="picked.set(value($event))" data-e2e="communeCard.pick">
                <option value="" [selected]="!picked()">{{ i18n.t('communes.card.none') }}</option>
                @for (c of now.communes; track c.id) {
                  <option [value]="c.id" [selected]="c.id === picked()">{{ c.name }}</option>
                }
              </select>
            </sk-field>
            @if (problem(); as text) {
              <p class="sk-error sk-m0" role="alert" data-e2e="communeCard.failed">{{ text }}</p>
            }
            <div class="sk-actions">
              <button skButton [disabled]="busy()" (click)="picked.set(undefined)">
                {{ i18n.t('communes.cancel') }}
              </button>
              <button skButton variant="primary" [disabled]="busy()" (click)="save()" data-e2e="communeCard.save">
                {{ i18n.t('communes.save') }}
              </button>
            </div>
          }
        </section>
      }
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CommuneCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(CommunesApi);
  private readonly session = inject(SessionStore);
  readonly studentId = input.required<string>();
  protected readonly value = value;
  protected readonly ready = cardTexts(['communes', communesDictionary]);
  protected readonly data = signal<GetStudentCommuneResponse | undefined>(undefined);
  /** The commune in the open form (empty: none); undefined while it is closed. */
  protected readonly picked = signal<string | undefined>(undefined);
  /** The commune the form was opened with. */
  private seen = '';
  protected readonly busy = signal(false);
  protected readonly problem = signal('');
  private latest = 0;

  constructor() {
    let shown = '';
    effect(() => {
      const id = this.studentId();
      const office = officeView(this.session.view());
      this.api.changed();
      untracked(() => {
        if (shown !== id || !office) {
          this.data.set(undefined);
          this.picked.set(undefined);
        }
        shown = id;
        if (office) void this.load(id);
      });
    });
  }

  private async load(studentId: string): Promise<void> {
    const mine = ++this.latest;
    try {
      const answer = await this.api.of(studentId);
      if (mine === this.latest) this.data.set(answer);
    } catch (error) {
      if (mine !== this.latest) return;
      this.data.set(undefined);
      console.warn('the commune of a child did not load', error);
    }
  }

  protected open(now: GetStudentCommuneResponse): void {
    this.seen = now.communeId;
    this.problem.set('');
    this.picked.set(now.communeId);
  }

  protected async save(): Promise<void> {
    const to = this.picked();
    if (to === undefined || this.busy()) return;
    this.busy.set(true);
    this.problem.set('');
    const id = this.studentId();
    try {
      await this.api.set(crypto.randomUUID(), id, to, this.seen);
      this.picked.set(undefined);
      await this.load(id);
    } catch (error) {
      console.warn('the commune of a child was not saved', error);
      await this.load(id);
      this.seen = this.data()?.communeId ?? '';
      this.problem.set(communeProblem(this.i18n, error));
    } finally {
      this.busy.set(false);
    }
  }
}
