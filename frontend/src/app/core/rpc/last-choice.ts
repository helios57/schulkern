/**
 * What is said when a control that saves at once is refused (`[skSaved]`): only the last choice of a control counts. An earlier one that fails while a
 * later one is on its way says nothing, because the later one takes its place, and no message stands beside what was saved. The refusal of another
 * control is still said. The page takes its message away when somebody chooses again.
 */
export class LastChoice {
  private readonly last = new Map<string, object>();

  /**
   * Saves a choice of the control and says with `refused` why its last one was not saved; true when this one was. A change that builds on the one
   * before, like one more person of a list, replaces none: without a control its refusal is always said.
   */
  async save(
    control: string | undefined,
    job: () => Promise<unknown>,
    refused: (error: unknown) => void,
  ): Promise<boolean> {
    const mine = {};
    if (control !== undefined) this.last.set(control, mine);
    try {
      await job();
      return true;
    } catch (error) {
      console.warn('a choice was not saved', error);
      if (control === undefined || this.last.get(control) === mine) refused(error);
      return false;
    }
  }
}
