package tools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rei1search/reisearch-mcp/internal/reisearch"
)

const (
	vProject = "0f8fad5b-d9cb-469f-a165-70867728950e"
	vJob     = "7c9e6679-7425-40de-944b-e07fc1f90ae7"
)

type fakeVideoAPI struct {
	mu    sync.Mutex
	calls []string
	polls int
	// jobAfter: polls before the job finishes; jobFails makes it fail.
	jobAfter int
	jobFails bool
	lastBody string
}

func (f *fakeVideoAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
	f.lastBody = string(body)
	w.Header().Set("Content-Type", "application/json")
	if r.Header.Get("Authorization") != "Bearer tok" {
		w.WriteHeader(401)
		w.Write([]byte(`{"error":"invalid authentication token"}`))
		return
	}
	base := "/connect/v1/video-projects/" + vProject
	switch {
	case r.Method == "POST" && r.URL.Path == base+"/media/from-url":
		w.WriteHeader(202)
		w.Write([]byte(`{"success":true,"data":{"jobId":"` + vJob + `","status":"running","statusUrl":"` + base + `/media/jobs/` + vJob + `"}}`))
	case r.Method == "POST" && r.URL.Path == base+"/media/from-property":
		w.Write([]byte(`{"success":true,"data":{"added":[{"id":"a1","name":"Kitchen","kind":"image"}],"skipped":[],"project":{"revision":2}}}`))
	case r.Method == "GET" && r.URL.Path == base+"/media/jobs/"+vJob:
		f.polls++
		switch {
		case f.polls < f.jobAfter:
			w.Write([]byte(`{"success":true,"data":{"jobId":"` + vJob + `","status":"running"}}`))
		case f.jobFails:
			w.Write([]byte(`{"success":true,"data":{"jobId":"` + vJob + `","status":"failed","error":{"status":400,"code":"BAD_REQUEST","message":"Item 1 has no url."}}}`))
		default:
			w.Write([]byte(`{"success":true,"data":{"jobId":"` + vJob + `","status":"done","result":{"added":[{"id":"v1","name":"Tour","kind":"video"}],"skipped":[]}}}`))
		}
	case r.Method == "POST" && r.URL.Path == base+"/edits":
		if strings.Contains(string(body), `"baseRevision":1`) {
			w.WriteHeader(409)
			w.Write([]byte(`{"success":false,"error":{"code":"REVISION_CONFLICT","message":"This project changed somewhere else."}}`))
			return
		}
		w.Write([]byte(`{"success":true,"data":{"results":[{"op":"add_clip","id":"c1"}],"project":{"revision":3}}}`))
	case r.Method == "GET" && r.URL.Path == "/connect/v1/video-projects":
		w.Write([]byte(`{"success":true,"data":[{"id":"` + vProject + `","name":"Tour"}]}`))
	case r.Method == "DELETE" && r.URL.Path == base:
		w.Write([]byte(`{"success":true,"data":null,"message":"Video project deleted."}`))
	default:
		w.WriteHeader(404)
		w.Write([]byte(`{"success":false,"error":{"code":"NOT_FOUND","message":"This video project doesn't exist in your account."}}`))
	}
}

func videoTestHandler(t *testing.T, f *fakeVideoAPI) (*PropertyHandler, context.Context) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	poll, budget := videoMediaPoll, videoMediaBudget
	videoMediaPoll, videoMediaBudget = 5*time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { videoMediaPoll, videoMediaBudget = poll, budget })
	return &PropertyHandler{client: reisearch.NewClient(srv.URL)}, context.WithValue(context.Background(), tokenContextKey, "tok")
}

func TestAddVideoMediaWaitsForTheJob(t *testing.T) {
	f := &fakeVideoAPI{jobAfter: 3}
	h, ctx := videoTestHandler(t, f)
	_, out, err := h.AddVideoMedia(ctx, nil, AddVideoMediaInput{ProjectID: vProject, Source: "url", Links: []VideoLink{{URL: "https://example.com/tour.mp4", Name: "Tour"}}})
	if err != nil {
		t.Fatal(err)
	}
	added, _ := out["added"].([]any)
	if len(added) != 1 || f.polls != 3 || !strings.Contains(f.calls[0], "wait=10") {
		t.Fatalf("result %v after %d polls, calls %v", out, f.polls, f.calls)
	}

	// Still running when the budget is spent: the job is handed back.
	f2 := &fakeVideoAPI{jobAfter: 1 << 30}
	h, ctx = videoTestHandler(t, f2)
	_, out, err = h.AddVideoMedia(ctx, nil, AddVideoMediaInput{ProjectID: vProject, Source: "url", Links: []VideoLink{{URL: "https://example.com/big.mp4"}}})
	if err != nil || out["jobId"] != vJob || out["status"] != "running" || !strings.Contains(out["message"].(string), "get_video_media_job") {
		t.Fatalf("running = %v %v", out, err)
	}

	f3 := &fakeVideoAPI{jobAfter: 1, jobFails: true}
	h, ctx = videoTestHandler(t, f3)
	if _, _, err = h.AddVideoMedia(ctx, nil, AddVideoMediaInput{ProjectID: vProject, Source: "url", Links: []VideoLink{{URL: "x"}}}); err == nil || !strings.Contains(err.Error(), "Item 1 has no url") {
		t.Fatalf("failed job = %v", err)
	}
}

func TestAddVideoMediaFromProperty(t *testing.T) {
	f := &fakeVideoAPI{}
	h, ctx := videoTestHandler(t, f)
	_, out, err := h.AddVideoMedia(ctx, nil, AddVideoMediaInput{ProjectID: vProject, Source: "property", Include: "photos"})
	if err != nil || len(out["added"].([]any)) != 1 || f.lastBody != `{"include":"photos"}` {
		t.Fatalf("property = %v %v body %s", out, err, f.lastBody)
	}
	for _, in := range []AddVideoMediaInput{
		{ProjectID: vProject, Source: "both"},
		{ProjectID: vProject, Source: "url"},
		{ProjectID: vProject, Source: "property", Links: []VideoLink{{URL: "x"}}},
		{ProjectID: "nope", Source: "property"},
	} {
		if _, _, err := h.AddVideoMedia(ctx, nil, in); err == nil {
			t.Errorf("accepted %+v", in)
		}
	}
	if len(f.calls) != 1 {
		t.Fatalf("bad input reached the API: %v", f.calls)
	}
}

func TestEditVideoProject(t *testing.T) {
	f := &fakeVideoAPI{}
	h, ctx := videoTestHandler(t, f)
	ops := []map[string]any{{"op": "add_clip", "assetId": "a1", "duration": 4}}
	_, out, err := h.EditVideoProject(ctx, nil, EditVideoProjectInput{ProjectID: vProject, Operations: ops})
	if err != nil || out["results"] == nil {
		t.Fatalf("edit = %v %v", out, err)
	}
	var sent map[string]any
	json.Unmarshal([]byte(f.lastBody), &sent)
	if _, has := sent["baseRevision"]; has {
		t.Fatal("sent a baseRevision that wasn't given")
	}
	one := int64(1)
	if _, _, err = h.EditVideoProject(ctx, nil, EditVideoProjectInput{ProjectID: vProject, BaseRevision: &one, Operations: ops}); err == nil || !strings.Contains(err.Error(), "NOTHING was changed") || !strings.Contains(err.Error(), "get_video_project") {
		t.Fatalf("conflict = %v", err)
	}
	for _, bad := range [][]map[string]any{nil, {{"assetId": "a1"}}} {
		if _, _, err := h.EditVideoProject(ctx, nil, EditVideoProjectInput{ProjectID: vProject, Operations: bad}); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}

func TestDeleteVideoProjectNeedsConfirm(t *testing.T) {
	f := &fakeVideoAPI{}
	h, ctx := videoTestHandler(t, f)
	if _, _, err := h.DeleteVideoProject(ctx, nil, DeleteVideoProjectInput{ProjectID: vProject}); err == nil || !strings.Contains(err.Error(), "NOT deleted") {
		t.Fatalf("unconfirmed = %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatal("deleted without confirm")
	}
	_, out, err := h.DeleteVideoProject(ctx, nil, DeleteVideoProjectInput{ProjectID: vProject, Confirm: true, Revision: 4})
	if err != nil || !out.Deleted || f.calls[0] != "DELETE /connect/v1/video-projects/"+vProject+"?revision=4" {
		t.Fatalf("delete = %v %v %v", out, err, f.calls)
	}
}

func TestVideoReadsAndErrors(t *testing.T) {
	f := &fakeVideoAPI{}
	h, ctx := videoTestHandler(t, f)
	_, list, err := h.ListVideoProjects(ctx, nil, ListVideoProjectsInput{PropertyID: "p1"})
	if err != nil || len(list.Projects) != 1 || f.calls[0] != "GET /connect/v1/video-projects?propertyId=p1" {
		t.Fatalf("list = %v %v %v", list, err, f.calls)
	}
	if _, _, err := h.GetVideoProject(ctx, nil, VideoProjectInput{ProjectID: "7c9e6679-7425-40de-944b-e07fc1f90ae8"}); err == nil || !strings.Contains(err.Error(), "list_video_projects") {
		t.Fatalf("not found = %v", err)
	}
	if _, _, err := h.GetVideoMediaJob(ctx, nil, VideoMediaJobInput{ProjectID: vProject, JobID: "x"}); err == nil {
		t.Fatal("bad job id accepted")
	}
}
