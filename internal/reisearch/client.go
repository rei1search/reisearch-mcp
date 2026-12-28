package reisearch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	baseURL    string
	httpClient *http.Client
}

type CreatePropertyRequest struct {
	DealType          string  `json:"dealType"` // required
	Location          string  `json:"location"` // required
	Street            string  `json:"street,omitempty"`
	City              string  `json:"city,omitempty"`
	State             string  `json:"state,omitempty"`
	ZipCode           string  `json:"zipCode,omitempty"`
	CreativeStructure string  `json:"creativeStructure,omitempty"`
	PropertyType      string  `json:"propertyType,omitempty"`
	ListingPrice      float64 `json:"listingPrice,omitempty"`
	Lat               string  `json:"lat,omitempty"`
	Long              string  `json:"long,omitempty"`
	Bedrooms          string  `json:"bedrooms,omitempty"`
	Bathrooms         string  `json:"bathrooms,omitempty"`
	YearBuilt         string  `json:"yearBuilt,omitempty"`
	PropertySize      int64   `json:"propertySize,omitempty"`
	LotSize           int64   `json:"lotSize,omitempty"`

	MultiFamily *MultiFamilyPatch `json:"multiFamily,omitempty"`
}

type Property struct {
	PropertyID        string  `json:"propertyID"`
	Street            string  `json:"street"`
	City              string  `json:"city"`
	State             string  `json:"state"`
	ZipCode           string  `json:"zipCode"`
	DealType          string  `json:"dealType"`
	CreativeStructure string  `json:"creativeStructure"`
	ListingPrice      float64 `json:"listingPrice"`
	PropertyType      string  `json:"propertyType"`
	Location          string  `json:"location"`
	CreatedAt         int64   `json:"createdAt"`
	UserID            string  `json:"userID"`
	Bedrooms          string  `json:"bedrooms"`
	Bathrooms         string  `json:"bathrooms"`

	MultiFamily map[string]any `json:"multiFamily,omitempty"`
}

type createPropertyResponse struct {
	Success bool     `json:"success"`
	Message string   `json:"message"`
	Data    Property `json:"data"`
}

type CreateNoteRequest struct {
	Text             string   `json:"text"`
	MentionedUserIDs []string `json:"mentioned_userIDs"`
}

type createNoteResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Data    Note   `json:"data"`
}
type Note struct {
	Id               string   `json:"id"`
	UserID           string   `json:"userID"`
	PropertyID       string   `json:"propertyID"`
	Text             string   `json:"text"`
	MentionedUserIDs []string `json:"mentioned_userIDs"`
	CreatedAt        int64    `json:"createdAt"`
	UpdatedAt        int64    `json:"updatedAt"`
}

// NotesPage is the paginated "data" payload the notes list endpoint returns:
// a batch of notes plus an opaque cursor for the next page (empty when there
// are no more).
type NotesPage struct {
	Notes     []Note `json:"notes"`
	NextToken string `json:"next_token"`
}

type getNotesResponse struct {
	Success bool      `json:"success"`
	Message string    `json:"message"`
	Data    NotesPage `json:"data"`
}

// SharePropertyRequest is the POST /property/{id}/share body. UserID is the
// collaborator to add; Actions is an optional custom permission list — omit it
// to let the backend grant the defaults (property:View, property:Edit,
// property:AddUserToDeal).
type SharePropertyRequest struct {
	UserID  string   `json:"userID"`
	Actions []string `json:"actions,omitempty"`
}

// SharedProperty is the share record returned on success. The backend also
// emits internal DynamoDB sort keys (statusSorted, etc.); we drop them here
// since they aren't useful to the caller.
type SharedProperty struct {
	ID         string `json:"id"`
	OwnerID    string `json:"ownerId"`
	UserID     string `json:"userId"`
	PropertyID string `json:"propertyId"`
	CreatedAt  int64  `json:"createdAt"`
	UpdatedAt  int64  `json:"updatedAt"`
}

type sharePropertyResponse struct {
	Success bool           `json:"success"`
	Message string         `json:"message"`
	Data    SharedProperty `json:"data"`
}

// SharedPropertiesPage is the tool-output shape for the property list endpoint:
// a batch of shared-property records (each carrying its full nested property)
// plus an opaque cursor for the next page (empty when there are no more). Each
// item is passed through as a generic map rather than mirroring the large,
// deeply-nested backend property model.
type SharedPropertiesPage struct {
	Properties []map[string]interface{} `json:"properties"`
	LastKey    string                   `json:"lastKey"`
}

// getSharedPropertiesResponse mirrors the backend's actual envelope, which
// double-nests: the standard {success, message, data} wrapper, whose "data" is
// itself {"data": [...items...], "lastKey": "<cursor>"}.
type getSharedPropertiesResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Data    struct {
		Data    []map[string]interface{} `json:"data"`
		LastKey string                   `json:"lastKey"`
	} `json:"data"`
}

// CompsResult is the tool-output shape for the comps read endpoint. The read
// always succeeds at the HTTP level; Status ("ready", "in_progress",
// "no_comps_yet", "no_results", "failed", "cancelled") and Message describe the
// actual state. Comps may already carry results even while Status is
// "in_progress", because workers save each comp as it finishes. Each comp is
// passed through as a generic map (the backend emits a dynamic near-full
// passthrough of its comp model minus internal-only fields).
type CompsResult struct {
	Status  string                   `json:"status"`
	Message string                   `json:"message"`
	Comps   []map[string]interface{} `json:"comps"`
}

type getCompsResponse struct {
	Success bool        `json:"success"`
	Message string      `json:"message"`
	Data    CompsResult `json:"data"`
}

// RunCompsRequest is the POST /run-comps body. The only input is the property
// id — the backend loads that property and builds the comp subject (address,
// geo, beds/baths) itself. One run covers all exit strategies — there is no
// compType.
type RunCompsRequest struct {
	PropertyID string `json:"propertyId"`
}

// RunCompsResult is the tool-output shape for the run endpoint. Running comps is
// billed and asynchronous. The backend returns different HTTP codes per billing
// outcome (202/400/402/404/409/502) but always the same {status,message} body,
// so we normalize every modeled outcome into this struct. Status is one of
// "in_progress", "insufficient_credits", "already_in_progress",
// "invalid_request", "no_billing_account", or "temporarily_unavailable".
type RunCompsResult struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

// runCompsEnvelope captures both placements of the RunCompsResult: `data` on
// success (202) and `error.details` for the modeled billing outcomes. For
// PROPERTY_NOT_FOUND (404) there is no `details`, so we fall back to error.code
// and error.message.
type runCompsEnvelope struct {
	Data  *RunCompsResult `json:"data"`
	Error *struct {
		Code    string          `json:"code"`
		Message string          `json:"message"`
		Details *RunCompsResult `json:"details"`
	} `json:"error"`
}

func NewClient(baseUrl string) *Client {
	return &Client{
		baseURL:    baseUrl,
		httpClient: &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *Client) CreateNote(ctx context.Context, token, propertyID string, req CreateNoteRequest) (*Note, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	requrl := c.baseURL + "/connect/v1/property/" + url.PathEscape(propertyID) + "/note/"
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, requrl, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	//sending the api request

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}

	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusCreated {
		return nil, fmt.Errorf("create note for property failed: status %d, body %s", resp.StatusCode, respBody)
	}

	// decode the envelopes and return the inner property
	var parsed createNoteResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, err
	}
	return &parsed.Data, nil

}

// ShareProperty adds a user as a collaborator on a property and grants them
// permissions; the backend also sends the added user a property_shared
// notification. Success is HTTP 200 with the share record. Every modeled
// failure (already shared, target is the owner, no permission, property not
// found) comes back as a non-200 with the standard error envelope, which we
// surface as a Go error carrying the response body.
func (c *Client) ShareProperty(ctx context.Context, token, propertyID string, req SharePropertyRequest) (*SharedProperty, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	requrl := c.baseURL + "/connect/v1/property/" + url.PathEscape(propertyID) + "/share"
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, requrl, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("share property failed: status %d, body %s", resp.StatusCode, respBody)
	}

	var parsed sharePropertyResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, err
	}
	return &parsed.Data, nil
}

func (c *Client) GetNotes(ctx context.Context, token, propertyID, cursor string, limit int) (*NotesPage, error) {
	// Only send params the caller actually provided; the backend defaults
	// limit to 10 on its own, so an omitted limit means "use the default"
	// rather than "return 0 notes".
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if cursor != "" {
		q.Set("cursor", cursor)
	}

	requrl := c.baseURL + "/connect/v1/property/" + url.PathEscape(propertyID) + "/note/"
	if encoded := q.Encode(); encoded != "" {
		requrl += "?" + encoded
	}

	// GET has no body.
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, requrl, nil)
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get notes for property failed: status %d, body %s", resp.StatusCode, respBody)
	}

	// decode the envelope and return the inner page (notes + next_token)
	var parsed getNotesResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, err
	}
	return &parsed.Data, nil
}

type getPropertyDetailsResponse struct {
	Success bool                   `json:"success"`
	Message string                 `json:"message"`
	Data    map[string]interface{} `json:"data"`
}

// GetPropertyDetails fetches a property's full core + deal-structure payload.
// The backend "data" is a large, deeply-nested object ({property_detail,
// deal_structure}), so we pass it through as a generic map rather than
// mirroring ~25+ backend model types.
func (c *Client) GetSharedProperties(ctx context.Context, token string, limit int, ownership, status, lastKey string) (*SharedPropertiesPage, error) {
	// Only send params the caller actually provided; the backend defaults
	// limit to 10 on its own.
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if ownership != "" {
		q.Set("ownership", ownership)
	}
	if status != "" {
		q.Set("status", status)
	}
	if lastKey != "" {
		q.Set("lastKey", lastKey)
	}

	requrl := c.baseURL + "/connect/v1/property/list"
	if encoded := q.Encode(); encoded != "" {
		requrl += "?" + encoded
	}

	// GET has no body.
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, requrl, nil)
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get shared properties failed: status %d, body %s", resp.StatusCode, respBody)
	}

	// decode the double-nested envelope, then flatten into the clean page shape
	var parsed getSharedPropertiesResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, err
	}
	return &SharedPropertiesPage{
		Properties: parsed.Data.Data,
		LastKey:    parsed.Data.LastKey,
	}, nil
}

// PropertySearchParams holds the wire-ready query parameters for a property
// search. Every field is optional; empty strings and false bools are omitted.
// Multi-value fields (HomeTypes, DealTypes, Tags) are comma-separated strings,
// already joined by the caller. Numeric fields stay as strings — the backend
// parses them and silently skips any that don't parse.
type PropertySearchParams struct {
	Address   string
	City      string
	ZipCode   string
	HomeTypes string
	YearBuilt string
	DealTypes string
	MinPrice  string
	MaxPrice  string
	Beds      string
	ExactBed  bool
	Baths     string
	ExactBath bool
	Tags      string
	Limit     string
}

// SearchProperties searches the caller's own and shared draft properties by
// location and filters. It's a GET with every parameter in the query string
// and no body. The response is NOT the standard envelope: on
// success it's a bare JSON array of property objects, so we decode it directly.
// A failure comes back as HTTP 502 with {"error": "..."}.
func (c *Client) SearchProperties(ctx context.Context, token string, p PropertySearchParams) ([]map[string]interface{}, error) {
	q := url.Values{}
	set := func(key, val string) {
		if val != "" {
			q.Set(key, val)
		}
	}
	set("address", p.Address)
	set("city", p.City)
	set("zipCode", p.ZipCode)
	set("homeTypes", p.HomeTypes)
	set("yearBuilt", p.YearBuilt)
	set("dealTypes", p.DealTypes)
	set("minPrice", p.MinPrice)
	set("maxPrice", p.MaxPrice)
	set("beds", p.Beds)
	set("baths", p.Baths)
	set("tags", p.Tags)
	set("limit", p.Limit)
	// The exact-match flags default to "or more"; only send them when true.
	if p.ExactBed {
		q.Set("exactBed", "true")
	}
	if p.ExactBath {
		q.Set("exactBath", "true")
	}

	requrl := c.baseURL + "/connect/v1/search/property"
	if encoded := q.Encode(); encoded != "" {
		requrl += "?" + encoded
	}

	// GET with the params in the query string and no body.
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, requrl, nil)
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("search properties failed: status %d, body %s", resp.StatusCode, respBody)
	}

	// Success is a bare JSON array (an empty result set is []), not an envelope.
	var results []map[string]interface{}
	if err := json.Unmarshal(respBody, &results); err != nil {
		return nil, err
	}
	return results, nil
}

// ConnectionSearchResult is the raw (non-enveloped) body of the user/connection
// search endpoint: unlike most endpoints it does NOT use the standard
// {success,data,message} envelope, so we decode it directly. Total is the count
// in THIS page (not a global total); NextCursor is empty when there are no more
// pages and only advances in LIST mode.
type ConnectionSearchResult struct {
	Connections []Connection `json:"connections"`
	Total       int          `json:"total"`
	Size        int          `json:"size"`
	NextCursor  string       `json:"next_cursor"`
	Message     string       `json:"message"`
}

// Connection is one entry in a connection search: the connection's profile plus
// the relationship state. Status and Direction are opaque strings passed through
// from the search service.
type Connection struct {
	User      ConnectionUser `json:"user"`
	Status    string         `json:"status"`
	Direction string         `json:"direction"`
}

// ConnectionUser is a connection's public profile. Its ID is what you pass as
// userID to ShareProperty.
type ConnectionUser struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Expertise string `json:"expertise"`
	City      string `json:"city"`
	Email     string `json:"email"`
	Username  string `json:"username"`
	Img       string `json:"img"`
}

// SearchUsers searches the authenticated user's connections (their own network,
// not all users). The backend infers the search mode from which params are set:
// none => LIST (paginated via lastCursor), name => NAME, expertise and/or city
// => FILTER. size caps the page (default 15, max 50 server-side). The response
// is raw JSON (no envelope); a failure comes back as a non-200 with a
// {"error": "..."} body, which we surface as an error.
func (c *Client) SearchUsers(ctx context.Context, token, name, expertise, city string, size int, lastCursor string) (*ConnectionSearchResult, error) {
	q := url.Values{}
	if name != "" {
		q.Set("name", name)
	}
	if expertise != "" {
		q.Set("expertise", expertise)
	}
	if city != "" {
		q.Set("city", city)
	}
	if size > 0 {
		q.Set("size", strconv.Itoa(size))
	}
	if lastCursor != "" {
		q.Set("lastCursor", lastCursor)
	}

	requrl := c.baseURL + "/connect/v1/search/connections"
	if encoded := q.Encode(); encoded != "" {
		requrl += "?" + encoded
	}

	// GET has no body.
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, requrl, nil)
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("search users failed: status %d, body %s", resp.StatusCode, respBody)
	}

	// Raw body (not the standard envelope) — decode directly.
	var result ConnectionSearchResult
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// createFolderResponse decodes the standard envelope; the created folder object
// lives under `data`. Its exact shape is left dynamic (map) since we only pass
// it back through to the caller.
type createFolderResponse struct {
	Data map[string]interface{} `json:"data"`
}

// CreateFolder creates a folder for the caller. Like the search endpoint, the
// params go in the query string (name is required; parentID nests the new
// folder under an existing one) and the body is empty. Returns the created
// folder object on HTTP 201.
func (c *Client) CreateFolder(ctx context.Context, token, name, parentID, description string) (map[string]interface{}, error) {
	q := url.Values{}
	q.Set("name", name)
	if parentID != "" {
		q.Set("folder_id", parentID)
	}
	if description != "" {
		q.Set("description", description)
	}

	requrl := c.baseURL + "/connect/v1/folders?" + q.Encode()

	// POST with an empty body — the handler reads params from the query string.
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, requrl, nil)
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusCreated {
		return nil, fmt.Errorf("create folder failed: status %d, body %s", resp.StatusCode, respBody)
	}

	var parsed createFolderResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, err
	}
	return parsed.Data, nil
}

// NotificationsPage is the clean, tool-facing shape for a page of notifications.
type NotificationsPage struct {
	Items      []map[string]interface{} `json:"items"`
	NextCursor string                   `json:"nextCursor,omitempty"`
}

// getUnreadNotificationsResponse decodes the standard envelope; the page lives
// under `data`.
type getUnreadNotificationsResponse struct {
	Data NotificationsPage `json:"data"`
}

// GetUnreadNotifications returns the caller's active (non-dismissed) unread
// notifications, paginated. limit defaults to 20 (max 100) server-side when
// omitted; cursor pages through results.
func (c *Client) GetUnreadNotifications(ctx context.Context, token string, limit int, cursor string) (*NotificationsPage, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if cursor != "" {
		q.Set("cursor", cursor)
	}

	requrl := c.baseURL + "/connect/v1/notifications/unread"
	if encoded := q.Encode(); encoded != "" {
		requrl += "?" + encoded
	}

	// GET has no body.
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, requrl, nil)
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get unread notifications failed: status %d, body %s", resp.StatusCode, respBody)
	}

	var parsed getUnreadNotificationsResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, err
	}
	return &parsed.Data, nil
}

// GetComps reads the latest comp report for a property under a given comp type
// (exit strategy, e.g. "sold", "rental"). Both propertyID and compType are
// required by the backend. The call returns HTTP 200 regardless of state; the
// caller inspects CompsResult.Status to know what actually happened.
func (c *Client) GetComps(ctx context.Context, token, propertyID, compType string) (*CompsResult, error) {
	q := url.Values{}
	q.Set("propertyId", propertyID)
	q.Set("compType", compType)

	requrl := c.baseURL + "/connect/v1/comps?" + q.Encode()

	// GET has no body.
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, requrl, nil)
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get comps failed: status %d, body %s", resp.StatusCode, respBody)
	}

	var parsed getCompsResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, err
	}
	return &parsed.Data, nil
}

// RunComps starts a (billed, asynchronous) comp generation job for the subject
// property. Every outcome the backend models — accepted plus the billing/
// validation cases — comes back as a normal *RunCompsResult (read its Status).
// Only auth/transport failures or an unrecognizable body return a Go error.
func (c *Client) RunComps(ctx context.Context, token string, req RunCompsRequest) (*RunCompsResult, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	requrl := c.baseURL + "/connect/v1/run-comps"
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, requrl, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var env runCompsEnvelope
	if err := json.Unmarshal(respBody, &env); err != nil {
		return nil, fmt.Errorf("run comps failed: status %d, body %s", resp.StatusCode, respBody)
	}
	// Success (202) carries the result in `data`; modeled billing/validation
	// outcomes carry it in `error.details`. Either is a valid result to surface.
	if env.Data != nil && env.Data.Status != "" {
		return env.Data, nil
	}
	if env.Error != nil && env.Error.Details != nil && env.Error.Details.Status != "" {
		return env.Error.Details, nil
	}
	// PROPERTY_NOT_FOUND (404) is returned as an error envelope with no
	// `details`, so map it to a clean status using the human-readable message.
	if env.Error != nil && env.Error.Code == "PROPERTY_NOT_FOUND" {
		return &RunCompsResult{Status: "property_not_found", Message: env.Error.Message}, nil
	}
	if env.Error != nil && env.Error.Code == "COMING_SOON" {
		return &RunCompsResult{Status: "coming_soon", Message: env.Error.Message}, nil
	}
	// Nothing we recognize (e.g. 401 auth failure) — surface as an error.
	return nil, fmt.Errorf("run comps failed: status %d, body %s", resp.StatusCode, respBody)
}

func (c *Client) GetPropertyDetails(ctx context.Context, token, propertyID string) (map[string]interface{}, error) {
	requrl := c.baseURL + "/connect/v1/property/details/" + url.PathEscape(propertyID)

	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, requrl, nil)
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get property details failed: status %d, body %s", resp.StatusCode, respBody)
	}

	var parsed getPropertyDetailsResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, err
	}
	return parsed.Data, nil
}

func (c *Client) CreateProperty(ctx context.Context, token string, req CreatePropertyRequest) (*Property, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/connect/v1/property", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	//sending the api request

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}

	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusCreated {
		return nil, fmt.Errorf("create property failed: status %d, body %s", resp.StatusCode, respBody)
	}

	// decode the envelopes and return the inner property
	var parsed createPropertyResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, err
	}
	return &parsed.Data, nil

}

// --- CRM (push a lead to the connected GoHighLevel CRM) ---

// CRMContact is the nested contact block of a CRM push. ContactType is required
// (property_owner|agent|jv_partner|bird_dog|buyer). UseStoredData is a *bool so
// we can tell "unset" (nil → omitted → backend default true) apart from an
// explicit false; a plain bool would zero-value to false and silently flip that
// default.
type CRMContact struct {
	ContactType   string   `json:"contactType"`
	UseStoredData *bool    `json:"useStoredData,omitempty"`
	FirstName     string   `json:"firstName,omitempty"`
	LastName      string   `json:"lastName,omitempty"`
	Email         string   `json:"email,omitempty"`
	Phone         string   `json:"phone,omitempty"`
	AssignedTo    string   `json:"assignedTo,omitempty"`
	Tags          []string `json:"tags,omitempty"`
	Notes         []string `json:"notes,omitempty"`
}

// CRMOpportunity is the optional opportunity block. When present, all three
// fields are required by the backend.
type CRMOpportunity struct {
	PipelineID string `json:"pipelineId"`
	Name       string `json:"name"`
	Status     string `json:"status"`
}

// CRMPushRequest is the POST /crm/contacts body.
type CRMPushRequest struct {
	PropertyID  string          `json:"propertyId"`
	LocationID  string          `json:"locationId,omitempty"`
	Contact     CRMContact      `json:"contact"`
	Opportunity *CRMOpportunity `json:"opportunity,omitempty"`
}

// CRMPushOpportunity is the opportunity outcome nested in a push result. An
// opportunity failure does NOT fail the push, so Created may be false with a
// human-readable Error even on a 201.
type CRMPushOpportunity struct {
	Created       bool   `json:"created"`
	OpportunityID string `json:"opportunityId,omitempty"`
	Error         string `json:"error,omitempty"`
}

// CRMPushResult is the normalized outcome of a push. Status is "created" on
// success (the contact fields are populated) or a lowercased backend error code
// on a modeled failure ("already_in_crm", "crm_rejected", "location_required",
// …), in which case Message and Details describe it. This lets the tool return
// expected CRM outcomes as data the agent can branch on, instead of a hard Go
// error. Details is a verbatim passthrough of the backend's error.details, so
// richer reasons the backend adds later (e.g. reason:"duplicate_email") surface
// automatically with no change here. ContactSource is "property" (identity came
// from the property's stored data) or "request" (from the contact block).
type CRMPushResult struct {
	Status        string                 `json:"status"`
	Message       string                 `json:"message,omitempty"`
	ContactID     string                 `json:"contactId,omitempty"`
	LocationID    string                 `json:"locationId,omitempty"`
	PropertyID    string                 `json:"propertyId,omitempty"`
	ContactSource string                 `json:"contactSource,omitempty"`
	Opportunity   *CRMPushOpportunity    `json:"opportunity,omitempty"`
	Details       map[string]interface{} `json:"details,omitempty"`
}

// crmPushData is the success payload carried under `data`.
type crmPushData struct {
	ContactID     string              `json:"contactId"`
	LocationID    string              `json:"locationId"`
	PropertyID    string              `json:"propertyId"`
	ContactSource string              `json:"contactSource"`
	Opportunity   *CRMPushOpportunity `json:"opportunity,omitempty"`
}

// crmPushEnvelope captures both a success (`data`) and a modeled failure
// (`error`) so PushToCRM can normalize either into a CRMPushResult.
type crmPushEnvelope struct {
	Success bool         `json:"success"`
	Message string       `json:"message"`
	Data    *crmPushData `json:"data"`
	Error   *struct {
		Code    string                 `json:"code"`
		Message string                 `json:"message"`
		Details map[string]interface{} `json:"details"`
	} `json:"error"`
}

// PushToCRM pushes a property to the caller's connected CRM as a new contact
// (optionally creating an opportunity and attaching notes). It returns a
// normalized CRMPushResult: Status "created" on success, or a lowercased error
// code (already_in_crm, crm_rejected, location_required, …) with Message and
// Details for a modeled failure. Only a transport failure or an unrecognizable
// body returns a Go error.
func (c *Client) PushToCRM(ctx context.Context, token string, req CRMPushRequest) (*CRMPushResult, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	requrl := c.baseURL + "/connect/v1/crm/contacts"
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, requrl, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	// Normalize the envelope into a structured outcome. A success carries
	// `data`; a modeled failure carries `error.code`. Only a transport failure
	// or an unrecognizable body becomes a Go error.
	var env crmPushEnvelope
	if err := json.Unmarshal(respBody, &env); err != nil {
		return nil, fmt.Errorf("push to crm failed: status %d, body %s", resp.StatusCode, respBody)
	}

	if env.Success && env.Data != nil {
		return &CRMPushResult{
			Status:        "created",
			Message:       env.Message,
			ContactID:     env.Data.ContactID,
			LocationID:    env.Data.LocationID,
			PropertyID:    env.Data.PropertyID,
			ContactSource: env.Data.ContactSource,
			Opportunity:   env.Data.Opportunity,
		}, nil
	}

	// Modeled failure: surface the backend's error code as a status plus its
	// message and details (passed through verbatim), not a Go error.
	if env.Error != nil && env.Error.Code != "" {
		return &CRMPushResult{
			Status:  strings.ToLower(env.Error.Code),
			Message: env.Error.Message,
			Details: env.Error.Details,
		}, nil
	}

	return nil, fmt.Errorf("push to crm failed: status %d, body %s", resp.StatusCode, respBody)
}

// crmGet is a shared helper for the read-only CRM picker endpoints: a GET with
// an optional locationId query param that decodes the standard envelope's `data`
// into out. Non-200 is surfaced as a Go error carrying the body.
func (c *Client) crmGet(ctx context.Context, token, path, locationID string, out interface{}) error {
	q := url.Values{}
	if locationID != "" {
		q.Set("locationId", locationID)
	}
	requrl := c.baseURL + path
	if encoded := q.Encode(); encoded != "" {
		requrl += "?" + encoded
	}

	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, requrl, nil)
	if err != nil {
		return err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("crm get %s failed: status %d, body %s", path, resp.StatusCode, respBody)
	}

	// Standard envelope: pull `data` out and decode it into the caller's struct.
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(respBody, &env); err != nil {
		return err
	}
	return json.Unmarshal(env.Data, out)
}

// CRMConnectionsResult lists the caller's connected CRM accounts. Each entry has
// locationId, accountName, and connectedAt (passed through as a map since the
// exact shape isn't pinned down here).
type CRMConnectionsResult struct {
	Connections []map[string]interface{} `json:"connections"`
	Total       int                      `json:"total"`
}

func (c *Client) GetCRMConnections(ctx context.Context, token string) (*CRMConnectionsResult, error) {
	var out CRMConnectionsResult
	if err := c.crmGet(ctx, token, "/connect/v1/crm/connections", "", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CRMUsersResult lists assignable CRM users for a location. Each entry has id,
// name, email.
type CRMUsersResult struct {
	LocationID string                   `json:"locationId"`
	Users      []map[string]interface{} `json:"users"`
	Total      int                      `json:"total"`
}

func (c *Client) GetCRMUsers(ctx context.Context, token, locationID string) (*CRMUsersResult, error) {
	var out CRMUsersResult
	if err := c.crmGet(ctx, token, "/connect/v1/crm/users", locationID, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CRMTagsResult lists the tag names available in a CRM location.
type CRMTagsResult struct {
	LocationID string   `json:"locationId"`
	Tags       []string `json:"tags"`
	Total      int      `json:"total"`
}

func (c *Client) GetCRMTags(ctx context.Context, token, locationID string) (*CRMTagsResult, error) {
	var out CRMTagsResult
	if err := c.crmGet(ctx, token, "/connect/v1/crm/tags", locationID, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CRMPipelinesResult lists the pipelines (and their stages) in a CRM location.
// Each pipeline has id, name, and stages [{id, name, position}].
type CRMPipelinesResult struct {
	LocationID string                   `json:"locationId"`
	Pipelines  []map[string]interface{} `json:"pipelines"`
	Total      int                      `json:"total"`
}

func (c *Client) GetCRMPipelines(ctx context.Context, token, locationID string) (*CRMPipelinesResult, error) {
	var out CRMPipelinesResult
	if err := c.crmGet(ctx, token, "/connect/v1/crm/pipelines", locationID, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CRMCreateOpportunityRequest is the POST /crm/opportunities body. Everything
// but LocationID is required.
type CRMCreateOpportunityRequest struct {
	LocationID string `json:"locationId,omitempty"`
	PipelineID string `json:"pipelineId"`
	ContactID  string `json:"contactId"`
	Name       string `json:"name"`
	Status     string `json:"status"`
}

// CRMOpportunityResult is the data payload from creating an opportunity for an
// existing contact.
type CRMOpportunityResult struct {
	OpportunityID string `json:"opportunityId"`
	LocationID    string `json:"locationId"`
	PipelineID    string `json:"pipelineId"`
	ContactID     string `json:"contactId"`
	Name          string `json:"name"`
	Status        string `json:"status"`
}

type crmOpportunityResponse struct {
	Success bool                 `json:"success"`
	Message string               `json:"message"`
	Data    CRMOpportunityResult `json:"data"`
}

// CreateCRMOpportunity creates an opportunity for a contact that already exists
// in the CRM (typically to retry after a non-fatal opportunity failure during a
// push). Success is HTTP 201; modeled failures come back as non-201s with the
// standard error envelope, surfaced as a Go error carrying the body.
func (c *Client) CreateCRMOpportunity(ctx context.Context, token string, req CRMCreateOpportunityRequest) (*CRMOpportunityResult, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	requrl := c.baseURL + "/connect/v1/crm/opportunities"
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, requrl, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusCreated {
		return nil, fmt.Errorf("create crm opportunity failed: status %d, body %s", resp.StatusCode, respBody)
	}

	var parsed crmOpportunityResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, err
	}
	return &parsed.Data, nil
}

// crmAddNoteRequest is the POST body for adding a note to a pushed contact.
type crmAddNoteRequest struct {
	Note       string `json:"note"`
	LocationID string `json:"locationId,omitempty"`
}

// CRMAddNoteResult is the data payload from adding a note to the contact a
// previous push created.
type CRMAddNoteResult struct {
	PropertyID string `json:"propertyId"`
	ContactID  string `json:"contactId"`
	LocationID string `json:"locationId"`
}

type crmAddNoteResponse struct {
	Success bool             `json:"success"`
	Message string           `json:"message"`
	Data    CRMAddNoteResult `json:"data"`
}

// AddCRMNote adds a note to the CRM contact created by a previous push of the
// property. Success is HTTP 201. A property that was never pushed comes back as
// 404 PROPERTY_NOT_IN_CRM (a non-201), surfaced as a Go error carrying the body.
func (c *Client) AddCRMNote(ctx context.Context, token, propertyID, note, locationID string) (*CRMAddNoteResult, error) {
	body, err := json.Marshal(crmAddNoteRequest{Note: note, LocationID: locationID})
	if err != nil {
		return nil, err
	}

	requrl := c.baseURL + "/connect/v1/crm/properties/" + url.PathEscape(propertyID) + "/crm-notes"
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, requrl, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusCreated {
		return nil, fmt.Errorf("add crm note failed: status %d, body %s", resp.StatusCode, respBody)
	}

	var parsed crmAddNoteResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, err
	}
	return &parsed.Data, nil
}

// CallActivityResult is the shape of GET /crm/property-call-activity/{id}: the
// CRM contacts linked to a property, each enriched with its call activity. Each
// record ({locationId, contactId, accountName, callData}) is a dynamic map since
// callData is a verbatim upstream passthrough.
type CallActivityResult struct {
	PropertyID string                   `json:"propertyId"`
	UserID     string                   `json:"userId"`
	HasAccess  bool                     `json:"hasAccess"`
	Count      int                      `json:"count"`
	Records    []map[string]interface{} `json:"records"`
}

// GetPropertyCallActivity lists the CRM contacts linked to a property with their
// call activity. The property id goes in the path; there is no locationId.
func (c *Client) GetPropertyCallActivity(ctx context.Context, token, propertyID string) (*CallActivityResult, error) {
	var out CallActivityResult
	path := "/connect/v1/crm/property-call-activity/" + url.PathEscape(propertyID)
	if err := c.crmGet(ctx, token, path, "", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetCallData fetches one call's full detail. callID contains a '#', so it must
// be percent-encoded (url.PathEscape → %23) or everything after '#' is dropped
// as a URL fragment. contactID and locationID are required query params.
func (c *Client) GetCallData(ctx context.Context, token, callID, contactID, locationID string) (map[string]interface{}, error) {
	q := url.Values{}
	q.Set("contactId", contactID)
	q.Set("locationId", locationID)
	requrl := c.baseURL + "/connect/v1/crm/call-data/" + url.PathEscape(callID) + "?" + q.Encode()

	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, requrl, nil)
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get call data failed: status %d, body %s", resp.StatusCode, respBody)
	}
	var env struct {
		Data map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal(respBody, &env); err != nil {
		return nil, err
	}
	return env.Data, nil
}

// ---------------------------------------------------------------------------
// Folders
// ---------------------------------------------------------------------------
//
// The folder endpoints follow the same envelope as the rest of the API
// ({success, message, data}). The payload shapes are dynamic maps: we only pass
// them back through to the caller, so mirroring the large backend models buys
// nothing. These query-param methods mirror CreateFolder.

// folderDataResponse decodes the standard envelope, leaving `data` dynamic.
type folderDataResponse struct {
	Data map[string]interface{} `json:"data"`
}

// FolderListPage is the tool-facing shape for the paginated root-folder listing
// endpoints (/folders/all and /folders/created). The backend nests
// {data: {folders, last_key, count}} under the standard envelope; we flatten it.
// Drilling into a single folder is a different endpoint/shape — see FolderDetail.
type FolderListPage struct {
	Folders []map[string]interface{} `json:"folders"`
	LastKey string                   `json:"lastKey,omitempty"`
	Count   int                      `json:"count,omitempty"`
}

type folderListResponse struct {
	Data struct {
		Folders []map[string]interface{} `json:"folders"`
		LastKey string                   `json:"last_key"`
		Count   int                      `json:"count"`
	} `json:"data"`
}

// listFoldersAtPath is the shared body for the paginated root-folder listing
// endpoints (/folders/all and /folders/created), which share the same envelope.
func (c *Client) listFoldersAtPath(ctx context.Context, token, path string, limit int, lastKey string) (*FolderListPage, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if lastKey != "" {
		q.Set("last_key", lastKey)
	}

	requrl := c.baseURL + path
	if encoded := q.Encode(); encoded != "" {
		requrl += "?" + encoded
	}

	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, requrl, nil)
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("list folders %s failed: status %d, body %s", path, resp.StatusCode, respBody)
	}

	var parsed folderListResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, err
	}
	return &FolderListPage{
		Folders: parsed.Data.Folders,
		LastKey: parsed.Data.LastKey,
		Count:   parsed.Data.Count,
	}, nil
}

// ListFolders lists the caller's ROOT folders — every root folder they can
// access, including ones shared with them. /folders/all no longer drills into a
// folder (the folder_id param is ignored); use GetFolder to open one.
func (c *Client) ListFolders(ctx context.Context, token string, limit int, lastKey string) (*FolderListPage, error) {
	return c.listFoldersAtPath(ctx, token, "/connect/v1/folders/all", limit, lastKey)
}

// ListCreatedFolders lists the root folders the caller CREATED (vs ListFolders,
// which lists every root folder they can access).
func (c *Client) ListCreatedFolders(ctx context.Context, token string, limit int, lastKey string) (*FolderListPage, error) {
	return c.listFoldersAtPath(ctx, token, "/connect/v1/folders/created", limit, lastKey)
}

// FolderDetail is the shape of GET /folders/{id}: the folder's own metadata plus
// its direct subfolders and the properties it contains.
type FolderDetail struct {
	Folder     map[string]interface{}   `json:"folder"`
	Folders    []map[string]interface{} `json:"folders"`
	Properties []map[string]interface{} `json:"properties"`
}

// GetFolder drills into a single folder: its metadata plus direct subfolders and
// the properties it contains. Returns 404 NOT_FOUND if the folder doesn't exist
// or isn't visible to the caller.
func (c *Client) GetFolder(ctx context.Context, token, folderID string) (*FolderDetail, error) {
	requrl := c.baseURL + "/connect/v1/folders/" + url.PathEscape(folderID)
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, requrl, nil)
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get folder failed: status %d, body %s", resp.StatusCode, respBody)
	}
	var env struct {
		Data FolderDetail `json:"data"`
	}
	if err := json.Unmarshal(respBody, &env); err != nil {
		return nil, err
	}
	return &env.Data, nil
}

// FolderMembersResult wraps the members array in an object. The MCP SDK requires
// a tool's structured output to be an object, not a bare array, so the
// collaboration records are returned under a "members" field.
type FolderMembersResult struct {
	Members []map[string]interface{} `json:"members"`
}

type folderMembersResponse struct {
	Data []map[string]interface{} `json:"data"`
}

// GetFolderMembers lists the collaborators on a folder. folderID goes in the
// query string; the backend returns an array of FolderCollaboration records
// under `data`.
func (c *Client) GetFolderMembers(ctx context.Context, token, folderID string) (*FolderMembersResult, error) {
	q := url.Values{}
	q.Set("folder_id", folderID)

	requrl := c.baseURL + "/connect/v1/folders/members?" + q.Encode()
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, requrl, nil)
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get folder members failed: status %d, body %s", resp.StatusCode, respBody)
	}

	var parsed folderMembersResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, err
	}
	return &FolderMembersResult{Members: parsed.Data}, nil
}

// AddPropertyToFolderRequest holds the query params for linking a property to a
// folder. Mode is "move" or "copy"; the copy flags are only meaningful when
// Mode=="copy", and PreviousFolderID enables clean-up on a move.
type AddPropertyToFolderRequest struct {
	FolderID          string
	PropertyID        string
	Mode              string
	PreviousFolderID  string
	CopyDealStructure bool
	CopyDocuments     bool
	CopyComps         bool
}

// AddPropertyToFolder links a property into a folder via move (re-link) or copy
// (clone). Params go in the query string; the body is empty. Returns the new
// FolderPropertyLink under `data`.
func (c *Client) AddPropertyToFolder(ctx context.Context, token string, req AddPropertyToFolderRequest) (map[string]interface{}, error) {
	q := url.Values{}
	q.Set("folder_id", req.FolderID)
	q.Set("property_id", req.PropertyID)
	q.Set("mode", req.Mode)
	if req.PreviousFolderID != "" {
		q.Set("previous_folder_id", req.PreviousFolderID)
	}
	if req.Mode == "copy" {
		if req.CopyDealStructure {
			q.Set("copy_deal_structure", "true")
		}
		if req.CopyDocuments {
			q.Set("copy_documents", "true")
		}
		if req.CopyComps {
			q.Set("copy_comps", "true")
		}
	}

	requrl := c.baseURL + "/connect/v1/folders/property?" + q.Encode()
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, requrl, nil)
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("add property to folder failed: status %d, body %s", resp.StatusCode, respBody)
	}

	var parsed folderDataResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, err
	}
	return parsed.Data, nil
}

// AddFolderMember adds a single member to a folder. All params go in the query
// string; the body is empty. existingPropertyAccess grants the new member
// access to properties already in the folder.
func (c *Client) AddFolderMember(ctx context.Context, token, folderID, memberID string, existingPropertyAccess bool) (map[string]interface{}, error) {
	q := url.Values{}
	q.Set("folder_id", folderID)
	q.Set("member_id", memberID)
	if existingPropertyAccess {
		q.Set("existing_property_access", "true")
	}

	requrl := c.baseURL + "/connect/v1/folders/members?" + q.Encode()
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, requrl, nil)
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("add folder member failed: status %d, body %s", resp.StatusCode, respBody)
	}

	var parsed folderDataResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, err
	}
	return parsed.Data, nil
}

// ---------------------------------------------------------------------------
// Buyers & Buy Boxes  (TS envelope: lastKey is TOP-LEVEL; error can be set on 2xx)
// ---------------------------------------------------------------------------

// tsEnvelope is the response wrapper the buyer/buybox domains use. Unlike the
// standard envelope, lastKey is top-level and error can be populated on a 2xx
// (a partial buy-box create returns 201 with data=created and error=failed).
type tsEnvelope struct {
	StatusCode  int             `json:"statusCode"`
	Success     bool            `json:"success"`
	Message     string          `json:"message"`
	Error       json.RawMessage `json:"error"`
	Data        json.RawMessage `json:"data"`
	LastKey     *string         `json:"lastKey"`
	RedirectURL string          `json:"redirectUrl"`
}

// FailedLocation is one entry of tsEnvelope.Error on a partial buybox create.
type FailedLocation struct {
	Location   string `json:"location"`
	Message    string `json:"message"`
	StatusCode int    `json:"statusCode"`
}

// Buyer is a contact record the caller owns (NOT a ReiSearch account).
// Timestamps are epoch ms for new records but epoch SECONDS for legacy ones
// (< 1e12 ⇒ seconds); buyerID is a UUID for new records, 32-char hex for legacy.
type Buyer struct {
	UserID      string `json:"userID"`
	BuyerID     string `json:"buyerID"`
	FirstName   string `json:"firstName"`
	LastName    string `json:"lastName"`
	Email       string `json:"email"`
	PhoneNumber string `json:"phoneNumber"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"`
}

// BuyersPage is the tool-facing shape for list_buyers (top-level lastKey).
type BuyersPage struct {
	Buyers  []Buyer `json:"buyers"`
	LastKey string  `json:"lastKey,omitempty"`
}

// BuyerWriteRequest is the create/update body for a buyer (all optional).
type BuyerWriteRequest struct {
	FirstName   string `json:"firstName,omitempty"`
	LastName    string `json:"lastName,omitempty"`
	Email       string `json:"email,omitempty"`
	PhoneNumber string `json:"phoneNumber,omitempty"`
}

// BuyBoxPage is the tool-facing shape for buy-box list endpoints. Boxes pass
// through as generic maps so the model reads the criteria fields directly.
type BuyBoxPage struct {
	BuyBoxes []map[string]interface{} `json:"buyBoxes"`
	LastKey  string                   `json:"lastKey,omitempty"`
}

// BuyBoxCreateResult carries created boxes AND per-location failures — one box
// is created per locations[] entry, so a 201 can include both.
type BuyBoxCreateResult struct {
	Created []map[string]interface{} `json:"created"`
	Failed  []FailedLocation         `json:"failed,omitempty"`
	Message string                   `json:"message"`
}

// BuyBoxLocation is one entry of a create's locations[]. State is required;
// per-location dealType/zipCode override the top-level criteria.
type BuyBoxLocation struct {
	State    string `json:"state"`
	City     string `json:"city,omitempty"`
	County   string `json:"county,omitempty"`
	ZipCode  string `json:"zipCode,omitempty"`
	Location string `json:"location,omitempty"`
	DealType string `json:"dealType,omitempty"`
}

// BuyBoxConditions is the six-flag property-condition filter.
type BuyBoxConditions struct {
	FireDamaged      bool `json:"fireDamaged,omitempty"`
	FloodDamaged     bool `json:"floodDamaged,omitempty"`
	SolarPanels      bool `json:"solarPanels,omitempty"`
	SwimmingPool     bool `json:"swimmingPool,omitempty"`
	FloodZone        bool `json:"floodZone,omitempty"`
	FoundationIssues bool `json:"foundationIssues,omitempty"`
}

// BuyBoxCriteria is the shared set of buy-box filter fields (create + update).
// NEVER set address — the server computes it. yearBuilt*/beds*/baths* are
// strings; money/sqft are numbers; hoa/occupancy are "yes"|"no"|"any".
type BuyBoxCriteria struct {
	DealType           string            `json:"dealType,omitempty"`
	PropertyType       string            `json:"propertyType,omitempty"`
	City               string            `json:"city,omitempty"`
	State              string            `json:"state,omitempty"`
	County             string            `json:"county,omitempty"`
	Zipcode            string            `json:"zipcode,omitempty"`
	PriceMin           int               `json:"priceMin,omitempty"`
	PriceMax           int               `json:"priceMax,omitempty"`
	EntryFeeMin        int               `json:"entryFeeMin,omitempty"`
	EntryFeeMax        int               `json:"entryFeeMax,omitempty"`
	MaxEntryFeePercent int               `json:"maxEntryFeePercent,omitempty"`
	CashOnCashPercent  int               `json:"cashOnCashPercent,omitempty"`
	YearBuiltMin       string            `json:"yearBuiltMin,omitempty"`
	YearBuiltMax       string            `json:"yearBuiltMax,omitempty"`
	BedsMin            string            `json:"bedsMin,omitempty"`
	BedsMax            string            `json:"bedsMax,omitempty"`
	BathsMin           string            `json:"bathsMin,omitempty"`
	BathsMax           string            `json:"bathsMax,omitempty"`
	PropertySqftMin    int               `json:"propertySqftMin,omitempty"`
	PropertySqftMax    int               `json:"propertySqftMax,omitempty"`
	LotSizeSqftMin     int               `json:"lotSizeSqftMin,omitempty"`
	LotSizeSqftMax     int               `json:"lotSizeSqftMax,omitempty"`
	RehabLevels        []string          `json:"rehabLevels,omitempty"`
	ExitStrategies     []string          `json:"exitStrategies,omitempty"`
	Hoa                string            `json:"hoa,omitempty"`
	Occupancy          string            `json:"occupancy,omitempty"`
	Conditions         *BuyBoxConditions `json:"conditions,omitempty"`
}

// BuyBoxCreateRequest is a create body: criteria (flattened) plus locations[].
// One buy box is created per location entry.
type BuyBoxCreateRequest struct {
	BuyBoxCriteria
	Locations []BuyBoxLocation `json:"locations"`
}

// tsGet does an authenticated GET to a TS-envelope endpoint with optional
// limit/cursor, verifies success, and returns the raw data + top-level lastKey.
func (c *Client) tsGet(ctx context.Context, token, path string, limit int, cursor string) (json.RawMessage, string, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	requrl := c.baseURL + path
	if enc := q.Encode(); enc != "" {
		requrl += "?" + enc
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requrl, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", err
	}
	var env tsEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, "", fmt.Errorf("GET %s: status %d, body %s", path, resp.StatusCode, body)
	}
	if !env.Success {
		return nil, "", fmt.Errorf("GET %s failed (%d): %s", path, env.StatusCode, env.Message)
	}
	lastKey := ""
	if env.LastKey != nil {
		lastKey = *env.LastKey
	}
	return env.Data, lastKey, nil
}

// tsWrite does an authenticated POST/PATCH with a JSON body to a TS-envelope
// endpoint and returns the parsed envelope for the caller to interpret (creates
// must read error even on success).
func (c *Client) tsWrite(ctx context.Context, token, method, path string, body interface{}) (*tsEnvelope, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var env tsEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("%s %s: status %d, body %s", method, path, resp.StatusCode, raw)
	}
	return &env, nil
}

// --- Buyers ---

func (c *Client) CreateBuyer(ctx context.Context, token string, req BuyerWriteRequest) (*Buyer, error) {
	env, err := c.tsWrite(ctx, token, http.MethodPost, "/connect/v1/buyers", req)
	if err != nil {
		return nil, err
	}
	if !env.Success {
		return nil, fmt.Errorf("create buyer failed (%d): %s", env.StatusCode, env.Message)
	}
	var b Buyer
	if err := json.Unmarshal(env.Data, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

func (c *Client) ListBuyers(ctx context.Context, token string, limit int, cursor string) (*BuyersPage, error) {
	data, lastKey, err := c.tsGet(ctx, token, "/connect/v1/buyers", limit, cursor)
	if err != nil {
		return nil, err
	}
	var buyers []Buyer
	if len(data) > 0 && string(data) != "null" {
		if err := json.Unmarshal(data, &buyers); err != nil {
			return nil, err
		}
	}
	return &BuyersPage{Buyers: buyers, LastKey: lastKey}, nil
}

func (c *Client) GetBuyer(ctx context.Context, token, buyerID string) (*Buyer, error) {
	data, _, err := c.tsGet(ctx, token, "/connect/v1/buyers/"+url.PathEscape(buyerID), 0, "")
	if err != nil {
		return nil, err
	}
	var b Buyer
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

func (c *Client) UpdateBuyer(ctx context.Context, token, buyerID string, req BuyerWriteRequest) (*Buyer, error) {
	env, err := c.tsWrite(ctx, token, http.MethodPatch, "/connect/v1/buyers/"+url.PathEscape(buyerID), req)
	if err != nil {
		return nil, err
	}
	if !env.Success {
		return nil, fmt.Errorf("update buyer failed (%d): %s", env.StatusCode, env.Message)
	}
	var b Buyer
	if err := json.Unmarshal(env.Data, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

// --- Buy boxes (shared helpers) ---

// listBuyBoxes is the shared paginated buy-box list (TS envelope, top-level lastKey).
func (c *Client) listBuyBoxes(ctx context.Context, token, path string, limit int, cursor string) (*BuyBoxPage, error) {
	data, lastKey, err := c.tsGet(ctx, token, path, limit, cursor)
	if err != nil {
		return nil, err
	}
	var boxes []map[string]interface{}
	if len(data) > 0 && string(data) != "null" {
		if err := json.Unmarshal(data, &boxes); err != nil {
			return nil, err
		}
	}
	return &BuyBoxPage{BuyBoxes: boxes, LastKey: lastKey}, nil
}

// getBuyBox fetches a single buy box by path.
func (c *Client) getBuyBox(ctx context.Context, token, path string) (map[string]interface{}, error) {
	data, _, err := c.tsGet(ctx, token, path, 0, "")
	if err != nil {
		return nil, err
	}
	var box map[string]interface{}
	if err := json.Unmarshal(data, &box); err != nil {
		return nil, err
	}
	return box, nil
}

// createBuyBoxes posts a create body and surfaces per-location failures even on
// a 2xx (partial success). The all-failed case returns the failed list rather
// than a bare error so the model sees per-location reasons.
func (c *Client) createBuyBoxes(ctx context.Context, token, path string, req BuyBoxCreateRequest) (*BuyBoxCreateResult, error) {
	env, err := c.tsWrite(ctx, token, http.MethodPost, path, req)
	if err != nil {
		return nil, err
	}
	out := &BuyBoxCreateResult{Message: env.Message}
	if len(env.Error) > 0 && string(env.Error) != "null" {
		_ = json.Unmarshal(env.Error, &out.Failed)
	}
	if len(env.Data) > 0 && string(env.Data) != "null" {
		_ = json.Unmarshal(env.Data, &out.Created)
	}
	if !env.Success && len(out.Failed) == 0 {
		return nil, fmt.Errorf("create buyboxes failed (%d): %s", env.StatusCode, env.Message)
	}
	return out, nil
}

// updateBuyBox patches a single buy box's criteria and returns the updated box.
func (c *Client) updateBuyBox(ctx context.Context, token, path string, criteria BuyBoxCriteria) (map[string]interface{}, error) {
	env, err := c.tsWrite(ctx, token, http.MethodPatch, path, criteria)
	if err != nil {
		return nil, err
	}
	if !env.Success {
		return nil, fmt.Errorf("update buybox failed (%d): %s", env.StatusCode, env.Message)
	}
	var box map[string]interface{}
	if err := json.Unmarshal(env.Data, &box); err != nil {
		return nil, err
	}
	return box, nil
}

// --- Buy boxes: mine (/me) ---

func (c *Client) ListMyBuyBoxes(ctx context.Context, token string, limit int, cursor string) (*BuyBoxPage, error) {
	return c.listBuyBoxes(ctx, token, "/connect/v1/me/buyboxes", limit, cursor)
}

func (c *Client) CreateMyBuyBoxes(ctx context.Context, token string, req BuyBoxCreateRequest) (*BuyBoxCreateResult, error) {
	return c.createBuyBoxes(ctx, token, "/connect/v1/me/buyboxes", req)
}

func (c *Client) GetMyBuyBox(ctx context.Context, token, buyBoxID string) (map[string]interface{}, error) {
	return c.getBuyBox(ctx, token, "/connect/v1/me/buyboxes/"+url.PathEscape(buyBoxID))
}

func (c *Client) UpdateMyBuyBox(ctx context.Context, token, buyBoxID string, criteria BuyBoxCriteria) (map[string]interface{}, error) {
	return c.updateBuyBox(ctx, token, "/connect/v1/me/buyboxes/"+url.PathEscape(buyBoxID), criteria)
}

// --- Buy boxes: a buyer's (note the literal "buyboxes" segment on by-id paths) ---

func (c *Client) ListBuyerBuyBoxes(ctx context.Context, token, buyerID string, limit int, cursor string) (*BuyBoxPage, error) {
	return c.listBuyBoxes(ctx, token, "/connect/v1/buyers/"+url.PathEscape(buyerID)+"/buyboxes", limit, cursor)
}

func (c *Client) CreateBuyerBuyBoxes(ctx context.Context, token, buyerID string, req BuyBoxCreateRequest) (*BuyBoxCreateResult, error) {
	return c.createBuyBoxes(ctx, token, "/connect/v1/buyers/"+url.PathEscape(buyerID)+"/buyboxes", req)
}

func (c *Client) GetBuyerBuyBox(ctx context.Context, token, buyBoxID string) (map[string]interface{}, error) {
	return c.getBuyBox(ctx, token, "/connect/v1/buyers/buyboxes/"+url.PathEscape(buyBoxID))
}

func (c *Client) UpdateBuyerBuyBox(ctx context.Context, token, buyBoxID string, criteria BuyBoxCriteria) (map[string]interface{}, error) {
	return c.updateBuyBox(ctx, token, "/connect/v1/buyers/buyboxes/"+url.PathEscape(buyBoxID), criteria)
}

// --- Buy boxes: read any user's (deal matching) ---

func (c *Client) GetUserBuyBoxes(ctx context.Context, token, userID string, limit int, cursor string) (*BuyBoxPage, error) {
	return c.listBuyBoxes(ctx, token, "/connect/v1/users/"+url.PathEscape(userID)+"/buyboxes", limit, cursor)
}

func (c *Client) GetBuyBoxDetails(ctx context.Context, token, buyBoxID string) (map[string]interface{}, error) {
	return c.getBuyBox(ctx, token, "/connect/v1/users/buyboxes/"+url.PathEscape(buyBoxID))
}

// ---------------------------------------------------------------------------
// Presentations & Templates (standard envelope; ISO-string timestamps)
// ---------------------------------------------------------------------------

// presDo performs an authenticated request against a presentations/templates
// endpoint, verifies the expected status, and decodes the standard envelope's
// `data` into out. Any other status surfaces the raw body (which carries the
// backend's error.code/message) as a Go error.
func (c *Client) presDo(ctx context.Context, token, method, path string, query url.Values, body interface{}, wantStatus int, out interface{}) error {
	var rd io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(payload)
	}
	requrl := c.baseURL + path
	if query != nil {
		if enc := query.Encode(); enc != "" {
			requrl += "?" + enc
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, requrl, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != wantStatus {
		return fmt.Errorf("%s %s failed: status %d, body %s", method, path, resp.StatusCode, respBody)
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(respBody, &env); err != nil {
		return err
	}
	if out != nil && len(env.Data) > 0 && string(env.Data) != "null" {
		return json.Unmarshal(env.Data, out)
	}
	return nil
}

// PresPagination is the pagination block on presentation/template lists.
// NextCursor decodes JSON null to "" — empty means last page; a non-empty
// value must be passed back as `cursor`. An empty items page is NOT
// end-of-data; only an empty NextCursor is.
type PresPagination struct {
	Limit      int    `json:"limit"`
	Count      int    `json:"count"`
	NextCursor string `json:"nextCursor,omitempty"`
	HasNext    bool   `json:"hasNext"`
}

// PresentationItem is one presentation as returned by get/list/update.
// Timestamps are ISO strings (not epoch). PublicURL is only populated on
// get-by-id and update responses — list items always carry "".
type PresentationItem struct {
	PresentationID  string `json:"presentationId"`
	Name            string `json:"name"`
	PropertyID      string `json:"propertyId"`
	TemplateID      string `json:"templateId,omitempty"`
	ThumbnailURL    string `json:"thumbnailUrl,omitempty"`
	SlideCount      int    `json:"slideCount"`
	ViewCount       int    `json:"viewCount"`
	Width           int    `json:"width"`
	Height          int    `json:"height"`
	CreatedAt       string `json:"createdAt"`
	UpdatedAt       string `json:"updatedAt"`
	PresentationURL string `json:"presentationUrl"`
	ViewerURL       string `json:"viewerUrl"`
	PublicURL       string `json:"publicUrl"`
	RedirectURL     string `json:"redirectUrl"`
}

// PresentationsPage is the tool-facing shape for list_presentations.
type PresentationsPage struct {
	Items      []PresentationItem `json:"items"`
	Pagination PresPagination     `json:"pagination"`
}

// CreatePresentationRequest is the POST /presentations body. PropertyID is
// required, must be caller-owned, and is immutable after creation.
type CreatePresentationRequest struct {
	Title         string                 `json:"title,omitempty"`
	PropertyID    string                 `json:"propertyId"`
	TemplateID    string                 `json:"templateId,omitempty"`
	HydrationData map[string]interface{} `json:"hydrationData,omitempty"`
	Width         int                    `json:"width,omitempty"`
	Height        int                    `json:"height,omitempty"`
}

// PresentationCreateResult is the create response. PublicURL is always ""
// here — share links only exist after publish.
type PresentationCreateResult struct {
	PresentationID  string `json:"presentationId"`
	Name            string `json:"name"`
	PropertyID      string `json:"propertyId"`
	Status          string `json:"status"`
	PresentationURL string `json:"presentationUrl"`
	ViewerURL       string `json:"viewerUrl"`
	PublicURL       string `json:"publicUrl"`
	RedirectURL     string `json:"redirectUrl"`
	CreatedAt       string `json:"createdAt"`
	Message         string `json:"message"`
}

// UpdatePresentationRequest is the PATCH body — rename/resize only; at least
// one field must be set (the handler guards this).
type UpdatePresentationRequest struct {
	Title  string `json:"title,omitempty"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// PublishPresentationRequest configures the public share link. The allow*
// flags are *bool so "omitted" (backend default) is distinguishable from an
// explicit false. NOTE: each publish REPLACES the whole share config.
type PublishPresentationRequest struct {
	Password     string `json:"password,omitempty"`
	ExpiresAt    string `json:"expiresAt,omitempty"`
	AllowExport  *bool  `json:"allowExport,omitempty"`
	AllowPdf     *bool  `json:"allowPdf,omitempty"`
	AllowAddress *bool  `json:"allowAddress,omitempty"`
}

// PublishResult is the publish/unpublish response (unpublish carries only
// presentationId, published=false, and message).
type PublishResult struct {
	PresentationID    string `json:"presentationId"`
	Published         bool   `json:"published"`
	PublicURL         string `json:"publicUrl,omitempty"`
	RedirectURL       string `json:"redirectUrl,omitempty"`
	PasswordProtected bool   `json:"passwordProtected,omitempty"`
	ExpiresAt         string `json:"expiresAt,omitempty"`
	Message           string `json:"message"`
}

// PresentationContentResult carries a short-lived presigned link to the deck
// JSON. ExpiresInSeconds is a guaranteed floor, not the exact lifetime.
type PresentationContentResult struct {
	PresentationID   string `json:"presentationId"`
	ContentURL       string `json:"contentUrl"`
	ExpiresInSeconds int    `json:"expiresInSeconds"`
	SlideCount       int    `json:"slideCount"`
	Message          string `json:"message"`
}

// ExportPdfRequest is the optional POST body starting a PDF export.
// ShowAddress is *bool so omitted means "backend default".
type ExportPdfRequest struct {
	FileName    string `json:"fileName,omitempty"`
	Password    string `json:"password,omitempty"`
	ShowAddress *bool  `json:"showAddress,omitempty"`
}

// ExportPdfStartResult is the 202 payload of an export start.
type ExportPdfStartResult struct {
	PresentationID string `json:"presentationId"`
	JobID          string `json:"jobId"`
	Status         string `json:"status"`
	StatusURL      string `json:"statusUrl"`
	Message        string `json:"message"`
}

// ExportPdfStatusResult is a poll result. Status is processing|ready|failed;
// DownloadURL is present iff Status is "ready" (API-guaranteed).
type ExportPdfStatusResult struct {
	PresentationID   string `json:"presentationId"`
	JobID            string `json:"jobId"`
	Status           string `json:"status"`
	UpdatedAt        string `json:"updatedAt,omitempty"`
	DownloadURL      string `json:"downloadUrl,omitempty"`
	ExpiresInSeconds int    `json:"expiresInSeconds,omitempty"`
	SizeKb           int    `json:"sizeKb,omitempty"`
	Message          string `json:"message"`
}

// TemplateItem is one presentation/slide template.
type TemplateItem struct {
	TemplateID   string   `json:"templateId"`
	Name         string   `json:"name"`
	Type         string   `json:"type"`
	Tier         string   `json:"tier"`
	Visibility   string   `json:"visibility"`
	Category     string   `json:"category,omitempty"`
	Tags         []string `json:"tags,omitempty"`
	ThumbnailURL string   `json:"thumbnailUrl,omitempty"`
	SlideCount   int      `json:"slideCount"`
	CreatedAt    string   `json:"createdAt"`
	UpdatedAt    string   `json:"updatedAt"`
}

// TemplatesPage is the tool-facing shape for list_templates.
type TemplatesPage struct {
	Items      []TemplateItem `json:"items"`
	Pagination PresPagination `json:"pagination"`
}

func (c *Client) CreatePresentation(ctx context.Context, token string, req CreatePresentationRequest) (*PresentationCreateResult, error) {
	var out PresentationCreateResult
	if err := c.presDo(ctx, token, http.MethodPost, "/connect/v1/presentations", nil, req, http.StatusCreated, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListPresentations(ctx context.Context, token string, limit int, cursor string) (*PresentationsPage, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	var out PresentationsPage
	if err := c.presDo(ctx, token, http.MethodGet, "/connect/v1/presentations", q, nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetPresentation(ctx context.Context, token, presentationID string) (*PresentationItem, error) {
	var out PresentationItem
	if err := c.presDo(ctx, token, http.MethodGet, "/connect/v1/presentations/"+url.PathEscape(presentationID), nil, nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdatePresentation(ctx context.Context, token, presentationID string, req UpdatePresentationRequest) (*PresentationItem, error) {
	var out PresentationItem
	if err := c.presDo(ctx, token, http.MethodPatch, "/connect/v1/presentations/"+url.PathEscape(presentationID), nil, req, http.StatusOK, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) PublishPresentation(ctx context.Context, token, presentationID string, req PublishPresentationRequest) (*PublishResult, error) {
	var out PublishResult
	if err := c.presDo(ctx, token, http.MethodPost, "/connect/v1/presentations/"+url.PathEscape(presentationID)+"/publish", nil, req, http.StatusOK, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UnpublishPresentation(ctx context.Context, token, presentationID string) (*PublishResult, error) {
	var out PublishResult
	if err := c.presDo(ctx, token, http.MethodPost, "/connect/v1/presentations/"+url.PathEscape(presentationID)+"/unpublish", nil, nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetPresentationContent(ctx context.Context, token, presentationID string) (*PresentationContentResult, error) {
	var out PresentationContentResult
	if err := c.presDo(ctx, token, http.MethodGet, "/connect/v1/presentations/"+url.PathEscape(presentationID)+"/content", nil, nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ExportPresentationPDF(ctx context.Context, token, presentationID string, req ExportPdfRequest) (*ExportPdfStartResult, error) {
	var out ExportPdfStartResult
	if err := c.presDo(ctx, token, http.MethodPost, "/connect/v1/presentations/"+url.PathEscape(presentationID)+"/export-pdf", nil, req, http.StatusAccepted, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetPDFExportStatus(ctx context.Context, token, presentationID, jobID string) (*ExportPdfStatusResult, error) {
	var out ExportPdfStatusResult
	path := "/connect/v1/presentations/" + url.PathEscape(presentationID) + "/export-pdf/" + url.PathEscape(jobID)
	if err := c.presDo(ctx, token, http.MethodGet, path, nil, nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListTemplates(ctx context.Context, token, scope, templateType, tier, category, search string, limit int, cursor string) (*TemplatesPage, error) {
	q := url.Values{}
	set := func(k, v string) {
		if v != "" {
			q.Set(k, v)
		}
	}
	set("scope", scope)
	set("type", templateType)
	set("tier", tier)
	set("category", category)
	set("q", search)
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	set("cursor", cursor)
	var out TemplatesPage
	if err := c.presDo(ctx, token, http.MethodGet, "/connect/v1/templates", q, nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetTemplate(ctx context.Context, token, templateID string) (*TemplateItem, error) {
	var out TemplateItem
	if err := c.presDo(ctx, token, http.MethodGet, "/connect/v1/templates/"+url.PathEscape(templateID), nil, nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ---------------------------------------------------------------------------
// Remove collaborator (inverse of ShareProperty)
// ---------------------------------------------------------------------------

// RemoveShareResult is the normalized outcome of removing a collaborator. The
// backend returns an empty data payload, so we synthesize this: Status is
// "removed" (HTTP 200) or "already_removed" (the idempotent 404 the docs say to
// treat as success).
type RemoveShareResult struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

// RemoveSharedUser removes a collaborator from a property and revokes their
// permissions. Success is HTTP 200. A 404 SHARED_USER_NOT_FOUND is normalized to
// "already_removed" (benign, per the docs); every other non-200 (403 no
// permission, 400 owner, 404 property, 500) is surfaced as a Go error carrying
// the body.
func (c *Client) RemoveSharedUser(ctx context.Context, token, propertyID, userID string) (*RemoveShareResult, error) {
	requrl := c.baseURL + "/connect/v1/property/" + url.PathEscape(propertyID) + "/share/" + url.PathEscape(userID)
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodDelete, requrl, nil)
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode == http.StatusOK {
		return &RemoveShareResult{Status: "removed", Message: "Collaborator removed."}, nil
	}

	// Idempotent case: the user is already not a collaborator → treat as success.
	var env struct {
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(respBody, &env) == nil && env.Error != nil && env.Error.Code == "SHARED_USER_NOT_FOUND" {
		return &RemoveShareResult{Status: "already_removed", Message: env.Error.Message}, nil
	}
	return nil, fmt.Errorf("remove shared user failed: status %d, body %s", resp.StatusCode, respBody)
}
