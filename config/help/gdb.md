# Debug a process in one job

Each `run` starts a separate job. GDB cannot attach to a process in
another job, even one you started as `agent`. Launch the program under
GDB in the same call. Use batch mode because there is no terminal.

```bash
dir=$(mktemp -d)
cc -g -O0 -x c -o "$dir/probe" - <<'C'
int main(int argc, char **argv) { return argc; }
C
gdb -nx -q -batch -iex 'set debuginfod enabled off' \
    -ex 'break main' -ex run -ex 'print argc' --args "$dir/probe"
```

Look for `$1 = 1`. Warnings about address randomization or `/proc/PID/mem`
can appear even when the breakpoint works. If the host blocks tracing
even for a child, use logging or assertions.
