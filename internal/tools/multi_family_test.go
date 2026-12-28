package tools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rei1search/reisearch-mcp/internal/reisearch"
)

// callTool runs one tool the way a real client does, against a stand-in API,
// and returns the result with the request body the API received.
func callTool(t *testing.T, name string, args map[string]any, status int, reply string) (*mcp.CallToolResult, map[string]any) {
	t.Helper()
	var got map[string]any
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Error(err)
			}
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	defer api.Close()

	ctx := context.Background()
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "v0.0.0"}, nil)
	Register(server, reisearch.NewClient(api.URL))
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0.0.0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	return res, got
}

func text(r *mcp.CallToolResult) string {
	raw, _ := json.Marshal(r)
	return string(raw)
}

func TestUpdateUnitSendsOnlyWhatWasGiven(t *testing.T) {
	mf := map[string]any{
		"laundry": nil,
		"units":   []any{map[string]any{"id": "A", "currentRent": 1300.0, "beds": 0.0}, map[string]any{"id": "B", "sqft": nil}},
	}
	res, got := callTool(t, "update_property", map[string]any{"propertyID": "p1", "multiFamily": mf}, 200,
		`{"success":true,"data":{"property":{"updatedAt":5,"multiFamily":{"units":[{"id":"A","currentRent":1300}]}},"changedFields":["multiFamily.units.A.currentRent"]}}`)
	if res.IsError {
		t.Fatal(text(res))
	}
	if want := map[string]any{"multiFamily": mf}; !reflect.DeepEqual(got, want) {
		t.Errorf("sent %v, want %v", got, want)
	}
	if !strings.Contains(text(res), "1300") {
		t.Errorf("the saved units are not returned: %s", text(res))
	}
	if res, got := callTool(t, "update_property", map[string]any{"propertyID": "p1", "multiFamily": map[string]any{"rooms": 1}}, 200, `{}`); !res.IsError || got != nil {
		t.Errorf("an unknown field reached the API: %v", got)
	}
}

func TestCreateFourplexInOneCall(t *testing.T) {
	units := []any{}
	for _, id := range []string{"A", "B", "C", "D"} {
		units = append(units, map[string]any{"id": id, "beds": 2.0, "baths": 1.0})
	}
	args := map[string]any{"dealType": "cash", "location": "1 Main St, Austin, TX 78701", "propertyType": "Fourplex", "multiFamily": map[string]any{"units": units}}
	res, got := callTool(t, "create_property", args, 201, `{"success":true,"data":{"propertyID":"p1","bedrooms":"8","multiFamily":{"units":[{"id":"A"}]}}}`)
	if res.IsError || !reflect.DeepEqual(got, args) {
		t.Errorf("sent %v, result %s", got, text(res))
	}
}

func TestRunCompsComingSoon(t *testing.T) {
	res, _ := callTool(t, "run_comps", map[string]any{"propertyID": "p1"}, 422,
		`{"success":false,"error":{"code":"COMING_SOON","message":"Comps for multifamily properties are coming soon. You were not charged."}}`)
	if res.IsError || !strings.Contains(text(res), "coming_soon") || !strings.Contains(text(res), "not charged") {
		t.Errorf("got %s", text(res))
	}
}
