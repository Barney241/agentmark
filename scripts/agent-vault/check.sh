#!/usr/bin/env bash
set -uo pipefail
. "$(dirname "${BASH_SOURCE[0]}")/common.sh"

passed=0
failed=0
skipped=0

pass() { passed=$((passed + 1)); printf 'PASS  %-28s %s\n' "$1" "${2:-}"; }
fail() { failed=$((failed + 1)); printf 'FAIL  %-28s %s\n' "$1" "${2:-}"; }
skip() { skipped=$((skipped + 1)); printf 'SKIP  %-28s %s\n' "$1" "${2:-}"; }

summary() {
	printf '\n%d passed, %d failed, %d skipped\n' "$passed" "$failed" "$skipped"
	[ "$failed" -eq 0 ]
}

namespace_of_refs() {
	agent_vault_all_refs | head -n 1 | sed -E 's#^[^=]*=vault://([^/]+)/.*#\1#'
}

is_database_ref() {
	case $1 in
	*=vault://*/postgres/* | *=vault://*/redis/*) return 0 ;;
	esac
	return 1
}

safe_url() {
	local https_re='^https://[A-Za-z0-9][A-Za-z0-9.-]*(:[0-9]+)?(/.*)?$'
	[[ $1 =~ $https_re ]]
}

skipped_by_run() {
	case " ${AGENT_VAULT_CHECK_SKIPPED:-} " in
	*" $1 "*) return 0 ;;
	esac
	return 1
}

ref_is_skipped() {
	local entry
	while IFS= read -r entry; do
		[ "${entry#*=}" = "$1" ] && [ -n "$(agent_vault_skipped_reason "${entry%%=*}")" ] && return 0
	done < <(agent_vault_all_refs)
	return 1
}

resolved_by_vault() {
	case " ${AGENT_VAULT_CHECK_NAMES:-} " in
	*" $1 "*) return 0 ;;
	esac
	return 1
}

placeholder_expand() {
	printf '%s' "${1//\{p\}/$2}"
}

resolve_url() {
	local spec=$1 var
	case $spec in
	env:*)
		spec=${spec#env:}
		var=${spec%%/*}
		[ -n "${!var-}" ] || return 1
		printf '%s%s' "${!var}" "${spec#"$var"}"
		;;
	*) printf '%s' "$spec" ;;
	esac
}

probe_http() {
	local var=$1 method=$2 url=$3 headers=$4 body=$5 expect=$6 label=$7
	local value=${!var-} header result connect status args hs=()
	[ -n "$value" ] || { skip "$label" "$var not set"; return; }
	resolved_by_vault "$var" || { skip "$label" "$var is not served by the vault, so its value stays out of curl's arguments"; return; }
	url=$(resolve_url "$url") || { skip "$label" "endpoint base not configured (export the matching *_URL or *_HOST variable for the check)"; return; }
	safe_url "$url" || { skip "$label" "endpoint URL is not https://"; return; }
	args=(-sS -o /dev/null -m 25 -X "$method" -w '%{http_connect} %{http_code}')
	IFS='|' read -ra hs <<<"$headers"
	for header in "${hs[@]}"; do args+=(-H "$(placeholder_expand "$header" "$value")"); done
	[ "$body" = - ] || args+=(-H 'Content-Type: application/json' --data "$body")
	result=$(curl "${args[@]}" -- "$url" 2>/dev/null) || true
	connect=${result%% *}
	status=${result##* }
	if [ "$connect" != 200 ]; then
		fail "$label" "CONNECT answered ${connect:-none}"
	elif [[ $status =~ $expect ]]; then
		pass "$label" "through the vault, HTTP $status"
	else
		fail "$label" "through the vault, HTTP $status"
	fi
}

run_psql() {
	local dsn=$1 sql=$2 pattern='^postgres(ql)?://([^:@/]+):([^@/]*)@([^:/]+):([0-9]+)/([^?]*)(\?(.*))?$' sslmode=disable
	local user password host port database query
	[[ $dsn =~ $pattern ]] || return 2
	user=${BASH_REMATCH[2]}
	password=${BASH_REMATCH[3]}
	host=${BASH_REMATCH[4]}
	port=${BASH_REMATCH[5]}
	database=${BASH_REMATCH[6]}
	query=${BASH_REMATCH[8]}
	[[ $query =~ (^|&)sslmode=([a-z-]+) ]] && sslmode=${BASH_REMATCH[2]}
	(
		export PGUSER=$user PGPASSWORD=$password PGHOST=$host PGPORT=$port PGDATABASE=$database PGSSLMODE=$sslmode PGCONNECT_TIMEOUT=10
		psql -X -tA -c "$sql"
	)
}

probe_pg() {
	local var=$1 sql=$2 expect=$3 label=$4 value=${!1-} out
	[ -n "$value" ] || { skip "$label" "$var not set"; return; }
	resolved_by_vault "$var" || { skip "$label" "$var is not served by the vault"; return; }
	command -v psql >/dev/null || { skip "$label" "psql not installed"; return; }
	out=$(run_psql "$value" "$sql" 2>/dev/null) || { fail "$label" "the query through the vault failed"; return; }
	[[ $out =~ $expect ]] && pass "$label" "query answered through the vault" || fail "$label" "unexpected answer"
}

probe_pg_write_refused() {
	local var=$1 sql=$2 label=$3 value=${!1-}
	[ -n "$value" ] || { skip "$label" "$var not set"; return; }
	resolved_by_vault "$var" || { skip "$label" "$var is not served by the vault"; return; }
	command -v psql >/dev/null || { skip "$label" "psql not installed"; return; }
	if run_psql "$value" "$sql" >/dev/null 2>&1; then
		fail "$label" "a write was accepted, the resource is not read-only"
	else
		pass "$label" "write refused"
	fi
}

run_probes() {
	local profile=$1 row_profile kind var arg3 arg4 arg5 arg6 arg7 label
	while IFS=$'\t' read -r row_profile kind var arg3 arg4 arg5 arg6 arg7 label; do
		[ "$row_profile" = "$profile" ] || continue
		case $kind in
		http) probe_http "$var" "$arg3" "$arg4" "$arg5" "$arg6" "$arg7" "$label" ;;
		pg) probe_pg "$var" "$arg3" "$arg7" "$label" ;;
		pgwrite) probe_pg_write_refused "$var" "$arg3" "$label" ;;
		esac
	done <"$agent_vault_dir/probes.tsv"
}

credential_host() {
	command -v jq >/dev/null || return 1
	inside_vault_cli status "${agent_vault_token_args[@]}" --json 2>/dev/null | jq -r --arg ref "$1" '[.credentials[] | select(.ref == $ref) | .host][0] // empty'
}

check_credential_tunnels() {
	local ref name host result
	command -v jq >/dev/null || { skip credential-hosts "jq not installed"; return; }
	while IFS= read -r ref; do
		is_database_ref "$ref" && continue
		name=${ref%%=*}
		skipped_by_run "$name" && { skip "tunnel:$name" "skipped by run.sh"; continue; }
		host=$(credential_host "${ref#*=}") || host=""
		if [ -z "$host" ]; then
			fail "tunnel:$name" "no host listed for the credential"
			continue
		fi
		result=$(curl -sS -o /dev/null -m 20 -w '%{http_connect}' "https://$host/" 2>/dev/null) || true
		[ "$result" = 200 ] && pass "tunnel:$name" "CONNECT to $host allowed" || fail "tunnel:$name" "CONNECT to $host answered ${result:-none}, want 200"
	done < <(agent_vault_all_refs)
}

check_database_modes() {
	local ref name mode
	command -v jq >/dev/null || { skip database-modes "jq not installed"; return; }
	while IFS= read -r ref; do
		is_database_ref "$ref" || continue
		name=${ref%%=*}
		skipped_by_run "$name" && { skip "mode:$name" "skipped by run.sh"; continue; }
		mode=$(inside_vault_cli status "${agent_vault_token_args[@]}" --json 2>/dev/null | jq -r --arg ref "${ref#*=}" '[.databases[] | select(.ref == $ref) | .access.mode][0] // empty')
		case $mode in
		read-only) pass "mode:$name" "database access is read-only" ;;
		"") fail "mode:$name" "database not listed for the token" ;;
		*) fail "mode:$name" "database access is $mode, want read-only" ;;
		esac
	done < <(agent_vault_all_refs)
}

check_blocked_host() {
	local result
	result=$(curl -sS -o /dev/null -m 20 -w '%{http_connect}' https://example.com/ 2>/dev/null) || true
	[ "$result" = 403 ] && pass "outside-namespace-host" "CONNECT refused with 403" || fail "outside-namespace-host" "CONNECT answered ${result:-none}, want 403"
}

inside_vault() {
	local profile=$1
	agent_vault_use_profile "$profile" || exit 2
	echo
	echo "== profile $profile: through the vault (proxy, CA and placeholders from agent run) =="
	check_blocked_host
	check_credential_tunnels
	check_database_modes
	run_probes "$profile"
	summary
}

check_prerequisites() {
	local problem
	command -v curl >/dev/null || { fail prerequisites "curl is missing"; return 1; }
	if [ "$agent_vault_broker" = 1 ]; then
		[ -n "$agent_vault_bin" ] || { fail prerequisites "no trusted agent-vault CLI (Nix profile or system paths, or AGENT_VAULT_BIN inside /nix/store)"; return 1; }
		problem=$(agent_vault_cli broker --self-test 2>&1) || { fail prerequisites "broker self-test failed: ${problem:-no output}"; return 1; }
		pass prerequisites "broker self-test: ${problem:-ok}"
		return 0
	fi
	[ -e "$agent_vault_token_file" ] || { fail prerequisites "no token file at the configured path (see docs/agent-vault.md)"; return 1; }
	problem=$(agent_vault_token_problem)
	[ -z "$problem" ] || { fail token-file "the token file $problem"; return 1; }
	[ -n "$agent_vault_bin" ] || { fail prerequisites "no trusted agent-vault CLI (Nix profile or system paths, or AGENT_VAULT_BIN inside /nix/store)"; return 1; }
	[ -n "$agent_vault_addr" ] || { fail prerequisites "no trusted vault address (put it in $agent_vault_token_root/addr)"; return 1; }
	pass prerequisites "CLI and address present"
	pass token-file "regular file, owned by you, mode 400 or 600"
}

clean_env() {
	env -i HOME="${HOME:-}" USER="${USER:-}" PATH="$PATH" ${AGENT_VAULT_BIN:+AGENT_VAULT_BIN="$AGENT_VAULT_BIN"} "$@"
}

outer_proxy_names=(HTTPS_PROXY HTTP_PROXY NO_PROXY https_proxy http_proxy no_proxy)

clean_mode_env() {
	local name mode_env=()
	if [ "$agent_vault_broker" = 1 ]; then
		mode_env=(AGENT_VAULT_BROKER="$AGENT_VAULT_BROKER")
		for name in "${outer_proxy_names[@]}"; do
			[ -z "${!name-}" ] || mode_env+=("$name=${!name}")
		done
	else
		mode_env=(AGENT_VAULT_TOKEN_FILE="$agent_vault_token_file")
	fi
	clean_env "${mode_env[@]}" "$@"
}

export_outer_proxy() {
	local name
	for name in "${outer_proxy_names[@]}"; do
		[ -z "${!name-}" ] || export "AGENT_VAULT_CHECK_OUTER_$name=${!name}"
	done
}

restore_outer_proxy() {
	local name saved
	for name in "${outer_proxy_names[@]}"; do
		saved=AGENT_VAULT_CHECK_OUTER_$name
		unset "$name"
		[ -z "${!saved-}" ] || export "$name=${!saved}"
	done
}

inside_vault_cli() {
	if [ "$agent_vault_broker" = 1 ]; then
		(restore_outer_proxy; agent_vault_cli "$@")
	else
		agent_vault_cli "$@"
	fi
}

is_loopback_proxy() {
	local pattern='^([A-Za-z][A-Za-z0-9+.-]*://)?([^/]*@)?(127(\.[0-9]{1,3}){3}|localhost|\[::1\])(:[0-9]+)?/?$'
	[[ $1 =~ $pattern ]]
}

without_shell_bookkeeping() {
	grep -v -E '^(SHLVL|_)='
}

check_opt_out_unchanged() {
	local before after empty_home profile
	empty_home=$(mktemp -d) || { fail opt-out "could not create a scratch directory"; return; }
	before=$(clean_env HOME="$empty_home" bash -c 'env | sort' | without_shell_bookkeeping)
	after=$(clean_env HOME="$empty_home" "$agent_vault_dir/run.sh" bash -c 'env | sort' | without_shell_bookkeeping)
	[ "$before" = "$after" ] && pass opt-out-run "run.sh without a token file: the env is identical (SHLVL and _ excluded: run.sh is itself a bash process)" || fail opt-out-run "run.sh changed the environment without a token file"
	while IFS= read -r profile; do
		[ "$profile" = default ] && continue
		after=$(clean_env HOME="$empty_home" "$agent_vault_dir/run.sh" --profile "$profile" bash -c 'env | sort' | without_shell_bookkeeping)
		[ "$before" = "$after" ] && pass "opt-out-run:$profile" "the env is identical" || fail "opt-out-run:$profile" "run.sh --profile $profile changed the environment without a token file"
	done < <(agent_vault_profiles)
	rm -rf "$empty_home"
}

check_bad_token() {
	local scratch status connect code ran
	[ "$agent_vault_broker" = 1 ] && { skip bad-token "the broker holds the token, nothing to replace in broker mode"; return; }
	scratch=$(mktemp -d "$agent_vault_token_root/.check.XXXXXX") || { fail bad-token "could not create a scratch directory under $agent_vault_token_root"; return; }
	(umask 077 && printf 'test-bogus-token\n' >"$scratch/token")
	agent_vault_cli status --token-file "$scratch/token" >/dev/null 2>&1
	status=$?
	[ "$status" -eq 4 ] && pass bad-token-cli "agent status exits 4" || fail bad-token-cli "agent status exited $status, want 4"
	connect=$(curl -sS -o /dev/null -m 20 -x "http://agent:test-bogus-token@${agent_vault_addr}" -w '%{http_connect}' https://example.com/ 2>/dev/null) || true
	[ "$connect" = 407 ] && pass bad-token-proxy "CONNECT refused with 407" || fail bad-token-proxy "CONNECT answered ${connect:-none}, want 407"

	bad_env() {
		clean_env AGENT_VAULT_TOKEN_FILE="$scratch/token" "$@"
	}
	ran=$(bad_env "$agent_vault_dir/run.sh" sh -c 'echo "${HTTPS_PROXY-unset}"' 2>/dev/null)
	[ "$ran" = unset ] && pass bad-token-run "run.sh runs the command without the vault" || fail bad-token-run "run.sh did not fall back to the plain env"
	ran=$(bad_env AGENT_VAULT_REQUIRED=1 "$agent_vault_dir/run.sh" sh -c 'echo ran' 2>/dev/null)
	code=$?
	[ "$code" -ne 0 ] && [ -z "$ran" ] && pass bad-token-required-run "AGENT_VAULT_REQUIRED=1 stops run.sh before the command" || fail bad-token-required-run "run.sh ran the command or exited 0 with AGENT_VAULT_REQUIRED=1"
	rm -rf "$scratch"
}

check_env_overrides_ignored() {
	local trusted=$agent_vault_addr seen
	seen=$(clean_env AGENT_VAULT_ADDR=evil.invalid:1 bash -c '. "$1/common.sh" 2>/dev/null; printf %s "$agent_vault_addr"' _ "$agent_vault_dir")
	[ "$seen" = "$trusted" ] && pass addr-env-ignored "AGENT_VAULT_ADDR=evil.invalid:1 in the environment does not change the address the token goes to" || fail addr-env-ignored "the environment changed the vault address"
	seen=$(clean_env AGENT_VAULT_BIN=/bin/sh bash -c '. "$1/common.sh" 2>/dev/null; printf %s "$agent_vault_bin"' _ "$agent_vault_dir")
	[ "$seen" != /bin/sh ] && pass bin-env-ignored "AGENT_VAULT_BIN outside /nix/store is ignored" || fail bin-env-ignored "AGENT_VAULT_BIN outside /nix/store was accepted"
}

check_namespace_listing() {
	local listing namespace name
	listing=$(agent_vault_cli status "${agent_vault_token_args[@]}" --json 2>/dev/null) || { fail namespace "agent status failed with the real token"; return; }
	namespace=$(namespace_of_refs)
	if grep -q "\"$namespace\"" <<<"$listing"; then
		pass namespace "token belongs to $namespace"
	else
		fail namespace "token is not for namespace $namespace"
	fi
	while IFS= read -r ref; do
		name=${ref##*/}
		name=${name//%20/ }
		if listing_has_ref "$listing" "$ref"; then
			pass "listed:$name" ""
		elif ref_is_skipped "$ref"; then
			skip "listed:$name" "not in the namespace listing, skipped by run.sh"
		else
			fail "listed:$name" "not in the namespace listing"
		fi
	done < <(agent_vault_all_refs | sed -E 's/^[^=]*=//' | sort -u)
}

check_run_env() {
	local profile=$1 names set_names name profile_args=()
	[ "$profile" = default ] || profile_args=(--profile "$profile")
	names=$(agent_vault_all_refs | sed -E 's/=.*//' | tr '\n' ' ')
	set_names=$(clean_mode_env "$agent_vault_dir/run.sh" "${profile_args[@]}" bash -c 'for n in "$@" HTTPS_PROXY SSL_CERT_FILE NODE_EXTRA_CA_CERTS REQUESTS_CA_BUNDLE; do [ -n "${!n-}" ] && echo "$n"; done' _ $names 2>/dev/null)
	for name in $names HTTPS_PROXY SSL_CERT_FILE NODE_EXTRA_CA_CERTS REQUESTS_CA_BUNDLE; do
		if [ -n "$(agent_vault_skipped_reason "$name")" ]; then
			if grep -qx "$name" <<<"$set_names"; then
				fail "run:$name" "skipped ($(agent_vault_skipped_reason "$name")) but still set by run.sh"
			else
				skip "run:$name" "$(agent_vault_skipped_reason "$name"); left unset by run.sh"
			fi
		elif grep -qx "$name" <<<"$set_names"; then
			pass "run:$name" "set for the command by run.sh"
		else
			fail "run:$name" "not set by run.sh"
		fi
	done
}

check_no_global_proxy() {
	local value sandbox_proxy=0
	for value in "${HTTPS_PROXY-}" "${https_proxy-}"; do
		[ -n "$value" ] || continue
		if [ "$agent_vault_broker" = 1 ] && is_loopback_proxy "$value"; then
			sandbox_proxy=1
			continue
		fi
		fail "no-global-proxy" "HTTPS_PROXY is exported in this shell; it must only exist inside run.sh"
		return
	done
	if [ "$sandbox_proxy" = 1 ]; then
		pass "no-global-proxy" "HTTPS_PROXY is only the loopback proxy of the sandbox"
	else
		pass "no-global-proxy" "HTTPS_PROXY is not exported in this shell"
	fi
}

check_profile() {
	local profile=$1 refs=() ref inner
	agent_vault_use_profile "$profile" || { fail "profile:$profile" "profile file missing"; return; }
	echo
	echo "== profile $profile: namespace and env =="
	agent_vault_resolve
	check_namespace_listing
	check_run_env "$profile"
	while IFS= read -r ref; do
		[ -z "$ref" ] || refs+=(--ref "$ref")
	done <<<"$agent_vault_resolved_refs"
	if [ ${#refs[@]} -eq 0 ]; then
		fail "profile:$profile" "no credential resolved, so nothing can be probed through the vault"
		return
	fi
	AGENT_VAULT_CHECK_NAMES=$(sed -E 's/=.*//' <<<"$agent_vault_resolved_refs" | tr '\n' ' ')
	AGENT_VAULT_CHECK_SKIPPED=$(agent_vault_skipped_names | tr '\n' ' ')
	export AGENT_VAULT_CHECK_NAMES AGENT_VAULT_CHECK_SKIPPED
	[ "$agent_vault_broker" = 1 ] && export_outer_proxy
	agent_vault_build_run_prefix
	"${agent_vault_run_prefix[@]}" "${refs[@]}" -- bash "${BASH_SOURCE[0]}" --inside-vault "$profile"
	inner=$?
	[ "$inner" -eq 0 ] || fail "profile:$profile" "the checks through the vault failed"
}

outside_vault() {
	local profile
	echo "== opt-out and token handling =="
	check_prerequisites || { summary; exit 2; }
	check_opt_out_unchanged
	check_bad_token
	check_env_overrides_ignored
	check_no_global_proxy
	while IFS= read -r profile; do
		check_profile "$profile"
	done < <(agent_vault_profiles)
	summary
	echo
	echo "overall: $([ "$failed" -eq 0 ] && echo PASS || echo FAIL)"
	[ "$failed" -eq 0 ]
}

if [ "${BASH_SOURCE[0]}" = "$0" ]; then
	case ${1:-} in
	--inside-vault) inside_vault "${2:-default}" ;;
	*) outside_vault ;;
	esac
fi
