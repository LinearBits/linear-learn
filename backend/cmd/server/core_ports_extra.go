package main

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/LinearBits/linear-bits/shared/learncontract"
	"github.com/LinearBits/linear-learn/internal/domains/learning/content"
	"github.com/LinearBits/linear-learn/internal/domains/learning/credential"
	"github.com/LinearBits/linear-learn/internal/domains/learning/games"
	"github.com/LinearBits/linear-learn/internal/domains/learning/learndrip"
	"github.com/LinearBits/linear-learn/internal/domains/learning/learning"
	"github.com/LinearBits/linear-learn/internal/domains/learning/orbit"
	"github.com/LinearBits/linear-learn/internal/domains/learning/reminders"
	"github.com/LinearBits/linear-learn/internal/platform/aikit"
	"github.com/LinearBits/linear-learn/internal/platform/identitykit"
)

func advisoryLockProfileTx(ctx context.Context, tx pgx.Tx, id string) error {
	_, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended('learn:profile:' || $1, 0))`, id)
	return err
}

// --- articles.AuditLogger ---

func (c *corePorts) RecordAudit(ctx context.Context, actor *identitykit.Profile, _ *http.Request, action, recordID, summary string) {
	if c == nil || c.client == nil || actor == nil {
		return
	}
	_ = c.client.RecordAudit(ctx, learncontract.AuditEntry{
		ActorProfileID: actor.ID,
		ActorRole:      actor.AdminRole,
		Action:         action,
		ResourceType:   "article",
		ResourceID:     recordID,
		Summary:        summary,
	})
}

// --- content.ProblemPaywallWriter ---

func (c *corePorts) EnsureProblemPlanPaywallTx(ctx context.Context, _ pgx.Tx, problemID string) error {
	return c.client.EnsureProblemPlanPaywall(ctx, problemID)
}

func (c *corePorts) DeleteProblemPlanPaywallTx(ctx context.Context, _ pgx.Tx, problemID string) error {
	return c.client.DeleteProblemPlanPaywall(ctx, problemID)
}

// --- games.ProfileLookup ---

func (c *corePorts) ProfileAnonymousStatus(ctx context.Context, id string) (bool, bool, error) {
	return c.client.ProfileAnonymousStatus(ctx, id)
}

func (c *corePorts) LeaderboardProfilesByIDs(ctx context.Context, ids []string) (map[string]games.LeaderboardProfile, error) {
	ident, err := c.client.IdentitySummariesByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	rewards, err := learning.RewardBalancesByIDs(ctx, c.db.Pool(), ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]games.LeaderboardProfile, len(ident))
	for id, row := range ident {
		rw := rewards[id]
		out[id] = games.LeaderboardProfile{
			ID:          row.ID,
			DisplayName: row.DisplayName,
			AvatarSeed:  row.AvatarSeed,
			Level:       rw.Level,
			XP:          int64(rw.XP),
		}
	}
	return out, nil
}

// --- learning.ProfilePort, AuthIdentityPort, DripPreferencePort, BillingPort, Metrics ---

type learningPortsAdapter struct {
	c *corePorts
}

var (
	_ learning.ProfilePort           = learningPortsAdapter{}
	_ learning.AuthIdentityPort      = learningPortsAdapter{}
	_ learning.DripPreferencePort    = learningPortsAdapter{}
	_ learning.BillingPort           = learningPortsAdapter{}
	_ learning.FeedbackMetricsPort   = learningPortsAdapter{}
	_ learning.ClientErrorMetricsPort = learningPortsAdapter{}
	_ learning.LearningAIProfileStore = learningPortsAdapter{}
)

func (a learningPortsAdapter) LockProfileIDTx(ctx context.Context, tx pgx.Tx, id string) (bool, error) {
	if err := advisoryLockProfileTx(ctx, tx, id); err != nil {
		return false, err
	}
	return true, nil
}

func (a learningPortsAdapter) ListEligibleEducators(ctx context.Context, learnerID string, limit int) ([]learning.CoachingProfileInfo, error) {
	rows, err := a.c.client.ListEligibleEducators(ctx, learnerID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]learning.CoachingProfileInfo, len(rows))
	for i, r := range rows {
		out[i] = learning.CoachingProfileInfo{ID: r.ID, DisplayName: r.DisplayName, IsAnonymous: r.IsAnonymous}
	}
	return out, nil
}

func (a learningPortsAdapter) EligibleEducator(ctx context.Context, educatorID string) (learning.CoachingProfileInfo, bool, error) {
	p, ok, err := a.c.client.EligibleEducator(ctx, educatorID)
	return learning.CoachingProfileInfo{ID: p.ID, DisplayName: p.DisplayName, IsAnonymous: p.IsAnonymous}, ok, err
}

func (a learningPortsAdapter) NonAnonymousProfileExists(ctx context.Context, id string) (bool, error) {
	return a.c.client.NonAnonymousProfileExists(ctx, id)
}

func (a learningPortsAdapter) CoachingProfilesByIDs(ctx context.Context, ids []string) (map[string]learning.CoachingProfileInfo, error) {
	rows, err := a.c.client.CoachingProfilesByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]learning.CoachingProfileInfo, len(rows))
	for k, r := range rows {
		out[k] = learning.CoachingProfileInfo{ID: r.ID, DisplayName: r.DisplayName, IsAnonymous: r.IsAnonymous}
	}
	return out, nil
}

func (a learningPortsAdapter) MLProfileRowsByIDs(ctx context.Context, ids []string) (map[string]learning.MLProfileInfo, error) {
	rows, err := a.c.client.MLProfileRowsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]learning.MLProfileInfo, len(rows))
	for k, r := range rows {
		out[k] = learning.MLProfileInfo{
			ID: r.ID, DisplayName: r.DisplayName, Email: r.Email, CreatedAt: r.CreatedAt,
			IsAnonymous: r.IsAnonymous, IsTest: r.IsTest, IsAdmin: r.IsAdmin, AdminRole: r.AdminRole,
		}
	}
	return out, nil
}

func (a learningPortsAdapter) MLRecentCreatedProfiles(ctx context.Context, since, asOf time.Time) (map[string]time.Time, error) {
	return a.c.client.MLRecentCreatedProfiles(ctx, since, asOf)
}

func (a learningPortsAdapter) MLDailySignupCounts(ctx context.Context, from, to time.Time) (map[string]float64, error) {
	return a.c.client.MLDailySignupCounts(ctx, from, to)
}

func (a learningPortsAdapter) WalletProfileByID(ctx context.Context, id string) (*learning.WalletProfileInfo, error) {
	p, err := a.c.client.WalletProfileByID(ctx, id)
	if err != nil || p == nil {
		return nil, err
	}
	return &learning.WalletProfileInfo{
		Email: p.Email, EmailVerifiedAt: p.EmailVerifiedAt, IsAnonymous: p.IsAnonymous, AccountStatus: p.AccountStatus,
	}, nil
}

func (a learningPortsAdapter) HasVerifiedEmailIdentity(ctx context.Context, profileID, email string) (bool, error) {
	return a.c.client.HasVerifiedEmailIdentity(ctx, profileID, email)
}

func (a learningPortsAdapter) EnsureUnsubscribeToken(ctx context.Context, profileID, proposedToken string) (string, bool, error) {
	return learndrip.EnsureUnsubscribeToken(ctx, a.c.db.Pool(), profileID, proposedToken)
}

func (a learningPortsAdapter) PaywalledRefs(ctx context.Context, itemIDs, topicIDs, courseIDs, problemIDs []string) (map[string]bool, error) {
	return a.c.client.PaywalledRefs(ctx, itemIDs, topicIDs, courseIDs, problemIDs)
}

func (a learningPortsAdapter) MLAccountBillingSignals(ctx context.Context, profileIDs []string, asOf time.Time) (map[string]learning.BillingMLSignal, error) {
	rows, err := a.c.client.MLAccountBillingSignals(ctx, profileIDs, asOf)
	if err != nil {
		return nil, err
	}
	out := make(map[string]learning.BillingMLSignal, len(rows))
	for k, r := range rows {
		out[k] = learning.BillingMLSignal{
			IsYearly: r.IsYearly, CancelAtPeriodEnd: r.CancelAtPeriodEnd, SubscriptionState: r.SubscriptionState,
		}
	}
	return out, nil
}

func (a learningPortsAdapter) MLPayingCohortCandidateIDs(ctx context.Context, asOf time.Time, limit int) ([]string, error) {
	return a.c.client.MLPayingCohortCandidateIDs(ctx, asOf, limit)
}

func (a learningPortsAdapter) DailyProductFeedbackCounts(ctx context.Context, from, to time.Time) (map[string]float64, error) {
	return a.c.client.DailyProductFeedbackCounts(ctx, from, to)
}

func (a learningPortsAdapter) ProductFeedbackCountsByProfiles(ctx context.Context, profileIDs []string, since, asOf time.Time) (map[string]int, error) {
	return a.c.client.ProductFeedbackCountsByProfiles(ctx, profileIDs, since, asOf)
}

func (a learningPortsAdapter) DailyCounts(ctx context.Context, from, to time.Time) (map[string]float64, error) {
	return a.c.client.DailyClientErrorCounts(ctx, from, to)
}

func (a learningPortsAdapter) GetOpenAIKeyForProfile(ctx context.Context, profileID string) (string, bool, error) {
	cred, configured, err := a.c.client.ResolveBYOKProvider(ctx, profileID, "", "openai")
	if err != nil || !configured {
		return "", false, err
	}
	return cred.APIKey, cred.HasAPIKey, nil
}

func (a learningPortsAdapter) GetActiveAIProviderForProfile(ctx context.Context, profileID string) (aikit.AIProviderCredential, bool, error) {
	cred, configured, err := a.c.client.ResolveBYOKProvider(ctx, profileID, "", "")
	if err != nil || !configured {
		return aikit.AIProviderCredential{}, false, err
	}
	return aikit.AIProviderCredential{
		Provider: cred.Provider, APIKey: cred.APIKey, Model: cred.Model,
		BaseURL: cred.BaseURL, Label: cred.Label, HasAPIKey: cred.HasAPIKey,
	}, true, nil
}

func (a learningPortsAdapter) GetAIProviderForProfile(ctx context.Context, profileID, provider string) (aikit.AIProviderCredential, bool, error) {
	cred, configured, err := a.c.client.ResolveBYOKProvider(ctx, profileID, "", provider)
	if err != nil || !configured {
		return aikit.AIProviderCredential{}, false, err
	}
	return aikit.AIProviderCredential{
		Provider: cred.Provider, APIKey: cred.APIKey, Model: cred.Model,
		BaseURL: cred.BaseURL, Label: cred.Label, HasAPIKey: cred.HasAPIKey,
	}, true, nil
}

// --- credential, orbit, reminders, learndrip adapters ---

type credentialPortsAdapter struct{ c *corePorts }

func (a credentialPortsAdapter) GetSessionForAttest(ctx context.Context, id string) (*credential.InterviewSessionEvidence, error) {
	ev, err := a.c.client.GetSessionForAttest(ctx, id)
	if err != nil || ev == nil {
		return nil, err
	}
	return &credential.InterviewSessionEvidence{
		OwnerProfileID: ev.OwnerProfileID, Title: ev.Title, Status: ev.Status,
		CanvasLocked: ev.CanvasLocked, Recommendation: ev.Recommendation,
		Rubric: ev.Rubric, Timeline: ev.Timeline, CreatedAt: ev.CreatedAt, EndedAt: ev.EndedAt,
	}, nil
}

func (a credentialPortsAdapter) ListApprovedParticipantIDs(ctx context.Context, sessionID string) ([]string, error) {
	return a.c.client.ListApprovedParticipantIDs(ctx, sessionID)
}

func (a credentialPortsAdapter) PublicHolderByID(ctx context.Context, id string) (*credential.HolderProfileSummary, error) {
	p, err := a.c.client.PublicHolderByID(ctx, id)
	if err != nil || p == nil {
		return nil, err
	}
	return &credential.HolderProfileSummary{ID: p.ID, DisplayName: p.DisplayName, Username: p.Username}, nil
}

func (a credentialPortsAdapter) SummariesByIDs(ctx context.Context, ids []string) (map[string]credential.HolderProfileSummary, error) {
	rows, err := a.c.client.HolderSummariesByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]credential.HolderProfileSummary, len(rows))
	for k, r := range rows {
		out[k] = credential.HolderProfileSummary{ID: r.ID, DisplayName: r.DisplayName, Email: r.Email}
	}
	return out, nil
}

func (a credentialPortsAdapter) MatchingNameOrEmailIDs(ctx context.Context, query string, limit int) ([]string, error) {
	return a.c.client.MatchingProfileIDs(ctx, query, limit)
}

type orbitProfileAdapter struct{ c *corePorts }

func (a orbitProfileAdapter) SummariesByIDs(ctx context.Context, ids []string) (map[string]orbit.ProfileSummary, error) {
	rows, err := a.c.client.OrbitProfilesByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]orbit.ProfileSummary, len(rows))
	for k, r := range rows {
		out[k] = orbit.ProfileSummary{DisplayName: r.DisplayName, AvatarSeed: r.AvatarSeed}
	}
	return out, nil
}

type orbitAuditAdapter struct{ c *corePorts }

func (a orbitAuditAdapter) RecordAudit(ctx context.Context, actor *identitykit.Profile, _ *http.Request, action, recordID, summary string) {
	if a.c == nil || a.c.client == nil || actor == nil {
		return
	}
	_ = a.c.client.RecordAudit(ctx, learncontract.AuditEntry{
		ActorProfileID: actor.ID,
		ActorRole:      actor.AdminRole,
		Action:         action,
		ResourceType:   "orbit_comments",
		ResourceID:     recordID,
		Summary:        summary,
	})
}

type learndripPortsAdapter struct{ c *corePorts }

func (a learndripPortsAdapter) DripProfilesByIDs(ctx context.Context, ids []string) (map[string]learndrip.ProfileCandidate, error) {
	rows, err := a.c.client.DripProfilesByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]learndrip.ProfileCandidate, len(rows))
	for k, r := range rows {
		out[k] = learndrip.ProfileCandidate{
			ID: r.ID, Email: r.Email, DisplayName: r.DisplayName,
			EmailVerifiedAt: r.EmailVerifiedAt, IsAnonymous: r.IsAnonymous, AccountStatus: r.AccountStatus,
		}
	}
	return out, nil
}

func (a learndripPortsAdapter) ActiveProfilePaidStatus(ctx context.Context, ids []string, now time.Time) (map[string]bool, error) {
	return a.c.client.ActiveProfilePaidStatus(ctx, ids, now)
}

func (a learndripPortsAdapter) ListYearOfferProfileCandidates(ctx context.Context, now time.Time, held []string, limit int) ([]learndrip.ProfileCandidate, error) {
	rows, err := a.c.client.ListYearOfferProfileCandidates(ctx, now, held, limit)
	if err != nil {
		return nil, err
	}
	out := make([]learndrip.ProfileCandidate, len(rows))
	for i, r := range rows {
		out[i] = learndrip.ProfileCandidate{
			ID: r.ID, Email: r.Email, DisplayName: r.DisplayName,
			EmailVerifiedAt: r.EmailVerifiedAt, IsAnonymous: r.IsAnonymous, AccountStatus: r.AccountStatus,
		}
	}
	return out, nil
}

func (a learndripPortsAdapter) VerifiedEmailIdentityProfileIDs(ctx context.Context, emailsByProfile map[string]string) (map[string]bool, error) {
	return a.c.client.VerifiedEmailIdentityProfileIDs(ctx, emailsByProfile)
}

func (a learndripPortsAdapter) ListCanceledProProfiles(ctx context.Context, before time.Time, heldIDs []string, limit int) ([]string, error) {
	return a.c.client.ListCanceledProProfiles(ctx, before, heldIDs, limit)
}

func (a learndripPortsAdapter) ListQuotaExhaustedProfiles(ctx context.Context, now time.Time, heldIDs []string, limit int) ([]string, error) {
	return a.c.client.ListQuotaExhaustedProfiles(ctx, now, heldIDs, limit)
}

func (a learndripPortsAdapter) RanCodeProfileIDs(ctx context.Context, profileIDs []string) (map[string]bool, error) {
	return learning.RanCodeProfileIDs(ctx, a.c.db.Pool(), profileIDs)
}

func (a learndripPortsAdapter) ListQuietActivityProfiles(ctx context.Context, cutoff time.Time) ([]learndrip.QuietActivity, error) {
	rows, err := learning.ListQuietActivityProfiles(ctx, a.c.db.Pool(), cutoff)
	if err != nil {
		return nil, err
	}
	out := make([]learndrip.QuietActivity, len(rows))
	for i, r := range rows {
		out[i] = learndrip.QuietActivity{ProfileID: r.ProfileID, LastDay: r.LastDay, LastActiveAt: r.LastActiveAt}
	}
	return out, nil
}

type remindersPortsAdapter struct{ c *corePorts }

func (a remindersPortsAdapter) NonAnonymousProfileExists(ctx context.Context, id string) (bool, error) {
	return a.c.client.NonAnonymousProfileExists(ctx, id)
}

func (a remindersPortsAdapter) LockProfileIDTx(ctx context.Context, tx pgx.Tx, id string) (bool, error) {
	if err := advisoryLockProfileTx(ctx, tx, id); err != nil {
		return false, err
	}
	return true, nil
}

func (a remindersPortsAdapter) DripProfilesByIDs(ctx context.Context, ids []string) (map[string]reminders.ProfileCandidate, error) {
	rows, err := a.c.client.DripProfilesByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]reminders.ProfileCandidate, len(rows))
	for k, r := range rows {
		out[k] = reminders.ProfileCandidate{
			ID: r.ID, Email: r.Email, EmailVerifiedAt: r.EmailVerifiedAt,
			IsAnonymous: r.IsAnonymous, IsTest: r.IsTest,
			AccountStatus: r.AccountStatus, CreatedAt: r.CreatedAt,
		}
	}
	return out, nil
}

func (a remindersPortsAdapter) ActiveRecipientEmailsByIDs(ctx context.Context, ids []string) (map[string]string, error) {
	return a.c.client.ActiveRecipientEmailsByIDs(ctx, ids)
}

func (a remindersPortsAdapter) ReviewDigestViewerByID(ctx context.Context, profileID string, now time.Time) (reminders.DigestViewer, error) {
	v, err := a.c.client.ReviewDigestViewerByID(ctx, profileID, now)
	return reminders.DigestViewer{FullLibrary: v.FullLibrary, CreatedAt: v.CreatedAt, Found: v.Found}, err
}

func (a remindersPortsAdapter) VerifiedEmailIdentityProfileIDs(ctx context.Context, emailsByProfile map[string]string) (map[string]bool, error) {
	return a.c.client.VerifiedEmailIdentityProfileIDs(ctx, emailsByProfile)
}

func (a remindersPortsAdapter) FreeAccessConfigMatches(ctx context.Context, guestTasteCount int) (bool, error) {
	return a.c.client.FreeAccessConfigMatches(ctx, guestTasteCount)
}

func (a remindersPortsAdapter) LoadProgressActivityStats(ctx context.Context, profileIDs []string, weekStart, weekEnd time.Time) (map[string]reminders.ProgressActivityStat, error) {
	rows, err := learning.LoadProgressActivityStats(ctx, a.c.db.Pool(), profileIDs, weekStart, weekEnd)
	if err != nil {
		return nil, err
	}
	out := make(map[string]reminders.ProgressActivityStat, len(rows))
	for k, v := range rows {
		out[k] = reminders.ProgressActivityStat{Runs: v.Runs, Recalls: v.Recalls, Rooms: v.Rooms, ActiveDays: v.ActiveDays}
	}
	return out, nil
}

func (a remindersPortsAdapter) LoadProgressSolveCounts(ctx context.Context, profileIDs []string, weekStart, weekEnd time.Time) (map[string]int, error) {
	return learning.LoadProgressSolveCounts(ctx, a.c.db.Pool(), profileIDs, weekStart, weekEnd)
}

func (a remindersPortsAdapter) LoadDigestLearnerSignals(ctx context.Context, profileID string, now time.Time) (reminders.LearnerSignals, error) {
	s, err := learning.LoadDigestLearnerSignals(ctx, a.c.db.Pool(), profileID, now)
	if err != nil {
		return reminders.LearnerSignals{}, err
	}
	reviews := make([]reminders.ReviewScheduleItem, len(s.Reviews))
	for i, r := range s.Reviews {
		reviews[i] = reminders.ReviewScheduleItem{ProblemID: r.ProblemID, Due: r.Due}
	}
	return reminders.LearnerSignals{
		Reviews: reviews, LastAttemptAt: s.LastAttemptAt, LastProgressAt: s.LastProgressAt,
		HasJudgedSubmission: s.HasJudgedSubmission, ActivityStamps: s.ActivityStamps,
	}, nil
}

var _ content.ProblemPaywallWriter = (*corePorts)(nil)
