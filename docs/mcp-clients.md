# Connect a client to the workspace

[Switch on MCP](mcp.md#switch-it-on-and-off), then choose
[Claude Code](#claude-code), [Codex](#codex), [Antigravity](#antigravity),
[OpenCode](#opencode) or [Pi](#pi). Run the commands on your laptop.

## Set the address and token

For the local example, use the same terminal as setup. It already has
`WORKSPACE_MCP_TOKEN`. Set the address there too.

```bash
MCP_URL=http://127.0.0.1:8080/mcp
```

If you chose another local port, change 8080 above. For a server, set
`MCP_URL` to its HTTPS address ending in `/mcp`. The client sends
`Authorization: Bearer <token>` with every request. Export the value of
`MCP_TOKEN` as `WORKSPACE_MCP_TOKEN` in the shell that starts your client.
Keep it out of project files and chat. On macOS you can save it in Keychain.

```bash
security add-generic-password -s workspace-mcp -a "$USER" -w
export WORKSPACE_MCP_TOKEN="$(security find-generic-password -s workspace-mcp -a "$USER" -w)"
```

The first command asks for the token once. Run the second in new shells
or put it in `~/.zshrc`. On Linux you can use `secret-tool`. A desktop app
started from a menu may miss the variable. Start it from the shell instead.

## Decide what to allow

The examples register `my-workspace` for your user. Start in a private
folder outside any project. Check the connection before changing
permissions. Automatic approval is optional and lets the
client run arbitrary commands as [the agent](mcp.md#what-is-not-prevented).
Disabling the client's shell leaves other local tools, such as file
editors, available. Review [transfer commands](mcp-tools.md#move-files)
and run them yourself if the client can't run local `curl`.

## Claude Code

```bash
claude mcp add --scope user --transport http my-workspace "$MCP_URL" \
  --header 'Authorization: Bearer ${WORKSPACE_MCP_TOKEN}'
```

Single quotes keep the variable name in the configuration without expanding it.
The name `workspace` is reserved in Claude Code.

- **Check** `claude mcp list` for `Connected`.
- **To allow calls**, add `"mcp__my-workspace__*"` to `permissions.allow` in `~/.claude/settings.json`, or
  start with `claude --allowedTools 'mcp__my-workspace__*'`.
- **To disable the shell**, use `claude --disallowedTools Bash`.

## Codex

```bash
codex mcp add my-workspace --url "$MCP_URL" --bearer-token-env-var WORKSPACE_MCP_TOKEN
```

- **Check** `/mcp` in a session for the tool list. `codex mcp list` shows only the configuration.
- **To allow calls**, edit `~/.codex/config.toml` under `[mcp_servers.my-workspace]`. Add this line.

  ```toml
  default_tools_approval_mode = "approve"
  ```

- **To disable the shell**, use `codex --disable shell_tool`.

## Antigravity

Antigravity does not fill in variables in headers, so the token itself is in
`~/.gemini/config/mcp_config.json`. Restrict that file to your user. The
expanded header can also be visible to local processes. Avoid the `.agents` folder of
a project for it. The app, the command line, and the IDE share the file.

```bash
agy mcp add --header "Authorization: Bearer $WORKSPACE_MCP_TOKEN" my-workspace "$MCP_URL"
```

- **Check** `/mcp` in a session for `connected`. `agy mcp list` shows only the configuration.
- **To allow calls**, edit `~/.gemini/antigravity-cli/settings.json` for the command line, or change the
  permission settings of the app. Merge the following rule.

  ```json
  { "permissions": { "allow": ["mcp(my-workspace/*)"] } }
  ```

- **To block shell commands**, add `"deny": ["command(*)"]` beside `allow`.

## OpenCode

```bash
opencode mcp add my-workspace --global --url "$MCP_URL" \
  --header 'Authorization=Bearer {env:WORKSPACE_MCP_TOKEN}'
```

- **Check** with `opencode mcp list`.
- **To allow calls**, edit `~/.config/opencode/opencode.json`. The last matching rule wins. Merge this rule.

  ```json
  { "permissions": [{ "action": "my-workspace_*", "resource": "*", "effect": "allow" }] }
  ```

- **To block shell commands**, add the rule `{ "action": "shell", "resource": "*", "effect": "deny" }`.

These are the names of OpenCode 2. Version 1 uses others.

## Pi

```bash
pi mcp add my-workspace --url "$MCP_URL" --bearer-token-env-var WORKSPACE_MCP_TOKEN
```

- **Check** the tools with `pi mcp list`.
- **Check local permissions first.** Pi can run tools without asking, including on the laptop.
- **To disable the shell**, use `pi --exclude-tools bash`.

Pi reaches the tools through scripts by default. To offer them to the model directly, add
`"exposure": "direct"` to the server in `~/.pi/agent/mcp.json`.

## If it does not connect

Start with the [server's startup log](mcp.md#switch-it-on-and-off). Check
the [one-port proxy setup](container-requirements.md#one-http-port) for a
remote workspace.

| Symptom | What to check |
| --- | --- |
| 401 on `/mcp` | Check the token in the client shell and the proxy's `Authorization` forwarding |
| 401 on `/mcp/file` | The transfer key may have expired or been used. Ask for a new command |
| 403 | Check the `Origin` host and port against `Host`. Cross-site POSTs and browser file transfers are refused. Check any outer proxy too |
| 404 | Verify the exact path (no trailing slash), [image version](images.md#which-tag) and whether MCP is on |
| 429 | Too many bad tokens. Check your token. A correct one still works |
| Login page or redirect | A browser login in front of MCP blocks the client |
| Wrong host or `http` in a transfer command | Fix [proxy headers](container-requirements.md#one-http-port) before sending a key |
| 413 or interrupted upload | Check the [upload limit](mcp-tools.md#move-files) and proxy size and time limits. Split large files on the laptop (for example, `split -b 500m` with the file name), upload each part, then join them in order with `cat` |
