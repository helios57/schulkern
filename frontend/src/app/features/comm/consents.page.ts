import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { RegistrationState } from '../../../gen/schulkern/comm/v1/announcements';
import { ChildConsents, ConsentForm, PhotoConsent, PhotoReach } from '../../../gen/schulkern/comm/v1/consents';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { numericDate } from '../../core/people/labels';
import { BackLink } from '../../core/back-link';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { ConsentsApi } from './consents.api';
import { Decisions, askedAgain, ownDecision } from './decisions';
import { CONSENT, PHOTO_CONSENT, isStale } from './labels';

const { REGISTRATION_STATE_REGISTERED: GIVEN, REGISTRATION_STATE_OPEN: OPEN } = RegistrationState;

/** Whether her decision waits for the office. */
const waits = (p?: PhotoConsent): boolean => !!ownDecision(p?.decisions ?? [])?.waiting;

/** What a no changes, by reach. */
const EFFECTS: Readonly<Record<number, I18nKey>> = {
  [PhotoReach.PHOTO_REACH_CLASS]: 'comm.consents.ask.class',
  [PhotoReach.PHOTO_REACH_SCHOOL]: 'comm.consents.ask.school',
  [PhotoReach.PHOTO_REACH_PUBLIC]: 'comm.consents.ask.public',
};

/**
 * *Einwilligungen* (board Consents; UJ-04.S5, E3, E10, E54, E55): for each child who may see her photos, and the consent forms of the
 * school. Every guardian who may consent decides for herself, and one no is enough. A no names its effect first. A guardian with the
 * information alone reads what holds, with the sentence why.
 */
@Component({
  selector: 'sk-consents-page',
  imports: [Button, Chip, Decisions, Icon, RouterLink, BackLink],
  templateUrl: './consents.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ConsentsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ConsentsApi);
  protected readonly states = CONSENT;
  protected readonly photoStates = PHOTO_CONSENT;
  protected readonly children = signal<ChildConsents[] | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  /** What her last decision came to; it goes when something else holds meanwhile. */
  private readonly result = signal<
    { text: string; student: string; reach: PhotoReach; state: RegistrationState; waits: boolean } | undefined
  >(undefined);
  protected readonly said = computed(() => {
    const [r, c] = [this.result(), this.child()];
    const now = c?.photos.find((p) => p.reach === r?.reach);
    const same = now?.state === r?.state && waits(now) === r?.waits;
    return r && c?.studentId === r.student && same ? r.text : '';
  });
  /** The child she chose, and the audience she is about to say no to. */
  private readonly chosen = signal('');
  protected readonly asking = signal<PhotoReach | undefined>(undefined);
  protected readonly child = computed(() => {
    const all = this.children() ?? [];
    return all.find((c) => c.studentId === this.chosen()) ?? all[0];
  });
  protected readonly question = computed(() =>
    this.child()?.photos.find((p) => p.reach === this.asking() && p.state === GIVEN),
  );
  /** What happens after the no she is about to give. */
  protected readonly effect = computed(() => {
    const [c, p] = [this.child(), this.question()];
    if (!c || !p) return '';
    const effect = this.i18n.t(EFFECTS[p.reach]!, { name: c.firstName });
    const text = c.left ? effect : `${effect} ${this.i18n.t('comm.consents.ask.office')}`;
    const still = c.photos.find((x) => x.reach === PhotoReach.PHOTO_REACH_CLASS && x.state === GIVEN);
    if (p.reach !== PhotoReach.PHOTO_REACH_SCHOOL || !still) return text;
    return `${text} ${this.i18n.t('comm.consents.ask.still', { name: c.firstName, audience: still.name })}`;
  });

  private latest = 0;

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  private async load(): Promise<void> {
    const call = ++this.latest;
    try {
      const children = await this.api.list();
      if (call !== this.latest) return;
      this.children.set(children);
      this.failed.set(false);
    } catch {
      if (call === this.latest) this.failed.set(true);
    }
  }

  protected choose(id: string): void {
    this.chosen.set(id);
    this.asking.set(undefined);
    this.result.set(undefined);
    this.error.set('');
  }

  protected readonly again = askedAgain;

  protected own(p: PhotoConsent): boolean | undefined {
    return ownDecision(p.decisions)?.agrees;
  }

  /** A yes is stored at once; a no that hides photos asks first. */
  protected decide(p: PhotoConsent, granted: boolean): void {
    if (this.own(p) === granted) return;
    this.result.set(undefined);
    this.error.set('');
    this.asking.set(undefined);
    if (!granted && p.state === GIVEN) this.asking.set(p.reach);
    else void this.save(p, granted);
  }

  protected async save(p: PhotoConsent, granted: boolean): Promise<void> {
    if (this.busy()) return;
    const child = this.child()!;
    this.busy.set(true);
    this.error.set('');
    try {
      const next = await this.api.setPhoto(child.studentId, p, granted);
      this.children.update((all) => all?.map((c) => (c.studentId === next.studentId ? next : c)));
      this.asking.set(undefined);
      const now = next.photos.find((x) => x.reach === p.reach);
      const state = now?.state ?? OPEN;
      const text = this.answer(next, p, granted, state);
      this.result.set({ text, student: next.studentId, reach: p.reach, state, waits: waits(now) });
    } catch (error) {
      if (isStale(error)) {
        // She read another text than the one that holds now, and reads that one first.
        this.asking.set(undefined);
        await this.load();
      }
      this.error.set(this.i18n.t(isStale(error) ? 'comm.consents.stale' : 'comm.error.other'));
    } finally {
      this.busy.set(false);
    }
  }

  /** What holds after her decision, or that it waits for the office: her yes alone opens no photo that the other guardian refused. */
  private answer(next: ChildConsents, p: PhotoConsent, granted: boolean, state: RegistrationState): string {
    const values = { name: next.firstName, audience: p.name };
    if (waits(next.photos.find((x) => x.reach === p.reach))) return this.i18n.t('comm.consents.photo.asked', values);
    if (!granted) return this.i18n.t('comm.consents.photo.refused', values);
    return this.i18n.t(state === GIVEN ? 'comm.consents.photo.saved' : 'comm.consents.photo.waiting', values);
  }

  protected formState(f: ConsentForm): string {
    if (f.cancelled) return this.i18n.t('comm.consent.withdrawn');
    if (f.state === OPEN) return this.i18n.t('comm.consents.open', { day: numericDate(f.answerUntil) });
    return this.i18n.t(CONSENT[f.state]!.key);
  }
}
