import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import type { LetterFamily, ListDateLettersResponse } from '../../../gen/schulkern/core/v1/dates';
import { PeopleSearch } from '../lists/people-search';
import { ListSearch } from '../lists/search';
import { BackLink } from '../back-link';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { numericDate, parseDate, value } from '../people/labels';
import { SessionStore } from '../rpc/session.store';
import { DatesApi } from './dates.api';
import { order } from './words';

/**
 * *Brief mit den Terminen* (board DateLetters; REQ-CUST-COMM-022; UJ-17.S148): which family has received the letter of the school year and when. The list
 * begins with those who have not, so nobody is forgotten; the day of the ticks is typed once and stays.
 */
@Component({
  selector: 'sk-date-letters-page',
  imports: [BackLink, Button, DateDots, Field, Icon, Input, PeopleSearch, RouterLink],
  template: `
    <header class="sk-pagehead">
      <div class="sk-vstack sk-vstack--tight">
        <a
          sk-back
          skButton
          variant="ghost"
          [type]="null"
          class="sk-btn--flush sk-self-start"
          routerLink="/dates"
          data-e2e="letters.back"
          >{{ i18n.t('dates.title') }}</a
        >
        <h1 class="sk-h1 sk-m0">{{ i18n.t('dates.letters.title') }}</h1>
        <p class="sk-sm sk-muted sk-m0 sk-dt-lead">{{ i18n.t('dates.letters.lead') }}</p>
      </div>
    </header>
    @if (failed()) {
      <p class="sk-error" role="alert" data-e2e="letters.failed">{{ i18n.t('dates.failed') }}</p>
    }
    @if (state(); as s) {
      <div class="sk-dt-tools">
        <a
          skButton
          [type]="null"
          routerLink="/dates/letters/view"
          [queryParams]="{ year: yearId() || s.yearId }"
          data-e2e="letters.view"
          ><sk-icon name="mail" />{{ i18n.t('dates.letter.view') }}</a
        >
        @if (s.years.length > 1) {
          <sk-field class="sk-place-pick" [label]="i18n.t('dates.year')">
            <select skInput (change)="yearId.set(value($event))" data-e2e="letters.year">
              @for (y of s.years; track y.id) {
                <option [value]="y.id" [selected]="y.id === s.yearId">{{ y.name }}</option>
              }
            </select>
          </sk-field>
        }
        <sk-field class="sk-place-pick" [label]="i18n.t('dates.letters.day')" [error]="dayWrong()">
          <input
            skInput
            skDate
            class="sk-num"
            type="text"
            inputmode="numeric"
            autocomplete="off"
            [value]="day()"
            (input)="day.set(value($event))"
            data-e2e="letters.day"
          />
        </sk-field>
      </div>
      <div class="sk-seg sk-seg--wrap" role="group" [attr.aria-label]="i18n.t('dates.letters.show')">
        <button [attr.aria-pressed]="!done()" (click)="done.set(false)" data-e2e="letters.open">
          {{ i18n.t('dates.letters.open', { n: open().length }) }}
        </button>
        <button [attr.aria-pressed]="done()" (click)="done.set(true)" data-e2e="letters.done">
          {{ i18n.t('dates.letters.done', { n: received().length }) }}
        </button>
      </div>
      <sk-people-search [search]="search" [shown]="shown().length" [of]="of()" />
      <p class="sk-vh" role="status" data-e2e="letters.said">{{ said() }}</p>
      <ul class="sk-dt-list sk-dt-narrow">
        @for (f of shown(); track f.guardianIds.join() || f.children[0]!.id) {
          <li class="sk-card sk-dt-kind" data-e2e="letter">
            <div class="sk-grow sk-min0">
              @for (c of f.children; track c.id) {
                <span class="sk-block" data-e2e="letter.child"
                  ><span class="sk-strong">{{ c.name }}</span
                  ><span class="sk-muted"> · {{ c.className }}</span></span
                >
              }
              <span class="sk-sm sk-muted sk-block" data-e2e="letter.guardians">{{ f.guardians.join(', ') }}</span>
              @if (f.receivedOn) {
                <span class="sk-sm sk-num sk-block" data-e2e="letter.on">{{
                  i18n.t('dates.letters.on', { date: numericDate(f.receivedOn) })
                }}</span>
              }
            </div>
            <a
              skButton
              variant="ghost"
              [type]="null"
              routerLink="/dates/letters/view"
              [queryParams]="{
                year: s.yearId,
                to: f.guardianIds[0],
                child: f.guardianIds[0] ? null : f.children[0]!.id,
              }"
              data-e2e="letter.view"
              >{{ i18n.t('dates.letter.view') }}<span class="sk-vh">: {{ names(f) }}</span></a
            >
            <button
              skButton
              [variant]="f.receivedOn ? 'ghost' : 'default'"
              [disabled]="busy()"
              (click)="tick(f)"
              data-e2e="letter.tick"
            >
              <sk-icon [name]="f.receivedOn ? 'close' : 'check'" />{{
                i18n.t(f.receivedOn ? 'dates.letters.undo' : 'dates.letters.tick')
              }}<span class="sk-vh">: {{ names(f) }}</span>
            </button>
          </li>
        } @empty {
          @if (!search.on()) {
            <li class="sk-card sk-empty" data-e2e="letters.empty">
              {{ i18n.t(done() ? 'dates.letters.none' : 'dates.letters.all') }}
            </li>
          }
        }
      </ul>
    }
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DateLettersPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DatesApi);
  private readonly session = inject(SessionStore);
  protected readonly value = value;
  protected readonly numericDate = numericDate;
  protected readonly search = new ListSearch();

  protected readonly state = signal<ListDateLettersResponse | null>(null);
  protected readonly yearId = signal(inject(ActivatedRoute).snapshot.queryParamMap.get('year') ?? '');
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  protected readonly done = signal(false);
  protected readonly said = signal('');
  protected readonly day = signal(numericDate(this.session.me()?.today));
  protected readonly dayWrong = computed(() => {
    const day = parseDate(this.day());
    return !day || order(day) > order(this.session.me()?.today) ? this.i18n.t('dates.letters.wrongDay') : undefined;
  });
  private readonly found = computed(() =>
    this.search.find(this.state()?.families ?? [], (f) => [
      ...f.children.flatMap((c) => [c.name, c.className]),
      ...f.guardians,
    ]),
  );
  protected readonly open = computed(() => this.found().filter((f) => !f.receivedOn));
  protected readonly received = computed(() => this.found().filter((f) => f.receivedOn));
  protected readonly shown = computed(() => (this.done() ? this.received() : this.open()));
  protected readonly of = computed(
    () => (this.state()?.families ?? []).filter((f) => !!f.receivedOn === this.done()).length,
  );

  constructor() {
    effect(() => {
      this.api.changes();
      this.yearId();
      untracked(() => void this.load().catch(() => this.failed.set(true)));
    });
  }

  private latest = 0;
  private async load(): Promise<void> {
    const call = ++this.latest;
    const answer = await this.api.letters(this.yearId());
    if (call !== this.latest) return;
    this.state.set(answer);
    this.failed.set(false);
  }

  protected names(f: LetterFamily): string {
    const children = f.children.map((c) => c.name).join(', ');
    return f.guardians.length > 0 ? `${f.guardians.join(', ')} (${children})` : children;
  }

  /** Notes the day for this letter, or takes it back. */
  protected async tick(f: LetterFamily): Promise<void> {
    if (this.busy() || (!f.receivedOn && this.dayWrong())) return;
    this.busy.set(true);
    try {
      await this.api.setLetter(this.state()!.yearId, f, f.receivedOn ? undefined : parseDate(this.day()));
      await this.load();
      this.said.set(this.i18n.t('dates.savedOne', { title: this.names(f) }));
    } catch (error) {
      console.warn('the letter was not noted', error);
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
