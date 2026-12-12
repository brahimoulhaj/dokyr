package store

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"app/internal/brand"
)

var volumeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

func ValidateAppMounts(mounts []AppMount) error {
	if len(mounts) > 50 {
		return fmt.Errorf("at most 50 mounts are allowed")
	}
	targets := map[string]bool{}
	total := 0
	for _, m := range mounts {
		if !path.IsAbs(m.Target) || path.Clean(m.Target) != m.Target || m.Target == "/" || strings.ContainsAny(m.Target, "\x00\r\n:") || targets[m.Target] {
			return fmt.Errorf("mount targets must be unique, absolute container paths other than /")
		}
		targets[m.Target] = true
		switch m.Type {
		case "bind":
			if !path.IsAbs(m.Source) || path.Clean(m.Source) != m.Source || strings.ContainsAny(m.Source, "\x00\r\n:") {
				return fmt.Errorf("bind source must be an absolute Docker host path")
			}
		case "volume":
			if !volumeName.MatchString(m.Source) || len(m.Source) > 128 {
				return fmt.Errorf("volume name must contain letters, numbers, dots, underscores or dashes")
			}
		case "file":
			if m.Source != "" {
				return fmt.Errorf("file mounts cannot specify a source")
			}
			total += len(m.Content)
		default:
			return fmt.Errorf("mount type must be bind, volume or file")
		}
		if m.Type != "file" && m.Content != "" {
			return fmt.Errorf("only file mounts can contain file content")
		}
	}
	if total > 128*1024 {
		return fmt.Errorf("mounted file contents must total at most 128 KiB")
	}
	return nil
}

var processName = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,18}[a-z0-9])?$`)

// ValidateAppProcesses checks an app's extra processes. Names end up in container names,
// which are DNS labels, so they are short slugs.
func ValidateAppProcesses(processes []AppProcess) error {
	if len(processes) > 10 {
		return fmt.Errorf("at most 10 processes are allowed")
	}
	names := map[string]bool{}
	for _, p := range processes {
		if !processName.MatchString(p.Name) || names[p.Name] {
			return fmt.Errorf("process names must be unique: 1 to 20 lowercase letters, digits or dashes, starting with a letter and not ending with a dash")
		}
		names[p.Name] = true
		if strings.TrimSpace(p.Command) == "" || len(p.Command) > 4096 || strings.ContainsRune(p.Command, 0) {
			return fmt.Errorf("process %s needs a command of at most 4096 characters, without NUL", p.Name)
		}
	}
	return nil
}

func ReservedVolumeName(name string) bool {
	n := strings.ToLower(name)
	return n == brand.Slug || strings.HasPrefix(n, brand.Slug+"-") || strings.HasPrefix(n, brand.Slug+"_") ||
		strings.HasPrefix(n, "buildx_") || strings.HasPrefix(n, "buildkit")
}
