package services

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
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
	if os.WriteFile(path, img.Bytes, 0600) != nil || os.WriteFile(path+".json", raw, 0600) != nil {
		return
	}
	entries, err := os.ReadDir(s.diskDir)
	if err != nil {
		return
	}
	var total int64
	var images []os.FileInfo
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		total += info.Size()
		if _, err := hex.DecodeString(info.Name()); len(info.Name()) == 64 && err == nil {
			images = append(images, info)
		}
	}
	if total <= diskLimit {
		return
	}
	sort.Slice(images, func(i, j int) bool { return images[i].ModTime().Before(images[j].ModTime()) })
	for _, info := range images {
		file := filepath.Join(s.diskDir, info.Name())
		if os.Remove(file) == nil {
			total -= info.Size()
		}
		if meta, err := os.Stat(file + ".json"); err == nil && os.Remove(file+".json") == nil {
			total -= meta.Size()
		}
		if total <= diskLimit {
			break
		}
	}
}
