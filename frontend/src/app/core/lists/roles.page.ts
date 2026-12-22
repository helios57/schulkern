import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { GetContactRolesResponse, RoleHolder } from '../../../gen/schulkern/core/v1/lists';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { BackLink } from '../back-link';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { value } from '../people/labels';
import { SessionStore } from '../rpc/session.store';
import { SaveNote } from '../settings/save-note';
import { StaleSave } from '../settings/stale';
import { ListsApi } from './lists.api';
import { fold } from './phone-list';

/** A role as it is typed; `id` is empty for a new one, `key` tells the rows apart. */
interface Draft {
  readonly key: number;
  readonly id: string;
  readonly name: string;
  readonly people: number;
}

/** How many people of a role in use are named on the page. */
const SHOWN_HOLDERS = 10;

/**
 * *Rollen der Bezugspersonen* (board ContactRoles; REQ-CUST-GOV-051, -050; UJ-17.S124, E123, E124): the school's own list, kept by the office, and for
 * the school admin which children a teacher finds. Both cards belong to one version: whoever saves second loads the new state first and keeps what she typed until then.
 */
@Component({
  selector: 'sk-roles-page',
  imports: [Button, Icon, RouterLink, SaveNote, BackLink],
  templateUrl: './roles.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class RolesPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ListsApi);
  private readonly session = inject(SessionStore);
  protected readonly value = value;

  protected readonly state = signal<GetContactRolesResponse | null>(null);
  protected readonly failed = signal(false);
  protected readonly drafts = signal<readonly Draft[]>([]);
  protected readonly ownSite = signal(false);
  protected readonly tried = signal(false);
  protected readonly busy = signal(false);
  protected readonly savedRoles = signal(false);
  protected readonly savedSetting = signal(false);
  protected readonly problem = signal('');
  protected readonly settingProblem = signal(false);
  protected readonly stale = new StaleSave();
  protected readonly staleSetting = new StaleSave();
  /** Who has the role that could not go, and how many more there are. */
  protected readonly holders = signal<readonly RoleHolder[]>([]);
  protected readonly moreHolders = signal(0);
  private keys = 0;

  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  /** What is wrong with each role, in the order of the list. */
  protected readonly errors = computed<readonly (I18nKey | null)[]>(() => {
    const names = this.drafts().map((d) => fold(d.name));
    return names.map((n, i) => (!n ? 'lists.roles.missing' : names.indexOf(n) < i ? 'lists.roles.twice' : null));
  });
  protected readonly wrong = computed(() => this.tried() && this.errors().some((e) => e !== null));
  protected readonly rolesNote = computed(() => {
    const stale = this.stale.text();
    if (stale) return this.i18n.t(stale);
    return this.wrong() ? this.i18n.t('settings.error.entry') : this.problem();
  });
  protected readonly settingNote = computed(() => {
    const stale = this.staleSetting.text();
    if (stale) return this.i18n.t(stale);
    return this.settingProblem() ? this.i18n.t('lists.failedSave') : '';
  });

  constructor() {
    void this.load().catch((error: unknown) => {
      console.warn('the roles did not load', error);
      this.failed.set(true);
    });
  }

  private readonly load = async (): Promise<void> => {
    this.open(await this.api.roles());
  };

  private open(state: GetContactRolesResponse): void {
    this.state.set(state);
    this.drafts.set(state.roles.map((r) => ({ key: ++this.keys, id: r.id, name: r.name, people: r.people })));
    this.ownSite.set(state.teachersOwnSite);
    this.tried.set(false);
    this.problem.set('');
  }

  protected people(n: number): string {
    return this.i18n.t(n === 1 ? 'lists.roles.people.one' : 'lists.roles.people.other', { n });
  }

  private change(next: (list: readonly Draft[]) => readonly Draft[]): void {
    this.savedRoles.set(false);
    this.holders.set([]);
    this.problem.set('');
    this.drafts.update(next);
  }

  protected rename(d: Draft, name: string): void {
    this.change((list) => list.map((x) => (x.key === d.key ? { ...x, name } : x)));
  }

  protected add(): void {
    this.change((list) => [...list, { key: ++this.keys, id: '', name: '', people: 0 }]);
  }

  protected up(i: number): void {
    this.change((list) => [...list.slice(0, i - 1), list[i]!, list[i - 1]!, ...list.slice(i + 1)]);
  }

  protected remove(d: Draft): void {
    this.change((list) => list.filter((x) => x.key !== d.key));
  }

  protected async save(): Promise<void> {
    const state = this.state();
    this.tried.set(true);
    if (!state || this.busy() || this.wrong()) return;
    this.busy.set(true);
    this.savedRoles.set(false);
    this.problem.set('');
    this.holders.set([]);
    try {
      await this.api.saveRoles(
        state.version,
        this.drafts().map((d) => ({ id: d.id, name: d.name, people: 0 })),
      );
      await this.load();
      this.stale.clear();
      this.savedRoles.set(true);
    } catch (error) {
      console.warn('the roles were not saved', error);
      if (this.stale.refused(error)) return;
      const used =
        error instanceof GrpcError && error.code === GrpcStatus.FAILED_PRECONDITION
          ? /^role_in_use:(\d+):(.*)$/.exec(error.message)
          : null;
      if (used) await this.putBack(Number(used[1]), used[2]!);
      else this.problem.set(this.i18n.t('lists.failedSave'));
    } finally {
      this.busy.set(false);
    }
  }

  /** A role that people have comes back to its place in the list, with who has it; everything else stays as typed. */
  private async putBack(n: number, name: string): Promise<void> {
    const known = this.state()!.roles;
    const at = known.findIndex((r) => r.name === name);
    if (at >= 0 && !this.drafts().some((d) => d.id === known[at]!.id))
      this.drafts.update((list) => [
        ...list.slice(0, at),
        { key: ++this.keys, id: known[at]!.id, name, people: n },
        ...list.slice(at),
      ]);
    this.problem.set(this.i18n.t(n === 1 ? 'lists.roles.used.one' : 'lists.roles.used.other', { n, role: name }));
    if (at < 0) return;
    try {
      const all = await this.api.holders(known[at]!.id);
      this.holders.set(all.slice(0, SHOWN_HOLDERS));
      this.moreHolders.set(Math.max(0, n - SHOWN_HOLDERS));
    } catch (error) {
      console.warn('who has the role did not load', error);
    }
  }

  protected chooseChildren(own: boolean): void {
    this.savedSetting.set(false);
    this.ownSite.set(own);
  }

  protected async saveSetting(): Promise<void> {
    const state = this.state();
    if (!state || this.busy()) return;
    this.busy.set(true);
    this.savedSetting.set(false);
    this.settingProblem.set(false);
    const [own, drafts] = [this.ownSite(), this.drafts()];
    try {
      await this.api.saveSettings(state.version, own);
      // Only the version moves on: names that are being typed in the other card stay.
      this.state.set(await this.api.roles());
      this.drafts.set(drafts);
      this.staleSetting.clear();
      this.savedSetting.set(true);
    } catch (error) {
      console.warn('the setting was not saved', error);
      if (!this.staleSetting.refused(error)) this.settingProblem.set(true);
    } finally {
      this.busy.set(false);
    }
  }

  protected reload(which: StaleSave): void {
    void which.reload(this.load).then(() => {
      if (which.is()) return;
      this.stale.clear();
      this.staleSetting.clear();
    });
  }
}
