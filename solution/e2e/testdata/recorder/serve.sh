#!/bin/sh
# A stand-in for the plugin's tool server, so that recorded calls to its
# tools carry their real names. It answers initialize, ping, tools/list and
# tools/call, one JSON-RPC message per line, and nothing else.
set -u
reply() {
	printf '{"jsonrpc":"2.0","id":%s,"result":%s}\n' "$1" "$2"
}
while IFS= read -r line; do
	# The request id is the last member of each message the client sends.
	id=$(printf '%s\n' "$line" | sed -n 's/.*"id":\([0-9][0-9]*\).*/\1/p')
	[ -n "$id" ] || continue # a notification
	case $line in
	*'"method":"initialize"'*)
		version=$(printf '%s\n' "$line" | sed -n 's/.*"protocolVersion":"\([^"]*\)".*/\1/p')
		reply "$id" '{"protocolVersion":"'"$version"'","capabilities":{"tools":{}},"serverInfo":{"name":"learnings","version":"0.0.0"}}'
		;;
	*'"method":"ping"'*)
		reply "$id" '{}'
		;;
	*'"method":"tools/list"'*)
		reply "$id" '{"tools":[{"name":"recall","description":"Find learnings by text.","inputSchema":{"type":"object","properties":{"query":{"type":"string"}},"required":["query"]}}]}'
		;;
	*'"method":"tools/call"'*)
		reply "$id" '{"content":[{"type":"text","text":"No learnings match."}]}'
		;;
	*)
		printf '{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"method not found"}}\n' "$id"
		;;
	esac
done
