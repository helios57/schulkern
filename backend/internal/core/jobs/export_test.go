package jobs

// OnStep makes Run call f after each of its looks, so a test knows that the loop has finished a
// step and now waits for its interval or a Wake. Call it before Run.
func (r *Runner) OnStep(f func()) { r.onStep = f }
