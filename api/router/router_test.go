package router

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	bandauth "github.com/TheLuQ/eChart-backend/auth"
	"github.com/TheLuQ/eChart-backend/firestore"
)

type mockSheetStore struct {
	gotBandID string
	titles    []firestore.SheetGroup
}

func (m *mockSheetStore) GetAllTitles(bandId string) ([]firestore.SheetGroup, error) {
	m.gotBandID = bandId
	return m.titles, nil
}
func (m *mockSheetStore) SearchByGroupKeys(groupKeys []string, bandID string) ([]firestore.Sheet, error) {
	m.gotBandID = bandID
	return nil, nil
}
func (m *mockSheetStore) AddSheet(sheet *firestore.Sheet, bandID string) error    { return nil }
func (m *mockSheetStore) UpsertSheet(sheet *firestore.Sheet, bandID string) error { return nil }
func (m *mockSheetStore) RemoveSheet(sheet *firestore.Sheet, bandID string) error { return nil }
func (m *mockSheetStore) GetEtag(bandId string) (string, error)                   { return "", nil }

type mockEventStore struct {
	detailsCalls    int
	paginationCalls int
	gotIDs          []string
	gotStartAfterID string
	gotLimit        int
	gotBandID       string
	detailsResult   []firestore.Event
	pageResult      []firestore.Event
}

func (m *mockEventStore) AddEvent(event *firestore.Event, bandID string) error {
	m.gotBandID = bandID
	return nil
}

func (m *mockEventStore) GetShortEventsWithPagination(bandID string, startAfterID string, limit int) ([]firestore.Event, error) {
	m.paginationCalls++
	m.gotBandID = bandID
	m.gotStartAfterID = startAfterID
	m.gotLimit = limit
	return m.pageResult, nil
}

func (m *mockEventStore) GetEventDetails(bandID string, ids []string) ([]firestore.Event, error) {
	m.detailsCalls++
	m.gotBandID = bandID
	m.gotIDs = append([]string{}, ids...)
	return m.detailsResult, nil
}

type mockTokenVerifier struct {
	identity   *bandauth.Identity
	err        error
	calls      int
	gotIDToken string
}

func (m *mockTokenVerifier) VerifyToken(_ context.Context, idToken string) (*bandauth.Identity, error) {
	m.calls++
	m.gotIDToken = idToken
	return m.identity, m.err
}

func TestBandsRequiresBearerToken(t *testing.T) {
	for _, authorization := range []string{"", "Basic token", "Bearer", "Bearer token extra"} {
		t.Run(fmt.Sprintf("authorization=%q", authorization), func(t *testing.T) {
			verifier := &mockTokenVerifier{}
			handler := NewRouter(&mockSheetStore{}, &mockEventStore{}, verifier)
			req := httptest.NewRequest(http.MethodGet, "/api/bands", nil)
			req.Header.Set("Authorization", authorization)
			res := httptest.NewRecorder()

			handler.ServeHTTP(res, req)

			if res.Code != http.StatusUnauthorized {
				t.Fatalf("expected status 401 but got %d", res.Code)
			}
			if verifier.calls != 0 {
				t.Fatalf("expected verifier not to be called, got %d calls", verifier.calls)
			}
		})
	}
}

func TestBandsRejectsInvalidIDToken(t *testing.T) {
	verifier := &mockTokenVerifier{err: errors.New("invalid token")}
	handler := NewRouter(&mockSheetStore{}, &mockEventStore{}, verifier)
	req := httptest.NewRequest(http.MethodGet, "/api/bands", nil)
	req.Header.Set("Authorization", "Bearer invalid-token")
	res := httptest.NewRecorder()

	handler.ServeHTTP(res, req)

	if res.Code != http.StatusUnauthorized {
		t.Fatalf("expected status 401 but got %d", res.Code)
	}
	if verifier.calls != 1 || verifier.gotIDToken != "invalid-token" {
		t.Fatalf("expected verifier to receive invalid-token once, got calls=%d token=%q", verifier.calls, verifier.gotIDToken)
	}
}

func TestBandsReturnsVerifiedCustomClaim(t *testing.T) {
	want := []bandauth.Band{{ID: "another-band", Name: "Another Band"}}
	verifier := &mockTokenVerifier{identity: &bandauth.Identity{UID: "user-123", Bands: want}}
	handler := NewRouter(&mockSheetStore{}, &mockEventStore{}, verifier)
	req := httptest.NewRequest(http.MethodGet, "/api/bands", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	res := httptest.NewRecorder()

	handler.ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected status 200 but got %d: %s", res.Code, res.Body.String())
	}
	if res.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("expected application/json content type but got %q", res.Header().Get("Content-Type"))
	}
	if res.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("expected private no-store cache policy but got %q", res.Header().Get("Cache-Control"))
	}
	if verifier.gotIDToken != "valid-token" {
		t.Fatalf("expected verifier to receive valid-token but got %q", verifier.gotIDToken)
	}

	var got []bandauth.Band
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatalf("expected valid JSON response but got %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected bands %v but got %v", want, got)
	}
}

func TestBandsReturnsEmptyArrayWhenClaimIsMissing(t *testing.T) {
	verifier := &mockTokenVerifier{identity: &bandauth.Identity{UID: "user-123"}}
	handler := NewRouter(&mockSheetStore{}, &mockEventStore{}, verifier)
	req := httptest.NewRequest(http.MethodGet, "/api/bands", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	res := httptest.NewRecorder()

	handler.ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected status 200 but got %d", res.Code)
	}
	if body := res.Body.String(); body != "[]\n" {
		t.Fatalf("expected an empty JSON array but got %q", body)
	}
}

func TestTitlesReturnsWrappedResponse(t *testing.T) {
	sheetStore := &mockSheetStore{titles: []firestore.SheetGroup{{
		Title:       "title",
		Band:        "band",
		GroupKey:    "group_key",
		LastUpdated: time.Date(2024, time.January, 1, 12, 0, 0, 0, time.UTC),
	}}}
	handler := NewRouter(sheetStore, &mockEventStore{}, &mockTokenVerifier{})
	req := httptest.NewRequest(http.MethodGet, "/api/bands/gos/titles", nil)
	res := httptest.NewRecorder()

	handler.ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected status 200 but got %d: %s", res.Code, res.Body.String())
	}
	var got struct {
		Titles []TitleResponse `json:"titles"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatalf("expected valid wrapped JSON response but got %v", err)
	}
	want := []TitleResponse{{
		Title:       "title",
		Band:        "band",
		GroupKey:    "group_key",
		LastUpdated: time.Date(2024, time.January, 1, 12, 0, 0, 0, time.UTC),
	}}
	if !reflect.DeepEqual(got.Titles, want) {
		t.Fatalf("expected titles %v but got %v", want, got.Titles)
	}
}

func TestTitlesReturnsEmptyArrayWhenNoTitles(t *testing.T) {
	handler := NewRouter(&mockSheetStore{}, &mockEventStore{}, &mockTokenVerifier{})
	req := httptest.NewRequest(http.MethodGet, "/api/bands/gos/titles", nil)
	res := httptest.NewRecorder()

	handler.ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected status 200 but got %d: %s", res.Code, res.Body.String())
	}
	if body := res.Body.String(); body != "{\"titles\":[]}\n" {
		t.Fatalf("expected an empty titles array in a wrapped response but got %q", body)
	}
}

func TestEventsGetUsesIDFilterWhenIDsProvided(t *testing.T) {
	eventsStore := &mockEventStore{detailsResult: []firestore.Event{{ID: "xyz1"}, {ID: "xyz2"}}}
	handler := NewRouter(&mockSheetStore{}, eventsStore, &mockTokenVerifier{})

	req := httptest.NewRequest(http.MethodGet, "/api/bands/gos/events?id=xyz1&id=xyz2&startAfterId=ignored&limit=2", nil)
	res := httptest.NewRecorder()

	handler.ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected status 200 but got %d", res.Code)
	}
	if eventsStore.detailsCalls != 1 {
		t.Fatalf("expected details call once but got %d", eventsStore.detailsCalls)
	}
	if eventsStore.paginationCalls != 0 {
		t.Fatalf("expected no pagination calls but got %d", eventsStore.paginationCalls)
	}
	if eventsStore.gotBandID != "gos" {
		t.Fatalf("expected band ID gos but got %q", eventsStore.gotBandID)
	}
	if !reflect.DeepEqual(eventsStore.gotIDs, []string{"xyz1", "xyz2"}) {
		t.Fatalf("expected ids [xyz1 xyz2] but got %v", eventsStore.gotIDs)
	}
}

func TestEventsGetUsesPaginationWhenNoIDsProvided(t *testing.T) {
	eventsStore := &mockEventStore{pageResult: []firestore.Event{{ID: "abc"}}}
	handler := NewRouter(&mockSheetStore{}, eventsStore, &mockTokenVerifier{})

	req := httptest.NewRequest(http.MethodGet, "/api/bands/gos/events?startAfterId=cursor-1&limit=50", nil)
	res := httptest.NewRecorder()

	handler.ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected status 200 but got %d", res.Code)
	}
	if eventsStore.paginationCalls != 1 {
		t.Fatalf("expected pagination call once but got %d", eventsStore.paginationCalls)
	}
	if eventsStore.detailsCalls != 0 {
		t.Fatalf("expected no details calls but got %d", eventsStore.detailsCalls)
	}
	if eventsStore.gotStartAfterID != "cursor-1" {
		t.Fatalf("expected cursor cursor-1 but got %q", eventsStore.gotStartAfterID)
	}
	if eventsStore.gotLimit != 50 {
		t.Fatalf("expected limit 50 but got %d", eventsStore.gotLimit)
	}
	if eventsStore.gotBandID != "gos" {
		t.Fatalf("expected band ID gos but got %q", eventsStore.gotBandID)
	}

	var body []firestore.Event
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatalf("expected valid JSON body but got %v", err)
	}
	if len(body) != 1 || body[0].ID != "abc" {
		t.Fatalf("expected paginated event response but got %v", body)
	}
}

func TestEventsGetRejectsInvalidLimit(t *testing.T) {
	eventsStore := &mockEventStore{}
	handler := NewRouter(&mockSheetStore{}, eventsStore, &mockTokenVerifier{})

	req := httptest.NewRequest(http.MethodGet, "/api/bands/gos/events?limit=0", nil)
	res := httptest.NewRecorder()

	handler.ServeHTTP(res, req)

	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400 but got %d", res.Code)
	}
	if eventsStore.paginationCalls != 0 || eventsStore.detailsCalls != 0 {
		t.Fatalf("expected no event store calls but got pagination=%d details=%d", eventsStore.paginationCalls, eventsStore.detailsCalls)
	}
}

func TestFirestoreSheetGroupToJson(t *testing.T) {
	t.Run("marshals to expected JSON", func(t *testing.T) {
		sg := firestore.SheetGroup{
			Title:       "title",
			Band:        "band",
			GroupKey:    "group_key",
			LastUpdated: time.Date(2024, time.January, 1, 12, 0, 0, 0, time.UTC),
		}
		tr := TitleResponse{
			Title:       sg.Title,
			Band:        sg.Band,
			GroupKey:    sg.GroupKey,
			LastUpdated: sg.LastUpdated,
		}
		want := fmt.Sprintf(`{"title":"%s","band":"%s","group_key":"%s","last_updated":"%s"}`,
			sg.Title, sg.Band, sg.GroupKey, sg.LastUpdated.Format(time.RFC3339))
		got, err := json.Marshal(tr)
		if err != nil {
			t.Fatalf("MarshalJSON() error = %v", err)
		}
		if string(got) != want {
			t.Fatalf("MarshalJSON() = %q, want %q", got, want)
		}
	})
}
