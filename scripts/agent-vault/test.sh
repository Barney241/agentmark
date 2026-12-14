#!/usr/bin/env bash
set -uo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT

passed=0
failed=0

expect() {
	local label=$1
	shift
	if "$@"; then
		passed=$((passed + 1))
		printf 'PASS  %s\n' "$label"
	else
		failed=$((failed + 1))
		printf 'FAIL  %s\n' "$label"
	fi
}

stub=$scratch/agent-vault
calls=$scratch/calls
cat >"$stub" <<'EOF'
#!/usr/bin/env bash
printf '%s proxy=%s\n' "$*" "${HTTPS_PROXY-unset}" >>"$STUB_CALLS"
listing=${STUB_LISTING:-'{"namespace":"test-ns","credentials":[{"ref":"vault://test-ns/test-llm","host":"api.test-llm.example"}],"databases":[]}'}
case "$2" in
status)
	echo "$listing"
	;;
env)
	for arg in "$@"; do
		case $arg in
		*=vault://*) grep -qF "\"ref\":\"${arg#*=}\"" <<<"$listing" || exit 1 ;;
		esac
	done
	;;
run)
	shift 2
	served=()
	while [ "$1" != -- ]; do
		if [ "$1" = --ref ]; then
			shift
			served+=("${1%%=*}=test-served")
		fi
		shift
	done
	shift
	exec env "${served[@]}" "$@"
	;;
esac
EOF
chmod +x "$stub"

fresh_home() {
	rm -rf "$scratch/home" "$calls"
	mkdir -p "$scratch/home/.config/agent-vault"
	: >"$calls"
}

with_token_file() {
	printf 'test-token\n' >"$scratch/home/.config/agent-vault/agentmark.token"
	chmod 600 "$scratch/home/.config/agent-vault/agentmark.token"
	printf 'vault.example:14322\n' >"$scratch/home/.config/agent-vault/addr"
}

run_case() {
	local body=$1
	shift
	(
		export HOME=$scratch/home STUB_CALLS=$calls
		unset AGENT_VAULT_ADDR AGENT_VAULT_TOKEN AGENT_VAULT_BROKER AGENT_VAULT_REQUIRED HTTPS_PROXY HTTP_PROXY NO_PROXY https_proxy http_proxy no_proxy
		export "$@"
		cd "$scratch" || exit 1
		. "$here/check.sh"
		agent_vault_bin=$stub
		eval "$body"
	)
}

output_has() {
	local pattern=$1 output
	shift
	output=$(run_case "$@")
	grep -q -e "$pattern" <<<"$output"
}

fresh_home
broker_env=$(run_case 'clean_mode_env env' AGENT_VAULT_BROKER=127.0.0.1:14500 HTTPS_PROXY=http://127.0.0.1:3128 HTTP_PROXY=http://127.0.0.1:3128 NO_PROXY=localhost https_proxy=http://127.0.0.1:3128 http_proxy=http://127.0.0.1:3128 no_proxy=localhost TEST_UNRELATED=1)
broker_env_has() { grep -qx -e "$1" <<<"$broker_env"; }
expect "broker mode keeps AGENT_VAULT_BROKER for run.sh" broker_env_has 'AGENT_VAULT_BROKER=127.0.0.1:14500'
expect "broker mode keeps HTTPS_PROXY for run.sh" broker_env_has 'HTTPS_PROXY=http://127.0.0.1:3128'
expect "broker mode keeps HTTP_PROXY for run.sh" broker_env_has 'HTTP_PROXY=http://127.0.0.1:3128'
expect "broker mode keeps NO_PROXY for run.sh" broker_env_has 'NO_PROXY=localhost'
expect "broker mode keeps the lowercase proxy variables" broker_env_has 'https_proxy=http://127.0.0.1:3128'
broker_env_lacks_unrelated() { ! grep -q TEST_UNRELATED <<<"$broker_env"; }
expect "broker mode drops unrelated variables" broker_env_lacks_unrelated

fresh_home
with_token_file
token_env=$(run_case 'clean_mode_env env' HTTPS_PROXY=http://127.0.0.1:3128 AGENT_VAULT_BROKER=127.0.0.1:14500)
token_env_is_only_token_file() {
	grep -q '^AGENT_VAULT_TOKEN_FILE=' <<<"$token_env" && ! grep -q -e PROXY -e AGENT_VAULT_BROKER <<<"$token_env"
}
expect "token mode passes only the token file" token_env_is_only_token_file

fresh_home
restore_body='export HTTPS_PROXY=http://127.0.0.1:3128; export_outer_proxy; export HTTPS_PROXY=http://vault-forwarder.example:9; inside_vault_cli status --json >/dev/null; cat "$STUB_CALLS"'
expect "inside the vault the CLI gets the outer proxy back in broker mode" output_has ' proxy=http://127.0.0.1:3128' "$restore_body" AGENT_VAULT_BROKER=127.0.0.1:14500

forwarder_only_body='export HTTPS_PROXY=http://vault-forwarder.example:9; inside_vault_cli status --json >/dev/null; cat "$STUB_CALLS"'
expect "without an outer proxy the forwarder is not used for the CLI" output_has 'proxy=unset' "$forwarder_only_body" AGENT_VAULT_BROKER=127.0.0.1:14500

fresh_home
with_token_file
expect "token mode leaves the proxy of the CLI alone" output_has 'proxy=http://vault-forwarder.example:9' "$forwarder_only_body"

fresh_home
broker_credential_host() {
	[ "$(run_case 'credential_host vault://test-ns/test-llm' AGENT_VAULT_BROKER=127.0.0.1:14500)" = api.test-llm.example ]
}
expect "credential_host resolves a host in broker mode" broker_credential_host

fresh_home
expect "broker mode accepts a loopback HTTPS_PROXY" output_has '^PASS  no-global-proxy' check_no_global_proxy AGENT_VAULT_BROKER=127.0.0.1:14500 HTTPS_PROXY=http://127.0.0.1:3128
expect "broker mode accepts a localhost HTTPS_PROXY" output_has '^PASS  no-global-proxy' check_no_global_proxy AGENT_VAULT_BROKER=127.0.0.1:14500 HTTPS_PROXY=localhost:3128
expect "broker mode rejects a non-loopback HTTPS_PROXY" output_has '^FAIL  no-global-proxy' check_no_global_proxy AGENT_VAULT_BROKER=127.0.0.1:14500 HTTPS_PROXY=http://proxy.example:3128
expect "broker mode rejects a loopback lookalike" output_has '^FAIL  no-global-proxy' check_no_global_proxy AGENT_VAULT_BROKER=127.0.0.1:14500 HTTPS_PROXY=http://127.0.0.1@proxy.example:3128
expect "broker mode accepts a loopback HTTPS_PROXY with userinfo" output_has '^PASS  no-global-proxy' check_no_global_proxy AGENT_VAULT_BROKER=127.0.0.1:14500 HTTPS_PROXY=http://test-user:test-pass@127.0.0.1:3128
expect "broker mode accepts a localhost HTTPS_PROXY with userinfo and no scheme" output_has '^PASS  no-global-proxy' check_no_global_proxy AGENT_VAULT_BROKER=127.0.0.1:14500 HTTPS_PROXY=test-user:test-pass@localhost:8080
expect "broker mode rejects a non-loopback HTTPS_PROXY with userinfo" output_has '^FAIL  no-global-proxy' check_no_global_proxy AGENT_VAULT_BROKER=127.0.0.1:14500 HTTPS_PROXY=http://test-user:test-pass@example.com:3128
expect "broker mode rejects a loopback userinfo on a foreign host" output_has '^FAIL  no-global-proxy' check_no_global_proxy AGENT_VAULT_BROKER=127.0.0.1:14500 HTTPS_PROXY=http://127.0.0.1@evil.example:3128
proxy_userinfo_not_printed() { ! run_case check_no_global_proxy AGENT_VAULT_BROKER=127.0.0.1:14500 HTTPS_PROXY=http://test-user:test-pass@127.0.0.1:3128 | grep -q -e test-user -e test-pass; }
expect "the check output never shows the proxy userinfo" proxy_userinfo_not_printed
expect "broker mode passes without any proxy" output_has '^PASS  no-global-proxy' check_no_global_proxy AGENT_VAULT_BROKER=127.0.0.1:14500

with_token_file
expect "token mode rejects a loopback HTTPS_PROXY" output_has '^FAIL  no-global-proxy' check_no_global_proxy HTTPS_PROXY=http://127.0.0.1:3128

refs_file=$scratch/refs.env
printf '%s\n' \
	'TEST_LLM_KEY=vault://test-ns/test-llm' \
	'TEST_UNGRANTED=vault://test-ns/test-ungranted' \
	'TEST_DB_URL=vault://test-ns/postgres/test-db' \
	'TEST_OTHER_KEY=vault://test-ns/test-other' >"$refs_file"
listing_db_without_port='{"namespace":"test-ns","credentials":[{"ref":"vault://test-ns/test-llm","host":"a.example"},{"ref":"vault://test-ns/test-other","host":"b.example"}],"databases":[{"ref":"vault://test-ns/postgres/test-db","access":{"mode":"read-only"}}]}'
listing_db_with_port='{"namespace":"test-ns","credentials":[{"ref":"vault://test-ns/test-llm","host":"a.example"},{"ref":"vault://test-ns/test-other","host":"b.example"}],"databases":[{"ref":"vault://test-ns/postgres/test-db","port":5432,"access":{"mode":"read-only"}}]}'
print_names='for n in TEST_LLM_KEY TEST_UNGRANTED TEST_DB_URL TEST_OTHER_KEY; do printf "%s=%s\n" "$n" "${!n-unset}"; done'
run_body="agent_vault_refs_file=$refs_file; agent_vault_activate; agent_vault_resolve; agent_vault_exec_with_refs bash -c '$print_names'"

degrade_out=""
degrade_has() { grep -qx -e "$1" <<<"$degrade_out"; }

fresh_home
degrade_out=$(run_case "$run_body" AGENT_VAULT_BROKER=127.0.0.1:14500 STUB_LISTING="$listing_db_without_port" TEST_DB_URL=test-inherited TEST_UNGRANTED=test-inherited 2>&1)
expect "broker mode sets the refs the vault serves" degrade_has 'TEST_LLM_KEY=test-served'
expect "broker mode sets every other served ref" degrade_has 'TEST_OTHER_KEY=test-served'
expect "broker mode leaves a database ref without a listener unset" degrade_has 'TEST_DB_URL=unset'
expect "broker mode leaves an ungranted ref unset" degrade_has 'TEST_UNGRANTED=unset'
expect "a skipped ref is named with a reason on stderr" degrade_has 'agent-vault: skipped TEST_DB_URL: the vault advertises no database listener for it'
expect "an ungranted ref is named with a reason on stderr" degrade_has 'agent-vault: skipped TEST_UNGRANTED: not granted to this namespace'
no_inherited_value_printed() { ! grep -q test-inherited <<<"$degrade_out"; }
expect "an inherited value of a skipped ref never reaches the command" no_inherited_value_printed

fresh_home
degrade_out=$(run_case "$run_body" AGENT_VAULT_BROKER=127.0.0.1:14500 STUB_LISTING="$listing_db_with_port" TEST_UNGRANTED=test-inherited 2>&1)
expect "a database ref with a listener is set" degrade_has 'TEST_DB_URL=test-served'

fresh_home
with_token_file
degrade_out=$(run_case "$run_body" STUB_LISTING="$listing_db_without_port" TEST_DB_URL=test-inherited TEST_UNGRANTED=test-inherited 2>&1)
expect "token mode sets the refs the vault serves" degrade_has 'TEST_LLM_KEY=test-served'
expect "token mode leaves a database ref without a listener unset" degrade_has 'TEST_DB_URL=unset'
expect "token mode leaves an ungranted ref unset" degrade_has 'TEST_UNGRANTED=unset'
expect "token mode never exposes an inherited skipped value" no_inherited_value_printed

fresh_home
required_body="agent_vault_refs_file=$refs_file; agent_vault_activate; agent_vault_resolve"
case_fails() { ! run_case "$@" >/dev/null 2>&1; }
expect "AGENT_VAULT_REQUIRED=1 stops when a ref is skipped" case_fails "$required_body" AGENT_VAULT_BROKER=127.0.0.1:14500 AGENT_VAULT_REQUIRED=1 STUB_LISTING="$listing_db_without_port"

mkdir -p "$scratch/scripts"
cat >"$scratch/scripts/run.sh" <<EOF
#!/usr/bin/env bash
. "$here/common.sh"
agent_vault_bin=$stub
agent_vault_refs_file=$refs_file
STUB_LISTING=\$(cat "$scratch/listing")
STUB_CALLS=$calls
export STUB_LISTING STUB_CALLS
agent_vault_activate
agent_vault_resolve 2>/dev/null
agent_vault_exec_with_refs "\$@"
EOF
chmod +x "$scratch/scripts/run.sh"
printf '%s' "$listing_db_without_port" >"$scratch/listing"
check_body="agent_vault_refs_file=$refs_file; agent_vault_dir=$scratch/scripts; agent_vault_activate; agent_vault_resolve 2>/dev/null; check_run_env default; check_namespace_listing"

fresh_home
expect "check.sh passes a served ref" output_has '^PASS  run:TEST_LLM_KEY' "$check_body" AGENT_VAULT_BROKER=127.0.0.1:14500 STUB_LISTING="$listing_db_without_port"
expect "check.sh skips a database ref without a listener" output_has '^SKIP  run:TEST_DB_URL .*no database listener' "$check_body" AGENT_VAULT_BROKER=127.0.0.1:14500 STUB_LISTING="$listing_db_without_port"
expect "check.sh skips an ungranted ref" output_has '^SKIP  run:TEST_UNGRANTED .*not granted' "$check_body" AGENT_VAULT_BROKER=127.0.0.1:14500 STUB_LISTING="$listing_db_without_port"
expect "check.sh skips an ungranted ref in the namespace listing" output_has '^SKIP  listed:test-ungranted' "$check_body" AGENT_VAULT_BROKER=127.0.0.1:14500 STUB_LISTING="$listing_db_without_port"
output_lacks() { ! output_has "$@"; }
expect "check.sh does not fail the skipped refs" output_lacks '^FAIL  run:TEST_' "$check_body" AGENT_VAULT_BROKER=127.0.0.1:14500 STUB_LISTING="$listing_db_without_port"

printf '\n%d passed, %d failed\n' "$passed" "$failed"
[ "$failed" -eq 0 ]
