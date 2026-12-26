import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { GrpcStatus } from 'nggorpc';
import { AllowedAnswer, AllowedTopic, ListAllowedResponse } from '../../../gen/schulkern/core/v1/permissions';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { refused } from '../family-form/form.api';
import { I18n } from '../i18n/i18n';
import { PeopleSearch } from '../lists/people-search';
import { PeopleTabs } from '../lists/people-tabs';
import { PlaceChoice, PlaceFilter, placeLine, shownChoice } from '../lists/place-filter';
import { ListSearch } from '../lists/search';
import { numericDate, value, zurichDay } from '../people/labels';
import { saveFile } from '../save-file';
import { WayBack } from '../way-back';
import { PermissionsApi, choiceName, choices, topicName } from './permissions.api';

/** The answers to filter by, beside the places of the answers themselves. */
const OPEN = 'open';
const WITHDRAWN = 'withdrawn';

/** How many answers go to the server at once (TakeOverPermissions takes no more). */
const PORTION = 500;

/** Whether an answer is the chosen one. */
function fits(answer: AllowedAnswer, wanted: string): boolean {
  if (wanted === '') return true;
  if (wanted === OPEN) return answer.choice === undefined;
  if (wanted === WITHDRAWN) return answer.withdrawalReported;
  return `${answer.choice}` === wanted;
}

/**
 * *Was ist erlaubt* (boards Allowed, AllowedPhone; slice 9B.20; REQ-CUST-GOV-084; UJ-17.S196, S197): what the families allow, for the team, never who said no, with
 * the filters and as a printout; for the office what waits to be taken over. Live.
 */
@Component({
  selector: 'sk-allowed',
  imports: [Button, Chip, Field, Icon, Input, PeopleSearch, PeopleTabs, PlaceFilter],
  templateUrl: './allowed.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AllowedPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PermissionsApi);
  private readonly document = inject(DOCUMENT);
  protected readonly value = value;
  protected readonly search = new ListSearch();
  protected readonly nameOf = (topic: AllowedTopic) => topicName(this.i18n, topic);
  protected readonly OPEN = OPEN;
  protected readonly WITHDRAWN = WITHDRAWN;

  protected readonly list = signal<ListAllowedResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly choice = signal<PlaceChoice>({ siteId: '', levelId: '' });
  protected readonly topicId = signal('');
  protected readonly wanted = signal('');
  protected readonly busy = signal(false);
  protected readonly note = signal('');
  protected readonly problem = signal('');
  private takeKey = { ids: '', key: '' };
  private latest = 0;

  private readonly place = computed(() => {
    const l = this.list();
    return shownChoice(this.choice(), l?.sites ?? [], l?.levels ?? [], l?.children ?? []);
  });
  protected readonly topic = computed(() => this.list()?.topics.find((t) => t.id === this.topicId()));
  /** The answers of the chosen topic to filter by. */
  protected readonly answers = computed(() => {
    const topic = this.topic();
    return topic ? choices(this.i18n, topic).map((name, i) => ({ id: `${i}`, name })) : [];
  });
  /** An answer of one topic says nothing about another. */
  private readonly answer = computed(() => {
    const wanted = this.wanted();
    return /^\d/.test(wanted) && !this.answers().some((a) => a.id === wanted) ? '' : wanted;
  });
  private readonly topics = computed(() => {
    const topic = this.topic();
    return topic ? [topic] : (this.list()?.topics ?? []);
  });
  private readonly here = computed(() => {
    const { siteId, levelId } = this.place();
    const topics = new Map(this.topics().map((t) => [t.id, t] as const));
    return (this.list()?.children ?? [])
      .filter((c) => (!siteId || c.siteId === siteId) && (!levelId || c.levelId === levelId))
      .map((child) => ({
        child,
        answers: child.answers
          .filter((a) => topics.has(a.topicId))
          .map((a) => ({ answer: a, topic: topics.get(a.topicId)! })),
      }))
      .filter((r) => r.answers.some((a) => fits(a.answer, this.answer())));
  });
  protected readonly of = computed(() => this.here().length);
  protected readonly rows = computed(() =>
    this.search
      .find(this.here(), (r) => [r.child.firstName, r.child.lastName, r.child.className])
      .map((r) => ({
        id: r.child.studentId,
        name: `${r.child.firstName} ${r.child.lastName}`,
        className: [
          r.child.className,
          r.child.comesOn ? this.i18n.t('permissions.comesOn', { date: numericDate(r.child.comesOn) }) : '',
        ]
          .filter(Boolean)
          .join(' · '),
        answers: r.answers.map((a) => ({
          id: a.topic.id,
          topic: topicName(this.i18n, a.topic),
          text: choiceName(this.i18n, a.topic, a.answer.choice),
          tone: this.tone(a.topic, a.answer),
          icon: this.icon(a.topic, a.answer),
          withdrawn: a.answer.withdrawalReported,
        })),
      })),
  );
  protected readonly requests = computed(() => {
    const l = this.list();
    return (l?.requests ?? []).map((request) => {
      const topic = l?.topics.find((t) => t.id === request.topicId);
      const say = (choice: number | undefined) => choiceName(this.i18n, topic, choice);
      return {
        request,
        topic: topicName(this.i18n, topic),
        says: this.i18n.t('permissions.request.says', { name: request.byName, answer: say(request.choice) }),
        meta: [request.className, zurichDay(request.at)].filter(Boolean).join(' · '),
        effect:
          request.after === undefined
            ? this.i18n.t('permissions.request.missing')
            : request.after === request.before
              ? this.i18n.t('permissions.request.same', { answer: say(request.after) })
              : this.i18n.t('permissions.request.effect', { before: say(request.before), after: say(request.after) }),
        withdrawal: request.before !== undefined && request.choice < request.before,
      };
    });
  });

  constructor() {
    const back = inject(WayBack);
    back.keep('search', this.search.text);
    back.keep('place', this.choice);
    back.keep('topic', this.topicId);
    back.keep('answer', this.wanted);
    effect(() => {
      this.api.changed();
      untracked(() => void this.load());
    });
  }

  private tone(topic: AllowedTopic, a: AllowedAnswer): 'neutral' | 'ok' | 'danger' {
    if (a.choice === undefined) return 'neutral';
    if (a.choice === 0) return 'danger';
    return a.choice === (topic.photo ? 1 : topic.options.length - 1) ? 'ok' : 'neutral';
  }

  private icon(topic: AllowedTopic, a: AllowedAnswer): 'minus' | 'check' | 'close' | 'info' {
    if (a.choice === undefined) return 'minus';
    if (a.choice === 0) return 'close';
    return this.tone(topic, a) === 'ok' ? 'check' : 'info';
  }

  protected async load(): Promise<void> {
    const mine = ++this.latest;
    try {
      const list = await this.api.allowed();
      if (mine !== this.latest) return;
      this.list.set(list);
      this.failed.set(false);
    } catch (error) {
      console.warn('what is allowed did not load', error);
      if (mine === this.latest) this.failed.set(true);
    }
  }

  protected all(): string[] {
    return this.requests().map((r) => r.request.id);
  }

  protected async takeOver(ids: readonly string[]): Promise<void> {
    if (this.busy() || ids.length === 0) return;
    this.start();
    let done = 0;
    try {
      // The server takes a limited number at once: many go one portion after the other.
      while (done < ids.length) {
        const portion = ids.slice(done, done + PORTION);
        if (this.takeKey.ids !== portion.join()) this.takeKey = { ids: portion.join(), key: crypto.randomUUID() };
        await this.api.takeOver(this.takeKey.key, portion);
        this.takeKey = { ids: '', key: '' };
        done += portion.length;
      }
      await this.load();
      this.note.set(this.i18n.t(ids.length === 1 ? 'permissions.taken.one' : 'permissions.taken', { n: ids.length }));
    } catch (error) {
      console.warn('the answers were not taken over', error);
      const gone = refused(error, GrpcStatus.FAILED_PRECONDITION);
      if (gone || done > 0) await this.load();
      this.problem.set(
        done > 0
          ? this.i18n.t('permissions.taken.part', { n: done, of: ids.length })
          : this.i18n.t(gone ? 'permissions.gone' : 'permissions.failed'),
      );
    } finally {
      this.busy.set(false);
    }
  }

  protected async pdf(): Promise<void> {
    const l = this.list();
    if (!l || this.busy() || this.rows().length === 0) return;
    this.start();
    const answer = this.answer();
    const narrowed = [
      placeLine(this.i18n, this.place(), l),
      answer === OPEN
        ? this.i18n.t('permissions.open')
        : answer === WITHDRAWN
          ? this.i18n.t('permissions.withdrawn')
          : (this.answers().find((a) => a.id === answer)?.name ?? ''),
      this.search.said(),
    ]
      .filter(Boolean)
      .join(' · ');
    try {
      const students = this.rows().map((r) => r.id);
      const topics = this.topics().map((t) => t.id);
      saveFile(this.document, await this.api.pdf(students, topics, narrowed));
    } catch (error) {
      console.warn('what is allowed was not printed', error);
      this.problem.set(this.i18n.t('permissions.notPrinted'));
    } finally {
      this.busy.set(false);
    }
  }

  private start(): void {
    this.busy.set(true);
    this.note.set('');
    this.problem.set('');
  }
}
