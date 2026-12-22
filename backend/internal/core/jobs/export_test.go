package jobs

// OnStep makes the runner call f after each of its looks, so a test knows that the loop has finished a
// step and now waits for its interval or a Wake. Call it before Start.
func (r *Runner) OnStep(f func()) { r.onStep = f }
