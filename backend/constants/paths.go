package constants

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
)

var (
	pathMu              sync.RWMutex
	currentHostPath     string
	currentContainerDir string
	hostFSRoot          = "/host_fs"
	renameFn            = os.Rename
)

func init() {
	setPaths(os.Getenv("DOCUMENT_DATA_PATH"))
}

// setPaths sets the current host and container paths from the environment.
// Exported via lowercase visibility so tests in the same package can call it.
func setPaths(envPath string) {
	currentContainerDir = "/app/documents"
	if strings.TrimSpace(envPath) == "" {
		currentHostPath = DefaultDropboxHostPath()
	} else {
		currentHostPath = NormalizeDropboxHostPath(envPath)
		currentContainerDir = ResolveHostToContainer(currentHostPath)
	}
}

// DefaultDropboxHostPath returns the default host path for document-data inside
// the user's Documents folder (<host-home>/Documents/document-data).
// A repo-relative ./document-data path does not exist in built production images.
func DefaultDropboxHostPath() string {
	return filepath.Join(DetectHostHomeDir(), "Documents", "document-data")
}

// winDrivePathRe matches Windows drive-letter paths such as C:\\Users\\me or D:/data.
var winDrivePathRe = regexp.MustCompile(`^[A-Za-z]:[\\/]`)

// isWindowsDrivePath reports whether p is a Windows drive-letter path. Those host paths
// cannot be reached through the Linux /host_fs mount, but the compose file bind-mounts the
// very same folder at /app/documents, so the container simply uses that mount.
func isWindowsDrivePath(p string) bool {
	return winDrivePathRe.MatchString(strings.TrimSpace(p))
}

// DetectHostHomeDir inspects /host_fs/Users (macOS) and /host_fs/home (Linux)
// to find the primary host user home directory.
func DetectHostHomeDir() string {
	for _, root := range []string{"/Users", "/home"} {
		entries, err := os.ReadDir(filepath.Join(hostFSRoot, root))
		if err == nil {
			for _, e := range entries {
				name := e.Name()
				if e.IsDir() && !strings.HasPrefix(name, ".") && name != "Shared" && name != "Guest" {
					return filepath.Join(root, name)
				}
			}
		}
	}
	return "/home/premo"
}

// NormalizeDropboxHostPath ensures that the folder name is ALWAYS "document-data".
// If the user supplies a parent path like "/home/user/Desktop", it appends "document-data".
func NormalizeDropboxHostPath(hostPath string) string {
	trimmed := strings.TrimSpace(hostPath)
	if trimmed == "" {
		return DefaultDropboxHostPath()
	}

	// Security guard: reject any path containing a ".." traversal segment (e.g. "../foo", "a/../b").
	normalizedSlashes := strings.ReplaceAll(trimmed, "\\", "/")
	for _, seg := range strings.Split(normalizedSlashes, "/") {
		if seg == ".." {
			log.Printf("NormalizeDropboxHostPath: rejecting path with traversal: %s", hostPath)
			return DefaultDropboxHostPath()
		}
	}

	// Windows host path (e.g. C:\\Users\\me\\Documents\\document-data): keep it as a
	// forward-slash path for display/storage; never run it through Unix path cleaning.
	if isWindowsDrivePath(trimmed) {
		p := path.Clean(normalizedSlashes)
		if path.Base(p) != "document-data" {
			p = path.Join(p, "document-data")
		}
		return p
	}

	cleaned := filepath.Clean(trimmed)
	if cleaned == "" || cleaned == "." || cleaned == "./document-data" || cleaned == "document-data" {
		return DefaultDropboxHostPath()
	}

	// Expand ~/ to host user home if running in container
	if strings.HasPrefix(cleaned, "~") {
		cleaned = filepath.Join(DetectHostHomeDir(), strings.TrimPrefix(cleaned, "~"))
	}

	// If user enters without leading slash e.g. "home/premo/..." or "Users/aj/...", prepend "/"
	if strings.HasPrefix(cleaned, "home/") || strings.HasPrefix(cleaned, "Users/") {
		cleaned = "/" + cleaned
	}

	// If the path does not end with "document-data", append it
	if filepath.Base(cleaned) != "document-data" {
		cleaned = filepath.Join(cleaned, "document-data")
	}
	return cleaned
}

// RewriteStoredPathPrefix rewrites uri from oldBase to newBase when uri resides under oldBase.
func RewriteStoredPathPrefix(uri, oldBase, newBase string) (string, bool) {
	trimmed := strings.TrimSpace(uri)
	if trimmed == "" || oldBase == "" || newBase == "" || oldBase == newBase {
		return uri, false
	}
	cleanURI := filepath.Clean(trimmed)
	cleanOld := filepath.Clean(oldBase)
	cleanNew := filepath.Clean(newBase)
	if cleanURI == cleanOld {
		return cleanNew, true
	}
	prefix := cleanOld + string(filepath.Separator)
	if strings.HasPrefix(cleanURI, prefix) {
		rel := strings.TrimPrefix(cleanURI, prefix)
		return filepath.Join(cleanNew, rel), true
	}
	return uri, false
}

// ResolveHostToContainer maps a host path to its container-accessible path.
// When Docker mounts / to /host_fs, host path /home/user/x maps to /host_fs/home/user/x.
func ResolveHostToContainer(hostPath string) string {
	if isWindowsDrivePath(hostPath) {
		return "/app/documents"
	}
	cleaned := filepath.Clean(strings.TrimSpace(hostPath))
	if cleaned == "" || cleaned == "." || cleaned == "./document-data" || cleaned == "document-data" {
		return "/app/documents"
	}

	// If already an internal container path
	if strings.HasPrefix(cleaned, "/app/documents") || strings.HasPrefix(cleaned, "/host_fs") {
		return cleaned
	}

	// Inside a Docker container, /app/documents is bind-mounted from DOCUMENT_DATA_PATH
	// (defaulting to ~/Documents/document-data). Use that mount when resolving the default
	// path (unless DOCUMENT_DATA_PATH was explicitly pointed somewhere else) so macOS, Linux,
	// and Windows Docker Desktop all share the mounted host directory reliably.
	if cleaned == DefaultDropboxHostPath() {
		if fi, err := os.Stat("/app/documents"); err == nil && fi.IsDir() {
			envDoc := strings.TrimSpace(os.Getenv("DOCUMENT_DATA_PATH"))
			if envDoc == "" || NormalizeDropboxHostPath(envDoc) == cleaned {
				return "/app/documents"
			}
		}
	}

	// Check if running inside container with /host_fs mount
	if fi, err := os.Stat(hostFSRoot); err == nil && fi.IsDir() {
		return filepath.Join(hostFSRoot, cleaned)
	}

	// Outside container / local dev
	return cleaned
}

// copyFile copies a single file and ensures 0666 permissions.
// Sets umask to 0 temporarily so the file is created with 0666 regardless of session umask.
func copyFile(src, dst string) error {
	oldUmask := syscall.Umask(0)
	defer syscall.Umask(oldUmask)

	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0666)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return os.Chmod(dst, 0666)
}

// SafeMove moves a file from src to dst. It first attempts atomic os.Rename.
// If that fails with EXDEV (cross-device/mount-boundary move), it falls back to
// copyFile + chmod + remove, ensuring 0666 permissions on the destination.
func SafeMove(src, dst string) error {
	if src == dst {
		return nil
	}

	// Ensure destination parent directory exists
	if err := os.MkdirAll(filepath.Dir(dst), 0777); err != nil {
		return fmt.Errorf("failed to create destination directory: %w", err)
	}

	// Try atomic rename first; capture error for EXDEV detection
	renameErr := renameFn(src, dst)
	if renameErr == nil {
		_ = os.Chmod(dst, 0666)
		return nil
	}

	// Rename failed — check if it's cross-device (EXDEV) or another error
	var errno syscall.Errno
	if errors.As(renameErr, &errno) && errno == syscall.EXDEV {
		log.Printf("Cross-device move detected (%s -> %s), using copy+remove fallback.\n", src, dst)
	}

	// Fall back to copy + remove
	if err := copyFile(src, dst); err != nil {
		return fmt.Errorf("safe move copy failed: %w", err)
	}

	if err := os.Chmod(dst, 0666); err != nil {
		return fmt.Errorf("failed to chmod destination: %w", err)
	}

	if err := os.Remove(src); err != nil {
		// File is already copied to destination; source removal failed
		// File exists at destination — caller can decide if this is recoverable
		log.Printf("Warning: failed to remove source file %s after successful copy to %s: %v\n", src, dst, err)
	}

	return nil
}

// copyDir recursively copies a directory and its contents.
// Max depth is capped at 64 to prevent runaway recursion (Zip Slip / deep-dir attacks).
const maxCopyDepth = 64

func copyDir(src, dst string) error {
	return copyDirDepth(src, dst, 0)
}

func copyDirDepth(src, dst string, depth int) error {
	if depth > maxCopyDepth {
		return fmt.Errorf("copy depth limit exceeded (%d) — possible directory recursion attack", maxCopyDepth)
	}
	if err := os.MkdirAll(dst, 0777); err != nil {
		return err
	}
	_ = os.Chmod(dst, 0777)

	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())

		if entry.IsDir() {
			if err := copyDirDepth(srcPath, dstPath, depth+1); err != nil {
				return err
			}
		} else {
			if err := copyFile(srcPath, dstPath); err != nil {
				return err
			}
		}
	}
	return nil
}

// moveDirectory moves a directory from src to dst.
// It first attempts an atomic os.Rename. If that fails (e.g. cross-device EXDEV),
// it recursively copies all files, verifies, and removes the old directory.
func moveDirectory(src, dst string) error {
	if src == dst {
		return nil
	}

	srcFi, srcErr := os.Stat(src)
	if srcErr != nil {
		// If source doesn't exist, nothing to move
		return nil
	}

	dstFi, dstErr := os.Stat(dst)
	if dstErr == nil && os.SameFile(srcFi, dstFi) {
		log.Printf("Source %s and destination %s are the same physical directory; skipping move.\n", src, dst)
		return nil
	}

	// Verify parent directory of dst exists (do not create arbitrary non-existent parent paths)
	dstParent := filepath.Dir(dst)
	if fi, err := os.Stat(dstParent); err != nil || !fi.IsDir() {
		return fmt.Errorf("destination parent directory %s does not exist on your computer", dstParent)
	}
	_ = os.Chmod(dstParent, 0777)

	// Try atomic rename first
	if err := os.Rename(src, dst); err == nil {
		log.Printf("Successfully moved folder atomically from %s to %s\n", src, dst)
		return nil
	}

	// If rename failed (cross-device move or target already exists), copy recursively
	log.Printf("Atomic rename failed, performing recursive copy from %s to %s\n", src, dst)
	if err := copyDir(src, dst); err != nil {
		return fmt.Errorf("failed to copy files to new destination: %w", err)
	}

	// Remove old directory after successful copy
	if src != "/app/documents" {
		if err := os.RemoveAll(src); err != nil {
			log.Printf("Warning: failed to remove old directory %s after copy: %v\n", src, err)
		}
	} else {
		// If src is the /app/documents mount point, clear its contents without trying to unlink the mount point itself
		entries, _ := os.ReadDir(src)
		for _, e := range entries {
			_ = os.RemoveAll(filepath.Join(src, e.Name()))
		}
	}

	return nil
}

// MoveDropboxLocation moves the entire existing "document-data" folder and all its child
// items to the new host path, ensuring "document-data" is preserved as the folder name.
func MoveDropboxLocation(newHostPath string) (containerPath string, err error) {
	pathMu.Lock()
	defer pathMu.Unlock()

	normalizedNewHost := NormalizeDropboxHostPath(newHostPath)
	targetContainer := ResolveHostToContainer(normalizedNewHost)
	oldContainer := currentContainerDir

	// Verify that the parent directory of document-data actually exists on the host computer!
	// We do NOT create missing parent folders (e.g. if user types /home/premo/test/ but test does not exist).
	if normalizedNewHost != DefaultDropboxHostPath() || ResolveHostToContainer(normalizedNewHost) != "/app/documents" {
		parentHost := filepath.Dir(normalizedNewHost)
		parentContainer := ResolveHostToContainer(parentHost)

		fi, err := os.Stat(parentContainer)
		if err != nil || !fi.IsDir() {
			if normalizedNewHost == DefaultDropboxHostPath() {
				if mkErr := os.MkdirAll(parentContainer, 0777); mkErr != nil {
					return "", fmt.Errorf("parent directory '%s' does not exist on your computer. Please select an existing folder", parentHost)
				}
			} else {
				return "", fmt.Errorf("parent directory '%s' does not exist on your computer. Please select an existing folder", parentHost)
			}
		}
	}

	syscall.Umask(0)

	// If source directory exists and is different from target, move it!
	if oldContainer != targetContainer {
		if fi, err := os.Stat(oldContainer); err == nil && fi.IsDir() {
			log.Printf("Moving document-data folder from %s to %s\n", oldContainer, targetContainer)
			if err := moveDirectory(oldContainer, targetContainer); err != nil {
				return "", fmt.Errorf("failed to move document-data folder: %w", err)
			}
		}
	}

	// Ensure target subdirectories exist with 0777 permissions
	inbox := filepath.Join(targetContainer, "inbox")
	processed := filepath.Join(targetContainer, "processed")

	if err := os.MkdirAll(inbox, 0777); err != nil {
		return "", fmt.Errorf("failed to create inbox directory at %s: %w", inbox, err)
	}
	_ = os.Chmod(inbox, 0777)

	if err := os.MkdirAll(processed, 0777); err != nil {
		return "", fmt.Errorf("failed to create processed directory at %s: %w", processed, err)
	}
	_ = os.Chmod(processed, 0777)
	_ = os.Chmod(targetContainer, 0777)

	// Verify write access
	testFile := filepath.Join(inbox, ".write_test")
	if err := os.WriteFile(testFile, []byte("ok"), 0666); err != nil {
		return "", fmt.Errorf("directory %s is not writable: %w", inbox, err)
	}
	_ = os.Remove(testFile)

	currentHostPath = normalizedNewHost
	currentContainerDir = targetContainer
	return targetContainer, nil
}

// SetDropboxLocation sets the active dropbox location without moving files (used on startup).
func SetDropboxLocation(hostPath string) (containerPath string, err error) {
	pathMu.Lock()
	defer pathMu.Unlock()

	normalized := NormalizeDropboxHostPath(hostPath)
	targetContainer := ResolveHostToContainer(normalized)

	inbox := filepath.Join(targetContainer, "inbox")
	processed := filepath.Join(targetContainer, "processed")

	syscall.Umask(0)

	if err := os.MkdirAll(inbox, 0777); err != nil {
		return "", fmt.Errorf("failed to create inbox directory at %s: %w", inbox, err)
	}
	_ = os.Chmod(inbox, 0777)

	if err := os.MkdirAll(processed, 0777); err != nil {
		return "", fmt.Errorf("failed to create processed directory at %s: %w", processed, err)
	}
	_ = os.Chmod(processed, 0777)
	_ = os.Chmod(targetContainer, 0777)

	testFile := filepath.Join(inbox, ".write_test")
	if err := os.WriteFile(testFile, []byte("ok"), 0666); err != nil {
		return "", fmt.Errorf("directory %s is not writable: %w", inbox, err)
	}
	_ = os.Remove(testFile)

	currentHostPath = normalized
	currentContainerDir = targetContainer
	return targetContainer, nil
}

func GetCurrentHostPath() string {
	pathMu.RLock()
	defer pathMu.RUnlock()
	return currentHostPath
}

func GetCurrentContainerDir() string {
	pathMu.RLock()
	defer pathMu.RUnlock()
	return currentContainerDir
}

func GetInboxPath() string {
	pathMu.RLock()
	defer pathMu.RUnlock()
	return filepath.Join(currentContainerDir, "inbox")
}

func GetProcessedPath() string {
	pathMu.RLock()
	defer pathMu.RUnlock()
	return filepath.Join(currentContainerDir, "processed")
}
