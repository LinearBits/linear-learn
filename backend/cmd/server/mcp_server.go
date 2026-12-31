package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/LinearBits/linear-bits/shared/learncontract"
	"github.com/LinearBits/linear-bits/shared/mcp"
	"github.com/LinearBits/linear-learn/internal/domains/learning/content"
	"github.com/LinearBits/linear-learn/internal/domains/learning/credential"
	"github.com/LinearBits/linear-learn/internal/domains/learning/learning"
	"github.com/LinearBits/linear-learn/internal/domains/learning/prep"
	"github.com/LinearBits/linear-learn/internal/platform/featureflags"
	"github.com/LinearBits/linear-learn/internal/platform/identitykit"
	"github.com/LinearBits/linear-learn/internal/platform/itemalias"
)

const (
	scopeLearnRead  = "learn:read"
	scopeLearnWrite = "learn:write"
)

type learnMCPServer struct {
	app *learnApp
}

func newLearnMCPServer(app *learnApp) *learnMCPServer {
	return &learnMCPServer{app: app}
}

type learnToolDef struct {
	spec mcp.Tool
	run  func(ctx context.Context, profileID string, args map[string]any) (any, error)
}

type learnResourceDef struct {
	spec mcp.Resource
	read func(ctx context.Context, profileID, uri string) (*mcp.ResourceContents, error)
}

func hasMCPScope(scopes []string, required string) bool {
	if len(scopes) == 0 || required == "" {
		return false
	}
	return slices.Contains(scopes, required) || slices.Contains(scopes, "*")
}

func (m *learnMCPServer) on(ctx context.Context, key featureflags.Key) bool {
	return featureflags.Enabled(ctx, m.app.flags, key)
}

func (m *learnMCPServer) tools(ctx context.Context, scopes []string) []learnToolDef {
	return m.toolsForViewer(ctx, nil, scopes)
}

func (m *learnMCPServer) toolsForViewer(ctx context.Context, viewer *identitykit.Profile, scopes []string) []learnToolDef {
	resolveViewer := func(profileID string) *identitykit.Profile {
		if viewer != nil && viewer.ID == profileID {
			return viewer
		}
		return &identitykit.Profile{ID: profileID}
	}
	var out []learnToolDef
	add := func(scope, name, title, description string, hints mcp.Hints, schema mcp.Schema, run func(context.Context, string, map[string]any) (any, error)) {
		if !hasMCPScope(scopes, scope) {
			return
		}
		out = append(out, learnToolDef{
			spec: mcp.Tool{
				Scope:       scope,
				Name:        name,
				Title:       title,
				Description: description,
				InputSchema: schema,
				Annotations: hints,
			},
			run: run,
		})
	}

	limit := mcp.Integer(1, 25)
	page := mcp.Input(mcp.Fields{"limit": limit})

	if m.app.learningRepo != nil && m.on(ctx, featureflags.Learn) {
		add(scopeLearnRead, "get_learning_progress", "Review course progress",
			"List recent course enrollments, recorded progress from 0 to 1 and last items.",
			mcp.ReadOnly(), page,
			func(ctx context.Context, profileID string, args map[string]any) (any, error) {
				if profileID == "" {
					return nil, mcp.UserError("Sign in required.")
				}
				rows, err := m.app.learningRepo.ListEnrollments(ctx, profileID, mcpLimitArg(args))
				if err != nil {
					return nil, err
				}
				return map[string]any{"courses": rows}, nil
			})

		add(scopeLearnRead, "get_course_evidence", "Check course requirements",
			"Check server-verified course completion and remaining required items.",
			mcp.ReadOnly(), mcp.Input(mcp.Fields{"courseId": mcp.Text("LinearBits course ID.", 200), "limit": limit}, "courseId"),
			func(ctx context.Context, profileID string, args map[string]any) (any, error) {
				if profileID == "" {
					return nil, mcp.UserError("Sign in required.")
				}
				courseID := itemalias.CanonicalCourse(mcpStringArg(args, "courseId"))
				if courseID == "" {
					return nil, mcp.UserError("Provide a course ID.")
				}
				ev, err := m.app.learningRepo.CourseEvidence(ctx, profileID, courseID)
				if err != nil {
					return nil, err
				}
				if len(ev.Items) == 0 {
					return nil, mcp.UserError("No requirements found. Check the course ID.")
				}
				completed := 0
				next := []learning.CourseEvidenceItem{}
				capNext := mcpLimitArg(args)
				for _, it := range ev.Items {
					if it.Complete {
						completed++
					} else if len(next) < capNext {
						next = append(next, it)
					}
				}
				return map[string]any{
					"courseId":  ev.CourseID,
					"complete":  ev.Complete,
					"required":  len(ev.Items),
					"completed": completed,
					"next":      next,
				}, nil
			})

		add(scopeLearnRead, "get_skill_mastery", "Review skill mastery",
			"Inspect your recent topic and skill mastery percentages from recent attempts.",
			mcp.ReadOnly(), mcp.Input(mcp.Fields{"limit": limit}),
			func(ctx context.Context, profileID string, args map[string]any) (any, error) {
				if profileID == "" {
					return nil, mcp.UserError("Sign in required.")
				}
				stats, err := m.app.learningRepo.SkillMastery(ctx, profileID, mcpLimitArg(args))
				if err != nil {
					return nil, err
				}
				return map[string]any{"skills": stats}, nil
			})

		add(scopeLearnWrite, "save_problem_bookmark", "Bookmark or unbookmark a problem",
			"Add or remove a problem ID in your saved bookmarks.",
			mcp.Hints{Idempotent: true},
			mcp.Input(mcp.Fields{
				"itemId":     mcp.Text("Problem or lesson item ID.", 200),
				"bookmarked": mcp.Bool("True to bookmark, false to remove."),
			}, "itemId", "bookmarked"),
			func(ctx context.Context, profileID string, args map[string]any) (any, error) {
				if profileID == "" {
					return nil, mcp.UserError("Sign in required.")
				}
				rawItemID, msg := learning.ValidateLearningID(mcpStringArg(args, "itemId"), "itemId")
				if msg != "" {
					return nil, mcp.UserError(msg)
				}
				itemID := itemalias.Canonical(rawItemID)
				if itemID == "" {
					return nil, mcp.UserError("Provide an item ID.")
				}
				if m.app.learningHandler == nil {
					return nil, mcp.UserError("Catalog unavailable.")
				}
				locked, err := m.app.learningHandler.BookmarkItemLocked(ctx, resolveViewer(profileID), itemID)
				if err != nil {
					return nil, mcp.UserError("Catalog unavailable.")
				}
				if locked {
					return nil, mcp.UserError("Item access denied.")
				}
				bookmarked, _ := args["bookmarked"].(bool)
				var addIDs, removeIDs []string
				if bookmarked {
					addIDs = []string{itemID}
				} else {
					removeIDs = []string{itemID}
				}
				list, err := m.app.learningRepo.ApplyBookmarkDelta(ctx, profileID, addIDs, removeIDs)
				if err != nil {
					return nil, err
				}
				return map[string]any{"bookmarks": list, "count": len(list)}, nil
			})
	}

	if m.app.credRepo != nil && m.on(ctx, featureflags.Learn) && m.on(ctx, featureflags.Credentials) {
		add(scopeLearnRead, "list_credentials", "List earned credentials",
			"Find issued, unrevoked credentials and their verification links.",
			mcp.ReadOnly(), page,
			func(ctx context.Context, profileID string, args map[string]any) (any, error) {
				if profileID == "" {
					return nil, mcp.UserError("Sign in required.")
				}
				rows, err := m.app.credRepo.List(ctx, profileID)
				if err != nil {
					return nil, err
				}
				capItems := mcpLimitArg(args)
				items := make([]map[string]any, 0, min(len(rows), capItems))
				for _, c := range rows {
					if c.Status != credential.StatusIssued || c.RevokedAt != nil || c.ProfileID != profileID {
						continue
					}
					items = append(items, map[string]any{
						"kind": c.SubjectKind, "subjectId": c.SubjectID, "issuedAt": c.IssuedAt, "verifyPath": c.VerifyPath,
					})
					if len(items) == capItems {
						break
					}
				}
				return map[string]any{"credentials": items}, nil
			})
	}

	if m.app.contentRepo != nil && m.on(ctx, featureflags.Learn) {
		add(scopeLearnRead, "get_course_overview", "Inspect a course syllabus",
			"Read a course's summary, topics, and item list.",
			mcp.ReadOnly(), mcp.Input(mcp.Fields{"courseId": mcp.Text("Course ID.", 200)}, "courseId"),
			func(ctx context.Context, _ string, args map[string]any) (any, error) {
				courseID := itemalias.CanonicalCourse(mcpStringArg(args, "courseId"))
				if courseID == "" {
					return nil, mcp.UserError("Provide a course ID.")
				}
				courses, err := m.app.contentHandler.CachedPublicCatalog(ctx)
				if err != nil {
					return nil, err
				}
				for _, c := range courses {
					if c.ID != courseID || c.Archived {
						continue
					}
					return map[string]any{
						"id": c.ID, "title": c.Title, "summary": c.Summary, "group": c.Group,
						"family": c.Family, "problemCount": c.ProblemCount, "topics": c.Topics,
					}, nil
				}
				return nil, mcp.UserError("Course not found.")
			})

		add(scopeLearnRead, "get_lesson", "Read a lesson or article",
			"Read a published lesson or article's objectives and redacted public content.",
			mcp.ReadOnly(), mcp.Input(mcp.Fields{"itemId": mcp.Text("Lesson or article ID.", 200)}, "itemId"),
			func(ctx context.Context, profileID string, args map[string]any) (any, error) {
				if profileID == "" {
					return nil, mcp.UserError("Sign in required.")
				}
				itemID := itemalias.Canonical(mcpStringArg(args, "itemId"))
				if itemID == "" {
					return nil, mcp.UserError("Provide a lesson ID.")
				}
				item, err := m.app.contentRepo.PublicContentItemByID(ctx, itemID)
				if err != nil {
					return nil, err
				}
				if item == nil || !item.Published || item.Archived {
					return nil, mcp.UserError("Lesson not found.")
				}
				if item.Kind == "article" && !m.on(ctx, featureflags.Articles) {
					return nil, mcp.UserError("Articles are currently unavailable.")
				}
				if m.app.contentHandler == nil {
					return nil, mcp.UserError("Lesson access unavailable.")
				}
				if m.app.contentHandler.ItemLockedForProfile(ctx, resolveViewer(profileID), item) {
					return nil, mcp.UserError("Lesson access denied.")
				}
				return map[string]any{
					"id": item.ID, "title": item.Title, "kind": item.Kind, "summary": item.Summary,
					"objectives": item.LearningObjectives, "skills": item.SkillIDs,
					"body": content.PublicLessonBodyForViewer(item, profileID),
				}, nil
			})
	}

	if m.app.prepRepo != nil && m.on(ctx, featureflags.Plans) {
		add(scopeLearnRead, "list_study_plans", "List study plans",
			"List your personal study plans with item counts and completion progress.",
			mcp.ReadOnly(), mcp.Input(nil),
			func(ctx context.Context, profileID string, _ map[string]any) (any, error) {
				if profileID == "" {
					return nil, mcp.UserError("Sign in required.")
				}
				plans, err := m.app.prepRepo.ListPrepPlans(ctx, profileID)
				if err != nil {
					return nil, err
				}
				return map[string]any{"plans": plans}, nil
			})
		add(scopeLearnRead, "get_study_plan", "Inspect a study plan",
			"Read one study plan's notes and ordered problem items.",
			mcp.ReadOnly(), mcp.Input(mcp.Fields{"planId": mcp.Text("Study plan UUID.", 36)}, "planId"),
			func(ctx context.Context, profileID string, args map[string]any) (any, error) {
				if profileID == "" {
					return nil, mcp.UserError("Sign in required.")
				}
				planID := mcpStringArg(args, "planId")
				if planID == "" {
					return nil, mcp.UserError("Provide a study plan ID.")
				}
				plan, err := m.app.prepRepo.GetPrepPlan(ctx, planID, profileID)
				if err != nil {
					return nil, err
				}
				if plan == nil {
					return nil, mcp.UserError("Study plan not found.")
				}
				return plan, nil
			})
		add(scopeLearnWrite, "create_study_plan", "Create a study plan",
			"Create a generated or template-backed study plan with a title and optional problem item IDs.",
			mcp.Hints{},
			mcp.Input(mcp.Fields{
				"title":            mcp.Text("Plan title.", 120),
				"origin":           mcp.Text("Plan origin: generated (default) or template.", 20),
				"sourceTemplateId": mcp.Text("Published template ID when origin is template.", 120),
				"itemIds":          mcp.Array("Optional problem item IDs.", mcp.Text("Item ID.", 120), 0, 50),
			}, "title"),
			func(ctx context.Context, profileID string, args map[string]any) (any, error) {
				if profileID == "" {
					return nil, mcp.UserError("Sign in required.")
				}
				if m.app.prepHandler == nil {
					return nil, mcp.UserError("Study plans are currently unavailable.")
				}
				origin := mcpStringArg(args, "origin")
				if origin == "" {
					origin = "generated"
				}
				var itemIDs []string
				if rawItems, ok := args["itemIds"].([]any); ok {
					itemIDs = make([]string, 0, len(rawItems))
					for _, raw := range rawItems {
						s, ok := raw.(string)
						if !ok {
							return nil, mcp.UserError("invalid item id")
						}
						itemIDs = append(itemIDs, s)
					}
				}
				plan, status, msg, err := m.app.prepHandler.CreateStudyPlanForProfile(ctx, resolveViewer(profileID), prep.CreatePlanInput{
					Title:            mcpStringArg(args, "title"),
					ItemIDs:          itemIDs,
					Origin:           origin,
					SourceTemplateID: mcpStringArg(args, "sourceTemplateId"),
					GenerationParams: json.RawMessage(`{"source":"mcp"}`),
				})
				if err != nil {
					return nil, err
				}
				if status != 0 {
					return nil, mcp.UserError(msg)
				}
				return plan, nil
			})
	}

	return out
}

func (m *learnMCPServer) resources(ctx context.Context, scopes []string) []learnResourceDef {
	var out []learnResourceDef
	if m.app.learningRepo != nil && m.on(ctx, featureflags.Learn) && hasMCPScope(scopes, scopeLearnRead) {
		out = append(out, learnResourceDef{
			spec: mcp.Resource{
				URI: "linearbits://learn/progress", Name: "learning_progress",
				Title: "Course enrollments & progress", Description: "Current course enrollments and completion percentages.",
				MIMEType: "application/json", Scope: scopeLearnRead,
			},
			read: func(ctx context.Context, profileID, uri string) (*mcp.ResourceContents, error) {
				if profileID == "" {
					return nil, mcp.UserError("Sign in required.")
				}
				rows, err := m.app.learningRepo.ListEnrollments(ctx, profileID, 25)
				if err != nil {
					return nil, err
				}
				raw, _ := json.MarshalIndent(map[string]any{"courses": rows}, "", "  ")
				return &mcp.ResourceContents{URI: uri, MIMEType: "application/json", Text: string(raw)}, nil
			},
		})
	}
	if m.app.prepRepo != nil && m.on(ctx, featureflags.Plans) && hasMCPScope(scopes, scopeLearnRead) {
		out = append(out, learnResourceDef{
			spec: mcp.Resource{
				URI: "linearbits://learn/plans", Name: "study_plans",
				Title: "Study plans", Description: "Personal study plans and completion counts.",
				MIMEType: "application/json", Scope: scopeLearnRead,
			},
			read: func(ctx context.Context, profileID, uri string) (*mcp.ResourceContents, error) {
				if profileID == "" {
					return nil, mcp.UserError("Sign in required.")
				}
				plans, err := m.app.prepRepo.ListPrepPlans(ctx, profileID)
				if err != nil {
					return nil, err
				}
				if plans == nil {
					plans = []prep.PrepPlanSummary{}
				}
				raw, _ := json.MarshalIndent(map[string]any{"plans": plans}, "", "  ")
				return &mcp.ResourceContents{URI: uri, MIMEType: "application/json", Text: string(raw)}, nil
			},
		})
	}
	return out
}

func (m *learnMCPServer) prompts() []mcp.Prompt {
	return []mcp.Prompt{
		{
			Name:        "continue_learning",
			Title:       "Choose the next lesson",
			Description: "Find a short study session that builds on recent coursework.",
			Requires:    []string{"get_learning_progress", "get_course_evidence"},
			Arguments:   []mcp.PromptArgument{{Name: "courseId", Description: "Course ID to focus on."}},
		},
		{
			Name:        "weekly_learning_recap",
			Title:       "Recap my week of learning",
			Description: "Sum up recent course progress, strong and weak skills, and one next step.",
			Requires:    []string{"get_learning_progress", "get_course_evidence"},
			Arguments:   []mcp.PromptArgument{{Name: "days", Description: "How many days to look back."}},
		},
	}
}

func (m *learnMCPServer) discover(ctx context.Context, scopes []string) learncontract.MCPContribution {
	tools := m.tools(ctx, scopes)
	res := m.resources(ctx, scopes)
	out := learncontract.MCPContribution{
		Tools:     make([]mcp.RemoteTool, 0, len(tools)),
		Resources: make([]mcp.Resource, 0, len(res)),
		Prompts:   m.prompts(),
	}
	for _, t := range tools {
		schemaRaw, _ := json.Marshal(t.spec.InputSchema)
		out.Tools = append(out.Tools, mcp.RemoteTool{
			Name:        t.spec.Name,
			Title:       t.spec.Title,
			Description: t.spec.Description,
			InputSchema: schemaRaw,
			Annotations: t.spec.Annotations,
		})
	}
	for _, r := range res {
		out.Resources = append(out.Resources, r.spec)
	}
	return out
}

func (m *learnMCPServer) callTool(ctx context.Context, profileID string, scopes []string, name string, args map[string]any) mcp.CallResult {
	return m.callToolForViewer(ctx, nil, profileID, scopes, name, args)
}

func (m *learnMCPServer) callToolForViewer(ctx context.Context, viewer *identitykit.Profile, profileID string, scopes []string, name string, args map[string]any) mcp.CallResult {
	for _, t := range m.toolsForViewer(ctx, viewer, scopes) {
		if t.spec.Name != name {
			continue
		}
		res, err := t.run(ctx, profileID, args)
		if err != nil {
			return mcp.CallResult{
				IsError: true,
				Content: []mcp.ContentBlock{{Type: "text", Text: err.Error()}},
			}
		}
		raw, _ := json.Marshal(res)
		return mcp.CallResult{
			Content:           []mcp.ContentBlock{{Type: "text", Text: string(raw)}},
			StructuredContent: raw,
		}
	}
	return mcp.CallResult{
		IsError: true,
		Content: []mcp.ContentBlock{{Type: "text", Text: fmt.Sprintf("unknown learn tool %q", name)}},
	}
}

func (m *learnMCPServer) readResource(ctx context.Context, profileID string, scopes []string, uri string) (*mcp.ResourceContents, error) {
	for _, r := range m.resources(ctx, scopes) {
		if r.spec.URI == uri {
			return r.read(ctx, profileID, uri)
		}
	}
	return nil, nil
}

func (m *learnMCPServer) getPrompt(_ context.Context, name string, args map[string]string) string {
	switch name {
	case "continue_learning":
		if cid := strings.TrimSpace(args["courseId"]); cid != "" {
			return fmt.Sprintf("Use get_course_evidence for courseId %s to find the best next lesson or problem.", cid)
		}
		return "Review my course progress with get_learning_progress and suggest one 25-minute study session."
	case "weekly_learning_recap":
		days := strings.TrimSpace(args["days"])
		if days == "" {
			days = "7"
		}
		return fmt.Sprintf("Recap my recent learning over the last %s days using get_learning_progress and get_course_evidence.", days)
	default:
		return ""
	}
}

// Local AI Coach MCP bridge backed by in-process Learn tools/resources/prompts.
var (
	coachToolScopes     = []string{scopeLearnRead, scopeLearnWrite}
	coachResourceScopes = []string{scopeLearnRead}
)

func (m *learnMCPServer) CoachTools(ctx context.Context, owner *identitykit.Profile) ([]learning.LearningAIMCPTool, error) {
	if owner == nil || owner.IsAnonymous {
		return nil, nil
	}
	tools := m.toolsForViewer(ctx, owner, coachToolScopes)
	out := make([]learning.LearningAIMCPTool, 0, len(tools))
	for _, t := range tools {
		schemaRaw, _ := json.Marshal(t.spec.InputSchema)
		out = append(out, learning.LearningAIMCPTool{
			QualifiedName: "linearbits_learn__" + t.spec.Name,
			Source:        "internal",
			ServerName:    "linearbits_learn",
			Name:          t.spec.Name,
			Description:   t.spec.Description,
			InputSchema:   schemaRaw,
			ReadOnly:      t.spec.Annotations.ReadOnly,
			Destructive:   t.spec.Annotations.Destructive,
		})
	}
	return out, nil
}

func (m *learnMCPServer) ExecuteCoachTool(ctx context.Context, owner *identitykit.Profile, _ string, name string, args map[string]any, _ bool) (learning.LearningAIMCPCallResult, error) {
	if owner == nil || owner.IsAnonymous {
		return learning.LearningAIMCPCallResult{IsError: true, Text: "Sign in required."}, nil
	}
	res := m.callToolForViewer(ctx, owner, owner.ID, coachToolScopes, name, args)
	text := ""
	if len(res.Content) > 0 {
		text = res.Content[0].Text
	}
	return learning.LearningAIMCPCallResult{
		ServerName: "linearbits_learn",
		Text:       text,
		Output:     res.StructuredContent,
		IsError:    res.IsError,
	}, nil
}

func (m *learnMCPServer) CoachResources(ctx context.Context, owner *identitykit.Profile) ([]learning.LearningAIMCPResource, error) {
	if owner == nil || owner.IsAnonymous {
		return nil, nil
	}
	res := m.resources(ctx, coachResourceScopes)
	out := make([]learning.LearningAIMCPResource, 0, len(res))
	for _, r := range res {
		out = append(out, learning.LearningAIMCPResource{
			Source: "internal", ServerName: "linearbits_learn", URI: r.spec.URI,
			Name: r.spec.Name, Title: r.spec.Title, Description: r.spec.Description, MIMEType: r.spec.MIMEType,
		})
	}
	return out, nil
}

func (m *learnMCPServer) ReadCoachResource(ctx context.Context, owner *identitykit.Profile, _ string, uri string, _ bool) (learning.LearningAIMCPCallResult, error) {
	if owner == nil || owner.IsAnonymous {
		return learning.LearningAIMCPCallResult{IsError: true, Text: "Sign in required."}, nil
	}
	c, err := m.readResource(ctx, owner.ID, coachResourceScopes, uri)
	if err != nil {
		return learning.LearningAIMCPCallResult{IsError: true, Text: err.Error()}, nil
	}
	if c == nil {
		return learning.LearningAIMCPCallResult{IsError: true, Text: "Resource not found."}, nil
	}
	return learning.LearningAIMCPCallResult{ServerName: "linearbits_learn", Text: c.Text}, nil
}

func (m *learnMCPServer) CoachPrompts(_ context.Context, _ *identitykit.Profile) ([]learning.LearningAIMCPPrompt, error) {
	prompts := m.prompts()
	out := make([]learning.LearningAIMCPPrompt, 0, len(prompts))
	for _, pr := range prompts {
		args := make([]learning.LearningAIMCPPromptArg, 0, len(pr.Arguments))
		for _, a := range pr.Arguments {
			args = append(args, learning.LearningAIMCPPromptArg{Name: a.Name, Description: a.Description, Required: a.Required})
		}
		out = append(out, learning.LearningAIMCPPrompt{
			Source: "internal", ServerName: "linearbits_learn", Name: pr.Name,
			Title: pr.Title, Description: pr.Description, Arguments: args,
		})
	}
	return out, nil
}

func (m *learnMCPServer) GetCoachPrompt(ctx context.Context, _ *identitykit.Profile, _ string, name string, args map[string]string) (string, error) {
	return m.getPrompt(ctx, name, args), nil
}

func (m *learnMCPServer) CoachExternalServers(context.Context, *identitykit.Profile) ([]learning.LearningAIMCPExternalServer, error) {
	return nil, nil
}

func mcpStringArg(args map[string]any, key string) string {
	s, _ := args[key].(string)
	return strings.TrimSpace(s)
}

func mcpLimitArg(args map[string]any) int {
	if limit, ok := args["limit"].(float64); ok {
		return max(1, min(int(limit), 25))
	}
	return 10
}
