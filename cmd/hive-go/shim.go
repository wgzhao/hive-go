package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/pborman/getopt"
)

const (
	binaryBaseName = "hive-go"
	shimBaseName   = "hive"
)

const shimUsageText = `Usage: hive-go shim <install|uninstall|status> [OPTIONS]

Manage a compatibility symlink ('hive' -> 'hive-go') so existing workflows
or interactive shells can invoke hive-go as 'hive'.

Subcommands:
  install     create a 'hive' symlink pointing to this hive-go binary
  uninstall   remove a 'hive' symlink managed by hive-go
  status      show shim status and which 'hive' binary resolves on PATH

Options:
      --dir DIR   directory for the shim symlink (default: directory of hive-go)
  -f, --force     replace an existing file or symlink when installing
  -h, --help      print this help and exit

Alternative (interactive shells only, leaves scripts untouched):
  alias hive=hive-go
`

func runShim(args []string) int {
	return runShimWithIO(args, os.Stdout, os.Stderr, resolveSelfTarget)
}

func runShimWithIO(args []string, stdout, stderr io.Writer, selfTargetFn func() (string, error)) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, shimUsageText)
		return 2
	}

	subcmd := args[0]
	switch subcmd {
	case "-h", "--help", "help":
		fmt.Fprint(stdout, shimUsageText)
		return 0
	case "install", "uninstall", "status":
	default:
		fmt.Fprintf(stderr, "hive-go shim: unknown subcommand %q\n\n%s", subcmd, shimUsageText)
		return 2
	}

	set := getopt.New()
	set.SetProgram("hive-go shim " + subcmd)
	dirFlag := set.StringLong("dir", 0, "", "directory for the shim symlink")
	forceFlag := set.BoolLong("force", 'f', "replace an existing file or symlink")
	helpFlag := set.BoolLong("help", 'h', "print help")

	if err := set.Getopt(append([]string{"shim"}, args[1:]...), nil); err != nil {
		fmt.Fprintf(stderr, "hive-go shim %s: %v\n", subcmd, err)
		fmt.Fprint(stderr, shimUsageText)
		return 2
	}
	if *helpFlag {
		fmt.Fprint(stdout, shimUsageText)
		return 0
	}
	if rest := set.Args(); len(rest) > 0 {
		fmt.Fprintf(stderr, "hive-go shim %s: unexpected argument %q\n", subcmd, rest[0])
		return 2
	}
	if *forceFlag && subcmd != "install" {
		fmt.Fprintf(stderr, "hive-go shim %s: --force is only valid for install\n", subcmd)
		return 2
	}

	target, err := selfTargetFn()
	if err != nil {
		fmt.Fprintf(stderr, "hive-go shim %s: locate executable: %v\n", subcmd, err)
		return 1
	}

	dir, err := resolveShimDir(*dirFlag, target)
	if err != nil {
		fmt.Fprintf(stderr, "hive-go shim %s: resolve dir: %v\n", subcmd, err)
		return 2
	}
	linkPath := filepath.Join(dir, platformExeName(shimBaseName))

	switch subcmd {
	case "install":
		if err := installShim(target, linkPath, *forceFlag, stdout, stderr); err != nil {
			fmt.Fprintf(stderr, "hive-go shim install: %v\n", err)
			return 1
		}
		return 0
	case "uninstall":
		if err := uninstallShim(target, linkPath, stdout); err != nil {
			fmt.Fprintf(stderr, "hive-go shim uninstall: %v\n", err)
			return 1
		}
		return 0
	case "status":
		printShimStatus(target, linkPath, stdout)
		return 0
	default:
		return 2
	}
}

func platformExeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func resolveSelfTarget() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	realTarget := resolvePath(exe)
	if stable := preferredStableTarget(exe, realTarget); stable != "" {
		return stable, nil
	}
	return realTarget, nil
}

// preferredStableTarget returns a version-independent entry path (such as a
// Homebrew prefix symlink like /opt/homebrew/bin/hive-go) when available, so
// shims keep working across upgrades that remove old Cellar directories.
func preferredStableTarget(exe, realTarget string) string {
	wantBase := platformExeName(binaryBaseName)

	isStableMatch := func(cand string) bool {
		if cand == "" {
			return false
		}
		abs, err := filepath.Abs(cand)
		if err != nil {
			return false
		}
		if !strings.EqualFold(filepath.Base(abs), wantBase) {
			return false
		}
		return sameCleanPath(resolvePath(abs), realTarget)
	}

	if len(os.Args) > 0 && os.Args[0] != "" {
		arg0 := os.Args[0]
		var cand string
		if strings.ContainsRune(arg0, os.PathSeparator) || (runtime.GOOS == "windows" && strings.ContainsRune(arg0, '/')) {
			cand = arg0
		} else if found, err := exec.LookPath(arg0); err == nil {
			cand = found
		}
		if isStableMatch(cand) && !isCellarPath(cand) {
			abs, _ := filepath.Abs(cand)
			return abs
		}
	}

	if isStableMatch(exe) && !isCellarPath(exe) {
		abs, _ := filepath.Abs(exe)
		return abs
	}

	if prefix, formula, ok := splitHomebrewCellar(realTarget); ok {
		for _, cand := range []string{
			filepath.Join(prefix, "bin", wantBase),
			filepath.Join(prefix, "opt", formula, "bin", wantBase),
		} {
			if isStableMatch(cand) {
				abs, _ := filepath.Abs(cand)
				return abs
			}
		}
	}

	return ""
}

func isCellarPath(p string) bool {
	_, _, ok := splitHomebrewCellar(p)
	return ok
}

func splitHomebrewCellar(p string) (prefix, formula string, ok bool) {
	slashed := filepath.ToSlash(filepath.Clean(p))
	idx := strings.Index(slashed, "/Cellar/")
	if idx < 0 {
		return "", "", false
	}
	rest := strings.Split(slashed[idx+len("/Cellar/"):], "/")
	if len(rest) < 3 || rest[0] == "" {
		return "", "", false
	}
	return filepath.FromSlash(slashed[:idx]), rest[0], true
}

func resolveShimDir(dirFlag, target string) (string, error) {
	if strings.TrimSpace(dirFlag) == "" {
		return filepath.Dir(target), nil
	}
	dir := dirFlag
	if dir == "~" || strings.HasPrefix(dir, "~/") || strings.HasPrefix(dir, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if dir == "~" {
			dir = home
		} else {
			dir = filepath.Join(home, dir[2:])
		}
	}
	return filepath.Abs(dir)
}

func installShim(target, linkPath string, force bool, stdout, stderr io.Writer) error {
	if sameCleanPath(linkPath, target) {
		return fmt.Errorf("refusing to overwrite target executable %s", target)
	}

	fi, err := os.Lstat(linkPath)
	switch {
	case err == nil:
		state, resolved := classifyShim(linkPath, fi, target)
		if state == shimMatchesTarget {
			fmt.Fprintf(stdout, "shim already installed: %s -> %s\n", linkPath, resolved)
			warnPathResolution(target, linkPath, stderr)
			return nil
		}
		if fi.IsDir() {
			return fmt.Errorf("%s is a directory", linkPath)
		}
		if state != shimStaleManaged && !force {
			return fmt.Errorf("%s already exists (%s, not managed by %s); use --force to replace or pass --dir to install elsewhere",
				linkPath, describeEntry(linkPath, fi), binaryBaseName)
		}
	case !errors.Is(err, os.ErrNotExist):
		return err
	}

	dir := filepath.Dir(linkPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	if err == nil {
		if replaceErr := replaceSymlink(target, linkPath); replaceErr != nil {
			return formatSymlinkError(replaceErr)
		}
	} else {
		if symErr := os.Symlink(target, linkPath); symErr != nil {
			return formatSymlinkError(symErr)
		}
	}

	fmt.Fprintf(stdout, "installed shim: %s -> %s\n", linkPath, target)
	warnPathResolution(target, linkPath, stderr)
	return nil
}

func uninstallShim(target, linkPath string, stdout io.Writer) error {
	fi, err := os.Lstat(linkPath)
	if errors.Is(err, os.ErrNotExist) {
		fmt.Fprintf(stdout, "shim not installed: %s\n", linkPath)
		return nil
	}
	if err != nil {
		return err
	}

	state, _ := classifyShim(linkPath, fi, target)
	if state == shimNotManaged {
		return fmt.Errorf("refusing to remove %s (%s, not managed by %s)",
			linkPath, describeEntry(linkPath, fi), binaryBaseName)
	}

	if err := os.Remove(linkPath); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "removed shim: %s\n", linkPath)
	return nil
}

func printShimStatus(target, linkPath string, stdout io.Writer) {
	fmt.Fprintf(stdout, "target: %s\n", target)

	fi, err := os.Lstat(linkPath)
	switch {
	case errors.Is(err, os.ErrNotExist):
		fmt.Fprintf(stdout, "shim:   %s (not installed)\n", linkPath)
	case err != nil:
		fmt.Fprintf(stdout, "shim:   %s (error: %v)\n", linkPath, err)
	default:
		state, resolved := classifyShim(linkPath, fi, target)
		switch state {
		case shimMatchesTarget:
			fmt.Fprintf(stdout, "shim:   %s -> %s (installed)\n", linkPath, resolved)
		case shimStaleManaged:
			fmt.Fprintf(stdout, "shim:   %s -> %s (stale symlink; run '%s shim install' to update)\n",
				linkPath, resolved, binaryBaseName)
		default:
			fmt.Fprintf(stdout, "shim:   %s (conflict: %s, not managed by %s)\n",
				linkPath, describeEntry(linkPath, fi), binaryBaseName)
		}
	}

	shimName := platformExeName(shimBaseName)
	found, lookErr := exec.LookPath(shimName)
	if lookErr != nil {
		fmt.Fprintf(stdout, "PATH:   %s not found on PATH\n", shimName)
		return
	}
	resolved := resolvePath(found)
	if sameCleanPath(resolved, resolvePath(target)) {
		fmt.Fprintf(stdout, "PATH:   %s -> %s (resolves to %s)\n", found, resolved, binaryBaseName)
	} else {
		fmt.Fprintf(stdout, "PATH:   %s -> %s (other binary, not %s)\n", found, resolved, binaryBaseName)
	}
}

func warnPathResolution(target, linkPath string, stderr io.Writer) {
	shimName := platformExeName(shimBaseName)
	dir := filepath.Dir(linkPath)
	found, err := exec.LookPath(shimName)
	if err != nil {
		fmt.Fprintf(stderr, "note: %s is not in PATH; add it to PATH to invoke '%s'\n", dir, shimName)
		return
	}
	resolved := resolvePath(found)
	if !sameCleanPath(resolved, resolvePath(target)) {
		fmt.Fprintf(stderr, "note: '%s' currently resolves to %s earlier in PATH; place %s before it in PATH to take precedence\n",
			shimName, found, dir)
	}
}

type shimState int

const (
	shimNotManaged shimState = iota
	shimMatchesTarget
	shimStaleManaged
)

func classifyShim(linkPath string, fi os.FileInfo, target string) (shimState, string) {
	if fi.Mode()&os.ModeSymlink == 0 {
		return shimNotManaged, ""
	}
	raw, err := os.Readlink(linkPath)
	if err != nil {
		return shimNotManaged, ""
	}
	dest := raw
	if !filepath.IsAbs(dest) {
		dest = filepath.Join(filepath.Dir(linkPath), dest)
	}
	resolved := resolvePath(dest)
	if sameCleanPath(resolved, resolvePath(target)) {
		return shimMatchesTarget, dest
	}
	// Treat a dangling symlink whose target basename matches our binary as a
	// stale managed shim so install can repair it and uninstall can clean it up.
	if _, statErr := os.Stat(linkPath); errors.Is(statErr, os.ErrNotExist) {
		if strings.EqualFold(filepath.Base(raw), platformExeName(binaryBaseName)) {
			return shimStaleManaged, dest
		}
	}
	return shimNotManaged, resolved
}

func replaceSymlink(target, linkPath string) error {
	if runtime.GOOS == "windows" {
		if err := os.Remove(linkPath); err != nil {
			return err
		}
		return os.Symlink(target, linkPath)
	}

	tmpPath := fmt.Sprintf("%s.%d.tmp", linkPath, os.Getpid())
	_ = os.Remove(tmpPath)
	if err := os.Symlink(target, tmpPath); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, linkPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func formatSymlinkError(err error) error {
	if runtime.GOOS == "windows" {
		return fmt.Errorf("%w (on Windows, creating symlinks requires Developer Mode or Administrator privileges; alternatively define a shell alias)", err)
	}
	return err
}

func describeEntry(path string, fi os.FileInfo) string {
	if fi.Mode()&os.ModeSymlink != 0 {
		if dest, err := os.Readlink(path); err == nil {
			return "symlink -> " + dest
		}
		return "symlink"
	}
	if fi.IsDir() {
		return "directory"
	}
	return "regular file"
}

func resolvePath(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		p = resolved
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return filepath.Clean(p)
}

func sameCleanPath(a, b string) bool {
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}
