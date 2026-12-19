# Connect a client to the workspace

How to connect an agent on your laptop to [MCP](mcp.md) in the workspace. You need the
address, `https://<workspace>/mcp` (with `just start`, `http://localhost:8080/mcp`), and the
value of `MCP_TOKEN`.

## Keep the token out of files

Most clients read the token from an environment variable, `WORKSPACE_MCP_TOKEN` in the
examples. Set it in the shell that starts the client. On macOS, the keychain can hold the
token:

```bash
security add-generic-password -s workspace-mcp -a "$USER" -w     # once; asks for the token
export WORKSPACE_MCP_TOKEN="$(security find-generic-password -s workspace-mcp -w)"
```

The second line can go into `~/.zshrc`. On Linux, `secret-tool` does the same. Applications
started from the Dock or a menu do not see such variables; start them from that shell.

The examples call the server `my-workspace` and configure it for your user, not for a project,
so nothing ends up in a repository.

## Allow the tools, and the laptop's shell

Each section shows how to allow all tools of the workspace without a question each time. They
can only do what [the agent](mcp.md#what-it-cannot-reach) can.

Each section also shows how to switch off the client's own shell, so that its commands run only
in the workspace. The client's other tools, such as those that edit files on the laptop, stay
on. [Moving files](mcp.md#move-files) needs the laptop's shell with `curl`; without it, let
the client ask before each shell command, which is the usual default, or run the command
yourself.

## Claude Code

```bash
claude mcp add --scope user --transport http my-workspace https://<workspace>/mcp \
  --header 'Authorization: Bearer ${WORKSPACE_MCP_TOKEN}'
```

The single quotes matter: they keep the variable's name, not its value, in the configuration.
The name `workspace` is reserved in Claude Code.

- **Check:** `claude mcp list` says `Connected`.
- **Allow:** add `"mcp__my-workspace__*"` to `permissions.allow` in `~/.claude/settings.json`, or
  start with `claude --allowedTools 'mcp__my-workspace__*'`.
- **No laptop shell:** `claude --disallowedTools Bash`.

## Codex

```bash
codex mcp add my-workspace --url https://<workspace>/mcp --bearer-token-env-var WORKSPACE_MCP_TOKEN
```

- **Check:** `/mcp` in a session lists the tools. `codex mcp list` shows only the configuration.
- **Allow:** in `~/.codex/config.toml`, add a line to the server's section:

  ```toml
  [mcp_servers.my-workspace]
  default_tools_approval_mode = "approve"
  ```

- **No laptop shell:** `codex --disable shell_tool`.

## Antigravity

Antigravity does not fill in variables in headers, so the token itself is in
`~/.gemini/config/mcp_config.json`, which only you can read. Do not use the `.agents` folder of
a project for it. The app, the command line, and the IDE share the file.

```bash
agy mcp add --header "Authorization: Bearer $WORKSPACE_MCP_TOKEN" my-workspace https://<workspace>/mcp
```

- **Check:** `/mcp` in a session says `connected`. `agy mcp list` shows only the configuration.
- **Allow:** in `~/.gemini/antigravity-cli/settings.json` for the command line, or in the
  permission settings of the app:

  ```json
  { "permissions": { "allow": ["mcp(my-workspace/*)"] } }
  ```

- **No laptop shell:** add `"deny": ["command(*)"]` beside `allow`.

## OpenCode

```bash
opencode mcp add my-workspace --global --url https://<workspace>/mcp \
  --header 'Authorization=Bearer {env:WORKSPACE_MCP_TOKEN}'
```

- **Check:** `opencode mcp list`.
- **Allow:** in `~/.config/opencode/opencode.json`; the last matching rule wins:

  ```json
  { "permissions": [{ "action": "my-workspace_*", "resource": "*", "effect": "allow" }] }
  ```

- **No laptop shell:** add the rule `{ "action": "shell", "resource": "*", "effect": "deny" }`.

These are the names of OpenCode 2; version 1 uses others.

## Pi

```bash
pi mcp add my-workspace --url https://<workspace>/mcp --bearer-token-env-var WORKSPACE_MCP_TOKEN
```

- **Check:** `pi mcp list` connects and lists the tools.
- **Allow:** nothing to do; Pi does not ask before tool calls, neither in the workspace nor on the
  laptop.
- **No laptop shell:** `pi --exclude-tools bash`.

Pi reaches the tools through scripts by default. To offer them to the model directly, add
`"exposure": "direct"` to the server in `~/.pi/agent/mcp.json`.

## If it does not connect

| Answer | Reason |
|--------|--------|
| 401 | The token is missing or wrong, often because the variable is not set where the client started, or because a proxy removes the `Authorization` header |
| 403 | The workspace has no login and you used another name than `localhost`, or a proxy in front refuses the request |
| 404 | MCP is off. The container log [says why](mcp.md#switch-it-on-and-off) |
| A login page or a redirect | A proxy in front wants a browser login, which these clients cannot give |
