package tools

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rei1search/reisearch-mcp/internal/reisearch"
)

func TestVideoRestoreAndSharing(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		calls = append(calls, r.Method+" "+r.URL.Path+" "+string(body))
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"success":true,"data":{"revision":5,"collaborators":[]}}`))
	}))
	defer srv.Close()
	h := &PropertyHandler{client: reisearch.NewClient(srv.URL)}
	ctx := context.WithValue(context.Background(), tokenContextKey, "tok")
	base := "/connect/v1/video-projects/" + vProject

	four := int64(4)
	if _, out, err := h.RestoreVideoVersion(ctx, nil, RestoreVideoVersionInput{ProjectID: vProject, Revision: 2, BaseRevision: &four}); err != nil || out["revision"] != 5.0 || calls[0] != "POST "+base+"/revisions/2/restore "+`{"baseRevision":4}` {
		t.Fatalf("restore = %v %v %v", out, err, calls)
	}
	if _, _, err := h.ShareVideoProject(ctx, nil, ShareVideoProjectInput{ProjectID: vProject, UserIDs: []string{"u-2"}, Role: " Edit "}); err != nil || calls[1] != "POST "+base+"/collaborators "+`{"role":"edit","userIds":["u-2"]}` {
		t.Fatalf("share = %v %v", err, calls)
	}
	if _, _, err := h.UpdateVideoCollaborator(ctx, nil, UpdateVideoCollaboratorInput{ProjectID: vProject, UserID: "u-2", Role: "view"}); err != nil || calls[2] != "PATCH "+base+"/collaborators/u-2 "+`{"role":"view"}` {
		t.Fatalf("update = %v %v", err, calls)
	}
	if _, _, err := h.RemoveVideoCollaborator(ctx, nil, RemoveVideoCollaboratorInput{ProjectID: vProject, UserID: "u-2"}); err == nil || !strings.Contains(err.Error(), "NOT removed") {
		t.Fatalf("unconfirmed remove = %v", err)
	}
	if _, _, err := h.RemoveVideoCollaborator(ctx, nil, RemoveVideoCollaboratorInput{ProjectID: vProject, UserID: "u-2", Confirm: true}); err != nil || calls[3] != "DELETE "+base+"/collaborators/u-2 " {
		t.Fatalf("remove = %v %v", err, calls)
	}
	n := len(calls)
	for name, call := range map[string]func() error{
		"restore 0": func() error {
			_, _, e := h.RestoreVideoVersion(ctx, nil, RestoreVideoVersionInput{ProjectID: vProject})
			return e
		},
		"share owner": func() error {
			_, _, e := h.ShareVideoProject(ctx, nil, ShareVideoProjectInput{ProjectID: vProject, UserIDs: []string{"u-2"}, Role: "owner"})
			return e
		},
		"share no one": func() error {
			_, _, e := h.ShareVideoProject(ctx, nil, ShareVideoProjectInput{ProjectID: vProject, Role: "view"})
			return e
		},
		"share email": func() error {
			_, _, e := h.ShareVideoProject(ctx, nil, ShareVideoProjectInput{ProjectID: vProject, UserIDs: []string{"ann@x.com"}, Role: "view"})
			return e
		},
		"update bad id": func() error {
			_, _, e := h.UpdateVideoCollaborator(ctx, nil, UpdateVideoCollaboratorInput{ProjectID: vProject, UserID: "a b", Role: "view"})
			return e
		},
	} {
		if call() == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if len(calls) != n {
		t.Fatal("bad input reached the API")
	}
}
