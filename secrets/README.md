# secrets

compose mounts this directory read-only at `/run/agentmark`. Everything here except this README is gitignored. Both files are optional: without them agentmarkd still starts healthy and logs which feature is off.

| File | Enables | Without it |
|---|---|---|
| `anthropic_api_key` | the LLM judge | logs `judge disabled: no ANTHROPIC_API_KEY configured` |
| `admin_secret` | the organizer admin view (at least 16 characters) | logs `admin view disabled: no AGENTMARK_ADMIN_SECRET configured` |

```sh
printf '%s\n' 'sk-ant-...' > secrets/anthropic_api_key
openssl rand -base64 32 > secrets/admin_secret
chmod 644 secrets/anthropic_api_key secrets/admin_secret
docker compose up -d
```

The container runs as uid 10001, so the files must be world-readable inside the mount. If a file exists but cannot be read, agentmarkd refuses to start and names the file. Restart the container (`docker compose restart agentmarkd`) after changing a secret.

Never commit these files.
