#!/usr/bin/env bash
set -euo pipefail
. "$(dirname "${BASH_SOURCE[0]}")/common.sh"

usage() {
	echo "usage: run.sh [--profile NAME] <command> [args...]" >&2
	exit 2
}

if [ "${1:-}" = --profile ]; then
	[ $# -ge 3 ] || usage
	agent_vault_use_profile "$2" || exit 2
	shift 2
fi
[ $# -gt 0 ] || usage

agent_vault_activate || exit 1
if [ "$agent_vault_state" = active ]; then
	agent_vault_resolve || exit 1
fi
agent_vault_exec_with_refs "$@"
exit 1
