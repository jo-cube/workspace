package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

// The owner opens more folders with these variables, several in one separated by colons. After the
// start they hold only what acceptFolders let through.
const (
	readVariable  = "MCP_READ_PATHS"
	writeVariable = "MCP_WRITE_PATHS"
)

// closed lists what stays closed to the agent, or as it is, with everything inside. It must not change
// programs and settings that others run, and what it may read there it can read already.
var closed = []string{"/home/dev", "/etc", "/run", "/cache", "/tmp", "/var", "/root", "/usr", "/opt", "/srv", "/boot",
	"/proc", "/sys", "/dev", "/command", "/package", "/scripts"}

// shareable lists what stays closed as a whole, but holds folders that the owner may open for reading.
// Not for writing: what the agent changes in a project would later run as the owner.
var shareable = []string{"/workspace", "/secrets"}

type folder struct {
	path  string
	write bool
}

// extraFolders returns what acceptFolders let through.
func extraFolders() []folder {
	var all []folder
	for _, variable := range []string{readVariable, writeVariable} {
		for path := range strings.SplitSeq(os.Getenv(variable), ":") {
			if path != "" {
				all = append(all, folder{path, variable == writeVariable})
			}
		}
	}
	return all
}

// try finds out, from inside the jail, what the agent can do with the folder. File permissions and the file
// system may allow less than the owner asked for.
func (f folder) try() (folder, error) {
	dir, err := os.Open(f.path)
	if err != nil {
		return f, fmt.Errorf("the agent cannot read it: %w", errors.Unwrap(err))
	}
	dir.Close()
	if f.write {
		file, err := os.CreateTemp(f.path, ".check")
		if err != nil {
			return folder{path: f.path}, nil
		}
		file.Close()
		os.Remove(file.Name())
	}
	return f, nil
}

func (f folder) variable() string {
	if f.write {
		return writeVariable
	}
	return readVariable
}

func (f folder) String() string {
	if f.write {
		return f.path + " (read and write)"
	}
	return f.path + " (read only)"
}

// usableFolders describes the extra folders that are open to the agent.
func usableFolders() []string {
	var open []string
	for _, extra := range extraFolders() {
		if real, err := extra.try(); err == nil {
			open = append(open, real.String())
		}
	}
	return open
}

// allFolders describes every folder that is open to the agent.
func allFolders() []string {
	return append([]string{agentFolder}, usableFolders()...)
}

// openFolder opens a directory without following a link anywhere in its path, and creates missing ones if
// asked to. The agent can swap a folder inside one that it may write to, and then make the server start again.
func openFolder(path string, create bool) (int, error) {
	fd, err := unix.Open("/", unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	for name := range strings.SplitSeq(strings.Trim(path, "/"), "/") {
		if err != nil {
			return -1, err
		}
		parent := fd
		fd, err = unix.Openat(parent, name, unix.O_PATH|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if create && err == unix.ENOENT {
			if err = unix.Mkdirat(parent, name, 0o777); err == nil || err == unix.EEXIST {
				fd, err = unix.Openat(parent, name, unix.O_PATH|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
			}
		}
		unix.Close(parent)
	}
	return fd, err
}

// acceptFolders runs as root before MCP starts. It prints the folders of one variable that may be opened,
// and on standard error why it leaves out the others. Root gives the agent only empty folders.
func acceptFolders(variable, configFile string) error {
	mounts, err := readMounts("/proc/self/mountinfo")
	if err != nil {
		return err
	}
	var accepted []string
	for path := range strings.SplitSeq(os.Getenv(variable), ":") {
		if path == "" {
			continue
		}
		clean := filepath.Clean(path)
		err := refuseFolder(mounts, folder{clean, variable == writeVariable}, configFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s leaves out %q: %v\n", variable, path, err)
			continue
		}
		if variable == writeVariable {
			giveToAgent(clean)
		}
		accepted = append(accepted, clean)
	}
	fmt.Print(strings.Join(accepted, ":"))
	return nil
}

// refuseFolder says why the folder must not be opened, or returns nil.
func refuseFolder(mounts []mount, f folder, configFile string) error {
	if !filepath.IsAbs(f.path) {
		return errors.New("it does not start with /")
	}
	if strings.ContainsFunc(f.path, func(r rune) bool { return r < ' ' }) {
		return errors.New("it contains a control character")
	}
	real, err := filepath.EvalSymlinks(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New("it does not exist")
	}
	if err != nil {
		return err
	}
	if real != f.path {
		return fmt.Errorf("it is or contains a link; name the folder itself, %s", real)
	}
	if info, err := os.Stat(f.path); err != nil {
		return err
	} else if !info.IsDir() {
		return errors.New("it is not a folder")
	}
	if within(f.path, agentFolder) {
		return errors.New("the agent can use it already")
	}

	named := placesOf(mounts, f.path)
	for _, path := range append([]string{configFile}, closed...) {
		for _, name := range alsoReal(path) {
			if overlap(named, placesOf(mounts, name)) {
				return fmt.Errorf("it would open or change %s, which MCP does not allow", path)
			}
		}
	}
	for _, path := range shareable {
		for _, name := range alsoReal(path) {
			places := placesOf(mounts, name)
			if f.write && overlap(named, places) {
				return fmt.Errorf("folders in %s can be opened only for reading", path)
			}
			if slices.ContainsFunc(named, places[0].within) {
				return fmt.Errorf("%s as a whole stays closed to the agent; name one folder in it", path)
			}
		}
	}
	return nil
}

// giveToAgent makes an empty folder the agent's, like /workspace/agent. It changes no other folder.
func giveToAgent(path string) {
	entries, err := os.ReadDir(path)
	if err != nil || slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() != "lost+found" }) {
		return
	}
	// If one of these fails, the check as agent says so. The owner of a folder may set its mode, root
	// without more capabilities may not.
	if exec.Command("chown", "-h", "agent:agent", path).Run() == nil {
		_ = exec.Command("s6-setuidgid", "agent", "chmod", "2770", path).Run()
	}
}

// alsoReal returns the path and, if it contains links, where they lead.
func alsoReal(path string) []string {
	if real, err := filepath.EvalSymlinks(path); err == nil && real != path {
		return []string{path, real}
	}
	return []string{path}
}

func within(path, dir string) bool {
	return path == dir || dir == "/" || strings.HasPrefix(path, dir+"/")
}

// A place is a directory as its file system knows it. One directory can be mounted at several paths.
type place struct{ device, path string }

func (p place) within(dir place) bool { return p.device == dir.device && within(p.path, dir.path) }

func overlap(a, b []place) bool {
	return slices.ContainsFunc(a, func(p place) bool {
		return slices.ContainsFunc(b, func(q place) bool { return p.within(q) || q.within(p) })
	})
}

// mount says which directory of a device appears at point.
type mount struct {
	root  place
	point string
}

func readMounts(file string) ([]mount, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	unescape := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	var mounts []mount
	for line := range strings.Lines(string(data)) {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			return nil, fmt.Errorf("cannot understand %s", file)
		}
		mounts = append(mounts, mount{place{fields[2], unescape.Replace(fields[3])}, unescape.Replace(fields[4])})
	}
	return mounts, nil
}

// placesOf returns the place of a path, and those of everything mounted below it.
func placesOf(mounts []mount, path string) []place {
	var at mount
	var places []place
	for _, m := range mounts {
		// Of several mounts at one point, the last one counts.
		if within(path, m.point) && len(m.point) >= len(at.point) {
			at = m
		}
		if m.point != path && within(m.point, path) {
			places = append(places, m.root)
		}
	}
	below := strings.TrimPrefix(strings.TrimPrefix(path, at.point), "/")
	return append([]place{{at.root.device, filepath.Join(at.root.path, below)}}, places...)
}
