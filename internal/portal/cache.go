package portal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const notFoundTTL = time.Hour

// Cache persists Factorio Mod Portal catalog and mod details in a local SQLite database.
type Cache struct {
	db *sql.DB
	mu sync.Mutex
}

// OpenCache opens (and migrates if needed) the SQLite cache database at dbPath.
func OpenCache(dbPath string) (*Cache, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite single-writer safety

	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA synchronous=NORMAL;",
		"PRAGMA busy_timeout=5000;",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			_ = db.Close()
			return nil, err
		}
	}

	schema := `
	CREATE TABLE IF NOT EXISTS mods (
		name TEXT PRIMARY KEY,
		title TEXT NOT NULL,
		owner TEXT NOT NULL,
		summary TEXT NOT NULL,
		category TEXT NOT NULL,
		tags TEXT NOT NULL DEFAULT '',
		downloads_count INTEGER NOT NULL DEFAULT 0,
		score REAL NOT NULL DEFAULT 0,
		latest_version TEXT NOT NULL DEFAULT '',
		factorio_version TEXT NOT NULL DEFAULT '',
		released_at TEXT NOT NULL DEFAULT '',
		raw_json TEXT NOT NULL,
		cached_at INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_mods_downloads ON mods(downloads_count DESC);
	CREATE INDEX IF NOT EXISTS idx_mods_category ON mods(category);
	CREATE INDEX IF NOT EXISTS idx_mods_factorio_ver ON mods(factorio_version);

	CREATE TABLE IF NOT EXISTS mod_details (
		name TEXT PRIMARY KEY,
		full_json TEXT NOT NULL DEFAULT '',
		is_full INTEGER NOT NULL DEFAULT 0,
		not_found INTEGER NOT NULL DEFAULT 0,
		cached_at INTEGER NOT NULL
	);

	CREATE TABLE IF NOT EXISTS cache_meta (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);
	`
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("init cache schema: %w", err)
	}
	// Migrate existing caches that predate the tags column (ignore duplicate column error).
	_, _ = db.Exec(`ALTER TABLE mods ADD COLUMN tags TEXT NOT NULL DEFAULT ''`)
	return &Cache{db: db}, nil
}

func formatTagsColumn(tags []string) string {
	if len(tags) == 0 {
		return ""
	}
	var cleaned []string
	seen := make(map[string]bool, len(tags))
	for _, t := range tags {
		v := strings.ToLower(strings.TrimSpace(t))
		if v != "" && !seen[v] {
			seen[v] = true
			cleaned = append(cleaned, v)
		}
	}
	if len(cleaned) == 0 {
		return ""
	}
	return "," + strings.Join(cleaned, ",") + ","
}

// Close closes the underlying SQLite database.
func (c *Cache) Close() error {
	if c == nil || c.db == nil {
		return nil
	}
	return c.db.Close()
}

// UpsertCatalog stores a batch of ModSummary records into the mods table in a single transaction.
func (c *Cache) UpsertCatalog(ctx context.Context, mods []ModSummary, factorioVersion string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO mods (
			name, title, owner, summary, category, tags, downloads_count, score,
			latest_version, factorio_version, released_at, raw_json, cached_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET
			title=excluded.title,
			owner=excluded.owner,
			summary=excluded.summary,
			category=excluded.category,
			tags=CASE WHEN excluded.tags != '' THEN excluded.tags ELSE mods.tags END,
			downloads_count=excluded.downloads_count,
			score=excluded.score,
			latest_version=excluded.latest_version,
			factorio_version=excluded.factorio_version,
			released_at=excluded.released_at,
			raw_json=excluded.raw_json,
			cached_at=excluded.cached_at
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	now := time.Now().Unix()
	for _, m := range mods {
		raw, err := json.Marshal(m)
		if err != nil {
			continue
		}
		latestVer := ""
		facVer := ""
		relAt := ""
		if m.LatestRelease != nil {
			latestVer = m.LatestRelease.Version
			facVer = m.LatestRelease.InfoJSON.FactorioVersion
			relAt = m.LatestRelease.ReleasedAt
		} else if len(m.Releases) > 0 {
			last := m.Releases[len(m.Releases)-1]
			latestVer = last.Version
			facVer = last.InfoJSON.FactorioVersion
			relAt = last.ReleasedAt
		}
		if _, err := stmt.ExecContext(ctx,
			m.Name, m.Title, m.Owner, m.Summary, m.Category, formatTagsColumn(m.Tags),
			m.DownloadsCount, m.Score, latestVer, facVer, relAt, string(raw), now,
		); err != nil {
			return err
		}
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO cache_meta(key, value) VALUES('last_catalog_sync', ?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value
	`, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO cache_meta(key, value) VALUES('catalog_version', ?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value
	`, factorioVersion); err != nil {
		return err
	}

	return tx.Commit()
}

// Search queries the cached mod catalog locally with fast filtering and sorting.
func (c *Cache) Search(ctx context.Context, opts SearchOptions) ([]ModSummary, int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var where []string
	var args []any

	q := strings.TrimSpace(opts.Query)
	if q != "" {
		like := "%" + strings.ToLower(q) + "%"
		where = append(where, `(LOWER(name) LIKE ? OR LOWER(title) LIKE ? OR LOWER(owner) LIKE ? OR LOWER(summary) LIKE ?)`)
		args = append(args, like, like, like, like)
	}
	if cat := strings.TrimSpace(opts.Category); cat != "" {
		where = append(where, `LOWER(category) = ?`)
		args = append(args, strings.ToLower(cat))
	}
	if tag := strings.ToLower(strings.TrimSpace(opts.Tag)); tag != "" {
		terms := tagSearchTerms(tag)
		parts := make([]string, 0, 1+len(terms))
		parts = append(parts, `LOWER(tags) LIKE ?`)
		args = append(args, "%,"+tag+",%")
		for _, term := range terms {
			like := "%" + term + "%"
			parts = append(parts, `(LOWER(name) LIKE ? OR LOWER(title) LIKE ? OR LOWER(summary) LIKE ?)`)
			args = append(args, like, like, like)
		}
		where = append(where, "("+strings.Join(parts, " OR ")+")")
	}
	if fv := strings.TrimSpace(opts.FactorioVersion); fv != "" {
		where = append(where, `(factorio_version = '' OR factorio_version = ?)`)
		args = append(args, fv)
	}

	whereClause := ""
	if len(where) > 0 {
		whereClause = "WHERE " + strings.Join(where, " AND ")
	}

	var total int
	countSQL := "SELECT COUNT(*) FROM mods " + whereClause
	if err := c.db.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	var orderBy string
	var orderArgs []any
	if q != "" {
		ql := strings.ToLower(q)
		orderBy = `CASE
			WHEN LOWER(name) = ? THEN 0
			WHEN LOWER(title) = ? THEN 1
			WHEN LOWER(name) LIKE ? THEN 2
			WHEN LOWER(title) LIKE ? THEN 3
			ELSE 4
		END ASC, `
		orderArgs = append(orderArgs, ql, ql, ql+"%", ql+"%")
	}

	switch opts.SortBy {
	case "name":
		orderBy += "LOWER(title) ASC"
	case "score":
		orderBy += "score DESC, downloads_count DESC"
	case "updated":
		orderBy += "released_at DESC, downloads_count DESC"
	default:
		orderBy += "downloads_count DESC, LOWER(name) ASC"
	}

	limit := opts.Limit
	if limit <= 0 {
		limit = 50
	}
	offset := opts.Offset
	if offset < 0 {
		offset = 0
	}

	querySQL := fmt.Sprintf("SELECT raw_json FROM mods %s ORDER BY %s LIMIT ? OFFSET ?", whereClause, orderBy)
	fullArgs := append(append([]any{}, args...), orderArgs...)
	fullArgs = append(fullArgs, limit, offset)

	rows, err := c.db.QueryContext(ctx, querySQL, fullArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var results []ModSummary
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, 0, err
		}
		var m ModSummary
		if err := json.Unmarshal([]byte(raw), &m); err == nil {
			results = append(results, m)
		}
	}
	return results, total, rows.Err()
}

// HasCatalogMod performs a fast O(1) lookup to check if a mod name exists in the cached catalog.
func (c *Cache) HasCatalogMod(ctx context.Context, name string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	var exists int
	err := c.db.QueryRowContext(ctx, `SELECT 1 FROM mods WHERE name = ? LIMIT 1`, name).Scan(&exists)
	return err == nil && exists == 1
}

// GetDetail fetches a cached mod detail record.
func (c *Cache) GetDetail(ctx context.Context, name string) (full *ModFull, isFull bool, notFound bool, cachedAt time.Time, ok bool, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var raw string
	var isFullInt, notFoundInt int
	var ts int64
	err = c.db.QueryRowContext(ctx,
		`SELECT full_json, is_full, not_found, cached_at FROM mod_details WHERE name = ?`, name,
	).Scan(&raw, &isFullInt, &notFoundInt, &ts)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, false, time.Time{}, false, nil
	}
	if err != nil {
		return nil, false, false, time.Time{}, false, err
	}
	cachedAt = time.Unix(ts, 0)
	if notFoundInt != 0 {
		return nil, false, true, cachedAt, true, nil
	}
	var m ModFull
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return nil, false, false, cachedAt, false, nil
	}
	return &m, isFullInt != 0, false, cachedAt, true, nil
}

// PutDetail caches a mod detail (short or full).
func (c *Cache) PutDetail(ctx context.Context, mod *ModFull, isFull bool) error {
	raw, err := json.Marshal(mod)
	if err != nil {
		return err
	}
	isFullInt := 0
	if isFull {
		isFullInt = 1
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err = c.db.ExecContext(ctx, `
		INSERT INTO mod_details(name, full_json, is_full, not_found, cached_at)
		VALUES(?, ?, ?, 0, ?)
		ON CONFLICT(name) DO UPDATE SET
			full_json=excluded.full_json,
			is_full=excluded.is_full,
			not_found=0,
			cached_at=excluded.cached_at
	`, mod.Name, string(raw), isFullInt, time.Now().Unix())
	if err == nil && len(mod.Tags) > 0 {
		_, _ = c.db.ExecContext(ctx, `UPDATE mods SET tags = ? WHERE name = ?`, formatTagsColumn(mod.Tags), mod.Name)
	}
	return err
}

// tagSearchTerms returns fallback keywords for well-known Factorio Mod Portal tags so tag filters
// work offline immediately after a lightweight /api/mods sync (before individual /full details are cached).
func tagSearchTerms(tag string) []string {
	switch tag {
	case "logistics":
		return []string{"logistic", "belt", "inserter", "bot", "robot", "loader", "pipe", "fluid"}
	case "trains":
		return []string{"train", "rail", "locomotive", "wagon", "cybersyn", "ltn", "station"}
	case "combat":
		return []string{"combat", "turret", "weapon", "ammo", "artillery", "gun", "laser", "tank", "spidertron"}
	case "planets":
		return []string{"planet", "space-age", "gleba", "fulgora", "vulcanus", "aquilo", "nauvis", "moon", "orbit", "platform"}
	case "circuit-network":
		return []string{"circuit", "combinator", "signal", "wire", "logic"}
	case "power":
		return []string{"power", "solar", "nuclear", "reactor", "steam", "turbine", "electric", "accumulator", "fusion"}
	case "storage":
		return []string{"storage", "warehouse", "chest", "silo", "container", "tank"}
	case "mining":
		return []string{"mining", "miner", "drill", "ore", "resource", "quarry", "patch"}
	case "manufacturing":
		return []string{"assembler", "furnace", "smelt", "recipe", "factory", "beacon", "module", "crafting"}
	case "blueprints":
		return []string{"blueprint", "planner", "ghost", "deconstruct", "upgrade"}
	case "enemies":
		return []string{"biter", "enemy", "enemies", "spitter", "worm", "pentapod", "rampant", "nest"}
	case "armor":
		return []string{"armor", "equipment", "grid", "exoskeleton", "shield", "roboport"}
	case "transportation":
		return []string{"vehicle", "car", "spidertron", "jetpack", "aircraft", "ship", "cargo", "teleport"}
	case "environment":
		return []string{"terrain", "tree", "water", "landfill", "biome", "cliff", "alien"}
	case "qol":
		return []string{"qol", "quality of life", "calculator", "planner", "helper", "squeak", "even distribution", "bottleneck", "rate"}
	default:
		clean := strings.ReplaceAll(tag, "-", " ")
		if clean != "" {
			return []string{clean}
		}
		return nil
	}
}

// PutNotFound caches a negative lookup (404) so non-uploaded local mods aren't queried repeatedly.
func (c *Cache) PutNotFound(ctx context.Context, name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.db.ExecContext(ctx, `
		INSERT INTO mod_details(name, full_json, is_full, not_found, cached_at)
		VALUES(?, '', 0, 1, ?)
		ON CONFLICT(name) DO UPDATE SET
			full_json='',
			is_full=0,
			not_found=1,
			cached_at=excluded.cached_at
	`, name, time.Now().Unix())
	return err
}

// Stats returns summary statistics about the local API cache.
func (c *Cache) Stats(ctx context.Context) (CacheStats, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var st CacheStats
	_ = c.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM mods`).Scan(&st.CatalogCount)
	_ = c.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM mod_details WHERE not_found = 0`).Scan(&st.DetailCount)
	_ = c.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM mod_details WHERE not_found = 1`).Scan(&st.NotFoundCount)

	var syncStr string
	if err := c.db.QueryRowContext(ctx, `SELECT value FROM cache_meta WHERE key = 'last_catalog_sync'`).Scan(&syncStr); err == nil {
		if t, err := time.Parse(time.RFC3339, syncStr); err == nil {
			st.LastCatalogSync = t
		}
	}
	_ = c.db.QueryRowContext(ctx, `SELECT value FROM cache_meta WHERE key = 'catalog_version'`).Scan(&st.CatalogVersion)
	return st, nil
}

// Clear wipes all cached portal data.
func (c *Cache) Clear(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.db.ExecContext(ctx, `DELETE FROM mods; DELETE FROM mod_details; DELETE FROM cache_meta;`)
	return err
}

// CatalogMeta holds lightweight cached metadata for a mod from the local SQLite catalog/detail cache.
type CatalogMeta struct {
	Thumbnail string `json:"thumbnail,omitempty"`
	Summary   string `json:"summary,omitempty"`
	Category  string `json:"category,omitempty"`
}

// GetCatalogMeta batch-resolves cached thumbnail paths, summaries, and categories
// for the given mod names using ONLY the local SQLite database (zero API calls).
func (c *Cache) GetCatalogMeta(ctx context.Context, names []string) map[string]CatalogMeta {
	out := make(map[string]CatalogMeta)
	if c == nil || c.db == nil || len(names) == 0 {
		return out
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	type metaJSON struct {
		Thumbnail string `json:"thumbnail"`
		Summary   string `json:"summary"`
		Category  string `json:"category"`
	}

	const chunkSize = 400
	for start := 0; start < len(names); start += chunkSize {
		end := start + chunkSize
		if end > len(names) {
			end = len(names)
		}
		chunk := names[start:end]
		placeholders := strings.Repeat("?,", len(chunk))
		placeholders = placeholders[:len(placeholders)-1]
		args := make([]any, len(chunk))
		for i, n := range chunk {
			args[i] = n
		}

		// 1. Check catalog table first
		rows, err := c.db.QueryContext(ctx, `SELECT name, summary, category, raw_json FROM mods WHERE name IN (`+placeholders+`)`, args...)
		if err == nil {
			for rows.Next() {
				var name, summary, category, raw string
				if rows.Scan(&name, &summary, &category, &raw) == nil {
					var m metaJSON
					if raw != "" {
						_ = json.Unmarshal([]byte(raw), &m)
					}
					if summary != "" {
						m.Summary = summary
					}
					if category != "" {
						m.Category = category
					}
					if m.Thumbnail != "" || m.Summary != "" || m.Category != "" {
						out[name] = CatalogMeta{
							Thumbnail: m.Thumbnail,
							Summary:   m.Summary,
							Category:  m.Category,
						}
					}
				}
			}
			_ = rows.Close()
		}

		// 2. Fill any remaining hits from mod_details
		var missing []any
		for _, n := range chunk {
			if cur, ok := out[n]; !ok || (cur.Thumbnail == "" && cur.Summary == "") {
				missing = append(missing, n)
			}
		}
		if len(missing) > 0 {
			mp := strings.Repeat("?,", len(missing))
			mp = mp[:len(mp)-1]
			drows, derr := c.db.QueryContext(ctx, `SELECT name, full_json FROM mod_details WHERE not_found = 0 AND full_json != '' AND name IN (`+mp+`)`, missing...)
			if derr == nil {
				for drows.Next() {
					var name, raw string
					if drows.Scan(&name, &raw) == nil && raw != "" {
						var m metaJSON
						if json.Unmarshal([]byte(raw), &m) == nil {
							cur := out[name]
							if cur.Thumbnail == "" {
								cur.Thumbnail = m.Thumbnail
							}
							if cur.Summary == "" {
								cur.Summary = m.Summary
							}
							if cur.Category == "" {
								cur.Category = m.Category
							}
							if cur.Thumbnail != "" || cur.Summary != "" || cur.Category != "" {
								out[name] = cur
							}
						}
					}
				}
				_ = drows.Close()
			}
		}
	}
	return out
}

// GetThumbnails batch-resolves cached Factorio Mod Portal thumbnail paths (e.g. "/assets/...thumb.png")
// for the given mod names from the local SQLite catalog and detail cache.
func (c *Cache) GetThumbnails(ctx context.Context, names []string) map[string]string {
	meta := c.GetCatalogMeta(ctx, names)
	out := make(map[string]string, len(meta))
	for k, v := range meta {
		if v.Thumbnail != "" {
			out[k] = v.Thumbnail
		}
	}
	return out
}

// Service coordinates the Mod Portal Client with the local SQLite Cache.
type Service struct {
	Client   *Client
	Cache    *Cache
	CacheTTL time.Duration
}

// NewService creates a caching Factorio Mod Portal service.
func NewService(client *Client, cache *Cache, ttl time.Duration) *Service {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &Service{
		Client:   client,
		Cache:    cache,
		CacheTTL: ttl,
	}
}

// SyncCatalog refreshes the local mod catalog from the Factorio Mod Portal API if expired or forced.
func (s *Service) SyncCatalog(ctx context.Context, factorioVersion string, force bool) (int, bool, error) {
	stats, _ := s.Cache.Stats(ctx)
	if !force && stats.CatalogCount > 0 && !stats.LastCatalogSync.IsZero() &&
		time.Since(stats.LastCatalogSync) < s.CacheTTL &&
		(factorioVersion == "" || stats.CatalogVersion == factorioVersion) {
		return stats.CatalogCount, false, nil
	}

	resp, err := s.Client.ListMods(ctx, ListOptions{
		PageSize:        "max",
		FactorioVersion: factorioVersion,
	})
	if err != nil {
		return stats.CatalogCount, false, err
	}
	if err := s.Cache.UpsertCatalog(ctx, resp.Results, factorioVersion); err != nil {
		return 0, false, err
	}
	return len(resp.Results), true, nil
}

// Search searches the locally cached Factorio Mod Portal catalog.
func (s *Service) Search(ctx context.Context, opts SearchOptions) ([]ModSummary, int, error) {
	return s.Cache.Search(ctx, opts)
}

// GetMod returns mod info (with releases), using the SQLite cache with TTL and offline fallback.
// Returns ErrModNotFound cleanly for non-uploaded local mods.
func (s *Service) GetMod(ctx context.Context, name string, forceRefresh bool) (*ModFull, error) {
	return s.getModInternal(ctx, name, false, forceRefresh)
}

// GetModFull returns full mod details (description, changelog, tags, releases), using the SQLite cache.
func (s *Service) GetModFull(ctx context.Context, name string, forceRefresh bool) (*ModFull, error) {
	return s.getModInternal(ctx, name, true, forceRefresh)
}

func (s *Service) getModInternal(ctx context.Context, name string, wantFull bool, forceRefresh bool) (*ModFull, error) {
	cached, isFull, notFound, cachedAt, ok, err := s.Cache.GetDetail(ctx, name)
	if err == nil && ok && !forceRefresh {
		if notFound {
			if time.Since(cachedAt) < notFoundTTL {
				return nil, ErrModNotFound
			}
		} else if time.Since(cachedAt) < s.CacheTTL && (!wantFull || isFull) {
			return cached, nil
		}
	}

	var fetched *ModFull
	if wantFull {
		fetched, err = s.Client.GetModFull(ctx, name)
	} else {
		var sum *ModSummary
		sum, err = s.Client.GetMod(ctx, name)
		if err == nil && sum != nil {
			fetched = &ModFull{ModSummary: *sum}
		}
	}

	if err != nil {
		if errors.Is(err, ErrModNotFound) {
			_ = s.Cache.PutNotFound(ctx, name)
			return nil, ErrModNotFound
		}
		// Offline/network error: gracefully fall back to stale cache if available.
		if ok && !notFound && cached != nil {
			return cached, nil
		}
		return nil, err
	}

	_ = s.Cache.PutDetail(ctx, fetched, wantFull)
	return fetched, nil
}

// ModFetchResult holds the outcome of a single mod lookup in GetModsBatch.
type ModFetchResult struct {
	Mod *ModFull
	Err error
}

// GetModsBatch concurrently fetches short metadata for multiple mods using a bounded goroutine pool.
func (s *Service) GetModsBatch(ctx context.Context, names []string, forceRefresh bool, workers int) map[string]ModFetchResult {
	return s.getModsBatchInternal(ctx, names, false, forceRefresh, workers)
}

// GetModsFullBatch concurrently fetches full metadata (including release dependencies!) for multiple mods.
func (s *Service) GetModsFullBatch(ctx context.Context, names []string, forceRefresh bool, workers int) map[string]ModFetchResult {
	return s.getModsBatchInternal(ctx, names, true, forceRefresh, workers)
}

func (s *Service) getModsBatchInternal(ctx context.Context, names []string, wantFull bool, forceRefresh bool, workers int) map[string]ModFetchResult {
	out := make(map[string]ModFetchResult, len(names))
	if len(names) == 0 {
		return out
	}
	if workers <= 0 {
		workers = 6
	}
	if workers > len(names) {
		workers = len(names)
	}

	jobs := make(chan string, len(names))
	for _, n := range names {
		jobs <- n
	}
	close(jobs)

	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for name := range jobs {
				var mod *ModFull
				var err error
				if wantFull {
					mod, err = s.GetModFull(ctx, name, forceRefresh)
				} else {
					mod, err = s.GetMod(ctx, name, forceRefresh)
				}
				mu.Lock()
				out[name] = ModFetchResult{Mod: mod, Err: err}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return out
}
