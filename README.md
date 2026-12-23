# ninjaone-mcp

An MCP server for the [NinjaOne](https://www.ninjaone.com/) RMM public API v2, written in Go. It serves over stdio or streamable HTTP and is packaged as a Nix flake with a NixOS module.

The server is read-only by default. Writes are turned on per **capability** (tickets, scripts, device actions, ...), every write needs a reason that goes to the audit log, and tenant administration is never exposed at all.

## Tools

| Group | Tools |
|---|---|
| core (always on) | `ninjaone_status` (auth, scopes and reachability probe), `ninjaone_api` (GET any `/v2/` path), `ninjaone_api_write` (other methods, capability-gated) |
| inventory | `ninjaone_organization`, `ninjaone_location`, `ninjaone_device` (list, list_detailed, search, get with console link, dashboard_url, ITAM relationships), `ninjaone_device_detail` (disks, volumes, software, services, geolocation history, ...), `ninjaone_report` (fleet-wide `/v2/queries/*`), `ninjaone_lookup` (policies and their conditions, device roles, groups, ITAM asset relationships and types), `ninjaone_tag` (asset tags), `ninjaone_software_license` (seats and assignments), `ninjaone_user`, `ninjaone_script` (automation library, scheduled tasks, per-device options), and with a capability enabled `ninjaone_device_action_write` |
| alerts | `ninjaone_alert`, `ninjaone_activity` (activity log and running jobs) |
| patching | `ninjaone_patch` (OS and software; pending and installs; per device or fleet) |
| docs | `ninjaone_custom_field` (incl. detailed fleet reports), `ninjaone_document` (incl. checklists, checklist templates, related items), `ninjaone_kb_article` |
| ticketing | `ninjaone_ticket` (get, boards, board_run, log entries, lookups) |
| backup | `ninjaone_backup` (jobs, integrity-check jobs, usage) |

Every tool takes an `action`. A tool's writes live on a separate `<tool>_write` tool (`ninjaone_ticket_write`, `ninjaone_script_write` run, `ninjaone_tag_write` merge, ...), registered only when one of its capabilities is enabled. Every tool not ending in `_write` is read-only, so a client can allow the read tools and leave each `*_write` one to prompt. The NixOS module does that for Claude Code, from `internal/tools/claude_read_tools.json` (a test keeps it equal to the served read tools). Lists:
- return a brief field set unless you pass `fields`;
- cap results at 200 items and 60 KiB, adding a `_truncation` note when they have to cut;
- return `next_cursor` when there is more. Pass it back as `cursor`. It hides NinjaOne's six different paging schemes.

Timestamps come back as RFC 3339 UTC. Device filters (`df`) support AND but not OR, and hide pending devices unless you ask for `status = PENDING`.

## Write capabilities

All are off by default. A disabled capability's actions are removed from the `_write` tool schemas (the tool itself disappears when none is left) and also refused by the handler.

| Flag | Unlocks |
|---|---|
| `--allow-tickets` | ticket create, update (needs the ticket's `version`), comment; sent as a signed-in user with [user context](#user-context-running-scripts-and-ticket-writes) |
| `--allow-documentation` | documents, templates, KB articles, checklists, related items, attachments, tags |
| `--allow-custom-fields` | custom field values on devices, organizations, locations, end users |
| `--allow-device-maintenance` | maintenance mode, alert reset, patch scans |
| `--allow-device-actions` | reboot, Windows service control/configure, patch install, policy-override reset, backup integrity check/throttle |
| `--allow-scripts` | `script/run`: scripts and built-in actions, often as SYSTEM; needs [user context](#user-context-running-scripts-and-ticket-writes) |
| `--allow-device-admin` | device edit/move, owner, approve/reject, decommission, organization and location create/edit, ITAM, licenses |

**Never exposed**, whatever the flags: custom-field definitions and global values, policies and policy mappings, node roles, tabs, users/roles/contacts, webhooks, installer generation and installer download links (even over GET), organization archive, billing and vulnerability imports.

Why capabilities rather than create/update/delete flags: every NinjaOne write needs the same `management` OAuth scope, so neither HTTP verbs nor scopes tell a ticket comment apart from running code as SYSTEM. See [ADR 0001](docs/adr/0001-capability-flags-not-verb-flags.md).

**Write safety:**
- Every write requires `reason`. It goes to NinjaOne where the API takes one (reboot reason, maintenance message) and always to the audit log, with `x-nj-request-id`.
- Device actions and scripts take exactly one device per call. Record writes (documents, KB articles) may batch up to `--max-bulk` (50).
- Forced reboot, decommission and script run need `confirm` equal to the device's display name. A mismatch fails before anything is sent.
- Disruptive device actions (reboots, script runs, patch installs, service control, policy-override resets, decommission) also ask **you** to approve them through the client's elicitation prompt, when the client supports elicitation. Decline or cancel and nothing is sent. Clients without elicitation keep the reason and `confirm` checks only. `ninjaone_api_write` calls to the same routes ask too. An approval covers only the exact call it was given for (same tool and arguments, including reason), is single-use and expires after 10 minutes. Tick "Apply to the rest of this batch" and, for 10 minutes, the same tool and arguments on other devices (only `id` and `confirm` differ; `confirm` is still checked) run without asking.
- Device actions return a **dispatch**: queued to the agent but not confirmed as done. The reply says how to check the device's activities for the outcome.
- Writes are never retried automatically. NinjaOne actions have no idempotency key, so a retried reboot is a second reboot.
- `ninjaone_api_write` maps every write route in NinjaOne's spec to a capability or to "never" (a test enforces this), and refuses routes it cannot classify.

## Configuration

| Flag | Env | Default |
|---|---|---|
| `--region` (`app`, `us`, `us2`, `eu`, `ca`, `oc`, `fed`) | `NINJAONE_REGION` | one of region/base URL required |
| `--base-url` | `NINJAONE_BASE_URL` | https only, except to loopback |
| `--client-id` | `NINJAONE_CLIENT_ID` | required, or a file below |
| `--client-id-file` | `NINJAONE_CLIENT_ID_FILE` | the systemd credential `client-id`; wins over `--client-id` |
| `--client-secret-file` | `NINJAONE_CLIENT_SECRET_FILE` | see below |
| `--scopes` | | all scopes on the app |
| `--allow-<capability>` | | all off |
| `--max-bulk` | | 50 |
| `--tool-groups` | | all |
| `--stdio` / `--http` | | stdio |
| `--addr`, `--path` | | `127.0.0.1:8233`, `/mcp` |
| `--http-auth-token-file` | `NINJAONE_MCP_HTTP_AUTH_TOKEN_FILE` | none (a non-loopback listener requires one) |
| `--web-client-id-file`, `--web-client-secret-file` | `NINJAONE_WEB_CLIENT_ID_FILE`, `NINJAONE_WEB_CLIENT_SECRET_FILE` | the systemd credentials `web-client-id`, `web-client-secret`; [user context](#user-context-running-scripts-and-ticket-writes) is off without them, or with a warning when both named files are missing |
| `--user-token-file` | `NINJAONE_USER_TOKEN_FILE` | `$STATE_DIRECTORY/user-token.json` |
| `--oauth-redirect-url` | `NINJAONE_OAUTH_REDIRECT_URL` | `http://<--addr>/oauth/callback` |
| `--request-timeout`, `--log-level` | `NINJAONE_MCP_LOG_LEVEL` | `30s`, `info` |
| `--version` | | |

**Client secret.** The server looks for it in this order:
1. `--client-secret-file`
2. `NINJAONE_CLIENT_SECRET_FILE`
3. `NINJAONE_CLIENT_SECRET` (logs a warning)
4. the systemd credential `client-secret`

There is no flag that takes the secret directly.

### Getting an API client

1. In NinjaOne, go to **Administration → Apps → API → Client App IDs → Add**. Only system administrators can do this.
2. Set **Application platform** to **API Services (machine-to-machine)**.
3. Pick the scopes:
   - `monitoring` is read-only and enough for a read-only server;
   - `management` is needed for **every** write;
   - `control` is remote access, which no tool uses.
4. Under **Allowed grant types**, choose **Client credentials**.
5. Save, then copy the client ID and secret.

`ninjaone_status` shows the scopes the token was actually granted. A 404 from the token endpoint usually means the wrong region.

## User context: running scripts and ticket writes

NinjaOne accepts `script/run` only from a signed-in user, and answers an API Services client with `403 user_context_required`. Other projects report the same for ticket create, update and comment. Client credentials carry no user, so the server needs a second app: a **Web** app, through which one user signs in once. After that the server sends those writes with the user's token, and NinjaOne audits them as that user. Everything else stays on the API Services client.

1. **Create the Web app.** In **Administration → Apps → API → Client App IDs → Add**, pick the **Web** platform, the one with a client secret and a Redirect URI (not API Services, not native or single-page). Set:
   - Redirect URI `http://127.0.0.1:8233/oauth/callback`: this server's listener (`--addr`), path `/oauth/callback`
   - Scopes **Monitoring**, **Management** and **Control**
   - Allowed grant types **Authorization code** and **Refresh token**

   Choose the platform and grant types on the Add form: the Edit view hides the platform and shows only Refresh token, so a mistake is hard to see later. Save, then copy the client ID and secret.
2. **Store its ID and secret** next to the API Services ones, on every machine that runs the server. If they are missing when the service starts, it still starts on the API Services client alone, logs a warning, and user-context writes fail until you add them and restart the service:
   ```sh
   printf %s '<web client id>' | sudo install -m 0400 /dev/stdin /persist/secrets/ninjaone-web-client-id
   printf %s '<web client secret>' | sudo install -m 0400 /dev/stdin /persist/secrets/ninjaone-web-client-secret
   ```
3. **Point the server at them.** With the NixOS module:
   ```nix
   services.ninjaone-mcp = {
     webClientIdFile = "/persist/secrets/ninjaone-web-client-id";
     webClientSecretFile = "/persist/secrets/ninjaone-web-client-secret";
     allowScripts = true;
   };
   # On an ephemeral root, keep the refresh token across reboots:
   environment.persistence."/persist".directories = config.services.ninjaone-mcp.persistedPaths;
   ```
   The module copies both, only if both exist, into the service's 0700 runtime directory with a root `ExecStartPre` (they never reach the Nix store, argv or the environment) and gives the service a `StateDirectory` for the token. Without the module: `--web-client-id-file`, `--web-client-secret-file`, and `--user-token-file` unless systemd sets `STATE_DIRECTORY`. User context needs `--http`.
4. **Rebuild, then sign in once.** Ask the model to authorize NinjaOne, or call `ninjaone_status` with `action: authorize`. Open the link it returns in a browser on the server's machine (over SSH, forward port 8233), sign in as the user who should own the runs, and click Authorize. The page says "Authorized", and `ninjaone_status` then shows `user_context.authorized: true`. Each machine signs in once on its own.
5. **Check.** Run a harmless, read-only library script on an online device, then read its output from `ninjaone_activity` (`data.message.params.output`). The run's `START_REQUESTED` activity names the signed-in user (`appUserName`). Reboot and run it again without signing in to confirm the token persisted.

Notes:
- The link works once, for 10 minutes; asking for a new one cancels the old.
- The refresh token rotates on every use and is rewritten in the state directory (`/var/lib/private/ninjaone-mcp/user-token.json`, mode 0600). NinjaOne documents no fixed lifetime for it. One server per token: two servers sharing it would sign each other out.
- To revoke, use NinjaOne's Refresh Token Dashboard or delete the Web app, then authorize again. A rejected token makes those writes fail with a hint to re-authorize; nothing falls back to the app token.
- NinjaOne accepted the IP-literal redirect URI when checked (2026-10-30). If it ever refuses it, register `http://localhost:8233/oauth/callback` instead and set `oauthRedirectUrl` (`--oauth-redirect-url`) to match.
- Ticket writes are routed the same way on other projects' reports; this tenant does not use NinjaOne ticketing, so that is untested here.

## Nix

```nix
{
  inputs.ninjaone-mcp.url = "github:lcleveland/ninjaone-mcp";

  outputs = { nixpkgs, ninjaone-mcp, ... }: {
    nixosConfigurations.host = nixpkgs.lib.nixosSystem {
      modules = [
        ninjaone-mcp.nixosModules.default
        {
          services.ninjaone-mcp = {
            enable = true;
            region = "us2";
            clientId = "<client id>";
            # or, to keep the ID out of the Nix config:
            #   printf %s '<client id>' | sudo install -m 0400 /dev/stdin /persist/secrets/ninjaone-client-id
            # clientIdFile = "/persist/secrets/ninjaone-client-id";
            # sops-nix / agenix path, or a root-only file:
            #   printf %s '<secret>' | sudo install -m 0400 /dev/stdin /persist/secrets/ninjaone-client-secret
            clientSecretFile = "/persist/secrets/ninjaone-client-secret";
            allowTickets = true;
          };
        }
      ];
    };
  };
}
```

The module:
- passes secrets through systemd `LoadCredential` (the optional Web app files through a root `ExecStartPre`), so they never reach the Nix store, argv or the environment;
- with `webClientIdFile`, keeps the user's rotating refresh token in a `StateDirectory` (`persistedPaths`);
- runs the service as a hardened DynamicUser (`systemd-analyze security` scores 1.1);
- refuses a non-loopback listener without `bearerTokenFile`;
- warns when `allowScripts` or `allowDeviceAdmin` is on.

| Option | Default | Notes |
|---|---|---|
| `enable`, `package` | off, this flake's build | |
| `region` / `baseUrl` | | exactly one |
| `clientId` / `clientIdFile` | | exactly one |
| `clientSecretFile` | | the secret file is a runtime path string, never a Nix path |
| `webClientIdFile`, `webClientSecretFile` | none | both or neither; turns on [user context](#user-context-running-scripts-and-ticket-writes) and a `StateDirectory`; missing files at runtime turn it off with a warning, not a failed unit |
| `oauthRedirectUrl` | `http://<listenAddress>:<port>/oauth/callback` | must match the Web app |
| `persistedPaths` | read-only | the state directory, for impermanence |
| `scopes` | `[ ]` (all on the app) | `monitoring`, `management`, `control` |
| `allowTickets`, `allowDocumentation`, `allowCustomFields`, `allowDeviceMaintenance`, `allowDeviceActions`, `allowScripts`, `allowDeviceAdmin` | `false` | one per capability |
| `maxBulk`, `toolGroups` | 50, all | |
| `listenAddress`, `port`, `path` | `127.0.0.1`, 8233, `/mcp` | |
| `bearerTokenFile`, `openFirewall` | none, `false` | |
| `requestTimeout`, `logLevel` | `30s`, `info` | |
| `user`, `group` | DynamicUser | |
| `installCli` | `enable` | binary on PATH |
| `extraArgs`, `environment` | | never put a secret here |
| `claudeCode.permissions`, `claudeCode.serverName` | `true`, `"ninjaone"` | installs `/etc/claude-code/managed-settings.d/ninjaone-mcp.json`: allow each read tool `mcp__<serverName>__<tool>`; `*_write` tools get the normal prompt, where "don't ask again" allows one for good; set `serverName` to the name you gave `claude mcp add` |

To install only the CLI for stdio use on a workstation, set `services.ninjaone-mcp.installCli = true;` and leave `enable` off. `overlays.default` provides `pkgs.ninjaone-mcp`.

### Claude Code

Over HTTP, against the NixOS service:

```sh
claude mcp add --scope user --transport http ninjaone http://127.0.0.1:8233/mcp
```

Over stdio:

```sh
claude mcp add ninjaone -e NINJAONE_REGION=us2 -e NINJAONE_CLIENT_ID=<id> \
  -e NINJAONE_CLIENT_SECRET_FILE=$HOME/.config/ninjaone-mcp/client-secret -- ninjaone-mcp
```

## Checked against us2 (2026-10-02)

- `df` with `%20` for spaces works. `+` is still untested, but the client never sends it.
- The last page of an `after`-paged list is an empty `results` array.
- `/v2/queries/*` page by `cursor` (`{name, count, expires, offset}`). `ts` takes `after <date>` or `before <date>`. Anything else returns `500 InvalidFilterException`.
- The syntax of `of` on `/v2/organizations` is still unknown: `name = …`, `id = 1`, `org = 1` and `org in (1)` all return `500 InvalidFilterException`.
- A client-credentials API client with `monitoring` and `management` scopes can read everything checked, and sees organization 1 and about 480 devices.
- No throttling seen: 100, then 500 concurrent `GET /v2/organizations` all succeeded, the 500 in 0.85 s with none slower than 0.75 s, so nothing was retried. The real limit is higher, or applies elsewhere.
- `script/run` returns `403 user_context_required` for an API client. [User context](#user-context-running-scripts-and-ticket-writes) is the fix: a Web app and one sign-in.

Still unverified: what a throttled response looks like (the client treats a 429 or an HTML page as throttling and retries GETs only), whether technician roles limit an API client, and ticket writes (this tenant does not use NinjaOne ticketing).

## Development

```sh
nix develop            # go, gopls, nixfmt, jq
go test ./...
nix flake check        # package build + Go tests + module eval checks + VM test
nix build .#checks.x86_64-linux.vm   # the VM test alone (about a minute with KVM)
```

The design decisions are recorded on [Map: Go NinjaOne MCP server](https://github.com/lcleveland/ninjaone-mcp/issues/1). Research notes are in [`docs/research/`](docs/research/).
