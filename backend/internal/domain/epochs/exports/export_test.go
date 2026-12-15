package exports

// LimitFile sets the largest file for a test and returns what restores it.
func LimitFile(n int) func() {
	was := maxFile
	maxFile = n
	return func() { maxFile = was }
}
