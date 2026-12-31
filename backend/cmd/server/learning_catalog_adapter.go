package main

import (
	"context"

	"github.com/LinearBits/linear-learn/internal/domains/learning/content"
	"github.com/LinearBits/linear-learn/internal/domains/learning/learning"
	"github.com/LinearBits/linear-learn/internal/platform/database"
)

type learningCatalogAdapter struct{ repo *content.Repository }

func (a learningCatalogAdapter) ProblemAliasIDsByItems(ctx context.Context, itemIDs []string) (map[string][]string, error) {
	return a.repo.ProblemAliasIDsByItems(ctx, itemIDs)
}

func (a learningCatalogAdapter) ProblemActiveAliasIDs(ctx context.Context, ref string) ([]string, error) {
	return a.repo.ProblemActiveAliasIDs(ctx, ref)
}

func (a learningCatalogAdapter) ProblemItemIDsByRef(ctx context.Context, problemID, itemID string) ([]string, error) {
	return a.repo.ProblemItemIDsByRef(ctx, problemID, itemID)
}

func (a learningCatalogAdapter) ItemVersionsAndCourses(ctx context.Context, itemIDs []string) (map[string]learning.ItemVersionCourseInfo, error) {
	rows, err := a.repo.ItemVersionsAndCourses(ctx, itemIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]learning.ItemVersionCourseInfo, len(rows))
	for k, v := range rows {
		out[k] = learning.ItemVersionCourseInfo{ContentVersion: v.ContentVersion, CourseID: v.CourseID}
	}
	return out, nil
}

func (a learningCatalogAdapter) PublishedReadingIDs(ctx context.Context, itemIDs []string) (map[string]struct{}, error) {
	return a.repo.PublishedReadingIDs(ctx, itemIDs)
}

func (a learningCatalogAdapter) PublishedReadingIDsAll(ctx context.Context, q database.DBTX) ([]string, error) {
	return a.repo.PublishedReadingIDsAll(ctx, q)
}

func (a learningCatalogAdapter) PublishedCatalogItemIDs(ctx context.Context, itemIDs []string) (map[string]struct{}, error) {
	return a.repo.PublishedCatalogItemIDs(ctx, itemIDs)
}

func (a learningCatalogAdapter) ReviewGradeEligibleProblem(ctx context.Context, problemID string) (bool, error) {
	return a.repo.ReviewGradeEligibleProblem(ctx, problemID)
}

func (a learningCatalogAdapter) ProblemRevision(ctx context.Context, problemID string) (string, error) {
	return a.repo.ProblemRevision(ctx, problemID)
}

func (a learningCatalogAdapter) MemoryRoomSpecMetadata(ctx context.Context, itemID string) (*learning.MemoryRoomSpecInfo, error) {
	m, err := a.repo.MemoryRoomSpecMetadata(ctx, itemID)
	if err != nil || m == nil {
		return nil, err
	}
	return &learning.MemoryRoomSpecInfo{CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt, SourceDigest: m.SourceDigest}, nil
}

func (a learningCatalogAdapter) KnownProblemPlugins(ctx context.Context, ids []string) (map[string]bool, error) {
	return a.repo.KnownProblemPlugins(ctx, ids)
}

func (a learningCatalogAdapter) PrimaryTagsByProblemIDs(ctx context.Context, problemIDs []string) (map[string]string, error) {
	return a.repo.PrimaryTagsByProblemIDs(ctx, problemIDs)
}

func (a learningCatalogAdapter) PrereqEdges(ctx context.Context) ([]learning.PrereqEdge, error) {
	rows, err := a.repo.PrereqEdges(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]learning.PrereqEdge, len(rows))
	for i, e := range rows {
		out[i] = learning.PrereqEdge{ItemID: e.ItemID, PrereqID: e.PrereqID}
	}
	return out, nil
}

func (a learningCatalogAdapter) PublishedProblemItemMap(ctx context.Context) (map[string]string, error) {
	return a.repo.PublishedProblemItemMap(ctx)
}

func (a learningCatalogAdapter) TypeAlongItemRequirements(ctx context.Context, itemIDs []string) (map[string]bool, error) {
	return a.repo.TypeAlongItemRequirements(ctx, itemIDs)
}

func (a learningCatalogAdapter) CourseEvidenceCatalogItems(ctx context.Context, q database.DBTX, courseID string) ([]learning.CourseEvidenceItemMeta, error) {
	rows, err := a.repo.CourseEvidenceCatalogItems(ctx, q, courseID)
	if err != nil {
		return nil, err
	}
	out := make([]learning.CourseEvidenceItemMeta, len(rows))
	for i, r := range rows {
		out[i] = learning.CourseEvidenceItemMeta{
			CourseID: r.CourseID, ItemID: r.ItemID, Kind: r.Kind,
			ContentVersion: r.ContentVersion, PassPct: r.PassPct,
			ProblemKey: r.ProblemKey, PluginKey: r.PluginKey,
		}
	}
	return out, nil
}

func (a learningCatalogAdapter) ItemToProblemMap(ctx context.Context, q database.DBTX) (map[string]string, error) {
	return a.repo.ItemToProblemMap(ctx, q)
}

func (a learningCatalogAdapter) RewardTopicProblemsList(ctx context.Context, q database.DBTX) ([]learning.RewardTopicProblemsMeta, error) {
	rows, err := a.repo.RewardTopicProblemsList(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]learning.RewardTopicProblemsMeta, len(rows))
	for i, t := range rows {
		items := make([]learning.RewardTopicProblemMeta, len(t.Items))
		for j, it := range t.Items {
			items[j] = learning.RewardTopicProblemMeta{
				ItemID: it.ItemID, ProblemKey: it.ProblemKey, ContentVersion: it.ContentVersion,
			}
		}
		out[i] = learning.RewardTopicProblemsMeta{TopicID: t.TopicID, Items: items}
	}
	return out, nil
}

func (a learningCatalogAdapter) DailyCandidatePool(ctx context.Context, useCurated bool, curated []string, perTopic int) ([]learning.DailyPoolCandidate, error) {
	rows, err := a.repo.DailyCandidatePool(ctx, useCurated, curated, perTopic)
	if err != nil {
		return nil, err
	}
	out := make([]learning.DailyPoolCandidate, len(rows))
	for i, r := range rows {
		out[i] = learning.DailyPoolCandidate{
			ItemID: r.ItemID, ProblemID: r.ProblemID, TopicID: r.TopicID, CourseID: r.CourseID,
		}
	}
	return out, nil
}

func (a learningCatalogAdapter) LiveProblemPlacements(ctx context.Context, problemIDs []string) (map[string][]string, error) {
	return a.repo.LiveProblemPlacements(ctx, problemIDs)
}

func (a learningCatalogAdapter) ListEmbeddingSourceRows(ctx context.Context, limit int, activeModel string) ([]learning.CatalogEmbeddingSource, error) {
	rows, err := a.repo.ListEmbeddingSourceRows(ctx, limit, activeModel)
	if err != nil {
		return nil, err
	}
	out := make([]learning.CatalogEmbeddingSource, len(rows))
	for i, r := range rows {
		out[i] = learning.CatalogEmbeddingSource{
			ID: r.ID, Title: r.Title, Summary: r.Summary,
			Objectives: r.Objectives, Skills: r.Skills, Version: r.Version,
		}
	}
	return out, nil
}

func (a learningCatalogAdapter) MarkEmbeddingSkipped(ctx context.Context, ids, versions []string) (int64, error) {
	return a.repo.MarkEmbeddingSkipped(ctx, ids, versions)
}

func (a learningCatalogAdapter) ListEmbeddedItemRows(ctx context.Context, limit int, retiredPattern string) ([]learning.ItemEmbedded, error) {
	rows, err := a.repo.ListEmbeddedItemRows(ctx, limit, retiredPattern)
	if err != nil {
		return nil, err
	}
	out := make([]learning.ItemEmbedded, len(rows))
	for i, r := range rows {
		out[i] = learning.ItemEmbedded{
			ID: r.ID, Title: r.Title, TopicID: r.TopicID,
			SkillIDs: r.SkillIDs, Embedding: r.Embedding, Model: r.Model,
		}
	}
	return out, nil
}

func (a learningCatalogAdapter) ListSimilarItemsByVector(
	ctx context.Context, queryVec []float64, excludeID string, limit int, retiredPattern string,
) ([]learning.VectorSimilarHit, error) {
	rows, err := a.repo.ListSimilarItemsByVector(ctx, queryVec, excludeID, limit, retiredPattern)
	if err != nil {
		return nil, err
	}
	out := make([]learning.VectorSimilarHit, len(rows))
	for i, r := range rows {
		out[i] = learning.VectorSimilarHit{
			ID: r.ID, Title: r.Title, TopicID: r.TopicID, Model: r.Model, Score: r.Score,
		}
	}
	return out, nil
}

func (a learningCatalogAdapter) PublishedEmbeddingItemIDs(ctx context.Context, itemIDs []string) (map[string]struct{}, error) {
	return a.repo.PublishedEmbeddingItemIDs(ctx, itemIDs)
}

func (a learningCatalogAdapter) SaveItemEmbedding(ctx context.Context, w learning.CatalogEmbeddingWrite, model string) (bool, error) {
	return a.repo.SaveItemEmbedding(ctx, content.EmbeddingWrite{ItemID: w.ItemID, Version: w.Version, Embedding: w.Embedding}, model)
}

func (a learningCatalogAdapter) SaveItemEmbeddingsBatch(ctx context.Context, ws []learning.CatalogEmbeddingWrite, model string) ([]bool, bool, error) {
	in := make([]content.EmbeddingWrite, len(ws))
	for i, w := range ws {
		in[i] = content.EmbeddingWrite{ItemID: w.ItemID, Version: w.Version, Embedding: w.Embedding}
	}
	return a.repo.SaveItemEmbeddingsBatch(ctx, in, model)
}
