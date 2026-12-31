package main

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/LinearBits/linear-learn/internal/domains/learning/certifications"
	contentsqlc "github.com/LinearBits/linear-learn/internal/domains/learning/content/sqlcgen"
	"github.com/LinearBits/linear-learn/internal/domains/learning/content"
	"github.com/LinearBits/linear-learn/internal/domains/learning/credential"
	"github.com/LinearBits/linear-learn/internal/domains/learning/learning"
	learningsqlc "github.com/LinearBits/linear-learn/internal/domains/learning/learning/sqlcgen"
	"github.com/LinearBits/linear-learn/internal/domains/learning/prep"
	"github.com/LinearBits/linear-learn/internal/platform/database"
	"github.com/LinearBits/linear-learn/internal/platform/identitykit"
	"github.com/LinearBits/linear-bits/shared/mail"
	"github.com/LinearBits/linear-bits/shared/safe"
)

const (
	generatorDueReviewLimit     = 200
	generatorDueReviewScanLimit = 5000
	generatorMasteryLimit       = 200
)

var errSessionGeneratorUnavailable = errors.New("session generator dependencies unavailable")

type generatorCatalog interface {
	ListSessionCandidateItems(ctx context.Context, courseIDs []string) ([]contentsqlc.ListSessionCandidateItemsRow, error)
	ListSessionProblemProgress(ctx context.Context, profileID pgtype.UUID) ([]learningsqlc.ListSessionProblemProgressRow, error)
}

type generatorSignals interface {
	ListDueReviews(ctx context.Context, ownerID string, at time.Time, limit int) ([]learning.ReviewCardDTO, error)
	SkillMastery(ctx context.Context, ownerID string, limit int) ([]learning.SkillMasteryStat, error)
}

type generatorCatalogAdapter struct {
	content  *content.Repository
	learning *learning.Repository
}

func (a generatorCatalogAdapter) ListSessionCandidateItems(ctx context.Context, courseIDs []string) ([]contentsqlc.ListSessionCandidateItemsRow, error) {
	return a.content.ListSessionCandidateItems(ctx, courseIDs)
}

func (a generatorCatalogAdapter) ListSessionProblemProgress(ctx context.Context, profileID pgtype.UUID) ([]learningsqlc.ListSessionProblemProgressRow, error) {
	return a.learning.ListSessionProblemProgress(ctx, profileID)
}

type sessionGenerator struct {
	catalog generatorCatalog
	signals generatorSignals
}

func newSessionGenerator(catalog generatorCatalog, signals generatorSignals) *sessionGenerator {
	return &sessionGenerator{catalog: catalog, signals: signals}
}

func (g *sessionGenerator) GenerateDraft(
	ctx context.Context,
	ownerID string,
	req prep.GenerateSessionRequest,
) (*learning.SessionDraft, error) {
	if g == nil || g.catalog == nil || g.signals == nil {
		return nil, errSessionGeneratorUnavailable
	}
	uid, err := database.ParseUUID(ownerID)
	if err != nil {
		return nil, err
	}
	var (
		rows         []contentsqlc.ListSessionCandidateItemsRow
		progressRows []learningsqlc.ListSessionProblemProgressRow
		dueCards     []learning.ReviewCardDTO
		masteryStats []learning.SkillMasteryStat
	)
	reads, _ := safe.NewErrGroup(ctx)
	reads.Go("prep.candidates", func(readCtx context.Context) (err error) {
		rows, err = g.catalog.ListSessionCandidateItems(readCtx, nil)
		return err
	})
	reads.Go("prep.progress", func(readCtx context.Context) (err error) {
		progressRows, err = g.catalog.ListSessionProblemProgress(readCtx, uid)
		return err
	})
	if req.IncludeDueReviews {
		reads.Go("prep.due_reviews", func(readCtx context.Context) (err error) {
			dueCards, err = g.signals.ListDueReviews(readCtx, ownerID, req.Now, generatorDueReviewLimit)
			return err
		})
	}
	reads.Go("prep.mastery", func(readCtx context.Context) (err error) {
		masteryStats, err = g.signals.SkillMastery(readCtx, ownerID, generatorMasteryLimit)
		return err
	})
	if err := reads.Wait(); err != nil {
		return nil, err
	}

	itemIDsForAccess := make([]string, 0, len(rows))
	for _, row := range rows {
		itemIDsForAccess = append(itemIDsForAccess, row.ID)
	}
	lockedItems := map[string]bool{}
	accessChecked := req.ItemsLocked != nil
	if req.ItemsLocked != nil {
		lockedItems = req.ItemsLocked(itemIDsForAccess)
	}

	masteredProblems := make(map[string]bool, len(progressRows))
	for _, row := range progressRows {
		if row.Mastered {
			masteredProblems[row.ProblemID] = true
		}
	}

	pool := make([]learning.SessionCandidate, 0, len(rows))
	poolCandidates := make(map[string]bool, len(rows))
	poolSkills := map[string]bool{}
	poolItemIDs := make(map[string]bool, len(rows))
	itemIDByProblemID := make(map[string]string, len(rows))
	masteredItems := make(map[string]bool, len(masteredProblems))
	for _, row := range rows {
		if row.ProblemID != "" && masteredProblems[row.ProblemID] {
			masteredItems[row.ID] = true
		}
		if req.Difficulty != "" && row.Difficulty != req.Difficulty {
			continue
		}
		poolItemIDs[row.ID] = true
		if row.ProblemID != "" {
			if _, exists := itemIDByProblemID[row.ProblemID]; !exists {
				itemIDByProblemID[row.ProblemID] = row.ID
			}
		}
	}
	for i, row := range rows {
		if req.Difficulty != "" && row.Difficulty != req.Difficulty {
			continue
		}
		prereqs := make([]string, 0, len(row.Prereqs))
		for _, prereq := range row.Prereqs {
			if !masteredProblems[prereq] && !masteredItems[prereq] {
				prereqs = append(prereqs, prereq)
			}
		}
		var estimated *float64
		if row.EstimatedMinutes >= 1 {
			minutes := float64(row.EstimatedMinutes)
			estimated = &minutes
		}
		category := learning.SessionSourceToGroup[row.CourseID]
		if category == "" {
			category = row.CourseID
		}
		if accessChecked {
			locked, known := lockedItems[row.ID]
			if !known || locked {
				continue
			}
		}
		poolCandidates[row.ID] = true
		pool = append(pool, learning.SessionCandidate{
			ItemID:           row.ID,
			CategoryID:       category,
			Difficulty:       row.Difficulty,
			EstimatedMinutes: estimated,
			SkillIDs:         row.SkillIds,
			PrereqItemIDs:    prereqs,
			SortOrder:        i,
		})
		for _, skillID := range row.SkillIds {
			poolSkills[skillID] = true
		}
	}

	dueItemID := func(card learning.ReviewCardDTO) string {
		itemID := itemIDByProblemID[card.ProblemID]
		if itemID == "" && poolItemIDs[card.ProblemID] {
			itemID = card.ProblemID
		}
		return itemID
	}
	usableDue := func(cards []learning.ReviewCardDTO) int {
		seen := map[string]bool{}
		for _, card := range cards {
			if itemID := dueItemID(card); poolCandidates[itemID] {
				seen[itemID] = true
			}
		}
		return len(seen)
	}
	for scan := generatorDueReviewLimit; req.IncludeDueReviews && len(dueCards) >= scan &&
		scan < generatorDueReviewScanLimit && usableDue(dueCards) < generatorDueReviewLimit; {
		scan = min(scan*2, generatorDueReviewScanLimit)
		if dueCards, err = g.signals.ListDueReviews(ctx, ownerID, req.Now, scan); err != nil {
			return nil, err
		}
	}

	dueIDs := make([]string, 0, len(dueCards))
	seenDue := make(map[string]bool, len(dueCards))
	for _, card := range dueCards {
		itemID := dueItemID(card)
		if itemID != "" && !seenDue[itemID] {
			dueIDs = append(dueIDs, itemID)
			seenDue[itemID] = true
		}
	}
	masteryBySkill := make(map[string]int, len(masteryStats))
	for _, stat := range masteryStats {
		if poolSkills[stat.SkillID] {
			masteryBySkill[stat.SkillID] = stat.MasteryPct
		}
	}
	progress := make(map[string]learning.SessionItemProgress, len(progressRows))
	for _, row := range progressRows {
		var lastAttemptAt *int64
		if row.LastAttemptAt.Valid {
			ms := row.LastAttemptAt.Time.UnixMilli()
			lastAttemptAt = &ms
		}
		lastCorrect := row.RunPassed
		if row.RunPassed && row.RunPassedAt.Valid {
			ms := row.RunPassedAt.Time.UnixMilli()
			lastAttemptAt = &ms
		}
		itemID := itemIDByProblemID[row.ProblemID]
		if itemID == "" && poolItemIDs[row.ProblemID] {
			itemID = row.ProblemID
		}
		if itemID == "" {
			continue
		}
		next := learning.SessionItemProgress{
			Attempts:      int(row.Attempts),
			Mastered:      row.Mastered && !req.IncludeMastered,
			LastAttemptAt: lastAttemptAt,
			LastCorrect:   &lastCorrect,
		}
		if prev, ok := progress[itemID]; ok {
			next = mergeSessionItemProgress(prev, next)
		}
		progress[itemID] = next
	}

	draft := learning.GenerateSession(learning.SessionRequest{
		BudgetMinutes:   req.BudgetMinutes,
		FocusCategories: req.FocusCategories,
		Seed:            req.Seed,
		Now:             req.Now.UnixMilli(),
	}, learning.SessionSignals{
		DueReviewItemIDs: dueIDs,
		MasteryBySkill:   masteryBySkill,
		ProgressByItem:   progress,
	}, pool, nil)
	return &draft, nil
}

func mergeSessionItemProgress(a, b learning.SessionItemProgress) learning.SessionItemProgress {
	out := learning.SessionItemProgress{
		Attempts:      max(a.Attempts, b.Attempts),
		Mastered:      a.Mastered || b.Mastered,
		LastAttemptAt: a.LastAttemptAt,
	}
	if b.LastAttemptAt != nil && (a.LastAttemptAt == nil || *b.LastAttemptAt > *a.LastAttemptAt) {
		out.LastAttemptAt = b.LastAttemptAt
	}
	passed := (a.LastCorrect != nil && *a.LastCorrect) || (b.LastCorrect != nil && *b.LastCorrect)
	out.LastCorrect = &passed
	return out
}

type contentStore struct {
	*content.Repository
	solutionViews *learning.Repository
}

func (s contentStore) RecordSolutionView(ctx context.Context, profileID, problemID, itemID string) error {
	return s.solutionViews.RecordSolutionView(ctx, profileID, problemID, itemID)
}

func (s contentStore) RecordPracticeAnswer(ctx context.Context, profileID string, a content.PracticeAnswer) (bool, error) {
	return s.solutionViews.RecordPracticeAnswer(ctx, profileID, learning.PracticeAnswer(a))
}

type courseEvidenceAdapter struct{ repo *learning.Repository }

func (a courseEvidenceAdapter) CourseEvidence(ctx context.Context, profileID, courseID string) (credential.CourseEvidence, error) {
	ev, err := a.repo.CourseEvidence(ctx, profileID, courseID)
	if err != nil {
		return credential.CourseEvidence{}, err
	}
	out := credential.CourseEvidence{
		CourseID: ev.CourseID, Complete: ev.Complete, CompletedAt: ev.CompletedAt,
		Items: make([]credential.CourseEvidenceItem, len(ev.Items)),
	}
	for i, item := range ev.Items {
		out.Items[i] = credential.CourseEvidenceItem{
			ItemID: item.ItemID, Kind: item.Kind, ContentVersion: item.ContentVersion,
			EvidenceVersion: item.EvidenceVersion, Complete: item.Complete, Assisted: item.Assisted,
		}
	}
	return out, nil
}

type credentialStore struct {
	*credential.Repository
	courseEvidenceAdapter
}

type certEvidenceAdapter struct{ repo *learning.Repository }

func (a certEvidenceAdapter) StandingEvidence(ctx context.Context, ownerID string, now time.Time) (certifications.Evidence, error) {
	rew, err := a.repo.RewardEvidence(ctx, ownerID, now)
	return certifications.Evidence{
		ProblemsSolved:   rew.AttestedSolves,
		CoursesCompleted: rew.CoursesCompleted,
		BestDayStreak:    rew.BestStudyDayStreak,
		DailyChallenges:  rew.DailyCompletions,
		ReviewReps:       rew.ReviewReps,
	}, err
}

type certMinterAdapter struct{ handler *credential.Handler }

func (a certMinterAdapter) IssuanceAvailable() (int, string) {
	return a.handler.IssuanceAvailable()
}

func (a certMinterAdapter) HeldCertification(ctx context.Context, holderProfileID, certificationID, rulesVersion string) (any, string, bool, error) {
	cred, held, err := a.handler.HeldCertification(ctx, holderProfileID, certificationID, rulesVersion)
	if err != nil || !held || cred == nil {
		return nil, "", held, err
	}
	return cred, cred.Status, true, nil
}

func (a certMinterAdapter) IssueCertification(ctx context.Context, holderProfileID string, in certifications.ClaimEvidence) (any, int, string) {
	return a.handler.IssueCertification(ctx, holderProfileID, credential.CertificationEvidenceInput{
		CertificationID:  in.CertificationID,
		RulesVersion:     in.RulesVersion,
		ProblemsSolved:   in.ProblemsSolved,
		CoursesCompleted: in.CoursesCompleted,
		BestDayStreak:    in.BestDayStreak,
		DailyChallenges:  in.DailyChallenges,
		ReviewReps:       in.ReviewReps,
	})
}

type contentGradeKeyBridge struct {
	Loader *content.GradeKeyLoader
}

func (b contentGradeKeyBridge) LoadPublishedGradeKey(ctx context.Context, p *identitykit.Profile, id string) (*learning.CheckpointGradeKey, error) {
	if b.Loader == nil {
		return nil, nil
	}
	key, err := b.Loader.LoadPublishedGradeKey(ctx, p, id)
	if err != nil {
		if errors.Is(err, content.ErrGradeKeyLocked) {
			return nil, learning.ErrCheckpointLocked
		}
		return nil, err
	}
	if key == nil {
		return nil, nil
	}
	return &learning.CheckpointGradeKey{
		ID:                      key.ID,
		PassPct:                 key.PassPct,
		ContentVersion:          key.ContentVersion,
		CorrectChoiceByQuestion: key.CorrectChoiceByQuestion,
		QuestionIDs:             key.QuestionIDs,
		DrawQuestionIDs:         key.DrawQuestionIDs,
		ChoiceIDsByQuestion:     key.ChoiceIDsByQuestion,
	}, nil
}

type courseProgressMigratorAdapter struct{}

func (courseProgressMigratorAdapter) MoveCourseProgressTx(
	ctx context.Context, tx pgx.Tx,
	previous, current, draftPrevious, draftCurrent []string,
	sourceCourseID, targetCourseID string,
) error {
	return learning.MoveCourseProgressTx(ctx, tx, previous, current, draftPrevious, draftCurrent, sourceCourseID, targetCourseID)
}

func (courseProgressMigratorAdapter) RenameCourseItemsTx(
	ctx context.Context, tx pgx.Tx,
	previous, current, draftPrevious, draftCurrent []string,
	courseID string,
) error {
	return learning.RenameCourseItemsTx(ctx, tx, previous, current, draftPrevious, draftCurrent, courseID)
}

type learningMailAdapter struct{ svc *mail.Service }

func (a learningMailAdapter) Available() bool { return a.svc != nil && a.svc.Available() }

func (a learningMailAdapter) SendNotification(ctx context.Context, to string, data learning.WalletMail) error {
	if a.svc == nil {
		return nil
	}
	actionURL, actionText := data.ActionURL, data.ActionText
	if actionURL == "" {
		if base := a.svc.AppBaseURL(); base != "" {
			actionURL, actionText = base+mail.WithCampaign("/pricing", mail.EmailDripCampaign), "See Pro"
		}
	}
	return a.svc.SendNotification(ctx, to, mail.NotificationData{
		Label:          "Learn",
		Title:          data.Title,
		Message:        data.Message,
		ActionURL:      actionURL,
		ActionText:     actionText,
		UnsubscribeURL: data.UnsubscribeURL,
	})
}

type dripMailAdapter struct{ svc *mail.Service }

func (a dripMailAdapter) Available() bool   { return a.svc != nil && a.svc.Available() }
func (a dripMailAdapter) AppBaseURL() string {
	if a.svc == nil {
		return ""
	}
	return a.svc.AppBaseURL()
}
func (a dripMailAdapter) SendNotification(ctx context.Context, to, title, message, actionURL, actionText, unsubscribeURL string) error {
	if a.svc == nil {
		return nil
	}
	return a.svc.SendNotification(ctx, to, mail.NotificationData{
		Label:          "Learn",
		Title:          title,
		Message:        message,
		ActionURL:      actionURL,
		ActionText:     actionText,
		UnsubscribeURL: unsubscribeURL,
	})
}
