// Package tools is the plugin's hand-written MCP server and the tools it
// serves to Claude. The server speaks JSON-RPC 2.0 as newline-delimited JSON
// over stdin and stdout.
//
// It answers initialize, ping, tools/list and tools/call, and acts on no
// notification. A mistake in a message gets a JSON-RPC error and a line in
// the log; a mistake in a tool's arguments gets an error result, which
// Claude reads and can correct.
package tools
