import { SelfModule, SelfModuleState } from '../../../../gen/schulkern/epochs/v1/self_modules';
import { PlanModel, WEEKDAYS } from './plan';

/** The weekly hours a self module may name, in tenths of a WS (board SelfModule). */
export const SELF_WORKLOADS: readonly number[] = [10, 15, 20, 30];

/** The window a proposal is for: "" for *Ohne feste Zeit*, else "weekday-window". */
export type WindowChoice = string;

export const NO_WINDOW: WindowChoice = '';

export const windowKey = (weekday: number, window: number): WindowChoice =>
  weekday > 0 && window > 0 ? `${weekday}-${window}` : NO_WINDOW;

/** The weekday and window of a choice; 0 and 0 for none. */
export function windowOf(choice: WindowChoice): { weekday: number; window: number } {
  const [d, w] = choice.split('-').map(Number);
  return choice && d && w ? { weekday: d, window: w } : { weekday: 0, window: 0 };
}

/** A free window of the student's week: the cells no choice of the plan and no approved self module holds, no fixed block. */
export interface FreeWindow {
  key: WindowChoice;
  weekday: number;
  window: number;
  startsAt: string;
  endsAt: string;
}

/**
 * The windows the form offers (UJ-15.S21): the free ones of the plan, by weekday and position, and the
 * one the self module has now (a revision keeps its own window, also when something else took it since).
 */
export function selfWindows(model: PlanModel | undefined, own: WindowChoice = NO_WINDOW): FreeWindow[] {
  if (!model) return [];
  const out: FreeWindow[] = [];
  for (const weekday of WEEKDAYS) {
    // Only the windows of her grid: a self module takes one of them, never an extra one.
    for (const cell of model.cells(weekday).filter((c) => !c.extra)) {
      const key = windowKey(weekday, cell.window.position);
      if (cell.window.fixed) continue;
      if (key !== own && (cell.held.length > 0 || cell.selfs.length > 0)) continue;
      out.push({
        key,
        weekday,
        window: cell.window.position,
        startsAt: cell.window.startsAt,
        endsAt: cell.window.endsAt,
      });
    }
  }
  return out;
}

/** The self modules that count: the approved ones. */
export const approved = (list: readonly SelfModule[]): SelfModule[] =>
  list.filter((m) => m.state === SelfModuleState.SELF_MODULE_STATE_APPROVED);

/** The state a self module has as a word key of the plan dictionary. */
export function stateKey(
  m: SelfModule,
): 'plan.self.chip.proposed' | 'plan.self.chip.revision' | 'plan.self.step.approved' {
  switch (m.state) {
    case SelfModuleState.SELF_MODULE_STATE_REVISION_REQUESTED:
      return 'plan.self.chip.revision';
    case SelfModuleState.SELF_MODULE_STATE_APPROVED:
      return 'plan.self.step.approved';
    default:
      return 'plan.self.chip.proposed';
  }
}

/**
 * The idempotency key of one attempt to send a form (PROTO-CONTRACTS §4): a second tap or a retry after a lost
 * answer sends the same key, so the server makes the change once; only a change that went through starts a new
 * attempt.
 */
export class Attempt {
  private key = '';
  private content = '';
  private readonly fresh: () => string;

  constructor(fresh: () => string = () => crypto.randomUUID()) {
    this.fresh = fresh;
  }

  /**
   * The key of the attempt in progress for what is being sent to a target (the child and the self module, or
   * the self module alone): the same target and content (a double tap, a retry after a lost answer) keep the
   * key, edited content or another target starts a new attempt, so a replay never reaches another target.
   */
  keyFor(target: string, content: string): string {
    const both = JSON.stringify([target, content]);
    if (!this.key || both !== this.content) {
      this.key = this.fresh();
      this.content = both;
    }
    return this.key;
  }

  /** The change went through: the next send is a new attempt. */
  done(): void {
    this.key = '';
    this.content = '';
  }
}
