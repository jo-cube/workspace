// Loaded into the agent's programs on kernels with Landlock 1 or 2 (docs/mcp.md#older-kernels), where the
// jail refuses some system calls that tar, uv, cargo, git, and others cannot do without. Each function here
// first tries the real call, and otherwise does the same work with calls that the jail allows. It runs with
// the rights of the program, so it opens nothing: what Landlock refuses stays refused.
#define _GNU_SOURCE
#include <dirent.h>
#include <errno.h>
#include <fcntl.h>
#include <limits.h>
#include <linux/openat2.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <unistd.h>

// Removes a file or a whole directory, as after a move, and keeps errno.
static void discard(int dir, const char *name) {
  int saved = errno;
  if (unlinkat(dir, name, 0) != 0) {
    int fd = openat(dir, name, O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC);
    DIR *entries = fd < 0 ? NULL : fdopendir(fd);
    if (entries) {
      fchmod(fd, 0700);
      for (struct dirent *entry; (entry = readdir(entries));)
        if (strcmp(entry->d_name, ".") && strcmp(entry->d_name, "..")) discard(fd, entry->d_name);
      closedir(entries);
    } else if (fd >= 0) {
      close(fd);
    }
    unlinkat(dir, name, AT_REMOVEDIR);
  }
  errno = saved;
}

static int copy_data(int from, int to) {
  for (;;) {
    ssize_t n = copy_file_range(from, NULL, to, NULL, 1 << 30, 0);
    if (n == 0) break;
    if (n < 0 && errno == EINTR) continue;
    if (n < 0) break; // not every file system can; go on from here by hand
  }
  char buffer[1 << 14]; // not thread-local: that would take room from the small stacks of some Java threads
  for (;;) {
    ssize_t n = read(from, buffer, sizeof buffer);
    if (n < 0 && errno == EINTR) continue;
    if (n <= 0) return (int)n;
    for (ssize_t done = 0; done < n;) {
      ssize_t written = write(to, buffer + done, (size_t)(n - done));
      if (written < 0 && errno != EINTR) return -1;
      if (written > 0) done += written;
    }
  }
}

// Copies a file, link, or directory with its mode and times to a name that does not exist yet.
static int copy(int from_dir, const char *from, int to_dir, const char *to) {
  struct stat info;
  if (fstatat(from_dir, from, &info, AT_SYMLINK_NOFOLLOW) != 0) return -1;
  struct timespec times[2] = {info.st_atim, info.st_mtim};
  if (S_ISLNK(info.st_mode)) {
    char target[PATH_MAX];
    ssize_t n = readlinkat(from_dir, from, target, sizeof target - 1);
    if (n < 0) return -1;
    target[n] = 0;
    if (symlinkat(target, to_dir, to) != 0) return -1;
    utimensat(to_dir, to, times, AT_SYMLINK_NOFOLLOW);
    return 0;
  }
  if (!S_ISREG(info.st_mode) && !S_ISDIR(info.st_mode)) {
    errno = EXDEV;
    return -1;
  }
  // Someone else's directory that this user cannot empty afterwards.
  if (S_ISDIR(info.st_mode) && info.st_uid != geteuid() && faccessat(from_dir, from, W_OK, AT_EACCESS) != 0) return -1;
  int result = -1, out = -1;
  int in = openat(from_dir, from, O_RDONLY | O_NOFOLLOW | O_NONBLOCK | O_CLOEXEC);
  if (in < 0) return -1;
  if (S_ISREG(info.st_mode)) {
    out = openat(to_dir, to, O_WRONLY | O_CREAT | O_EXCL | O_CLOEXEC, 0600);
    if (out >= 0) result = copy_data(in, out);
  } else if (mkdirat(to_dir, to, 0700) == 0) {
    out = openat(to_dir, to, O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC);
    DIR *entries = out < 0 ? NULL : fdopendir(in);
    if (entries) {
      result = 0;
      while (result == 0) {
        errno = 0;
        struct dirent *entry = readdir(entries);
        if (!entry) {
          if (errno) result = -1;
          break;
        }
        if (strcmp(entry->d_name, ".") && strcmp(entry->d_name, ".."))
          result = copy(in, entry->d_name, out, entry->d_name);
      }
      int saved = errno;
      closedir(entries);
      errno = saved;
      in = -1;
    }
  }
  if (result == 0) {
    result = fchmod(out, info.st_mode & 07777);
    futimens(out, times);
  }
  int saved = errno;
  if (in >= 0) close(in);
  if (out >= 0 && close(out) != 0 && result == 0) return -1;
  errno = saved;
  return result;
}

// Landlock 1 refuses every move into another directory with EXDEV, as if it were another file system.
// Programs know that answer, but many do not expect it within one directory tree.
static int move(int from_dir, const char *from, int to_dir, const char *to, unsigned flags) {
  size_t length = strlen(to);
  while (length > 1 && to[length - 1] == '/') length--;
  size_t parent = length;
  while (parent > 0 && to[parent - 1] != '/') parent--;
  char folder[PATH_MAX], target[PATH_MAX], temporary[PATH_MAX];
  struct stat source, destination;
  if (flags & ~(unsigned)RENAME_NOREPLACE || length + 24 > sizeof target) goto refused;
  snprintf(folder, sizeof folder, "%.*s", parent ? (int)parent : 1, parent ? to : ".");
  snprintf(target, sizeof target, "%.*s", (int)length, to);
  snprintf(temporary, sizeof temporary, "%.*s.move-%d", (int)parent, to, (int)syscall(SYS_gettid));
  if (fstatat(from_dir, from, &source, AT_SYMLINK_NOFOLLOW) != 0 || fstatat(to_dir, folder, &destination, 0) != 0 ||
      source.st_dev != destination.st_dev)
    goto refused; // another file system after all
  if (flags & RENAME_NOREPLACE && faccessat(to_dir, target, F_OK, AT_SYMLINK_NOFOLLOW) == 0) {
    errno = EEXIST;
    return -1;
  }

  char source_name[PATH_MAX], taken[PATH_MAX];
  length = strlen(from);
  while (length > 1 && from[length - 1] == '/') length--;
  parent = length;
  while (parent > 0 && from[parent - 1] != '/') parent--;
  if (length + 24 > sizeof source_name) goto refused;
  snprintf(source_name, sizeof source_name, "%.*s", (int)length, from);
  snprintf(taken, sizeof taken, "%.*s.moved-%d", (int)parent, from, (int)syscall(SYS_gettid));

  // The last step is a real rename, so the new name appears at once and complete. Before it, another rename
  // shows whether the source may be removed at all: if not, nothing must change.
  if (copy(from_dir, from, to_dir, temporary) != 0 ||
      syscall(SYS_renameat2, from_dir, source_name, from_dir, taken, 0) != 0) {
    discard(to_dir, temporary);
    return -1;
  }
  if (syscall(SYS_renameat2, to_dir, temporary, to_dir, target, flags) != 0) {
    int saved = errno;
    syscall(SYS_renameat2, from_dir, taken, from_dir, source_name, 0);
    errno = saved;
    discard(to_dir, temporary);
    return -1;
  }
  discard(from_dir, taken);
  return 0;
refused:
  errno = EXDEV;
  return -1;
}

int renameat2(int from_dir, const char *from, int to_dir, const char *to, unsigned flags) {
  int result = (int)syscall(SYS_renameat2, from_dir, from, to_dir, to, flags);
  return result == 0 || errno != EXDEV ? result : move(from_dir, from, to_dir, to, flags);
}

int renameat(int from_dir, const char *from, int to_dir, const char *to) {
  return renameat2(from_dir, from, to_dir, to, 0);
}

int rename(const char *from, const char *to) { return renameat2(AT_FDCWD, from, AT_FDCWD, to, 0); }

int truncate(const char *path, off_t length) {
  int result = (int)syscall(SYS_truncate, path, length);
  if (result == 0 || errno != EACCES) return result;
  int fd = open(path, O_WRONLY | O_NONBLOCK | O_CLOEXEC);
  if (fd < 0) return -1;
  result = ftruncate(fd, length);
  int saved = errno;
  close(fd);
  errno = saved;
  return result;
}

int truncate64(const char *path, off_t length) { return truncate(path, length); }

// openat2 for the only way GNU tar uses it: never leave the directory, not even through a link.
int openat2(int start, const char *path, const struct open_how *how, size_t size) {
  int result = (int)syscall(SYS_openat2, start, path, how, size);
  if (result >= 0 || errno != ENOSYS || size != sizeof *how || how->resolve != RESOLVE_BENEATH) return result;

  char rest[PATH_MAX], next[PATH_MAX], link[PATH_MAX];
  size_t length = strlen(path);
  if (length >= sizeof rest) return errno = ENAMETOOLONG, -1;
  memcpy(rest, path, length + 1);
  int current = openat(start, ".", O_PATH | O_DIRECTORY | O_CLOEXEC);
  if (current < 0) return -1;
  int error = 0, depth = 0, links = 0;
  while (!error) {
    if (rest[0] == '/') { // only the path itself and targets of links can start with it
      error = EXDEV;
      break;
    }
    size_t name = strcspn(rest, "/"), after = name + strspn(rest + name, "/");
    int last = rest[after] == 0;
    snprintf(next, sizeof next, "%s", rest + after);
    int slash = after > name;
    rest[name] = 0;
    if (!strcmp(rest, "..") && depth-- == 0) {
      error = EXDEV;
      break;
    }
    if (strcmp(rest, "..") && strcmp(rest, ".")) depth++;

    ssize_t n = name ? readlinkat(current, rest, link, sizeof link - 1) : -1;
    if (n >= 0 && (!last || slash || !(how->flags & (O_NOFOLLOW | O_EXCL)))) {
      link[n] = 0;
      depth--;
      if (++links > 40)
        error = ELOOP;
      else if ((size_t)snprintf(rest, sizeof rest, "%s%s%s", link, last && !slash ? "" : "/", next) >= sizeof rest)
        error = ENAMETOOLONG;
      continue;
    }
    int flags = last ? (int)how->flags | O_NOFOLLOW | (slash ? O_DIRECTORY : 0) : O_PATH | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC;
    int fd = openat(current, rest, flags, (mode_t)how->mode);
    if (fd < 0) error = errno;
    if (last && !error) {
      close(current);
      return fd;
    }
    if (!error) {
      close(current);
      current = fd;
      memcpy(rest, next, strlen(next) + 1);
    }
  }
  close(current);
  errno = error;
  return -1;
}
