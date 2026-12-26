package pictures

// Hold keeps the place of the one picture that is being opened, until the returned function is called.
func Hold() func() {
	opening <- struct{}{}
	return func() { <-opening }
}
