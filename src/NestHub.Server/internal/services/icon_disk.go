package services

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const diskLimit = 128 << 20

type iconMeta struct {
	ContentType string
	ExpiresAt   time.Time
	Digest      [32]byte
}

func (s *SiteIconService) diskPath(key string) string {
	return filepath.Join(s.diskDir, fmt.Sprintf("%x", sha256.Sum256([]byte(key))))
}

// Ignore incomplete pairs after an interrupted write.
func (s *SiteIconService) readDisk(key string) (*IconImage, time.Duration) {
	if s.diskDir == "" {
		return nil, 0
	}
	s.diskMu.Lock()
	defer s.diskMu.Unlock()
	path := s.diskPath(key)
	raw, err := os.ReadFile(path + ".json")
	var m iconMeta
	if err != nil || json.Unmarshal(raw, &m) != nil {
		return nil, 0
	}
	if _, ok := allowedIconImageTypes[m.ContentType]; !ok {
		return nil, 0
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 || len(data) > maxIconImageBytes || sha256.Sum256(data) != m.Digest {
		return nil, 0
	}
	return &IconImage{Bytes: data, ContentType: m.ContentType}, time.Until(m.ExpiresAt)
}

// Bound the cache by total file bytes, evicting the oldest images first.
func (s *SiteIconService) writeDisk(key string, img *IconImage) {
	if s.diskDir == "" {
		return
	}
	s.diskMu.Lock()
	defer s.diskMu.Unlock()
	if os.MkdirAll(s.diskDir, 0755) != nil {
		return
	}
	path := s.diskPath(key)
	raw, _ := json.Marshal(iconMeta{img.ContentType, time.Now().Add(iconPositiveTTL), sha256.Sum256(img.Bytes)})

	if os.WriteFile(path, img.Bytes, 0600) == nil {
		_ = os.WriteFile(path+".json", raw, 0600)
	}
	s.trackDisk(path)
	s.evictDisk()
}

type diskEntry struct {
	path     string
	size     int64
	modified time.Time
}

// Stats reports image entries and combined bytes including metadata.
func (s *SiteIconService) Stats() (files int, bytes int64) {
	s.diskMu.Lock()
	defer s.diskMu.Unlock()
	return len(s.diskFiles), s.totalBytes
}
func (s *SiteIconService) scanDisk() {
	s.diskFiles = map[string]diskEntry{}
	if s.diskDir == "" {
		return
	}
	entries, _ := os.ReadDir(s.diskDir)
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.Name(), ".json")
		if len(name) != 64 {
			continue
		}
		if _, err := hex.DecodeString(name); err != nil {
			continue
		}
		path := filepath.Join(s.diskDir, name)
		if _, ok := s.diskFiles[path]; !ok {
			s.trackDisk(path)
		}
	}
	s.evictDisk()
}

// Reconcile only the changed pair, including partial writes and failed removals.
func (s *SiteIconService) trackDisk(path string) {
	s.totalBytes -= s.diskFiles[path].size
	delete(s.diskFiles, path)
	entry := diskEntry{path: path}
	for _, file := range []string{path, path + ".json"} {
		if info, e := os.Lstat(file); e == nil && info.Mode().IsRegular() {
			entry.size += info.Size()
			if entry.modified.IsZero() {
				entry.modified = info.ModTime()
			}
		}
	}
	if !entry.modified.IsZero() {
		s.diskFiles[path] = entry
		s.totalBytes += entry.size
	}
}
func (s *SiteIconService) evictDisk() {
	if s.totalBytes <= diskLimit {
		return
	}
	entries := make([]diskEntry, 0, len(s.diskFiles))
	for _, v := range s.diskFiles {
		entries = append(entries, v)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].modified.Before(entries[j].modified) })
	for _, v := range entries {
		for _, file := range []string{v.path, v.path + ".json"} {
			if fi, e := os.Lstat(file); e == nil && fi.Mode().IsRegular() {
				_ = os.Remove(file)
			}
		}
		s.trackDisk(v.path)
		if s.totalBytes <= 96<<20 {
			break
		}
	}
}
