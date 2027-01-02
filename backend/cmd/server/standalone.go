package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"

	"github.com/LinearBits/linear-bits/shared/aispend"
	"github.com/LinearBits/linear-bits/shared/extcontract"
	"github.com/LinearBits/linear-bits/shared/flagsync"
	"github.com/LinearBits/linear-bits/shared/httproute"
	"github.com/LinearBits/linear-bits/shared/httputil"
	"github.com/LinearBits/linear-bits/shared/learncontract"
	resumeopenai "github.com/LinearBits/linear-bits/shared/llm"
	"github.com/LinearBits/linear-bits/shared/mail"
	"github.com/LinearBits/linear-bits/shared/padml"
	extstudyjournal "github.com/LinearBits/linear-extensions/modules/study-journal/backend"
	"github.com/LinearBits/linear-learn/internal/domains/learning/articles"
	"github.com/LinearBits/linear-learn/internal/domains/learning/authoring"
	"github.com/LinearBits/linear-learn/internal/domains/learning/certifications"
	"github.com/LinearBits/linear-learn/internal/domains/learning/content"
	"github.com/LinearBits/linear-learn/internal/domains/learning/credential"
	"github.com/LinearBits/linear-learn/internal/domains/learning/games"
	"github.com/LinearBits/linear-learn/internal/domains/learning/learndrip"
	"github.com/LinearBits/linear-learn/internal/domains/learning/learning"
	"github.com/LinearBits/linear-learn/internal/domains/learning/orbit"
	"github.com/LinearBits/linear-learn/internal/domains/learning/prep"
	"github.com/LinearBits/linear-learn/internal/domains/learning/problemcanvas"
	"github.com/LinearBits/linear-learn/internal/domains/learning/reminders"
	"github.com/LinearBits/linear-learn/internal/domains/learning/techskills"
	"github.com/LinearBits/linear-learn/internal/entitlement"
	"github.com/LinearBits/linear-learn/internal/platform/audit"
	"github.com/LinearBits/linear-learn/internal/platform/database"
	"github.com/LinearBits/linear-learn/internal/platform/domainevents"
	"github.com/LinearBits/linear-learn/internal/platform/entitlementkit"
	"github.com/LinearBits/linear-learn/internal/platform/featureflags"
	"github.com/LinearBits/linear-learn/internal/platform/freeaccess"
	"github.com/LinearBits/linear-learn/internal/platform/identitykit"
	"github.com/LinearBits/linear-learn/internal/platform/media/storage"
	"github.com/LinearBits/linear-learn/internal/platform/privacy"
	"github.com/LinearBits/linear-learn/internal/platform/runtimeconfig"
)

type learnFlagGate struct {
	gate *flagsync.Gate
}

func (g learnFlagGate) FeatureEnabled(ctx context.Context, key featureflags.Key) bool {
	if g.gate == nil {
		return featureflags.Enabled(ctx, nil, key)
	}
	return g.gate.Enabled(ctx, string(key))
}

func defaultLearnFlags() map[string]bool {
	catalog := featureflags.Catalog()
	out := make(map[string]bool, len(catalog)+1)
	for _, def := range catalog {
		out[string(def.Key)] = featureflags.Enabled(context.Background(), nil, def.Key)
	}
	out[extstudyjournal.FeatureFlagKey] = featureflags.Enabled(context.Background(), nil, featureflags.Key(extstudyjournal.FeatureFlagKey))
	return out
}

type aiSpendRecordAdapter struct {
	guard  *aispend.Guard
	source string
}

func (a aiSpendRecordAdapter) RecordUsage(ctx context.Context, u resumeopenai.Usage) {
	if a.guard == nil {
		return
	}
	a.guard.Record(ctx, aispend.Usage{
		Provider: u.Provider, Model: u.Model, Kind: u.Kind,
		PromptTokens: u.PromptTokens, CompletionTokens: u.CompletionTokens,
		Source: a.source,
	})
}

func newMeteredPlatformClients(guard *aispend.Guard, source string) (*resumeopenai.Client, []*resumeopenai.Client) {
	primary := resumeopenai.NewClient()
	if guard != nil {
		primary.SetMeter(aiSpendRecordAdapter{guard: guard, source: source}).SetSpendGuard(guard).SetSpendSource(source)
	}
	fallbacks := resumeopenai.NewPlatformChatClients()
	for _, c := range fallbacks {
		if guard != nil {
			c.SetMeter(aiSpendRecordAdapter{guard: guard, source: source}).SetSpendGuard(guard).SetSpendSource(source)
		}
	}
	if len(fallbacks) > 0 {
		primary = fallbacks[0]
	}
	return primary, fallbacks
}

type studyJournalSessionAdapter struct {
	auth identitykit.Authenticator
}

func (a studyJournalSessionAdapter) ViewerFromRequest(ctx context.Context, r *http.Request) (extcontract.Viewer, int, string) {
	if a.auth == nil {
		return extcontract.Viewer{}, http.StatusServiceUnavailable, "authentication unavailable"
	}
	p, code, msg := a.auth.ProfileFromRequest(ctx, r)
	if code != 0 {
		return extcontract.Viewer{}, code, msg
	}
	if p == nil {
		return extcontract.Viewer{}, 0, ""
	}
	return extcontract.Viewer{ID: p.ID, IsAnonymous: p.IsAnonymous}, 0, ""
}

type studyJournalEventAdapter struct {
	bus *domainevents.Bus
}

func (a studyJournalEventAdapter) SubscribeProblemVerified(subscriber string, fn func(context.Context, extcontract.ProblemVerifiedEvent)) {
	if a.bus == nil {
		return
	}
	domainevents.Subscribe(a.bus, domainevents.ProblemVerified, subscriber, func(ctx context.Context, ev domainevents.Event[domainevents.ProblemVerifiedPayload]) {
		fn(ctx, extcontract.ProblemVerifiedEvent{
			ProfileID: ev.ProfileID,
			ProblemID: ev.Payload.ProblemID,
			Language:  ev.Payload.Language,
		})
	})
}

func (a studyJournalEventAdapter) SubscribeLessonCompleted(subscriber string, fn func(context.Context, extcontract.LessonCompletedEvent)) {
	if a.bus == nil {
		return
	}
	domainevents.Subscribe(a.bus, domainevents.LessonCompleted, subscriber, func(ctx context.Context, ev domainevents.Event[domainevents.LessonCompletedPayload]) {
		fn(ctx, extcontract.LessonCompletedEvent{
			ProfileID: ev.ProfileID,
			LessonID:  ev.Payload.LessonID,
		})
	})
}

type learnApp struct {
	cfg                    standaloneConfig
	db                     *database.DB
	ports                  *corePorts
	flags                  featureflags.Gate
	entEngine              *entitlement.Engine
	events                 *domainevents.Bus
	eventOutbox            *domainevents.Outbox
	privacyReg             *privacy.Registry
	mediaStore             storage.Storage
	aiGuard                *aispend.Guard
	contentRepo            *content.Repository
	contentHandler         *content.Handler
	prepRepo               *prep.Repository
	prepHandler            *prep.Handler
	learningRepo           *learning.Repository
	learningHandler        *learning.Handler
	gamesRepo              *games.Repository
	gamesHandler           *games.Handler
	problemCanvasRepo      *problemcanvas.Repository
	problemCanvasHandler   *problemcanvas.Handler
	credRepo               *credential.Repository
	credentialHandler      *credential.Handler
	certHandler            *certifications.Handler
	orbitHandler           *orbit.Handler
	techskillsHandler      *techskills.Handler
	articlesHandler        *articles.Handler
	studyJournalHandler    *extstudyjournal.Handler
	reminderHandler        *reminders.ReminderHandler
	engagementEmailHandler *reminders.EngagementEmailHandler
	dripUnsubscribeHandler *reminders.DripUnsubscribeHandler
	onboardingDripWorker   *learndrip.Worker
	reviewDigestWorker     *reminders.ReviewDigestWorker
	progressSummaryWorker  *reminders.ProgressSummaryWorker
	mcpServer              *learnMCPServer
	freeAccessSvc          *freeaccess.Service
}

func buildLearnApp(
	ctx context.Context,
	db *database.DB,
	cfg standaloneConfig,
	ports *corePorts,
	flagSync *flagsync.Gate,
	mediaStore storage.Storage,
) (*learnApp, error) {
	flags := learnFlagGate{gate: flagSync}
	events := domainevents.New(domainevents.Options{})
	// Standalone Learn runs on its own learn.* database (without platform.event_outbox
	// or platform.audit_logs); forward audit entries to Core over HTTP instead.
	if ports != nil && ports.client != nil {
		audit.SetRemoteRecorder(func(rCtx context.Context, actor *identitykit.Profile, _ audit.RequestMeta, e audit.Entry) error {
			actorID, actorRole := "", ""
			if actor != nil {
				actorID = actor.ID
				actorRole = actor.ResolvedAdminRole()
			}
			return ports.client.RecordAudit(rCtx, learncontract.AuditEntry{
				ActorProfileID: actorID,
				ActorRole:      actorRole,
				Action:         e.Action,
				ResourceType:   e.Resource,
				ResourceID:     e.RecordID,
				Summary:        e.Summary,
			})
		})
	}
	var outbox *domainevents.Outbox

	entEngine := entitlement.NewEngine(nil, entitlement.WithRemoteBackend(ports))
	entEngine.StartRefresh(ctx)

	padCfg := padml.ConfigFromEnv()
	if err := padml.Validate(padCfg); err != nil {
		return nil, err
	}
	padClient := padml.New(padCfg)
	if padClient.Available() {
		slog.InfoContext(ctx, "learn: linearml-pad client configured")
	}

	limitsReader := runtimeconfig.NewReader(func(rCtx context.Context) ([]byte, error) {
		val, ok, err := ports.client.GetSiteConfigValue(rCtx, "siteLayout")
		if err != nil || !ok {
			return nil, err
		}
		return val, nil
	})

	freeSolutionLangs := func(rCtx context.Context) []string {
		raw, ok, err := ports.client.GetSiteConfigValue(rCtx, "siteLayout")
		if err != nil || !ok || len(raw) == 0 {
			return nil
		}
		var doc map[string]any
		if json.Unmarshal(raw, &doc) != nil {
			return nil
		}
		rawArr, _ := doc["freeSolutionLanguages"].([]any)
		out := make([]string, 0, len(rawArr))
		for _, item := range rawArr {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	}

	contentRepo := content.NewRepository(
		db,
		content.WithCourseProgressMigrator(courseProgressMigratorAdapter{}),
		content.WithLearnerProgressChecker(learning.ItemHasLearnerRowsTx),
		content.WithPaywallWriter(ports),
	)
	prepRepo := prep.NewRepository(db, prep.WithTemplateItemResolver(prepTemplateResolver{content: contentRepo}))
	freeAccessSvc := freeaccess.NewService(
		db.Pool(),
		freeaccess.WithFreeSetLoader(prepRepo.FreeSetItemIDs),
		freeaccess.WithSettingsLoader(func(rCtx context.Context) ([]byte, bool, error) {
			return ports.client.GetSiteConfigValue(rCtx, "freeAccess")
		}),
		freeaccess.WithCourseTitleLoader(contentRepo.CourseTitlesByIDs),
	)

	lp := learningPortsAdapter{c: ports}
	learningRepo := learning.NewRepository(
		db,
		learning.WithFreeSet(freeAccessSvc),
		learning.WithPrepPlanReader(prepRepo),
		learning.WithSceneImageStorage(mediaStore),
		learning.WithCatalogPort(learningCatalogAdapter{repo: contentRepo}),
		learning.WithProfilePort(lp),
		learning.WithAuthIdentityPort(lp),
		learning.WithDripPreferencePort(lp),
		learning.WithFeedbackMetricsPort(lp),
		learning.WithClientErrorMetricsPort(lp),
		learning.WithBillingPort(lp),
	)
	gamesRepo := games.NewRepository(
		db,
		games.WithProfileLookup(ports),
		games.WithAchievementStore(learningRepo),
		games.WithDojoProgressStore(learningRepo),
		games.WithLearnerScoreStore(gamesLearningAdapter{learning: learningRepo}),
	)

	if packCatalog := cfg.Core.ExtensionCatalogPath; packCatalog != "" {
		if err := contentRepo.ApplyExtensionCatalog(ctx, packCatalog); err != nil {
			return nil, fmt.Errorf("apply extension catalog: %w", err)
		}
		if err := contentRepo.ConfigureExtensionCourseAliases(ctx, packCatalog); err != nil {
			return nil, fmt.Errorf("load course routes: %w", err)
		}
	}

	problemCanvasRepo := problemcanvas.NewRepository(
		db,
		problemcanvas.WithItemCatalog(contentRepo),
		problemcanvas.WithVersionStorage(mediaStore),
	)
	problemCanvasHandler := problemcanvas.NewHandler(
		problemCanvasRepo,
		ports,
		problemcanvas.WithMaxCanvases(func(rCtx context.Context) int {
			return limitsReader.Limits(rCtx).ProblemCanvasMaxPerProfile
		}),
		problemcanvas.WithFeatureGate(flags),
	)
	problemCanvasHandler.ConfigureVersionHistory(entEngine, cfg.Core.StudyCanvasHistoryEnabled)

	contentHandler := content.NewHandler(
		contentStore{Repository: contentRepo, solutionViews: learningRepo},
		ports,
		content.WithEntitlementEngine(entEngine),
		content.WithFreeSet(freeAccessSvc),
		content.WithFreeSolutionLanguages(freeSolutionLangs),
	)

	mailSvc := mail.NewFromEnv()
	// NOTE: corePorts implements aispend.IdempotentAccountReservationLedger, not
	// aispend.Ledger (Append/MonthToDateCents). GuardOptions.CeilingCents is a
	// monthly global cap; wire a remote Ledger + AccountGuard once learncontract
	// exposes them.
	aiGuard := aispend.NewGuard(aispend.GuardOptions{
		Ledger:       &aispend.MemoryLedger{},
		CeilingCents: cfg.AIDailyCeilingCents,
	})
	learningHandler := learning.NewHandler(
		learningRepo,
		ports,
		learning.WithFeatureGate(flags),
		learning.WithEventBus(events),
		learning.WithEntitlementEngine(entEngine),
		learning.WithActivityDayStore(learningRepo),
		learning.WithWalletMailer(learningMailAdapter{svc: mailSvc}),
		learning.WithCheckpointGradeKeyLoader(contentGradeKeyBridge{
			Loader: content.NewGradeKeyLoader(contentRepo, content.WithGradeKeyItemGate(contentHandler)),
		}),
		learning.WithAIItemGate(contentHandler),
		learning.WithProblemGate(contentHandler),
		learning.WithRecallDojoProblemLoader(contentHandler),
		learning.WithMemoryRoomItemGate(contentHandler),
	)
	primaryChat, fallbackChats := newMeteredPlatformClients(aiGuard, "learning-ai")
	learningHandler.ConfigureAI(contentRepo, lp, primaryChat, 20)
	learningHandler.ConfigurePlatformFallbacks(fallbackChats)
	if !cfg.Core.CodeRunnerDisabled {
		if err := learningHandler.ConfigureRunAttestationV2(learning.RunAttestationV2Config{
			ChallengeSigningKey: cfg.Core.RunChallengeSigningKey,
			ChallengeSigningKID: cfg.Core.RunChallengeSigningKID,
			ResultVerifyKeys:    cfg.Core.RunResultVerifyKeys,
		}); err != nil {
			return nil, fmt.Errorf("runner attestation v2: %w", err)
		}
		learningHandler.ConfigureRunnerSessionSecret(cfg.Core.RunnerSessionSecret)
	}
	learningHandler.ConfigureRunCeiling(learning.NewRunMintStore(db), cfg.Core.RunCeiling.PerUserMax, cfg.Core.RunCeiling.GlobalMax)
	if err := requireRunCeiling(cfg.Core, learningHandler); err != nil {
		return nil, err
	}
	learningHandler.ConfigurePadML(padClient)

	prepHandler := prep.NewHandler(
		prepRepo,
		ports,
		prep.WithFeatureGate(flags),
		prep.WithItemAccessGate(contentHandler),
		prep.WithSessionGenerator(newSessionGenerator(generatorCatalogAdapter{content: contentRepo, learning: learningRepo}, learningRepo)),
	)

	credPorts := credentialPortsAdapter{c: ports}
	credRepo := credential.NewRepository(
		db,
		credential.WithInterviewEvidence(credPorts),
		credential.WithCatalogAliasPort(contentRepo),
		credential.WithProgressEvidencePort(credentialProgressAdapter{repo: learningRepo}),
		credential.WithProfilePort(credPorts),
	)
	credentialHandler := credential.NewHandler(
		credentialStore{Repository: credRepo, courseEvidenceAdapter: courseEvidenceAdapter{repo: learningRepo}},
		ports,
		credential.WithFeatureGate(flags),
		credential.WithEventBus(events),
	)
	certHandler := certifications.NewHandler(
		certifications.WithFeatureGate(flags),
		certifications.WithEntitlementEngine(entEngine),
	)
	certHandler.ConfigureClaim(ports, certEvidenceAdapter{repo: learningRepo}, certMinterAdapter{handler: credentialHandler})

	orbitRepo := orbit.NewRepository(
		db,
		orbit.WithBundledArticleChecker(articles.IsBundledArticle),
		orbit.WithCatalogVisibilityChecker(contentRepo.CatalogEntityVisible),
		orbit.WithPlanTemplateChecker(prepRepo.PlanTemplateVisible),
		orbit.WithArticleStatusChecker(func(rCtx context.Context, slug string) (string, bool, error) {
			return articles.ArticleStatus(rCtx, db.Pool(), slug)
		}),
		orbit.WithProfilePort(orbitProfileAdapter{c: ports}),
	)
	orbitHandler := orbit.NewHandler(
		orbitRepo,
		ports,
		orbit.WithFeatureGate(flags),
		orbit.WithAuditLogger(orbitAuditAdapter{c: ports}),
	)

	techskillsHandler := techskills.NewHandler(
		techskills.NewRepository(db),
		ports,
		techskills.WithFeatureGate(flags),
		techskills.WithIncidentAccess(func(rCtx context.Context, p *identitykit.Profile) bool {
			if p == nil || p.IsAnonymous {
				return false
			}
			code, _ := entitlement.Require(rCtx, entEngine, entitlementkit.ResolveOptions{
				ProfileID: p.ID, PlanID: p.PlanID, SubscriptionStatus: p.SubscriptionStatus,
				CurrentPeriodEnd: p.CurrentPeriodEnd, IsAdmin: p.HasStaffEntitlements(),
			}, entitlementkit.FlagCompanyLoops)
			return code == 0
		}),
	)

	articlesHandler := articles.NewHandler(db, ports, articles.WithAuditLogger(ports))

	sjHandler := extstudyjournal.NewHandler(
		extstudyjournal.NewRepository(db.Pool()),
		studyJournalSessionAdapter{auth: ports},
		studyJournalEventAdapter{bus: events},
		func(rCtx context.Context, key string) bool {
			return featureflags.Enabled(rCtx, flags, featureflags.Key(key))
		},
	)

	privacyReg, err := buildLearnPrivacyRegistry(sjHandler)
	if err != nil {
		return nil, fmt.Errorf("privacy registry: %w", err)
	}

	remPorts := remindersPortsAdapter{c: ports}
	reminderHandler := reminders.NewReminderHandler(
		reminders.NewReminderRepository(db, reminders.WithReminderProfilePort(remPorts)),
		ports,
		reminders.WithFeatureGate(flags),
	)
	var (
		onboardingDripWorker   *learndrip.Worker
		reviewDigestWorker     *reminders.ReviewDigestWorker
		progressSummaryWorker  *reminders.ProgressSummaryWorker
		dripUnsubscribeHandler *reminders.DripUnsubscribeHandler
	)
	if mailSvc.Available() {
		dripPorts := learndripPortsAdapter{c: ports}
		onboardingDripWorker = learndrip.NewWorker(
			db.Pool(),
			dripMailAdapter{svc: mailSvc},
			learndrip.WithOwnershipPorts(dripPorts, dripPorts, dripPorts),
			learndrip.WithBillingPorts(dripPorts, dripPorts),
		)
		if onboardingDripWorker != nil {
			dripUnsubscribeHandler = reminders.NewDripUnsubscribeHandler(onboardingDripWorker)
		}
		reviewDigestWorker = reminders.NewReviewDigestWorker(
			db.Pool(),
			mailSvc.AppBaseURL(),
			reminders.WithWorkerFeatureGate(flags),
			reminders.WithFreePracticeItemLoader(prepRepo.CanonicalFreePracticeItemIDsIfPublished),
			reminders.WithDigestPorts(remPorts, remPorts, contentRepo, remPorts),
		)
		if reviewDigestWorker != nil {
			reviewDigestWorker.ConfigureStudyTime(padClient, learningRepo)
		}
		progressSummaryWorker = reminders.NewProgressSummaryWorker(
			db.Pool(),
			mailSvc.AppBaseURL(),
			reminders.WithProgressSummaryPorts(remPorts, remPorts, remPorts),
		)
	}
	engagementEmailHandler := reminders.NewEngagementEmailHandler(db.Pool(), ports, progressSummaryWorker != nil)

	gamesHandler := games.NewHandler(gamesRepo, ports, games.WithMatchLimits(func(rCtx context.Context) (int, int) {
		lim := limitsReader.Limits(rCtx)
		return lim.GamesMatchSubmitsPerHour, lim.GamesMatchResultsPerDay
	}))

	app := &learnApp{
		cfg:                    cfg,
		db:                     db,
		ports:                  ports,
		flags:                  flags,
		entEngine:              entEngine,
		events:                 events,
		eventOutbox:            outbox,
		privacyReg:             privacyReg,
		mediaStore:             mediaStore,
		aiGuard:                aiGuard,
		contentRepo:            contentRepo,
		contentHandler:         contentHandler,
		prepRepo:               prepRepo,
		prepHandler:            prepHandler,
		learningRepo:           learningRepo,
		learningHandler:        learningHandler,
		gamesRepo:              gamesRepo,
		gamesHandler:           gamesHandler,
		problemCanvasRepo:      problemCanvasRepo,
		problemCanvasHandler:   problemCanvasHandler,
		credRepo:               credRepo,
		credentialHandler:      credentialHandler,
		certHandler:            certHandler,
		orbitHandler:           orbitHandler,
		techskillsHandler:      techskillsHandler,
		articlesHandler:        articlesHandler,
		studyJournalHandler:    sjHandler,
		reminderHandler:        reminderHandler,
		engagementEmailHandler: engagementEmailHandler,
		dripUnsubscribeHandler: dripUnsubscribeHandler,
		onboardingDripWorker:   onboardingDripWorker,
		reviewDigestWorker:     reviewDigestWorker,
		progressSummaryWorker:  progressSummaryWorker,
		freeAccessSvc:          freeAccessSvc,
	}
	app.mcpServer = newLearnMCPServer(app)
	learningHandler.ConfigureAIMCP(app.mcpServer)
	return app, nil
}

func (a *learnApp) register(mux *http.ServeMux) {
	registry := httproute.NewRegistry(mux)
	registry.SetAccessGuard(learnAccessGuard(a.ports, func() *entitlement.Engine { return a.entEngine }))

	a.contentHandler.Register(registry.Module("content"))
	a.learningHandler.Register(registry.Module("learning"))
	a.learningHandler.RegisterCoachChat(registry.Module("ai-coach"))
	a.gamesHandler.Register(registry.Module("games"))
	a.prepHandler.Register(registry.Module("prep"))
	a.problemCanvasHandler.Register(registry.Module("problem-canvases"))
	a.credentialHandler.Register(registry.Module("credentials"))
	a.certHandler.Register(registry.Module("certifications"))
	a.orbitHandler.Register(registry.Module("orbit"))
	a.techskillsHandler.Register(registry.Module("tech-skills"))
	a.articlesHandler.Register(registry.Module("articles"))
	if a.reminderHandler != nil {
		a.reminderHandler.Register(registry.Module("reminders"))
	}
	if a.engagementEmailHandler != nil {
		a.engagementEmailHandler.Register(registry.Module("engagement-email"))
	}
	if a.dripUnsubscribeHandler != nil {
		a.dripUnsubscribeHandler.Register(registry.Module("drip-unsubscribe"))
	}
	if a.studyJournalHandler != nil {
		a.studyJournalHandler.Register(mux)
		mux.HandleFunc("GET /api/ext/study-journal/_health", func(w http.ResponseWriter, r *http.Request) {
			if err := a.studyJournalHandler.CheckHealth(r.Context()); err != nil {
				httputil.WriteErr(w, http.StatusServiceUnavailable, "study journal unavailable")
				return
			}
			httputil.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "module": "study-journal"})
		})
	}
	if authoring.Enabled() {
		authoring.Register(registry.Module("authoring"), a.ports)
	}
}

func (a *learnApp) startWorkers(ctx context.Context, wg *sync.WaitGroup) {
	run := func(name string, fn func(context.Context)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fn(ctx)
		}()
	}
	if a.learningHandler != nil {
		a.learningHandler.StartWorkers(ctx, run)
		run("content-embedding", func(wCtx context.Context) {
			primary, _ := newMeteredPlatformClients(a.aiGuard, "embeddings")
			learning.StartContentEmbeddingWorker(wCtx, a.learningRepo, primary, a.learningHandler.InvalidateEmbeddedCatalog)
		})
	}
	if a.credentialHandler != nil {
		a.credentialHandler.StartWorkers(ctx, run)
	}
	if a.onboardingDripWorker != nil {
		a.onboardingDripWorker.StartWorkers(ctx, run)
	}
	if a.reviewDigestWorker != nil {
		a.reviewDigestWorker.StartWorkers(ctx, run)
	}
	if a.progressSummaryWorker != nil {
		a.progressSummaryWorker.StartWorkers(ctx, run)
	}
	if a.eventOutbox != nil {
		run("event-outbox", a.eventOutbox.Run)
	}
}

func (a *learnApp) close() {
	if a.entEngine != nil {
		a.entEngine.Wait()
	}
	if a.events != nil {
		a.events.Close(0)
	}
}

type prepTemplateResolver struct{ content *content.Repository }

func (r prepTemplateResolver) ResolvePlanTemplateItemMeta(ctx context.Context, itemIDs []string) (map[string]prep.TemplateItemMeta, error) {
	resolved, err := r.content.ResolvePlanTemplateItemMeta(ctx, itemIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]prep.TemplateItemMeta, len(resolved))
	for id, meta := range resolved {
		out[id] = prep.TemplateItemMeta{
			ID:               meta.ID,
			Kind:             meta.Kind,
			Difficulty:       meta.Difficulty,
			EstimatedMinutes: meta.EstimatedMinutes,
			Resolved:         meta.Resolved,
		}
	}
	return out, nil
}

type gamesLearningAdapter struct{ learning *learning.Repository }

func (a gamesLearningAdapter) GlobalLearnerScores(ctx context.Context, limit int) ([]games.LeaderboardScore, error) {
	rows, err := a.learning.GlobalLearnerScores(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]games.LeaderboardScore, len(rows))
	for i, r := range rows {
		out[i] = games.LeaderboardScore{ProfileID: r.ProfileID, XP: r.XP, Level: r.Level}
	}
	return out, nil
}

type credentialProgressAdapter struct{ repo *learning.Repository }

func (a credentialProgressAdapter) ProblemEvidenceByIDs(ctx context.Context, profileID string, candidateIDs []string, preferredID string) (*credential.ProblemProgressEvidence, bool, error) {
	row, ok, err := a.repo.ProblemEvidenceByIDs(ctx, profileID, candidateIDs, preferredID)
	if err != nil || !ok || row == nil {
		return nil, ok, err
	}
	return &credential.ProblemProgressEvidence{
		RunPassed: row.RunPassed, RunPassedAssisted: row.RunPassedAssisted,
		RunPassedVersion: row.RunPassedVersion, RunPassedAt: row.RunPassedAt,
		SourceSHA256: row.SourceSHA256, JudgeBundleSHA256: row.JudgeBundleSHA256,
	}, true, nil
}
