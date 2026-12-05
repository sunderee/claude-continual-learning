package scrub

// Messages returns every text a *SecretError can have, for the tests.
func Messages() []string {
	var out []string
	for _, f := range allSecretErrors() {
		out = append(out, f.Error())
	}
	return out
}
