package replayfile

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// scanVersion invalidates cached scans when the scan format changes.
const scanVersion = 1

// Loader reads replay headers and keeps in-game scans cached on disk by file hash.
type Loader struct {
	CacheDir string
	DemosDir string
}

// NewLoader returns a Loader for the given cache and demos folders.
func NewLoader(cacheDir, demosDir string) *Loader {
	return &Loader{CacheDir: cacheDir, DemosDir: demosDir}
}

// ReplayFile is a replay on disk.
type ReplayFile struct {
	Path     string    `json:"path"`
	Name     string    `json:"name"`
	Modified time.Time `json:"modified"`
	SizeKB   int64     `json:"size_kb"`
}

// List returns the replays in the demos folder, newest first.
func (l *Loader) List() ([]ReplayFile, error) {
	entries, err := os.ReadDir(l.DemosDir)
	if err != nil {
		return nil, err
	}
	var out []ReplayFile
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".replay") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, ReplayFile{
			Path:     filepath.Join(l.DemosDir, e.Name()),
			Name:     strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())),
			Modified: info.ModTime(),
			SizeKB:   info.Size() / 1024,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Modified.After(out[j].Modified) })
	return out, nil
}

// Resolve turns a replay reference (full path or file name) into a path.
func (l *Loader) Resolve(ref string) (string, error) {
	if st, err := os.Stat(ref); err == nil && !st.IsDir() {
		return ref, nil
	}
	name := strings.TrimSuffix(ref, filepath.Ext(ref))
	p := filepath.Join(l.DemosDir, name+".replay")
	if _, err := os.Stat(p); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("replay %q not found (looked for %s)", ref, p)
}

// Load reads a replay's header and merges its cached in-game scan, if any.
func (l *Loader) Load(ref string) (*Index, error) {
	path, err := l.Resolve(ref)
	if err != nil {
		return nil, err
	}
	hash, err := hashFile(path)
	if err != nil {
		return nil, err
	}
	h, err := ReadHeader(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	idx := FromHeader(h)
	idx.Path, idx.Hash = path, hash
	if scan, err := l.readScan(hash); err == nil {
		if err := idx.ApplyScan(scan); err != nil {
			return nil, err
		}
	}
	return idx, nil
}

// SaveScan stores an in-game scan for the replay with the given hash.
func (l *Loader) SaveScan(hash string, s *Scan) error {
	if err := os.MkdirAll(l.CacheDir, 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(scanEntry{Version: scanVersion, Scan: s})
	if err != nil {
		return err
	}
	return os.WriteFile(l.scanPath(hash), data, 0o644)
}

type scanEntry struct {
	Version int   `json:"version"`
	Scan    *Scan `json:"scan"`
}

func (l *Loader) scanPath(hash string) string {
	return filepath.Join(l.CacheDir, hash+".scan.json")
}

func (l *Loader) readScan(hash string) (*Scan, error) {
	data, err := os.ReadFile(l.scanPath(hash))
	if err != nil {
		return nil, err
	}
	var e scanEntry
	if err := json.Unmarshal(data, &e); err != nil {
		return nil, err
	}
	if e.Version != scanVersion || e.Scan == nil {
		return nil, fmt.Errorf("stale scan")
	}
	return e.Scan, nil
}

// HashFile returns the short content hash used as the cache key.
func HashFile(path string) (string, error) { return hashFile(path) }

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil))[:24], nil
}
