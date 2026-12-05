package scrub

// Messages returns every text a *Found error can have, for the tests.
func Messages() []string {
	var out []string
	for _, f := range allFound() {
		out = append(out, f.Error())
	}
	return out
}
