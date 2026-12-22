# Clean output from Java and Kotlin

`run` merges stdout and stderr. The JVM prints `Picked up JAVA_TOOL_OPTIONS`
on stderr even on success. Keep that variable. It points `java.io.tmpdir`
at the writable `$TMPDIR`.

For JSON or an exact output check, redirect stderr on each JVM invocation,
including the compiler. Show the diagnostics on failure.

```bash
dir=$(mktemp -d)
cat > "$dir/Probe.java" <<'JAVA'
class Probe {
    public static void main(String[] args) {
        String tmp = System.getProperty("java.io.tmpdir");
        System.out.println(tmp.equals(System.getenv("TMPDIR")));
    }
}
JAVA
java "$dir/Probe.java" 2>"$dir/jvm.err" || { cat "$dir/jvm.err" >&2; exit 1; }
```

The only program output should be `true`.
