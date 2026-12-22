# Tools

Each [image](../README.md#images) contains the tools of the one before it. The
versions named here are those of this checkout, and the
[Dockerfiles](../docker/) have the exact ones. In a running container,
`/scripts/doctor.sh` checks what is installed and whether the services answer.

## Core (`code`, `platform`, `full`)

| Purpose | Tools |
| --- | --- |
| Shells and terminal | bash, zsh, tmux, starship, direnv, zoxide, fzf |
| Editors | code-server, nvim |
| Files and text | rg, fd, bat, eza, tree, less, jq, zip, unzip |
| Version control and builds | git, make, shellcheck, shfmt |
| Network | curl, wget, ssh, dig, nc, socat, caddy |
| Processes and disk | htop, lsof, ss, ncdu |

## Languages (`platform`, `full`)

| Language | Included |
| --- | --- |
| Python | Python 3.15 with uv, IPython, ruff and mypy |
| Java and Kotlin | Java 25 (Temurin), Kotlin, Gradle and SDKMAN |
| Go | Go 1.27 |
| Rust | Stable toolchain with clippy and rustfmt |
| JavaScript | Node.js 26 with npm and fnm |
| C | gcc and libc6-dev |

Python lives in `/opt/uv-python`, outside the home volume. Java and Kotlin are
paired so that both can target the same JVM in a mixed Gradle build. Kotlin can
run on a newer JDK than the newest one it can produce bytecode for, so a change
of the JDK is safe only if both compilers support the target. SDKMAN can
install another version for a project whose Gradle wrapper needs one.

## Platform tools (`platform`, `full`)

| Purpose | Tools |
| --- | --- |
| Kubernetes | kubectl, helm, k9s, stern, kubectx, kubens |
| HTTP, gRPC and WebSocket | xh, grpcurl, websocat, oha, ganda |
| Databases and messaging | psql, redis-cli, duckdb, kcat, ldb, sst_dump |
| Object storage and files | s5cmd, mc, rsync |
| Data on the command line | yq, gron, mlr, datamash, gawk, pv, parallel |
| Git and tasks | gh, lazygit, delta, just |

`ldb` and `sst_dump` are for administering and debugging RocksDB databases. They
are safest on a copy or a checkpoint. Where that isn't possible,
`--try_load_options` and access as a secondary instance reduce the impact.

## Full-only tools

| Purpose | Tools |
| --- | --- |
| Notebooks | jupyter-lab with the kernels bash_kernel, evcxr_jupyter, gonb and kotlin-jupyter-kernel, besides Python |
| Go helpers for notebooks | goimports, gopls |
| Debugging and tracing | gdb, strace, ltrace, valgrind, tcpdump |
| Security scanners | trivy, gitleaks |
| Others | sqlite3, hyperfine |

### Try a notebook

JupyterLab is at `/lab` and starts in `/workspace`. It offers kernels for
Python, Bash, Rust (Evcxr), Go (GoNB) and Kotlin. GoNB compiles each cell, so
statements need to be inside a function or below a first line with `%%`. This
cell prints `4`:

```go
%%
fmt.Println(2 + 2)
```

### If a debugger is refused

`strace`, `ltrace` and `gdb` report "Operation not permitted" when the platform
keeps programs from tracing each other. `/scripts/doctor.sh` tries the system
call as `dev` and shows the result under "Platform limits".

- **Both work.** The platform isn't the reason. The program probably runs as
  another user, and `dev` can trace only its own.
- **Only starting works.** The program has to be started by the debugger, for
  example with `strace ./app` instead of `strace -p`.
- **Neither works.** Debuggers that are built into a language, such as
  `node --inspect` or Java's, don't need this system call. They listen on a
  port, though, and [an agent could connect to it](mcp.md#what-is-not-prevented).

The doctor also reports the capability `SYS_PTRACE`. If it is open to `sudo`,
running the debugger with `sudo` can help. If it is missing, only the operator
of the platform can add it. With `ptrace_scope` 3, tracing stays off even with
the capability. If starting a program fails although `ptrace_scope` is 0 or 1,
the container's seccomp profile is the likely cause.

## Utility compatibility

These notes are about versions that behave differently from earlier ones or
that depend on a server.

**kubectl and Helm.** Under the
[Kubernetes version policy](https://kubernetes.io/releases/version-skew-policy/),
kubectl 1.37 supports API servers from 1.36 to 1.38. Helm 4.3 uses the client
libraries of Kubernetes 1.37 and [supports 1.34 to 1.37](https://helm.sh/docs/topics/version_skew/).
Together they cover 1.36 and 1.37. Other clusters may need other client
versions.

**DuckDB 2** reads and writes databases from 1.x and keeps their storage
version. New databases use the 2.0 format, which 1.x can't open. If you exchange
files with older clients, set the storage version explicitly or use export and
import. Workspace doesn't migrate any files, and a backup is advisable before a
shared database is upgraded. The [migration guide](https://duckdb.org/docs/2.0/operations_manual/migration)
also covers changes in SQL and extensions.

**mc** is [Silo's fork of the MinIO client](https://github.com/pgsty/mc),
installed under the usual name so that `~/.mc` and the `MC_*` variables keep
working. No existing configuration is migrated. It includes the MinIO and Silo
administration commands that `s5cmd` lacks, while `s5cmd` remains useful for
bulk transfers. The update, SUBNET and telemetry services that MinIO operates
are disabled in the fork. It is worth a test against your server's version.

**grpcurl** is built with a newer `x/net` than its release asks for, because of
security fixes.

**Hyperfine 2** runs commands directly. Shell operators and expansion need an
explicit shell, with `-S` or `--shell bash`. JSON exports use schema version 2,
and the layout of CSV and table exports has changed too. The
[release notes](https://github.com/sharkdp/hyperfine/releases/tag/v2.0.0) help
with adapting programs that read these formats.

**Stern 1.35** no longer adds the time to `.Message`. A custom template that is
used with `--timestamps` has to print `.Timestamp` itself. The built-in formats
`default` and `raw` are unchanged. The
[release notes](https://github.com/stern/stern/releases/tag/v1.35.0) describe
the changes to JSON output.

## Logins that open a browser

Many command-line tools sign in by opening a browser and waiting on a local
port for its answer. In the workspace, the browser runs on another machine than
the tool, so either step can need some help. These logins work from the
editor's terminal. The links, the callback address and any codes are secrets
and don't belong in a chat, a log or the shell history.

An agent that is connected over MCP can [take the callback port first](mcp.md#forwarded-ports)
and receive the login. If you don't trust it with that access, have
[MCP switched off](mcp.md#switch-it-on-and-off) before you start a new login.

### No page opens

The login link in the terminal can be opened by hand. Some tools use the
editor's `BROWSER` directly. Others call `xdg-open`, for which the image has a
small replacement. It tries `BROWSER` for HTTP and HTTPS links and also prints
the address in the terminal, usually even if the tool hides its error output.
Without a terminal, the address always goes to standard error. Installing the
package `xdg-utils` replaces this version.

If no link appears at all, the tool's help may mention a device code or an
option that prints the link.

### The browser ends at `localhost`

After the sign-in, the browser is sent to `localhost` or `127.0.0.1`. That is
your computer, while the tool is waiting inside the workspace. The editor can
forward the callback, as long as the tool is still running. If the login link
names a local port in its `redirect_uri`, `xdg-open` has already printed the
path to use. With [`CS_DISABLE_PROXY=1`](settings.md#services) this way is
closed, and a device code is the alternative.

1. Check in a second terminal who is listening. Here, `3001` stands for the
   port in the callback address that failed.

   ```bash
   ss -ltnp 'sport = :3001'
   ```

   The list contains every listener in the container but names only your own
   programs. A good line looks like this:

   ```text
   LISTEN 0 511 127.0.0.1:3001 0.0.0.0:* users:(("node",pid=1234,fd=20))
   ```

   - Every `LISTEN` line has to name your tool. A line without a name can be
     the agent's, and then the login should be cancelled. For a general name
     such as `node`, `ps -fp 1234` shows the whole command. If there is no line,
     the tool has stopped waiting.
   - One line has to show `127.0.0.1:3001`, `0.0.0.0:3001`, `*:3001`, or
     `[::ffff:127.0.0.1]:3001`, which Java uses. The editor can't reach a tool
     that listens only on `[::1]:3001` or `[::]:3001`. Use a device code then.

2. In the address bar, replace the scheme, host and port of the callback with
   the HTTPS address of the workspace and `/code/proxy/<port>`. The path and the
   query stay exactly as they are, including escapes such as `%2F`.

   ```text
   http://localhost:3001/callback?code=a%2Fb&state=c
   https://workspace.example/code/proxy/3001/callback?code=a%2Fb&state=c
   ```

3. Open the new address, and check in the first terminal that the tool reports
   success. The page in the browser doesn't prove which program answered.

### Logins without a callback

Some tools offer a variant with a code that needs no port. `gh auth login`
works this way by itself.

| Program | Command |
| --- | --- |
| Azure CLI | `az login --use-device-code` |
| Google Cloud CLI | `gcloud auth login --no-launch-browser` |

Neither `az` nor `gcloud` is part of our images.
