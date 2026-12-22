import { DOCUMENT, Injectable, inject } from '@angular/core';
import { PageOwner } from '../page-owner';
import { AuthError, AuthService, Factor, Person } from './auth.service';

/** What the server answers when a ceremony begins: the options for navigator.credentials and its token. */
interface Begun {
  options: { publicKey: PublicKeyCredentialCreationOptionsJSON & PublicKeyCredentialRequestOptionsJSON };
  token: string;
}

/** The answer to adding a passkey: saved (with the 10 recovery codes of a staff member's set-up), or why not. */
export type AddAnswer =
  | { ok: true; codes: string[] }
  | {
      ok: false;
      problem:
        /** The device did not check that it is she, or she cancelled its prompt (UJ-11.E5). */
        | 'unverified'
        /** This device holds a passkey of the account already. */
        | 'known'
        | 'too_many'
        /** The five minutes of the ceremony are over: she tries again. */
        | 'expired'
        /** The session is older than 10 minutes: she signs in again first. */
        | 'sign_in_again';
    };

/** The answer to a prompt that signs in or confirms: who, or refused, or cancelled on the device. */
export type UseAnswer = { ok: true; person: Person } | { ok: false; problem: 'refused' | 'expired' | 'cancelled' };

/** An IPv4 or IPv6 address: no browser makes a passkey for one (a test server). */
const IP_ADDRESS = /^(\d+\.){3}\d+$|^\[/;

/**
 * Passkeys in the browser (slice 5C.1; UJ-11.S18, E5): each ceremony is a request that begins it, the
 * device's prompt, and a request with the device's answer. The server checks everything; this class only
 * carries it. A step-up the server asks for is an AuthError STEP_UP_REQUIRED (StepUp.run asks and repeats).
 */
@Injectable({ providedIn: 'root' })
export class Passkeys {
  private readonly auth = inject(AuthService);
  private readonly owner = inject(PageOwner);
  private readonly window = inject(DOCUMENT).defaultView;

  /** Whether this browser can use passkeys on this address; without it no page offers one. */
  readonly supported =
    typeof this.api?.parseCreationOptionsFromJSON === 'function' &&
    typeof this.api.parseRequestOptionsFromJSON === 'function' &&
    !IP_ADDRESS.test(this.window?.location.hostname ?? '');

  private get api(): typeof PublicKeyCredential | undefined {
    return (this.window as (Window & typeof globalThis) | null)?.PublicKeyCredential;
  }

  /** Whether the browser offers passkeys while the person types her address (conditional UI). */
  async conditional(): Promise<boolean> {
    return this.supported && ((await this.api!.isConditionalMediationAvailable?.()) ?? false);
  }

  /** Adds a passkey to the signed-in account. */
  async add(label: string): Promise<AddAnswer> {
    const begin = await this.auth.postAsSession('/auth/passkey/begin', {});
    const refused = await this.refusal(begin);
    if (refused) return refused;
    const { options, token } = await this.auth.json<Begun>(begin);
    let credential: Credential | null;
    try {
      credential = await this.window!.navigator.credentials.create({
        publicKey: this.api!.parseCreationOptionsFromJSON(options.publicKey),
      });
    } catch (error) {
      return { ok: false, problem: nameOf(error) === 'InvalidStateError' ? 'known' : 'unverified' };
    }
    const response = await this.auth.postAsSession('/auth/passkey/finish', {
      token,
      label,
      credential: (credential as PublicKeyCredential).toJSON(),
    });
    const problem = await this.refusal(response);
    if (problem) return problem;
    const { recovery_codes } = await this.auth.json<{ recovery_codes: string[] }>(response);
    // The person now has another way to confirm (the step-up prompt reads it), and a staff session that had to set up
    // its factor is complete. No request comes between the codes and the page: they are shown this one time.
    this.auth.person.update(
      (p) => p && { ...p, state: 'FULL', factors: [...new Set<Factor>([...(p.factors ?? []), 'PASSKEY'])] },
    );
    return { ok: true, codes: recovery_codes };
  }

  /**
   * Signs in with a passkey of this device. With conditional the browser shows the passkeys in the list
   * under the address field and waits until she picks one or signal ends it.
   */
  async signIn(conditional = false, signal?: AbortSignal): Promise<UseAnswer> {
    const answer = await this.use('/auth/passkey/sign-in', conditional, signal);
    if (answer.ok) await this.auth.signedIn(answer.person);
    return answer;
  }

  /** Confirms the session with a passkey: the second factor at sign-in, or the step-up of a sensitive action. */
  async verify(): Promise<UseAnswer> {
    const answer = await this.use('/auth/passkey/verify', false);
    if (answer.ok) {
      await this.owner.mine(answer.person.id);
      this.auth.person.set(answer.person);
    }
    return answer;
  }

  private async use(path: string, conditional: boolean, signal?: AbortSignal): Promise<UseAnswer> {
    const { options, token } = await this.auth.json<Begun>(await this.auth.postAsSession(`${path}/begin`, {}));
    let credential: Credential | null;
    try {
      credential = await this.window!.navigator.credentials.get({
        publicKey: this.api!.parseRequestOptionsFromJSON(options.publicKey),
        ...(conditional ? { mediation: 'conditional' as const } : {}),
        ...(signal ? { signal } : {}),
      });
    } catch {
      return { ok: false, problem: 'cancelled' };
    }
    const response = await this.auth.postAsSession(`${path}/finish`, {
      token,
      credential: (credential as PublicKeyCredential).toJSON(),
    });
    if (response.status === 401 || response.status === 422) {
      return { ok: false, problem: (await errorOf(response)) === 'expired' ? 'expired' : 'refused' };
    }
    return { ok: true, person: await this.auth.json<Person>(response) };
  }

  /** The refusals of adding a passkey; null for any other answer. */
  private async refusal(response: Response): Promise<(AddAnswer & { ok: false }) | null> {
    if (response.ok) return null;
    const error = await errorOf(response);
    switch (error) {
      case 'step_up_required':
        throw new AuthError('STEP_UP_REQUIRED', 'The action needs the second factor again');
      case 'sign_in_again':
      case 'known':
      case 'too_many':
      case 'expired':
        return { ok: false, problem: error };
      case 'refused':
        return { ok: false, problem: 'unverified' };
      default:
        return null;
    }
  }
}

/** The code of a refusal; undefined for an answer without one. */
async function errorOf(response: Response): Promise<string | undefined> {
  const body = (await response
    .clone()
    .json()
    .catch(() => ({}))) as { error?: string };
  return body.error;
}

function nameOf(error: unknown): string {
  return error instanceof Error ? error.name : '';
}
