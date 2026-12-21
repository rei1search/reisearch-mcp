package tools

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rei1search/reisearch-mcp/internal/reisearch"
)

// Video editor tools: build and edit ReiSearch video editor projects. They
// wrap /connect/v1/video-projects; client methods in
// internal/reisearch/video.go. Exporting the video is done by the user in
// the editor, not here.

var videoIDRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// How long add_video_media keeps checking a media job before handing back
// its id: inside a client's usual tool time limit.
var (
	videoMediaPoll   = 3 * time.Second
	videoMediaBudget = 45 * time.Second
)

const videoWhat = "ReiSearch VIDEO EDITOR projects: short property videos (tours, before & after, investor overviews) made of clips from photos and videos, with transitions and text, edited in the ReiSearch video editor. You build and change them with these tools; the USER previews and exports the video in the editor (give them 'editorUrl'). "

func videoID(name, id string) error {
	if !videoIDRe.MatchString(id) {
		return fmt.Errorf("'%s' must be a video project id (a UUID) from list_video_projects, create_video_project or get_video_project", name)
	}
	return nil
}

func videoError(err error) error {
	var apiErr *reisearch.APIError
	if !errors.As(err, &apiErr) {
		return err
	}
	switch {
	case apiErr.Code == "REVISION_CONFLICT":
		return fmt.Errorf("%w — NOTHING was changed: the project was saved since 'baseRevision' (by the user in the editor, or another call). Call get_video_project, check your changes still make sense against what is there now, then send them again with the new revision", err)
	case apiErr.Status == http.StatusNotFound:
		return fmt.Errorf("%w — no such project for this user (it may have been deleted, or never shared with them). Use list_video_projects to find it", err)
	case apiErr.Status == http.StatusForbidden:
		return fmt.Errorf("%w — the user can't do this: a project shared with them to VIEW can't be changed, only its owner can delete it, and property media needs a property they can view", err)
	case apiErr.Status == http.StatusBadRequest:
		return fmt.Errorf("%w — NOTHING was changed. Fix what the message says and try again; resending the same request fails again", err)
	case apiErr.Status == http.StatusTooManyRequests:
		return fmt.Errorf("%w — rate limited; wait a minute and retry", err)
	case apiErr.Status == http.StatusBadGateway, apiErr.Status == http.StatusServiceUnavailable:
		return fmt.Errorf("%w — the video editor service is unavailable; retry shortly", err)
	}
	return err
}

// ---------------------------------------------------------------- list / get

type ListVideoProjectsInput struct {
	PropertyID string `json:"propertyID,omitempty"`
}

type VideoProjectsResult struct {
	Projects []reisearch.VideoObject `json:"projects"`
}

func (h *PropertyHandler) ListVideoProjects(ctx context.Context, req *mcp.CallToolRequest, in ListVideoProjectsInput) (*mcp.CallToolResult, *VideoProjectsResult, error) {
	list, err := h.client.ListVideoProjects(ctx, TokenFromContext(ctx), strings.TrimSpace(in.PropertyID))
	if err != nil {
		return nil, nil, videoError(err)
	}
	return nil, &VideoProjectsResult{Projects: list}, nil
}

type VideoProjectInput struct {
	ProjectID string `json:"projectId"`
}

func (h *PropertyHandler) GetVideoProject(ctx context.Context, req *mcp.CallToolRequest, in VideoProjectInput) (*mcp.CallToolResult, reisearch.VideoObject, error) {
	if err := videoID("projectId", in.ProjectID); err != nil {
		return nil, nil, err
	}
	out, err := h.client.GetVideoProject(ctx, TokenFromContext(ctx), in.ProjectID)
	if err != nil {
		return nil, nil, videoError(err)
	}
	return nil, out, nil
}

// ---------------------------------------------------------------- create

type CreateVideoProjectInput struct {
	Name       string `json:"name,omitempty"`
	Type       string `json:"type,omitempty"`
	Aspect     string `json:"aspect,omitempty"`
	PropertyID string `json:"propertyID,omitempty"`
}

func (h *PropertyHandler) CreateVideoProject(ctx context.Context, req *mcp.CallToolRequest, in CreateVideoProjectInput) (*mcp.CallToolResult, reisearch.VideoObject, error) {
	body := map[string]string{}
	for k, v := range map[string]string{"name": in.Name, "type": in.Type, "aspect": in.Aspect, "propertyId": in.PropertyID} {
		if v = strings.TrimSpace(v); v != "" {
			body[k] = v
		}
	}
	out, err := h.client.CreateVideoProject(ctx, TokenFromContext(ctx), body)
	if err != nil {
		return nil, nil, videoError(err)
	}
	return nil, out, nil
}

// ---------------------------------------------------------------- media

type VideoLink struct {
	URL      string `json:"url"`
	Name     string `json:"name,omitempty"`
	Category string `json:"category,omitempty"`
	As       string `json:"as,omitempty"`
}

type AddVideoMediaInput struct {
	ProjectID  string      `json:"projectId"`
	Source     string      `json:"source"`
	PropertyID string      `json:"propertyID,omitempty"`
	Include    string      `json:"include,omitempty"`
	Keys       []string    `json:"keys,omitempty"`
	Links      []VideoLink `json:"links,omitempty"`
}

func (h *PropertyHandler) AddVideoMedia(ctx context.Context, req *mcp.CallToolRequest, in AddVideoMediaInput) (*mcp.CallToolResult, reisearch.VideoObject, error) {
	if err := videoID("projectId", in.ProjectID); err != nil {
		return nil, nil, err
	}
	token := TokenFromContext(ctx)
	var body map[string]any
	switch in.Source {
	case "property":
		if len(in.Links) > 0 {
			return nil, nil, fmt.Errorf("'links' is for source 'url'; for property media use 'include' or 'keys'")
		}
		body = map[string]any{}
		if p := strings.TrimSpace(in.PropertyID); p != "" {
			body["propertyId"] = p
		}
		if in.Include != "" {
			body["include"] = in.Include
		}
		if len(in.Keys) > 0 {
			body["keys"] = in.Keys
		}
	case "url":
		if len(in.Links) == 0 || len(in.Links) > 10 {
			return nil, nil, fmt.Errorf("source 'url' needs 'links': 1 to 10 of { url, name, category, as }")
		}
		body = map[string]any{"items": in.Links}
	default:
		return nil, nil, fmt.Errorf("'source' must be 'property' (the property's photos and videos) or 'url' (files at links)")
	}
	out, err := h.client.AddVideoMedia(ctx, token, in.ProjectID, in.Source, 10, body)
	if err != nil {
		return nil, nil, videoError(err)
	}
	return h.awaitVideoMedia(ctx, token, in.ProjectID, out)
}

// awaitVideoMedia checks a running media job until it ends or the budget
// is spent; a finished job answers with its result.
func (h *PropertyHandler) awaitVideoMedia(ctx context.Context, token, projectID string, out reisearch.VideoObject) (*mcp.CallToolResult, reisearch.VideoObject, error) {
	deadline := time.Now().Add(videoMediaBudget)
	for {
		jobID, _ := out["jobId"].(string)
		status, _ := out["status"].(string)
		switch {
		case jobID == "":
			return nil, out, nil // a plain result: { added, skipped, project }
		case status == "done":
			if result, ok := out["result"].(map[string]any); ok {
				return nil, result, nil
			}
			return nil, out, nil
		case status == "failed":
			msg := "adding the media failed"
			if e, ok := out["error"].(map[string]any); ok {
				if m, _ := e["message"].(string); m != "" {
					msg = m
				}
			}
			return nil, nil, fmt.Errorf("%s — NOTHING was added. Fix what it says and add the media again", msg)
		}
		if time.Now().Add(videoMediaPoll).After(deadline) {
			out["message"] = "Still adding the media. Call get_video_media_job with this jobId every few seconds until status is done or failed."
			return nil, out, nil
		}
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-time.After(videoMediaPoll):
		}
		next, err := h.client.GetVideoMediaJob(ctx, token, projectID, jobID)
		if err != nil {
			return nil, nil, videoError(err)
		}
		out = next
	}
}

type VideoMediaJobInput struct {
	ProjectID string `json:"projectId"`
	JobID     string `json:"jobId"`
}

func (h *PropertyHandler) GetVideoMediaJob(ctx context.Context, req *mcp.CallToolRequest, in VideoMediaJobInput) (*mcp.CallToolResult, reisearch.VideoObject, error) {
	if err := videoID("projectId", in.ProjectID); err != nil {
		return nil, nil, err
	}
	if err := videoID("jobId", in.JobID); err != nil {
		return nil, nil, err
	}
	out, err := h.client.GetVideoMediaJob(ctx, TokenFromContext(ctx), in.ProjectID, in.JobID)
	if err != nil {
		return nil, nil, videoError(err)
	}
	return nil, out, nil
}

// ---------------------------------------------------------------- edit

type EditVideoProjectInput struct {
	ProjectID    string           `json:"projectId"`
	BaseRevision *int64           `json:"baseRevision,omitempty"`
	Operations   []map[string]any `json:"operations"`
}

func (h *PropertyHandler) EditVideoProject(ctx context.Context, req *mcp.CallToolRequest, in EditVideoProjectInput) (*mcp.CallToolResult, reisearch.VideoObject, error) {
	if err := videoID("projectId", in.ProjectID); err != nil {
		return nil, nil, err
	}
	if len(in.Operations) == 0 || len(in.Operations) > 200 {
		return nil, nil, fmt.Errorf("'operations' needs 1 to 200 operations, each an object with 'op'")
	}
	for i, op := range in.Operations {
		if name, _ := op["op"].(string); name == "" {
			return nil, nil, fmt.Errorf("operation %d has no 'op'", i+1)
		}
	}
	out, err := h.client.EditVideoProject(ctx, TokenFromContext(ctx), in.ProjectID, in.BaseRevision, in.Operations)
	if err != nil {
		return nil, nil, videoError(err)
	}
	return nil, out, nil
}

// ---------------------------------------------------------------- versions / delete

type VideoVersionsResult struct {
	Versions []reisearch.VideoObject `json:"versions"`
}

func (h *PropertyHandler) ListVideoProjectVersions(ctx context.Context, req *mcp.CallToolRequest, in VideoProjectInput) (*mcp.CallToolResult, *VideoVersionsResult, error) {
	if err := videoID("projectId", in.ProjectID); err != nil {
		return nil, nil, err
	}
	list, err := h.client.ListVideoProjectVersions(ctx, TokenFromContext(ctx), in.ProjectID)
	if err != nil {
		return nil, nil, videoError(err)
	}
	return nil, &VideoVersionsResult{Versions: list}, nil
}

type DeleteVideoProjectInput struct {
	ProjectID string `json:"projectId"`
	Revision  int64  `json:"revision,omitempty"`
	Confirm   bool   `json:"confirm"`
}

type DeleteVideoProjectResult struct {
	Deleted   bool   `json:"deleted"`
	ProjectID string `json:"projectId"`
	Message   string `json:"message"`
}

func (h *PropertyHandler) DeleteVideoProject(ctx context.Context, req *mcp.CallToolRequest, in DeleteVideoProjectInput) (*mcp.CallToolResult, *DeleteVideoProjectResult, error) {
	if err := videoID("projectId", in.ProjectID); err != nil {
		return nil, nil, err
	}
	if !in.Confirm {
		return nil, nil, fmt.Errorf("NOT deleted: tell the user which project will be deleted (its name) and that this removes every version and file for everyone it is shared with and can't be undone; only after they explicitly agree, call again with 'confirm' = true")
	}
	if in.Revision < 0 {
		return nil, nil, fmt.Errorf("'revision' must be a positive version number, or left out")
	}
	if err := h.client.DeleteVideoProject(ctx, TokenFromContext(ctx), in.ProjectID, in.Revision); err != nil {
		return nil, nil, videoError(err)
	}
	return nil, &DeleteVideoProjectResult{Deleted: true, ProjectID: in.ProjectID, Message: "Video project deleted, with every version and file."}, nil
}

// ---------------------------------------------------------------- registration

const videoOperations = "OPERATIONS (each an object with 'op'; times are seconds on the whole video; ids come from get_video_project or an earlier call's 'results'): " +
	"update_project { name, type (Property tour | Before & after | Co-living | Fix & flip | Investor overview), aspect (16:9 | 9:16 | 1:1), timer { mode elapsed|remaining, scope video|clip|target, target, corner tl|tr|bl|br, burn }, settings { snap, ripple, brollLocked, brollHidden } }; " +
	"add_clip { assetId (a photo or video from media), duration (0.5–90 s; default 5, or what is left of a video), start (where in a video source to begin), motion zoom (slow push in)|zoom-out (slow pull back)|pan|still, title (caption shown on the clip), name, instruction, transform { fit cover|contain, scale 0.25–4, x, y 0–1, rotation 0|90|180|270 }, sourceVolume 0–1; where: after | before (a clip id) | index | at (seconds: at a clip edge it goes there; inside a clip, ≥0.5 s from its edges, it SPLITS that clip); default: the end }; " +
	"update_clip { clipId + any add_clip field }; move_clip { clipId + after | before | index }; split_clip { clipId + at (seconds on the video) | offset (seconds into the clip) }; duplicate_clip { clipId }; remove_clip { clipId }; " +
	"set_transition { fromClipId (into the NEXT clip), type dissolve|fade-black|slide-left|slide-right|wipe (default dissolve), duration 0.1 s to half the shorter clip (default 0.6) } — a transition overlaps the two clips, so the video gets shorter by its duration; remove_transition { fromClipId }; " +
	"add_text { text (≤500 chars), eyebrow (optional small line above it, ≤60 chars, shown in capitals — e.g. the city on a title: eyebrow 'Miami, Florida', text '9686 Fontainebleau Blvd'; '' removes it), preset title|stats|location|cta (positions and styles it — prefer presets), start, duration, x, y, width 0–1, style { font, size, weight, color #rrggbb, align, background #rrggbbaa, opacity }, animationIn fade|slide-up|none, animationOut fade|none } — start must be before the video's end; update_text { textId + any add_text field }; remove_text { textId }; " +
	"remove_media { assetId } (only when no clip uses it). " +
	"AUDIO (music, voiceover; add the file first with add_video_media — audio files become 'audioSources'): add_audio { sourceId (from audioSources), at (seconds on the video, default 0), start (where in the source to begin), duration (default: to the end of the video or of the source), volume 0–1 (default 0.7; music under speech ~0.2–0.3), fadeIn, fadeOut (seconds; fadeIn + fadeOut ≤ duration), muted, name }; " +
	"update_audio { audioId + any add_audio field; sourceId swaps the sound keeping its place }; split_audio { audioId + at | offset (≥0.1 s from each edge) }; duplicate_audio { audioId } (placed right after it — use to loop a short track); remove_audio { audioId }; remove_audio_source { sourceId } (only when no audio uses it). Audio may overlap (music under a voiceover). " +
	"B-ROLL (a photo or video shown OVER the main video for a while, without changing its length or sound — e.g. a kitchen detail during a walkthrough, or the floor plan): add_broll { assetId (from media), at (seconds on the video, required), duration (0.1–90 s; default 3, or up to the next B-roll / the end of the video), start (where in a video source to begin), layout fill (full frame, default) | fit (whole picture, letterboxed; default for floor plans) | inset (small, in a corner) }; " +
	"update_broll { brollId + any add_broll field }; split_broll { brollId + at | offset }; duplicate_broll { brollId } (after it, past other B-roll); remove_broll { brollId }. B-roll can't overlap other B-roll and must end by the end of the video; a locked B-roll track (settings.brollLocked) refuses changes. " +
	"STORYBOARD (plan the video before or while building it; shown in the editor's Storyboard): add_scene { assetId (a PHOTO, rendering or floor plan), name, notes, planSeconds (0.5–90), plan { Objective, Visual direction, Footage, B-roll, Text, Narration, Music } (any of these keys), after | before | index }; update_scene { sceneId + any add_scene field; plan keys merge; planSeconds 0 = use its clips' length }; move_scene { sceneId + after | before | index } (the video doesn't change); remove_scene { sceneId } (its clips stay, unlinked). Link a clip to a scene with add_clip / update_clip 'storyboardId'. " +
	"NOTES (comments the user sees in the editor's Notes panel; 'notes' in get_video_project lists them with who wrote them): add_note { body (≤2000 chars), and at most one of clipId | textId | brollId | audioId | sceneId, or 'at' (seconds) for the whole video }; update_note { noteId, body }; remove_note { noteId }. Use notes to explain choices or ask the user something about a part of the video; read the user's notes before editing and address them. " +
	"FEEDBACK: notes with feedback.state 'open' are the user's requests for you (they ticked 'Ask AI to fix this'); 'openFeedback' in get_video_project counts them. When the user asks you to work on their feedback (or to improve the video), handle EVERY open one: make the change, then resolve_feedback { noteId, reply (1–500 chars: what you changed, in one line) } in the same or a later edit — it shows as Done with your reply in the editor. If you can't or shouldn't do one, don't resolve it: leave it open and tell the user why. Never resolve feedback you didn't act on; the user can reopen it. " +
	"RIPPLE: lengthening, shortening, adding or removing a clip moves everything after it (text, audio, B-roll) with it; moving a clip (move_clip) does not."

func registerVideoTools(server *mcp.Server, h *PropertyHandler) {
	destructive, notDestructive := true, false

	mcp.AddTool(server, &mcp.Tool{Name: "list_video_projects", Description: "List " + videoWhat +
		"Returns { projects: [...] }: the user's projects and those shared with them, most recently changed first — each with id, name, type, propertyId, revision, mediaCount, role (owner | edit | view) and ownerId. Optional 'propertyID': only that property's projects. Use get_video_project for a project's timeline.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, h.ListVideoProjects)

	mcp.AddTool(server, &mcp.Tool{Name: "get_video_project", Description: "Get one of the user's " + videoWhat +
		"Requires 'projectId'. Returns the project LAID OUT ON ITS TIMELINE: 'clips' in play order, each with start/end on the video, duration, sourceStart (where in a video source it starts), mediaId, motion, title, framing and transitionToNext; 'texts' with start/end and style; 'broll'; 'audio'; 'storyboard'; 'media' (each photo/video with id, name, kind, category, duration, and 'previewUrl' — a link valid for an hour: LOOK at photos and WATCH videos through it to choose and order clips well); 'audioSources'; 'notes' (comments on the video, with what they're about and who wrote them — read the user's and act on them; feedback notes also have 'feedback' { state open | done, reply }); 'openFeedback' (how many feedback notes are still open — the user's to-do list for you); 'totalSeconds'; 'revision' (pass it as baseRevision when editing); 'role' (the user's: owner, edit or view) and 'collaborators' (who it's shared with: userId, role); 'warnings' (things that won't show, such as text after the end); and 'editorUrl' (give it to the user to open, preview and export). " +
		"Call this before editing, and again after, to check the result.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, h.GetVideoProject)

	mcp.AddTool(server, &mcp.Tool{Name: "create_video_project", Description: "Create an empty " + strings.TrimSuffix(videoWhat, " ") +
		" Optional: 'name' (≤100 chars), 'type' (Property tour (default) | Before & after | Co-living | Fix & flip | Investor overview), 'aspect' ('16:9' default for landscape; '9:16' for Reels/TikTok/Shorts; '1:1' square), 'propertyID' (a property the user can view — the project belongs to it, its photos can be added with add_video_media source 'property', and it CAN'T be changed later). " +
		"Returns the project (as get_video_project) with its 'id' and 'editorUrl'. TYPICAL FLOW: create_video_project → add_video_media → get_video_project (look at the media previews) → edit_video_project (clips, transitions, text) → get_video_project to check → give the user 'editorUrl' to preview and export.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &notDestructive}}, h.CreateVideoProject)

	mcp.AddTool(server, &mcp.Tool{Name: "add_video_media", Description: "Add photos, videos or audio to a video project's media, ready to use in clips. Requires 'projectId' and 'source': " +
		"'property' — copies the project's property's photos and videos (or 'propertyID's, a property the user can view): optional 'include' (all (default) | photos | videos) or 'keys' (only these files, by their property storage key); up to 60 per call; photos are named by room tag ('Kitchen', 'Kitchen (2)'), floor plans and AI renderings get their own categories. " +
		"'url' — downloads files at public links: 'links' (1–10) of { url, name, category (Photos | Renderings | Floor plans | Clips), as (media | audio — audio uses a video's sound as music/voiceover) }; JPEG/PNG/WebP photos ≤50 MB, MP4/MOV/WebM videos ≤500 MB, MP3/WAV/M4A/AAC/OGG/FLAC audio ≤50 MB. Only use links the user gave you or that are clearly theirs to use. " +
		"Files already in the project are skipped, so adding again is safe. Returns { added: [{ id, name, kind, category, duration }], skipped: [{ name, reason }], project } — use the added ids as 'assetId' in edit_video_project; tell the user about skipped files and why. " +
		"Large files take a while: this tool waits up to about a minute; if the media is still being added it returns { jobId, status: 'running' } — then call get_video_media_job every few seconds.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &notDestructive, IdempotentHint: true}}, h.AddVideoMedia)

	mcp.AddTool(server, &mcp.Tool{Name: "get_video_media_job", Description: "Check media still being added by add_video_media. Requires 'projectId' and 'jobId'. Returns { status: running | done | failed, result (when done: { added, skipped, project }), error (when failed) }. Call every few seconds while running. A job that is unknown (404) was forgotten (jobs are kept an hour, or the server restarted): call get_video_project to see what media arrived and add the rest again.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, h.GetVideoMediaJob)

	mcp.AddTool(server, &mcp.Tool{Name: "edit_video_project", Description: "Change a video project the way the user would in the editor: add, trim, move, split, duplicate and remove clips, set transitions, add and style text, rename, change aspect. Requires 'projectId' and 'operations' (1–200, applied IN ORDER, ALL OR NOTHING, saved as ONE new version); optional 'baseRevision' (the revision you last read: the edit then applies only if nobody saved since — recommended when the user may be editing too). " +
		"If any operation fails, NOTHING changes and the error names it ('Operation 3 (add_text): …'); fix that one and resend all. An operation can only refer to things that existed before the call: to change a clip or text you just added, use the ids in 'results' in your NEXT call. " +
		"Returns { results: [{ op, id }] (what each operation made), project (as get_video_project) }. The user's open editor shows the new version within seconds when they have no unsaved changes. " +
		videoOperations + " " +
		"GOOD VIDEOS: open with a strong exterior shot and a 'title' text (the address); 3–5 s per photo, ≤8 s per video clip; follow the house (exterior → living → kitchen → bedrooms → baths → yard); short dissolves; 'stats' text for beds/baths/sq ft, 'cta' at the end; music the user provided (or approved) under the whole video with a 1–2 s fade in and out. Errors: REVISION_CONFLICT → get_video_project, re-check, resend with the new revision.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &notDestructive}}, h.EditVideoProject)

	mcp.AddTool(server, &mcp.Tool{Name: "list_video_project_versions", Description: "List a video project's saved versions, newest first (the last 50 are kept). Requires 'projectId'. Returns { versions: [{ revision, name, mediaCount, totalBytes, createdAt (epoch ms) }] }. Every edit_video_project and add_video_media call, and every save in the editor, makes a version; the user can open or restore an old one from History in the editor.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, h.ListVideoProjectVersions)

	mcp.AddTool(server, &mcp.Tool{Name: "delete_video_project", Description: "PERMANENTLY delete a video project: every saved version and every file, for everyone it is shared with. It can't be undone. Owner only. DESTRUCTIVE: before calling, tell the user EXACTLY which project (its name) will be deleted and get their explicit confirmation, then pass 'confirm' = true (the tool refuses without it). Requires 'projectId' and 'confirm'; optional 'revision' (delete only if that is still the current version — fails with REVISION_CONFLICT if it was saved since). Never delete to 'start over' without asking; edit instead. Returns { deleted: true, projectId, message }.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive}}, h.DeleteVideoProject)
}
