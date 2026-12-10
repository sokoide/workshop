#!/bin/sh
set -eu

./server/fake_server 127.0.0.1:18080 &
server_pid=$!
cleanup() {
    kill "$server_pid" 2>/dev/null || :
    wait "$server_pid" 2>/dev/null || :
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM

attempt=0
until curl --silent --fail --max-time 1 http://127.0.0.1:18080/fake1/0 >/dev/null; do
    attempt=$((attempt + 1))
    if ! kill -0 "$server_pid" 2>/dev/null || [ "$attempt" -ge 40 ]; then
        echo 'fake_server did not become ready on port 18080' >&2
        exit 1
    fi
    sleep 0.1
done
kill -0 "$server_pid"

for client do
    "$client"
done
