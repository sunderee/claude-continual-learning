// Package scrub checks text for secrets before anything is stored.
//
// The check has four layers, run in this order: known token formats,
// values given to secret-looking names, values from the project's .env
// files and secret-looking environment variables, and long strings that
// look random. A hit rejects the whole text with a *SecretError, which
// names the layer and never holds the value. docs/technical-spec.md,
// "Secret checks", says what each layer catches and what it does not.
package scrub
