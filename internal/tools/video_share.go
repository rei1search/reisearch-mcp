package tools

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rei1search/reisearch-mcp/internal/reisearch"
)

// Restoring versions and sharing video projects.

var videoUserRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func videoRole(role string) (string, error) {
	switch r := strings.ToLower(strings.TrimSpace(role)); r {
	case "view", "edit":
		return r, nil
	}
	return "", fmt.Errorf("'role' must be 'view' (can open and watch it; their changes stay on their own browser) or 'edit' (can change it for everyone)")
}

type RestoreVideoVersionInput struct {
	ProjectID    string `json:"projectId"`
	Revision     int64  `json:"revision"`
	BaseRevision *int64 `json:"baseRevision,omitempty"`
}

func (h *PropertyHandler) RestoreVideoVersion(ctx context.Context, req *mcp.CallToolRequest, in RestoreVideoVersionInput) (*mcp.CallToolResult, reisearch.VideoObject, error) {
	if err := videoID("projectId", in.ProjectID); err != nil {
		return nil, nil, err
	}
	if in.Revision <= 0 {
		return nil, nil, fmt.Errorf("'revision' must be a version number from list_video_project_versions")
	}
	out, err := h.client.RestoreVideoVersion(ctx, TokenFromContext(ctx), in.ProjectID, in.Revision, in.BaseRevision)
	if err != nil {
		return nil, nil, videoError(err)
	}
	return nil, out, nil
}

type ShareVideoProjectInput struct {
	ProjectID string   `json:"projectId"`
	UserIDs   []string `json:"userIds"`
	Role      string   `json:"role"`
}

func (h *PropertyHandler) ShareVideoProject(ctx context.Context, req *mcp.CallToolRequest, in ShareVideoProjectInput) (*mcp.CallToolResult, reisearch.VideoObject, error) {
	if err := videoID("projectId", in.ProjectID); err != nil {
		return nil, nil, err
	}
	role, err := videoRole(in.Role)
	if err != nil {
		return nil, nil, err
	}
	if len(in.UserIDs) == 0 || len(in.UserIDs) > 20 {
		return nil, nil, fmt.Errorf("'userIds' needs 1 to 20 ReiSearch user ids (find them with search_users)")
	}
	for _, u := range in.UserIDs {
		if !videoUserRe.MatchString(u) {
			return nil, nil, fmt.Errorf("%q is not a ReiSearch user id; find the person with search_users and use their user id", u)
		}
	}
	out, err := h.client.ShareVideoProject(ctx, TokenFromContext(ctx), in.ProjectID, in.UserIDs, role)
	if err != nil {
		return nil, nil, videoError(err)
	}
	return nil, out, nil
}

type UpdateVideoCollaboratorInput struct {
	ProjectID string `json:"projectId"`
	UserID    string `json:"userId"`
	Role      string `json:"role"`
}

func (h *PropertyHandler) UpdateVideoCollaborator(ctx context.Context, req *mcp.CallToolRequest, in UpdateVideoCollaboratorInput) (*mcp.CallToolResult, reisearch.VideoObject, error) {
	if err := videoID("projectId", in.ProjectID); err != nil {
		return nil, nil, err
	}
	role, err := videoRole(in.Role)
	if err != nil {
		return nil, nil, err
	}
	if !videoUserRe.MatchString(in.UserID) {
		return nil, nil, fmt.Errorf("'userId' must be a ReiSearch user id from the project's collaborators")
	}
	out, err := h.client.UpdateVideoCollaborator(ctx, TokenFromContext(ctx), in.ProjectID, in.UserID, role)
	if err != nil {
		return nil, nil, videoError(err)
	}
	return nil, out, nil
}

type RemoveVideoCollaboratorInput struct {
	ProjectID string `json:"projectId"`
	UserID    string `json:"userId"`
	Confirm   bool   `json:"confirm"`
}

func (h *PropertyHandler) RemoveVideoCollaborator(ctx context.Context, req *mcp.CallToolRequest, in RemoveVideoCollaboratorInput) (*mcp.CallToolResult, reisearch.VideoObject, error) {
	if err := videoID("projectId", in.ProjectID); err != nil {
		return nil, nil, err
	}
	if !videoUserRe.MatchString(in.UserID) {
		return nil, nil, fmt.Errorf("'userId' must be a ReiSearch user id from the project's collaborators")
	}
	if !in.Confirm {
		return nil, nil, fmt.Errorf("NOT removed: tell the user who will lose access to which project (or, if it's the user themselves, that they will leave it), and only after they agree call again with 'confirm' = true")
	}
	out, err := h.client.RemoveVideoCollaborator(ctx, TokenFromContext(ctx), in.ProjectID, in.UserID)
	if err != nil {
		return nil, nil, videoError(err)
	}
	return nil, out, nil
}

func registerVideoShareTools(server *mcp.Server, h *PropertyHandler) {
	destructive, notDestructive := true, false

	mcp.AddTool(server, &mcp.Tool{Name: "restore_video_version", Description: "Bring back an earlier version of a video project by saving it again as the NEWEST version. Nothing is lost: the versions in between stay in the history, so a restore can itself be undone by restoring the version before it. Requires 'projectId' and 'revision' (from list_video_project_versions; the last 50 are kept); optional 'baseRevision' (the current version you last read — refused with REVISION_CONFLICT if someone saved since). Editors only. Restoring the current version is refused. Returns the project (as get_video_project) at its new version; the user's open editor picks it up within seconds when they have no unsaved changes. Use it when the user wants to undo your edits or go back to an earlier cut.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &notDestructive}}, h.RestoreVideoVersion)

	mcp.AddTool(server, &mcp.Tool{Name: "share_video_project", Description: "Share a video project with other ReiSearch users. This GIVES OTHER PEOPLE ACCESS, so first tell the user exactly who (by name) will get which access to which project, and only call after they agree. Requires 'projectId', 'userIds' (1–20 ReiSearch user ids — find people with search_users and use their user id; never guess ids) and 'role': 'view' (they can open and watch it; their own changes stay on their browser) or 'edit' (they can change it, and everyone sees the changes). Owner only. People who already have access keep their role (use update_video_collaborator to change it). Returns the project summary with 'collaborators' [{ userId, role, addedAt, addedBy }]. They find it in their video editor under 'In your account'; no message is sent to them, so tell the user to let them know.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &notDestructive, IdempotentHint: true}}, h.ShareVideoProject)

	mcp.AddTool(server, &mcp.Tool{Name: "update_video_collaborator", Description: "Change what someone a video project is shared with can do. Confirm the change with the user first. Requires 'projectId', 'userId' (from the project's 'collaborators') and 'role' ('view' or 'edit'). Owner only. Fails with NOT_FOUND if that person isn't on the project. Returns the project summary with 'collaborators'.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &notDestructive, IdempotentHint: true}}, h.UpdateVideoCollaborator)

	mcp.AddTool(server, &mcp.Tool{Name: "remove_video_collaborator", Description: "Take someone off a video project so it is no longer shared with them — or, with the user's own id, LEAVE a project someone shared with the user. DESTRUCTIVE for their access: before calling, tell the user exactly who will lose access to which project (or that they will leave it) and get their explicit confirmation, then pass 'confirm' = true (refused without it). Requires 'projectId', 'userId' and 'confirm'. The owner can remove anyone; anyone can remove themselves. Their copy on their own browser stays there, no longer synced. Reversible: share_video_project gives access again.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive, IdempotentHint: true}}, h.RemoveVideoCollaborator)
}
