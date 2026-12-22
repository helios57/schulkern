import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { AudienceStudent } from '../../../gen/schulkern/comm/v1/announcements';
import { ChildConsents, ConsentForm, PhotoConsent, PhotoTakedown } from '../../../gen/schulkern/comm/v1/consents';
import { I18n } from '../../core/i18n/i18n';
import { value, zurichDateTime } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { CommApi } from './comm.api';
import { ConsentsApi } from './consents.api';
import { Decisions } from './decisions';
import { CONSENT, PHOTO_CONSENT, isStale, refusal } from './labels';
import { PostTabs } from './post-tabs';

/** What a paper can be about: a photo consent or a form of the school. */
interface Matter {
  readonly id: string;
  readonly name: string;
  readonly photo?: PhotoConsent;
  readonly form?: ConsentForm;
}

/**
 * *Einwilligungen* for the office (board Consents, state *Sekretariat*; UJ-04.S55): the photos to take down outside Schulkern, and for one
 * child what holds, with a form for what a guardian signed on paper.
 */
@Component({
  selector: 'sk-office-consents-page',
  imports: [Button, Chip, Decisions, Field, Icon, Input, PostTabs],
  templateUrl: './office-consents.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OfficeConsentsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ConsentsApi);
  protected readonly value = value;
  protected readonly at = zurichDateTime;
  protected readonly states = CONSENT;
  protected readonly photoStates = PHOTO_CONSENT;

  protected readonly takedowns = signal<PhotoTakedown[] | undefined>(undefined);
  private readonly students = signal<readonly AudienceStudent[]>([]);
  protected readonly search = signal('');
  private readonly chosen = signal('');
  protected readonly child = signal<ChildConsents | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly said = signal('');

  /** The paper she is entering. */
  protected readonly tried = signal(false);
  protected readonly matter = signal('');
  protected readonly guardian = signal('');
  protected readonly agrees = signal<boolean | undefined>(undefined);
  protected readonly note = signal('');

  protected readonly found = computed(() => {
    const q = this.search().trim().toLowerCase();
    if (!q) return [];
    return this.students()
      .filter((s) => s.name.toLowerCase().includes(q))
      .slice(0, 6);
  });
  protected readonly matters = computed<Matter[]>(() => {
    const c = this.child();
    if (!c) return [];
    const photos = c.photos.map((photo) => ({
      id: `photo-${photo.reach}`,
      name: this.i18n.t('comm.paper.photo', { audience: photo.name }),
      photo,
    }));
    const forms = c.forms.filter((f) => !f.cancelled);
    return [...photos, ...forms.map((form) => ({ id: form.announcementId, name: form.title, form }))];
  });

  constructor() {
    const students = inject(CommApi).form(inject(SessionStore).view());
    students.then(
      (f) => this.students.set(f.students),
      () => this.failed.set(true),
    );
    effect(() => {
      this.api.changes();
      this.chosen();
      untracked(() => void this.load());
    });
  }

  private latest = 0;

  private async load(): Promise<void> {
    const call = ++this.latest;
    const id = this.chosen();
    try {
      const [takedowns, children] = await Promise.all([this.api.takedowns(), id ? this.api.list(id) : []]);
      if (call !== this.latest) return;
      this.takedowns.set(takedowns);
      this.child.set(children[0]);
      this.failed.set(false);
    } catch {
      if (call === this.latest) this.failed.set(true);
    }
  }

  protected choose(s: AudienceStudent): void {
    this.search.set('');
    this.child.set(undefined);
    this.clear();
    this.said.set('');
    this.chosen.set(s.id);
  }

  private clear(): void {
    this.tried.set(false);
    this.error.set('');
    this.matter.set('');
    this.guardian.set('');
    this.agrees.set(undefined);
    this.note.set('');
  }

  protected async enter(event: Event): Promise<void> {
    event.preventDefault();
    this.tried.set(true);
    const c = this.child()!;
    const m = this.matters().find((x) => x.id === this.matter());
    const who = c.guardians.find((g) => g.userId === this.guardian());
    const [agrees, note] = [this.agrees(), this.note().trim()];
    if (!m || !who || agrees === undefined || !note) return;
    const paper = { guardianUserId: who.userId, note };
    await this.run(async () => {
      if (m.photo) await this.api.setPhoto(c.studentId, m.photo, agrees, paper);
      else await this.api.enter(c.studentId, m.form!, agrees, paper);
      this.clear();
      this.said.set(this.i18n.t('comm.paper.saved', { name: who.name }));
    });
  }

  protected settle(t: PhotoTakedown): Promise<void> {
    return this.run(() => this.api.settle(t.takedownId));
  }

  private async run(call: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    this.said.set('');
    try {
      await call();
    } catch (error) {
      this.error.set(isStale(error) ? this.i18n.t('comm.paper.stale') : refusal(this.i18n, error));
    } finally {
      this.busy.set(false);
    }
    await this.load();
  }
}
