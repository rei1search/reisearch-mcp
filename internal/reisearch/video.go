package reisearch

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
)

// Video editor projects: /connect/v1/video-projects. The public API forwards
// each call, as the user, to the video editor service the app's editor
// saves to. Uses apiDo, so failures are *APIError.

const videoBase = "/connect/v1/video-projects"

// VideoObject is one JSON object from the API, kept as it came.
type VideoObject = map[string]any

func videoObject(raw json.RawMessage) (VideoObject, error) {
	out := VideoObject{}
	if len(raw) == 0 || string(raw) == "null" {
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func videoList(raw json.RawMessage) ([]VideoObject, error) {
	out := []VideoObject{}
	if len(raw) == 0 || string(raw) == "null" {
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func videoPath(projectID string, rest string) string {
	return videoBase + "/" + url.PathEscape(projectID) + rest
}

// ListVideoProjects lists the user's projects and those shared with them,
// optionally one property's.
func (c *Client) ListVideoProjects(ctx context.Context, token, propertyID string) ([]VideoObject, error) {
	q := url.Values{}
	if propertyID != "" {
		q.Set("propertyId", propertyID)
	}
	raw, err := c.apiDo(ctx, token, http.MethodGet, videoBase, q, nil)
	if err != nil {
		return nil, err
	}
	return videoList(raw)
}

// GetVideoProject returns the project laid out on its timeline.
func (c *Client) GetVideoProject(ctx context.Context, token, projectID string) (VideoObject, error) {
	raw, err := c.apiDo(ctx, token, http.MethodGet, videoPath(projectID, ""), url.Values{}, nil)
	if err != nil {
		return nil, err
	}
	return videoObject(raw)
}

// CreateVideoProject creates an empty project.
func (c *Client) CreateVideoProject(ctx context.Context, token string, body map[string]string) (VideoObject, error) {
	raw, err := c.apiDo(ctx, token, http.MethodPost, videoBase, url.Values{}, body)
	if err != nil {
		return nil, err
	}
	return videoObject(raw)
}

// EditVideoProject applies operations as one new version.
func (c *Client) EditVideoProject(ctx context.Context, token, projectID string, baseRevision *int64, operations []map[string]any) (VideoObject, error) {
	body := map[string]any{"operations": operations}
	if baseRevision != nil {
		body["baseRevision"] = *baseRevision
	}
	raw, err := c.apiDo(ctx, token, http.MethodPost, videoPath(projectID, "/edits"), url.Values{}, body)
	if err != nil {
		return nil, err
	}
	return videoObject(raw)
}

// AddVideoMedia starts adding media: source "property" or "url". The answer
// is the result, or a job (status running) when it takes longer than wait
// seconds.
func (c *Client) AddVideoMedia(ctx context.Context, token, projectID, source string, wait int, body map[string]any) (VideoObject, error) {
	path := "/media/from-property"
	if source == "url" {
		path = "/media/from-url"
	}
	q := url.Values{"wait": {strconv.Itoa(wait)}}
	raw, err := c.apiDo(ctx, token, http.MethodPost, videoPath(projectID, path), q, body)
	if err != nil {
		return nil, err
	}
	return videoObject(raw)
}

// GetVideoMediaJob checks a media job.
func (c *Client) GetVideoMediaJob(ctx context.Context, token, projectID, jobID string) (VideoObject, error) {
	raw, err := c.apiDo(ctx, token, http.MethodGet, videoPath(projectID, "/media/jobs/"+url.PathEscape(jobID)), url.Values{}, nil)
	if err != nil {
		return nil, err
	}
	return videoObject(raw)
}

// ListVideoProjectVersions lists saved versions, newest first.
func (c *Client) ListVideoProjectVersions(ctx context.Context, token, projectID string) ([]VideoObject, error) {
	raw, err := c.apiDo(ctx, token, http.MethodGet, videoPath(projectID, "/revisions"), url.Values{}, nil)
	if err != nil {
		return nil, err
	}
	return videoList(raw)
}

// DeleteVideoProject deletes the project; revision 0 means the current one.
func (c *Client) DeleteVideoProject(ctx context.Context, token, projectID string, revision int64) error {
	q := url.Values{}
	if revision > 0 {
		q.Set("revision", strconv.FormatInt(revision, 10))
	}
	_, err := c.apiDo(ctx, token, http.MethodDelete, videoPath(projectID, ""), q, nil)
	return err
}

// RestoreVideoVersion saves an earlier version again as the newest.
func (c *Client) RestoreVideoVersion(ctx context.Context, token, projectID string, revision int64, baseRevision *int64) (VideoObject, error) {
	body := map[string]any{}
	if baseRevision != nil {
		body["baseRevision"] = *baseRevision
	}
	raw, err := c.apiDo(ctx, token, http.MethodPost, videoPath(projectID, "/revisions/"+strconv.FormatInt(revision, 10)+"/restore"), url.Values{}, body)
	if err != nil {
		return nil, err
	}
	return videoObject(raw)
}

// ShareVideoProject shares a project with users, all with one role.
func (c *Client) ShareVideoProject(ctx context.Context, token, projectID string, userIDs []string, role string) (VideoObject, error) {
	raw, err := c.apiDo(ctx, token, http.MethodPost, videoPath(projectID, "/collaborators"), url.Values{}, map[string]any{"userIds": userIDs, "role": role})
	if err != nil {
		return nil, err
	}
	return videoObject(raw)
}

// UpdateVideoCollaborator changes someone's role.
func (c *Client) UpdateVideoCollaborator(ctx context.Context, token, projectID, userID, role string) (VideoObject, error) {
	raw, err := c.apiDo(ctx, token, http.MethodPatch, videoPath(projectID, "/collaborators/"+url.PathEscape(userID)), url.Values{}, map[string]string{"role": role})
	if err != nil {
		return nil, err
	}
	return videoObject(raw)
}

// RemoveVideoCollaborator removes someone, or the caller leaves.
func (c *Client) RemoveVideoCollaborator(ctx context.Context, token, projectID, userID string) (VideoObject, error) {
	raw, err := c.apiDo(ctx, token, http.MethodDelete, videoPath(projectID, "/collaborators/"+url.PathEscape(userID)), url.Values{}, nil)
	if err != nil {
		return nil, err
	}
	return videoObject(raw)
}
