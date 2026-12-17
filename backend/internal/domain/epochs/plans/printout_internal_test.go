package plans

// LimitPDF sets the largest PDF for a test and returns what restores it.
func LimitPDF(n int) func() {
	was := maxPDF
	maxPDF = n
	return func() { maxPDF = was }
}
