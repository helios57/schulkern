package override

// Retryable is retryable for the tests.
func Retryable(err error) bool { return retryable(err) }

// Retried is retried for the tests.
func Retried(run func() error) error { return retried(run) }

// Unreadable is unreadable for the tests.
func Unreadable(err error) bool { return unreadable(err) }
