package fs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

// UnknownHostKeyError is returned when an SSH host is not yet in known_hosts.
type UnknownHostKeyError struct {
	Profile     SFTPProfile
	Password    string
	Host        string
	Fingerprint string
	KeyLine     string
}

func (e *UnknownHostKeyError) Error() string {
	return fmt.Sprintf("clé d'hôte inconnue pour %s (%s)", e.Host, e.Fingerprint)
}

func knownHostsFilePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		return "", err
	}
	kh := filepath.Join(sshDir, "known_hosts")
	if _, err := os.Stat(kh); os.IsNotExist(err) {
		if err := os.WriteFile(kh, nil, 0o600); err != nil {
			return "", err
		}
	}
	return kh, nil
}

// TrustHostKey appends a verified host key line to ~/.ssh/known_hosts.
func TrustHostKey(keyLine string) error {
	kh, err := knownHostsFilePath()
	if err != nil {
		return err
	}
	f, err := os.OpenFile(kh, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintln(f, keyLine)
	return err
}

// SFTPProfile describes a saved SSH/SFTP connection.
type SFTPProfile struct {
	Name        string `json:"name"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	User        string `json:"user"`
	KeyPath     string `json:"key_path"`
	AskPassword bool   `json:"ask_password,omitempty"`
	StartDir    string `json:"start_dir"`
}

func sftpConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "fileterm", "sftp.json"), nil
}

// LoadSFTPProfiles loads saved SFTP profiles from disk.
func LoadSFTPProfiles() []SFTPProfile {
	p, err := sftpConfigPath()
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var profs []SFTPProfile
	if err := json.Unmarshal(data, &profs); err != nil {
		return nil
	}
	return profs
}

// SaveSFTPProfiles persists SFTP profiles to disk.
func SaveSFTPProfiles(profs []SFTPProfile) error {
	p, err := sftpConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(profs, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o600)
}

// IsSFTPPath returns true if p is a virtual sftp:// path.
func IsSFTPPath(p string) bool {
	return strings.HasPrefix(p, "sftp://")
}

// ParseSFTPPath parses "sftp://<profile>/remote/path" into (profile, "/remote/path", true).
func ParseSFTPPath(p string) (string, string, bool) {
	if !IsSFTPPath(p) {
		return "", "", false
	}
	rest := strings.TrimPrefix(p, "sftp://")
	idx := strings.IndexByte(rest, '/')
	if idx == -1 {
		return rest, "/", true
	}
	prof := rest[:idx]
	rPath := rest[idx:]
	if rPath == "" {
		rPath = "/"
	}
	return prof, path.Clean(rPath), true
}

// FormatSFTPPath builds "sftp://<profile><remotePath>".
func FormatSFTPPath(profile, remotePath string) string {
	clean := path.Clean("/" + strings.TrimPrefix(remotePath, "/"))
	return "sftp://" + profile + clean
}

type sftpConn struct {
	sshClient  *ssh.Client
	sftpClient *sftp.Client
	profile    SFTPProfile
}

// SFTPManager maintains active SFTP connections, tunnels, and a directory listing cache.
type SFTPManager struct {
	mu        sync.Mutex
	conns     map[string]*sftpConn
	dirCache  map[string][]Entry
	tunnels   map[string]*tunnelEntry
	tunnelSeq int
}

// NewSFTPManager creates a new SFTPManager.
func NewSFTPManager() *SFTPManager {
	return &SFTPManager{
		conns:    make(map[string]*sftpConn),
		dirCache: make(map[string][]Entry),
		tunnels:  make(map[string]*tunnelEntry),
	}
}

// HasSSHAgentSigners returns true if a local SSH agent is reachable and holds at least one key.
func HasSSHAgentSigners() bool {
	type res struct{ ok bool }
	ch := make(chan res, 1)
	go func() {
		conn, err := dialSSHAgent()
		if err != nil {
			ch <- res{false}
			return
		}
		defer conn.Close()
		ag := agent.NewClient(conn)
		signers, err := ag.Signers()
		ch <- res{err == nil && len(signers) > 0}
	}()
	select {
	case r := <-ch:
		return r.ok
	case <-time.After(400 * time.Millisecond):
		return false
	}
}

// Connect establishes (or reuses) an SFTP session for profile.
func (m *SFTPManager) Connect(prof SFTPProfile, password string) error {
	m.mu.Lock()
	if _, ok := m.conns[prof.Name]; ok {
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()

	port := prof.Port
	if port <= 0 {
		port = 22
	}

	var auths []ssh.AuthMethod
	var keyErr error

	// 1. Explicit SSH private key from profile takes priority
	if prof.KeyPath != "" {
		keyPath := prof.KeyPath
		if strings.HasPrefix(keyPath, "~/") || strings.HasPrefix(keyPath, `~\`) {
			if home, err := os.UserHomeDir(); err == nil {
				keyPath = filepath.Join(home, keyPath[2:])
			}
		}
		keyBytes, err := os.ReadFile(keyPath)
		if err != nil {
			keyErr = fmt.Errorf("lecture clé SSH %s: %w", keyPath, err)
		} else {
			signer, err := ssh.ParsePrivateKey(keyBytes)
			if err != nil && password != "" {
				signer, err = ssh.ParsePrivateKeyWithPassphrase(keyBytes, []byte(password))
			}
			if err != nil {
				keyErr = fmt.Errorf("clé SSH invalide: %w", err)
			} else {
				auths = append(auths, ssh.PublicKeys(signer))
			}
		}
	}

	// 2. Password auth if provided
	if password != "" {
		auths = append(auths, ssh.Password(password))
	}

	// 3. Local SSH agent as fallback (with short timeout so a blocked pipe never hangs)
	var agentConn io.ReadWriteCloser
	type agentRes struct {
		conn    io.ReadWriteCloser
		signers []ssh.Signer
	}
	agCh := make(chan agentRes, 1)
	go func() {
		conn, err := dialSSHAgent()
		if err != nil {
			agCh <- agentRes{}
			return
		}
		ag := agent.NewClient(conn)
		signers, err := ag.Signers()
		if err != nil || len(signers) == 0 {
			conn.Close()
			agCh <- agentRes{}
			return
		}
		agCh <- agentRes{conn: conn, signers: signers}
	}()
	select {
	case ar := <-agCh:
		if ar.conn != nil {
			agentConn = ar.conn
			auths = append(auths, ssh.PublicKeys(ar.signers...))
		}
	case <-time.After(500 * time.Millisecond):
	}
	if agentConn != nil {
		defer agentConn.Close()
	}

	if len(auths) == 0 {
		if keyErr != nil {
			return keyErr
		}
		return fmt.Errorf("aucune méthode d'authentification (clé SSH, agent SSH ou mot de passe requis)")
	}

	khPath, khErr := knownHostsFilePath()
	var hostKeyCb ssh.HostKeyCallback
	if khErr == nil {
		if cb, cbErr := knownhosts.New(khPath); cbErr == nil {
			hostKeyCb = func(hostname string, remote net.Addr, key ssh.PublicKey) error {
				err := cb(hostname, remote, key)
				if err == nil {
					return nil
				}
				var keyErr *knownhosts.KeyError
				if errors.As(err, &keyErr) {
					if len(keyErr.Want) == 0 {
						return &UnknownHostKeyError{
							Profile:     prof,
							Password:    password,
							Host:        hostname,
							Fingerprint: ssh.FingerprintSHA256(key),
							KeyLine:     knownhosts.Line([]string{knownhosts.Normalize(hostname)}, key),
						}
					}
					return fmt.Errorf("ALERTE SÉCURITÉ: clé d'hôte modifiée pour %s (MITM potentiel)", hostname)
				}
				return err
			}
		}
	}
	if hostKeyCb == nil {
		hostKeyCb = ssh.InsecureIgnoreHostKey()
	}

	cfg := &ssh.ClientConfig{
		User:            prof.User,
		Auth:            auths,
		HostKeyCallback: hostKeyCb,
		Timeout:         8 * time.Second,
	}
	addr := net.JoinHostPort(prof.Host, fmt.Sprintf("%d", port))
	sshCli, err := ssh.Dial("tcp", addr, cfg)
	if err != nil {
		return fmt.Errorf("connexion SSH %s: %w", addr, err)
	}
	sftpCli, err := sftp.NewClient(
		sshCli,
		sftp.MaxPacket(32768),
		sftp.UseConcurrentReads(true),
		sftp.UseConcurrentWrites(true),
	)
	if err != nil {
		sshCli.Close()
		return fmt.Errorf("session SFTP: %w", err)
	}

	m.mu.Lock()
	m.conns[prof.Name] = &sftpConn{
		sshClient:  sshCli,
		sftpClient: sftpCli,
		profile:    prof,
	}
	m.mu.Unlock()
	return nil
}

// IsConnected returns true if the SFTP profile currently has an active session.
func (m *SFTPManager) IsConnected(profile string) bool {
	m.mu.Lock()
	_, ok := m.conns[profile]
	m.mu.Unlock()
	return ok
}

// Disconnect closes an active SFTP session and clears its cache.
func (m *SFTPManager) Disconnect(profile string) {
	m.mu.Lock()
	c, ok := m.conns[profile]
	if ok {
		delete(m.conns, profile)
	}
	prefix := profile + ":"
	for k := range m.dirCache {
		if strings.HasPrefix(k, prefix) {
			delete(m.dirCache, k)
		}
	}
	m.mu.Unlock()
	m.StopProfileTunnels(profile)
	if ok {
		c.sftpClient.Close()
		c.sshClient.Close()
	}
}

// InvalidateDir removes a cached SFTP directory listing.
func (m *SFTPManager) InvalidateDir(profile, remoteDir string) {
	m.mu.Lock()
	delete(m.dirCache, profile+":"+path.Clean(remoteDir))
	m.mu.Unlock()
}

// HasCachedDir returns true if the directory listing is already cached.
func (m *SFTPManager) HasCachedDir(profile, remoteDir string) bool {
	m.mu.Lock()
	_, ok := m.dirCache[profile+":"+path.Clean(remoteDir)]
	m.mu.Unlock()
	return ok
}

// ReadTextFile reads a remote text file for editing in CodeEditor.
func (m *SFTPManager) ReadTextFile(profile, remotePath string, maxBytes int64) (string, bool, error) {
	raw, hadCRLF, _, err := m.ReadTextFileWithEncoding(profile, remotePath, maxBytes)
	return raw, hadCRLF, err
}

// ReadTextFileWithEncoding reads a remote text file and detects its encoding and EOL style.
func (m *SFTPManager) ReadTextFileWithEncoding(profile, remotePath string, maxBytes int64) (string, bool, TextEncoding, error) {
	cli, err := m.client(profile)
	if err != nil {
		return "", false, EncUTF8, err
	}
	info, err := cli.Stat(remotePath)
	if err != nil {
		return "", false, EncUTF8, err
	}
	if info.IsDir() {
		return "", false, EncUTF8, fmt.Errorf("impossible d'éditer un dossier")
	}
	if maxBytes > 0 && info.Size() > maxBytes {
		return "", false, EncUTF8, fmt.Errorf("fichier trop volumineux (%s > %s)", FormatSize(info.Size()), FormatSize(maxBytes))
	}
	f, err := cli.Open(remotePath)
	if err != nil {
		return "", false, EncUTF8, err
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return "", false, EncUTF8, err
	}
	return DecodeTextBytes(data)
}

// WriteTextFile writes edited text back to a remote SFTP file.
func (m *SFTPManager) WriteTextFile(profile, remotePath, content string, useCRLF bool) error {
	return m.WriteTextFileWithEncoding(profile, remotePath, content, useCRLF, EncUTF8)
}

// WriteTextFileWithEncoding writes edited text back to a remote SFTP file using enc.
func (m *SFTPManager) WriteTextFileWithEncoding(profile, remotePath, content string, useCRLF bool, enc TextEncoding) error {
	cli, err := m.client(profile)
	if err != nil {
		return err
	}
	out := EncodeTextBytes(content, useCRLF, enc)
	f, err := cli.OpenFile(remotePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(out); err != nil {
		return err
	}
	m.InvalidateDir(profile, path.Dir(remotePath))
	return nil
}

// InvalidateAll clears all cached SFTP listings.
func (m *SFTPManager) InvalidateAll() {
	m.mu.Lock()
	m.dirCache = make(map[string][]Entry)
	m.mu.Unlock()
}

// StatIsDir checks on the server whether a symlink/path points to a directory.
func (m *SFTPManager) StatIsDir(profile, remotePath string) (bool, error) {
	cli, err := m.client(profile)
	if err != nil {
		return false, err
	}
	st, err := cli.Stat(remotePath)
	if err != nil {
		return false, err
	}
	return st.IsDir(), nil
}

func (m *SFTPManager) client(profile string) (*sftp.Client, error) {
	m.mu.Lock()
	c, ok := m.conns[profile]
	m.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("session SFTP « %s » non connectée", profile)
	}
	return c.sftpClient, nil
}

// ReadDir lists a remote SFTP directory (using cache when available, without N+1 symlink Stats).
func (m *SFTPManager) ReadDir(profile, remoteDir string, showHidden bool, sortBy SortField, sortAsc bool) ([]Entry, error) {
	cacheKey := profile + ":" + path.Clean(remoteDir)
	m.mu.Lock()
	cached, hasCached := m.dirCache[cacheKey]
	m.mu.Unlock()

	var raw []Entry
	if hasCached {
		raw = make([]Entry, len(cached))
		copy(raw, cached)
	} else {
		cli, err := m.client(profile)
		if err != nil {
			return nil, err
		}
		infos, err := cli.ReadDir(remoteDir)
		if err != nil {
			return nil, err
		}
		raw = make([]Entry, 0, len(infos))
		for _, info := range infos {
			name := info.Name()
			hidden := strings.HasPrefix(name, ".")
			isDir := info.IsDir()
			isSymlink := info.Mode()&os.ModeSymlink != 0
			rFull := path.Join(remoteDir, name)
			ext := ""
			if !isDir {
				ext = strings.ToLower(path.Ext(name))
			}
			raw = append(raw, Entry{
				Name:      name,
				Path:      FormatSFTPPath(profile, rFull),
				IsDir:     isDir,
				IsSymlink: isSymlink,
				IsHidden:  hidden,
				Size:      info.Size(),
				ModTime:   info.ModTime(),
				Mode:      info.Mode(),
				Ext:       ext,
			})
		}
		m.mu.Lock()
		m.dirCache[cacheKey] = raw
		m.mu.Unlock()
	}

	entries := make([]Entry, 0, len(raw))
	for _, e := range raw {
		if !showHidden && e.IsHidden {
			continue
		}
		entries = append(entries, e)
	}

	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		var less bool
		switch sortBy {
		case SortBySize:
			less = entries[i].Size < entries[j].Size
		case SortByModTime:
			less = entries[i].ModTime.Before(entries[j].ModTime)
		case SortByExt:
			less = entries[i].Ext < entries[j].Ext
		default:
			less = strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
		}
		if !sortAsc {
			return !less
		}
		return less
	})
	return entries, nil
}

// Download copies a remote file/directory to a local directory.
func (m *SFTPManager) Download(profile, remotePath, localDestDir string) error {
	cli, err := m.client(profile)
	if err != nil {
		return err
	}
	info, err := cli.Stat(remotePath)
	if err != nil {
		return err
	}
	target := UniqueDestPath(localDestDir, path.Base(remotePath))
	if info.IsDir() {
		if err := os.MkdirAll(target, 0o755); err != nil {
			return err
		}
		items, err := cli.ReadDir(remotePath)
		if err != nil {
			return err
		}
		for _, it := range items {
			if err := m.Download(profile, path.Join(remotePath, it.Name()), target); err != nil {
				return err
			}
		}
		return nil
	}
	in, err := cli.Open(remotePath)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(target)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

// Upload copies a local file/directory to a remote SFTP directory.
func (m *SFTPManager) Upload(localPath, profile, remoteDestDir string) error {
	defer m.InvalidateDir(profile, remoteDestDir)
	cli, err := m.client(profile)
	if err != nil {
		return err
	}
	info, err := os.Stat(localPath)
	if err != nil {
		return err
	}
	remoteTarget := path.Join(remoteDestDir, filepath.Base(localPath))
	if info.IsDir() {
		_ = cli.MkdirAll(remoteTarget)
		des, err := os.ReadDir(localPath)
		if err != nil {
			return err
		}
		for _, de := range des {
			if err := m.Upload(filepath.Join(localPath, de.Name()), profile, remoteTarget); err != nil {
				return err
			}
		}
		return nil
	}
	in, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := cli.Create(remoteTarget)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

// Mkdir creates a remote directory.
func (m *SFTPManager) Mkdir(profile, remoteParent, name string) error {
	defer m.InvalidateDir(profile, remoteParent)
	cli, err := m.client(profile)
	if err != nil {
		return err
	}
	return cli.Mkdir(path.Join(remoteParent, name))
}

// CreateFile creates an empty remote file.
func (m *SFTPManager) CreateFile(profile, remoteParent, name string) error {
	defer m.InvalidateDir(profile, remoteParent)
	cli, err := m.client(profile)
	if err != nil {
		return err
	}
	f, err := cli.OpenFile(path.Join(remoteParent, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY)
	if err != nil {
		return err
	}
	return f.Close()
}

// Rename renames a remote file or directory.
func (m *SFTPManager) Rename(profile, oldRemotePath, newName string) error {
	defer m.InvalidateDir(profile, path.Dir(oldRemotePath))
	cli, err := m.client(profile)
	if err != nil {
		return err
	}
	return cli.Rename(oldRemotePath, path.Join(path.Dir(oldRemotePath), newName))
}

// Delete removes a remote file or directory recursively.
func (m *SFTPManager) Delete(profile, remotePath string) error {
	defer m.InvalidateDir(profile, path.Dir(remotePath))
	cli, err := m.client(profile)
	if err != nil {
		return err
	}
	info, err := cli.Stat(remotePath)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return cli.Remove(remotePath)
	}
	items, err := cli.ReadDir(remotePath)
	if err != nil {
		return err
	}
	for _, it := range items {
		if err := m.Delete(profile, path.Join(remotePath, it.Name())); err != nil {
			return err
		}
	}
	return cli.RemoveDirectory(remotePath)
}

// ReadPreview reads up to maxBytes of a remote file for preview.
func (m *SFTPManager) ReadPreview(profile, remotePath string, maxBytes int) ([]string, bool, error) {
	cli, err := m.client(profile)
	if err != nil {
		return nil, false, err
	}
	f, err := cli.Open(remotePath)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	buf := make([]byte, maxBytes)
	n, err := f.Read(buf)
	if err != nil && err != io.EOF {
		return nil, false, err
	}
	data := buf[:n]
	if bytes.IndexByte(data, 0) != -1 || !utf8.Valid(data) {
		return nil, true, nil
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	return strings.Split(text, "\n"), false, nil
}

// GetProperties collects metadata for a remote SFTP file or directory.
func (m *SFTPManager) GetProperties(profile, remotePath string) (*ItemProperties, error) {
	cli, err := m.client(profile)
	if err != nil {
		return nil, err
	}
	clean := path.Clean("/" + strings.TrimPrefix(remotePath, "/"))
	linfo, err := cli.Lstat(clean)
	if err != nil {
		return nil, err
	}
	props := &ItemProperties{
		Name:      linfo.Name(),
		Path:      FormatSFTPPath(profile, clean),
		ParentDir: FormatSFTPPath(profile, path.Dir(clean)),
		IsDir:     linfo.IsDir(),
		IsSymlink: linfo.Mode()&os.ModeSymlink != 0,
		Size:      linfo.Size(),
		ModTime:   linfo.ModTime(),
		Mode:      linfo.Mode(),
	}
	if props.IsSymlink {
		if tgt, err := cli.ReadLink(clean); err == nil {
			props.SymlinkTarget = tgt
		}
		if sinfo, err := cli.Stat(clean); err == nil && sinfo.IsDir() {
			props.IsDir = true
		}
	}
	if props.IsDir {
		props.TypeLabel = "Dossier distant (SFTP)"
	} else {
		ext := strings.ToUpper(strings.TrimPrefix(path.Ext(clean), "."))
		if ext != "" {
			props.TypeLabel = fmt.Sprintf("Fichier %s (SFTP)", ext)
		} else {
			props.TypeLabel = "Fichier distant (SFTP)"
		}
	}
	var attrs []string
	if strings.HasPrefix(linfo.Name(), ".") {
		attrs = append(attrs, "Caché")
	}
	if props.IsSymlink {
		attrs = append(attrs, "Lien symbolique")
	}
	if len(attrs) == 0 {
		props.Attributes = "Standard"
	} else {
		props.Attributes = strings.Join(attrs, ", ")
	}
	return props, nil
}

// Chmod updates POSIX permissions on a remote SFTP file or directory.
func (m *SFTPManager) Chmod(profile, remotePath string, mode os.FileMode) error {
	clean := path.Clean("/" + strings.TrimPrefix(remotePath, "/"))
	defer m.InvalidateDir(profile, path.Dir(clean))
	cli, err := m.client(profile)
	if err != nil {
		return err
	}
	return cli.Chmod(clean, mode)
}

// RunCommand executes a shell command on an active SSH connection.
func (m *SFTPManager) RunCommand(profile, remoteDir, cmdStr string) (string, error) {
	m.mu.Lock()
	sc, ok := m.conns[profile]
	m.mu.Unlock()
	if !ok || sc == nil || sc.sshClient == nil {
		return "", fmt.Errorf("profil SFTP %q non connecté", profile)
	}
	sess, err := sc.sshClient.NewSession()
	if err != nil {
		return "", err
	}
	defer sess.Close()
	fullCmd := cmdStr
	if remoteDir != "" {
		escDir := strings.ReplaceAll(remoteDir, "'", "'\"'\"'")
		fullCmd = fmt.Sprintf("cd '%s' && %s", escDir, cmdStr)
	}
	out, err := sess.CombinedOutput(fullCmd)
	return string(out), err
}

// StatRemote returns the size and modification time of a remote SFTP file.
func (m *SFTPManager) StatRemote(profile, remotePath string) (int64, time.Time, error) {
	m.mu.Lock()
	sc, ok := m.conns[profile]
	m.mu.Unlock()
	if !ok || sc == nil || sc.sftpClient == nil {
		return 0, time.Time{}, fmt.Errorf("profil SFTP %q non connecté", profile)
	}
	info, err := sc.sftpClient.Stat(remotePath)
	if err != nil {
		return 0, time.Time{}, err
	}
	return info.Size(), info.ModTime(), nil
}
