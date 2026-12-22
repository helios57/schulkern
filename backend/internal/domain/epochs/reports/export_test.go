package reports

// SetMaxPDF changes the largest file of an answer for a test and returns the way back.
func SetMaxPDF(n int) (restore func()) {
	old := maxPDF
	maxPDF = n
	return func() { maxPDF = old }
}
