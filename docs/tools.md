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

The container has no browser. In the editor's terminal, programs that respect `BROWSER`
open the address in yours. Elsewhere, the bundled `xdg-open` prints the address on standard error. If you
install the package `xdg-utils` in your own image, it replaces our `xdg-open`.

A login that ends by redirecting the browser to `localhost` does not come back to the
container by itself, because `localhost` is then your laptop. The browser shows an error, but
its address bar has what the program waits for, such as
`http://localhost:8123/callback?code=abc&state=xyz`. Treat the real URL like a
secret. First confirm that your program owns the callback port. If you
don't trust the agent, switch MCP off before logging in.

- Open the same path and query on the workspace host, for example
  `https://<workspace>/code/proxy/8123/callback?code=abc&state=xyz`.
- Or paste the address as the quoted argument to `curl` in a second
  editor terminal. Keep it out of shared logs and shell history.

Then check in the first terminal that the program itself reports the login as done. With
[MCP](mcp.md#forwarded-ports) on, the agent can listen on the port first and answer in the
program's place. A page that says "done" proves nothing.

Some programs have a variant with a code, which needs no port.

| Program | Command |
|---------|---------|
| Azure CLI | `az login --use-device-code` |
| Google Cloud CLI | `gcloud auth login --no-launch-browser` |

`gh auth login` works with a code by itself. Neither `az` nor `gcloud` is in our images.
