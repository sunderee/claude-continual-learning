// Package e2e runs the scenarios of the product specification against real
// Claude Code sessions with the plugin loaded.
//
// Behind the build tag e2e, which make e2e sets, a driver plays each
// scenario: sessions in order in one fresh git project, started the way
// ./try-plugin starts Claude, the whole scenario repeated, and passing when
// enough of its runs pass. It prints each scenario's pass rate and keeps
// the project and logs of every failed run. These tests make real model
// calls and need a Claude login.
//
// Behind the build tag record, which make record-payloads sets, it records
// the hook events Claude Code sends, for the hook package's tests.
//
// Without a tag, only the tests of the stream-json parser run.
package e2e
