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
case "$2" in
status)
	echo '{"namespace":"test-ns","credentials":[{"ref":"vault://test-ns/test-llm","host":"api.test-llm.example"}],"databases":[]}'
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
	local pattern=$1
	shift
	run_case "$@" | grep -q -e "$pattern"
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
expect "broker mode passes without any proxy" output_has '^PASS  no-global-proxy' check_no_global_proxy AGENT_VAULT_BROKER=127.0.0.1:14500

with_token_file
expect "token mode rejects a loopback HTTPS_PROXY" output_has '^FAIL  no-global-proxy' check_no_global_proxy HTTPS_PROXY=http://127.0.0.1:3128

printf '\n%d passed, %d failed\n' "$passed" "$failed"
[ "$failed" -eq 0 ]
