agent_vault_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
agent_vault_repo_root=$(cd "$agent_vault_dir/../.." && pwd -P)
agent_vault_home=${HOME:-}
agent_vault_user=${USER:-$(id -un 2>/dev/null || true)}
agent_vault_token_root=$agent_vault_home/.config/agent-vault
agent_vault_token_file=$agent_vault_token_root/agentmark.token
agent_vault_timeout_seconds=5
case ${AGENT_VAULT_TIMEOUT:-} in
[1-9] | [1-2][0-9] | 30) agent_vault_timeout_seconds=$AGENT_VAULT_TIMEOUT ;;
esac
agent_vault_state=out
agent_vault_attempted=0
agent_vault_resolved_refs=""
agent_vault_skipped_refs=""
agent_vault_listing=""
agent_vault_refs_file=$agent_vault_dir/refs.env

agent_vault_profile_file() {
	case $1 in
	default) printf '%s' "$agent_vault_dir/refs.env" ;;
	*) printf '%s' "$agent_vault_dir/refs.$1.env" ;;
	esac
}

agent_vault_use_profile() {
	local pattern='^[a-z][a-z0-9-]*$' file
	[[ $1 =~ $pattern ]] || {
		echo "agent-vault: a profile name is lowercase letters, digits and dashes" >&2
		return 1
	}
	file=$(agent_vault_profile_file "$1")
	[ -f "$file" ] && [ ! -L "$file" ] || {
		echo "agent-vault: no profile named $1 (expected $file)" >&2
		return 1
	}
	agent_vault_refs_file=$file
}

agent_vault_profiles() {
	local file name
	for file in "$agent_vault_dir"/refs.env "$agent_vault_dir"/refs.*.env; do
		[ -f "$file" ] || continue
		name=${file##*/}
		if [ "$name" = refs.env ]; then
			name=default
		else
			name=${name#refs.}
			name=${name%.env}
		fi
		printf '%s\n' "$name"
	done
}

agent_vault_untrusted_path() {
	local scratch=${TMPDIR:-/tmp}
	case $1 in
	"$agent_vault_repo_root"/* | /tmp/* | /private/tmp/* | /var/tmp/* | "${scratch%/}"/*) return 0 ;;
	esac
	return 1
}

agent_vault_find() {
	local dir candidate real
	for dir in /run/current-system/sw/bin "/etc/profiles/per-user/$agent_vault_user/bin" "$agent_vault_home/.nix-profile/bin" /nix/var/nix/profiles/default/bin /opt/homebrew/bin /usr/local/bin /usr/bin /bin; do
		candidate=$dir/$1
		[ -f "$candidate" ] && [ -x "$candidate" ] || continue
		real=$(readlink -f "$candidate" 2>/dev/null || printf '%s' "$candidate")
		agent_vault_untrusted_path "$real" && continue
		printf '%s' "$candidate"
		return 0
	done
	return 1
}

agent_vault_pick_bin() {
	local real
	if [ -n "${AGENT_VAULT_BIN:-}" ]; then
		real=$(readlink -f "$AGENT_VAULT_BIN" 2>/dev/null || true)
		case $real in
		/nix/store/*/agent-vault)
			if [ -f "$real" ] && [ -x "$real" ]; then
				printf '%s' "$real"
				return 0
			fi
			;;
		esac
		echo "agent-vault: ignoring AGENT_VAULT_BIN, it must resolve to a file named agent-vault inside /nix/store" >&2
	fi
	agent_vault_find agent-vault || true
}

agent_vault_owned_file_problem() {
	local file=$1 modes=$2 mode
	if [ -L "$file" ] || [ ! -f "$file" ]; then
		echo "is not a regular file"
		return 0
	fi
	if [ ! -O "$file" ]; then
		echo "is not owned by you"
		return 0
	fi
	mode=$(stat -c '%a' "$file" 2>/dev/null || stat -f '%Lp' "$file" 2>/dev/null || true)
	case " $modes " in
	*" $mode "*) [ -r "$file" ] || echo "is not readable" ;;
	*) echo "has mode ${mode:-unknown}, want $modes" ;;
	esac
}

agent_vault_normalize_addr() {
	local pattern='^(https://)?([A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?)(:[0-9]{1,5})?$'
	[[ $1 =~ $pattern ]] || return 1
	printf '%s%s' "${BASH_REMATCH[2]}" "${BASH_REMATCH[4]}"
}

agent_vault_system_addr() {
	local file line owner
	for file in /etc/set-environment /etc/static/set-environment; do
		[ -f "$file" ] || continue
		owner=$(stat -L -c '%u' "$file" 2>/dev/null || stat -L -f '%u' "$file" 2>/dev/null || true)
		[ "$owner" = 0 ] || continue
		line=$(grep -E '^export AGENT_VAULT_ADDR=' "$file" 2>/dev/null | tail -n 1 || true)
		line=${line#export AGENT_VAULT_ADDR=}
		line=${line#[\"\']}
		line=${line%[\"\']}
		[ -n "$line" ] || continue
		printf '%s' "$line"
		return 0
	done
	return 1
}

agent_vault_read_addr() {
	local file=$agent_vault_token_root/addr problem raw=""
	if [ -e "$file" ] || [ -L "$file" ]; then
		problem=$(agent_vault_owned_file_problem "$file" "400 600 644")
		if [ -n "$problem" ]; then
			echo "agent-vault: ignoring $file, it $problem" >&2
			return 1
		fi
		IFS= read -r raw <"$file" || true
	else
		raw=$(agent_vault_system_addr || true)
	fi
	[ -n "$raw" ] || return 1
	agent_vault_normalize_addr "$raw" || {
		echo "agent-vault: ignoring the vault address, it must be host[:port] or https://host[:port] without credentials" >&2
		return 1
	}
}

if [ -n "${AGENT_VAULT_TOKEN_FILE:-}" ]; then
	case $AGENT_VAULT_TOKEN_FILE in
	*/../* | */..) echo "agent-vault: ignoring AGENT_VAULT_TOKEN_FILE with '..' in it" >&2 ;;
	"$agent_vault_token_root"/*) agent_vault_token_file=$AGENT_VAULT_TOKEN_FILE ;;
	*) echo "agent-vault: ignoring AGENT_VAULT_TOKEN_FILE outside $agent_vault_token_root" >&2 ;;
	esac
fi

agent_vault_broker=0
agent_vault_token_args=(--token-file "$agent_vault_token_file")
if [ -n "${AGENT_VAULT_BROKER:-}" ] && [ ! -r "$agent_vault_token_file" ]; then
	agent_vault_broker=1
	agent_vault_token_args=()
fi

agent_vault_bin=""
agent_vault_addr=""
if [ "$agent_vault_broker" = 1 ]; then
	agent_vault_bin=$(agent_vault_pick_bin)
elif [ -e "$agent_vault_token_file" ] || [ -L "$agent_vault_token_file" ]; then
	agent_vault_bin=$(agent_vault_pick_bin)
	agent_vault_addr=$(agent_vault_read_addr || true)
fi

agent_vault_required() {
	[ "${AGENT_VAULT_REQUIRED:-}" = 1 ]
}

agent_vault_degrade() {
	if agent_vault_required; then
		echo "agent-vault: $1 (AGENT_VAULT_REQUIRED=1, stopping)" >&2
		return 1
	fi
	echo "agent-vault: $1; the vault is not applied by this run, variables already in the environment stay as they are" >&2
	agent_vault_state=out
}

agent_vault_run_with_deadline() {
	local pid watcher status
	"$@" &
	pid=$!
	(
		sleep "$agent_vault_timeout_seconds"
		kill "$pid"
	) >/dev/null 2>&1 &
	watcher=$!
	wait "$pid" 2>/dev/null
	status=$?
	kill "$watcher" 2>/dev/null
	wait "$watcher" 2>/dev/null
	[ "$status" -lt 128 ] || status=124
	return "$status"
}

agent_vault_cli() {
	local timeout_bin subcommand=$1 vault_args=()
	shift
	[ "$agent_vault_broker" = 1 ] || vault_args=(--vault "$agent_vault_addr")
	timeout_bin=$(agent_vault_find timeout || agent_vault_find gtimeout || true)
	if [ -n "$timeout_bin" ]; then
		"$timeout_bin" "$agent_vault_timeout_seconds" env -u AGENT_VAULT_ADDR -u AGENT_VAULT_TOKEN "$agent_vault_bin" agent "$subcommand" "${vault_args[@]}" "$@"
	else
		agent_vault_run_with_deadline env -u AGENT_VAULT_ADDR -u AGENT_VAULT_TOKEN "$agent_vault_bin" agent "$subcommand" "${vault_args[@]}" "$@"
	fi
}

agent_vault_run_prefix=()

agent_vault_build_run_prefix() {
	agent_vault_run_prefix=(env -u AGENT_VAULT_ADDR -u AGENT_VAULT_TOKEN "$agent_vault_bin" agent run)
	[ "$agent_vault_broker" = 1 ] || agent_vault_run_prefix+=(--vault "$agent_vault_addr" "${agent_vault_token_args[@]}")
}

agent_vault_status_message() {
	case $1 in
	3) echo "the vault is unreachable" ;;
	4) echo "the vault rejected the token" ;;
	124) echo "the vault did not answer within ${agent_vault_timeout_seconds}s" ;;
	*) echo "the agent-vault CLI failed (exit $1)" ;;
	esac
}

agent_vault_token_problem() {
	agent_vault_owned_file_problem "$agent_vault_token_file" "400 600"
}

agent_vault_activate() {
	local problem status
	agent_vault_state=out
	if [ "$agent_vault_broker" = 1 ]; then
		agent_vault_attempted=1
		if [ -z "$agent_vault_bin" ]; then
			agent_vault_degrade "AGENT_VAULT_BROKER is set but no trusted agent-vault CLI was found (Nix profile or system paths only; none under the repo or a temp dir)"
			return
		fi
		agent_vault_cli broker --self-test >/dev/null 2>&1
		status=$?
		if [ "$status" -eq 0 ]; then
			agent_vault_state=active
			return 0
		fi
		agent_vault_degrade "the broker self-test failed: $(agent_vault_status_message "$status")"
		return
	fi
	if [ ! -e "$agent_vault_token_file" ] && [ ! -L "$agent_vault_token_file" ]; then
		agent_vault_required || return 0
		agent_vault_attempted=1
		agent_vault_degrade "no token file at $agent_vault_token_file"
		return
	fi
	agent_vault_attempted=1
	problem=$(agent_vault_token_problem)
	if [ -n "$problem" ]; then
		agent_vault_degrade "the token file $problem"
		return
	fi
	if [ -z "$agent_vault_bin" ]; then
		agent_vault_degrade "the token file exists but no trusted agent-vault CLI was found (Nix profile or system paths only; none under the repo or a temp dir)"
		return
	fi
	if [ -z "$agent_vault_addr" ]; then
		agent_vault_degrade "the token file exists but no trusted vault address was found (put it in $agent_vault_token_root/addr; AGENT_VAULT_ADDR from the environment is not used)"
		return
	fi
	if [ -n "${AGENT_VAULT_ADDR:-}" ] && [ "${AGENT_VAULT_ADDR#https://}" != "$agent_vault_addr" ]; then
		echo "agent-vault: AGENT_VAULT_ADDR in the environment differs from the trusted address and is not used" >&2
	fi
	agent_vault_cli status --token-file "$agent_vault_token_file" >/dev/null 2>&1
	status=$?
	if [ "$status" -eq 0 ]; then
		agent_vault_state=active
		return 0
	fi
	agent_vault_degrade "$(agent_vault_status_message "$status")"
}

agent_vault_all_refs() {
	grep -E '^[A-Za-z_][A-Za-z0-9_]*=vault://' "$agent_vault_refs_file"
}

agent_vault_exec_with_refs() {
	local refs=() ref problem name unset_args=()
	while IFS= read -r ref; do
		[ -z "$ref" ] || refs+=(--ref "$ref")
	done <<<"$agent_vault_resolved_refs"
	while IFS= read -r name; do
		[ -z "$name" ] || unset_args+=(-u "$name")
	done < <(agent_vault_skipped_names)
	if [ ${#refs[@]} -eq 0 ]; then
		if agent_vault_required; then
			echo "agent-vault: no credential resolved (AGENT_VAULT_REQUIRED=1, stopping)" >&2
			return 1
		fi
		[ ${#unset_args[@]} -eq 0 ] || exec env "${unset_args[@]}" "$@"
		exec "$@"
	fi
	if [ "$agent_vault_broker" = 1 ]; then
		if [ -z "$agent_vault_bin" ]; then
			agent_vault_degrade "no trusted agent-vault CLI" || return 1
		else
			agent_vault_build_run_prefix
			exec env ${unset_args[@]+"${unset_args[@]}"} "${agent_vault_run_prefix[@]}" "${refs[@]}" -- "$@"
		fi
		exec "$@"
	fi
	problem=$(agent_vault_token_problem)
	if [ -n "$problem" ]; then
		agent_vault_degrade "the token file $problem" || return 1
	elif [ -z "$agent_vault_bin" ] || [ -z "$agent_vault_addr" ]; then
		agent_vault_degrade "no trusted agent-vault CLI or vault address" || return 1
	else
		agent_vault_build_run_prefix
		exec env ${unset_args[@]+"${unset_args[@]}"} "${agent_vault_run_prefix[@]}" "${refs[@]}" -- "$@"
	fi
	exec "$@"
}

agent_vault_can_resolve() {
	agent_vault_cli env "${agent_vault_token_args[@]}" --format json "$@" >/dev/null 2>&1
}

listing_has_ref() {
	local listing=$1 ref=$2
	if command -v jq >/dev/null; then
		jq -e --arg ref "$ref" '[(.credentials // [])[], (.databases // [])[]] | any(.ref == $ref)' <<<"$listing" >/dev/null 2>&1
	else
		grep -qF -e "\"ref\":\"$ref\"" -e "\"ref\": \"$ref\"" <<<"$listing"
	fi
}

agent_vault_ref_kind() {
	case ${1#vault://*/} in
	postgres/* | redis/*) echo database ;;
	*) echo credential ;;
	esac
}

agent_vault_load_listing() {
	[ -n "$agent_vault_listing" ] || agent_vault_listing=$(agent_vault_cli status "${agent_vault_token_args[@]}" --json 2>/dev/null) || agent_vault_listing=""
	[ -n "$agent_vault_listing" ]
}

agent_vault_database_listener_up() {
	command -v jq >/dev/null || return 1
	jq -e --arg ref "$2" '[(.databases // [])[] | select(.ref == $ref) | .port] | any(type == "number" and . > 0)' <<<"$1" >/dev/null 2>&1
}

agent_vault_skip_reason() {
	local ref=$1
	agent_vault_load_listing || { echo "the vault listing is unavailable"; return 0; }
	listing_has_ref "$agent_vault_listing" "$ref" || { echo "not granted to this namespace"; return 0; }
	[ "$(agent_vault_ref_kind "$ref")" = database ] || return 1
	command -v jq >/dev/null || { echo "jq is not installed, so its database listener cannot be confirmed"; return 0; }
	agent_vault_database_listener_up "$agent_vault_listing" "$ref" && return 1
	echo "the vault advertises no database listener for it"
}

agent_vault_record_skip() {
	local name=${1%%=*} reason
	reason=$(agent_vault_skip_reason "${1#*=}") || reason="the vault could not serve it"
	agent_vault_skipped_refs="$agent_vault_skipped_refs$name"$'\t'"$reason"$'\n'
	echo "agent-vault: skipped $name: $reason" >&2
}

agent_vault_skipped_names() {
	cut -f1 <<<"$agent_vault_skipped_refs" | grep -v '^$' || true
}

agent_vault_skipped_reason() {
	awk -F'\t' -v name="$1" '$1 == name { print $2; exit }' <<<"$agent_vault_skipped_refs"
}

agent_vault_skip_unserved() {
	local ref served=""
	agent_vault_load_listing || true
	for ref in "$@"; do
		if grep -qxF -- "$ref" <<<"$agent_vault_resolved_refs"; then
			if [ "$(agent_vault_ref_kind "${ref#*=}")" = database ] && agent_vault_skip_reason "${ref#*=}" >/dev/null; then
				agent_vault_record_skip "$ref"
				continue
			fi
			served="$served$ref"$'\n'
		else
			agent_vault_record_skip "$ref"
		fi
	done
	agent_vault_resolved_refs=$served
}

agent_vault_resolve() {
	local refs=() ref status skipped listing
	agent_vault_resolved_refs=""
	agent_vault_skipped_refs=""
	agent_vault_listing=""
	while IFS= read -r ref; do refs+=("$ref"); done < <(agent_vault_all_refs)
	if [ ${#refs[@]} -eq 0 ]; then
		agent_vault_degrade "refs.env lists no credentials"
		return
	fi
	if [ "$agent_vault_broker" = 1 ]; then
		listing=$(agent_vault_cli status "${agent_vault_token_args[@]}" --json 2>/dev/null)
		status=$?
		if [ "$status" -ne 0 ]; then
			agent_vault_degrade "$(agent_vault_status_message "$status")"
			return
		fi
		agent_vault_listing=$listing
		for ref in "${refs[@]}"; do
			listing_has_ref "$listing" "${ref#*=}" && agent_vault_resolved_refs="$agent_vault_resolved_refs$ref"$'\n'
		done
	else
		agent_vault_can_resolve "${refs[@]}"
		status=$?
		if [ "$status" -eq 0 ]; then
			agent_vault_resolved_refs=$(printf '%s\n' "${refs[@]}")
		else
			case $status in
			3 | 4 | 124)
				agent_vault_degrade "$(agent_vault_status_message "$status")"
				return
				;;
			esac
			for ref in "${refs[@]}"; do
				agent_vault_can_resolve "$ref"
				status=$?
				case $status in
				0) agent_vault_resolved_refs="$agent_vault_resolved_refs$ref"$'\n' ;;
				3 | 4 | 124)
					agent_vault_resolved_refs=""
					agent_vault_degrade "$(agent_vault_status_message "$status")"
					return
					;;
				esac
			done
		fi
	fi
	agent_vault_skip_unserved "${refs[@]}"
	[ -n "$agent_vault_skipped_refs" ] || return 0
	if agent_vault_required; then
		skipped=$(agent_vault_skipped_names | tr '\n' ' ')
		agent_vault_resolved_refs=""
		agent_vault_degrade "not usable through the vault: ${skipped% }"
		return
	fi
	return 0
}
