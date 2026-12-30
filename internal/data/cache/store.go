// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package cache

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Config configures a two-tier Store.
type Config struct {
	// MaxMemoryEntries bounds the in-memory LRU cache. If <= 0, the
	// in-memory tier is disabled and only disk caching (if DiskDir is set)
	// is used.
	MaxMemoryEntries int

	// DiskDir is the root directory for the content-addressed disk cache.
	// If empty, only the in-memory LRU tier is used.
	DiskDir string

	// DefaultTTL is used by Put when ttl <= 0. A zero DefaultTTL means
	// entries do not expire unless an explicit positive ttl is passed to Put.
	DefaultTTL time.Duration

	// Now returns the current time. Defaults to time.Now if nil.
	Now func() time.Time
}

// DefaultConfig returns a Config with a 256-entry in-memory LRU cache and no
// disk directory configured.
func DefaultConfig() Config {
	return Config{
		MaxMemoryEntries: 256,
		Now:              time.Now,
	}
}

type memEntry struct {
	keyHash string
	meta    Metadata
	payload []byte
}

// Store is a concurrency-safe two-tier cache combining a bounded in-memory
// LRU cache with an optional content-addressed disk cache.
type Store struct {
	cfg Config
	now func() time.Time

	memMu   sync.Mutex
	lru     *list.List
	entries map[string]*list.Element

	diskMu sync.RWMutex
}

// NewStore constructs a Store from cfg and ensures disk subdirectories exist
// when cfg.DiskDir is non-empty.
func NewStore(cfg Config) (*Store, error) {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	if cfg.DiskDir != "" {
		for _, sub := range []string{"blobs", "meta"} {
			if err := os.MkdirAll(filepath.Join(cfg.DiskDir, sub), 0o755); err != nil {
				return nil, fmt.Errorf("create cache dir: %w", err)
			}
		}
	}
	return &Store{
		cfg:     cfg,
		now:     nowFn,
		lru:     list.New(),
		entries: make(map[string]*list.Element),
	}, nil
}

// Get retrieves the cached payload and metadata for key. It returns (nil,
// Metadata{}, false, nil) on a cache miss, expiry, or corrupt/hash-mismatched
// entry.
func (s *Store) Get(key Key) ([]byte, Metadata, bool, error) {
	canonical := key.Canonical()
	keyHash := hashString(canonical)
	now := s.now().UTC()

	// 1. Check in-memory LRU tier.
	if s.cfg.MaxMemoryEntries > 0 {
		if payload, meta, ok := s.getMemory(keyHash, canonical, now); ok {
			return payload, meta, true, nil
		}
	}

	// 2. Check content-addressed disk tier.
	if s.cfg.DiskDir == "" {
		return nil, Metadata{}, false, nil
	}
	payload, meta, ok := s.getDisk(keyHash, canonical, now)
	if !ok {
		return nil, Metadata{}, false, nil
	}

	// Promote disk hit into memory LRU.
	if s.cfg.MaxMemoryEntries > 0 {
		s.putMemory(keyHash, meta, payload)
	}
	return copyBytes(payload), meta, true, nil
}

// Put stores payload under key with the given ttl (falling back to
// cfg.DefaultTTL if ttl <= 0). Disk writes are atomic via temp file + rename.
func (s *Store) Put(key Key, payload []byte, ttl time.Duration) (Metadata, error) {
	canonical := key.Canonical()
	keyHash := hashString(canonical)
	now := s.now().UTC()

	effectiveTTL := ttl
	if effectiveTTL <= 0 {
		effectiveTTL = s.cfg.DefaultTTL
	}
	var expiresAt time.Time
	if effectiveTTL > 0 {
		expiresAt = now.Add(effectiveTTL)
	}

	contentHash := hashBytes(payload)
	meta := Metadata{
		Key:           canonical,
		KeyHash:       keyHash,
		FetchedAt:     now,
		ExpiresAt:     expiresAt,
		ContentSHA256: contentHash,
		Size:          int64(len(payload)),
	}

	stored := copyBytes(payload)

	if s.cfg.DiskDir != "" {
		if err := s.putDisk(keyHash, meta, stored); err != nil {
			return Metadata{}, err
		}
	}

	if s.cfg.MaxMemoryEntries > 0 {
		s.putMemory(keyHash, meta, stored)
	}

	return meta, nil
}

// Delete removes key from both the in-memory LRU and disk metadata index.
func (s *Store) Delete(key Key) error {
	keyHash := key.Hash()

	if s.cfg.MaxMemoryEntries > 0 {
		s.memMu.Lock()
		if elem, ok := s.entries[keyHash]; ok {
			s.lru.Remove(elem)
			delete(s.entries, keyHash)
		}
		s.memMu.Unlock()
	}

	if s.cfg.DiskDir != "" {
		s.diskMu.Lock()
		err := os.Remove(s.metaPath(keyHash))
		s.diskMu.Unlock()
		if err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("delete cache metadata: %w", err)
		}
	}
	return nil
}

// MemoryLen returns the number of entries currently held in the in-memory LRU.
func (s *Store) MemoryLen() int {
	s.memMu.Lock()
	defer s.memMu.Unlock()
	return s.lru.Len()
}

func (s *Store) getMemory(keyHash, canonical string, now time.Time) ([]byte, Metadata, bool) {
	s.memMu.Lock()
	defer s.memMu.Unlock()

	elem, ok := s.entries[keyHash]
	if !ok {
		return nil, Metadata{}, false
	}
	ent := elem.Value.(*memEntry)
	if ent.meta.Key != canonical || ent.meta.IsExpired(now) || hashBytes(ent.payload) != ent.meta.ContentSHA256 {
		s.lru.Remove(elem)
		delete(s.entries, keyHash)
		return nil, Metadata{}, false
	}
	s.lru.MoveToFront(elem)
	return copyBytes(ent.payload), ent.meta, true
}

func (s *Store) putMemory(keyHash string, meta Metadata, payload []byte) {
	s.memMu.Lock()
	defer s.memMu.Unlock()

	if elem, ok := s.entries[keyHash]; ok {
		ent := elem.Value.(*memEntry)
		ent.meta = meta
		ent.payload = copyBytes(payload)
		s.lru.MoveToFront(elem)
		return
	}

	ent := &memEntry{
		keyHash: keyHash,
		meta:    meta,
		payload: copyBytes(payload),
	}
	elem := s.lru.PushFront(ent)
	s.entries[keyHash] = elem

	for s.lru.Len() > s.cfg.MaxMemoryEntries {
		back := s.lru.Back()
		if back == nil {
			break
		}
		evicted := back.Value.(*memEntry)
		s.lru.Remove(back)
		delete(s.entries, evicted.keyHash)
	}
}

func (s *Store) getDisk(keyHash, canonical string, now time.Time) ([]byte, Metadata, bool) {
	s.diskMu.RLock()
	metaBytes, err := os.ReadFile(s.metaPath(keyHash))
	if err != nil {
		s.diskMu.RUnlock()
		return nil, Metadata{}, false
	}

	var meta Metadata
	if err := json.Unmarshal(metaBytes, &meta); err != nil {
		s.diskMu.RUnlock()
		s.removeCorruptMeta(keyHash)
		return nil, Metadata{}, false
	}

	if meta.Key != canonical || meta.KeyHash != keyHash || meta.ContentSHA256 == "" {
		s.diskMu.RUnlock()
		s.removeCorruptMeta(keyHash)
		return nil, Metadata{}, false
	}

	if meta.IsExpired(now) {
		s.diskMu.RUnlock()
		s.removeCorruptMeta(keyHash)
		return nil, Metadata{}, false
	}

	blobBytes, err := os.ReadFile(s.blobPath(meta.ContentSHA256))
	s.diskMu.RUnlock()
	if err != nil {
		s.removeCorruptMeta(keyHash)
		return nil, Metadata{}, false
	}

	if hashBytes(blobBytes) != meta.ContentSHA256 {
		s.removeCorruptMeta(keyHash)
		return nil, Metadata{}, false
	}

	return blobBytes, meta, true
}

func (s *Store) removeCorruptMeta(keyHash string) {
	s.diskMu.Lock()
	_ = os.Remove(s.metaPath(keyHash))
	s.diskMu.Unlock()
}

func (s *Store) putDisk(keyHash string, meta Metadata, payload []byte) error {
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		return fmt.Errorf("marshal cache metadata: %w", err)
	}

	s.diskMu.Lock()
	defer s.diskMu.Unlock()

	blobPath := s.blobPath(meta.ContentSHA256)
	if _, err := os.Stat(blobPath); os.IsNotExist(err) {
		if err := atomicWriteFile(blobPath, payload); err != nil {
			return fmt.Errorf("write cache blob: %w", err)
		}
	}

	if err := atomicWriteFile(s.metaPath(keyHash), metaBytes); err != nil {
		return fmt.Errorf("write cache metadata: %w", err)
	}
	return nil
}

func (s *Store) blobPath(contentHash string) string {
	return filepath.Join(s.cfg.DiskDir, "blobs", contentHash+".blob")
}

func (s *Store) metaPath(keyHash string) string {
	return filepath.Join(s.cfg.DiskDir, "meta", keyHash+".meta.json")
}

func atomicWriteFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func hashString(s string) string {
	return hashBytes([]byte(s))
}

func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func copyBytes(b []byte) []byte {
	if b == nil {
		return nil
	}
	out := make([]byte, len(b))
	copy(out, b)
	return out
}
