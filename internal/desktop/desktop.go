package desktop

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fikrilal/agy-auth/internal/backup"
)

var (
	ErrNoProfile      = errors.New("no Antigravity desktop profile found")
	ErrRunningProcess = errors.New("Antigravity desktop is currently running")
	ErrBinaryNotFound = errors.New("Antigravity desktop binary not found")
)

const DesktopRetention = 5

const (
	// ScopeFileName is written by Antigravity's authstore to bind credentials
	// to the signed-in user scope.
	ScopeFileName = "credential-user-scope"

	// UpdaterIDFile is the Electron updater UUID in the Desktop user-data directory.
	// It is not an auth file: HasProfile ignores it, and a snapshot that lacks it
	// must not delete the live file.
	UpdaterIDFile = ".updaterId"

	// InstallationIDFile is the UUID used by Desktop's embedded language_server
	// under ~/.gemini/antigravity/installation_id.
	InstallationIDFile = "installation_id"

	appStorageFileName         = "app_storage.json"
	appStorageLastLoginUserKey = "agy.onboarding.lastLoginUsername"
	appStorageLastLoginGCPKey  = "agy.onboarding.lastLoginIsGcpTos"
	jetskiLastLoginUserKey     = "jetski.onboarding.lastLoginUsername"
	jetskiLastLoginGCPKey      = "jetski.onboarding.lastLoginIsGcpTos"
	vscodeGlobalStateRel       = "User/globalStorage/state.vscdb"
)

// AuthFiles are the specific authentication and identity state files in
// the Electron user data directory that must be snapshotted and restored.
var AuthFiles = []string{
	"Cookies",
	"Cookies-journal",
	"Cookies-wal",
	"Cookies-shm",
	appStorageFileName,
	"Preferences",
	ScopeFileName,
}

// AuthDirs are the subdirectories in user data containing session state.
var AuthDirs = []string{
	"Local Storage",
}

// UpdaterIDPath is the live updater id inside a Desktop user-data directory.
func UpdaterIDPath(configDir string) string {
	return filepath.Join(configDir, UpdaterIDFile)
}

// InstallationIDPath is the live language_server installation id inside Desktop's data directory.
func InstallationIDPath(dataDir string) string {
	return filepath.Join(dataDir, InstallationIDFile)
}

// ProcessOps abstracts process detection and management for testability.
type ProcessOps struct {
	FindProcesses func() ([]int, error)
	KillProcess   func(pid int) error
	StartProcess  func(bin string) error
}

// Manager coordinates profile snapshots, restoration, and process lifecycle
// for the Antigravity Desktop application.
type Manager struct {
	ConfigDir     string
	DataDir       string
	ScopeFile     string
	BinPath       string
	BackupDir     string
	UserScopeFile string
	Codec         backup.Codec
	Ops           *ProcessOps
}

func (m *Manager) SetCodec(codec backup.Codec) {
	m.Codec = codec
}

// NewManager creates a desktop manager for the given configuration directory.
// When configDir is empty, default host paths (ConfigDir, DataDir, and
// platform-specific ScopeFile) are resolved. Passing an explicit configDir
// leaves DataDir and ScopeFile unset so isolated tests never touch host paths.
func NewManager(configDir string, binPath string, backupDir string) *Manager {
	useDefaultConfig := configDir == ""
	if useDefaultConfig {
		configDir = DefaultConfigDir()
	}
	if binPath == "" {
		binPath = DefaultBinaryPath()
	}
	var dataDir, scopeFile string
	if useDefaultConfig {
		dataDir = DefaultDataDir()
		scopeFile = DefaultScopeFile(configDir)
	}
	userScopeFile := os.Getenv("AGY_USER_SCOPE_FILE")
	if userScopeFile == "" && useDefaultConfig {
		userScopeFile = DefaultUserScopePath()
	}
	return &Manager{
		ConfigDir:     configDir,
		DataDir:       dataDir,
		ScopeFile:     scopeFile,
		BinPath:       binPath,
		BackupDir:     backupDir,
		UserScopeFile: userScopeFile,
	}
}

func hasDesktopHubProfile(dir string) bool {
	if dir == "" {
		return false
	}
	for _, marker := range []string{appStorageFileName, ScopeFileName} {
		if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
			return true
		}
	}
	return false
}

func isVSCodeForkProfile(dir string) bool {
	if dir == "" || hasDesktopHubProfile(dir) {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, filepath.FromSlash(vscodeGlobalStateRel)))
	return err == nil
}

// DefaultConfigDir resolves the Antigravity Electron userData directory.
func DefaultConfigDir() string {
	if env := os.Getenv("AGY_DESKTOP_HOME"); env != "" {
		return env
	}
	if env := os.Getenv("AGY_DESKTOP_CONFIG_DIR"); env != "" {
		return env
	}
	base, err := os.UserConfigDir()
	if err != nil {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return resolveDesktopConfigDir(base)
}

func resolveDesktopConfigDir(base string) string {
	ideDir := filepath.Join(base, "Antigravity IDE")
	legacyDir := filepath.Join(base, "Antigravity")
	if hasDesktopHubProfile(legacyDir) {
		return legacyDir
	}
	if hasDesktopHubProfile(ideDir) {
		return ideDir
	}
	if HasProfile(legacyDir) {
		return legacyDir
	}
	if HasProfile(ideDir) && !isVSCodeForkProfile(ideDir) {
		return ideDir
	}
	if !isVSCodeForkProfile(ideDir) {
		if _, err := os.Stat(ideDir); err == nil {
			return ideDir
		}
	}
	return legacyDir
}

// DefaultDataDir resolves Antigravity Desktop's language_server data directory
// (~/.gemini/antigravity).
func DefaultDataDir() string {
	if env := os.Getenv("AGY_DESKTOP_DATA_DIR"); env != "" {
		return env
	}
	if os.Getenv("AGY_DESKTOP_HOME") != "" || os.Getenv("AGY_DESKTOP_CONFIG_DIR") != "" {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".gemini", "antigravity")
	}
	return filepath.Join(home, ".gemini", "antigravity")
}

// DefaultScopeFile resolves the credential-user-scope file used by Desktop's
// embedded language_server. On case-sensitive Linux filesystems, language_server
// stores it under <config>/antigravity/credential-user-scope rather than
// <config>/Antigravity/credential-user-scope.
func DefaultScopeFile(configDir string) string {
	if configDir == "" {
		return ""
	}
	if runtime.GOOS == "linux" && (filepath.Base(configDir) == "Antigravity" || filepath.Base(configDir) == "Antigravity IDE") {
		return filepath.Join(filepath.Dir(configDir), "antigravity", ScopeFileName)
	}
	return filepath.Join(configDir, ScopeFileName)
}

// DefaultUserScopePath resolves the Antigravity 2.0 credential-user-scope file path.
func DefaultUserScopePath() string {
	if env := os.Getenv("AGY_USER_SCOPE_FILE"); env != "" {
		return env
	}
	base, err := os.UserConfigDir()
	if err != nil {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "antigravity", "credential-user-scope")
}

// UserScopeForSubject returns the Antigravity 2.0 user scope identifier ("u" + sha256(sub)[:16]).
func UserScopeForSubject(subject string) string {
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(subject))
	return "u" + hex.EncodeToString(sum[:])[:16]
}

func (m *Manager) userScopePath() string {
	if m == nil {
		return ""
	}
	if m.UserScopeFile != "" {
		return m.UserScopeFile
	}
	if m.ConfigDir != "" && m.ConfigDir != DefaultConfigDir() {
		return filepath.Join(filepath.Dir(m.ConfigDir), "credential-user-scope")
	}
	return ""
}

// WriteUserScope updates the credential-user-scope file for the given Google subject.
func (m *Manager) WriteUserScope(subject string) error {
	scope := UserScopeForSubject(subject)
	path := m.userScopePath()
	if scope == "" || path == "" {
		return nil
	}
	return writeFileAtomic(path, []byte(scope), 0o600)
}

// ReadUserScope reads the active credential-user-scope identifier if present.
func (m *Manager) ReadUserScope() string {
	path := m.userScopePath()
	if path == "" {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// DetectAccountSubjectMatch compares the live credential-user-scope against the expected Google subject.
func (m *Manager) DetectAccountSubjectMatch(subject string) (matched bool, known bool) {
	expected := UserScopeForSubject(subject)
	live := m.ReadUserScope()
	if expected == "" || live == "" {
		return false, false
	}
	return strings.EqualFold(live, expected), true
}

func darwinBinaryCandidates(home string, preferIDE bool) []string {
	appCandidates := []string{
		"/Applications/Antigravity.app/Contents/MacOS/Antigravity",
	}
	ideCandidates := []string{
		"/Applications/Antigravity IDE.app/Contents/MacOS/Electron",
		"/Applications/Antigravity IDE.app/Contents/MacOS/Antigravity IDE",
	}
	if home != "" {
		appCandidates = append(appCandidates,
			filepath.Join(home, "Applications", "Antigravity.app", "Contents", "MacOS", "Antigravity"),
		)
		ideCandidates = append(ideCandidates,
			filepath.Join(home, "Applications", "Antigravity IDE.app", "Contents", "MacOS", "Electron"),
			filepath.Join(home, "Applications", "Antigravity IDE.app", "Contents", "MacOS", "Antigravity IDE"),
		)
	}
	if preferIDE {
		return append(ideCandidates, appCandidates...)
	}
	return append(appCandidates, ideCandidates...)
}

// DefaultBinaryPath resolves the installed Antigravity desktop executable.
func DefaultBinaryPath() string {
	if env := os.Getenv("AGY_DESKTOP_BIN"); env != "" {
		return env
	}
	switch runtime.GOOS {
	case "darwin":
		home, _ := os.UserHomeDir()
		preferIDE := filepath.Base(DefaultConfigDir()) == "Antigravity IDE"
		candidates := darwinBinaryCandidates(home, preferIDE)
		for _, c := range candidates {
			if _, err := os.Stat(c); err == nil {
				return c
			}
		}
		return "/Applications/Antigravity.app/Contents/MacOS/Antigravity"
	case "windows":
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			local = `C:\Users\Default\AppData\Local`
		}
		return filepath.Join(local, "Programs", "Antigravity", "Antigravity.exe")
	default:
		candidates := []string{
			"/opt/antigravity/Antigravity-x64/antigravity",
			"/opt/antigravity/antigravity",
			"/usr/bin/antigravity",
			"/usr/local/bin/antigravity",
		}
		for _, c := range candidates {
			if _, err := os.Stat(c); err == nil {
				return c
			}
		}
		if p, err := exec.LookPath("antigravity"); err == nil {
			return p
		}
		return candidates[0]
	}
}

// HasProfile checks if the specified directory contains an active session.
func HasProfile(dir string) bool {
	if _, err := os.Stat(dir); err != nil {
		return false
	}
	for _, f := range AuthFiles {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			return true
		}
	}
	for _, d := range AuthDirs {
		if _, err := os.Stat(filepath.Join(dir, d)); err == nil {
			return true
		}
	}
	return false
}

// LastLoginEmail returns the last signed-in email stored in app_storage.json,
// or empty string when unavailable.
func LastLoginEmail(configDir string) string {
	if configDir == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(configDir, appStorageFileName))
	if err != nil {
		return ""
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ""
	}
	for _, key := range []string{jetskiLastLoginUserKey, appStorageLastLoginUserKey} {
		if value, _ := doc[key].(string); strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// SyncAppStorage updates onboarding last-login metadata inside an existing
// app_storage.json without disturbing other Desktop preferences or layouts.
// If app_storage.json does not exist yet, it is a no-op.
func (m *Manager) SyncAppStorage(email string, isGCP bool) error {
	if m == nil || m.ConfigDir == "" {
		return nil
	}
	path := filepath.Join(m.ConfigDir, appStorageFileName)
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", appStorageFileName, err)
	}
	var doc map[string]any
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		doc = make(map[string]any)
	} else {
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		dec.UseNumber()
		if err := dec.Decode(&doc); err != nil {
			return fmt.Errorf("parse %s: %w", appStorageFileName, err)
		}
	}
	if doc == nil {
		doc = make(map[string]any)
	}
	if trimmedEmail := strings.TrimSpace(email); trimmedEmail != "" {
		doc[appStorageLastLoginUserKey] = trimmedEmail
		doc[jetskiLastLoginUserKey] = trimmedEmail
	}
	gcpVal := "false"
	if isGCP {
		gcpVal = "true"
	}
	doc[appStorageLastLoginGCPKey] = gcpVal
	doc[jetskiLastLoginGCPKey] = gcpVal
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", appStorageFileName, err)
	}
	out = append(out, '\n')
	if err := writeFileAtomic(path, out, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", appStorageFileName, err)
	}
	return nil
}

// ClearUserScope deletes live credential-user-scope files so Desktop's embedded
// language_server recomputes the user scope for the newly activated account.
func (m *Manager) ClearUserScope() error {
	if m == nil {
		return nil
	}
	paths := m.scopeFilePaths()
	for _, p := range paths {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", ScopeFileName, err)
		}
	}
	return nil
}

func (m *Manager) scopeFilePaths() []string {
	var paths []string
	if m.ConfigDir != "" {
		paths = append(paths, filepath.Join(m.ConfigDir, ScopeFileName))
	}
	if m.ScopeFile != "" {
		cleanScope := filepath.Clean(m.ScopeFile)
		dup := false
		for _, p := range paths {
			if filepath.Clean(p) == cleanScope {
				dup = true
				break
			}
		}
		if !dup {
			paths = append(paths, m.ScopeFile)
		}
	}
	return paths
}

// DetectAccountEmail inspects app_storage.json in ConfigDir and returns the
// logged-in account email when present, or an empty string if unknown.
func (m *Manager) DetectAccountEmail() string {
	if m == nil || m.ConfigDir == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(m.ConfigDir, appStorageFileName))
	if err != nil {
		return ""
	}
	if m.Codec != nil && m.Codec.IsEncrypted(raw) {
		if decoded, decErr := m.Codec.Decode(raw); decErr == nil {
			raw = decoded
		}
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ""
	}
	return extractEmailFromMap(doc)
}

func extractEmailFromMap(doc map[string]any) string {
	for _, key := range []string{jetskiLastLoginUserKey, appStorageLastLoginUserKey, "email", "userEmail", "accountEmail", "lastLoginUsername", "username", "user", "account"} {
		val, ok := doc[key]
		if !ok {
			continue
		}
		switch v := val.(type) {
		case string:
			trimmed := strings.TrimSpace(v)
			if strings.Contains(trimmed, "@") {
				return trimmed
			}
		case map[string]any:
			if nested := extractEmailFromMap(v); nested != "" {
				return nested
			}
		}
	}
	return ""
}

func (m *Manager) encodeData(raw []byte) ([]byte, error) {
	if m == nil || m.Codec == nil {
		return raw, nil
	}
	return m.Codec.Encode(raw)
}

func (m *Manager) decodeData(raw []byte) ([]byte, error) {
	if m == nil || m.Codec == nil {
		return raw, nil
	}
	return m.Codec.Decode(raw)
}

// Snapshot copies the whitelisted session files from ConfigDir into destDir atomically.
func (m *Manager) Snapshot(destDir string) error {
	if !HasProfile(m.ConfigDir) {
		return ErrNoProfile
	}
	parentDir := filepath.Dir(destDir)
	if err := os.MkdirAll(parentDir, 0o700); err != nil {
		return fmt.Errorf("create snapshot parent directory: %w", err)
	}
	if err := os.Chmod(parentDir, 0o700); err != nil {
		return err
	}

	stageDir, err := os.MkdirTemp(parentDir, "."+filepath.Base(destDir)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create snapshot staging directory: %w", err)
	}
	defer func() {
		_ = os.RemoveAll(stageDir)
	}()
	if err := os.Chmod(stageDir, 0o700); err != nil {
		return err
	}

	copiedScope := false
	for _, file := range AuthFiles {
		srcPath := filepath.Join(m.ConfigDir, file)
		if _, err := os.Stat(srcPath); err != nil {
			continue
		}
		data, err := os.ReadFile(srcPath)
		if err != nil {
			return fmt.Errorf("read %s: %w", file, err)
		}
		encoded, err := m.encodeData(data)
		if err != nil {
			return fmt.Errorf("encrypt %s snapshot: %w", file, err)
		}
		destPath := filepath.Join(stageDir, file)
		if err := writeFileAtomic(destPath, encoded, 0o600); err != nil {
			return fmt.Errorf("write %s snapshot: %w", file, err)
		}
		if file == ScopeFileName {
			copiedScope = true
		}
	}
	if !copiedScope && m.ScopeFile != "" {
		if data, err := os.ReadFile(m.ScopeFile); err == nil {
			encoded, encErr := m.encodeData(data)
			if encErr != nil {
				return fmt.Errorf("encrypt %s snapshot: %w", ScopeFileName, encErr)
			}
			if err := writeFileAtomic(filepath.Join(stageDir, ScopeFileName), encoded, 0o600); err != nil {
				return fmt.Errorf("write %s snapshot: %w", ScopeFileName, err)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("read %s: %w", ScopeFileName, err)
		}
	}

	for _, dir := range AuthDirs {
		srcSub := filepath.Join(m.ConfigDir, dir)
		if _, err := os.Stat(srcSub); err != nil {
			continue
		}
		destSub := filepath.Join(stageDir, dir)
		if err := copyDirTransform(srcSub, destSub, m.encodeData); err != nil {
			return fmt.Errorf("copy %s: %w", dir, err)
		}
	}

	if err := copyUpdaterID(m.ConfigDir, stageDir); err != nil {
		return err
	}

	return swapDirAtomic(stageDir, destDir)
}

// Restore restores the session profile from srcDir into ConfigDir atomically, backing up the current profile first.
func (m *Manager) Restore(srcDir string) error {
	if !HasProfile(srcDir) {
		return fmt.Errorf("source %s: %w", srcDir, ErrNoProfile)
	}

	if err := os.MkdirAll(m.ConfigDir, 0o700); err != nil {
		return fmt.Errorf("ensure config dir: %w", err)
	}
	if err := os.Chmod(m.ConfigDir, 0o700); err != nil {
		return err
	}

	stageRoot, err := os.MkdirTemp(m.ConfigDir, ".restore-stage-*")
	if err != nil {
		return fmt.Errorf("create restore staging dir: %w", err)
	}
	defer func() {
		_ = os.RemoveAll(stageRoot)
	}()
	if err := os.Chmod(stageRoot, 0o700); err != nil {
		return err
	}

	stagedFiles := make(map[string][]byte, len(AuthFiles))
	for _, file := range AuthFiles {
		srcPath := filepath.Join(srcDir, file)
		if _, err := os.Stat(srcPath); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return fmt.Errorf("stat %s: %w", file, err)
		}
		raw, err := os.ReadFile(srcPath)
		if err != nil {
			return fmt.Errorf("read %s: %w", file, err)
		}
		decoded, err := m.decodeData(raw)
		if err != nil {
			return fmt.Errorf("decrypt %s: %w", file, err)
		}
		stagedFiles[file] = decoded
	}

	stagedDirs := make(map[string]string, len(AuthDirs))
	for _, dir := range AuthDirs {
		srcSub := filepath.Join(srcDir, dir)
		if _, err := os.Stat(srcSub); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return fmt.Errorf("stat %s: %w", dir, err)
		}
		stageSub := filepath.Join(stageRoot, dir)
		if err := copyDirTransform(srcSub, stageSub, m.decodeData); err != nil {
			return fmt.Errorf("stage %s: %w", dir, err)
		}
		stagedDirs[dir] = stageSub
	}

	if m.BackupDir != "" && HasProfile(m.ConfigDir) {
		if err := m.backupLive(); err != nil {
			return fmt.Errorf("desktop profile backup: %w", err)
		}
	}

	for _, file := range AuthFiles {
		destPath := filepath.Join(m.ConfigDir, file)
		data, ok := stagedFiles[file]
		if !ok {
			_ = os.Remove(destPath)
			continue
		}
		if err := writeFileAtomic(destPath, data, 0o600); err != nil {
			return fmt.Errorf("restore %s: %w", file, err)
		}
	}
	if m.ScopeFile != "" && filepath.Clean(m.ScopeFile) != filepath.Clean(filepath.Join(m.ConfigDir, ScopeFileName)) {
		if data, ok := stagedFiles[ScopeFileName]; ok {
			if err := writeFileAtomic(m.ScopeFile, data, 0o600); err != nil {
				return fmt.Errorf("restore %s: %w", ScopeFileName, err)
			}
		} else {
			_ = os.Remove(m.ScopeFile)
		}
	}

	for _, dir := range AuthDirs {
		destSub := filepath.Join(m.ConfigDir, dir)
		stageSub, ok := stagedDirs[dir]
		if !ok {
			_ = os.RemoveAll(destSub)
			continue
		}
		if err := swapDirAtomic(stageSub, destSub); err != nil {
			return fmt.Errorf("restore %s: %w", dir, err)
		}
	}
	if err := copyUpdaterID(srcDir, m.ConfigDir); err != nil {
		return err
	}
	return nil
}

// copyUpdaterID copies .updaterId when the source has one.
// A missing source leaves the destination file in place.
func copyUpdaterID(srcDir, destDir string) error {
	data, err := os.ReadFile(filepath.Join(srcDir, UpdaterIDFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", UpdaterIDFile, err)
	}
	if err := writeFileAtomic(filepath.Join(destDir, UpdaterIDFile), data, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", UpdaterIDFile, err)
	}
	return nil
}

func (m *Manager) backupLive() error {
	backupBase := filepath.Join(m.BackupDir, "desktop")
	if err := os.MkdirAll(backupBase, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(backupBase, 0o700); err != nil {
		return err
	}

	stamp := time.Now().UTC().Format("20060102T150405.000000000Z")
	target := filepath.Join(backupBase, fmt.Sprintf("desktop-%s", stamp))
	for i := 1; ; i++ {
		if _, err := os.Stat(target); errors.Is(err, os.ErrNotExist) {
			break
		}
		target = filepath.Join(backupBase, fmt.Sprintf("desktop-%s-%d", stamp, i))
	}

	if err := m.Snapshot(target); err != nil {
		return err
	}
	m.pruneBackups(backupBase, DesktopRetention)
	return nil
}

func (m *Manager) pruneBackups(dir string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var backups []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "desktop-") {
			backups = append(backups, filepath.Join(dir, e.Name()))
		}
	}
	if len(backups) <= keep {
		return
	}
	sort.Strings(backups)
	for i := 0; i < len(backups)-keep; i++ {
		_ = os.RemoveAll(backups[i])
	}
}

// RunningPIDs returns running Antigravity Desktop PIDs with the main Electron
// process ordered first, followed by helper and embedded language_server PIDs.
func (m *Manager) RunningPIDs() ([]int, error) {
	if m.Ops != nil && m.Ops.FindProcesses != nil {
		return m.Ops.FindProcesses()
	}
	return findDefaultProcesses(m.BinPath)
}

// IsRunning reports whether Antigravity Desktop is currently running and returns its main PID.
func (m *Manager) IsRunning() (bool, int, error) {
	pids, err := m.RunningPIDs()
	if err != nil {
		return false, 0, err
	}
	if len(pids) > 0 {
		return true, pids[0], nil
	}
	return false, 0, nil
}

// Terminate sends a graceful termination signal and awaits exit of the main
// process and any remaining Desktop child processes, falling back to force kill.
func (m *Manager) Terminate(pid int, timeout time.Duration) error {
	if m.Ops != nil && m.Ops.KillProcess != nil {
		return m.Ops.KillProcess(pid)
	}
	if pid <= 0 || pid == os.Getpid() {
		return nil
	}

	_ = signalTerminate(pid)

	deadline := time.Now().Add(timeout)
	signaled := map[int]bool{pid: true}
	var mainExitedAt time.Time

	for time.Now().Before(deadline) {
		mainAlive := isProcessAlive(pid)
		if !mainAlive {
			if m.Ops != nil {
				return nil
			}
			rem, _ := m.RunningPIDs()
			if len(rem) == 0 {
				return nil
			}
			if mainExitedAt.IsZero() {
				mainExitedAt = time.Now()
			} else if time.Since(mainExitedAt) >= 500*time.Millisecond {
				for _, childPID := range rem {
					if !signaled[childPID] {
						_ = signalTerminate(childPID)
						signaled[childPID] = true
					}
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}

	if isProcessAlive(pid) {
		_ = signalKill(pid)
	}
	if m.Ops == nil {
		if rem, err := m.RunningPIDs(); err == nil {
			for _, childPID := range rem {
				_ = signalKill(childPID)
			}
		}
	}
	time.Sleep(150 * time.Millisecond)
	return nil
}

// TerminateHub stops running `agy --hub` background daemon processes so they
// reload updated credentials and user scope on the next IDE/CLI connection.
func (m *Manager) TerminateHub(timeout time.Duration) int {
	if m == nil || m.Ops != nil {
		return 0
	}
	pids := findAgyHubProcesses(os.Getpid())
	count := 0
	for _, pid := range pids {
		if err := m.Terminate(pid, timeout); err == nil {
			count++
		}
	}
	return count
}

func findAgyHubProcesses(selfPID int) []int {
	if runtime.GOOS == "windows" {
		return nil
	}
	out, err := exec.Command("ps", "-axo", "pid=,args=").Output()
	if err != nil {
		return nil
	}
	var pids []int
	for _, line := range strings.Split(string(out), "\n") {
		if pid, ok := matchAgyHubProcessLine(line, selfPID); ok {
			pids = append(pids, pid)
		}
	}
	return pids
}

func matchAgyHubProcessLine(line string, selfPID int) (int, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return 0, false
	}
	fields := strings.Fields(trimmed)
	if len(fields) < 3 {
		return 0, false
	}
	pid, err := strconv.Atoi(fields[0])
	if err != nil || pid <= 0 || pid == selfPID {
		return 0, false
	}
	hasHub := false
	for _, field := range fields[1:] {
		if field == "--hub" || strings.HasPrefix(field, "--hub=") {
			hasHub = true
			break
		}
	}
	if !hasHub {
		return 0, false
	}
	args := strings.TrimSpace(trimmed[len(fields[0]):])
	exePart := args
	if idx := strings.Index(exePart, " --"); idx >= 0 {
		exePart = strings.TrimSpace(exePart[:idx])
	}
	base := strings.ToLower(filepath.Base(exePart))
	if base == "agy" || base == "agy.exe" || strings.EqualFold(filepath.Base(fields[1]), "agy") {
		return pid, true
	}
	return 0, false
}

// Relaunch launches the Antigravity Desktop binary detached from the current process.
func (m *Manager) Relaunch() error {
	bin := m.BinPath
	if bin == "" {
		bin = DefaultBinaryPath()
	}
	if m.Ops != nil && m.Ops.StartProcess != nil {
		return m.Ops.StartProcess(bin)
	}
	if _, err := os.Stat(bin); err != nil {
		return fmt.Errorf("%w: %s", ErrBinaryNotFound, bin)
	}
	if runtime.GOOS == "darwin" {
		if bundle := macOSAppBundle(bin); bundle != "" {
			cmd := exec.Command("open", "-a", bundle)
			cmd.Stdin = nil
			cmd.Stdout = nil
			cmd.Stderr = nil
			return cmd.Run()
		}
	}
	cmd := exec.Command(bin)
	cmd.SysProcAttr = detachSysProcAttr()
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Start()
}

// macOSAppBundle extracts the enclosing .app bundle path when bin points to an
// executable inside <path>.app/Contents/MacOS/<binary>.
func macOSAppBundle(bin string) string {
	slash := filepath.ToSlash(filepath.Clean(bin))
	lower := strings.ToLower(slash)
	const marker = ".app/contents/macos/"
	idx := strings.Index(lower, marker)
	if idx <= 0 {
		return ""
	}
	return slash[:idx+len(".app")]
}

func findDefaultProcesses(binPath string) ([]int, error) {
	selfPID := os.Getpid()
	switch runtime.GOOS {
	case "darwin":
		out, err := exec.Command("ps", "-axo", "pid=,args=").Output()
		if err != nil {
			return nil, nil
		}
		return parseDarwinProcesses(string(out), binPath, selfPID), nil
	case "windows":
		images := []string{"Antigravity.exe", "Antigravity IDE.exe"}
		if binPath != "" {
			if base := filepath.Base(binPath); strings.HasSuffix(strings.ToLower(base), ".exe") {
				images = []string{base}
			}
		}
		var pids []int
		for _, image := range images {
			out, err := exec.Command("tasklist", "/FO", "CSV", "/NH", "/FI", "IMAGENAME eq "+image).Output()
			if err != nil {
				continue
			}
			pids = append(pids, parseWindowsTasklist(string(out), image, selfPID)...)
		}
		return pids, nil
	default:
		if pids, ok := findLinuxProcProcesses(selfPID); ok {
			return pids, nil
		}
		out, err := exec.Command("ps", "-axo", "pid=,args=").Output()
		if err != nil {
			return nil, nil
		}
		return parseUnixProcesses(string(out), binPath, selfPID), nil
	}
}

func findLinuxProcProcesses(selfPID int) ([]int, bool) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, false
	}
	var mainPIDs []int
	var childPIDs []int
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 || pid == selfPID {
			continue
		}
		commBytes, err := os.ReadFile(filepath.Join("/proc", e.Name(), "comm"))
		if err != nil {
			continue
		}
		comm := strings.TrimSpace(string(commBytes))
		cmdBytes, _ := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		switch {
		case strings.EqualFold(comm, "antigravity") || strings.EqualFold(comm, "antigravity ide"):
			if !bytes.Contains(cmdBytes, []byte("--type=")) {
				mainPIDs = append(mainPIDs, pid)
			} else {
				childPIDs = append(childPIDs, pid)
			}
		case strings.EqualFold(comm, "language_server"):
			cmdLower := strings.ToLower(strings.ReplaceAll(string(cmdBytes), "\x00", " "))
			if strings.Contains(cmdLower, "/antigravity/") && strings.Contains(cmdLower, "language_server") {
				childPIDs = append(childPIDs, pid)
			}
		}
	}
	return append(mainPIDs, childPIDs...), true
}

func parseDarwinProcesses(output, binPath string, selfPID int) []int {
	var mainPIDs []int
	var childPIDs []int
	lowerBin := strings.ToLower(strings.TrimSpace(binPath))
	bundlePrefix := ""
	if bundle := macOSAppBundle(binPath); bundle != "" {
		bundlePrefix = strings.ToLower(filepath.ToSlash(bundle)) + "/contents/"
	}

	for _, line := range strings.Split(output, "\n") {
		pid, args, ok := splitPSLine(line)
		if !ok || pid == selfPID {
			continue
		}
		lowerArgs := strings.ToLower(args)
		isHelperFlag := strings.Contains(lowerArgs, "--type=")

		if isDarwinMainProcess(lowerArgs, lowerBin, isHelperFlag) {
			mainPIDs = append(mainPIDs, pid)
			continue
		}
		if isDarwinChildProcess(lowerArgs, bundlePrefix) {
			childPIDs = append(childPIDs, pid)
		}
	}
	return append(mainPIDs, childPIDs...)
}

func darwinBundleFamily(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(lower, "/antigravity ide.app/") || strings.HasSuffix(lower, "/antigravity ide.app") || strings.HasPrefix(lower, "antigravity ide.app/"):
		return "antigravity-ide"
	case strings.Contains(lower, "/antigravity.app/") || strings.HasSuffix(lower, "/antigravity.app") || strings.HasPrefix(lower, "antigravity.app/"):
		return "antigravity"
	default:
		return ""
	}
}

func darwinBundleMatchesTarget(candidate, target string) bool {
	want := darwinBundleFamily(target)
	if want == "" {
		return true
	}
	return darwinBundleFamily(candidate) == want
}

func isDarwinMainProcess(lowerArgs, lowerBin string, isHelperFlag bool) bool {
	if isHelperFlag || strings.Contains(lowerArgs, "--hub") {
		return false
	}
	if lowerBin != "" && hasExecutablePrefix(lowerArgs, lowerBin) {
		return true
	}
	if !darwinBundleMatchesTarget(lowerArgs, lowerBin) {
		return false
	}
	for _, suffix := range []string{
		"/antigravity.app/contents/macos/antigravity",
		"/antigravity ide.app/contents/macos/electron",
		"/antigravity ide.app/contents/macos/antigravity ide",
	} {
		idx := strings.Index(lowerArgs, suffix)
		if idx < 0 {
			continue
		}
		// Ensure the matched path is the executable itself, not an argument to another command.
		if !isExecutablePathPrefix(lowerArgs[:idx]) {
			continue
		}
		end := idx + len(suffix)
		if end == len(lowerArgs) || lowerArgs[end] == ' ' || lowerArgs[end] == '\t' {
			return true
		}
	}
	return false
}

func isDarwinChildProcess(lowerArgs, bundlePrefix string) bool {
	if bundlePrefix != "" && strings.HasPrefix(lowerArgs, bundlePrefix) {
		return true
	}
	if !darwinBundleMatchesTarget(lowerArgs, bundlePrefix) {
		return false
	}
	for _, marker := range []string{
		"/antigravity.app/contents/frameworks/antigravity helper",
		"/antigravity ide.app/contents/frameworks/antigravity ide helper",
		"/antigravity.app/contents/resources/bin/language_server",
		"/antigravity ide.app/contents/resources/bin/language_server",
	} {
		idx := strings.Index(lowerArgs, marker)
		if idx >= 0 && isExecutablePathPrefix(lowerArgs[:idx]) {
			return true
		}
	}
	return false
}

// isExecutablePathPrefix reports whether prefix looks like the start of an
// absolute executable path (allowing spaces in directory names like
// "/Users/John Doe/Applications") rather than another command taking a path
// argument (like "grep /Applications/..." or "/usr/bin/vim -R /Applications/...").
func isExecutablePathPrefix(prefix string) bool {
	if prefix == "" {
		return true
	}
	if !strings.HasPrefix(prefix, "/") {
		return false
	}
	return !strings.Contains(prefix, " /") && !strings.Contains(prefix, "\t/") &&
		!strings.Contains(prefix, " -") && !strings.Contains(prefix, "\t-")
}

func parseUnixProcesses(output, binPath string, selfPID int) []int {
	var mainPIDs []int
	var childPIDs []int
	lowerBin := strings.ToLower(strings.TrimSpace(binPath))
	for _, line := range strings.Split(output, "\n") {
		pid, args, ok := splitPSLine(line)
		if !ok || pid == selfPID {
			continue
		}
		lowerArgs := strings.ToLower(args)
		if strings.Contains(lowerArgs, "--hub") {
			continue
		}
		execPath := firstToken(lowerArgs)
		base := filepath.Base(execPath)
		switch {
		case base == "antigravity" || (lowerBin != "" && hasExecutablePrefix(lowerArgs, lowerBin)):
			if strings.Contains(lowerArgs, "--type=") {
				childPIDs = append(childPIDs, pid)
			} else {
				mainPIDs = append(mainPIDs, pid)
			}
		case base == "language_server" && strings.Contains(execPath, "antigravity"):
			childPIDs = append(childPIDs, pid)
		}
	}
	return append(mainPIDs, childPIDs...)
}

func parseWindowsTasklist(output, image string, selfPID int) []int {
	reader := csv.NewReader(strings.NewReader(output))
	reader.FieldsPerRecord = -1
	var pids []int
	for {
		rec, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || len(rec) < 2 {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(rec[0]), image) {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(rec[1]))
		if err != nil || pid <= 0 || pid == selfPID {
			continue
		}
		pids = append(pids, pid)
	}
	return pids
}

func splitPSLine(line string) (int, string, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return 0, "", false
	}
	sep := strings.IndexAny(trimmed, " \t")
	if sep <= 0 {
		return 0, "", false
	}
	pid, err := strconv.Atoi(trimmed[:sep])
	if err != nil || pid <= 0 {
		return 0, "", false
	}
	args := strings.TrimSpace(trimmed[sep+1:])
	if args == "" {
		return 0, "", false
	}
	return pid, args, true
}

func hasExecutablePrefix(lowerArgs, lowerBin string) bool {
	if !strings.HasPrefix(lowerArgs, lowerBin) {
		return false
	}
	if len(lowerArgs) == len(lowerBin) {
		return true
	}
	next := lowerArgs[len(lowerBin)]
	return next == ' ' || next == '\t'
}

func firstToken(s string) string {
	if idx := strings.IndexAny(s, " \t"); idx >= 0 {
		return s[:idx]
	}
	return s
}

func parsePSOutput(output string, selfPID int, configuredBin string) (int, bool) {
	for _, line := range strings.Split(output, "\n") {
		if pid, ok := matchDesktopProcessLine(line, selfPID, configuredBin); ok {
			return pid, true
		}
	}
	return 0, false
}

func matchDesktopProcessLine(line string, selfPID int, configuredBin string) (int, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return 0, false
	}
	fields := strings.Fields(trimmed)
	if len(fields) < 2 {
		return 0, false
	}
	pid, err := strconv.Atoi(fields[0])
	if err != nil || pid <= 0 || pid == selfPID {
		return 0, false
	}
	args := strings.TrimSpace(trimmed[len(fields[0]):])
	if strings.Contains(args, "--type=") || strings.Contains(args, "--hub") {
		return 0, false
	}

	exePart := args
	if idx := strings.Index(exePart, " -"); idx >= 0 {
		exePart = strings.TrimSpace(exePart[:idx])
	}
	if configuredBin != "" && configuredBin != "/bin/echo" {
		if exePart == configuredBin || strings.HasPrefix(args, configuredBin+" ") {
			return pid, true
		}
		if !darwinBundleMatchesTarget(args, configuredBin) {
			return 0, false
		}
	}
	for _, macAppSuffix := range []string{
		"Antigravity IDE.app/Contents/MacOS/Electron",
		"Antigravity IDE.app/Contents/MacOS/Antigravity IDE",
		"Antigravity.app/Contents/MacOS/Antigravity",
	} {
		if strings.HasSuffix(exePart, macAppSuffix) || strings.Contains(exePart, macAppSuffix+" ") {
			return pid, true
		}
	}

	firstToken := fields[1]
	base := strings.ToLower(filepath.Base(firstToken))
	if base == "antigravity" || base == "antigravity.exe" {
		return pid, true
	}
	return 0, false
}

func swapDirAtomic(stageDir, destDir string) error {
	if _, err := os.Stat(destDir); errors.Is(err, os.ErrNotExist) {
		if err := os.Rename(stageDir, destDir); err != nil {
			return err
		}
		return os.Chmod(destDir, 0o700)
	} else if err != nil {
		return err
	}

	backupDir := fmt.Sprintf("%s.old-%d", destDir, time.Now().UnixNano())
	if err := os.Rename(destDir, backupDir); err != nil {
		return err
	}
	if err := os.Rename(stageDir, destDir); err != nil {
		_ = os.Rename(backupDir, destDir)
		return err
	}
	_ = os.RemoveAll(backupDir)
	return os.Chmod(destDir, 0o700)
}

func copyDirTransform(src, dest string, transform func([]byte) ([]byte, error)) error {
	if err := os.MkdirAll(dest, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dest, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		destPath := filepath.Join(dest, entry.Name())
		if entry.IsDir() {
			if err := copyDirTransform(srcPath, destPath, transform); err != nil {
				return err
			}
		} else {
			data, err := os.ReadFile(srcPath)
			if err != nil {
				return err
			}
			if transform != nil {
				data, err = transform(data)
				if err != nil {
					return err
				}
			}
			if err := writeFileAtomic(destPath, data, 0o600); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	return backup.WriteFileAtomic(path, data, mode)
}
