#!/bin/sh
# Hook command of the recording plugin: saves the event on stdin as a new
# file in $CONTINUAL_LEARNING_RECORD_DIR. At a Stop without stop_hook_active
# it asks Claude to go on once, so the second Stop is recorded too.
set -eu
file=$(mktemp "${CONTINUAL_LEARNING_RECORD_DIR:?}/event.XXXXXXXX")
cat >"$file"
if grep -q '"hook_event_name":"Stop"' "$file" && ! grep -q '"stop_hook_active":true' "$file"; then
	printf '%s\n' '{"decision":"block","reason":"Before you finish, reply with the single word: recorded."}'
fi
