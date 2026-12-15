#!/bin/sh
# fakesessions.sh: load a development Hub with fake agents, for CPU and
# memory measurements without a real agent or account.
#
#   tools/measure/fakesessions.sh AGENTD N            make N idle sessions
#   tools/measure/fakesessions.sh AGENTD stream ID [CALLS] [MS]
#                                                     one session works: CALLS tool
#                                                     calls (900), one every MS (100)
#
# AGENTD is the dev Hub's agentd address (127.0.0.1:<port>). The Hub needs
# the fake agent in agents.json of its PADDOCK_HOME:
#
#   go build -o <home>/fakeacp ./internal/acp/acptest/fakeacp
#   echo '[{"id":"fake","name":"Fake agent","command":"<home>/fakeacp"}]' > <home>/agents.json
#
# Never point it at the installed app's agentd (127.0.0.1:3536).
set -e
ad=${1:?usage: fakesessions.sh AGENTD N | AGENTD stream ID [CALLS] [MS]}
case "$ad" in *:3536) echo "refusing: 3536 is the installed app's agentd" >&2; exit 1 ;; esac
post() { curl -s -m 30 -X POST "http://$ad$1" -H 'content-type: application/json' -d "$2"; }
if [ "$2" = stream ]; then
	id=${3:?session id}
	post "/v1/sessions/$id/prompt" "{\"text\":\"tools ${4:-900} ${5:-100}\"}"
	echo
	exit
fi
n=${2:?N}
dir=$(mktemp -d)
i=1
while [ "$i" -le "$n" ]; do
	mkdir -p "$dir/p$i"
	id=$(post /v1/sessions "{\"agent\":\"fake\",\"dir\":\"$dir/p$i\"}" | sed -n 's/.*"id":"\([^"]*\)".*/\1/p')
	post "/v1/sessions/$id/prompt" '{"text":"hello"}' >/dev/null
	echo "$id"
	i=$((i + 1))
done
