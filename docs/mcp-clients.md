# Connect a client to the workspace

This page shows how to register the workspace with
[Claude Code](#claude-code), [Codex](#codex), [Antigravity](#antigravity),
[OpenCode](#opencode) and [Pi](#pi), and what to check
[if a client doesn't connect](#if-it-does-not-connect). MCP has to be
[switched on](mcp.md#switch-it-on-and-off) first. All commands here run on your
laptop.

## Set the address and token

For the local example, the terminal in which you switched MCP on already has the
token in `WORKSPACE_MCP_TOKEN`. The address is missing:

```bash
MCP_URL=http://127.0.0.1:8080/mcp
```

For a server, `MCP_URL` is its HTTPS address, ending in `/mcp`. The variable
`WORKSPACE_MCP_TOKEN` has to contain the value of `MCP_TOKEN` in the shell that
starts your client, which sends it as `Authorization: Bearer <token>` with every
request. The token doesn't belong in project files or in a chat. On macOS,
Keychain can store it:

```bash
security add-generic-password -s workspace-mcp -a "$USER" -w
export WORKSPACE_MCP_TOKEN="$(security find-generic-password -s workspace-mcp -a "$USER" -w)"
```

The first command asks for the token and is needed once. The second belongs in
each new shell, for example through `~/.zshrc`. On Linux, `secret-tool` does the
same. A desktop application that is started from a menu may not see the
variable, but it does when it is started from the shell.

## Decide what to allow

The examples register the server as `my-workspace` for your user rather than for
one project. It is best to run them in a private folder outside any project, and
to check the connection before you change permissions.

Automatic approval is optional. It lets the client run any command as
[the agent](mcp.md#what-is-not-prevented) without asking you. Disabling the client's own shell keeps
it from running commands on your laptop, but other local tools, such as file
editors, remain available. A client without a local shell can't run `curl`, so
you review and run the [transfer commands](mcp-tools.md#move-files) yourself.

## Claude Code

```bash
claude mcp add --scope user --transport http my-workspace "$MCP_URL" \
  --header 'Authorization: Bearer ${WORKSPACE_MCP_TOKEN}'
```

The single quotes matter: they put the name of the variable into the
configuration, not the token. The name `workspace` is reserved in Claude Code.

- **To check,** `claude mcp list` shows `Connected`.
- **To allow calls,** add `"mcp__my-workspace__*"` to `permissions.allow` in
  `~/.claude/settings.json`, or start with
  `claude --allowedTools 'mcp__my-workspace__*'`.
- **To disable the shell,** use `claude --disallowedTools Bash`.

## Codex

```bash
codex mcp add my-workspace --url "$MCP_URL" --bearer-token-env-var WORKSPACE_MCP_TOKEN
```

- **To check,** `/mcp` in a session shows the tools. `codex mcp list` shows only
  the configuration.
- **To allow calls,** add this line under `[mcp_servers.my-workspace]` in
  `~/.codex/config.toml`:

  ```toml
  default_tools_approval_mode = "approve"
  ```

- **To disable the shell,** use `codex --disable shell_tool`.

## Antigravity

Antigravity doesn't fill in variables in headers, so the token itself ends up in
`~/.gemini/config/mcp_config.json`. Restrict that file to your user, and don't
use the `.agents` folder of a project for it. While the command runs, the token
can also be visible to other processes on your laptop. The application, the
command line and the IDE share the file.

```bash
agy mcp add --header "Authorization: Bearer $WORKSPACE_MCP_TOKEN" my-workspace "$MCP_URL"
```

- **To check,** `/mcp` in a session shows `connected`. `agy mcp list` shows only
  the configuration.
- **To allow calls,** merge this rule into
  `~/.gemini/antigravity-cli/settings.json` for the command line, or change the
  permission settings of the application:

  ```json
  { "permissions": { "allow": ["mcp(my-workspace/*)"] } }
  ```

- **To block shell commands,** add `"deny": ["command(*)"]` beside `allow`.

## OpenCode

```bash
opencode mcp add my-workspace --global --url "$MCP_URL" \
  --header 'Authorization=Bearer {env:WORKSPACE_MCP_TOKEN}'
```

- **To check,** use `opencode mcp list`.
- **To allow calls,** merge this rule into `~/.config/opencode/opencode.json`. The
  last rule that matches wins.

  ```json
  { "permissions": [{ "action": "my-workspace_*", "resource": "*", "effect": "allow" }] }
  ```

- **To block shell commands,** add the rule
  `{ "action": "shell", "resource": "*", "effect": "deny" }`.

These names are those of OpenCode 2. Version 1 uses others.

## Pi

```bash
pi mcp add my-workspace --url "$MCP_URL" --bearer-token-env-var WORKSPACE_MCP_TOKEN
```

- **To check,** `pi mcp list` shows the tools.
- **Permissions** deserve a look first, because Pi can run tools without asking,
  also on the laptop.
- **To disable the shell,** use `pi --exclude-tools bash`.

By default, Pi reaches the tools through scripts. To offer them to the model
directly, add `"exposure": "direct"` to the server in `~/.pi/agent/mcp.json`.

## If it does not connect

The [startup log](mcp.md#switch-it-on-and-off) of the server says whether MCP is
on. For a remote workspace, the [proxy in front of it](container-requirements.md#with-mcp)
is the next thing to check.

| Symptom | What to check |
| --- | --- |
| 401 on `/mcp` | The token in the shell of the client, and whether the proxy passes on `Authorization` |
| 401 on `/mcp/file` | The transfer key may have expired or been used. Ask for a new command |
| 403 | The host and port in `Origin` have to match `Host`. Cross-site POST requests and file transfers by a browser are refused. An outer proxy can also be the cause |
| 404 | The exact path, without a slash at the end, the [image version](images.md#which-tag), and whether MCP is on |
| 429 | Too many requests with a wrong token. The right one still works |
| Login page or redirect | A browser login in front of MCP blocks the client |
| Wrong host or `http` in a transfer command | Correct the [proxy headers](container-requirements.md#one-http-port) before you send a key |
| 413 or an interrupted upload | The [upload limit](mcp-tools.md#move-files), and the limits of the proxy for size and time |

A file that is too large for the proxy can be sent in parts. Split it on the
laptop, for example with `split -b 500m <file>`, upload each part, and join them
in the workspace in the right order with `cat`.
