import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import { map } from 'rxjs';
import {
  AnswerPermissionRequest,
  ChildPermission,
  ChildPermissions,
  PermissionAnswer,
} from '../../../gen/schulkern/core/v1/permissions';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { BackLink } from '../back-link';
import { I18n } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { value, zurichDay } from '../people/labels';
import { refused } from '../family-form/form.api';
import { PermissionsApi, choiceName, choices, topicName } from './permissions.api';

/** An answer that is chosen and not sent yet. */
interface Draft {
  readonly choice: number;
  readonly textVersion: number;
  readonly key: string;
}

/** A draft belongs to a child, a topic and, from paper, to whoever signed it. */
const at = (studentId: string, topicId: string) => `${studentId}/${topicId}`;

/**
 * *Einwilligungen* (boards Permissions, PermissionsPhone; slice 9B.20; REQ-CUST-GOV-083, -084; UJ-17.S195, S196, E192): what the school asks, and what a guardian or
 * the child herself answers. An answer holds once the office has taken it over. The office enters here what came back on paper. Live.
 */
@Component({
  selector: 'sk-permissions',
  imports: [BackLink, Button, Chip, Field, Icon, Input, LeaveQuestion, RouterLink],
  providers: [Leave],
  templateUrl: './permissions.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PermissionsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PermissionsApi);
  private readonly leave = inject(Leave);
  protected readonly value = value;
  /** The child whose paper the office enters; '' for the family itself. */
  protected readonly paperOf = toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')), {
    requireSync: true,
  });

  protected readonly children = signal<readonly ChildPermissions[] | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly missing = signal(false);
  protected readonly drafts = signal<Readonly<Record<string, Draft>>>({});
  protected readonly saving = signal('');
  protected readonly problems = signal<Readonly<Record<string, string>>>({});
  protected readonly saved = signal<Readonly<Record<string, boolean>>>({});
  /** From paper: whose it is ('' the child herself, undefined not chosen yet) and where it lies. */
  protected readonly person = signal<string | undefined>(undefined);
  protected readonly note = signal('');
  protected readonly noteMissing = signal(false);
  private latest = 0;

  protected readonly rows = computed(() =>
    (this.children() ?? []).map((child) => ({
      child,
      title: child.self ? this.i18n.t('permissions.own') : child.name,
      mayTakeBack: child.left && (!!this.paperOf() || child.topics.some((topic) => topic.mayAnswer)),
      topics: child.topics.map((topic) => this.row(child, topic)),
    })),
  );
  protected readonly people = computed(() => this.children()?.[0]?.people ?? []);

  constructor() {
    let shown: string | undefined;
    effect(() => {
      const change = this.api.changed();
      const id = this.paperOf();
      untracked(() => {
        if (shown !== id) {
          shown = id;
          this.children.set(undefined);
          this.drafts.set({});
          this.person.set(undefined);
        } else if (change?.studentId && !this.children()?.some((c) => c.studentId === change.studentId)) return;
        void this.load();
      });
    });
    this.leave.watch({ dirty: () => Object.keys(this.drafts()).length > 0, discard: () => this.drafts.set({}) });
  }

  mayLeave(): boolean | Promise<boolean> {
    return this.leave.mayLeave();
  }

  private row(child: ChildPermissions, topic: ChildPermission) {
    const id = at(child.studentId, topic.topicId);
    const own = this.answerOf(topic);
    const draft = this.drafts()[id];
    const waiting = topic.answers.filter((a) => a.waiting);
    return {
      id,
      topic,
      name: topicName(this.i18n, topic),
      choices: choices(this.i18n, topic)
        .map((name, choice) => ({ name, choice }))
        .filter((c) => !child.left || c.choice <= this.most(topic)),
      chosen: draft?.choice ?? own?.choice,
      draft,
      canAnswer: this.paperOf() ? this.person() !== undefined && this.asks(topic) : topic.mayAnswer,
      /** The child does not read what holds: of the others she learns nothing. */
      holds: child.self ? '' : choiceName(this.i18n, topic, topic.choice),
      open: topic.choice === undefined,
      withdrawn: !child.self && waiting.some((a) => topic.choice !== undefined && a.choice < topic.choice),
      again: !!own && !own.waiting && !own.holds,
      answers: topic.answers.map((a) => this.line(child, topic, a)),
      problem: this.problems()[id] ?? '',
      // What the answer comes to follows the page: it waits until the office has taken it over.
      saved: this.saved()[id] ? this.i18n.t(own?.waiting ? 'permissions.saved.waits' : 'permissions.saved') : '',
    };
  }

  /** Whether the person of the paper answers this topic: the child only where her level asks her. */
  private asks(topic: ChildPermission): boolean {
    return this.person() !== '' || topic.childAnswers;
  }

  /** The most that whoever answers may still say about a child who has left: what she said and still counts, or the more careful answer that waits, else no. */
  private most(topic: ChildPermission): number {
    const said = this.answersOf(topic);
    const own = said.find((a) => a.holds)?.choice ?? 0;
    return Math.min(own, said.find((a) => a.waiting)?.choice ?? own);
  }

  private answersOf(topic: ChildPermission): PermissionAnswer[] {
    return topic.answers.filter((a) => (this.paperOf() ? a.userId === this.person() : a.own));
  }

  private answerOf(topic: ChildPermission): PermissionAnswer | undefined {
    const mine = this.answersOf(topic);
    return mine.find((a) => a.waiting) ?? mine[0];
  }

  private line(child: ChildPermissions, topic: ChildPermission, a: PermissionAnswer) {
    const name = a.own ? this.i18n.t('permissions.you') : a.userId ? a.name : child.firstName;
    return {
      waiting: a.waiting,
      old: !a.waiting && !a.holds,
      text: [
        `${name}: ${choiceName(this.i18n, topic, a.choice)}`,
        zurichDay(a.at),
        a.enteredByName ? this.i18n.t('permissions.entered', { name: a.enteredByName }) : '',
      ]
        .filter(Boolean)
        .join(' · '),
    };
  }

  protected async load(): Promise<void> {
    const mine = ++this.latest;
    try {
      const children = await this.api.permissions(this.paperOf());
      if (mine !== this.latest) return;
      this.children.set(children);
      this.failed.set(false);
      this.missing.set(false);
    } catch (error) {
      if (mine !== this.latest) return;
      if (refused(error, GrpcStatus.PERMISSION_DENIED)) {
        this.children.set(undefined);
        this.missing.set(true);
        return;
      }
      console.warn('the permissions did not load', error);
      this.failed.set(true);
    }
  }

  protected choosePerson(userId: string): void {
    this.person.set(userId === '-' ? undefined : userId === 'child' ? '' : userId);
    this.drafts.set({});
    this.problems.set({});
    this.saved.set({});
  }

  protected typeNote(text: string): void {
    this.note.set(text);
    this.noteMissing.set(false);
    // Another note is another command.
    this.drafts.update((all) =>
      Object.fromEntries(Object.entries(all).map(([id, d]) => [id, { ...d, key: crypto.randomUUID() }])),
    );
  }

  protected choose(id: string, topic: ChildPermission, choice: number): void {
    this.problems.update((p) => ({ ...p, [id]: '' }));
    this.saved.update((s) => ({ ...s, [id]: false }));
    this.drafts.update((d) => ({
      ...d,
      [id]: { choice, textVersion: topic.textVersion, key: crypto.randomUUID() },
    }));
  }

  protected cancel(id: string): void {
    this.drafts.update((d) => Object.fromEntries(Object.entries(d).filter(([k]) => k !== id)));
    this.problems.update((p) => ({ ...p, [id]: '' }));
  }

  protected async save(child: ChildPermissions, topic: ChildPermission): Promise<void> {
    const id = at(child.studentId, topic.topicId);
    const draft = this.drafts()[id];
    if (!draft || this.saving()) return;
    const paper = !!this.paperOf();
    if (paper && !this.note().trim()) {
      this.noteMissing.set(true);
      return;
    }
    this.saving.set(id);
    this.problems.update((p) => ({ ...p, [id]: '' }));
    try {
      await this.api.answer(
        AnswerPermissionRequest.fromPartial({
          idempotencyKey: draft.key,
          studentId: child.studentId,
          topicId: topic.topicId,
          choice: draft.choice,
          textVersion: draft.textVersion,
          note: paper ? this.note().trim() : '',
          userId: paper ? (this.person() ?? '') : '',
        }),
      );
      // Another answer chosen while this one was on its way stays.
      if (this.drafts()[id]?.key === draft.key) this.cancel(id);
      await this.load();
      this.saved.update((s) => ({ ...s, [id]: true }));
    } catch (error) {
      console.warn('an answer was not saved', error);
      const stale = refused(error, GrpcStatus.ABORTED);
      if (stale) {
        // The school has changed the text: she reads it before she answers.
        this.cancel(id);
        await this.load();
      }
      this.problems.update((p) => ({
        ...p,
        [id]: this.i18n.t(stale ? 'permissions.stale' : 'permissions.failed'),
      }));
    } finally {
      this.saving.set('');
    }
  }
}
