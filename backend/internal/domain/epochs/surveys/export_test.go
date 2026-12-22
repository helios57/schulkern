package surveys

// SetMaxFile sets the largest file and returns what puts it back.
func SetMaxFile(n int) func() {
	was := maxFile
	maxFile = n
	return func() { maxFile = was }
}
