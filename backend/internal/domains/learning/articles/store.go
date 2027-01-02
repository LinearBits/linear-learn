package articles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/LinearBits/linear-learn/internal/platform/database"
)

var (
	// ErrArticleNotFound reports a missing learn.articles slug.
	ErrArticleNotFound = errors.New("article not found")
	// ErrArticleConflict reports an optimistic lock or duplicate slug conflict.
	ErrArticleConflict = errors.New("article update conflict")
	// ErrInvalidArticleInput reports a malformed client input field such as expectedUpdatedAt.
	ErrInvalidArticleInput = errors.New("invalid expectedUpdatedAt")
)

func parseExpectedUpdatedAt(raw string) (*time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, trimmed)
	if err != nil {
		return nil, ErrInvalidArticleInput
	}
	utc := parsed.UTC()
	return &utc, nil
}

// ArticleVersion represents a saved article revision inside Articles Studio.
type ArticleVersion struct {
	ID            string          `json:"id"`
	ArticleSlug   string          `json:"articleSlug"`
	VersionNumber int             `json:"versionNumber"`
	VersionLabel  string          `json:"versionLabel"`
	Status        string          `json:"status"`
	Title         string          `json:"title"`
	ArticleJSON   json.RawMessage `json:"article,omitempty"`
	Notes         string          `json:"notes"`
	CreatedAt     time.Time       `json:"createdAt"`
}

// ArticleRecord is an editable article stored in learn.articles.
type ArticleRecord struct {
	Slug                string           `json:"slug"`
	Title               string           `json:"title"`
	Subtitle            string           `json:"subtitle"`
	Status              string           `json:"status"`
	Category            string           `json:"category"`
	Difficulty          string           `json:"difficulty"`
	Pattern             string           `json:"pattern"`
	ReadMinutes         int              `json:"readMinutes"`
	Featured            bool             `json:"featured"`
	IsBookmarked        bool             `json:"isBookmarked"`
	Summary             string           `json:"summary"`
	Invariant           string           `json:"invariant"`
	ActiveVersionNumber int              `json:"activeVersionNumber"`
	TagsJSON            json.RawMessage  `json:"tags"`
	ArticleJSON         json.RawMessage  `json:"article"`
	ReviewNotes         string           `json:"reviewNotes"`
	PublishedAt         *time.Time       `json:"publishedAt,omitempty"`
	Versions            []ArticleVersion `json:"versions"`
	CreatedAt           time.Time        `json:"createdAt"`
	UpdatedAt           time.Time        `json:"updatedAt"`
}

// PublicArticle is the redacted public view served by /api/articles/published.
type PublicArticle struct {
	Slug                string          `json:"slug"`
	Title               string          `json:"title"`
	Subtitle            string          `json:"subtitle"`
	Status              string          `json:"status"`
	Category            string          `json:"category"`
	Difficulty          string          `json:"difficulty"`
	Pattern             string          `json:"pattern"`
	ReadMinutes         int             `json:"readMinutes"`
	Featured            bool            `json:"featured"`
	Summary             string          `json:"summary"`
	Invariant           string          `json:"invariant"`
	ActiveVersionNumber int             `json:"activeVersionNumber"`
	TagsJSON            json.RawMessage `json:"tags"`
	ArticleJSON         json.RawMessage `json:"article"`
	PublishedAt         *time.Time      `json:"publishedAt,omitempty"`
	UpdatedAt           time.Time       `json:"updatedAt"`
}

// SearchHitRow represents one published article hit returned to federated search.
type SearchHitRow struct {
	Kind     string
	Category string
	ID       string
	Title    string
	Subtitle string
	URL      string
	Score    float64
}

// UpsertInput decodes PUT /api/admin/youtube/articles/{slug}.
type UpsertInput struct {
	Title               string          `json:"title"`
	Subtitle            *string         `json:"subtitle"`
	Status              string          `json:"status"`
	Category            string          `json:"category"`
	Difficulty          string          `json:"difficulty"`
	Pattern             *string         `json:"pattern"`
	ReadMinutes         int             `json:"readMinutes"`
	Featured            *bool           `json:"featured"`
	IsBookmarked        *bool           `json:"isBookmarked"`
	Summary             *string         `json:"summary"`
	Invariant           *string         `json:"invariant"`
	ActiveVersionNumber *int            `json:"activeVersionNumber"`
	Tags                json.RawMessage `json:"tags"`
	Article             json.RawMessage `json:"article"`
	ReviewNotes         *string         `json:"reviewNotes"`
	CreateNewVersion    bool            `json:"createNewVersion"`
	VersionLabel        string          `json:"versionLabel"`
	ExpectedUpdatedAt   string          `json:"expectedUpdatedAt"`
	Create              bool            `json:"create"`
}

// StatusPatchInput decodes PATCH /api/admin/youtube/articles/{slug}/status.
type StatusPatchInput struct {
	Status              string  `json:"status"`
	ReviewNotes         *string `json:"reviewNotes"`
	Featured            *bool   `json:"featured"`
	IsBookmarked        *bool   `json:"isBookmarked"`
	ActiveVersionNumber *int    `json:"activeVersionNumber"`
	ExpectedUpdatedAt   string  `json:"expectedUpdatedAt"`
}

func validSlug(slug string) bool {
	if slug == "" || len(slug) > 160 {
		return false
	}
	for _, r := range slug {
		if unicode.IsSpace(r) || unicode.IsControl(r) || r == '/' || r == '\\' {
			return false
		}
	}
	return true
}

func normalizeStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "published", "review", "unpublished":
		return strings.ToLower(strings.TrimSpace(s))
	default:
		return "review"
	}
}

func normalizeJSON(raw json.RawMessage, fallback string) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage(fallback)
	}
	return raw
}

func redactStudioKeys(raw json.RawMessage) json.RawMessage {
	var m map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &m) != nil {
		return raw
	}
	for _, k := range []string{"isStaged", "stagedNote", "isArchived", "archivedAt"} {
		delete(m, k)
	}
	out, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return out
}

// LoadPublicArticles returns published learn.articles entries and visibility statuses.
func LoadPublicArticles(ctx context.Context, pool *pgxpool.Pool) ([]PublicArticle, map[string]string, error) {
	rows, err := pool.Query(ctx, `
		SELECT slug,
		       coalesce(status, 'published'),
		       published_at,
		       CASE WHEN coalesce(status, 'published') = 'published' THEN coalesce(title, '') ELSE '' END,
		       CASE WHEN coalesce(status, 'published') = 'published' THEN subtitle ELSE '' END,
		       CASE WHEN coalesce(status, 'published') = 'published' THEN coalesce(category, 'Mental Model') ELSE '' END,
		       CASE WHEN coalesce(status, 'published') = 'published' THEN difficulty ELSE '' END,
		       CASE WHEN coalesce(status, 'published') = 'published' THEN pattern ELSE '' END,
		       CASE WHEN coalesce(status, 'published') = 'published' THEN read_minutes ELSE 0 END,
		       CASE WHEN coalesce(status, 'published') = 'published' THEN featured ELSE false END,
		       CASE WHEN coalesce(status, 'published') = 'published' THEN summary ELSE '' END,
		       CASE WHEN coalesce(status, 'published') = 'published' THEN invariant ELSE '' END,
		       CASE WHEN coalesce(status, 'published') = 'published' THEN active_version_number ELSE 1 END,
		       CASE WHEN coalesce(status, 'published') = 'published' THEN tags_json ELSE '[]'::jsonb END,
		       CASE WHEN coalesce(status, 'published') = 'published' THEN article_json ELSE '{}'::jsonb END,
		       updated_at
		FROM learn.articles
		WHERE deleted_at IS NULL
		ORDER BY featured DESC, updated_at DESC, slug ASC
	`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var out []PublicArticle
	statuses := make(map[string]string)
	for rows.Next() {
		var a PublicArticle
		if err := rows.Scan(
			&a.Slug, &a.Status, &a.PublishedAt,
			&a.Title, &a.Subtitle, &a.Category, &a.Difficulty, &a.Pattern,
			&a.ReadMinutes, &a.Featured, &a.Summary, &a.Invariant,
			&a.ActiveVersionNumber, &a.TagsJSON, &a.ArticleJSON, &a.UpdatedAt,
		); err != nil {
			return nil, nil, err
		}
		if a.Status == "published" {
			statuses[a.Slug] = a.Status
			a.ArticleJSON = redactStudioKeys(a.ArticleJSON)
			out = append(out, a)
		}
	}
	return out, statuses, rows.Err()
}

// LoadAdminArticles lists all learn.articles records with version summaries.
func LoadAdminArticles(ctx context.Context, pool *pgxpool.Pool) ([]ArticleRecord, error) {
	rows, err := pool.Query(ctx, `
		SELECT slug, coalesce(title, ''), subtitle, coalesce(status, 'published'),
		       coalesce(category, 'Mental Model'), difficulty, pattern, read_minutes,
		       featured, is_bookmarked, summary, invariant, active_version_number,
		       tags_json, article_json, coalesce(review_notes, ''),
		       published_at, created_at, updated_at
		FROM learn.articles
		WHERE deleted_at IS NULL
		ORDER BY featured DESC, updated_at DESC, slug ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []ArticleRecord
	for rows.Next() {
		var rec ArticleRecord
		rec.Versions = []ArticleVersion{}
		if err := rows.Scan(
			&rec.Slug, &rec.Title, &rec.Subtitle, &rec.Status, &rec.Category,
			&rec.Difficulty, &rec.Pattern, &rec.ReadMinutes, &rec.Featured,
			&rec.IsBookmarked, &rec.Summary, &rec.Invariant, &rec.ActiveVersionNumber,
			&rec.TagsJSON, &rec.ArticleJSON, &rec.ReviewNotes,
			&rec.PublishedAt, &rec.CreatedAt, &rec.UpdatedAt,
		); err != nil {
			return nil, err
		}
		list = append(list, rec)
	}
	if list == nil {
		list = []ArticleRecord{}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return list, nil
	}
	slugs := make([]string, len(list))
	idxBySlug := make(map[string]int, len(list))
	for i := range list {
		slugs[i] = list[i].Slug
		idxBySlug[list[i].Slug] = i
	}
	vRows, err := pool.Query(ctx, `
		SELECT id, article_slug, version_seq, version_label, status, title, content, notes, created_at
		FROM learn.article_versions
		WHERE article_slug = ANY($1::text[])
		ORDER BY article_slug ASC, version_seq DESC
	`, slugs)
	if err != nil {
		return nil, err
	}
	defer vRows.Close()
	for vRows.Next() {
		var v ArticleVersion
		if err := vRows.Scan(
			&v.ID, &v.ArticleSlug, &v.VersionNumber, &v.VersionLabel,
			&v.Status, &v.Title, &v.ArticleJSON, &v.Notes, &v.CreatedAt,
		); err != nil {
			return nil, err
		}
		if idx, ok := idxBySlug[v.ArticleSlug]; ok {
			list[idx].Versions = append(list[idx].Versions, v)
		}
	}
	return list, vRows.Err()
}

// UpsertArticle creates or updates a learn.articles record cleanly in a transaction.
func UpsertArticle(ctx context.Context, pool *pgxpool.Pool, slug string, in UpsertInput) (*ArticleRecord, error) {
	now := time.Now().UTC()
	status := normalizeStatus(in.Status)
	readMinutes := max(in.ReadMinutes, 1)
	if in.ReadMinutes == 0 {
		readMinutes = 8
	}
	category := strings.TrimSpace(in.Category)
	if category == "" {
		category = "Mental Model"
	}
	tags := normalizeJSON(in.Tags, "[]")
	body := normalizeJSON(in.Article, "{}")
	subtitle := ""
	if in.Subtitle != nil {
		subtitle = *in.Subtitle
	}
	pattern := ""
	if in.Pattern != nil {
		pattern = *in.Pattern
	}
	summary := ""
	if in.Summary != nil {
		summary = *in.Summary
	}
	invariant := ""
	if in.Invariant != nil {
		invariant = *in.Invariant
	}
	notes := ""
	if in.ReviewNotes != nil {
		notes = strings.TrimSpace(*in.ReviewNotes)
	}
	featured := in.Featured != nil && *in.Featured
	bookmarked := in.IsBookmarked != nil && *in.IsBookmarked
	ver := 1
	if in.ActiveVersionNumber != nil && *in.ActiveVersionNumber > 0 {
		ver = *in.ActiveVersionNumber
	}
	var pubAt *time.Time
	if status == "published" {
		pubAt = &now
	}

	expectedUpdatedAt, err := parseExpectedUpdatedAt(in.ExpectedUpdatedAt)
	if err != nil {
		return nil, err
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var existsUpdated time.Time
	err = tx.QueryRow(ctx, `SELECT updated_at FROM learn.articles WHERE slug = $1 AND deleted_at IS NULL FOR UPDATE`, slug).Scan(&existsUpdated)
	if err == nil && in.Create {
		return nil, ErrArticleConflict
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if err == nil && expectedUpdatedAt != nil && !existsUpdated.Equal(*expectedUpdatedAt) {
		return nil, ErrArticleConflict
	}
	if in.CreateNewVersion {
		if err := tx.QueryRow(ctx, `
			SELECT coalesce(max(version_seq), 0) + 1
			FROM learn.article_versions
			WHERE article_slug = $1
		`, slug).Scan(&ver); err != nil {
			return nil, err
		}
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = slug
	}
	var docID string
	if err := tx.QueryRow(ctx, `
		INSERT INTO learn.articles (
			is_public, slug, title, subtitle, category, difficulty, pattern,
			read_minutes, featured, is_bookmarked, status, summary, invariant,
			active_version_number, tags_json, article_json, review_notes,
			published_at, created_at, updated_at
		) VALUES (
			($4 = 'published'), $1, $2, $3, $5, $6, $7,
			$8, $9, $10, $4, $11, $12,
			$13, $14, $15, $16, $17, $18, $19
		)
		ON CONFLICT (slug) WHERE deleted_at IS NULL DO UPDATE SET
			title = EXCLUDED.title,
			subtitle = EXCLUDED.subtitle,
			status = EXCLUDED.status,
			is_public = (EXCLUDED.status = 'published'),
			category = EXCLUDED.category,
			difficulty = EXCLUDED.difficulty,
			pattern = EXCLUDED.pattern,
			read_minutes = EXCLUDED.read_minutes,
			featured = EXCLUDED.featured,
			is_bookmarked = EXCLUDED.is_bookmarked,
			summary = EXCLUDED.summary,
			invariant = EXCLUDED.invariant,
			active_version_number = EXCLUDED.active_version_number,
			tags_json = EXCLUDED.tags_json,
			article_json = EXCLUDED.article_json,
			review_notes = EXCLUDED.review_notes,
			published_at = coalesce(learn.articles.published_at, EXCLUDED.published_at),
			updated_at = EXCLUDED.updated_at
		RETURNING id
	`, slug, title, subtitle, status, category, strings.TrimSpace(in.Difficulty), pattern,
		readMinutes, featured, bookmarked, summary, invariant, ver, tags, body, notes, pubAt, now, now,
	).Scan(&docID); err != nil {
		return nil, err
	}

	verLabel := strings.TrimSpace(in.VersionLabel)
	if verLabel == "" {
		verLabel = fmt.Sprintf("v%d", ver)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO learn.article_versions (
			article_id, id, article_slug, version_seq, version_label, status, title, content, notes, created_at
		) VALUES ($10, $1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (article_slug, version_seq) DO UPDATE SET
			article_id = EXCLUDED.article_id,
			version_label = EXCLUDED.version_label,
			status = EXCLUDED.status,
			title = EXCLUDED.title,
			content = EXCLUDED.content,
			notes = EXCLUDED.notes
	`, fmt.Sprintf("%s:v%d", slug, ver), slug, ver, verLabel, status, title, body, notes, now, docID); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &ArticleRecord{
		Slug: slug, Title: title, Subtitle: subtitle, Status: status, Category: category,
		Difficulty: strings.TrimSpace(in.Difficulty), Pattern: pattern, ReadMinutes: readMinutes,
		Featured: featured, IsBookmarked: bookmarked, Summary: summary, Invariant: invariant,
		ActiveVersionNumber: ver, TagsJSON: tags, ArticleJSON: body, ReviewNotes: notes,
		PublishedAt: pubAt, Versions: []ArticleVersion{}, CreatedAt: now, UpdatedAt: now,
	}, nil
}

// PatchArticleStatus updates publish/review metadata on an existing article.
func PatchArticleStatus(ctx context.Context, pool *pgxpool.Pool, slug string, in StatusPatchInput) (*ArticleRecord, error) {
	if in.ActiveVersionNumber != nil && *in.ActiveVersionNumber < 1 {
		return nil, ErrInvalidArticleInput
	}
	expectedUpdatedAt, err := parseExpectedUpdatedAt(in.ExpectedUpdatedAt)
	if err != nil {
		return nil, err
	}
	status := normalizeStatus(in.Status)
	now := time.Now().UTC()
	var notes *string
	if in.ReviewNotes != nil {
		v := strings.TrimSpace(*in.ReviewNotes)
		notes = &v
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var existsUpdated time.Time
	err = tx.QueryRow(ctx, `SELECT updated_at FROM learn.articles WHERE slug = $1 AND deleted_at IS NULL FOR UPDATE`, slug).Scan(&existsUpdated)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrArticleNotFound
	}
	if err != nil {
		return nil, err
	}
	if expectedUpdatedAt != nil && !existsUpdated.Equal(*expectedUpdatedAt) {
		return nil, ErrArticleConflict
	}
	tag, err := tx.Exec(ctx, `
		UPDATE learn.articles
		SET status = $2,
		    is_public = ($2 = 'published'),
		    review_notes = coalesce($3, review_notes),
		    featured = coalesce($4, featured),
		    is_bookmarked = coalesce($5, is_bookmarked),
		    active_version_number = coalesce($6, active_version_number),
		    published_at = CASE WHEN $2 = 'published' THEN coalesce(published_at, $7) ELSE published_at END,
		    updated_at = $7
		WHERE slug = $1 AND deleted_at IS NULL
	`, slug, status, notes, in.Featured, in.IsBookmarked, in.ActiveVersionNumber, now)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrArticleNotFound
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	list, err := LoadAdminArticles(ctx, pool)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Slug == slug {
			return &list[i], nil
		}
	}
	return nil, ErrArticleNotFound
}

// DeleteArticle soft-deletes a learn.articles record.
func DeleteArticle(ctx context.Context, pool *pgxpool.Pool, slug string) error {
	now := time.Now().UTC()
	tag, err := pool.Exec(ctx, `
		UPDATE learn.articles
		SET deleted_at = $2, is_public = false, updated_at = $2
		WHERE slug = $1 AND deleted_at IS NULL
	`, slug, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrArticleNotFound
	}
	return nil
}

// SearchPublishedArticles searches public studio articles in learn.articles.
func SearchPublishedArticles(
	ctx context.Context,
	q database.DBTX,
	query, likePattern string,
	limit int,
	titlesOnly bool,
) ([]SearchHitRow, error) {
	rows, err := q.Query(ctx, `
		select 'article'::text as kind,
		       'knowledge'::text as category,
		       slug as id,
		       coalesce(nullif(title, ''), slug) as title,
		       case when $4::bool then '' else left(coalesce(nullif(summary, ''), nullif(subtitle, ''), 'article'), 120) end as subtitle,
		       ('/articles/' || slug) as url,
		       greatest(
		         similarity(coalesce(title, ''), $1::text),
		         case when title ilike $2 escape '\' then 0.66 else 0.44 end
		       )::float8 as score
		from learn.articles
		where is_public
		  and deleted_at is null
		  and status = 'published'
		  and nullif(slug, '') is not null
		  and (
		    title ilike $2 escape '\'
		    or summary ilike $2 escape '\'
		    or subtitle ilike $2 escape '\'
		  )
		order by 7 desc, 4 asc
		limit $3`, query, likePattern, limit, titlesOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SearchHitRow, 0, limit)
	for rows.Next() {
		var h SearchHitRow
		if err := rows.Scan(&h.Kind, &h.Category, &h.ID, &h.Title, &h.Subtitle, &h.URL, &h.Score); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

var bundledArticleSlugs = map[string]bool{
	"why-you-remember-the-road":      true,
	"how-a-memory-is-made":           true,
	"recognition-is-not-recall":      true,
	"your-mind-is-a-map":             true,
	"the-map-is-not-only-for-places": true,
	"engineering-memory-scenes":      true,
	"choose-your-first-palace":       true,
	"the-encoding-grammar":           true,
	"walking-the-route-again":        true,
	"learning-by-moving":             true,
	"palaces-for-abstract-material":  true,
	"the-neuron-that-was-not-alive":  true,
	"the-perceptron-and-the-line":    true,
	"two-winters":                    true,
	"who-is-to-blame":                true,
	"why-2012":                       true,
	"attention-is-a-memory-machine":  true,
	"anomaly-detection-mathematics":  true,
	"two-sum-complement-lens":        true,
	"two-sum-sorted-pincer":          true,
	"three-sum-sort-pin-squeeze":     true,
	"bfs-wavefront-invariant":        true,
}

// IsBundledArticle reports whether slug belongs to a compiled built-in article.
func IsBundledArticle(slug string) bool {
	return bundledArticleSlugs[slug]
}

// ArticleStatus returns the live studio status for slug from learn.articles.
func ArticleStatus(ctx context.Context, q database.DBTX, slug string) (string, bool, error) {
	if q == nil {
		return "", false, nil
	}
	var status string
	err := q.QueryRow(ctx,
		`select status from learn.articles where slug = $1 and deleted_at is null`,
		slug,
	).Scan(&status)
	if database.IsNoRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return status, true, nil
}

