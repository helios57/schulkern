import { NgTemplateOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { NavigationStart, Router, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Subject } from 'rxjs';
import type {
  EmergencyCard,
  HealthStudent,
  OpenEmergencyCardInEmergencyResponse,
} from '../../../gen/schulkern/health/v1/health';
import { deviceNow } from '../../core/browser-clock';
import { zurichTime } from '../../core/format/zurich-time';
import { I18n } from '../../core/i18n/i18n';
import { gradeLabel, value, zurichDateTime } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { BackLink } from '../../core/back-link';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { CallList, CardImportant } from './card-parts';
import { AMBULANCE, matches, refusedWith, studentName } from './health';
import { Change, HealthApi } from './health.api';

/** How many names the search shows at once: enough to choose, few enough for a hand that shakes. */
const SHOWN = 8;

/** How long a tap without a connection holds: after it the page asks before it opens the card, because perhaps nobody looks at it any more. */
const TAP_HOLDS_MS = 120_000;

/**
 * *Notfall* on the phone of a teacher on duty (boards EmergencyCard, EmergencyCardPhone, states *Notfall*; slice 6A.1; UJ-06.S60, E60): 144 first,
 * then the child, then her card without a second factor. The school admins and the guardians are told, and the page says so. When the card does
 * not open the page says what helps instead. Without a connection the page says so and keeps trying for the child she tapped, as long as she stays
 * on it; leaving takes everything back, so the family is never told late about a card that nobody read (UJ-06.E63).
 */
@Component({
  selector: 'sk-emergency-page',
  imports: [Button, CallList, CardImportant, Field, Icon, Input, NgTemplateOutlet, RouterLink, BackLink],
  templateUrl: './emergency.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class EmergencyPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(HealthApi);
  private readonly session = inject(SessionStore);
  protected readonly value = value;
  protected readonly ambulance = AMBULANCE;

  protected readonly students = signal<readonly HealthStudent[] | null>(null);
  protected readonly search = signal('');
  protected readonly off = signal(false);
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  protected readonly connected = this.api.connected;
  protected readonly answer = signal<OpenEmergencyCardInEmergencyResponse | null>(null);
  protected readonly card = computed<EmergencyCard | null>(() => this.answer()?.card ?? null);
  protected readonly name = computed(() => studentName(this.card()?.student));
  protected readonly meta = computed(() => {
    const s = this.card()?.student;
    return [s?.className ? gradeLabel(this.i18n, s.grade) : '', s?.coachName].filter(Boolean).join(' · ');
  });
  protected readonly at = computed(() => zurichDateTime(this.card()?.readAt));
  protected readonly found = computed(() => {
    const search = this.search().trim();
    if (search === '') return [];
    return (this.students() ?? [])
      .filter((s) => matches(studentName(s), search))
      .slice(0, SHOWN)
      .map((s) => ({ student: s, name: studentName(s), grade: gradeLabel(this.i18n, s.grade) }));
  });
  protected readonly logged = computed(() => {
    const a = this.answer();
    const time = a?.card?.readAt ? zurichTime(a.card.readAt.toISOString()) : '';
    const logged = this.i18n.t('health.emergency.logged', { name: this.session.name(), time });
    return a ? `${logged} ${this.told(a)}` : logged;
  });
  /**
   * The children she had tapped before she went on to another one: their families know about it, so she must too. Without an answer the
   * connection broke first, and nobody here can tell whether the card was opened. The page never asks again by itself: if the first call was
   * lost, that would open the card and tell the family now.
   */
  private readonly passed = signal<readonly { id: string; answer?: OpenEmergencyCardInEmergencyResponse }[]>([]);
  /** The child whose card stands on the screen. */
  private readonly read = computed(() => this.card()?.student?.id ?? '');
  protected readonly others = computed(() =>
    this.passed()
      // Not while the page says of that child itself how it stands.
      .filter((p) => p.id !== this.read() && p.id !== this.wanted() && !(this.busy() && p.id === this.shown()))
      .map(({ id, answer }) => {
        const name = studentName(this.students()?.find((x) => x.id === id));
        const text = answer
          ? `${this.i18n.t('health.emergency.also', { name })} ${this.told(answer)}`
          : this.i18n.t('health.emergency.unclear', { name });
        return { id, text, unclear: !answer };
      }),
  );

  /** Who was told of an opened card, and whom to call instead: the page never says that somebody was told who cannot read it. */
  private told(a: OpenEmergencyCardInEmergencyResponse): string {
    const [told, call] = [a.toldNames.join(', '), a.callNames.join(', ')];
    const informed = a.schoolAdminsTold
      ? told
        ? this.i18n.t('health.emergency.told', { told })
        : this.i18n.t('health.emergency.toldAdmins')
      : told
        ? this.i18n.t('health.emergency.toldFamily', { told })
        : this.i18n.t('health.emergency.toldNobody');
    return [
      informed,
      call ? this.i18n.t('health.emergency.callThem', { names: call }) : '',
      !call && !told ? this.i18n.t('health.emergency.callParents') : '',
    ]
      .filter(Boolean)
      .join(' ');
  }

  constructor() {
    effect(() => {
      if (this.connected()) untracked(() => this.list());
      else untracked(() => this.stop.next());
    });
    // The connection is back and she still stands here: the card she tapped for opens.
    effect(() => {
      const id = this.wanted();
      if (!id || !this.connected() || this.busy()) return this.asks.set(false);
      // Never in the place of a card somebody reads, and not for a tap that is too old: then the page asks.
      if (this.answer() || deviceNow().getTime() - this.tappedAt > TAP_HOLDS_MS) return this.asks.set(true);
      untracked(() => void this.choose(id));
    });
    // Whoever wants to leave takes her tap back, also when the way elsewhere does not open without a connection.
    const leaves = inject(Router).events.subscribe((e) => {
      if (e instanceof NavigationStart) this.takeBack();
    });
    inject(DestroyRef).onDestroy(() => {
      leaves.unsubscribe();
      this.gone = true;
      this.takeBack();
    });
    // The card follows the family while the emergency lasts; opening it again tells nobody twice (the same key).
    effect(() => {
      const changes = [this.api.health(), this.api.contacts()];
      const id = untracked(this.shown);
      if (!id || !changes.some((c) => c && c !== this.seen.get(c) && (!c.studentId || c.studentId === id))) return;
      changes.forEach((c) => c && this.seen.set(c, c));
      untracked(() => void this.open(id, this.keys.get(id)!));
    });
  }

  /** The key of the opening per child: until she has read a card and closed it, every tap on that child is the same opening and tells nobody twice. */
  private readonly keys = new Map<string, string>();
  /** The child whose card is open or being opened. */
  private readonly shown = signal('');
  /** The changes the page has dealt with. */
  private readonly seen = new WeakMap<Change, Change>();
  /** A change came while the card was loading: it is read once more. */
  private again = false;
  /** The child tapped while a call for another one was on its way. */
  protected readonly waiting = signal('');
  /** The children whose card she has read: what became of a later call for them is no question any more. */
  private readonly known = new Set<string>();
  /** The child tapped without a connection, or whose card was on its way when it went. */
  protected readonly wanted = signal('');
  protected readonly wantedName = computed(() =>
    studentName(this.students()?.find((x) => x.id === this.wanted()) ?? undefined),
  );
  /** When she tapped, by the clock of the device. */
  private tappedAt = 0;
  /** The connection is back, but the card does not open by itself: the tap is too old, or another child's card is open. */
  protected readonly asks = signal(false);
  /** She left: nothing opens any more. */
  private gone = false;
  /** Takes the call that is on its way back: the connection is gone, or she left. */
  private readonly stop = new Subject<void>();

  /** The children at school; asked again when the connection is back and they are not here yet. */
  private list(): void {
    if (this.students()) return;
    this.api.atSchool().then(
      (list) => {
        this.students.set(list);
        this.failed.set(false);
      },
      (error: unknown) => this.refuse(error),
    );
  }

  private takeBack(): void {
    this.waiting.set('');
    this.wanted.set('');
    if (!this.answer()) this.shown.set('');
    this.stop.next();
  }

  private refuse(error: unknown): void {
    console.warn('the emergency card did not open', error);
    this.off.set(refusedWith(error, GrpcStatus.PERMISSION_DENIED, 'not_on_duty'));
    this.failed.set(!this.off());
  }

  protected tap(id: string): Promise<void> {
    this.tappedAt = deviceNow().getTime();
    return this.choose(id);
  }

  private async choose(id: string): Promise<void> {
    if (this.gone) return;
    if (this.busy()) {
      // The next child waits for the call that is on its way; a second tap on the one whose card loads is the same opening.
      this.waiting.set(id === this.shown() ? '' : id);
      return;
    }
    if (!this.connected()) {
      // It already tries for this child: another tap would only begin the handshake anew.
      if (this.wanted() !== id) this.api.reconnect();
      this.wanted.set(id);
      return;
    }
    this.wanted.set('');
    const key = this.keys.get(id) ?? crypto.randomUUID();
    this.keys.set(id, key);
    await this.open(id, key);
  }

  private async open(id: string, key: string): Promise<void> {
    if (this.busy()) {
      this.again = true;
      return;
    }
    if (this.gone || !this.connected()) return; // the stream asks for everything anew once the connection is back
    this.busy.set(true);
    this.again = false;
    this.shown.set(id);
    this.failed.set(false);
    // Another child's card never stands there while this one is on its way, and never after it did not open.
    if (this.read() !== id) this.answer.set(null);
    try {
      const answer = await this.api.emergency(key, id, this.stop);
      // She went on to another child meanwhile: a late answer never brings this one back, but a card that stands is kept up to date.
      const here = this.shown() === id && (!this.waiting() || this.read() === id);
      if (here) {
        this.answer.set(answer);
        this.known.add(id);
      }
      this.pass(id, here ? null : { id, answer });
    } catch (error) {
      // The server refused or failed: nothing was opened. Anything else may have reached it, whatever she taps next.
      const answered = error instanceof GrpcError && error.code !== GrpcStatus.UNAVAILABLE;
      if (!answered && !this.known.has(id) && !this.passed().some((p) => p.id === id)) this.pass(id, { id });
      if (this.shown() === id && (!this.waiting() || refusedWith(error, GrpcStatus.PERMISSION_DENIED)))
        this.fail(error);
    } finally {
      this.busy.set(false);
    }
    const next = this.waiting();
    this.waiting.set('');
    if (next) await this.choose(next);
    else if (this.again && this.shown() === id && this.answer()) await this.open(id, key);
  }

  /** Keeps what became of a child she went on from, or forgets it. */
  private pass(id: string, what: { id: string; answer?: OpenEmergencyCardInEmergencyResponse } | null): void {
    this.passed.update((list) => [...list.filter((p) => p.id !== id), ...(what ? [what] : [])]);
  }

  /** Only a refusal takes a card away that is open: what she reads stays when a refresh fails. */
  private fail(error: unknown): void {
    if (this.answer() && !refusedWith(error, GrpcStatus.PERMISSION_DENIED)) return;
    this.answer.set(null);
    if (this.connected()) this.refuse(error);
    else this.wanted.set(this.shown());
  }

  protected another(): void {
    if (this.answer()) this.keys.delete(this.shown());
    this.answer.set(null);
    this.shown.set('');
    this.waiting.set('');
    this.wanted.set('');
    this.search.set('');
    this.failed.set(false);
  }
}
