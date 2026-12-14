# agent-vault (opt-in)

agentmarkd can run through [agent-vault](https://github.com/Barney241/agent-vault), a secrets broker. The process gets a placeholder instead of the Anthropic key, and the vault adds the real key on the way out. Nothing changes until you opt in.

## Turn it on

1. In the vault UI, namespace `agentmark`, create the entry in the checklist below and grant the shared `anthropic` credential to the namespace.
2. Create an agent token for the namespace and save it as `~/.config/agent-vault/agentmark.token` with mode `600`.
3. Put the vault address in `~/.config/agent-vault/addr` (or let the NixOS client module set it in `/etc/set-environment`).
4. Run `scripts/agent-vault/check.sh` from your own terminal. It prints `PASS`, `FAIL` or `SKIP` per check and never a value.
5. Start the server through the wrapper: `scripts/agent-vault/run.sh ./bin/agentmarkd serve`, or `scripts/agent-vault/run.sh go run ./cmd/agentmarkd serve`.

Without the token and address, `run.sh` runs the command unchanged (byte-identical environment). With `AGENT_VAULT_REQUIRED=1` it refuses to start instead of falling back.

## Vault UI checklist (namespace `agentmark`)

| Entry | Host | Header | Access |
| --- | --- | --- | --- |
| `anthropic` | `api.anthropic.com` | `x-api-key` (preset) | shared credential, granted to `agentmark`, `ember` and `kotaAI` |

## What changes for a wrapped command

- `HTTPS_PROXY` points at the vault, with the agent token in the URL. It is set only for the wrapped command, never globally.
- `SSL_CERT_FILE`, `NODE_EXTRA_CA_CERTS`, `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE` and `GIT_SSL_CAINFO` point at the vault CA.
- `ANTHROPIC_API_KEY` holds a placeholder. The real value is never in the environment.
- A placeholder anywhere but its credential header is refused (400). A host outside the namespace is refused at `CONNECT` (403).
- Do not set `ANTHROPIC_API_KEY_FILE` for a wrapped command: the file wins over the variable and would put the real key back in the process.
- Run agentmarkd directly, not through `docker compose`: the container does not receive the wrapper's environment.
- Any other host agentmarkd calls from a wrapped process is refused with 403. Export `NO_PROXY` for those hosts first.

## Clients

| Client | Honours `HTTPS_PROXY` and the CA | Note |
| --- | --- | --- |
| Judge (`internal/judge`, Anthropic SDK) | yes | Uses Go's default transport. `TestAnthropicClientTunnelsThroughHTTPSProxy` fails if that changes. |
| `agentmark` CLI, `e2e` harness | not wired | They never send the Anthropic key. `make e2e-record` passes the key to the `claude` CLI from `ANTHROPIC_API_KEY_FILE`, outside the vault. |

## Not migrated

| Variable | Why |
| --- | --- |
| `AGENTMARK_ADMIN_SECRET` | Inbound: the organizer view compares it against what a browser sends. It is never sent anywhere. |
| `OSS_STATS_TOKEN` | Only inside the vendored `tasks/whiteboard-tags` fixture repo, not used by agentmark itself. |

## Sandbox

`.claude/settings.json` denies writes to `scripts/agent-vault`, the settings files, the env files and `secrets/`, and denies reads of `~/.config/agent-vault`. An agent cannot repoint the wiring or read the token.

### Broker mode

A sandboxed command cannot read the token file or dial the vault. When the host runs a broker for the sandbox, it sets `AGENT_VAULT_BROKER=127.0.0.1:<port>` and the broker adds the token on the host side. The scripts switch to broker mode when `AGENT_VAULT_BROKER` is set and no token file is readable:

- `check.sh` runs `agent-vault agent broker --self-test` as its prerequisite check and skips the bad-token checks.
- `run.sh` and `check.sh` call `agent-vault agent status|run` without `--token-file`, and the vault address file is not needed.
- Databases are reachable only inside `run.sh`, because `agent env` refuses database refs in broker mode and `agent run` gives them loopback forwarder URLs.

With a readable token file, the scripts behave as before.

## Failure modes

| Situation | Result |
| --- | --- |
| No token, address or trusted CLI | Command runs unchanged. With `AGENT_VAULT_REQUIRED=1`, exit 1. |
| Token file not owned by you or not mode 400/600 | Same as above. |
| Vault unreachable | Degrades to unchanged. With `AGENT_VAULT_REQUIRED=1`, exit 1. |
| Token rejected | The CLI exits 4. `check.sh` reports it. |
| `AGENT_VAULT_ADDR`, `AGENT_VAULT_TOKEN` or `AGENT_VAULT_BIN` set in the environment | Ignored. The address comes only from `~/.config/agent-vault/addr` or `/etc/set-environment`, the binary only from system or Nix paths. |

## Check

```
scripts/agent-vault/check.sh
```

Run it from your own terminal. It resolves refs, checks tunnels, probes the credential, proves the opt-out is unchanged and the token fails closed, and ends with `overall: PASS` or `overall: FAIL`.
