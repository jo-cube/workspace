# Tools

Choose a [flavor](../README.md#workspace) by the tools you use. The
[Dockerfiles](../docker/) give the package and version selections for
this checkout. Run `/scripts/doctor.sh` in the editor terminal to check
the running container.

## Core (`code`, `platform`, `full`)

```text
bash, zsh, tmux, nvim, git, curl, wget, jq, rg, fd, fzf,
bat, eza, tree, less, direnv, zoxide, starship, shellcheck, shfmt,
ssh, make, caddy, code-server
```

## Languages (`platform`, `full`)

```text
uv, Python 3.15, IPython, ruff, mypy,
Java 25, Kotlin, Gradle,
Go 1.27, Rust stable, Node.js 26,
gcc, libc6-dev, npm, fnm, SDKMAN
```

The image stores Python under `/opt/uv-python`. It pairs Temurin 25
with Kotlin so Java and Kotlin can target the same JVM in a mixed Gradle
build. Running Kotlin on a newer JDK doesn't guarantee it can emit that
bytecode. Check both targets before changing the JDK. Use SDKMAN if a
project's Gradle wrapper needs another version.

## Platform tools (`platform`, `full`)

```text
kubectl, helm, k9s, stern, kubectx, kubens,
xh, grpcurl, oha, ganda, gron, websocat,
psql, redis-cli, duckdb, kcat, mlr, rsync,
s5cmd, mc, ldb, sst_dump,
datamash, pv, parallel, gawk,
gh, lazygit, delta, just, yq
```

RocksDB tools are for administration and debugging. Prefer copied or
checkpointed databases. Use `--try_load_options` and lower-impact secondary
access where appropriate.

## Full-only tools

```text
jupyter-lab,
bash_kernel, evcxr_jupyter, gonb, goimports, gopls,
kotlin-jupyter-kernel,
gdb, strace, ltrace, valgrind, tcpdump, sqlite3,
trivy, gitleaks, hyperfine
```

### Try a notebook

Open `/lab` on the workspace host. JupyterLab starts in `/workspace`
and offers Python, Bash, Rust (Evcxr), Go (GoNB) and Kotlin kernels.
GoNB uses the compiler. Wrap statements in a function or put `%%` on
the first line of a cell. This cell should print `4`.

```go
%%
fmt.Println(2 + 2)
```

### If a debugger is refused

`strace`, `ltrace` and `gdb` report "Operation not permitted" when the
platform keeps programs from tracing each other. `/scripts/doctor.sh` tries
it as `dev` and shows the result under "Platform limits".

- **Both work.** The platform isn't the reason. Check that the program runs as
  `dev`. You can't trace those of other users.
- **Only starting works.** Start the program under the debugger, for example
  `strace ./app` instead of `strace -p`.
- **Neither works.** Debuggers built into a language, such as `node --inspect`
  or Java's, don't need the system call. Read [what they open to an
  agent](mcp.md#what-is-not-prevented) first.

If `SYS_PTRACE` is open to `sudo`, try `sudo` with the debugger. If it's
missing, `sudo` can't help and only the platform operator can add it. With
`ptrace_scope` 3 even that has no effect. If starting fails with 0 or 1, the
operator should check the container's seccomp profile.

## Utility compatibility

Under the [Kubernetes version policy](https://kubernetes.io/releases/version-skew-policy/),
kubectl 1.37 supports API servers 1.36–1.38. Helm 4.3 uses Kubernetes 1.37 clients and
[supports 1.34–1.37](https://helm.sh/docs/topics/version_skew/).
Choose client versions appropriate to your cluster. The bundled pair's supported
ranges overlap at 1.36–1.37.

DuckDB 2 reads and writes existing 1.x databases while retaining their storage
version. New databases default to the 2.0 format and cannot be opened by 1.x.
Keep backups before upgrading shared databases. Use DuckDB's explicit storage
version or export/import procedures when exchanging files with older clients.
Workspace does not migrate files automatically. Review the
[2.0 migration guide](https://duckdb.org/docs/2.0/operations_manual/migration)
for SQL and extension changes as well.

The `mc` command uses [Silo's mcli fork](https://github.com/pgsty/mc).
Installing it as `mc` preserves `~/.mc` and `MC_*` configuration.
It retains MinIO/Silo administrative commands that `s5cmd` does not provide.
`s5cmd` remains useful for bulk object transfers. The fork disables MinIO-operated
update, SUBNET and telemetry services. Test against your server version. No user configuration is migrated.

The build overrides grpcurl's `x/net` dependency for security fixes.

Hyperfine 2 executes commands directly by default. Shell operators and expansion
require an explicit shell choice, such as `-S` or `--shell bash`.
JSON exports use schema version 2. CSV and table-export layouts also changed.
Update consumers of those formats using the
[upstream migration notes](https://github.com/sharkdp/hyperfine/releases/tag/v2.0.0).

Stern 1.35 custom templates using `--timestamps` must print `.Timestamp`
explicitly. `.Message` contains only the message. The built-in `default` and
`raw` formats are unchanged. Check [Stern's release notes](https://github.com/stern/stern/releases/tag/v1.35.0)
for changes to JSON output.

## Logins that open a browser

Start the CLI in the editor terminal. Keep login links, callbacks and codes
out of chat, logs and shell history. If you don't trust an agent with
access, **stop**. An [MCP agent can take the callback port first](mcp.md#forwarded-ports).
[Switch MCP off](mcp.md#switch-it-on-and-off) or ask the operator to do so
before starting a fresh login.

**No browser tab?** Open the login link shown in the terminal. Some CLIs use
the editor's `BROWSER` directly. The bundled `xdg-open` tries it for HTTP and
HTTPS links and usually prints the address in the terminal even when the CLI
hides standard error. Without a terminal, the address is always on standard
error, whatever the browser helper reports. Installing `xdg-utils` replaces
this opener. If there's no link either, cancel and check the CLI's help for a
device code or an option to print the link.

**Browser stuck at `localhost` or `127.0.0.1` after sign-in?** Your browser
sent the callback to your computer while the CLI is waiting inside the
workspace. Leave the CLI running. When the login link includes a loopback
`redirect_uri` with a port, `xdg-open` suggests the editor's proxy path.
If [`CS_DISABLE_PROXY=1`](settings.md#services), this route is disabled.
Use a device code if available.

1. In a second editor terminal, check who listens. Replace `3001` with
   the port in the failed callback address.

   ```bash
   ss -ltnp 'sport = :3001'
   ```

   This lists every listener in the container, but names only your own
   programs. A good line looks like this.

   ```text
   LISTEN 0 511 127.0.0.1:3001 0.0.0.0:* users:(("node",pid=1234,fd=20))
   ```

   - **Every `LISTEN` line must name your CLI.** If one has no name, stop and
     cancel the login. It can be the agent's. For a general name like `node`,
     check `ps -fp 1234`. No line means that the CLI no longer waits.
   - **One line must show `127.0.0.1:3001`, `0.0.0.0:3001` or `*:3001`,** or
     `[::ffff:127.0.0.1]:3001` as Java does. The proxy can't reach a CLI that
     has only `[::1]:3001` or `[::]:3001`. Use a device code.

2. In the browser address bar, replace the callback's scheme, host and
   port with the workspace's HTTPS address and `/code/proxy/<port>`.
   Keep the path and query exactly as shown, including escapes like `%2F`.

   ```text
   http://localhost:3001/callback?code=a%2Fb&state=c
   https://workspace.example/code/proxy/3001/callback?code=a%2Fb&state=c
   ```

3. Open the edited address. Confirm that the CLI in the **first terminal**
   reports success. A browser page alone can't tell you which process answered.

Some programs have a variant with a code, which needs no port.

| Program | Command |
|---------|---------|
| Azure CLI | `az login --use-device-code` |
| Google Cloud CLI | `gcloud auth login --no-launch-browser` |

`gh auth login` works with a code by itself. Neither `az` nor `gcloud` is in our images.
